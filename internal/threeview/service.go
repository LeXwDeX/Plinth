// Package threeview turns the runs of the three-view recipe into groups: one
// card with three views (slots) that the person starts one at a time, and one
// version in the version strip.
//
// It adds no new execution path. Every view is a step of a SkillRun and is
// started through the same checkpoints as any paid step: PrepareStep freezes
// its input, an ExecutionGrant is requested and approved by the session
// approval mode (or waits for a person), and SubmitStep creates the one Task.
// The group is a projection of those records and of the live Task state; the
// package keeps no state of its own.
//
// Continuing is explicit. The first view is started by the Agent tool; the
// other two start only when the person asks for them, one request each, so no
// credits are spent unattended and no background worker is needed. Starting is
// idempotent, because the step's identity is fixed by the run and the view. A
// view whose attempt ended without a result is retried on its own as the next
// attempt of the same step, with its own identity; the views that finished are
// not touched.
package threeview

import (
	"context"
	"errors"
	"hash/fnv"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/lineage"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

var (
	// ErrNotFound: the session, run or view is not the caller's or does not exist.
	ErrNotFound = errors.New("threeview: not found")
	// ErrConflict: the view cannot take this action now (it is already
	// running or done, or its failure may not be retried).
	ErrConflict = errors.New("threeview: view cannot take this action")
	// ErrSourceNotReady comes with ErrConflict when a view that this one is drawn
	// from is not finished, or was refused by the check (#1429).
	ErrSourceNotReady = errors.New("threeview: a source view is not accepted")
	// ErrInvalid: the request or the wiring is incomplete.
	ErrInvalid = errors.New("threeview: invalid request")
)

// Status is where one view stands. It is derived from the SkillRun ledger, the
// view's ExecutionGrant and its Task, which stay the only authorities.
type Status string

const (
	NotStarted       Status = "not_started"
	AwaitingApproval Status = "awaiting_approval"
	Denied           Status = "denied"
	Starting         Status = "starting"
	Running          Status = "running"
	Succeeded        Status = "succeeded"
	Failed           Status = "failed"
	Canceled         Status = "canceled"
	// Rejected is a finished picture the automatic consistency check refused
	// (#243). It can be retried alone; it does not complete the group.
	Rejected Status = "rejected"
)

// Action is what the person asks of one view.
type Action string

const (
	// Start continues the group with this view. Repeating it changes nothing.
	Start Action = "start"
	// Retry starts the next attempt of a view whose attempt ended without a
	// result. It names the attempt the person saw, so a repeat is harmless.
	Retry Action = "retry"
	// Replace puts a picture the person uploaded in place of the view (#65).
	// Repeating it with the same picture changes nothing.
	Replace Action = "replace"
)

// Slot is one view of a group. Its key is the view key the multiview image-to-3D
// Offering speaks (front, left, back, right, #65); a group made before that
// may hold another key (side), which no multiview step uses.
type Slot struct {
	PriceSource string                  `json:"price_source,omitempty"`
	NativeQuote *generation.NativeQuote `json:"native_quote,omitempty"`
	Key         string                  `json:"key"`
	Label       string                  `json:"label"`
	// Review is the automatic check's decision once the picture exists:
	// accepted or rejected (#243).
	Review string `json:"review,omitempty"`
	// ReviewReasons words why the automatic check refused a rejected view
	// (#691), from the findings stored with the rejection and the Schema's
	// three_view.consistency.reasons. Empty for every other status and for a
	// rejection stored without findings.
	ReviewReasons string `json:"review_reasons,omitempty"`
	// Optional: the group is complete without this view.
	Optional bool `json:"optional,omitempty"`
	// Sources are the views this one is drawn from, in the order they are sent
	// (#1429): the view starts only once each of them is finished and accepted, so
	// the card can name the one it waits for.
	Sources []string `json:"sources,omitempty"`
	// DisplayOnly: the view is only shown and never goes into a 3D step
	// (multiview.excluded_views, the perspective view, #1429). It makes no
	// four-view either.
	DisplayOnly bool `json:"display_only,omitempty"`
	// Requested: the group is asked for this view (#808): every required view,
	// and an optional view once it is past its approval and not given
	// up. The card and the version strip count with it.
	Requested bool `json:"requested"`
	// Replaced: OutputAssetID is an input asset the person put in place of
	// the generated picture; TaskID still names the generated attempt.
	Replaced bool   `json:"replaced,omitempty"`
	Status   Status `json:"status"`
	Attempt  int    `json:"attempt"`
	// TaskID is the Task of the current attempt, once it exists.
	TaskID string `json:"task_id,omitempty"`
	// OutputAssetID is the finished picture of the Task.
	OutputAssetID string `json:"output_asset_id,omitempty"`
	// RequestID is the approval the view waits for.
	RequestID string `json:"request_id,omitempty"`
	// Startable is true when "start" would begin or continue this view.
	Startable bool `json:"startable"`
	// Retryable is true when "retry" would start a new attempt.
	Retryable bool `json:"retryable"`
	// RetryMayChargeAgain is true when the failed attempt may have been charged:
	// the system does not resend it, only the person does (#1212).
	RetryMayChargeAgain bool `json:"retry_may_charge_again,omitempty"`
	// Refetch is set while a free refetch of a failed attempt holds the paid
	// retry (#1421): RefetchRunning, or RefetchDelivered with the fetched picture.
	Refetch          string `json:"refetch,omitempty"`
	RefetchTaskID    string `json:"refetch_task_id,omitempty"`
	RefetchedAssetID string `json:"refetched_asset_id,omitempty"`
	// EstimatedCredits is what one view of the group costs: read from a view
	// that has a Task, since every view runs the same Offering. It is shown on
	// the button that would start or retry a view. Zero when no view has
	// started yet.
	EstimatedCredits int `json:"estimated_credits,omitempty"`
	// CreditsMetered is the Offering's own declaration that its provider bills
	// in credits; the UI shows a cost only then.
	CreditsMetered bool `json:"credits_metered,omitempty"`
}

// ModelSource says which view a 3D model made from the front view alone uses.
type ModelSource struct {
	Slot string `json:"slot"`
	// Available is true once that view finished.
	Available bool `json:"available"`
	// TaskID is empty when the person replaced the view with an upload; the
	// asset is then an input asset.
	TaskID  string `json:"task_id,omitempty"`
	AssetID string `json:"asset_id,omitempty"`
	// Note is the Schema's statement that only this view is used.
	Note string `json:"note"`
	// View and ViewLabel name the view the Task given to SourceOf made; they are
	// not part of the group's projection.
	View      string `json:"-"`
	ViewLabel string `json:"-"`
}

// Group is the projection of one three-view run.
type Group struct {
	RunID         string      `json:"run_id"`
	Kind          string      `json:"kind"`
	Label         string      `json:"label"`
	RecipeID      string      `json:"recipe_id"`
	SourceAssetID string      `json:"source_asset_id"`
	CreatedAt     time.Time   `json:"created_at"`
	Complete      bool        `json:"complete"`
	Slots         []Slot      `json:"slots"`
	ModelSource   ModelSource `json:"model_source"`
	// RequestedViews is how many views the group is asked for (#808): every
	// required view, and an optional view once it was asked for, so a three-view
	// group reads 3, and a four-view group or one with a perspective view 4. The
	// card and the version strip read it instead of counting slots themselves.
	RequestedViews int `json:"requested_views"`
	// Continuing says the server is carrying this group on by itself (#808): a
	// view is in flight, the turn that started the group still runs, and the
	// session's approval mode lets the later views go on without a person (the
	// auto and approve modes; the strict mode once a person approved the front
	// view). The card then says the views not started come later and offers no
	// manual start for them.
	Continuing bool `json:"continuing"`
	// RechargeHint says a view of the group the person can start or try again
	// (not started, or rejected, failed, canceled or denied, #976, #978) would repeat a Task
	// of the session that failed after the upstream charged for it and whose
	// result was never stored (#294). The person's own 「继续生成」 click is not
	// stopped by that guard (it only holds what an Agent starts), so the card
	// says it in one line instead (#905). It is read for the card's listing and
	// for the group a start or a replacement returns; the version strip does not
	// read it, and the Agent's group facts (AgentGroups) leave it out.
	RechargeHint bool `json:"recharge_hint,omitempty"`
	// RechargeUnconfirmed comes with RechargeHint when that Task only may have
	// been charged (#1321): the line says so instead of saying it was.
	RechargeUnconfirmed bool `json:"recharge_unconfirmed,omitempty"`
	// startCapability is the capability of the first view (an optional view
	// too: the card offers its own start button) the person can start or
	// retry now, the one RechargeHint is asked for.
	startCapability string
}

// View is one finished view of a group, in the recipe's order (#65). TaskID
// is empty for a picture the person put in place of the generated one.
type View struct {
	Key     string
	TaskID  string
	AssetID string
}

// Sessions proves a session belongs to its owner.
type Sessions interface {
	OwnsSession(ctx context.Context, owner, session string) (bool, error)
}

// AssetReader opens the pictures the automatic consistency check compares: a
// Task output (the generated view) or an input asset (a replacement the person
// put in place of one view).
type AssetReader interface {
	OpenOwned(context.Context, generation.OwnerID, generation.AssetID) (generation.InputAsset, io.ReadCloser, error)
	OpenAsset(context.Context, generation.OwnerID, generation.TaskID, generation.AssetID) (generation.AssetContent, error)
}

// Config wires the service. Assets and Review enable the automatic consistency
// check (#243); without them a finished view is accepted as before and the
// budget continuation cannot redraw it. They also let a new group measure its
// source picture to choose the frame (#283).
type Config struct {
	Runtime  *skillrun.Runtime
	Sessions Sessions
	Schema   catalog.ChatThreeViewSchema
	Assets   AssetReader
	Review   catalog.ChatImageReviewSchema
	// TurnEnded reports whether a chat turn (the one that started a group) is
	// over. Without it no group reads as continuing.
	TurnEnded func(ctx context.Context, owner, session, turn string) (bool, error)
}

// Service projects and advances three-view groups.
type Service struct {
	runtime  *skillrun.Runtime
	sessions Sessions
	schema   catalog.ChatThreeViewSchema
	assets   AssetReader
	review   catalog.ChatImageReviewSchema
	// turnEnded is Config.TurnEnded.
	turnEnded func(ctx context.Context, owner, session, turn string) (bool, error)
	// guards serialize requests for one view inside this process, so a double
	// click waits for the first request and then finds the view started. The
	// step identity and the ledger's compare-and-set keep it correct across
	// processes; the lock only keeps two requests from racing for one step.
	guards [64]sync.Mutex
}

// New builds the service.
func New(config Config) (*Service, error) {
	if config.Runtime == nil || config.Sessions == nil || config.Schema.RecipeID == "" ||
		config.Schema.ModelSourceStepKey == "" || config.Schema.MaximumListed < 1 {
		return nil, ErrInvalid
	}
	return &Service{runtime: config.Runtime, sessions: config.Sessions, schema: config.Schema,
		assets: config.Assets, review: config.Review, turnEnded: config.TurnEnded}, nil
}

// purposeByID is the declared use with this id, if the Schema has one.
func (s *Service) purposeByID(id string) (catalog.ChatThreeViewPurpose, bool) {
	for _, purpose := range s.schema.Purposes {
		if purpose.ID == id {
			return purpose, true
		}
	}
	return catalog.ChatThreeViewPurpose{}, false
}

// purposeByRecipe is the declared use whose recipe a run used (#409). A run
// made before purposes existed, or one whose recipe no purpose names, keeps the
// shared rules.
func (s *Service) purposeByRecipe(recipeID string) (catalog.ChatThreeViewPurpose, bool) {
	for _, purpose := range s.schema.Purposes {
		if purpose.RecipeID == recipeID {
			return purpose, true
		}
	}
	return catalog.ChatThreeViewPurpose{}, false
}

// recipeKnown reports whether a run's recipe is one of the uses this Schema
// declares: its own default recipe or a purpose's. A run made before purposes
// existed keeps the default recipe (#409).
func (s *Service) recipeKnown(recipeID string) bool {
	if recipeID == s.schema.RecipeID {
		return true
	}
	_, ok := s.purposeByRecipe(recipeID)
	return ok
}

// frameForPurpose is the frame rule of one declared use; an absent or unknown
// use keeps the shared frame.
func (s *Service) frameForPurpose(purpose string) catalog.ChatThreeViewFrameSchema {
	if declared, ok := s.purposeByID(purpose); ok && declared.Frame != nil {
		return *declared.Frame
	}
	return s.schema.Frame
}

// consistencyForRecipe is the automatic check of one run: the declared use's
// own bounds when it has them, else the shared ones (#409). A purpose that
// replaces the bounds but declares no words keeps the shared wording.
func (s *Service) consistencyForRecipe(recipeID string) catalog.ChatThreeViewConsistencySchema {
	consistency := s.schema.Consistency
	declared, ok := s.purposeByRecipe(recipeID)
	if !ok || declared.Consistency == nil {
		return consistency
	}
	check := *declared.Consistency
	if len(check.Reasons) == 0 {
		check.Reasons = consistency.Reasons
	}
	if check.ReasonSeparator == "" {
		check.ReasonSeparator = consistency.ReasonSeparator
	}
	return check
}

// List projects the groups of one of the owner's sessions, newest first.
func (s *Service) List(ctx context.Context, owner, session string) ([]Group, error) {
	if err := s.owns(ctx, owner, session); err != nil {
		return nil, err
	}
	groups, err := s.groups(ctx, owner, session)
	if err != nil {
		return nil, err
	}
	s.markRechargeHints(ctx, owner, session, groups)
	return groups, nil
}

func (s *Service) owns(ctx context.Context, owner, session string) error {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(session) == "" {
		return ErrInvalid
	}
	owned, err := s.sessions.OwnsSession(ctx, owner, session)
	if err != nil {
		return err
	}
	if !owned {
		return ErrNotFound
	}
	return nil
}

// groups projects the session's newest groups, at most the Schema's listing limit.
func (s *Service) groups(ctx context.Context, owner, session string) ([]Group, error) {
	return s.collect(ctx, owner, session, s.schema.MaximumListed)
}

// runPageSize is the repository's largest page; runs reads page after page.
const runPageSize = 100

// maximumRunPages bounds the scan of one session's runs.
const maximumRunPages = 10

// runs reads the session's runs, newest first, page by page.
func (s *Service) runs(ctx context.Context, owner, session string) ([]skillrun.Run, error) {
	var result []skillrun.Run
	after := ""
	for range maximumRunPages {
		page, err := s.runtime.List(ctx, generation.OwnerID(owner), session, after, runPageSize)
		if err != nil {
			return nil, err
		}
		result = append(result, page...)
		if len(page) < runPageSize {
			break
		}
		after = page[len(page)-1].ID
	}
	return result, nil
}

// collect projects the session's groups, newest first; limit 0 means all.
func (s *Service) collect(ctx context.Context, owner, session string, limit int) ([]Group, error) {
	runs, err := s.runs(ctx, owner, session)
	if err != nil {
		return nil, err
	}
	groups := make([]Group, 0, len(runs))
	for _, run := range runs {
		if !s.recipeKnown(run.RecipeID) || run.OwnerID != generation.OwnerID(owner) || run.SessionID != session {
			continue
		}
		if limit > 0 && len(groups) == limit {
			break
		}
		group, err := s.project(ctx, run)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	return groups, nil
}

func (s *Service) project(ctx context.Context, run skillrun.Run) (Group, error) {
	group := Group{
		RunID: run.ID, Kind: lineage.GroupThreeView, Label: s.schema.Label, RecipeID: run.RecipeID,
		SourceAssetID: string(run.SourceAssetID), CreatedAt: run.CreatedAt, Complete: len(run.Steps) > 0,
		ModelSource: ModelSource{Slot: s.schema.ModelSourceStepKey, Note: s.schema.ModelSourceNote},
	}
	for _, step := range run.Steps {
		slot, err := s.slot(ctx, run, step)
		if err != nil {
			return Group{}, err
		}
		group.Slots = append(group.Slots, slot)
		group.Complete = group.Complete && (slot.Status == Succeeded || slot.Optional)
		if step.Spec.Key == s.schema.ModelSourceStepKey && slot.Status == Succeeded && slot.OutputAssetID != "" {
			group.ModelSource.Available = true
			group.ModelSource.TaskID, group.ModelSource.AssetID = slot.TaskID, slot.OutputAssetID
			if slot.Replaced {
				group.ModelSource.TaskID = ""
			}
		}
	}
	applyViewDependencies(run, group.Slots)
	group.priceUnstartedViews()
	group.RequestedViews = markRequested(group.Slots)
	group.Continuing = s.continuing(ctx, run, group.Slots)
	for index, slot := range group.Slots {
		// Every view the person's click would spend on counts (#976, #978): one to
		// start, and one to try again (rejected, failed, canceled or denied). The
		// card offers the same set, whatever the view's status.
		if (slot.Startable || slot.Retryable) && index < len(run.Steps) {
			group.startCapability = string(run.Steps[index].Spec.Capability)
			break
		}
	}
	return group, nil
}

// markRechargeHints sets RechargeHint on the groups that have a view the person
// could start now (#905). The #294 guard reads the session's recent Tasks, so it
// is asked once per capability for the whole listing, and not at all for a
// group with nothing to start.
func (s *Service) markRechargeHints(ctx context.Context, owner, session string, groups []Group) {
	guard := s.runtime.Grants.Recharge
	if guard == nil {
		return
	}
	asked := map[string][2]bool{}
	for index := range groups {
		capability := groups[index].startCapability
		if capability == "" {
			continue
		}
		answer, known := asked[capability]
		if !known {
			// A guard that cannot be read says nothing: the hint is an extra line,
			// never a reason to fail the listing or the start.
			taskID, err := guard(ctx, owner, session, "", capability)
			held := err == nil && taskID != ""
			answer = [2]bool{held, held && generationtool.ChargeUnconfirmed(ctx, s.runtime.Generation,
				generation.OwnerID(owner), generation.TaskID(taskID))}
			asked[capability] = answer
		}
		groups[index].RechargeHint, groups[index].RechargeUnconfirmed = answer[0], answer[1]
	}
}

// viewRequested is whether a group is asked for a view (#633, #691, #808): a
// required view always, an optional view once it is starting, running,
// finished or refused by the check. An optional view nobody started, or one waiting
// for approval, denied, failed or canceled, is not asked for, so a three-view
// group reads 3.
func viewRequested(slot Slot) bool {
	return !slot.Optional || slot.Status == Starting || slot.Status == Running ||
		slot.Status == Succeeded || slot.Status == Rejected
}

// markRequested sets every slot's Requested and returns how many views the
// group is asked for.
func markRequested(slots []Slot) int {
	count := 0
	for index := range slots {
		slots[index].Requested = viewRequested(slots[index])
		if slots[index].Requested {
			count++
		}
	}
	return count
}

// applyViewDependencies hides start and retry of a view one of whose source
// views is not finally usable yet (#243, #1429). A source that finished with an
// unreviewed Task still counts: starting the dependent view settles and reviews it first, and
// refuses if the check rejects it. A rejected, failed, denied or canceled
// source keeps every dependent view closed, unless the person replaced it with
// an upload: a replacement stands for the view whatever the rejected attempt
// did, and the execution path accepts it as the dependent view's source even
// when its review stays rejected.
func applyViewDependencies(run skillrun.Run, slots []Slot) {
	byKey := make(map[string]*Slot, len(slots))
	for index := range slots {
		byKey[slots[index].Key] = &slots[index]
	}
	for index, step := range run.Steps {
		if index >= len(slots) {
			break
		}
		for _, key := range step.Spec.SourceStepKeys() {
			source, found := byKey[key]
			if !found || (source.Status == Succeeded && (source.Replaced || source.Review != string(skillrun.Rejected))) {
				continue
			}
			slots[index].Startable = false
			slots[index].Retryable = false
		}
	}
}

// priceUnstartedViews prices a view that has no Task of its own yet like the
// views that do: every view of a group runs the same Offering.
func (group *Group) priceUnstartedViews() {
	perView, metered := 0, false
	var quote *generation.NativeQuote
	for _, slot := range group.Slots {
		if slot.NativeQuote != nil {
			quote = slot.NativeQuote
			break
		}
		if slot.EstimatedCredits > 0 || slot.CreditsMetered {
			perView, metered = slot.EstimatedCredits, slot.CreditsMetered
			break
		}
	}
	for index := range group.Slots {
		// An accepted Task or an existing quote is a frozen fact. Only an
		// unstarted slot can inherit this explicitly labelled default estimate.
		if group.Slots[index].TaskID != "" || group.Slots[index].NativeQuote != nil {
			if group.Slots[index].NativeQuote != nil && group.Slots[index].PriceSource == "" {
				group.Slots[index].PriceSource = "frozen"
			}
			continue
		}
		if quote != nil {
			group.Slots[index].NativeQuote = quote
			group.Slots[index].PriceSource = "default"
			group.Slots[index].CreditsMetered = true
			continue
		}
		if group.Slots[index].EstimatedCredits == 0 {
			group.Slots[index].EstimatedCredits = perView
		}
		group.Slots[index].CreditsMetered = group.Slots[index].CreditsMetered || metered
	}
}

// slot derives one view's status. A task the ledger names but the kernel can
// no longer read is reported as an error, never guessed.
func (s *Service) slot(ctx context.Context, run skillrun.Run, step skillrun.Step) (Slot, error) {
	slot, err := s.generatedSlot(ctx, run, step)
	// A picture the person put in place stands for the view whatever its own
	// attempt did; it is not started or retried any more.
	if err == nil && step.ReplacementAssetID != "" && !inFlight(slot.Status) {
		slot.Status, slot.OutputAssetID, slot.Replaced = Succeeded, string(step.ReplacementAssetID), true
		slot.Startable, slot.Retryable = false, false
		return slot, nil
	}
	if err == nil {
		err = s.showRefetchHold(ctx, run, step, &slot)
	}
	return slot, err
}

func inFlight(status Status) bool {
	return status == AwaitingApproval || status == Starting || status == Running
}

func (s *Service) generatedSlot(ctx context.Context, run skillrun.Run, step skillrun.Step) (Slot, error) {
	slot := Slot{Key: step.Spec.Key, Label: step.Spec.Label, Optional: step.Spec.Optional, Attempt: step.Attempt,
		Sources: step.Spec.SourceStepKeys(), DisplayOnly: slices.Contains(s.schema.Multiview.ExcludedViews, step.Spec.Key),
		Status: NotStarted, Startable: true}
	if step.Review != skillrun.Unreviewed {
		slot.Review = string(step.Review)
	}
	owner := run.OwnerID
	if step.GrantRequestID != "" {
		grant, err := s.runtime.Grants.Grants.GetExecutionGrant(ctx, string(owner), step.GrantRequestID)
		if err != nil {
			return Slot{}, err
		}
		slot.RequestID = grant.RequestID
		switch grant.Status {
		case executiongrant.Pending:
			slot.Status, slot.Startable = AwaitingApproval, false
		case executiongrant.Denied:
			slot.Status, slot.Startable, slot.Retryable = Denied, false, true
		default:
			slot.Status = Starting
			if grant.TaskID != "" && step.TaskID == "" {
				slot.TaskID = grant.TaskID
			}
		}
	}
	if step.TaskID == "" {
		return slot, nil
	}
	slot.Startable, slot.TaskID = false, string(step.TaskID)
	task, err := s.runtime.Generation.Get(ctx, owner, step.TaskID)
	if err != nil {
		return Slot{}, err
	}
	if task.NativeQuote != nil {
		slot.NativeQuote = task.NativeQuote
		slot.PriceSource = "frozen"
	} else {
		slot.EstimatedCredits = task.Offering.EstimateTotalCredits(task.Input)
	}
	slot.CreditsMetered = task.Offering.CreditsMetered
	if task.OwnerID != owner || task.SessionID != run.SessionID {
		return Slot{}, skillrun.ErrConflict
	}
	switch task.State {
	case generation.TaskSucceeded:
		slot.Status = Succeeded
		slot.OutputAssetID = outputAsset(task, step.Spec.OutputRole)
		if step.OutputAssetID != "" {
			slot.OutputAssetID = string(step.OutputAssetID)
		}
		if step.Review == skillrun.Rejected {
			// The picture exists, but the consistency check refused it; only
			// this view may be made again (#243). The card says why from the
			// findings stored with the rejection; no picture is read (#691).
			slot.Status, slot.Retryable = Rejected, true
			if len(step.ReviewFindings) > 0 {
				slot.ReviewReasons = s.findingsText(step.ReviewFindings, s.consistencyForRecipe(run.RecipeID))
			}
		}
	case generation.TaskFailed:
		slot.Status = Failed
		slot.Retryable = generation.UserRetryable(task.Failure)
		slot.RetryMayChargeAgain = slot.Retryable && !task.Failure.Retryable
	case generation.TaskCanceled:
		slot.Status, slot.Retryable = Canceled, true
	default:
		slot.Status = Running
	}
	return slot, nil
}

// Advance applies one request to one view and returns the group as it stands.
// The principal must be the authenticated person; the owner and session are
// proven before any record is read.
func (s *Service) Advance(ctx context.Context, principal executiongrant.Principal, session, runID, viewKey string,
	action Action, attempt int) (Group, error) {
	if principal.Source != executiongrant.HumanBrowser || principal.OwnerID == "" || principal.ActorID == "" ||
		(action != Start && action != Retry) || attempt < 0 {
		return Group{}, ErrInvalid
	}
	if err := s.owns(ctx, principal.OwnerID, session); err != nil {
		return Group{}, err
	}
	owner := generation.OwnerID(principal.OwnerID)
	run, err := s.runtime.Get(ctx, owner, runID)
	if err != nil {
		return Group{}, translate(err)
	}
	if run.SessionID != session || !s.recipeKnown(run.RecipeID) || !hasStep(run, viewKey) {
		return Group{}, ErrNotFound
	}
	guard := s.guard(principal.OwnerID, runID, viewKey)
	guard.Lock()
	defer guard.Unlock()
	// #65: a view the person replaced is not started or retried again, also from a page that has not seen the
	// replacement; the store refuses the same transitions.
	if run, err = s.runtime.Get(ctx, owner, runID); err != nil {
		return Group{}, translate(err)
	}
	for _, step := range run.Steps {
		if step.Spec.Key == viewKey && step.ReplacementAssetID != "" {
			return Group{}, ErrConflict
		}
	}
	// A dependent view starts only from an accepted source view (#243). The
	// page may still be reading the source's Task as succeeded; settle and
	// review it first, and refuse the start when the check rejected it.
	if run, err = s.settleSource(ctx, owner, run, viewKey); err != nil {
		return Group{}, translate(err)
	}

	if action == Retry {
		if _, err := s.runtime.RestartStep(ctx, owner, runID, viewKey, attempt); err != nil {
			return Group{}, translate(err)
		}
	}
	if err := s.drive(ctx, principal, runID, viewKey); err != nil {
		return Group{}, translate(err)
	}
	run, err = s.runtime.Get(ctx, owner, runID)
	if err != nil {
		return Group{}, translate(err)
	}
	group, err := s.project(ctx, run)
	if err != nil {
		return Group{}, err
	}
	hinted := []Group{group}
	s.markRechargeHints(ctx, principal.OwnerID, session, hinted)
	return hinted[0], nil
}

// Replace puts an input asset the person uploaded in place of one view (#65).
// It spends nothing. A view whose approval or Task is still in flight is a
// conflict; the store proves the asset is the owner's.
func (s *Service) Replace(ctx context.Context, principal executiongrant.Principal, session, runID, viewKey,
	assetID string) (Group, error) {
	if principal.Source != executiongrant.HumanBrowser || principal.OwnerID == "" || principal.ActorID == "" ||
		strings.TrimSpace(assetID) == "" {
		return Group{}, ErrInvalid
	}
	if err := s.owns(ctx, principal.OwnerID, session); err != nil {
		return Group{}, err
	}
	owner := generation.OwnerID(principal.OwnerID)
	run, err := s.runtime.Get(ctx, owner, runID)
	if err != nil {
		return Group{}, translate(err)
	}
	if run.SessionID != session || !s.recipeKnown(run.RecipeID) || !hasStep(run, viewKey) {
		return Group{}, ErrNotFound
	}
	guard := s.guard(principal.OwnerID, runID, viewKey)
	guard.Lock()
	defer guard.Unlock()
	if err := s.releaseRefetchedApproval(ctx, principal, runID, viewKey); err != nil {
		return Group{}, translate(err)
	}
	starting, release := s.holdDependents(run, viewKey)
	defer release()
	if _, err := s.runtime.Runs.ReplaceStepOutput(ctx, skillrun.ReplaceCommand{
		OwnerID: owner, RunID: runID, StepKey: viewKey, AssetID: generation.AssetID(assetID), KeepInputs: starting,
	}); err != nil {
		return Group{}, translate(err)
	}
	run, err = s.runtime.Get(ctx, owner, runID)
	if err != nil {
		return Group{}, translate(err)
	}
	// The card puts the returned group in place of the listed one, so it carries
	// the same recharge reminder as the listing (#905).
	group, err := s.project(ctx, run)
	if err != nil {
		return Group{}, err
	}
	hinted := []Group{group}
	s.markRechargeHints(ctx, principal.OwnerID, session, hinted)
	return hinted[0], nil
}

// holdDependents takes the guards of the views drawn from viewKey, whose own guard
// the caller holds, so none of them starts while the replacement drops their
// frozen inputs. It never waits: a view whose guard is taken is being started, and
// is returned so that its input stays (#1429).
func (s *Service) holdDependents(run skillrun.Run, viewKey string) (starting []string, release func()) {
	own := s.guard(string(run.OwnerID), run.ID, viewKey)
	var held []*sync.Mutex
	for _, step := range run.Steps {
		if !slices.Contains(step.Spec.SourceStepKeys(), viewKey) {
			continue
		}
		guard := s.guard(string(run.OwnerID), run.ID, step.Spec.Key)
		switch {
		case guard == own || slices.Contains(held, guard):
		case guard.TryLock():
			held = append(held, guard)
		default:
			starting = append(starting, step.Spec.Key)
		}
	}
	return starting, func() {
		for _, guard := range held {
			guard.Unlock()
		}
	}
}

func (s *Service) guard(owner, runID, viewKey string) *sync.Mutex {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(owner + "\x00" + runID + "\x00" + viewKey))
	return &s.guards[hash.Sum32()%uint32(len(s.guards))]
}

// Views lists the finished views of one of the owner's groups in the recipe's
// order (#65), each with the picture that stands for it now. A foreign or
// missing group is ErrNotFound.
func (s *Service) Views(ctx context.Context, owner, session, runID string) ([]View, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(session) == "" || strings.TrimSpace(runID) == "" {
		return nil, ErrInvalid
	}
	run, err := s.runtime.Get(ctx, generation.OwnerID(owner), runID)
	if err != nil {
		return nil, translate(err)
	}
	if run.OwnerID != generation.OwnerID(owner) || run.SessionID != session || !s.recipeKnown(run.RecipeID) {
		return nil, ErrNotFound
	}
	// Views are handed to a multiview step only after the finished ones are
	// settled and reviewed; a rejected view is never used (#243).
	run, err = s.settleCompleted(ctx, generation.OwnerID(owner), run)
	if err != nil {
		return nil, translate(err)
	}
	group, err := s.project(ctx, run)
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(group.Slots))
	for _, slot := range group.Slots {
		if slot.Status != Succeeded || slot.OutputAssetID == "" {
			continue
		}
		view := View{Key: slot.Key, TaskID: slot.TaskID, AssetID: slot.OutputAssetID}
		if slot.Replaced {
			view.TaskID = ""
		}
		views = append(views, view)
	}
	return views, nil
}

