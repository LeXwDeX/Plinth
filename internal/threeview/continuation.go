package threeview

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// errViewNotFinished means the view's Task has not succeeded (still running,
// failed or canceled); it is not an inconsistency and never triggers a redraw
// by this package.
var errViewNotFinished = errors.New("threeview: view task did not succeed")

// Reason codes a continuation can stop with. The Schema words each one.
const (
	ReasonBudgetNotCovered   = "budget_not_covered"
	ReasonViewNotFinished    = "view_not_finished"
	ReasonViewAlreadyStarted = "view_already_started"
	// ReasonViewAwaitingApproval stops at a view whose grant already exists and
	// waits for a decision or for its submit: a person started it on the card, or
	// the continuation asked and the grant was left pending after all (the
	// prediction below said it would be approved, and the plan's reservation or
	// the #294 guard changed in between). Neither is a failure; the Schema words
	// it without naming who started it (#689).
	ReasonViewAwaitingApproval = "view_awaiting_approval"
	// ReasonViewApprovalMayLapse is the same stop when the pending grant is the
	// continuation's own Agent approval (#978): the prediction said it would be
	// approved and the real request came back pending (the plan's reservation or
	// the #294 guard changed in between). The consent card answers it while this
	// turn runs; once the turn is done the sweep denies it and the view reads
	// refused with a retry, so the words say that instead of promising a card
	// that stays. A person's own pending approval keeps view_awaiting_approval.
	ReasonViewApprovalMayLapse = "view_approval_may_lapse"
	// ReasonViewNotStartedContinue stops at a view the session would not approve
	// by itself (#905): the continuation predicted it before creating a grant
	// (the #294 recharge guard, a step the plan cannot price, extra spend in the
	// strict mode, a positive manual credits threshold the step reaches) and left
	// the view unstarted. A plan that does not cover a view or has no room is not
	// one of them: it does not stop a series view (#808). No grant exists, so no
	// approval is left dangling when the turn ends; the person starts it with
	// 「继续生成」 on its card, which is their consent and goes through the same
	// policy as any card start.
	ReasonViewNotStartedContinue = "view_not_started_continue"
	// ReasonViewRejectedContinue is the same stop for a view the consistency check
	// rejected (#976): it is foreseen before the step is restarted, so the view
	// keeps its rejected picture and the reasons on the card, and the person's
	// 「重试」 there redraws it.
	ReasonViewRejectedContinue = "view_rejected_continue"
	// ReasonViewRefetchHeld stops at a view a failed attempt of which is being, or
	// was, fetched again for free (#1421): nothing is paid for it again.
	ReasonViewRefetchHeld      = "view_refetch_held"
	ReasonConsistencyExhausted = "consistency_retries_exhausted"
	// ReasonGenerationCheckpoint stops a bounded continuation before it
	// submits past the turn's per-turn generation guard
	// (max_generation_calls_per_turn, #693). The name stays from #694; the
	// session's approval window (#702) does not stop a series: it only counts it.
	ReasonGenerationCheckpoint = "generation_checkpoint"
	// ReasonViewCanceledByUser stops at a view whose Task the person stopped
	// (#1444): ContinuationResult.CanceledTask says what it cost. ReasonTurnCanceled
	// stops before a view because the person stopped some Task of this turn:
	// nothing was submitted. Their texts are chat.agent.user_canceled, so the
	// Schema's continuation reasons do not list them.
	ReasonViewCanceledByUser = "view_canceled_by_user"
	ReasonTurnCanceled       = "turn_canceled"
)

// ContinuationResult is what one continuation step did (#243): it either
// submitted the next view (TaskID), paused without submitting (Paused), or
// finished the required views (Completed). Retried says the submitted view is
// a redraw of the same rejected view. Awaiting says TaskID names a view that
// was already running when the continuation reached it (a person started it
// on the card, #689/#693): nothing was submitted, the call waits for it.
type ContinuationResult struct {
	Group           Group
	Completed       []View
	TaskID          string
	Task            generation.Task
	Retried         bool
	Attempt         int
	MaximumAttempts int
	Awaiting        bool
	Paused          bool
	Reason          string
	View            string
	FailedReasons   string
	// CanceledTask is the Task of ReasonViewCanceledByUser.
	CanceledTask *generation.Task
}

// ContinuationEnabled reports whether this Schema lets the server finish a
// group on the basis its approval mode declares (#808).
func (s *Service) ContinuationEnabled() bool { return s.schema.Continuation.Enabled }

// CanContinue reports whether the server may carry this run's views on by
// itself (#808): the Schema declares it for the session's approval mode
// (approval_policy.series_continuation) and the run is one series of the same
// 2D Offering. The auto and approve modes go on with every later view; the
// strict mode goes on once a person approved the front view, so the front view
// still asks on its card and its approval is the consent of the whole group
// (seriesBasis checks it when a later view is submitted). It never submits
// anything.
func (s *Service) CanContinue(ctx context.Context, owner, session, runID string) (bool, error) {
	if !s.schema.Continuation.Enabled {
		return false, nil
	}
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(session) == "" || strings.TrimSpace(runID) == "" {
		return false, ErrInvalid
	}
	run, err := s.runtime.Get(ctx, generation.OwnerID(owner), runID)
	if err != nil {
		return false, translate(err)
	}
	if run.OwnerID != generation.OwnerID(owner) || run.SessionID != session || !s.recipeKnown(run.RecipeID) {
		return false, ErrNotFound
	}
	steps := s.requiredSteps(run)
	if len(steps) < 2 {
		return false, nil
	}
	first := steps[0]
	for _, step := range steps {
		if step.Spec.Capability != first.Spec.Capability || step.Spec.OfferingID != first.Spec.OfferingID {
			return false, nil
		}
	}
	basis, err := s.runtime.Grants.Continuation(ctx, owner, session, string(first.Spec.Capability), string(first.Spec.OfferingID), len(steps))
	return basis != executiongrant.ContinuationNone, err
}

