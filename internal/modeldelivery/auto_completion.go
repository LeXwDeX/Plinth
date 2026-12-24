package modeldelivery

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// The platform keeps its own delivery promise (#457): when a generation
// succeeded but some of the seven formats are missing, the missing ones are
// filled without a person or an Agent asking. This file is that promise's whole
// behaviour: which Task kinds it applies to, in which order the routes run, what
// a Task may spend and how often the durable record is scanned all come from
// application.model_delivery.auto_completion; the generation kernel derives no
// completion Task of its own and the Offerings carry no product rule.
//
// The durable record (AutoCompletionRecord) is the only memory: it says which
// Task was looked at, what its automatic runs have cost and when to look again.
// Everything else is re-read from the task kernel and the plan store on every
// round, so a crash between two rounds cannot charge twice: a plan is found by
// its deterministic key, and a format a plan already converts is never started
// again.

// States of one Task's automatic completion record.
const (
	// AutoStatePending: the Task was accepted and will be looked at again.
	AutoStatePending = "pending"
	// AutoStateConverting: a plan of ours is running for it.
	AutoStateConverting = "converting"
	// AutoStateDone: nothing is missing, or the Task is no longer a candidate.
	AutoStateDone = "done"
	// AutoStateBlocked: no automatic route can fill the missing formats; a
	// person may still complete them by hand.
	AutoStateBlocked = "blocked"
)

// Reasons recorded on a record. They are internal: what a person reads is the
// format row's own reason (the coverage projection's), never this.
const (
	autoReasonTaskGone       = "task_gone"
	autoReasonNotCandidate   = "not_candidate"
	autoReasonNothingMissing = "nothing_missing"
	autoReasonNoRoute        = "no_route"
	autoReasonWaiting        = "waiting"
	// autoReasonSlotWait: the round found the platform's plan slots full. It
	// is looked at again after the slot-wait interval, and the wait does not
	// count toward the deadline (#510).
	autoReasonSlotWait       = "slot_wait"
	autoReasonPaidSpent      = "paid_spent"
	autoReasonPriceUnbounded = "price_unbounded"
	autoReasonPlanStarted    = "plan_started"
	autoReasonDeadline       = "deadline"
)

// AutoCompletionCursor is the durable scan position: every Task whose row was
// updated after it has been looked at.
type AutoCompletionCursor struct {
	UpdatedAt time.Time
	TaskID    generation.TaskID
}

// AutoCompletionCandidate is one Task the scan found without a record yet.
type AutoCompletionCandidate struct {
	TaskID    generation.TaskID
	OwnerID   generation.OwnerID
	SessionID string
}

// AutoCompletionRecord is the durable per-Task record of automatic completion.
type AutoCompletionRecord struct {
	TaskID  generation.TaskID
	OwnerID generation.OwnerID
	// PolicyRevision is the Offering revision the running plan was planned
	// under. A Catalog publish that changes a route is not silently applied to
	// a run that is already going.
	PolicyRevision string
	State          string
	// Attempts counts the rounds that looked at this Task.
	Attempts int
	// PlanID is the last plan this Task's completion started.
	PlanID string
	// PaidCredits is what this Task's automatic runs have cost so far in legacy
	// credit estimates, PaidNative the same per supplier unit (#1081), and
	// PaidRuns how many of them were paid runs whatever their unit: one Task is
	// paid for at most once, and never beyond the Schema's ceilings.
	PaidCredits int
	PaidNative  []budget.Amount
	PaidRuns    int
	Reason      string
	NextRunAt   time.Time
	UpdatedAt   time.Time
	// FirstRunAt is when this Task was first looked at. The Schema's deadline
	// runs from it; NextRunAt moves with every round and cannot be the base
	// (#478). A round that follows a wait for a platform slot moves it later by
	// that wait (at most two slot-wait intervals), so the queue's length is
	// never the reason a Task is given up (#510).
	FirstRunAt time.Time
}