func hasStep(run skillrun.Run, key string) bool {
	for _, step := range run.Steps {
		if step.Spec.Key == key {
			return true
		}
	}
	return false
}

// drive moves the view as far as it can go without a person: prepare, request
// its approval (the session mode may approve it at once), and submit once it
// is approved. It stops at a pending approval, a denial or a started task, so
// calling it again at any point either continues or changes nothing.
func (s *Service) drive(ctx context.Context, principal executiongrant.Principal, runID, viewKey string) error {
	// The person asked for the view; the start outlives the request (#629).
	// Freezing the input may re-encode a large source picture for a long
	// time, and a client that stops waiting must not cancel it halfway: the
	// step would stay unstarted and the work be lost. Every checkpoint below
	// is idempotent, so a repeated start continues where this one stopped.
	ctx = context.WithoutCancel(ctx)
	owner := generation.OwnerID(principal.OwnerID)
	// A frozen input that sat unstarted until the Offering or its quote changed is
	// refused for good at submission (nothing is written, the approval is denied,
	// nothing is charged). The person's click then freezes a fresh input once and
	// goes on, instead of ending on a refused view that needs a second click
	// (#700, #978). A refusal that repeats is reported.
	refrozen := false
	for range 8 {
		run, err := s.runtime.Get(ctx, owner, runID)
		if err != nil {
			return err
		}
		var step skillrun.Step
		for _, candidate := range run.Steps {
			if candidate.Spec.Key == viewKey {
				step = candidate
			}
		}
		// A retry left before its approval asks for none while a free refetch
		// holds it (#1421); SubmitStep checks an approved one.
		if step.Phase == skillrun.Planned || step.Phase == skillrun.Prepared {
			if _, err := s.runtime.RefetchHold(ctx, owner, run.SessionID, runID, step); err != nil {
				return err
			}
		}
		switch {
		case step.TaskID != "" || step.Phase == skillrun.TaskBound || step.Phase == skillrun.OutputReady:
			return nil
		case step.Phase == skillrun.Planned:
			if _, _, err = s.runtime.PrepareStep(ctx, owner, runID, viewKey); err != nil {
				return err
			}
		case step.Phase == skillrun.Prepared:
			if _, _, err = s.runtime.RequestGrant(ctx, principal, runID, viewKey); err != nil {
				return err
			}
		case step.Phase == skillrun.GrantPending:
			grant, err := s.runtime.Grants.Grants.GetExecutionGrant(ctx, principal.OwnerID, step.GrantRequestID)
			if err != nil {
				return err
			}
			switch grant.Status {
			case executiongrant.Approved, executiongrant.Claimed, executiongrant.Bound:
				// The submission outlives this request: a person closing the
				// page must not leave an approved, paid step half-made.
				_, _, err = s.runtime.SubmitStep(context.WithoutCancel(ctx), owner, runID, viewKey)
				// SubmitStep denies the approval on a stale harness selection too, so
				// that refusal is frozen again the same way.
				if err != nil && !refrozen && (generation.RefusedPermanently(err) || errors.Is(err, harness.ErrStale)) {
					refrozen = true
					// The refusal denied the approval, so the step restarts as the
					// next attempt; a restart that does not apply reports the refusal.
					if _, restartErr := s.runtime.RestartStep(ctx, owner, runID, viewKey, step.Attempt); restartErr == nil {
						continue
					}
				}
				return err
			default:
				return nil // pending or denied: a person decides
			}
		default:
			return skillrun.ErrConflict
		}
	}
	return nil
}