// continuing reports whether the server is carrying this group on by itself
// right now (#808), the projection the card reads instead of working it out
// from the approval mode and the turn: a view is in flight, the group was
// started as a continuing series by an Agent turn that has not ended, and the
// session's approval mode still lets the later views go on (the strict mode
// only after a person approved the front view). A lookup that fails reads as
// not continuing: the card then offers the manual start, which is always safe.
func (s *Service) continuing(ctx context.Context, run skillrun.Run, slots []Slot) bool {
	if !s.schema.Continuation.Enabled || s.turnEnded == nil {
		return false
	}
	flying := false
	for _, slot := range slots {
		flying = flying || inFlight(slot.Status)
	}
	required := s.requiredSteps(run)
	if !flying || len(required) < 2 || required[0].GrantRequestID == "" {
		return false
	}
	first, err := s.runtime.Grants.Grants.GetExecutionGrant(ctx, string(run.OwnerID), required[0].GrantRequestID)
	if err != nil || !first.BudgetEligible || first.TriggerTurnID == "" {
		return false
	}
	basis, err := s.seriesBasis(ctx, run, required[0], required)
	if err != nil || basis == executiongrant.ContinuationNone {
		return false
	}
	ended, err := s.turnEnded(ctx, string(run.OwnerID), run.SessionID, first.TriggerTurnID)
	return err == nil && !ended
}

// Continue advances one group after a Task the Agent (or a person) started
// finished. It settles that view, compares a later view against the accepted
// front view, redraws only a rejected view within the declared attempts, and
// submits the next required view only on the basis the session's approval mode
// declares (seriesBasis, #808). It never touches an accepted view.
func (s *Service) Continue(ctx context.Context, owner, session, runID, taskID, turnID string) (ContinuationResult, error) {
	return s.ContinueWith(ctx, owner, session, runID, taskID, turnID, nil)
}

// ContinueWith is Continue for a request that asks for optional views too
// (#808, #1429): each view optional names (the step key: right, perspective) is
// also made in sequence on the same basis as the other views: every approval
// mode the Schema lets continue makes it, the strict mode once a person
// approved the front view. A key the run has no optional view for (a run made
// before that view existed) is passed over.
func (s *Service) ContinueWith(ctx context.Context, owner, session, runID, taskID, turnID string,
	optional []string,
) (ContinuationResult, error) {
	return s.ContinueWithin(ctx, owner, session, runID, taskID, turnID, optional, -1)
}

// ContinueWithin is ContinueWith inside the turn's generation checkpoint
// (#693): remaining is how many more views the continuation may submit before
// the checkpoint, or negative for no bound. At the checkpoint it stops before
// submitting (ReasonGenerationCheckpoint). In every approval mode, bounded or
// not, a redraw of a view the consistency check rejected stays within
// consistency.max_attempts_per_view (#808, #1242).
func (s *Service) ContinueWithin(ctx context.Context, owner, session, runID, taskID, turnID string,
	optional []string, remaining int,
) (ContinuationResult, error) {
	result, err := s.continueWithin(ctx, owner, session, runID, taskID, turnID, optional, remaining)
	if err != nil || !result.Paused || result.Reason != ReasonViewNotFinished {
		return result, err
	}
	return s.nameCanceledView(ctx, generation.OwnerID(owner), runID, result)
}

// nameCanceledView tells a view the person stopped (#1444) from one that did
// not succeed.
func (s *Service) nameCanceledView(ctx context.Context, owner generation.OwnerID, runID string, result ContinuationResult) (ContinuationResult, error) {
	run, err := s.runtime.Get(ctx, owner, runID)
	if err != nil {
		return result, translate(err)
	}
	for _, step := range run.Steps {
		if step.TaskID == "" || step.ReplacementAssetID != "" || result.View != "" && step.Spec.Key != result.View {
			continue
		}
		task, err := s.runtime.Generation.Get(ctx, owner, step.TaskID)
		if err != nil {
			return result, err
		}
		if _, stopped := generation.UserCanceled(task); stopped {
			result.Reason, result.View, result.CanceledTask = ReasonViewCanceledByUser, step.Spec.Key, &task
			return result, nil
		}
	}
	return result, nil
}

