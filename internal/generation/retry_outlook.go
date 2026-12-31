package generation

import (
	"context"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// RetryVerdict says what the person's retry of a failed Task is (#1348). A
// failed refetch was free and submitted nothing, so its retry can only be a new
// run of the source Task's step: it follows the source's rules. For any other
// Task the source is the Task itself.
type RetryVerdict string

const (
	// RetryAllowed: the source was a standalone Task. The retry is a new
	// run of it, paid when ChargesAgain is set.
	RetryAllowed RetryVerdict = "allowed"
	// RetryPlanStep: the source was one step of a processing plan, a
	// skill run or a three-view group, which owns the step's retry and delivers
	// its result. A standalone retry would be a paid Task outside of it.
	RetryPlanStep RetryVerdict = "plan_step"
	// RetryDelivered: the source's result was delivered since
	// (ResultTaskID), so there is nothing to pay for again.
	RetryDelivered RetryVerdict = "delivered"
	// RetryRefetching: a free refetch of the source is running (RefetchTaskID).
	// A paid run now is wasted if it delivers, so none is started until it ends;
	// the next read then gives one of the other verdicts (#1356).
	RetryRefetching RetryVerdict = "refetching"
)

// RetryOutlook is where the person goes on after a Task failed that is a
// refetch, a step of another flow, a standalone Task with proof of a charge, or
// a Task whose result is being fetched again.
// Any other failure has none and keeps its ordinary retry. The kernel's task
// reads fill it; it is not stored. The retry service and the clients read this
// one judgment.
type RetryOutlook struct {
	// SourceTaskID is always set here; the public response of a reader who is not
	// the owner leaves it out (#1363).
	SourceTaskID TaskID `json:"source_task_id,omitempty"`
	// Refetchable: the source's result can still be fetched again for free
	// (RefetchEligibility.Eligible of the source).
	Refetchable bool `json:"refetchable"`
	// RefetchSourceTaskID names the Task to fetch again when that is not the
	// source but an earlier attempt the source was the paid retry of (#1435).
	// The charge below is then that attempt's.
	RefetchSourceTaskID TaskID       `json:"refetch_source_task_id,omitempty"`
	Retry               RetryVerdict `json:"retry"`
	// ChargesAgain: a new run bills under the Offering as it is declared now.
	ChargesAgain bool `json:"charges_again,omitempty"`
	// PlanID names the processing plan of a plan_step source; empty for a step
	// of another flow. Conversion says the plan's first step converts its source
	// model's format, so that model's format list holds the retry of a plan that
	// has no other step.
	PlanID     string `json:"plan_id,omitempty"`
	Conversion bool   `json:"conversion,omitempty"`
	// ResultTaskID is the Task that holds the delivered result.
	ResultTaskID TaskID `json:"result_task_id,omitempty"`
	// RefetchTaskID is the running refetch of a refetching source (#1356).
	RefetchTaskID TaskID `json:"refetch_task_id,omitempty"`
	// ChargedCredits or ChargedAmount is what the source was charged, as in
	// RefetchEligibility; neither when it is unknown, was free or its provider
	// never finished a result.
	ChargedCredits int                  `json:"charged_credits,omitempty"`
	ChargedAmount  *schema.NativeAmount `json:"charged_amount,omitempty"`
}

// RetryFacts is what the judgment of a failed Task's retry reads of its source.
type RetryFacts struct {
	// Source is the source with, of its current Attempt, only the last
	// observation's phase and time, the finish time and the upstream job, and of
	// its claims only their deadlines: what refetchView reads. Its Task has no ID
	// once the source was deleted.
	Source Aggregate
	// Refetches are the source's refetches that still exist, oldest first, with
	// their ID, State and Failure only.
	Refetches []Task
	// PlanStepID and IdempotencyKey are those of the source's bound grant, ""
	// without one (an older Task).
	PlanStepID     string
	IdempotencyKey string
	// RetryOf is the failed Task the source was the paid retry of, "" for a
	// first attempt and for a retry made before that was recorded (#1430).
	RetryOf TaskID
}

// RetryFactsReader is implemented by the durable repository: the facts of a
// page's sources in one read. Ids without any are left out.
type RetryFactsReader interface {
	RetryFacts(ctx context.Context, owner OwnerID, ids []TaskID) (map[TaskID]RetryFacts, error)
}

// withRetryOutlook fills the outlook of the failed Tasks that have one. It
// reads each session's refetch bindings and each owner's facts once.
func (m *Module) withRetryOutlook(ctx context.Context, tasks []Task) error {
	reader, ok := m.repository.(RetryFactsReader)
	if !ok {
		return nil
	}
	type scope struct {
		owner   OwnerID
		session string
	}
	type judged struct {
		task    *Task
		source  TaskID
		refetch bool
	}
	bound := map[scope]map[TaskID]TaskID{}
	byOwner := map[OwnerID][]judged{}
	for index := range tasks {
		task := &tasks[index]
		if task.State != TaskFailed {
			continue
		}
		key := scope{task.OwnerID, task.SessionID}
		sources, read := bound[key]
		if !read {
			var err error
			if sources, err = m.SessionRefetchSources(ctx, task.OwnerID, task.SessionID); err != nil {
				return err
			}
			bound[key] = sources
		}
		source, refetch := sources[task.ID]
		if !refetch {
			// Its card offers a retry only then; there is nothing to judge otherwise.
			if !UserRetryable(task.Failure) {
				continue
			}
			source = task.ID
		}
		byOwner[task.OwnerID] = append(byOwner[task.OwnerID], judged{task, source, refetch})
	}
	for owner, entries := range byOwner {
		ids := make([]TaskID, 0, len(entries))
		for _, entry := range entries {
			ids = append(ids, entry.source)
		}
		facts, err := reader.RetryFacts(ctx, owner, ids)
		if err != nil {
			return mapRepositoryError("retry_outlook", err)
		}
		// A refetch whose source the person deleted holds the same frozen Offering and input.
		var orphans []TaskID
		for _, entry := range entries {
			if entry.refetch && facts[entry.source].Source.Task.ID == "" {
				orphans = append(orphans, entry.task.ID)
			}
		}
		own, err := reader.RetryFacts(ctx, owner, orphans)
		if err != nil {
			return mapRepositoryError("retry_outlook", err)
		}
		if err := readEarlierAttempts(ctx, reader, owner, facts); err != nil {
			return err
		}
		for _, entry := range entries {
			fact := facts[entry.source]
			frozen := fact.Source.Task
			if frozen.ID == "" {
				frozen = own[entry.task.ID].Source.Task
			}
			if frozen.ID == "" { // deleted since it was read; the rest of the list stands
				if entry.refetch {
					// No verdict refuses the retry: it must not pass for a standalone Task's.
					entry.task.RetryOutlook = &RetryOutlook{SourceTaskID: entry.source}
				}
				continue
			}
			outlook, charged := m.retryOutlook(entry.source, fact, frozen)
			earlier := outlook.Retry == RetryAllowed && m.earlierResult(&outlook, earlierAttempts(facts, entry.source), facts)
			if entry.refetch || charged || earlier || outlook.Retry == RetryPlanStep || outlook.Retry == RetryRefetching {
				entry.task.RetryOutlook = &outlook
			}
		}
	}
	return nil
}

// retryOutlook judges one failed Task by its source, and says whether a charge
// of the source is proven: its provider finished a billed result, or itself
// reported the charge of the failed job (#1329). frozen is the Task holding the
// source's frozen Offering and input: the source, or its refetch once the
// source was deleted; the grant and the refetches are still there then. The
// source is never a refetch itself: refetchCandidate offers none for a refetch
// Task.
func (m *Module) retryOutlook(sourceID TaskID, facts RetryFacts, frozen Task) (outlook RetryOutlook, charged bool) {
	outlook = RetryOutlook{SourceTaskID: sourceID, Retry: RetryAllowed}
	source := facts.Source.Task
	view := m.refetchView(facts.Source, facts.Refetches)
	if source.ID != "" {
		outlook.Refetchable = view.Eligible
		if upstreamResultAccepted(facts.Source.CurrentAttempt) {
			outlook.ChargedCredits, outlook.ChargedAmount = view.ChargedCredits, view.ChargedAmount
			charged = outlook.ChargedCredits > 0 || outlook.ChargedAmount != nil
		}
		charged = charged || source.Failure != nil && source.Failure.Charged
	}
	switch {
	case view.Reason == RefetchDelivered:
		outlook.Retry, outlook.ResultTaskID = RetryDelivered, view.RefetchTaskID
	case view.RefetchTaskID != "" && source.State != TaskSucceeded:
		outlook.Retry, outlook.RefetchTaskID = RetryRefetching, view.RefetchTaskID
	case facts.PlanStepID != "":
		outlook.Retry = RetryPlanStep
		if plan, index, _, ok := parseProcessingKey(facts.IdempotencyKey); ok {
			// A conversion after other steps converts their result: the plan's
			// source model does not list it among its formats.
			outlook.PlanID = plan
			outlook.Conversion = index == 0 && m.conversions != nil && m.conversions.IsConversion(frozen.Offering.ID, frozen.Input)
		}
	case source.State == TaskSucceeded:
		outlook.Retry, outlook.ResultTaskID = RetryDelivered, sourceID
	default:
		// An Offering that left the Catalog is refused at preparation; until then
		// say it charges.
		current, listed := m.catalog.Get(frozen.Offering.ID)
		outlook.ChargesAgain = !listed || bills(current)
	}
	return outlook, charged
}

// readEarlierAttempts adds to facts the attempts that the Tasks in it were the
// paid retries of, back to the first one (#1435). Nothing is read for a page
// without such a retry.
func readEarlierAttempts(ctx context.Context, reader RetryFactsReader, owner OwnerID, facts map[TaskID]RetryFacts) error {
	asked := map[TaskID]bool{}
	for {
		var ids []TaskID
		for _, fact := range facts {
			if _, read := facts[fact.RetryOf]; fact.RetryOf != "" && !read && !asked[fact.RetryOf] {
				asked[fact.RetryOf] = true
				ids = append(ids, fact.RetryOf)
			}
		}
		if len(ids) == 0 {
			return nil
		}
		earlier, err := reader.RetryFacts(ctx, owner, ids)
		if err != nil {
			return mapRepositoryError("retry_outlook", err)
		}
		for id, fact := range earlier {
			facts[id] = fact
		}
	}
}

// earlierAttempts lists the attempts id was the paid retry of, latest first.
func earlierAttempts(facts map[TaskID]RetryFacts, id TaskID) []TaskID {
	var attempts []TaskID
	seen := map[TaskID]bool{id: true}
	for next := facts[id].RetryOf; next != "" && !seen[next]; next = facts[next].RetryOf {
		seen[next] = true
		attempts = append(attempts, next)
	}
	return attempts
}

// earlierResult changes the outlook of a retry that may be paid when an earlier
// attempt has the result for free (#1435): delivered, or being fetched again,
// refuses the payment as for the Task itself; one that can still be fetched is
// only offered beside it. It reports whether it changed anything.
func (m *Module) earlierResult(outlook *RetryOutlook, attempts []TaskID, facts map[TaskID]RetryFacts) bool {
	changed := false
	for _, id := range attempts {
		source := facts[id].Source
		view := m.refetchView(source, facts[id].Refetches)
		switch {
		case view.Reason == RefetchDelivered:
			outlook.Retry, outlook.ResultTaskID, outlook.RefetchTaskID = RetryDelivered, view.RefetchTaskID, ""
			return true
		case source.Task.State == TaskSucceeded:
			outlook.Retry, outlook.ResultTaskID, outlook.RefetchTaskID = RetryDelivered, id, ""
			return true
		case view.RefetchTaskID != "":
			outlook.Retry, outlook.RefetchTaskID = RetryRefetching, view.RefetchTaskID
			changed = true
		case view.Eligible && !outlook.Refetchable:
			outlook.Refetchable, outlook.RefetchSourceTaskID = true, id
			outlook.ChargedCredits, outlook.ChargedAmount = view.ChargedCredits, view.ChargedAmount
			changed = true
		}
	}
	return changed
}

// attemptsBefore lists the failed Tasks that a paid retry of id pays for again:
// id and the attempts before it (#1435).
func (m *Module) attemptsBefore(ctx context.Context, owner OwnerID, id TaskID) ([]TaskID, error) {
	reader, ok := m.repository.(RetryFactsReader)
	if !ok {
		return []TaskID{id}, nil
	}
	facts, err := reader.RetryFacts(ctx, owner, []TaskID{id})
	if err != nil {
		return nil, mapRepositoryError("submit_prepared", err)
	}
	if err := readEarlierAttempts(ctx, reader, owner, facts); err != nil {
		return nil, err
	}
	return append([]TaskID{id}, earlierAttempts(facts, id)...), nil
}
