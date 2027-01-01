package modeldelivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// Status of one target format of a task.
type Status string

const (
	// StatusAvailable: a READY local file exists (on the task, or on the
	// task a finished completion plan produced).
	StatusAvailable Status = "available"
	// StatusObtainable: no file yet, but a declared Offering can produce it.
	StatusObtainable Status = "obtainable"
	// StatusConverting: a completion plan for it is queued or running.
	StatusConverting Status = "converting"
	// StatusUnavailable: no declared route can produce it.
	StatusUnavailable Status = "unavailable"
)

// Format is one row of the coverage projection.
type Format struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status Status `json:"status"`
	// TaskID and AssetID locate the READY file through the ordinary task
	// asset route. TaskID differs from the requested task when the file
	// came from a finished completion plan.
	TaskID    generation.TaskID  `json:"task_id,omitempty"`
	AssetID   generation.AssetID `json:"asset_id,omitempty"`
	MediaType string             `json:"media_type,omitempty"`
	Size      int64              `json:"size,omitempty"`
	// Conversion names the Offering that would produce it (obtainable and
	// converting).
	Conversion *Conversion `json:"conversion,omitempty"`
	Reason     string      `json:"reason,omitempty"`
	ReasonText string      `json:"reason_text,omitempty"`
	// Held marks a converting row that does not move by itself (#1337): its
	// plan is paused, or failed and only holds the format. The client then
	// stops reading the list again. No step says so when no route is usable.
	Held bool `json:"held,omitempty"`
	// LastRun is what became of the last conversion that was asked for this
	// obtainable format and did not deliver it (#1398); absent when there was
	// none. Its charge is this format's own: the step may convert others that
	// nothing was ever charged for.
	LastRun *LastRun `json:"last_run,omitempty"`
}

type Conversion struct {
	NativeQuote      *schema.NativeQuote   `json:"native_quote,omitempty"`
	OfferingID       generation.OfferingID `json:"offering_id"`
	ProviderID       string                `json:"provider_id"`
	ProviderName     string                `json:"provider_name"`
	EstimatedCredits int                   `json:"estimated_credits"`
	// CreditsMetered is the Offering's declaration that its provider bills in
	// credits; the UI shows the estimate only then.
	CreditsMetered bool `json:"credits_metered,omitempty"`
	// ProviderShortLabel is the Offering's provider_short_label. The formats
	// panel names a local conversion by it ("本地"): a local Offering's
	// provider_name only says what it does ("格式转换").
	ProviderShortLabel string `json:"provider_short_label,omitempty"`
}

// Step is one processing step the completion action needs. State is empty
// while no plan exists for it yet; otherwise it is the plan's state.
type Step struct {
	NativeQuote      *schema.NativeQuote   `json:"native_quote,omitempty"`
	OfferingID       generation.OfferingID `json:"offering_id"`
	Capability       generation.Capability `json:"capability"`
	ProviderID       string                `json:"provider_id"`
	ProviderName     string                `json:"provider_name"`
	Formats          []string              `json:"formats"`
	EstimatedCredits int                   `json:"estimated_credits"`
	State            string                `json:"state,omitempty"`
	PlanID           string                `json:"plan_id,omitempty"`
	PlanVersion      int64                 `json:"plan_version,omitempty"`
	OfferingRevision string                `json:"offering_revision,omitempty"`
	Failure          string                `json:"failure,omitempty"`
	ResultTaskID     generation.TaskID     `json:"result_task_id,omitempty"`
	// ProviderShortLabel: see Conversion.ProviderShortLabel.
	ProviderShortLabel string `json:"provider_short_label,omitempty"`
	// ChargedCredits is set on a failed step whose provider already finished
	// and billed the run (#330): the delivery failed after the charge; or whose
	// provider job failed and itself reported a charge (#1363). Next to
	// PreviousFailure it is what that earlier run was charged (#1337).
	ChargedCredits int `json:"charged_credits,omitempty"`
	// ChargedAmount is the same charge of a run priced in its supplier's own
	// unit (#1081).
	ChargedAmount *schema.NativeAmount `json:"charged_amount,omitempty"`
	// Refetch is the free upstream refetch (#295) of a failed step's Task,
	// present when its provider finished the run.
	Refetch *StepRefetch `json:"refetch,omitempty"`
	// PreviousFailure is the plan failure of an earlier run of this step that
	// can be neither retried nor fetched again (#330): the step is offered
	// again as a new run, and the client says the last one did not finish.
	PreviousFailure string `json:"previous_failure,omitempty"`
	// RetryBlocked marks a failed step whose retry is not possible (an
	// ambiguous submission: the provider may already have the run, so a new
	// one could charge twice). The client offers no retry for it.
	RetryBlocked bool `json:"retry_blocked,omitempty"`
	// CanceledRun is the canceled run a paused step would repeat when it is
	// continued, present when that run was, or may have been, charged (#1398).
	CanceledRun *LastRun `json:"canceled_run,omitempty"`
}

// StepRefetch tells the client whether the failed step's already charged
// result can be fetched again for free, and which refetch Task exists.
type StepRefetch struct {
	Eligible bool              `json:"eligible"`
	Reason   string            `json:"reason,omitempty"`
	TaskID   generation.TaskID `json:"task_id,omitempty"`
	State    string            `json:"state,omitempty"`
	// Failed counts refetches that failed or were canceled.
	Failed int `json:"failed,omitempty"`
	// Formats are the step's formats the refetch can deliver, set when the run
	// was a direct conversion that may not cover the whole step (#1345); absent
	// means all of them.
	Formats []string `json:"formats,omitempty"`
}

// Coverage is the format coverage projection of one 3D task.
type Coverage struct {
	PriceTotals []schema.NativeAmount `json:"price_totals,omitempty"`
	TaskID      generation.TaskID     `json:"task_id"`
	// OwnerID is the task's owner, so the HTTP layer can keep the owner's
	// charge and plan facts from another reader (#1363). It is not published.
	OwnerID generation.OwnerID `json:"-"`
	// Applicable is false for tasks that are not finished 3D model tasks;
	// the lists are then empty.
	Applicable bool     `json:"applicable"`
	Formats    []Format `json:"formats"`
	Steps      []Step   `json:"steps"`
	// CompletionCredits is the estimate of the steps the completion action
	// would start now; CanComplete is false when there are none.
	CompletionCredits int  `json:"completion_credits"`
	CanComplete       bool `json:"can_complete"`
	// CompletionCharge says that the completion action would convert a format
	// an earlier run was, or may have been, charged for (#1398).
	CompletionCharge Charge `json:"completion_charge,omitempty"`
	// ArchiveAvailable reports whether the task has saved model files that
	// fit the Schema's archive entry and byte bounds, so the one-click ZIP
	// can be prepared instead of answering 413.
	ArchiveAvailable bool `json:"archive_available"`
	// PostSuccessProgress is how far the formats the task is converting itself
	// have come (#462): Done of Total. A task with no post-success format work
	// (nothing requested, or an Offering frozen before the mixed shape) has
	// none, so the field is absent rather than 0/0.
	PostSuccessProgress *FormatProgress `json:"post_success_progress,omitempty"`
}

// FormatProgress counts the task's own post-success formats.
type FormatProgress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// candidate is one concrete way a conversion Offering can run for a task:
// either all provided formats in one run, or a single format.
type candidate struct {
	conversion catalog.ModelConversionSchema
	offering   generation.Offering
	// format is empty when one run delivers everything the conversion provides.
	format string
	key    string
}

func (c candidate) provides(format string) bool {
	if c.format != "" {
		return c.format == format
	}
	for _, provided := range c.conversion.Provides {
		if provided == format {
			return true
		}
	}
	return false
}

// providedFormats is everything one run of this candidate produces: the single
// format of a per-format run, or the whole Provides list of a run that delivers
// them together.
func (c candidate) providedFormats() []string {
	if c.format != "" {
		return []string{c.format}
	}
	return c.conversion.Provides
}

// overlapsPending reports whether this run also produces a format the task
// still owes as a post-success resource slot (#459). The admission decides on
// the whole run (admitPendingDelivery compares the run's format set with those
// slots), so such a run is refused whatever single format a row asks for: the
// coverage must not offer it as obtainable for one format while the run it
// would start is rejected (#473).
func (c candidate) overlapsPending(pending map[string]generation.ResourceState) bool {
	for _, provided := range c.providedFormats() {
		if _, owed := pending[provided]; owed {
			return true
		}
	}
	return false
}