// AutoCompletionStore is the durable record and the scan position. It is the
// SQLite repository; nothing about its tables belongs here.
type AutoCompletionStore interface {
	// AutoCompletionWatermark returns the scan position. The second result is
	// false while no scan has ever run: the first one is then written as "now"
	// and no historical Task is ever looked at.
	AutoCompletionWatermark(context.Context) (AutoCompletionCursor, bool, error)
	SetAutoCompletionWatermark(context.Context, AutoCompletionCursor) error
	// AutoCompletionCandidates lists succeeded Tasks of the given task kinds
	// updated after the watermark that have no record yet, oldest first. It
	// advances the watermark past everything it listed: the caller writes a
	// pending record for every candidate before it looks at any of them, so a
	// candidate whose round fails or never runs is still scanned again (#478).
	// The kinds are the Schema's auto_completion.source_capabilities, never a
	// list of our own.
	AutoCompletionCandidates(context.Context, []generation.Capability, int) ([]AutoCompletionCandidate, error)
	AutoCompletionRecord(context.Context, generation.TaskID) (AutoCompletionRecord, bool, error)
	SaveAutoCompletionRecord(context.Context, AutoCompletionRecord) error
	// AutoCompletionDue returns the records whose NextRunAt has passed, oldest
	// first.
	AutoCompletionDue(context.Context, time.Time, int) ([]AutoCompletionRecord, error)
}

// WithAutoCompletions gives the service its durable record. Without it the
// coverage, the completion action and the ZIP behave exactly as before and no
// automatic completion runs.
func (s *Service) WithAutoCompletions(store AutoCompletionStore) *Service {
	s.autoCompletions = store
	return s
}

// defaultAutoCompletionBatch bounds one scan's work per store read.
const defaultAutoCompletionBatch = 100

// ReconcileAutoCompletions advances the durable record by one scan: it looks
// again at the records whose round is due, then at the Tasks that succeeded
// since the last scan. It returns how many Tasks it acted on.
//
// It never starts a second paid run for a Task, never re-sends a run whose
// result is unknown, and never lets the platform's own plans queue up: at most
// auto_completion.max_inflight_plans of them run at once.
func (s *Service) ReconcileAutoCompletions(ctx context.Context, limit int) (int, error) {
	if s.autoCompletions == nil || !s.schema.AutoCompletion.Enabled() {
		return 0, nil
	}
	if limit <= 0 {
		limit = defaultAutoCompletionBatch
	}
	acted := 0
	// A record whose round fails is put off and the scan goes on: returning at
	// the first failure left that record at the head of every later scan and
	// the records behind it unlooked at (#510). The first failure is still
	// returned for the App's log.
	var failed error
	round := func(record AutoCompletionRecord) {
		decided, err := s.reconcileAutoCompletion(ctx, record)
		if err != nil {
			if failed == nil {
				failed = err
			}
			_ = s.scheduleAutoCompletion(record, AutoStatePending, autoReasonWaiting)
			return
		}
		if decided {
			acted++
		}
	}
	due, err := s.autoCompletions.AutoCompletionDue(ctx, s.now(), limit)
	if err != nil {
		return 0, wrap("read due auto completions", err)
	}
	for _, record := range due {
		if ctx.Err() != nil {
			return acted, ctx.Err()
		}
		round(record)
	}
	candidates, err := s.autoCompletions.AutoCompletionCandidates(
		ctx, s.schema.AutoCompletion.SourceCapabilities, limit-acted)
	if err != nil {
		return acted, errors.Join(failed, wrap("read auto completion candidates", err))
	}
	// The scan position has already moved past these Tasks, so each one's
	// record is written before any of them is looked at: a candidate whose
	// round fails, and every candidate after it, is then still scanned by its
	// own round instead of being skipped forever (#478).
	now := s.now()
	pending := make([]AutoCompletionRecord, 0, len(candidates))
	for _, candidate := range candidates {
		record, exists, err := s.autoCompletions.AutoCompletionRecord(ctx, candidate.TaskID)
		if err != nil {
			return acted, errors.Join(failed, wrap("read auto completion record", err))
		}
		if exists {
			continue
		}
		record = AutoCompletionRecord{
			TaskID: candidate.TaskID, OwnerID: candidate.OwnerID,
			State: AutoStatePending, FirstRunAt: now, NextRunAt: now,
		}
		if err := s.saveAutoCompletion(record, AutoStatePending, autoReasonWaiting); err != nil {
			return acted, errors.Join(failed, err)
		}
		pending = append(pending, record)
	}
	for _, record := range pending {
		if ctx.Err() != nil {
			return acted, ctx.Err()
		}
		round(record)
	}
	return acted, failed
}