func (s *Service) continueWithin(ctx context.Context, owner, session, runID, taskID, turnID string,
	optional []string, remaining int,
) (ContinuationResult, error) {
	if !s.schema.Continuation.Enabled {
		return ContinuationResult{}, ErrInvalid
	}
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(session) == "" ||
		strings.TrimSpace(runID) == "" || strings.TrimSpace(taskID) == "" || strings.TrimSpace(turnID) == "" {
		return ContinuationResult{}, ErrInvalid
	}
	run, err := s.runtime.Get(ctx, generation.OwnerID(owner), runID)
	if err != nil {
		return ContinuationResult{}, translate(err)
	}
	if run.OwnerID != generation.OwnerID(owner) || run.SessionID != session || !s.recipeKnown(run.RecipeID) {
		return ContinuationResult{}, ErrNotFound
	}
	// The Task the orchestrator replays may be an older view of the series
	// (its call keeps the first Task ID), so every finished view is settled
	// before the next decision, not only the one the call names.
	settled, err := s.settleCompleted(ctx, generation.OwnerID(owner), run)
	switch {
	case errors.Is(err, errViewNotFinished):
		result := ContinuationResult{Group: projectOrEmpty(ctx, s, run)}
		result.Paused, result.Reason = true, ReasonViewNotFinished
		return result, nil
	case err != nil:
		return ContinuationResult{}, err
	}
	steps := s.requiredSteps(settled)
	asked := s.optionalSteps(settled, optional)
	dropped := false
	if len(asked) > 0 && len(steps) > 0 {
		required := steps
		basis, err := s.seriesBasis(ctx, settled, required[0], required)
		if err != nil {
			return ContinuationResult{}, err
		}
		if basis != executiongrant.ContinuationNone {
			for _, step := range asked {
				// A group an approved plan pays for does not grow past the plan: an
				// optional view the plan does not reserve is left out and the group
				// reports complete (the person can still make it on the card).
				if basis == executiongrant.ContinuationBudget {
					limited, err := s.runtime.Grants.PlanLimitsSeries(ctx, owner, session, string(required[0].Spec.Capability),
						string(required[0].Spec.OfferingID), len(steps)+1)
					if err != nil {
						return ContinuationResult{}, err
					}
					if limited {
						break
					}
				}
				steps = append(steps, step)
			}
		} else {
			// The group started on a basis the session no longer gives (the
			// person switched the approval mode, #665): the optional views do not
			// continue by themselves, and the group says so below.
			dropped, err = s.firstViewApproved(ctx, settled, steps)
			if err != nil {
				return ContinuationResult{}, err
			}
		}
	}
	result, err := s.advanceRequired(ctx, settled, turnID, steps, remaining)
	sayRefetchHold(&result)
	if err != nil || !dropped || result.Paused || result.TaskID != "" {
		return result, err
	}
	// The required views are done but the request is not: say so instead of
	// reporting the group complete, so the Agent tells the person the optional
	// view waits for them on the card (#665).
	for _, step := range asked {
		if step.ReplacementAssetID == "" && !(step.Phase == skillrun.OutputReady && step.Review == skillrun.Accepted) {
			result.Paused, result.Reason, result.View = true, ReasonBudgetNotCovered, step.Spec.Key
			result.Completed = nil
			sayRefetchHold(&result)
			return result, nil
		}
	}
	return result, nil
}

// seriesBasis is the basis the run's views go on with right now (#808): what
// the session's approval mode declares for the step's capability, and, in the
// strict mode, only once a person approved the group's first view on its card
// (a first view the policy approved, or one that waits for its card, is no
// consent). It is read again at every view, so a mode switched away from the one
// the group started in takes effect at the next view.
func (s *Service) seriesBasis(ctx context.Context, run skillrun.Run, step skillrun.Step,
	required []skillrun.Step,
) (executiongrant.ContinuationBasis, error) {
	if len(required) == 0 {
		return executiongrant.ContinuationNone, nil
	}
	basis, err := s.runtime.Grants.Continuation(ctx, string(run.OwnerID), run.SessionID,
		string(step.Spec.Capability), string(step.Spec.OfferingID), len(required))
	if err != nil || basis != executiongrant.ContinuationConsent {
		return basis, err
	}
	consented, err := s.firstViewApprovedByPerson(ctx, run, required)
	if err != nil || !consented {
		return executiongrant.ContinuationNone, err
	}
	return basis, nil
}

// firstViewApprovedByPerson reports whether a person approved the group's
// first required view on its card: the grant is approved (or already claimed or
// bound) and was not decided by the policy or a plan (#808). A redraw of the
// first view that the consent itself carried (a later attempt of an Agent step
// the strict policy approved, which it only does under ConsentedSeries) keeps
// that consent: restarting the rejected view gave it a new grant, and the group
// must not lose the person's approval because its front view was redrawn.
//
// A restarted front view has no grant until the redraw requests one, and the
// restart is persisted before that (the restart empties the step). A redraw
// that stopped in between (a read, the freeze or the prediction failed, or the
// process ended) is replayed on the earlier attempt's grant, read again by the
// attempt's own identity instead of kept in a variable of the call (#1105).
func (s *Service) firstViewApprovedByPerson(ctx context.Context, run skillrun.Run, required []skillrun.Step) (bool, error) {
	if len(required) == 0 {
		return false, nil
	}
	first := required[0]
	if first.GrantRequestID == "" {
		return s.restartedFrontConsent(ctx, run, first)
	}
	grant, err := s.runtime.Grants.Grants.GetExecutionGrant(ctx, string(run.OwnerID), first.GrantRequestID)
	if err != nil {
		return false, err
	}
	return grantIsPersonsConsent(grant, first.Attempt), nil
}

// grantIsPersonsConsent is the consent test on the grant of one attempt of the
// front view.
func grantIsPersonsConsent(grant executiongrant.Grant, attempt int) bool {
	switch grant.Status {
	case executiongrant.Approved, executiongrant.Claimed, executiongrant.Bound:
		if attempt > 0 && grant.Source == executiongrant.AgentPending &&
			grant.DecidedBy == executiongrant.PolicyActorPrefix+approvalpolicy.ModeManual {
			return true
		}
		// The person's own click on the front view's card (start or retry) is
		// their consent (#702): the strict policy approves it as policy:manual
		// only because the click itself is the person's decision.
		if grant.Source == executiongrant.HumanBrowser && !grant.AgentOriginated() &&
			grant.DecidedBy == executiongrant.PolicyActorPrefix+approvalpolicy.ModeManual {
			return true
		}
		return !grant.ApprovedByPolicy() && !grant.ApprovedByBudget()
	}
	return false
}

// restartedFrontConsent re-verifies the consent of a front view that was
// restarted and has not yet requested its grant (#1105): the nearest earlier
// attempt that has a grant is read by its own identity, and the same test as for
// a current grant decides, so a person's denial, a policy's or a plan's approval
// is no consent here either, and a view with no earlier grant (or a store that
// cannot read one) has none. It only reads; the approval it re-verifies is the
// one the group had before the restart.
func (s *Service) restartedFrontConsent(ctx context.Context, run skillrun.Run, first skillrun.Step) (bool, error) {
	if first.Attempt == 0 || (first.Phase != skillrun.Planned && first.Phase != skillrun.Prepared) {
		return false, nil
	}
	reader, ok := s.runtime.Grants.Grants.(executiongrant.OperationGrantReader)
	if !ok {
		return false, nil
	}
	for attempt := first.Attempt - 1; attempt >= 0; attempt-- {
		operation, _, planStep := skillrun.StepIdentityAt(run.ID, first.Spec.Key, attempt)
		grant, found, err := reader.GetExecutionGrantByOperation(ctx, string(run.OwnerID), run.SessionID, operation, planStep)
		if err != nil {
			return false, err
		}
		if found {
			return grantIsPersonsConsent(grant, attempt), nil
		}
	}
	return false, nil
}