// planKey is deterministic in (task, Offering revision, format) so a repeated
// request finds the plan it already created instead of paying twice.
func planKey(task generation.Task, offering generation.Offering, format string) string {
	if format == "" {
		format = "all"
	}
	return fmt.Sprintf("format-completion:%s:%s:%s:%s", task.ID, offering.ID, offering.Revision, format)
}

// candidates lists every conversion run that exists for the task in the
// current catalog, in the Schema's priority order.
func (s *Service) candidates(task generation.Task) []candidate {
	var result []candidate
	for _, conversion := range s.schema.Conversions {
		offering, exists := s.gateway.Offering(generation.OfferingID(conversion.OfferingID))
		if !exists {
			continue
		}
		if len(conversion.Provides) > 0 {
			result = append(result, candidate{conversion: conversion, offering: offering, key: planKey(task, offering, "")})
		}
		formats := make([]string, 0, len(conversion.FormatValues))
		for format := range conversion.FormatValues {
			formats = append(formats, format)
		}
		sort.Strings(formats)
		for _, format := range formats {
			result = append(result, candidate{conversion: conversion, offering: offering, format: format, key: planKey(task, offering, format)})
		}
	}
	return result
}

type obtained struct {
	asset generation.Asset
	task  generation.Task
}

// view is everything read about one task: its own classified files, the files
// of finished completion plans and every completion plan found for it.
type view struct {
	task     generation.Task
	assets   []generation.Asset
	own      map[string]generation.Asset
	rest     []generation.Asset
	obtained map[string]obtained
	plans    map[string]processing.Plan
	// active maps a format to a completion plan that is still going to
	// produce it (PENDING, RUNNING or PAUSED), whatever Offering revision it
	// was created under. A paused plan counts: resuming it charges.
	active map[string]processing.Plan
	// refetch holds, per failed plan ID, the refetch view of its step Task
	// when its provider finished the run (#330) or reported a charge (#1363).
	refetch map[string]generation.RefetchEligibility
	// keys maps a candidate's base plan key to the key its current plan lives
	// under: a failed plan that can be neither retried nor fetched again gives
	// its formats back, and the next run takes a key derived from it (#330).
	keys map[string]string
	// previous holds, per current key, the last plan that was given up: a failed
	// one, or one that finished without every file it was asked for (#1398); or
	// a charged run of an earlier revision that did not deliver (#1337).
	previous map[string]processing.Plan
	// inFlight maps a format to a declared conversion the Agent started
	// directly and that has not finished. No second run may be started for it.
	inFlight map[string]generation.Task
	// paused marks the formats a plan of several steps that waits for a person
	// converts. Like charged it is for the automatic completion alone, and only
	// holdAutoPayments fills it.
	paused map[string]bool
	// charged marks the formats an earlier run was, or may have been, charged
	// for and did not deliver (#478, #1337, #1345): the automatic completion
	// pays for none of them again, by whatever route. For it alone,
	// holdAutoPayments adds what else it must not pay for.
	charged map[string]bool
	// lastCharge maps a format to what the newest directly started conversion
	// that was, or may have been, charged for it and did not deliver it cost
	// (#1345), or else a failed plan that no step shows (#1398): the row that
	// offers the format again names it.
	lastCharge map[string]directCharge
	// unconfirmed holds the IDs of the failed plans that may have been charged:
	// their outcome is unknown (ambiguousPlan).
	unconfirmed map[string]bool
	// planTasks are the Tasks the completion plans of this source run now: their
	// charges are read with the plan, not as direct conversions.
	planTasks map[generation.TaskID]bool
	// pending maps a format to the post-success resource slot the task still
	// owes (#459): the platform is converting it, so it is neither missing nor
	// obtainable. failed marks a format whose slot ended without a file
	// (failed/incomplete/abandoned/denied): it is missing, and it reads as a
	// failed conversion rather than one that never ran.
	pending map[string]generation.ResourceState
	failed  map[string]bool
	// oversize marks the formats the task did not save because their files are
	// too large (#1395). Converting them again would be paid for and give a file
	// of the same size: no route is planned for them, by a person or the
	// platform.
	oversize map[string]bool
	// err is a read that failed while collecting the view. A projection that
	// could not see an active conversion must fail before offering or starting
	// a paid run, never present the formats as unconverted.
	err error
	// chargeErr is a charge of a direct conversion that could not be read
	// (#1345). The platform pays for nothing meanwhile; the person reads that
	// the format may already have been charged for (#1398).
	chargeErr error
}

// key is the plan key the candidate's run lives under now.
func (v view) key(base string) string {
	if key, ok := v.keys[base]; ok {
		return key
	}
	return base
}

// maxPlanRenewals bounds how many given-up failed plans one candidate follows.
const maxPlanRenewals = 16

// renewedKey is the deterministic key of the run after a given-up plan, so a
// repeated request finds the run it already created instead of paying twice.
func renewedKey(base, failedPlanID string) string {
	return base + ":after:" + failedPlanID
}

func (s *Service) resolve(ctx context.Context, task generation.Task) view {
	v := view{task: task, assets: sortedAssets(task), obtained: map[string]obtained{}, plans: map[string]processing.Plan{}, active: map[string]processing.Plan{}, refetch: map[string]generation.RefetchEligibility{},
		keys: map[string]string{}, previous: map[string]processing.Plan{}, inFlight: map[string]generation.Task{},
		unconfirmed: map[string]bool{}, charged: map[string]bool{}, paused: map[string]bool{}, lastCharge: map[string]directCharge{}, planTasks: map[generation.TaskID]bool{},
		pending: map[string]generation.ResourceState{}, failed: map[string]bool{}, oversize: map[string]bool{}}
	for _, format := range OversizeFormats(s.schema, task) {
		v.oversize[format] = true
	}
	v.own, v.rest = s.classify(v.assets)
	s.recordResourceFormats(&v, task)
	known := map[string]bool{}
	var finished []processing.Plan
	for _, candidate := range s.candidates(task) {
		key := candidate.key
		for range maxPlanRenewals {
			plan, err := s.plans.Get(ctx, task.OwnerID, processing.PlanID(task.OwnerID, key))
			if err != nil {
				if !errors.Is(err, processing.ErrMissing) {
					s.logger.Warn("读取格式补齐计划失败", "task_id", task.ID, "error", err)
				}
				break
			}
			known[plan.ID] = true
			plan = s.completedPlan(ctx, task.OwnerID, plan)
			if s.givenUp(ctx, &v, plan) {
				v.previous[renewedKey(candidate.key, plan.ID)] = plan
				key = renewedKey(candidate.key, plan.ID)
				continue
			}
			// The plan holds its key, so its own route is not paid twice. Another
			// route could be: the platform pays for nothing while the charge
			// cannot be read (#1398).
			if err := s.record(ctx, &v, plan, candidate.format); err != nil && !generation.IsCode(err, generation.ErrNotFound) {
				v.chargeErr = fmt.Errorf("读取格式补齐计划 %s 的扣费记录: %w", plan.ID, err)
			}
			if s.finishedShort(ctx, v, plan, candidate.format) {
				finished = append(finished, plan)
				key = renewedKey(candidate.key, plan.ID)
				v.previous[key] = plan
				continue
			}
			v.plans[key] = plan
			break
		}
		if key != candidate.key {
			v.keys[candidate.key] = key
		}
	}
	// Plans created under another Offering revision have another key and are
	// not found above. They are found by what they convert, so a plan that is
	// still running keeps its formats "converting" and a finished one still
	// delivers its file; neither can be paid for a second time.
	var charged, ambiguous []processing.Plan
	if task.SessionID != "" {
		listed, err := s.plans.ListBySource(ctx, task.OwnerID, task.SessionID, task.ID)
		if err != nil {
			// The runs of earlier revisions are found only here: without them a
			// charged one would read as never converted (#1337).
			v.err = fmt.Errorf("列出格式补齐计划: %w", err)
			return v
		}
		for _, plan := range listed {
			// Only a completion plan names its own charge below. The conversion
			// step of a longer plan is read like a direct one (#1345).
			if _, completion := s.completionFormat(plan); completion {
				v.planTasks[plan.Steps[0].TaskID] = true
			}
			if known[plan.ID] || plan.OwnerID != task.OwnerID || plan.SourceTaskID != task.ID {
				continue
			}
			plan = s.completedPlan(ctx, task.OwnerID, plan)
			format, ok := s.completionFormat(plan)
			if !ok {
				continue
			}
			readErr := s.record(ctx, &v, plan, format)
			if plan.State == processing.Succeeded {
				finished = append(finished, plan)
				continue
			}
			// A failed run whose provider charged it, and whose result no refetch
			// delivered, stays what the format shows, whatever revision it ran
			// under (#1337).
			if refetch := v.refetch[plan.ID]; (refetch.ChargedCredits > 0 || refetch.ChargedAmount != nil || selfReportedCharge(refetch)) &&
				refetch.RefetchState != generation.TaskSucceeded {
				charged = append(charged, plan)
				continue
			}
			// While its charge cannot be read, the format is held. A run that
			// failed ambiguously (the provider may already have been paid and
			// may still deliver its format, #478) is not paid for again by the
			// platform, and a person converts the format again knowing that
			// (#1398). A run whose failure is definite and reports no charge
			// stays missing and convertible.
			if readErr != nil {
				s.hold(&v, plan, format)
			} else if s.ambiguousPlan(ctx, task, plan) {
				ambiguous = append(ambiguous, plan)
			}
		}
	}
	v.err = s.directConversions(ctx, &v)
	s.keepCharged(ctx, &v, charged)
	for _, plan := range ambiguous {
		s.keepPlanCharge(&v, plan)
	}
	s.nameUndelivered(ctx, &v, finished)
	return v
}