// reconcileAutoCompletion looks at one Task once and saves what it decided. The
// second result is false when the record was left for another round.
func (s *Service) reconcileAutoCompletion(ctx context.Context, record AutoCompletionRecord) (bool, error) {
	if record.TaskID == "" || record.OwnerID == "" {
		return true, nil
	}
	auto := s.schema.AutoCompletion
	task, err := s.gateway.GetScoped(ctx, generation.OwnTasks(record.OwnerID), record.TaskID)
	if err != nil {
		if generation.IsCode(err, generation.ErrNotFound) {
			// A deleted or tombstoned Task: nothing is left to deliver.
			return true, s.saveAutoCompletion(record, AutoStateDone, autoReasonTaskGone)
		}
		return false, wrap("read auto completion task", err)
	}
	if task.State != generation.TaskSucceeded || task.SessionID == "" ||
		!s.capabilityIn(task.Capability, auto.SourceCapabilities) {
		return true, s.saveAutoCompletion(record, AutoStateDone, autoReasonNotCandidate)
	}
	record.Attempts++
	s.creditSlotWait(&record)
	if record.Reason == autoReasonSlotWait {
		// The last round found every slot taken. While that is still so, the
		// record is put back without reading the Task's formats again: a queue
		// of waiting records then costs one count and one write per record
		// per slot-wait interval.
		inflight, err := s.autoInflightPlans(ctx)
		if err != nil {
			return false, err
		}
		if inflight >= auto.MaxInflightPlans {
			return false, s.scheduleSlotWait(record)
		}
	}
	state := s.analyze(ctx, task)
	if state.err != nil || state.view.chargeErr != nil {
		// A read that failed may hide a running conversion, or a charge: decide
		// nothing and look again rather than start a second paid run, until the
		// Task's deadline (#1398).
		if s.autoDeadlinePassed(record) {
			return true, s.saveAutoCompletion(record, AutoStateDone, autoReasonDeadline)
		}
		return false, s.scheduleAutoCompletion(record, AutoStatePending, autoReasonWaiting)
	}
	if !state.coverage.Applicable {
		return true, s.saveAutoCompletion(record, AutoStateDone, autoReasonNotCandidate)
	}
	missing := s.missingFormats(state.view)
	if len(missing) == 0 {
		return true, s.saveAutoCompletion(record, AutoStateDone, autoReasonNothingMissing)
	}
	if s.autoDeadlinePassed(record) {
		// The plan's own timeout decides what the formats show; we only stop
		// looking, so one stuck record cannot pin a slot in every scan.
		return true, s.saveAutoCompletion(record, AutoStateDone, autoReasonDeadline)
	}
	if err := s.holdAutoPayments(ctx, &state.view); err != nil {
		// What was paid for is unknown now: start nothing and look again.
		return false, err
	}
	paidBlocked := ""
	if record.PaidRuns >= auto.MaxPaidRunsPerTask || record.PaidCredits >= auto.MaxCreditsPerTask {
		// The free routes may still run; the paid ones may not, in any unit: a
		// Task that used its ceiling up before its route was priced natively is
		// not given a second one. A supplier unit's ceiling is compared per plan.
		paidBlocked = autoReasonPaidSpent
	}
	// The platform's own limit applies to every round, not only to the rounds
	// that may pay: a record whose paid routes are spent still runs the free
	// one, and a scan that starts nothing keeps the record due.
	inflight, err := s.autoInflightPlans(ctx)
	if err != nil {
		return false, err
	}
	if inflight >= auto.MaxInflightPlans {
		return false, s.scheduleSlotWait(record)
	}
	return s.startAutoCompletion(ctx, record, task, state, missing, paidBlocked, auto.MaxInflightPlans-inflight)
}