// firstViewApproved reports whether the group's first required view was
// approved at all (by a person, the policy or a plan), which is what a
// four-view request that lost its continuation was made on (#665, #808).
func (s *Service) firstViewApproved(ctx context.Context, run skillrun.Run, required []skillrun.Step) (bool, error) {
	if len(required) == 0 || required[0].GrantRequestID == "" {
		return false, nil
	}
	grant, err := s.runtime.Grants.Grants.GetExecutionGrant(ctx, string(run.OwnerID), required[0].GrantRequestID)
	if err != nil {
		return false, err
	}
	return grant.Status == executiongrant.Approved || grant.Status == executiongrant.Claimed ||
		grant.Status == executiongrant.Bound, nil
}

// optionalSteps are the run's optional views the request asks for, in the
// multiview order (the right view), then in the recipe's order (the perspective
// view, which is in no multiview order, #1429).
func (s *Service) optionalSteps(run skillrun.Run, asked []string) []skillrun.Step {
	order := append([]string(nil), s.schema.Multiview.ViewOrder...)
	for _, step := range run.Steps {
		if !slices.Contains(order, step.Spec.Key) {
			order = append(order, step.Spec.Key)
		}
	}
	var steps []skillrun.Step
	for _, key := range order {
		if index := stepIndexByKey(run, key); index >= 0 && run.Steps[index].Spec.Optional && slices.Contains(asked, key) {
			steps = append(steps, run.Steps[index])
		}
	}
	return steps
}

// advanceRequired walks the given views (the required ones, then the optional
// ones the request asks for) in order: it pauses on a view that
// did not finish, redraws the first rejected view within the attempt limit,
// submits the first planned view the active plan covers, waits for a view
// that is already running, and reports the group complete when every
// required view is accepted. remaining bounds the submissions (ContinueWithin).
func (s *Service) advanceRequired(ctx context.Context, run skillrun.Run, turnID string,
	steps []skillrun.Step, remaining int,
) (ContinuationResult, error) {
	owner := run.OwnerID
	for _, step := range steps {
		if step.ReplacementAssetID != "" {
			continue
		}
		switch step.Phase {
		case skillrun.OutputReady:
			switch step.Review {
			case skillrun.Accepted:
				continue
			case skillrun.Rejected:
				return s.continueRejected(ctx, run, step, ContinuationResult{View: step.Spec.Key, Attempt: step.Attempt}, turnID, remaining)
			default:
				updated, err := s.settleStep(ctx, owner, run, step.Spec.Key)
				if errors.Is(err, errViewNotFinished) {
					return pausedAt(ctx, s, run, step.Spec.Key, ReasonViewNotFinished)
				}
				if err != nil {
					return ContinuationResult{}, err
				}
				run = updated
				if index := stepIndexByKey(run, step.Spec.Key); index >= 0 {
					step = run.Steps[index]
				}
				if step.Review == skillrun.Rejected {
					return s.continueRejected(ctx, run, step, ContinuationResult{View: step.Spec.Key, Attempt: step.Attempt}, turnID, remaining)
				}
			}
		case skillrun.Planned, skillrun.Prepared:
			// A prepared view has a frozen input and no grant yet (an earlier
			// continuation held it, #905, or a start stopped half way): PrepareStep
			// is idempotent, so it goes the same way as a planned one.
			if remaining == 0 {
				return pausedAt(ctx, s, run, step.Spec.Key, ReasonGenerationCheckpoint)
			}
			submission, err := s.prepareAndSubmit(ctx, owner, run, step.Spec.Key, turnID)
			if err != nil {
				return ContinuationResult{}, err
			}
			result := ContinuationResult{View: step.Spec.Key}
			if submission.TaskID == "" {
				result.Paused, result.Reason = true, submission.Reason
				result.Group = projectAfter(ctx, s, owner, run.ID, run)
				return result, nil
			}
			result.TaskID, result.Task = submission.TaskID, submission.Task
			result.Group = projectAfter(ctx, s, owner, run.ID, run)
			return result, nil
		case skillrun.TaskBound:
			if step.TaskID == "" {
				return pausedAt(ctx, s, run, step.Spec.Key, ReasonViewNotFinished)
			}
			task, err := s.runtime.Generation.Get(ctx, owner, step.TaskID)
			if err != nil {
				return ContinuationResult{}, err
			}
			if task.State == generation.TaskSucceeded {
				updated, err := s.settleStep(ctx, owner, run, step.Spec.Key)
				if err != nil && !errors.Is(err, errViewNotFinished) {
					return ContinuationResult{}, err
				}
				run = updated
				continue
			}
			if !task.State.Terminal() {
				// A view a person started on the card while the series ran is
				// not a failure (#689, #693): the call waits for it and goes
				// on with the views after it.
				result := ContinuationResult{View: step.Spec.Key, TaskID: string(step.TaskID), Task: task, Awaiting: true}
				result.Group = projectOrEmpty(ctx, s, run)
				return result, nil
			}
			return pausedAt(ctx, s, run, step.Spec.Key, ReasonViewNotFinished)
		case skillrun.GrantPending:
			return pausedAt(ctx, s, run, step.Spec.Key, s.pendingReason(ctx, run.OwnerID, step))
		default:
			return pausedAt(ctx, s, run, step.Spec.Key, ReasonViewAlreadyStarted)
		}
	}
	return s.completed(ctx, run, ContinuationResult{})
}