// finishedShort reports a finished plan that left a format it was asked for
// without a file and saves nothing any more (#1398). It gives its key up, so a
// person can convert the format again. A Task that cannot be read keeps it.
func (s *Service) finishedShort(ctx context.Context, v view, plan processing.Plan, format string) bool {
	if plan.State != processing.Succeeded || len(plan.Steps) == 0 || plan.Steps[len(plan.Steps)-1].TaskID == "" ||
		!v.lacksAny(s.requestedFormats(plan, format)) {
		return false
	}
	task, err := s.gateway.GetScoped(ctx, generation.OwnTasks(v.task.OwnerID), plan.Steps[len(plan.Steps)-1].TaskID)
	if err != nil {
		return generation.IsCode(err, generation.ErrNotFound)
	}
	return len(PendingResourceFormats(s.schema, task)) == 0
}

// nameUndelivered marks the formats a finished run was charged for and never
// delivered (#1337, #1398): its Task succeeds before its files are saved
// (#462), and a save can fail. Such a run can be neither retried nor fetched,
// so the format is offered as a new run that names the earlier charge, and the
// automatic completion does not pay for it. A later run under the same
// conversion does not hide that charge.
func (s *Service) nameUndelivered(ctx context.Context, v *view, finished []processing.Plan) {
	reader, ok := s.gateway.(RefetchReader)
	if !ok {
		return
	}
	for _, plan := range finished {
		format, _ := s.completionFormat(plan)
		var missing []string
		for _, requested := range s.requestedFormats(plan, format) {
			if v.lacksAny([]string{requested}) {
				missing = append(missing, requested)
			}
		}
		if plan.Steps[0].TaskID == "" || len(missing) == 0 {
			continue
		}
		for _, candidate := range s.candidates(v.task) {
			if candidate.offering.ID != plan.Steps[0].OfferingID || candidate.format != format {
				continue
			}
			key := v.key(candidate.key)
			_, newer := v.plans[key]
			if named, exists := v.previous[key]; exists && named.ID != plan.ID {
				newer = true
			}
			charge, err := reader.RefetchEligibility(ctx, v.task.OwnerID, plan.Steps[0].TaskID)
			if generation.IsCode(err, generation.ErrNotFound) {
				// The person deleted the finished conversion: holding its formats
				// would keep them converting for good.
				break
			}
			switch {
			case err != nil:
				s.logger.Warn("读取已结束转换的扣费记录失败", "task_id", plan.Steps[0].TaskID, "error", err)
				v.chargeErr = fmt.Errorf("读取已结束的格式转换任务 %s 的扣费记录: %w", plan.Steps[0].TaskID, err)
				if !newer {
					s.hold(v, plan, format)
				} else if !s.freeOfCharge(plan) {
					v.keepCharge(missing, directCharge{taskID: plan.Steps[0].TaskID, unconfirmed: true})
				}
			case charge.ChargedCredits > 0 || charge.ChargedAmount != nil || !s.freeOfCharge(plan):
				v.refetch[plan.ID] = charge
				v.markCharged(missing)
				v.keepCharge(missing, v.planCharge(plan))
				if !newer {
					v.previous[key] = plan
				}
			default:
				// It cost nothing, but it is no format that was never converted.
				for _, id := range missing {
					v.failed[id] = true
				}
			}
			break
		}
	}
}

// lacksAny reports whether one of the formats has no file yet and is not being
// saved by a conversion.
func (v view) lacksAny(formats []string) bool {
	for _, format := range formats {
		_, saving := v.inFlight[format]
		if !hasAsset(v.own, format) && !hasObtained(v.obtained, format) && !saving {
			return true
		}
	}
	return false
}

// markCharged records formats that were paid for and not delivered.
func (v view) markCharged(formats []string) {
	for _, format := range formats {
		v.charged[format] = true
	}
}

// keepCharged puts failed runs that were charged under another Offering
// revision where the current run of the same conversion would be (#1337), so
// the step says what was charged, offers the free refetch or the retry that
// charges again, and nothing pays for the formats as if they had never run. A
// run that is still going or the current revision's own plan comes first; so
// does, among several charged runs, one that can be fetched for free. A run
// that asked for only some of the conversion's formats is not what a retry of
// the step would have to run, so it is only named on the new run, unless its
// result can be fetched for free. One that no step can show (its route is
// retired, say) is named on the rows of its formats.
func (s *Service) keepCharged(ctx context.Context, v *view, charged []processing.Plan) {
	sort.SliceStable(charged, func(i, j int) bool {
		return refetchOpen(v.refetch[charged[i].ID]) && !refetchOpen(v.refetch[charged[j].ID])
	})
	candidates := s.candidates(v.task)
	for _, plan := range charged {
		format, _ := s.completionFormat(plan)
		provided, requested := s.planFormats(plan, format), s.requestedFormats(plan, format)
		if !v.lacksAny(requested) {
			continue
		}
		s.keepPlanCharge(v, plan)
		if _, active := lockingPlan(*v, plannedStep{formats: provided}); active {
			continue
		}
		for _, candidate := range candidates {
			if candidate.offering.ID != plan.Steps[0].OfferingID || candidate.format != format {
				continue
			}
			key := v.key(candidate.key)
			if _, exists := v.plans[key]; exists {
				break
			}
			whole := len(requested) == len(provided) || refetchOpen(v.refetch[plan.ID])
			if whole && !s.givenUp(ctx, v, plan) {
				v.plans[key] = plan
			} else if _, exists := v.previous[key]; !exists {
				v.previous[key] = plan
			}
			break
		}
	}
}

// keepPlanCharge records for the formats a failed plan was asked for that it
// was, or may have been, charged.
func (s *Service) keepPlanCharge(v *view, plan processing.Plan) {
	format, _ := s.completionFormat(plan)
	requested := s.requestedFormats(plan, format)
	if !v.lacksAny(requested) {
		return
	}
	v.markCharged(requested)
	v.keepCharge(requested, v.planCharge(plan))
}

// planCharge is what a failed plan's last run was charged, or that it may have
// been; the zero charge when it cost nothing.
func (v view) planCharge(plan processing.Plan) directCharge {
	charge := directCharge{failed: plan.State == processing.Failed}
	if len(plan.Steps) > 0 {
		charge.taskID = plan.Steps[len(plan.Steps)-1].TaskID
	}
	if refetch, charged := v.refetch[plan.ID]; charged {
		charge.charged, charge.fetch = true, refetchOpen(refetch)
		charge.credits, charge.amount = refetch.ChargedCredits, refetch.ChargedAmount
		return charge
	}
	charge.unconfirmed = v.unconfirmed[plan.ID]
	return charge
}