// startAutoCompletion creates the plans the routes may fill and records what
// happened. paidBlocked is the recorded reason the paid routes may not run;
// budget is how many plans this round may still start.
func (s *Service) startAutoCompletion(
	ctx context.Context,
	record AutoCompletionRecord,
	task generation.Task,
	state analysis,
	missing []string,
	paidBlocked string,
	budget int,
) (bool, error) {
	plans, blocked := s.autoPlans(ctx, task, state, missing, record, budget, paidBlocked)
	lastPlan := ""
	paid := paidBy(record)
	for _, planned := range plans {
		// The limit is counted again before every plan, not once a round: an
		// earlier plan of this round, or a concurrent scan, may have taken the
		// last slot since the round began (#478).
		active, err := s.autoInflightPlans(ctx)
		if err != nil {
			return false, err
		}
		if active >= s.schema.AutoCompletion.MaxInflightPlans {
			if lastPlan == "" {
				return false, s.scheduleSlotWait(record)
			}
			break
		}
		plan, err := s.plans.Create(ctx, processing.CreateCommand{
			OwnerID: record.OwnerID, IdempotencyKey: planned.step.candidate.key,
			SessionID: task.SessionID, SourceTaskID: task.ID,
			SourceAssetID: planned.step.sourceAsset.ID,
			Steps: []processing.StepRequest{{
				OfferingID:               planned.route.offering.ID,
				ExpectedOfferingRevision: planned.route.offering.Revision,
				Input:                    planned.step.input,
			}},
			// The platform keeps its own promise: no card, no message, no
			// session budget and no 3D step, and the audit reads as the platform
			// rather than as a browser (#461).
			Origin: processing.OriginDelivery,
		})
		if err != nil {
			return false, wrap("create auto completion plan", err)
		}
		lastPlan = plan.ID
		if planned.route.paid {
			paid.add(planned.step)
		}
	}
	if lastPlan != "" {
		record.PlanID = lastPlan
		record.PaidCredits, record.PaidNative, record.PaidRuns = paid.credits, paid.native, paid.runs
		record.PolicyRevision = s.autoPolicyRevision()
		return true, s.scheduleAutoCompletion(record, AutoStateConverting, autoReasonPlanStarted)
	}
	// Nothing was started. Formats another run is already converting were taken
	// out of the round above, so what is left is what no automatic route may
	// fill: the record says so and stops starting anything. It stays due, so a
	// route that becomes usable later (a Catalog publish, a price change) is
	// picked up on the next scan.
	reason := autoReasonNoRoute
	for _, format := range missing {
		if code, ok := blocked[format]; ok && code != "" {
			reason = code
			break
		}
	}
	return true, s.scheduleAutoCompletion(record, AutoStateBlocked, reason)
}

// autoPlan is one automatic plan this round may create.
type autoPlan struct {
	route autoRoute
	step  plannedStep
}

// autoRoute is one declared route of the automatic completion, in the Schema's
// route order.
type autoRoute struct {
	conversion catalog.ModelConversionSchema
	offering   generation.Offering
	// paid is the route's own declaration: it may spend.
	paid bool
}

// autoRoutes resolves auto_completion.route_order against the loaded Offerings,
// in that order and without repeating one.
func (s *Service) autoRoutes() []autoRoute {
	routes := make([]autoRoute, 0, len(s.schema.AutoCompletion.RouteOrder))
	byID := map[string]catalog.ModelConversionSchema{}
	for _, conversion := range s.schema.Conversions {
		byID[conversion.OfferingID] = conversion
	}
	for _, id := range s.schema.AutoCompletion.RouteOrder {
		conversion, declared := byID[id]
		if !declared || conversion.Auto == "" || conversion.Retired {
			continue
		}
		offering, exists := s.gateway.Offering(generation.OfferingID(conversion.OfferingID))
		if !exists {
			continue
		}
		routes = append(routes, autoRoute{
			conversion: conversion, offering: offering,
			paid: conversion.Auto == catalog.ConversionAutoPaid,
		})
	}
	return routes
}