func pausedAt(ctx context.Context, s *Service, run skillrun.Run, view, reason string) (ContinuationResult, error) {
	group, _ := s.project(ctx, run)
	return ContinuationResult{Group: group, Paused: true, Reason: reason, View: view}, nil
}

func projectOrEmpty(ctx context.Context, s *Service, run skillrun.Run) Group {
	group, _ := s.project(ctx, run)
	return group
}

func projectAfter(ctx context.Context, s *Service, owner generation.OwnerID, runID string, fallback skillrun.Run) Group {
	if current, err := s.runtime.Get(ctx, owner, runID); err == nil {
		if group, projectErr := s.project(ctx, current); projectErr == nil {
			return group
		}
	}
	return projectOrEmpty(ctx, s, fallback)
}

// continueRejected redraws a rejected view. Every approval mode stops at
// consistency.max_attempts_per_view (#1242): each redraw is a paid generation
// the person did not ask for, and a view the check keeps refusing (a flat
// subject's thin side) would otherwise be redrawn until the turn's generation
// checkpoint. Past the limit the view waits on the card with
// consistency_retries_exhausted for one click on 「重试」 or a replacement. The
// checkpoint (remaining == 0) still bounds the whole turn.
func (s *Service) continueRejected(ctx context.Context, run skillrun.Run, step skillrun.Step,
	result ContinuationResult, turnID string, remaining int,
) (ContinuationResult, error) {
	owner := run.OwnerID
	consistency := s.consistencyForRecipe(run.RecipeID)
	maximum := consistency.MaxAttemptsPerView
	if maximum < 1 {
		maximum = 1
	}
	result.MaximumAttempts = maximum
	// The reasons describe the picture that was refused, so they are read
	// before the step is restarted. They reach the Agent in both the redraw
	// and the exhausted case (#283); a picture that cannot be read again
	// leaves them empty.
	result.FailedReasons, _ = s.rejectionReasons(ctx, owner, run, step)
	// Whether the series may redraw at all is read before the step is
	// restarted: a basis that no longer holds (the session left the mode, or
	// the strict mode has no person's approval of the first view) keeps the
	// rejected picture and its reasons, so the person can still replace it or
	// retry it on the card instead of finding the view blank (#808).
	basis, err := s.seriesBasis(ctx, run, step, s.requiredSteps(run))
	if err != nil {
		return result, err
	}
	if basis == executiongrant.ContinuationNone {
		result.Paused, result.Reason = true, ReasonBudgetNotCovered
		result.Group, _ = s.project(ctx, run)
		return result, nil
	}
	// The worst spend of the redraws is the number of views times
	// max_attempts_per_view, whatever the approval mode or the turn's
	// checkpoint allows (#808, #1242).
	switch {
	case remaining == 0:
		result.Paused, result.Reason = true, ReasonGenerationCheckpoint
		result.Group, _ = s.project(ctx, run)
		return result, nil
	case step.Attempt+1 >= maximum:
		result.Paused, result.Reason = true, ReasonConsistencyExhausted
		result.Group, _ = s.project(ctx, run)
		return result, nil
	}
	// The person's own 「重试」 on the card restarts this same view under its
	// guard, so the redraw takes the guard too (#978) and reads the step again:
	// a view the person already redrew is theirs, not this call's.
	guard := s.guard(string(owner), run.ID, step.Spec.Key)
	guard.Lock()
	defer guard.Unlock()
	if current, err := s.runtime.Get(ctx, owner, run.ID); err == nil {
		index := stepIndexByKey(current, step.Spec.Key)
		if index < 0 {
			return result, skillrun.ErrMissing
		}
		now := current.Steps[index]
		if now.Attempt != step.Attempt || now.Phase != skillrun.OutputReady || now.Review != skillrun.Rejected ||
			now.ReplacementAssetID != "" {
			result.Paused, result.Reason = true, s.startedReason(ctx, current, now)
			result.Group = projectOrEmpty(ctx, s, current)
			return result, nil
		}
		run, step = current, now
	} else {
		return result, translate(err)
	}
	// Whether the session would approve the redraw is also read before the
	// restart (#976): the restart empties the step (no picture, no reasons), so
	// a redraw that would wait for the person's click must not have restarted
	// the view. The redraw freezes the same input as the rejected attempt (the
	// prompt and the source view do not change), so the rejected attempt's own
	// frozen input is what the prediction reads. A view that waits stays the
	// rejected attempt, with its picture and reasons on the card, and the
	// person's 「重试」 there redraws it. Only a frozen input that cannot be read
	// as a snapshot (none stored, or its row gone or no longer matching: a
	// conflict) falls through: the restart and the prediction in submitView decide
	// as before. Any other error says nothing about the redraw (a busy database),
	// and restarting on it would empty the view and could hold it afterwards, so it
	// is returned before anything changed (#978); a replay decides again. Should
	// the quote change between the rejected attempt and now, the two predictions
	// can differ either way: the restart may still stop at submitView (the picture
	// is gone, as before #976), or this one may hold a redraw the new quote would
	// approve (one extra click on 「重试」); both are rare and neither spends
	// anything.
	if step.PreparedInputID != "" {
		prediction, err := s.predictSeriesStep(ctx, run, step.PreparedInputID, basis, turnID)
		switch {
		case err == nil && !prediction.AutoApproved:
			result.Paused, result.Reason = true, heldReason(prediction, ReasonViewRejectedContinue)
			result.Group, _ = s.project(ctx, run)
			return result, nil
		case err != nil && !errors.Is(err, ErrConflict):
			return result, err
		}
	}
	if _, err := s.runtime.RestartStep(ctx, owner, run.ID, step.Spec.Key, step.Attempt); skillrun.RefetchHeld(err) {
		result.Paused, result.Reason = true, ReasonViewRefetchHeld
		result.Group, _ = s.project(ctx, run)
		return result, nil
	} else if err != nil {
		return result, translate(err)
	}
	run, err = s.runtime.Get(ctx, owner, run.ID)
	if err != nil {
		return result, translate(err)
	}
	// The restart reset the step's grant, so the basis read above (which may be
	// the first view's own approval) is carried to the submission.
	submission, err := s.submitView(ctx, owner, run, step.Spec.Key, turnID, basis)
	if err != nil {
		return result, err
	}
	if submission.TaskID == "" {
		result.Paused, result.Reason = true, submission.Reason
		result.Group, _ = s.project(ctx, run)
		return result, nil
	}
	result.Retried, result.Attempt, result.TaskID, result.Task = true, step.Attempt+1, submission.TaskID, submission.Task
	if current, err := s.runtime.Get(ctx, owner, run.ID); err == nil {
		if projected, projectErr := s.project(ctx, current); projectErr == nil {
			result.Group = projected
		}
	}
	return result, nil
}