// requestedFormats is planFormats without the formats the plan's own input left
// out: a conversion the Agent planned may ask for only some of them.
func (s *Service) requestedFormats(plan processing.Plan, candidateFormat string) []string {
	formats := s.planFormats(plan, candidateFormat)
	if candidateFormat != "" || len(plan.Steps) == 0 {
		return formats
	}
	step := plan.Steps[len(plan.Steps)-1]
	offering, exists := s.gateway.Offering(step.OfferingID)
	if !exists {
		return formats
	}
	return s.withoutLeftOut(formats, offering, step.Input)
}

// withoutLeftOut drops the formats a conversion's input chose not to produce.
func (s *Service) withoutLeftOut(formats []string, offering generation.Offering, frozen json.RawMessage) []string {
	var input map[string]any
	if json.Unmarshal(frozen, &input) != nil {
		return formats
	}
	left := map[string]bool{}
	for _, output := range offering.Outputs {
		if output.RequestedWhen == nil {
			continue
		}
		// An input without the parameter takes its default selection.
		if _, chosen := input[output.RequestedWhen.Parameter]; !chosen || schema.ConditionMatches(*output.RequestedWhen, input) {
			continue
		}
		for _, format := range s.schema.PendingFormats(output.Role, output.Variant) {
			left[format] = true
		}
	}
	requested := make([]string, 0, len(formats))
	for _, format := range formats {
		if !left[format] {
			requested = append(requested, format)
		}
	}
	return requested
}

// hold keeps the formats of a failed plan converting, except those another
// plan already converts.
func (s *Service) hold(v *view, plan processing.Plan, candidateFormat string) {
	for _, format := range s.planFormats(plan, candidateFormat) {
		if _, taken := v.active[format]; !taken {
			v.active[format] = plan
		}
	}
}

// refetchOpen reports a charged result the client offers to fetch for free: it
// is eligible, and no refetch was started or has failed yet.
func refetchOpen(refetch generation.RefetchEligibility) bool {
	return refetch.Eligible && refetch.RefetchTaskID == "" && refetch.FailedRefetches == 0
}

// recordResourceFormats projects the task's post-success resource slots onto
// the formats they deliver (#459). A pending slot is a format the platform is
// already converting, so the Formats tab must not offer or start a second paid
// run for it. A slot that ended without a file (failed, incomplete, abandoned
// or denied) leaves the format missing, but marks it as a conversion that ran
// and failed rather than one that never ran.
//
// A READY slot needs no entry: the kernel only writes READY on local asset
// evidence, and the file is then classified as an asset above.
//
// A slot that has not delivered maps to every format its role and variant
// select, not to one of them: the saved bytes are what tells two containers of
// the same slot apart (converted.gltf is both the GLB and the glTF export), so
// until they land no single format can be named (#459).
func (s *Service) recordResourceFormats(v *view, task generation.Task) {
	for key, state := range task.Resources {
		role, scope, _, err := generation.ParseResourceStateKey(key)
		if err != nil {
			continue
		}
		formats := s.schema.PendingFormats(role, scope)
		if len(formats) == 0 {
			continue
		}
		switch state.State {
		case generation.ResourcePending:
			for _, format := range formats {
				if _, taken := v.pending[format]; !taken {
					v.pending[format] = state
				}
			}
		case generation.ResourceFailed, generation.ResourceIncomplete,
			generation.ResourceDenied, generation.ResourceAbandoned:
			for _, format := range formats {
				v.failed[format] = true
			}
		}
	}
}

// postSuccessProgress counts the formats the task is converting itself after
// success: the requested on-demand slots of its frozen Offering (the kernel
// leaves exactly those in the resource states), and how many of them already
// landed as a file. It reads the frozen declaration, not the live Catalog, so a
// Task keeps the formats it was accepted with.
func postSuccessProgress(task generation.Task) *FormatProgress {
	progress := &FormatProgress{}
	for _, output := range task.Offering.Outputs {
		// Only the #462 shape: an exact on-demand slot that exists because the
		// request selected it. A historical per-item slot (variant_from) is not
		// a task converting its own formats, so it is not counted.
		if output.Delivery != generation.AssetDeliveryOnDemand || output.Variant == "" || output.RequestedWhen == nil {
			continue
		}
		progress.Total++
		key := output.Role + "|" + output.Variant + "|"
		if state, declared := task.Resources[key]; declared && state.State == generation.ResourceReady {
			progress.Done++
		}
	}
	if progress.Total == 0 {
		return nil
	}
	return progress
}

// PendingResourceFormats names the formats a stored Task still owes as
// post-success resources (#459), sorted. It is the one Schema rule of this
// package for that question, not a second copy: the mapping is
// application.model_delivery.formats[].matches, read by the coverage
// projection, the guarded Task admission and the Agent's conversion route. A
// slot names every format it may fill until its bytes say otherwise.
func PendingResourceFormats(delivery catalog.ModelDeliverySchema, task generation.Task) []string {
	pending := map[string]bool{}
	for key, state := range task.Resources {
		if state.State != generation.ResourcePending {
			continue
		}
		role, scope, _, err := generation.ParseResourceStateKey(key)
		if err != nil {
			continue
		}
		for _, format := range delivery.PendingFormats(role, scope) {
			pending[format] = true
		}
	}
	result := make([]string, 0, len(pending))
	for format := range pending {
		result = append(result, format)
	}
	sort.Strings(result)
	return result
}

// OversizeFormats names the formats a succeeded Task did not save because their
// files are too large (#1395), mapped from its notice by the Schema's format
// matches. The coverage projection and the Agent's conversion route read it.
func OversizeFormats(delivery catalog.ModelDeliverySchema, task generation.Task) []string {
	var formats []string
	for _, variant := range generation.OversizeFormats(task) {
		formats = append(formats, delivery.PendingFormats(modelRole, variant)...)
	}
	return formats
}

// record records what one completion plan of the task contributes: the
// formats it is still going to deliver (active) or the file it delivered.
// candidateFormat is the single format of a per-format run, empty for a run
// that delivers every format it provides.
// completedPlan projects a single-step conversion plan as succeeded when its
// step Task already succeeded, even if the stored Plan was not written back.
// The Formats tab must not offer a retry or show a failure for delivered work;
// the Processing API keeps its own stored state, and Retry refuses a succeeded
// step Task. A failed Task without a local delivery completion is unchanged.
func (s *Service) completedPlan(ctx context.Context, owner generation.OwnerID, plan processing.Plan) processing.Plan {
	if plan.State != processing.Failed || len(plan.Steps) != 1 || plan.Steps[0].TaskID == "" {
		return plan
	}
	task, err := s.gateway.GetScoped(ctx, generation.OwnTasks(owner), plan.Steps[0].TaskID)
	if err != nil || task.State != generation.TaskSucceeded {
		return plan
	}
	plan.State = processing.Succeeded
	plan.Failure = ""
	return plan
}

// record adds to the view what one plan delivered, is delivering, or can still
// fetch. Its error is a failed read of whether a failed run was charged.
func (s *Service) record(ctx context.Context, v *view, plan processing.Plan, candidateFormat string) error {
	if activePlan(plan) {
		for _, format := range s.planFormats(plan, candidateFormat) {
			if _, taken := v.active[format]; !taken {
				v.active[format] = plan
			}
		}
		return nil
	}
	task := v.task
	if len(plan.Steps) == 0 || plan.Steps[len(plan.Steps)-1].TaskID == "" {
		s.markAmbiguous(ctx, v, plan, candidateFormat)
		return nil
	}
	resultID := plan.Steps[len(plan.Steps)-1].TaskID
	if plan.State == processing.Failed {
		// A failed run whose provider already finished can be fetched again
		// for free (#295). A refetch that is running keeps the formats
		// converting; one that delivered stands in for the failed run.
		refetch, ok, err := s.refetchOf(ctx, task.OwnerID, resultID)
		if !ok {
			if err == nil {
				s.markAmbiguous(ctx, v, plan, candidateFormat)
			}
			return err
		}
		v.refetch[plan.ID] = refetch
		if refetch.RefetchState != generation.TaskSucceeded && (refetch.ChargedCredits > 0 || refetch.ChargedAmount != nil ||
			selfReportedCharge(refetch) || !s.freeOfCharge(plan)) {
			// No other route is paid for them by the platform either (#1398).
			v.markCharged(s.requestedFormats(plan, candidateFormat))
		}
		switch {
		case refetch.RefetchTaskID == "":
			return nil
		case refetch.RefetchState == generation.TaskSucceeded:
			resultID = refetch.RefetchTaskID
		default:
			for _, format := range s.planFormats(plan, candidateFormat) {
				if _, taken := v.active[format]; !taken {
					v.active[format] = plan
				}
			}
			return nil
		}
	} else if plan.State != processing.Succeeded {
		return nil
	}
	result, err := s.gateway.GetScoped(ctx, generation.OwnTasks(task.OwnerID), resultID)
	if err != nil || result.State != generation.TaskSucceeded ||
		result.OwnerID != task.OwnerID || result.SessionID != task.SessionID {
		return nil
	}
	resultAssets := sortedAssets(result)
	if candidateFormat != "" {
		// A one-format run delivers one converted file; the run, not
		// the file's variant, says which format it is.
		for _, asset := range resultAssets {
			if (asset.Role == modelRole || asset.Role == convertedRole) && !s.isCompanion(asset) {
				s.keepObtained(v, candidateFormat, asset, result)
				break
			}
		}
		return nil
	}
	classified, _ := s.classify(resultAssets)
	for format, asset := range classified {
		s.keepObtained(v, format, asset, result)
	}
	return nil
}