func translate(err error) error {
	switch {
	case errors.Is(err, skillrun.ErrMissing):
		return ErrNotFound
	case errors.Is(err, ErrSourceNotReady):
		return errors.Join(ErrConflict, err)
	case skillrun.RefetchHeld(err):
		return errors.Join(ErrConflict, err)
	case errors.Is(err, skillrun.ErrConflict), errors.Is(err, executiongrant.ErrConflict),
		errors.Is(err, executiongrant.ErrState):
		return ErrConflict
	case errors.Is(err, skillrun.ErrInvalid), errors.Is(err, executiongrant.ErrInvalid):
		return ErrInvalid
	}
	return err
}

// LineageGroups lists the finished views of each group for the version strip.
func (s *Service) LineageGroups(ctx context.Context, owner, session string) ([]lineage.Group, error) {
	groups, err := s.groups(ctx, owner, session)
	if err != nil {
		return nil, err
	}
	result := make([]lineage.Group, 0, len(groups))
	for _, group := range groups {
		item := lineage.Group{
			ID: group.RunID, Kind: group.Kind, Label: group.Label, Complete: group.Complete,
			SourceSlot: group.ModelSource.Slot, CreatedAt: group.CreatedAt,
		}
		for _, slot := range group.Slots {
			if slot.Status == Succeeded && slot.TaskID != "" && !slot.Replaced {
				item.Members = append(item.Members, lineage.GroupMember{Slot: slot.Key, Label: slot.Label, TaskID: slot.TaskID})
			}
		}
		result = append(result, item)
	}
	return result, nil
}