// predictSeriesStep foresees, without writing anything, whether the session
// would approve a frozen input as the next view of this run's series (#905),
// on the basis the series continues on.
func (s *Service) predictSeriesStep(ctx context.Context, run skillrun.Run, prepared generation.PreparedInputID,
	basis executiongrant.ContinuationBasis, turnID string,
) (executiongrant.SeriesStepPrediction, error) {
	prediction, err := s.runtime.Grants.PredictSeriesStep(ctx, executiongrant.SeriesStepQuery{
		OwnerID: string(run.OwnerID), SessionID: run.SessionID, PreparedInputID: string(prepared),
		Consented: basis == executiongrant.ContinuationConsent, TurnID: turnID,
	})
	return prediction, translate(err)
}

// heldReason is why a view the session would not approve by itself stops here.
func heldReason(prediction executiongrant.SeriesStepPrediction, other string) string {
	if prediction.Reason == executiongrant.PredictCanceledTurn {
		return ReasonTurnCanceled
	}
	return other
}

type submission struct {
	TaskID string
	Task   generation.Task
	Reason string
}

// prepareAndSubmit prepares one view's frozen input, requests its grant, and
// submits it only when the session policy or the plan approved the grant on the
// basis the series continues on (#808): the auto and approve modes by their own
// rules, the strict mode because a person approved the group's first view. A
// view the session would not approve by itself is foreseen before any grant is
// made and stops as not started (#905); a denial or an approval a person made
// stops as not covered. None of them submits.
//
// The view's guard is held from the first read to the submission, the one the
// card's start and retry take (#978): a person's click on the same view waits for
// this call (and then finds the view started) instead of racing it between the
// freeze and the grant, and the step is read again once the guard is held, so a
// view the person started while this call waited is reported as theirs.
func (s *Service) prepareAndSubmit(ctx context.Context, owner generation.OwnerID, run skillrun.Run,
	stepKey, turnID string,
) (submission, error) {
	guard := s.guard(string(owner), run.ID, stepKey)
	guard.Lock()
	defer guard.Unlock()
	current, err := s.runtime.Get(ctx, owner, run.ID)
	if err != nil {
		return submission{}, translate(err)
	}
	index := stepIndexByKey(current, stepKey)
	if index < 0 {
		return submission{}, skillrun.ErrMissing
	}
	step := current.Steps[index]
	if (step.Phase != skillrun.Planned && step.Phase != skillrun.Prepared) || step.ReplacementAssetID != "" {
		return submission{Reason: s.startedReason(ctx, current, step)}, nil
	}
	basis, err := s.seriesBasis(ctx, current, step, s.requiredSteps(current))
	if err != nil {
		return submission{}, err
	}
	return s.submitView(ctx, owner, current, stepKey, turnID, basis)
}

// startedReason words why a view this call meant to start is not this call's to
// start: a person's pending approval on it (their start at the approval window),
// or simply started (a Task, an approval, a replacement, a redraw).
func (s *Service) startedReason(ctx context.Context, run skillrun.Run, step skillrun.Step) string {
	if step.Phase == skillrun.GrantPending {
		return s.pendingReason(ctx, run.OwnerID, step)
	}
	return ReasonViewAlreadyStarted
}

// currentStartedReason is startedReason on the step as the ledger holds it now.
func (s *Service) currentStartedReason(ctx context.Context, owner generation.OwnerID, runID, stepKey string) string {
	run, err := s.runtime.Get(ctx, owner, runID)
	if err != nil {
		return ReasonViewAlreadyStarted
	}
	index := stepIndexByKey(run, stepKey)
	if index < 0 {
		return ReasonViewAlreadyStarted
	}
	return s.startedReason(ctx, run, run.Steps[index])
}

// pendingReason words a view that waits on a grant: the continuation's own Agent
// approval, which lapses with its turn (#978), or an approval a person answers on
// the consent card whether or not a turn runs. A grant that cannot be read reads
// as the person's, the plain wording.
func (s *Service) pendingReason(ctx context.Context, owner generation.OwnerID, step skillrun.Step) string {
	if step.GrantRequestID == "" {
		return ReasonViewAwaitingApproval
	}
	grant, err := s.runtime.Grants.Grants.GetExecutionGrant(ctx, string(owner), step.GrantRequestID)
	if err == nil && grant.Status == executiongrant.Pending && grant.Source == executiongrant.AgentPending &&
		grant.TriggerTurnID != "" {
		return ReasonViewApprovalMayLapse
	}
	return ReasonViewAwaitingApproval
}