// autoPlans decides which plans this round may create, in route order, and
// names the formats no automatic route may fill. budget is how many plans the
// round may still start; paidBlocked is the recorded reason the paid routes may
// not run.
func (s *Service) autoPlans(
	ctx context.Context,
	task generation.Task,
	state analysis,
	missing []string,
	record AutoCompletionRecord,
	budget int,
	paidBlocked string,
) ([]autoPlan, map[string]string) {
	auto := s.schema.AutoCompletion
	paid := paidBy(record)
	remaining := map[string]bool{}
	for _, format := range missing {
		remaining[format] = true
	}
	blocked := map[string]string{}
	// left are the formats a paid route was kept from because of their charge:
	// no later paid route may convert them either (#1398).
	left := map[string]bool{}
	var plans []autoPlan
	for _, route := range s.autoRoutes() {
		if !route.offering.Enabled || !s.gateway.OfferingAvailable(route.offering.ID) {
			continue
		}
		for _, candidate := range s.routeCandidates(task, route, remaining) {
			if len(plans) >= budget {
				// The platform's own limit bounds what one round starts; the
				// rest waits for a later round instead of queueing (#478).
				return plans, blocked
			}
			// A direct conversion the Agent started already converts one of
			// these formats: no automatic route may start a second run for it
			// (#478). Nor may a paid route run for one that an unfinished plan
			// of several steps converts (#1345), or for a missing format an
			// earlier run was, or may have been, charged for (#1337). One paid run is one charge
			// whatever it converts, so such a format also keeps the others of
			// that run waiting for a person (#1345 item 18).
			held := false
			for _, format := range candidate.providedFormats() {
				task, running := state.view.inFlight[format]
				// A plan of several steps has no Task here: it only keeps the
				// platform from paying (#1398).
				running = running && (route.paid || task.ID != "")
				charged := route.paid && state.view.charged[format] && (remaining[format] || left[format])
				if !running && !charged {
					continue
				}
				held = true
				left[format] = left[format] || charged
				delete(remaining, format)
				delete(blocked, format)
			}
			if held {
				continue
			}
			key := state.view.key(candidate.key)
			// A run that already exists owns these formats, whatever revision
			// it was made under: the record must not pay for them a second
			// time. A run that finished without delivering them is not
			// resubmitted either; the format's own reason says what happened.
			if _, exists := state.view.plans[key]; exists {
				s.dropCovered(remaining, blocked, candidate)
				continue
			}
			if _, locked := lockingPlan(state.view, plannedStep{
				candidate: candidate, formats: candidate.providedFormats(),
			}); locked {
				s.dropCovered(remaining, blocked, candidate)
				continue
			}
			if _, renewed := state.view.previous[key]; renewed {
				// A run that failed for a reason no retry can fix, or one whose
				// result is unknown: never re-sent automatically.
				s.dropCovered(remaining, blocked, candidate)
				continue
			}
			// The run also produces a format the Task still owes as a
			// post-success resource (#459): the kernel is converting it already.
			if candidate.overlapsPending(state.view.pending) {
				s.noteBlocked(blocked, remaining, candidate, reasonConverting)
				continue
			}
			step, code := s.buildStep(ctx, task, state.view, candidate)
			if code != "" {
				s.noteBlocked(blocked, remaining, candidate, code)
				continue
			}
			if route.paid {
				if paidBlocked != "" {
					s.noteBlocked(blocked, remaining, candidate, paidBlocked)
					continue
				}
				// A price this route cannot bound (unknown, or in a unit it
				// declares no bound for) and a price that no longer fits the
				// declared bound are both the person's to accept, never ours to
				// spend.
				if !runBounded(route.conversion, step) {
					s.noteBlocked(blocked, remaining, candidate, autoReasonPriceUnbounded)
					continue
				}
				// The per-Task ceiling is compared for every plan of this round,
				// not only at its start: a per-format route places one paid run
				// per missing format, and each of them would pass a check made
				// once before the round (#478).
				if paid.runs+1 > auto.MaxPaidRunsPerTask || !paid.affords(auto, step) {
					s.noteBlocked(blocked, remaining, candidate, autoReasonPaidSpent)
					continue
				}
			}
			plans = append(plans, autoPlan{route: route, step: step})
			if route.paid {
				paid.add(step)
			}
			for _, format := range candidate.providedFormats() {
				delete(remaining, format)
				delete(blocked, format)
			}
		}
	}
	return plans, blocked
}

// paidSpend is what one Task's automatic runs have cost: how many paid runs, and
// the amounts in each unit on its own. Units are never added or converted.
type paidSpend struct {
	runs    int
	credits int
	native  []budget.Amount
}