// SourceOf says whether a task is one view of a three-view group of the
// session, and if so which finished view a 3D model made from the group uses.
// A task that is not a view reports false and is used as it is. Every group
// of the session counts, not only the ones the listing shows: a view of an
// older group must still be replaced by its front view.
func (s *Service) SourceOf(ctx context.Context, owner, session, taskID string) (source ModelSource, member bool, err error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(session) == "" || strings.TrimSpace(taskID) == "" {
		return ModelSource{}, false, ErrInvalid
	}
	run, err := s.runtime.Runs.GetByTask(ctx, generation.OwnerID(owner), session, generation.TaskID(taskID))
	if errors.Is(err, skillrun.ErrMissing) {
		return ModelSource{}, false, nil
	}
	if err != nil {
		return ModelSource{}, false, err
	}
	if run.OwnerID != generation.OwnerID(owner) || run.SessionID != session || !s.recipeKnown(run.RecipeID) {
		return ModelSource{}, false, nil
	}
	group, err := s.project(ctx, run)
	if err != nil {
		return ModelSource{}, false, err
	}
	for _, slot := range group.Slots {
		if slot.TaskID == taskID {
			source := group.ModelSource
			source.View, source.ViewLabel = slot.Key, slot.Label
			return source, true, nil
		}
	}
	return ModelSource{}, false, nil
}