// submitView is prepareAndSubmit on a basis the caller already read.
func (s *Service) submitView(ctx context.Context, owner generation.OwnerID, run skillrun.Run,
	stepKey, turnID string, basis executiongrant.ContinuationBasis,
) (submission, error) {
	if basis == executiongrant.ContinuationNone {
		return submission{Reason: ReasonBudgetNotCovered}, nil
	}
	if index := stepIndexByKey(run, stepKey); index >= 0 {
		if _, err := s.runtime.RefetchHold(ctx, owner, run.SessionID, run.ID, run.Steps[index]); skillrun.RefetchHeld(err) {
			return submission{Reason: ReasonViewRefetchHeld}, nil
		} else if err != nil {
			return submission{}, translate(err)
		}
	}
	_, prepared, err := s.runtime.PrepareStep(ctx, owner, run.ID, stepKey)
	if err != nil {
		return submission{}, translate(err)
	}
	// The view the session would not approve by itself (the #294 recharge guard,
	// a step the plan cannot price, extra spend in the strict mode, a positive
	// manual credits threshold the step reaches) is not asked for: a grant made here would be an Agent
	// approval left pending, which nobody can answer once this turn is done (the
	// consent card follows its turn). The step stays prepared, with no grant, and
	// the person starts it with 「继续生成」 on its card (#905).
	consented := basis == executiongrant.ContinuationConsent
	prediction, err := s.predictSeriesStep(ctx, run, prepared.ID, basis, turnID)
	if err != nil {
		return submission{}, translate(err)
	}
	if !prediction.AutoApproved {
		return submission{Reason: heldReason(prediction, ReasonViewNotStartedContinue)}, nil
	}
	// The group is a bounded 2D series the person already let run: the approval
	// window counts its views but does not stop one (#702). In the strict mode
	// the person's approval of the first view is the consent of the later ones
	// (#808).
	seriesCtx := executiongrant.ContinuingSeries(ctx)
	if consented {
		seriesCtx = executiongrant.ConsentedSeries(ctx)
	}
	_, grant, err := s.runtime.RequestAgentGrantWithBudget(seriesCtx, owner, run.ID, stepKey, turnID)
	if errors.Is(err, skillrun.ErrConflict) {
		// Another process (the guard only serializes this one) recorded the view's
		// grant between this call's read and its request: the view is started by
		// someone else, which is not a failure.
		return submission{Reason: s.currentStartedReason(ctx, owner, run.ID, stepKey)}, nil
	}
	if err != nil {
		return submission{}, translate(err)
	}
	// The fallback of the prediction: between it and this request another step
	// may have taken the plan's last credits or a charged-but-unstored failure
	// may have appeared (the reservation and the guard are read again here), so
	// a grant can still come back pending. It is the continuation's own Agent
	// approval: the consent card answers it while this turn runs, and once the
	// turn is done the sweep closes it as denied (the card then reads 「已拒绝」
	// and its 「重试」 asks again), which its own reason says (#978). It is rare,
	// never a failure, and it is the only way a continuation leaves a pending
	// grant.
	if grant.Status == executiongrant.Pending {
		return submission{Reason: ReasonViewApprovalMayLapse}, nil
	}
	// The grant must come from the policy or the plan, not from a person's
	// decision on a card: a denial or a person's approval stops here.
	approved := grant.Status == executiongrant.Approved && (grant.ApprovedByPolicy() || grant.ApprovedByBudget())
	if !approved {
		return submission{Reason: ReasonBudgetNotCovered}, nil
	}
	_, accepted, err := s.runtime.SubmitStep(context.WithoutCancel(ctx), owner, run.ID, stepKey)
	if skillrun.RefetchHeld(err) {
		return submission{Reason: ReasonViewRefetchHeld}, nil
	}
	if err != nil {
		return submission{}, translate(err)
	}
	if accepted.TaskID == "" {
		return submission{}, skillrun.ErrConflict
	}
	task, err := s.runtime.Generation.Get(ctx, owner, accepted.TaskID)
	if err != nil {
		return submission{}, err
	}
	return submission{TaskID: string(accepted.TaskID), Task: task}, nil
}

// completed projects a group whose required views are all settled and
// accepted.
func (s *Service) completed(ctx context.Context, run skillrun.Run, result ContinuationResult) (ContinuationResult, error) {
	group, err := s.project(ctx, run)
	if err != nil {
		return result, err
	}
	result.Group, result.TaskID, result.View = group, "", ""
	result.Completed = acceptedViews(group)
	return result, nil
}

// requiredSteps lists the run's required views in the multiview view order.
func (s *Service) requiredSteps(run skillrun.Run) []skillrun.Step {
	order := s.schema.Multiview.ViewOrder
	if len(order) == 0 {
		order = make([]string, 0, len(run.Steps))
		for _, step := range run.Steps {
			order = append(order, step.Spec.Key)
		}
	}
	steps := make([]skillrun.Step, 0, len(order))
	seen := map[string]bool{}
	for _, key := range order {
		if seen[key] {
			continue
		}
		seen[key] = true
		for _, step := range run.Steps {
			if step.Spec.Key == key && !step.Spec.Optional {
				steps = append(steps, step)
				break
			}
		}
	}
	return steps
}

// settleSource settles the views the named view depends on, each after its own
// sources, and proves every direct source is finally usable (#243, #1429). A
// source whose consistency check rejected it, or whose Task did not succeed,
// refuses the dependent view (ErrSourceNotReady).
func (s *Service) settleSource(ctx context.Context, owner generation.OwnerID, run skillrun.Run,
	viewKey string,
) (skillrun.Run, error) {
	index := stepIndexByKey(run, viewKey)
	if index < 0 {
		return run, skillrun.ErrMissing
	}
	for _, key := range run.Steps[index].Spec.SourceStepKeys() {
		sourceIndex := stepIndexByKey(run, key)
		if sourceIndex < 0 {
			return run, skillrun.ErrConflict
		}
		// A picture the person put in place is usable whatever its own sources did.
		if run.Steps[sourceIndex].ReplacementAssetID != "" {
			continue
		}
		var err error
		if run, err = s.settleSource(ctx, owner, run, key); err != nil {
			return run, err
		}
		updated, err := s.settleStep(ctx, owner, run, key)
		if errors.Is(err, errViewNotFinished) {
			return run, ErrSourceNotReady
		}
		if err != nil {
			return run, err
		}
		run = updated
		if source := run.Steps[sourceIndex]; source.Phase != skillrun.OutputReady || source.Review != skillrun.Accepted {
			return run, ErrSourceNotReady
		}
	}
	return run, nil
}

