package generation

import (
	"context"
	"errors"
	"time"
)

// CanceledCharge is what the kernel can prove about the charge of a canceled
// Task (#1345): a local cancellation does not stop a provider that already has
// the job.
type CanceledCharge string

const (
	// CanceledUncharged: nothing was submitted, or the provider refused it.
	CanceledUncharged CanceledCharge = ""
	// CanceledMayBeCharged: the provider has the job, or may have it.
	CanceledMayBeCharged CanceledCharge = "possible"
	// CanceledCharged: the provider finished the job or reported its charge.
	CanceledCharged CanceledCharge = "charged"
)

// canceledCharge judges a canceled Task by its Attempts. An Attempt is stored
// before its submission is sent, so a Task without one never reached the
// provider, and one canceled before an answer was recorded may have. An Attempt
// that had already failed was waiting for its retry: only a definite failure is
// retried, so it proves no charge unless a job of the Task was accepted. A job
// the provider itself ended as canceled proves none only when the provider says
// so (Failure.NotCharged, #1398) and no earlier Attempt may have been charged.
func (m *Module) canceledCharge(ctx context.Context, aggregate Aggregate) CanceledCharge {
	if aggregate.Task.State != TaskCanceled {
		return CanceledUncharged
	}
	return m.stoppedCharge(ctx, aggregate)
}

// stoppedCharge is that judgment for a Task that stopped before it ended,
// because it was canceled or deleted.
func (m *Module) stoppedCharge(ctx context.Context, aggregate Aggregate) CanceledCharge {
	task, attempt := aggregate.Task, aggregate.CurrentAttempt
	if attempt == nil {
		return CanceledUncharged
	}
	charged := func(failure *Failure) bool { return failure != nil && failure.Charged }
	switch {
	case upstreamResultAccepted(attempt) || charged(attempt.Failure) || charged(task.Failure):
		return CanceledCharged
	case attempt.LastObservationPhase == UpstreamCanceled && attempt.Ordinal == 1 && attempt.Failure != nil && attempt.Failure.NotCharged:
		return CanceledUncharged
	case attempt.State == AttemptFailed && attempt.Failure != nil && !attempt.Failure.Ambiguous && !m.upstreamAccepted(ctx, task.ID):
		return CanceledUncharged
	}
	return CanceledMayBeCharged
}

// canceledReason is the reason of a Task the person stops now (#1413): that
// judgment decides whether its text says the provider may still charge. An
// Offering that declares no cost, or a price of zero from a metered provider
// (rig check, printability), has nothing to warn about, nor has a free
// refetch, which only reads the job of its source, nor a Task whose file was
// uploaded but whose job was not requested yet (#1302). Only the text follows
// these: the judgment that the billing rules read stays as it is.
func (m *Module) canceledReason(ctx context.Context, aggregate Aggregate) string {
	task, attempt := aggregate.Task, aggregate.CurrentAttempt
	if FreeOffering(task.Offering) || m.stoppedCharge(ctx, aggregate) == CanceledUncharged {
		return FailureReasonCanceledByUser
	}
	if _, refetch, err := m.upstreamRefetchOf(ctx, task.ID); err != nil {
		m.logger.Warn("读取任务是否为免费取回失败，取消说明按可能计费处理", "task_id", task.ID, "error", err)
	} else if refetch {
		return FailureReasonCanceledByUser
	}
	// The job request takes its permit under the Task version that the
	// cancellation commits against, so it cannot be sent after this read.
	if attempt.State == AttemptRunning && attempt.LastObservationPhase == UpstreamPreparing && attempt.UpstreamJob == nil &&
		!m.upstreamAccepted(ctx, task.ID) {
		return FailureReasonCanceledByUser
	}
	return FailureReasonCanceledByUserMayCharge
}

// userCancellation is the failure of a Task the person stops now: that reason,
// with the judgment behind it for the Agent (#1444).
func (m *Module) userCancellation(ctx context.Context, aggregate Aggregate, detail string) *Failure {
	failure := &Failure{Class: FailureRejected, SafeDetail: detail, Reason: m.canceledReason(ctx, aggregate),
		UserCancellation: UserCanceledUncharged}
	if failure.Reason == FailureReasonCanceledByUserMayCharge {
		failure.UserCancellation = UserCanceledMayBeCharged
		if m.stoppedCharge(ctx, aggregate) == CanceledCharged {
			failure.UserCancellation = UserCanceledCharged
		}
	}
	return failure
}

// DeletedTaskReader is the optional repository read of a session's deleted
// Tasks of the given Offerings. Deleting hides a Task from every other read;
// its record and Attempts stay.
type DeletedTaskReader interface {
	DeletedTasks(context.Context, OwnerID, string, []OfferingID) ([]Aggregate, error)
}

// DeletedChargedTasks lists the session's deleted Tasks of the given Offerings
// that were, or may have been, charged (#1345): deleting a Task does not give
// its money back. It is internal: nothing that shows Tasks may read it.
func (m *Module) DeletedChargedTasks(ctx context.Context, owner OwnerID, session string, offerings []OfferingID) ([]Task, error) {
	reader, ok := m.repository.(DeletedTaskReader)
	if !ok || owner == "" || session == "" || len(offerings) == 0 {
		return nil, nil
	}
	deleted, err := reader.DeletedTasks(ctx, owner, session, offerings)
	if err != nil {
		return nil, mapRepositoryError("deleted_charged_tasks", err)
	}
	var tasks []Task
	for _, aggregate := range deleted {
		if m.mayHaveCharged(ctx, aggregate) {
			tasks = append(tasks, aggregate.Task)
		}
	}
	return tasks, nil
}