func paidBy(record AutoCompletionRecord) paidSpend {
	return paidSpend{runs: record.PaidRuns, credits: record.PaidCredits, native: record.PaidNative}
}

func (p *paidSpend) add(step plannedStep) {
	p.runs++
	if step.quote == nil {
		p.credits += step.credits
		return
	}
	p.native = budget.SumByUnit(append(append([]budget.Amount(nil), p.native...), budget.QuoteAmount(step.quote, 0)))
}

// affords reports whether the step still fits its own unit's per-task ceiling. A
// unit without a declared ceiling affords nothing.
func (p paidSpend) affords(auto catalog.ModelDeliveryAutoCompletionSchema, step plannedStep) bool {
	if step.quote == nil {
		return p.credits+step.credits <= auto.MaxCreditsPerTask
	}
	price := budget.QuoteAmount(step.quote, 0)
	limit, declared := auto.NativeLimit(price.Unit)
	if !declared {
		return false
	}
	for _, spent := range p.native {
		if spent.Unit == price.Unit {
			return spent.Micros <= limit && price.Micros <= limit-spent.Micros
		}
	}
	return price.Micros <= limit
}

// runBounded reports whether the step's price is known, positive and within the
// route's bound of one run in the price's own unit.
func runBounded(route catalog.ModelConversionSchema, step plannedStep) bool {
	if step.quote == nil {
		return step.credits > 0 && step.credits <= route.MaxCredits
	}
	price := budget.QuoteAmount(step.quote, 0)
	limit, declared := route.NativeRunLimit(price.Unit)
	return declared && price.Micros > 0 && price.Micros <= limit
}

// dropCovered takes the formats a run already delivers out of the round.
func (s *Service) dropCovered(remaining map[string]bool, blocked map[string]string, candidate candidate) {
	for _, format := range candidate.providedFormats() {
		delete(remaining, format)
		delete(blocked, format)
	}
}

// noteBlocked names, for every format the candidate would have filled, why no
// automatic plan was started for it.
func (s *Service) noteBlocked(blocked map[string]string, remaining map[string]bool, candidate candidate, code string) {
	for _, format := range candidate.providedFormats() {
		if !remaining[format] {
			continue
		}
		if _, noted := blocked[format]; !noted {
			blocked[format] = code
		}
	}
}

// routeCandidates is one run of the route: every format of a per-format route
// that is still missing, or the single run that delivers everything the route
// provides.
func (s *Service) routeCandidates(task generation.Task, route autoRoute, remaining map[string]bool) []candidate {
	provided := route.providedFormats()
	if route.conversion.FormatParameter == "" {
		wanted := false
		for _, format := range provided {
			if remaining[format] {
				wanted = true
				break
			}
		}
		if !wanted {
			return nil
		}
		return []candidate{{
			conversion: route.conversion, offering: route.offering,
			key: planKey(task, route.offering, ""),
		}}
	}
	var result []candidate
	for _, format := range provided {
		if !remaining[format] {
			continue
		}
		result = append(result, candidate{
			conversion: route.conversion, offering: route.offering, format: format,
			key: planKey(task, route.offering, format),
		})
	}
	return result
}

// providedFormats is everything one run of the route can deliver.
func (r autoRoute) providedFormats() []string {
	if r.conversion.FormatParameter == "" {
		return r.conversion.Provides
	}
	formats := make([]string, 0, len(r.conversion.FormatValues))
	for format := range r.conversion.FormatValues {
		formats = append(formats, format)
	}
	sort.Strings(formats)
	return formats
}

// missingFormats names the formats the Task still has to deliver: no saved
// file, nothing a plan obtained, nothing the kernel is converting, and not
// skipped for its size (#1395).
func (s *Service) missingFormats(v view) []string {
	var missing []string
	for _, format := range s.schema.Formats {
		if _, own := v.own[format.ID]; own {
			continue
		}
		if _, got := v.obtained[format.ID]; got {
			continue
		}
		if _, pending := v.pending[format.ID]; pending || v.oversize[format.ID] {
			continue
		}
		missing = append(missing, format.ID)
	}
	return missing
}

