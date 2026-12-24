package generation

import "time"

// systemRetry decides whether the kernel answers a failed Attempt with a new
// one by itself, from which budget and after how long; "" means the Task ends.
//
// The two budgets are separate. Offering.Retry covers failures the Provider
// says were not accepted or are not charged, by class. Offering.FailedJobRetry
// covers an accepted job that ended failed for a reason of the upstream's own
// (#1215): it resends a paid job, so its own small count applies whatever the
// class budget has left. Neither asks the person or reserves the price again:
// the retry belongs to the Task that was approved. A failure that reports a
// charge (#1329) is never answered this way, nor is a timed-out job that does
// not say it was free (unconfirmedTimeout).
func (m *Module) systemRetry(task Task, attempt *Attempt, failure *Failure) (SystemRetryKind, time.Duration) {
	if failure.Charged {
		return "", 0
	}
	if policy := task.Offering.FailedJobRetry; policy != nil && failure.JobResendable && !failure.Retryable &&
		attempt.UpstreamJob != nil && attempt.FailedJobRetries < policy.MaxRetries {
		attempt.FailedJobRetries++
		backoff := RetryPolicy{InitialBackoff: policy.InitialBackoff, MaxBackoff: policy.MaxBackoff}
		return SystemRetryFailedJob, m.taskRetryDelay(backoff, attempt.FailedJobRetries, failure.RetryAfter)
	}
	if failure.Retryable && retryAllowed(task, attempt, failure) {
		return SystemRetryAttempt, m.taskRetryDelay(task.Offering.Retry, attempt.Ordinal, failure.RetryAfter)
	}
	return "", 0
}

// retryAllowed reports whether Offering.Retry still has a run left after attempt
// for the class of failure.
// 被限流排队的尝试与失败作业的重提不计入 max_attempts：有效序号扣除两者。
func retryAllowed(task Task, attempt *Attempt, failure *Failure) bool {
	return task.Offering.Retry.Allows(failure.Class, attempt.Ordinal+1-attempt.RateLimitQueued-attempt.FailedJobRetries)
}

// finalAfterResend keeps the doubt about an earlier job of the Task (#1215):
// whether that failed job was charged is not proven, so a repeat may be charged
// again even when the last create was never accepted. Retryable false is what
// makes the retry card say so and the Agent leave the repeat to the person. The
// same holds for a failure that reports a charge itself (#1329).
func finalAfterResend(attempt *Attempt, failure *Failure) *Failure {
	if attempt.FailedJobRetries == 0 && !failure.Charged || !failure.Retryable {
		return failure
	}
	final := *failure
	final.Retryable = false
	return &final
}

// unconfirmedTimeout leaves a paid job that the provider accepted and then ended
// as timed out to the person (#1360), unless the provider says that nothing was
// charged (Failure.NotCharged) or that it was (Charged, its own rule). The
// general refund rule of a provider is no statement about this job. An upload
// that timed out has no job yet, and a step at a price of zero charges nothing.
func unconfirmedTimeout(offering Offering, attempt *Attempt, failure *Failure) *Failure {
	if failure.Class != FailureTimedOut || failure.Charged || failure.NotCharged ||
		attempt.UpstreamJob == nil || !bills(offering) {
		return failure
	}
	unconfirmed := *failure
	unconfirmed.ChargeUnconfirmed, unconfirmed.Retryable, unconfirmed.JobResendable = true, false, false
	return &unconfirmed
}

// bills reports whether a run of the Offering costs anything: a metered
// provider also runs steps at a price of zero.
func bills(offering Offering) bool {
	return offering.CreditsMetered && (offering.NativePricing == nil || !offering.NativePricing.Free())
}

// logSystemRetry records a failed Attempt the Task goes on from. The upstream
// job ID is what a charge is looked up by in the Provider's own records.
func (m *Module) logSystemRetry(task Task, attempt *Attempt, failure *Failure, delay time.Duration) {
	job := ""
	if attempt.UpstreamJob != nil {
		job = attempt.UpstreamJob.RemoteID
	}
	m.logger.Warn("generation attempt failed, retry scheduled",
		"task_id", task.ID,
		"attempt_id", string(attempt.ID),
		"ordinal", attempt.Ordinal,
		"provider_id", task.Offering.ProviderID,
		"offering_id", string(task.Offering.ID),
		"system_retry", string(failure.SystemRetry),
		"remote_id", job,
		"class", string(failure.Class),
		"upstream_status", failure.UpstreamStatus,
		"upstream_code", failure.UpstreamCode,
		"upstream_excerpt", failure.UpstreamExcerpt,
		"detail", failure.SafeDetail,
		"delay_ms", delay.Milliseconds(),
	)
}