// AgentGroups lists the session's listed groups as the Agent sees them (#630):
// the run ID it passes as the group and where each view stands. A view the
// person started on the card is in it as soon as the ledger has it.
func (s *Service) AgentGroups(ctx context.Context, owner, session string) ([]chat.ThreeViewGroupFact, error) {
	// The facts leave the recharge reminder out, so the #294 guard is not read
	// for them (List reads it for the card).
	if err := s.owns(ctx, owner, session); err != nil {
		return nil, err
	}
	groups, err := s.groups(ctx, owner, session)
	if err != nil {
		return nil, err
	}
	facts := make([]chat.ThreeViewGroupFact, 0, len(groups))
	for _, group := range groups {
		fact := chat.ThreeViewGroupFact{RunID: group.RunID, Views: make([]chat.ThreeViewViewFact, 0, len(group.Slots))}
		for _, slot := range group.Slots {
			fact.Views = append(fact.Views, chat.ThreeViewViewFact{
				View: slot.Key, Label: slot.Label, Status: string(slot.Status), TaskID: slot.TaskID, AssetID: slot.OutputAssetID,
			})
		}
		facts = append(facts, fact)
	}
	return facts, nil
}

// ForGeneration adapts the service to the chat generation tools.
type ForGeneration struct{ Service *Service }