// autoPolicyRevision is the revision of the route that would run first, so a
// record says what it planned under.
func (s *Service) autoPolicyRevision() string {
	for _, route := range s.autoRoutes() {
		if !route.paid {
			return route.offering.Revision
		}
	}
	return ""
}

// autoInflightPlans counts the platform's own plans that are still running.
func (s *Service) autoInflightPlans(ctx context.Context) (int, error) {
	counter, ok := s.plans.(interface {
		CountActiveByOrigin(context.Context, string) (int, error)
	})
	if !ok {
		return 0, nil
	}
	count, err := counter.CountActiveByOrigin(ctx, processing.OriginDelivery)
	if err != nil {
		return 0, wrap("count auto completion plans", err)
	}
	return count, nil
}

// autoDeadlinePassed reports whether the Schema's deadline for this record's
// first round has passed. The base is FirstRunAt, never NextRunAt: the scan
// interval refreshes the latter every round, which kept the deadline from ever
// arriving (#478).
func (s *Service) autoDeadlinePassed(record AutoCompletionRecord) bool {
	return s.deadlinePassed(record.FirstRunAt)
}

func (s *Service) deadlinePassed(since time.Time) bool {
	hours := s.schema.AutoCompletion.DeadlineHours
	return hours > 0 && !since.IsZero() && s.now().After(since.Add(time.Duration(hours)*time.Hour))
}

// scheduleAutoCompletion records a round that decides nothing yet.
func (s *Service) scheduleAutoCompletion(record AutoCompletionRecord, state, reason string) error {
	interval := time.Duration(s.schema.AutoCompletion.ScanIntervalMilliseconds) * time.Millisecond
	if interval <= 0 {
		interval = time.Minute
	}
	record.NextRunAt = s.now().Add(interval)
	return s.saveAutoCompletion(record, state, reason)
}

// scheduleSlotWait records a round that found every platform slot taken. It is
// looked at again after the Schema's slot-wait interval, not a whole scan
// interval, so a freed slot is taken within seconds (#510).
func (s *Service) scheduleSlotWait(record AutoCompletionRecord) error {
	record.NextRunAt = s.now().Add(s.slotWaitInterval())
	return s.saveAutoCompletion(record, AutoStatePending, autoReasonSlotWait)
}

// slotWaitInterval is the Schema's slot-wait interval; the scan interval stands
// in for a Schema that does not declare one (the loader rejects that).
func (s *Service) slotWaitInterval() time.Duration {
	interval := time.Duration(s.schema.AutoCompletion.SlotWaitIntervalMilliseconds) * time.Millisecond
	if interval <= 0 {
		interval = time.Duration(s.schema.AutoCompletion.ScanIntervalMilliseconds) * time.Millisecond
	}
	if interval <= 0 {
		interval = time.Minute
	}
	return interval
}

// creditSlotWait moves the deadline's base later by the time the record has
// just spent waiting for a platform slot: the queue is the platform's, and its
// length must not be why a Task is given up (#510). The credit is at most two
// slot-wait intervals, so a reconciler that did not run at all (a stopped
// process) still lets the deadline arrive.
func (s *Service) creditSlotWait(record *AutoCompletionRecord) {
	if record.Reason != autoReasonSlotWait || record.FirstRunAt.IsZero() || record.UpdatedAt.IsZero() {
		return
	}
	waited := min(s.now().Sub(record.UpdatedAt), 2*s.slotWaitInterval())
	if waited > 0 {
		record.FirstRunAt = record.FirstRunAt.Add(waited)
	}
}

func (s *Service) saveAutoCompletion(record AutoCompletionRecord, state, reason string) error {
	record.State = state
	record.Reason = reason
	record.UpdatedAt = s.now()
	if record.FirstRunAt.IsZero() {
		// The first write is when the Task was first looked at. Every later
		// round keeps it, so the deadline is not pushed back by the scan
		// interval (#478).
		record.FirstRunAt = record.UpdatedAt
	}
	if s.autoCompletions == nil {
		return nil
	}
	if err := s.autoCompletions.SaveAutoCompletionRecord(context.Background(), record); err != nil {
		return wrap("save auto completion record", err)
	}
	return nil
}