// ambiguousPlan reports whether a failed plan's last step may already have been
// paid for: its provider may have finished, the submission is unknown, or the
// provider timed the job out and did not say whether it charged (#1360), so
// the format may still arrive upstream and must not be paid for a second time
// (#478). A step that failed for a definite reason, or whose failed Task proves
// it never charged, is not ambiguous; neither is a step with no Task to read,
// because then nothing was charged, nor one whose failed job reported its charge:
// that outcome is known, and refetchOf keeps it as a charged run (#1363).
func (s *Service) ambiguousPlan(ctx context.Context, task generation.Task, plan processing.Plan) bool {
	if plan.State != processing.Failed || len(plan.Steps) == 0 {
		return false
	}
	step := plan.Steps[len(plan.Steps)-1]
	if step.State != processing.Failed {
		return false
	}
	switch step.Failure {
	case processing.ReasonSubmitUnknown, processing.ReasonSubmitUnreconciled,
		processing.ReasonReconciledAbsent, processing.ReasonReconciledMismatch,
		processing.ReasonEndedUnverified:
		return true
	}
	if step.TaskID == "" {
		return false
	}
	result, err := s.gateway.GetScoped(ctx, generation.OwnTasks(task.OwnerID), step.TaskID)
	if err != nil || result.OwnerID != task.OwnerID {
		// The failed Task cannot be read, so it cannot be proved to have never
		// charged: hold the format rather than risk paying twice.
		return true
	}
	return result.Failure == nil || result.Failure.Ambiguous || result.Failure.ChargeUnconfirmed
}

// givenUp reports a failed plan that holds nothing any more (#330): its
// failed step failed for a reason that rules out a retry and is not an
// ambiguous submission (the source's original provider task expired, the
// source no longer fits, the submission was rejected before any charge), and
// its result can neither be fetched again for free nor is a refetch running
// or done. Such a plan would otherwise keep its key and leave the formats with
// no way to be obtained. So would an ambiguous failure, which no retry repeats:
// a new run could charge twice, so the platform makes none, and the person who
// starts one is told so (#1398).
func (s *Service) givenUp(ctx context.Context, v *view, plan processing.Plan) bool {
	if plan.State != processing.Failed {
		return false
	}
	final, ambiguous := false, false
	for _, step := range plan.Steps {
		if step.State != processing.Failed {
			continue
		}
		if !step.Retryable && !finalFailures[step.Failure] && s.ambiguousPlan(ctx, v.task, plan) {
			ambiguous = true
		} else if step.Retryable || !finalFailures[step.Failure] {
			return false
		}
		final = true
	}
	if !final {
		return false
	}
	if len(plan.Steps) > 0 {
		if taskID := plan.Steps[len(plan.Steps)-1].TaskID; taskID != "" {
			refetch, ok, err := s.refetchOf(ctx, v.task.OwnerID, taskID)
			if err != nil && !generation.IsCode(err, generation.ErrNotFound) {
				// Whether it was charged is unknown now: no new run is offered.
				return false
			}
			if ok {
				// The new run names what this one was charged (#1337).
				v.refetch[plan.ID] = refetch
				if refetch.RefetchTaskID != "" && refetch.RefetchState != generation.TaskFailed && refetch.RefetchState != generation.TaskCanceled ||
					refetchOpen(refetch) {
					return false
				}
			}
		}
	}
	if ambiguous {
		format, _ := s.completionFormat(plan)
		s.markAmbiguous(ctx, v, plan, format)
	}
	// Later runs under the renewed key must not hide what this one was, or may
	// have been, charged (#1398).
	if charge := v.planCharge(plan); charge.priced() || charge.rank() > 0 && !s.freeOfCharge(plan) {
		format, _ := s.completionFormat(plan)
		v.markCharged(s.requestedFormats(plan, format))
		v.keepCharge(s.requestedFormats(plan, format), charge)
	}
	return true
}

// markAmbiguous records a failed plan that may have been charged for the
// formats it was asked for. A free conversion costs nothing however it ended.
func (s *Service) markAmbiguous(ctx context.Context, v *view, plan processing.Plan, format string) {
	if s.ambiguousPlan(ctx, v.task, plan) && !s.freeOfCharge(plan) {
		v.unconfirmed[plan.ID] = true
		v.markCharged(s.requestedFormats(plan, format))
	}
}

// freeOfCharge reports a plan whose last step runs an Offering that never
// charges. One the Catalog no longer has may have charged.
func (s *Service) freeOfCharge(plan processing.Plan) bool {
	offering, exists := s.gateway.Offering(plan.Steps[len(plan.Steps)-1].OfferingID)
	return exists && !offering.CreditsMetered
}

// finalFailures are the plan failures after which the step can never run
// again as it was and nothing may have been submitted twice.
var finalFailures = map[string]bool{
	processing.ReasonSourceExpired:           true,
	processing.ReasonRetrySourceExpired:      true,
	processing.ReasonRetrySourceIncompatible: true,
	processing.ReasonSourceIncompatible:      true,
	processing.ReasonSubmitRejected:          true,
	processing.ReasonSourceOverLimit:         true,
	processing.ReasonDeliverySkipped:         true,
	processing.ReasonEnded:                   true,
}

// refetchOf reads the refetch view of a failed step Task. It reports false
// when the kernel offers no refetch reads or the provider never finished the
// run (nothing was charged and there is nothing to fetch), and the error when
// neither could be read. A job that failed and itself reported a charge has
// nothing to fetch either, but its view is kept for what it cost (#1363).
func (s *Service) refetchOf(ctx context.Context, owner generation.OwnerID, id generation.TaskID) (generation.RefetchEligibility, bool, error) {
	reader, ok := s.gateway.(RefetchReader)
	if !ok {
		return generation.RefetchEligibility{}, false, nil
	}
	refetch, err := reader.RefetchEligibility(ctx, owner, id)
	if err != nil {
		s.logger.Warn("读取格式补齐任务的重新取回状态失败", "task_id", id, "error", err)
		return generation.RefetchEligibility{}, false, err
	}
	if selfReportedCharge(refetch) {
		task, err := s.gateway.GetScoped(ctx, generation.OwnTasks(owner), id)
		if err != nil {
			s.logger.Warn("读取格式补齐任务的扣费标记失败", "task_id", id, "error", err)
			return generation.RefetchEligibility{}, false, err
		}
		if task.Failure == nil || !task.Failure.Charged {
			return generation.RefetchEligibility{}, false, nil
		}
	}
	return refetch, true, nil
}

// selfReportedCharge reports a view that refetchOf keeps only because the
// failed job itself reported a charge (Failure.Charged, #1329): there is no
// result to fetch, and its outcome is known, so the person may retry. The
// amount is the run's frozen price, absent when it had none.
func selfReportedCharge(refetch generation.RefetchEligibility) bool {
	return refetch.Reason == generation.RefetchNotApplicable && !refetch.Eligible
}