// settleCompleted completes every finished Task of the run and reviews it. It
// skips Tasks that are still running, failed or canceled.
func (s *Service) settleCompleted(ctx context.Context, owner generation.OwnerID, run skillrun.Run) (skillrun.Run, error) {
	for _, step := range run.Steps {
		if step.Phase != skillrun.TaskBound || step.TaskID == "" {
			continue
		}
		updated, err := s.settleStep(ctx, owner, run, step.Spec.Key)
		if errors.Is(err, errViewNotFinished) {
			continue
		}
		if err != nil {
			return run, err
		}
		run = updated
	}
	return run, nil
}

// settleStep records a succeeded Task's output and, once, applies the automatic
// review. The front view passes when it is a usable single subject; a later
// view passes when it matches the accepted front view within the declared
// consistency bounds (#243).
func (s *Service) settleStep(ctx context.Context, owner generation.OwnerID, run skillrun.Run,
	stepKey string,
) (skillrun.Run, error) {
	index := stepIndexByKey(run, stepKey)
	if index < 0 {
		return run, skillrun.ErrMissing
	}
	step := run.Steps[index]
	if step.ReplacementAssetID != "" {
		return run, nil
	}
	if step.Phase == skillrun.TaskBound {
		if step.TaskID == "" {
			return run, skillrun.ErrConflict
		}
		task, err := s.runtime.Generation.Get(ctx, owner, step.TaskID)
		if err != nil {
			return run, err
		}
		if task.SessionID != run.SessionID {
			return run, skillrun.ErrConflict
		}
		if task.State != generation.TaskSucceeded {
			return run, errViewNotFinished
		}
		updated, err := s.runtime.SyncOutput(ctx, owner, run.ID, stepKey)
		if err != nil {
			return run, translate(err)
		}
		run = updated
		step = run.Steps[index]
	}
	if step.Phase != skillrun.OutputReady || step.Review != skillrun.Unreviewed {
		return run, nil
	}
	decision := skillrun.Accepted
	var findings []skillrun.ReviewFinding
	if s.assets != nil {
		var err error
		decision, findings, err = s.judge(ctx, owner, run, step)
		if err != nil {
			return run, err
		}
	}
	reviewed, err := s.runtime.Review(ctx, skillrun.ReviewCommand{
		OwnerID: owner, RunID: run.ID, StepKey: stepKey, Decision: decision, Findings: findings,
	})
	if err != nil {
		return run, translate(err)
	}
	return reviewed, nil
}

// judge returns the automatic decision for one finished view: rejected when
// any of its checks failed (#243, #283), with the failed checks that are
// stored with the rejection (#691).
func (s *Service) judge(ctx context.Context, owner generation.OwnerID, run skillrun.Run,
	step skillrun.Step,
) (skillrun.ReviewStatus, []skillrun.ReviewFinding, error) {
	checks, err := s.viewChecks(ctx, owner, run, step)
	if err != nil {
		return skillrun.Unreviewed, nil, err
	}
	findings := failedFindings(checks)
	if len(findings) > 0 {
		return skillrun.Rejected, findings, nil
	}
	return skillrun.Accepted, nil, nil
}

// failedFindings keeps the measurements of the failed checks, in order.
func failedFindings(checks []viewCheck) []skillrun.ReviewFinding {
	var findings []skillrun.ReviewFinding
	for _, check := range checks {
		if check.Status == imageinspect.StatusFail {
			findings = append(findings, skillrun.ReviewFinding{Check: check.Name, Actual: check.Actual,
				Expected: check.Expected, Partner: check.Partner})
		}
	}
	return findings
}

// rejectionReasons words the failed checks of one rejected view with the
// Schema's reasons. They are the findings stored with the rejection (#691);
// only a rejection stored without them (made before #691) is measured again
// from its picture, and without a picture reader there is nothing to word.
func (s *Service) rejectionReasons(ctx context.Context, owner generation.OwnerID, run skillrun.Run,
	step skillrun.Step,
) (string, error) {
	consistency := s.consistencyForRecipe(run.RecipeID)
	if len(step.ReviewFindings) > 0 {
		return s.findingsText(step.ReviewFindings, consistency), nil
	}
	if s.assets == nil {
		return "", nil // no picture reader, so the view was rejected by hand: there is no check to word
	}
	checks, err := s.viewChecks(ctx, owner, run, step)
	if err != nil {
		return "", err
	}
	return s.findingsText(failedFindings(checks), consistency), nil
}

func stepIndexByKey(run skillrun.Run, key string) int {
	for index, step := range run.Steps {
		if step.Spec.Key == key {
			return index
		}
	}
	return -1
}

func stepIndexByTask(run skillrun.Run, taskID string) int {
	for index, step := range run.Steps {
		if string(step.TaskID) == taskID {
			return index
		}
	}
	return -1
}

// acceptedViews lists the finished views in recipe order for the Agent's
// same-turn pictures: the required ones and any finished optional one.
func acceptedViews(group Group) []View {
	views := make([]View, 0, len(group.Slots))
	for _, slot := range group.Slots {
		// A finished optional view (the right view of a four-view request, #663) is a
		// finished view too: the Agent's receipt and its checking pictures include it.
		if slot.Status != Succeeded || slot.OutputAssetID == "" {
			continue
		}
		view := View{Key: slot.Key, TaskID: slot.TaskID, AssetID: slot.OutputAssetID}
		if slot.Replaced {
			view.TaskID = ""
		}
		views = append(views, view)
	}
	return views
}