// mayHaveCharged judges a Task that is no longer followed, whatever state it
// was left in: only a definite failure without a charge, or no submission at
// all, proves that nothing was paid.
func (m *Module) mayHaveCharged(ctx context.Context, aggregate Aggregate) bool {
	task, attempt := aggregate.Task, aggregate.CurrentAttempt
	switch {
	case !task.Offering.CreditsMetered || attempt == nil:
		return false
	case task.State == TaskSucceeded:
		return true
	case task.State == TaskFailed:
		return task.Failure == nil || task.Failure.Ambiguous || task.Failure.Charged || task.Failure.ChargeUnconfirmed || upstreamResultAccepted(attempt)
	}
	return m.stoppedCharge(ctx, aggregate) != CanceledUncharged
}

// cancelCommitAttempts bounds how often one cancellation reads the Task again
// after a background write won the race for its version (#1448).
const cancelCommitAttempts = 8

// Cancel stops a Task. A background write of the same Task between the read and
// the commit is no reason to ask the person again: the Task is read and judged
// anew. Nothing was written or sent upstream before the commit that wins.
func (m *Module) Cancel(ctx context.Context, owner OwnerID, id TaskID) (Task, error) {
	for attempt := 1; ; attempt++ {
		task, conflict, err := m.cancelOnce(ctx, owner, id)
		if !conflict || attempt == cancelCommitAttempts || ctx.Err() != nil {
			return task, err
		}
	}
}

// cancelOnce cancels the Task as it is stored now; conflict says that another
// write changed it first, so nothing was done.
func (m *Module) cancelOnce(ctx context.Context, owner OwnerID, id TaskID) (_ Task, conflict bool, _ error) {
	aggregate, err := m.repository.Load(ctx, id)
	if err != nil {
		return Task{}, false, mapRepositoryError("cancel", err)
	}
	if aggregate.Task.OwnerID != owner {
		return Task{}, false, &Error{Code: ErrNotFound, Operation: "cancel"}
	}
	task := aggregate.Task
	if task.State.Terminal() {
		canceled, err := m.Get(ctx, owner, id)
		return canceled, false, err
	}
	policy := task.Offering.Cancellation
	if policy.Unknown == "" {
		policy = m.defaultCancellation
	}
	// Historical snapshots predate the cancellation protocol. Current catalog is
	// authoritative for whether an upstream cancellation API can safely be called.
	if current, ok := m.catalog.Get(task.Offering.ID); ok {
		policy = current.Cancellation
	}
	var request *DeleteProviderRequest
	detail := policy.LocalOnly
	if aggregate.CurrentAttempt != nil {
		detail = policy.Unknown
		if aggregate.CurrentAttempt.UpstreamJob != nil {
			detail = policy.Unsupported
			if policy.Supported {
				detail = policy.Requesting
				request = &DeleteProviderRequest{TaskID: id, AttemptID: aggregate.CurrentAttempt.ID, Offering: task.Offering, Job: *aggregate.CurrentAttempt.UpstreamJob}
			}
		}
	}
	now := m.clock.Now()
	task.State = TaskCanceled
	// The person stopped it (#1242): the reason keeps the public text from
	// reading as an upstream refusal; the class and its rules stay rejected.
	stopped := m.userCancellation(ctx, aggregate, detail)
	task.Failure = stopped
	task.UpdatedAt = now
	task.FinishedAt = &now
	task.NextActionAt = time.Time{}
	task.Version++
	// 终态 Attempt（含已失败/结果不明）是历史事实：重试中的任务取消
	// 只取消任务与在飞 Attempt，不改写终态 Attempt。
	if aggregate.CurrentAttempt != nil &&
		!aggregate.CurrentAttempt.State.Terminal() {
		aggregate.CurrentAttempt.State = AttemptCanceled
		aggregate.CurrentAttempt.UpdatedAt = now
		aggregate.CurrentAttempt.FinishedAt = &now
	}
	// Winning this CAS reserves the one cancellation call durably before any
	// external effect. Repeated requests (including after restart) never repeat it.
	err = m.repository.Commit(ctx, Commit{ExpectedVersion: aggregate.Task.Version, Task: task, Attempt: aggregate.CurrentAttempt, ClearLease: true, Events: []Event{{TaskID: id, Type: "task.canceled", Data: eventData(map[string]string{"reason": "user_requested", "upstream": detail}), CreatedAt: now}}})
	if err != nil {
		return Task{}, errors.Is(err, RepositoryConflict), mapRepositoryError("cancel", err)
	}
	if request == nil {
		canceled, err := m.Get(ctx, owner, id)
		return canceled, false, err
	}
	detail = policy.Failed
	if provider, ok := m.providers.Provider(task.Offering); ok {
		if canceler, ok := provider.(ProviderTaskCanceler); ok {
			callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Duration(policy.TimeoutSeconds)*time.Second)
			callErr := canceler.CancelProviderTask(callCtx, *request)
			cancel()
			if callErr == nil {
				detail = policy.Confirmed
			}
		} else {
			detail = policy.Unsupported
		}
	}
	recorded := *stopped
	recorded.SafeDetail = detail
	task.Failure = &recorded
	task.Version++
	task.UpdatedAt = m.clock.Now()
	resultCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Duration(policy.TimeoutSeconds)*time.Second)
	defer cancel()
	err = m.repository.Commit(resultCtx, Commit{ExpectedVersion: task.Version - 1, Task: task, Events: []Event{{TaskID: id, Type: "task.upstream_cancel_result", Data: eventData(map[string]string{"detail": detail}), CreatedAt: task.UpdatedAt}}})
	if err != nil {
		return Task{}, false, mapRepositoryError("record_cancel_result", err)
	}
	canceled, err := m.Get(resultCtx, owner, id)
	return canceled, false, err
}