// stepRefetch projects a failed plan's refetch view onto its step.
func stepRefetch(out *Step, v view, plan processing.Plan) {
	if plan.State == processing.Failed {
		out.RetryBlocked = true
		for _, step := range plan.Steps {
			if step.State == processing.Failed && step.Retryable {
				out.RetryBlocked = false
			}
		}
	}
	refetch, ok := v.refetch[plan.ID]
	if !ok {
		return
	}
	out.ChargedCredits, out.ChargedAmount = refetch.ChargedCredits, refetch.ChargedAmount
	if selfReportedCharge(refetch) {
		return
	}
	out.Refetch = &StepRefetch{Eligible: refetch.Eligible, Reason: string(refetch.Reason), TaskID: refetch.RefetchTaskID, State: string(refetch.RefetchState), Failed: refetch.FailedRefetches}
}

// activePlan reports a plan that has not reached a final state.
func activePlan(plan processing.Plan) bool {
	return plan.State != processing.Succeeded && plan.State != processing.Failed
}

// planFormats lists the formats an active plan is going to deliver: the one
// format of a per-format run, or everything its conversion provides.
func (s *Service) planFormats(plan processing.Plan, candidateFormat string) []string {
	if candidateFormat != "" {
		return []string{candidateFormat}
	}
	if len(plan.Steps) == 0 {
		return nil
	}
	for _, conversion := range s.schema.Conversions {
		if conversion.OfferingID == string(plan.Steps[len(plan.Steps)-1].OfferingID) && len(conversion.Provides) > 0 {
			return conversion.Provides
		}
	}
	return nil
}

// completionFormat recognizes a plan as a format-completion plan by its single
// step: the Offering is a declared conversion and the step input carries the
// conversion's fixed input. The second result is the one format of a per-format
// run, empty for a run that delivers everything the conversion provides.
func (s *Service) completionFormat(plan processing.Plan) (string, bool) {
	if len(plan.Steps) != 1 {
		return "", false
	}
	step := plan.Steps[0]
	return s.conversionInput(step.OfferingID, step.Input)
}

// conversionInput recognizes a run of a declared conversion by its Offering
// and the conversion's fixed input (retired routes included). The first
// result is the one format of a per-format run.
func (s *Service) conversionInput(offering generation.OfferingID, raw json.RawMessage) (string, bool) {
	return ConversionInput(s.schema.Conversions, offering, raw)
}