// ModelSource implements generationtool.ThreeViews.
func (a ForGeneration) ModelSource(ctx context.Context, owner, session, taskID string) (generationtool.ModelSource, bool, error) {
	source, member, err := a.Service.SourceOf(ctx, owner, session, taskID)
	if err != nil || !member {
		return generationtool.ModelSource{}, false, err
	}
	return generationtool.ModelSource{Available: source.Available, TaskID: source.TaskID, AssetID: source.AssetID,
		View: source.View, Label: source.ViewLabel}, true, nil
}

// GroupViews implements generationtool.ThreeViews.
func (a ForGeneration) GroupViews(ctx context.Context, owner, session, runID string) ([]generationtool.GroupView, error) {
	views, err := a.Service.Views(ctx, owner, session, runID)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalid) {
		return nil, generationtool.ErrThreeViewGroupNotFound
	}
	if err != nil {
		return nil, err
	}
	result := make([]generationtool.GroupView, 0, len(views))
	for _, view := range views {
		result = append(result, generationtool.GroupView{View: view.Key, TaskID: view.TaskID, AssetID: view.AssetID})
	}
	return result, nil
}

// Groups implements generationtool.ThreeViews.
func (a ForGeneration) Groups(ctx context.Context, owner, session string) ([]chat.ThreeViewGroupFact, error) {
	return a.Service.AgentGroups(ctx, owner, session)
}

var _ generationtool.ThreeViews = ForGeneration{}
var _ lineage.GroupSource = (*Service)(nil)