// ConversionInput recognizes a declared format conversion run by its Offering
// and frozen fixed input (retired routes included). The first result is the
// one format of a per-format run.
func ConversionInput(conversions []catalog.ModelConversionSchema, offering generation.OfferingID, raw json.RawMessage) (string, bool) {
	var input map[string]json.RawMessage
	if err := json.Unmarshal(raw, &input); err != nil {
		return "", false
	}
	for _, conversion := range conversions {
		if conversion.OfferingID != string(offering) {
			continue
		}
		var fixed map[string]json.RawMessage
		if len(conversion.Input) > 0 && json.Unmarshal(conversion.Input, &fixed) != nil {
			continue
		}
		matches := true
		for name, value := range fixed {
			if !jsonEqual(input[name], value) {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		if conversion.FormatParameter != "" {
			if raw, present := input[conversion.FormatParameter]; present {
				for format, value := range conversion.FormatValues {
					if encoded, _ := json.Marshal(value); jsonEqual(raw, encoded) {
						return format, true
					}
				}
				return "", false
			}
		}
		if len(conversion.Provides) > 0 {
			return "", true
		}
	}
	return "", false
}

func jsonEqual(left, right json.RawMessage) bool {
	var a, b any
	if json.Unmarshal(left, &a) != nil || json.Unmarshal(right, &b) != nil {
		return false
	}
	return reflect.DeepEqual(a, b)
}

func (s *Service) keepObtained(v *view, format string, asset generation.Asset, from generation.Task) {
	if _, own := v.own[format]; own {
		return
	}
	if _, taken := v.obtained[format]; taken {
		return
	}
	v.obtained[format] = obtained{asset: asset, task: from}
}

// isCompanion reports files that only accompany an OBJ (material library and
// textures); they are never a format of their own.
func (s *Service) isCompanion(asset generation.Asset) bool {
	object := s.schema.Archive.ObjPackage
	return matchesAsset(object.Material, asset) || matchesAsset(object.Textures, asset)
}

type plannedStep struct {
	candidate   candidate
	sourceAsset generation.Asset
	input       json.RawMessage
	credits     int
	quote       *schema.NativeQuote
	formats     []string
}

// planSteps decides, per missing format and in Schema order, the first
// conversion whose Offering is available and whose input contract accepts the
// task. One run that provides several missing formats is planned once. The
// reason of an unplanned format is that of the first enabled route that fails;
// with no enabled route it is no_route.
func (s *Service) planSteps(ctx context.Context, task generation.Task, v view, missing []string) ([]plannedStep, map[string]string) {
	reasons := map[string]string{}
	var steps []plannedStep
	covered := map[string]bool{}
	blocked := s.capabilityIn(task.Capability, s.schema.BlockedCapabilities) || task.SessionID == ""
	candidates := s.candidates(task)
	// Reuse only within this analysis; a later request rechecks actual bytes.
	type checkedCandidate struct {
		step plannedStep
		code string
	}
	checked := map[string]checkedCandidate{}
	for _, format := range missing {
		if covered[format] {
			continue
		}
		if _, converting := v.inFlight[format]; converting {
			// A direct conversion already runs for it; no plan may start.
			covered[format] = true
			continue
		}
		if blocked {
			if task.SessionID == "" {
				reasons[format] = reasonSourceIncompatible
			} else {
				reasons[format] = reasonSourceBlocked
			}
			continue
		}
		firstFailure := ""
		chosen := false
		for _, candidate := range candidates {
			// A Schema-disabled Offering is no route at all: it neither plans
			// a step nor names the reason. Otherwise its offering_unavailable
			// would mask why the routes that do exist cannot take this source.
			// Existing plans under it are still found through candidates().
			// A retired route only recognizes plans made under it (#330).
			if !candidate.provides(format) || !candidate.offering.Enabled || candidate.conversion.Retired {
				continue
			}
			// A run that also produces a format the task still owes cannot be
			// admitted (#459): the plan built for it is refused as a duplicate
			// of the delivery already in flight, whatever one missing format
			// this row is about. It is no route now, and the format reads as
			// converting — the same source as the admission side (#473).
			if candidate.overlapsPending(v.pending) {
				if firstFailure == "" {
					firstFailure = reasonConverting
				}
				continue
			}
			check, exists := checked[candidate.key]
			if !exists {
				check.step, check.code = s.buildStep(ctx, task, v, candidate)
				checked[candidate.key] = check
			}
			step, code := check.step, check.code
			if code != "" {
				// A route that refuses the file for its size names the source
				// ("超过转换服务接受的上限"), while source_incompatible is the
				// generic answer of every route that did not match. The concrete
				// one is what the person needs to read.
				if firstFailure == "" || firstFailure == reasonSourceIncompatible && code == reasonSourceTooLarge {
					firstFailure = code
				}
				continue
			}
			step.candidate.key = v.key(candidate.key)
			for _, provided := range missing {
				if candidate.provides(provided) && !covered[provided] {
					step.formats = append(step.formats, provided)
					covered[provided] = true
				}
			}
			steps = append(steps, step)
			chosen = true
			break
		}
		if !chosen {
			if firstFailure == "" {
				firstFailure = reasonNoRoute
			}
			reasons[format] = firstFailure
		}
	}
	return steps, reasons
}

func (s *Service) buildStep(ctx context.Context, task generation.Task, v view, candidate candidate) (plannedStep, string) {
	offering := candidate.offering
	if !offering.Enabled || !s.gateway.OfferingAvailable(offering.ID) {
		return plannedStep{}, reasonOfferingUnavailable
	}
	var source generation.Asset
	found := false
	for _, format := range candidate.conversion.SourceFormats {
		if asset, exists := s.conversionSource(v.assets, format); exists {
			source, found = asset, true
			break
		}
	}
	if !found {
		return plannedStep{}, reasonSourceIncompatible
	}
	binding, err := generation.BindModelSource(offering, task, source.ID, nil)
	if err != nil {
		if errors.Is(err, generation.ErrSourceExpired) {
			return plannedStep{}, reasonSourceExpired
		}
		// The Offering's own source bound is the route's limit, not a constant
		// of ours (Meshy Convert inlines at most 70 MiB, #457). A file over it
		// is a route that cannot take this source, and the row says so with a
		// reason instead of the generic "no route applies".
		if limit := sourceAssetMaxBytes(offering); limit > 0 && source.Size > limit {
			return plannedStep{}, reasonSourceTooLarge
		}
		return plannedStep{}, reasonSourceIncompatible
	}
	input := map[string]json.RawMessage{}
	if len(candidate.conversion.Input) > 0 {
		if err := json.Unmarshal(candidate.conversion.Input, &input); err != nil {
			return plannedStep{}, reasonSourceIncompatible
		}
	}
	if candidate.format != "" {
		value, _ := json.Marshal(candidate.conversion.FormatValues[candidate.format])
		input[candidate.conversion.FormatParameter] = value
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return plannedStep{}, reasonSourceIncompatible
	}
	// Existing plans already own their execution identity. Reads must not
	// recompute inputs for running/finished work or hide its recovery controls.
	_, existing := v.plans[v.key(candidate.key)]
	if !existing {
		for format := range v.active {
			if candidate.provides(format) {
				existing = true
				break
			}
		}
	}
	if !existing {
		input[binding.Parameter], _ = json.Marshal(binding.Value)
		validationInput, err := json.Marshal(input)
		if err != nil {
			return plannedStep{}, reasonSourceIncompatible
		}
		if err := s.gateway.ValidateOfferingInput(ctx, task.OwnerID, offering.ID, offering.Revision, validationInput); err != nil {
			if generation.IsCode(err, generation.ErrUnavailable) || generation.IsCode(err, generation.ErrInternal) || generation.IsCode(err, generation.ErrConflict) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return plannedStep{}, reasonOfferingUnavailable
			}
			return plannedStep{}, reasonSourceIncompatible
		}
	}
	credits, quote, err := conversionPrice(offering, encoded)
	if err != nil {
		return plannedStep{}, reasonOfferingUnavailable
	}
	return plannedStep{candidate: candidate, sourceAsset: source, input: encoded, credits: credits, quote: quote}, ""
}

// conversionPrice is what one run of the Offering with this input costs.
func conversionPrice(offering generation.Offering, input json.RawMessage) (int, *schema.NativeQuote, error) {
	if offering.NativePricing != nil {
		quote, err := offering.DefaultNativeQuote(input)
		return 0, quote, err
	}
	return offering.EstimateTotalCredits(input), nil, nil
}

type analysis struct {
	err      error
	coverage Coverage
	view     view
	steps    []plannedStep
	// fetchable marks, per step, one without a run of its own whose every
	// format can be fetched for free (#1345): completing all formats does not
	// pay for it again; its rows offer the refetch.
	fetchable []bool
}

func (s *Service) analyze(ctx context.Context, task generation.Task) analysis {
	result := analysis{coverage: Coverage{
		TaskID: task.ID, Formats: []Format{}, Steps: []Step{},
	}}
	if task.State == generation.TaskSucceeded {
		result.view = s.resolve(ctx, task)
		if result.view.err != nil {
			// A failed read may hide an active conversion. Fail the whole
			// projection before Complete can start a second paid run.
			result.err = result.view.err
			return result
		}
		result.coverage.ArchiveAvailable = s.archiveFits(result.view)
		result.coverage.PostSuccessProgress = postSuccessProgress(task)
	}
	if !s.capabilityIn(task.Capability, s.schema.Capabilities) || task.State != generation.TaskSucceeded {
		return result
	}
	result.coverage.Applicable = true
	v := result.view
	var missing []string
	for _, format := range s.schema.Formats {
		_, own := v.own[format.ID]
		_, got := v.obtained[format.ID]
		_, converting := v.pending[format.ID]
		if !own && !got && !converting && !v.oversize[format.ID] {
			missing = append(missing, format.ID)
		}
	}
	steps, reasons := s.planSteps(ctx, task, v, missing)
	result.steps = steps
	stepOf := map[string]int{}
	for index, step := range steps {
		for _, format := range step.formats {
			stepOf[format] = index
		}
	}
	var price schema.PriceAccumulator
	result.fetchable = make([]bool, len(steps))
	runs := map[string]*LastRun{}
	for index, step := range steps {
		if plan, exists := v.plans[step.candidate.key]; exists && plan.State == processing.Failed && len(plan.Steps) > 0 {
			// A retry runs the plan's own input, which may carry billed options
			// the conversion does not (#1337): the step and its rows show that price.
			credits, quote, err := conversionPrice(step.candidate.offering, plan.Steps[len(plan.Steps)-1].Input)
			if err == nil {
				step.credits, step.quote = credits, quote
				steps[index] = step
			}
		}
		fetchable := true
		for _, format := range step.formats {
			runs[format] = s.lastRun(v, step, format)
			fetchable = fetchable && runs[format].fetchable()
		}
		out := Step{
			OfferingID: step.candidate.offering.ID, Capability: step.candidate.offering.Capability,
			ProviderID:   step.candidate.offering.ProviderID,
			ProviderName: step.candidate.offering.ProviderName, ProviderShortLabel: step.candidate.offering.ProviderShortLabel,
			Formats:          step.formats,
			EstimatedCredits: step.credits, NativeQuote: step.quote, OfferingRevision: step.candidate.offering.Revision,
		}
		if plan, exists := v.plans[step.candidate.key]; exists {
			out.State, out.PlanID, out.PlanVersion, out.Failure = plan.State, plan.ID, plan.Version, plan.Failure
			if len(plan.Steps) > 0 {
				out.ResultTaskID = plan.Steps[len(plan.Steps)-1].TaskID
				out.OfferingRevision = plan.Steps[len(plan.Steps)-1].Revision
				out.NativeQuote = plan.Steps[len(plan.Steps)-1].NativeQuote
				out.EstimatedCredits = plan.Steps[len(plan.Steps)-1].EstimatedCredits
			}
			if plan.State == processing.Failed {
				// The plan may have run under an earlier revision (#1337). A retry
				// runs under the live Offering at its price, and is accepted only
				// when it names that revision.
				out.OfferingRevision = step.candidate.offering.Revision
				out.EstimatedCredits, out.NativeQuote = step.credits, step.quote
			}
			stepRefetch(&out, v, plan)
			out.CanceledRun = s.canceledStep(ctx, task.OwnerID, plan)
			if plan.State == processing.Failed {
				nameDirectCharge(&out, v, step.candidate.offering.CreditsMetered)
			}
		} else if plan, locked := lockingPlan(v, step); locked {
			// The Offering revision changed while a plan for these formats is
			// still going: that plan, not a new one, is what the user waits for.
			out.State, out.PlanID, out.PlanVersion, out.Failure = plan.State, plan.ID, plan.Version, plan.Failure
			if len(plan.Steps) > 0 {
				out.ResultTaskID = plan.Steps[len(plan.Steps)-1].TaskID
				out.OfferingRevision = plan.Steps[len(plan.Steps)-1].Revision
				out.NativeQuote = plan.Steps[len(plan.Steps)-1].NativeQuote
				out.EstimatedCredits = plan.Steps[len(plan.Steps)-1].EstimatedCredits
			}
			stepRefetch(&out, v, plan)
			// A failed plan that holds its formats may have been charged, or its
			// charge cannot be read (#1337): no retry at an ordinary price.
			out.RetryBlocked = plan.State == processing.Failed
			out.CanceledRun = s.canceledStep(ctx, task.OwnerID, plan)
		} else {
			if previous, renewed := v.previous[step.candidate.key]; renewed && previous.Failure != processing.ReasonDeliverySkipped {
				out.PreviousFailure = previous.Failure
				out.ChargedCredits, out.ChargedAmount = v.refetch[previous.ID].ChargedCredits, v.refetch[previous.ID].ChargedAmount
			}
			nameDirectCharge(&out, v, step.candidate.offering.CreditsMetered)
			result.fetchable[index] = fetchable
			if !fetchable {
				// A conversion that charges nothing owes no line: next to a natively
				// priced one it would list the legacy bucket at 0 (#1081).
				if step.quote != nil || step.credits != 0 || step.candidate.offering.CreditsMetered {
					if e := price.Add(step.credits, step.quote); e != nil {
						result.err = e
						return result
					}
				}
				result.coverage.CompletionCredits = price.Legacy
				result.coverage.CanComplete = true
				// This run converts every format of the step, also one that could
				// be fetched for free.
				for _, format := range step.formats {
					if run := runs[format]; run != nil && result.coverage.CompletionCharge != ChargeConfirmed && run.Charge != "" {
						result.coverage.CompletionCharge = run.Charge
					}
				}
			}
		}
		result.coverage.Steps = append(result.coverage.Steps, out)
	}
	var totalErr error
	result.coverage.PriceTotals, totalErr = price.Totals()
	if totalErr != nil {
		result.err = totalErr
		return result
	}
	for _, format := range s.schema.Formats {
		row := Format{ID: format.ID, Label: format.Label}
		switch {
		case hasAsset(v.own, format.ID):
			asset := v.own[format.ID]
			row.Status, row.TaskID, row.AssetID, row.MediaType, row.Size = StatusAvailable, task.ID, asset.ID, s.formatMediaType(asset), asset.Size
		case hasObtained(v.obtained, format.ID):
			got := v.obtained[format.ID]
			row.Status, row.TaskID, row.AssetID, row.MediaType, row.Size = StatusAvailable, got.task.ID, got.asset.ID, s.formatMediaType(got.asset), got.asset.Size
		default:
			if plan, converting := v.active[format.ID]; converting {
				// An active plan converts it, whatever revision it was created
				// under, so it can neither be started again nor shown as obtainable.
				row.Status, row.Reason, row.Conversion = StatusConverting, reasonConverting, s.activeConversion(plan)
				refetch := v.refetch[plan.ID]
				row.Held = plan.State == processing.Paused || plan.State == processing.Failed &&
					(refetch.RefetchTaskID == "" || refetch.RefetchState == generation.TaskSucceeded)
				break
			}
			if converting, running := v.inFlight[format.ID]; running {
				// The Agent started the same declared conversion directly; it
				// has no plan to read, and a second run would charge twice.
				row.Status, row.Reason, row.Conversion = StatusConverting, reasonConverting, s.conversionOfTask(converting)
				break
			}
			if _, pending := v.pending[format.ID]; pending {
				// The task itself is still converting this format as a
				// post-success resource (#457): the platform is doing it, so the
				// row reads as converting and no second run is offered. Its
				// deadline is the kernel's, not a plan's.
				row.Status, row.Reason = StatusConverting, reasonConverting
				break
			}
			if v.oversize[format.ID] {
				row.Status, row.Reason = StatusUnavailable, reasonFormatOversize
				break
			}
			index, planned := stepOf[format.ID]
			if !planned {
				row.Status, row.Reason = StatusUnavailable, reasons[format.ID]
				break
			}
			step := steps[index]
			row.Conversion = &Conversion{
				OfferingID: step.candidate.offering.ID, ProviderID: step.candidate.offering.ProviderID,
				ProviderName: step.candidate.offering.ProviderName, ProviderShortLabel: step.candidate.offering.ProviderShortLabel,
				EstimatedCredits: step.credits, NativeQuote: step.quote,
				CreditsMetered: step.candidate.offering.CreditsMetered,
			}
			row.Status = StatusObtainable
			plan, exists := v.plans[step.candidate.key]
			switch {
			case !exists || plan.State == processing.Failed:
			case plan.State == processing.Succeeded:
				// The run finished without this format and still saves others, or
				// its Task cannot be read now.
				row.Status, row.Conversion, row.Reason = StatusUnavailable, nil, reasonConversionIncomplete
			default:
				row.Status, row.Reason = StatusConverting, reasonConverting
			}
			if row.Status == StatusObtainable {
				// A failed run, one given up for a new run, or a post-success
				// slot that ended without a file (#459) is not a format that was
				// never converted (#330).
				row.LastRun = runs[format.ID]
				switch {
				case row.LastRun == nil:
					row.Reason = reasonNotConverted
				case row.LastRun.Canceled:
					row.Reason = reasonConversionCanceled
				default:
					row.Reason = reasonConversionFailed
				}
			}
		}
		row.ReasonText = s.reasonText(row.Reason)
		result.coverage.Formats = append(result.coverage.Formats, row)
	}
	result.steps = steps
	return result
}

// deliversAny reports whether a planned step converts one of the formats.
func deliversAny(step plannedStep, formats []string) bool {
	for _, format := range step.formats {
		for _, wanted := range formats {
			if format == wanted {
				return true
			}
		}
	}
	return false
}

// lockingPlan returns the active plan that already converts one of the step's
// formats. Such a step is never started: it would convert that format twice.
func lockingPlan(v view, step plannedStep) (processing.Plan, bool) {
	for _, format := range step.formats {
		if plan, active := v.active[format]; active {
			return plan, true
		}
	}
	return processing.Plan{}, false
}

// activeConversion names the Offering an active plan runs, from the plan's own
// frozen step, so the user sees who converts and what it was estimated at.
func (s *Service) activeConversion(plan processing.Plan) *Conversion {
	if len(plan.Steps) == 0 {
		return nil
	}
	step := plan.Steps[len(plan.Steps)-1]
	offering, exists := s.gateway.Offering(step.OfferingID)
	if !exists {
		return nil
	}
	return &Conversion{
		OfferingID: offering.ID, ProviderID: offering.ProviderID,
		ProviderName: offering.ProviderName, ProviderShortLabel: offering.ProviderShortLabel,
		EstimatedCredits: step.EstimatedCredits, NativeQuote: step.NativeQuote,
		CreditsMetered: offering.CreditsMetered,
	}
}

func hasAsset(assets map[string]generation.Asset, id string) bool {
	_, exists := assets[id]
	return exists
}

func hasObtained(assets map[string]obtained, id string) bool {
	_, exists := assets[id]
	return exists
}

// Coverage projects the format coverage of a task visible to scope.
func (s *Service) Coverage(ctx context.Context, scope generation.TaskListScope, taskID generation.TaskID) (Coverage, error) {
	task, err := s.gateway.GetScoped(ctx, scope, taskID)
	if err != nil {
		return Coverage{}, err
	}
	state := s.analyze(ctx, task)
	state.coverage.OwnerID = task.OwnerID
	return state.coverage, state.err
}

// Complete starts the processing plans that fill the task's obtainable
// formats and returns the updated coverage. Each plan is idempotent: asking
// again returns the plans that already exist and never starts a second paid
// run. A format that an active plan already converts is never started again,
// even when the Offering revision changed since that plan was created (the
// revision is part of the plan key, so the key alone would not notice). With
// nothing left to start the result is ErrNothingToComplete (HTTP 409). Only
// the owner may complete a task.
//
// formats narrows the request to the steps that deliver at least one of the
// named formats (the row action of one format, #323). A step converts every
// format it provides in one run, so starting it from one row also converts
// the others of that step; the coverage lists them on the step. The plan key
// is the same as for the whole completion, so a row action and 补齐格式 never
// start the same run twice. No formats means every obtainable format.
func (s *Service) Complete(ctx context.Context, owner generation.OwnerID, taskID generation.TaskID, formats ...string) (Coverage, error) {
	task, err := s.gateway.GetScoped(ctx, generation.OwnTasks(owner), taskID)
	if err != nil {
		return Coverage{}, err
	}
	state := s.analyze(ctx, task)
	if state.err != nil {
		return Coverage{}, state.err
	}
	if !state.coverage.Applicable {
		return Coverage{}, ErrNotApplicable
	}
	started := 0
	for index, step := range state.steps {
		if len(formats) > 0 && !deliversAny(step, formats) {
			continue
		}
		if len(formats) == 0 && state.fetchable[index] {
			continue
		}
		if _, exists := state.view.plans[step.candidate.key]; exists {
			continue
		}
		if _, locked := lockingPlan(state.view, step); locked {
			continue
		}
		_, err := s.plans.Create(ctx, processing.CreateCommand{
			OwnerID: owner, IdempotencyKey: step.candidate.key, SessionID: task.SessionID,
			SourceTaskID: task.ID, SourceAssetID: step.sourceAsset.ID,
			Steps: []processing.StepRequest{{
				OfferingID:               step.candidate.offering.ID,
				ExpectedOfferingRevision: step.candidate.offering.Revision,
				Input:                    step.input,
			}},
		})
		if err != nil {
			return Coverage{}, wrap("create plan", err)
		}
		started++
	}
	if started == 0 {
		return Coverage{}, ErrNothingToComplete
	}
	state = s.analyze(ctx, task)
	return state.coverage, state.err
}
