package tripo

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// A task the upstream accepted and then reported failed may be sent again only
// for a transient reason of its own. Both callers read one declaration, the
// connection's error_mapping (#1215): task_error_code_map says which codes are
// transient, failed_task_retry how often and after how long. The kernel spends
// the public Task's budget (generation.Failure.JobResendable), the Adapter the
// private conversion children's.

// taskErrorCodeRetryable 报告一个失败任务的 error_code 是否被任务级词表声明
// 为可重试（瞬时类）。未声明、声明为不可重试或没有码的任务都不是瞬时失败：
// 确定性失败（1004 参数无效、2008 内容策略、2018 模型过于复杂等）重发不会成功。
func (a *Adapter) taskErrorCodeRetryable(code string) bool {
	if code == "" || a.errorMapping == nil {
		return false
	}
	rule, ok := a.errorMapping.TaskErrorCodeMap[code]
	return ok && rule.Retryable
}

// failedTaskResendable reports whether a public Task's failed job may be sent
// again: a declared status word, a transient code, and no reading of the task
// itself that says it was charged. The billing page says failed tasks are not
// charged but does not go into error codes, so a positive credits_consumed
// outweighs it.
func (a *Adapter) failedTaskResendable(status, code string, credits json.RawMessage) bool {
	return slices.Contains(a.errorMapping.TaskRetry().Statuses, status) && a.taskErrorCodeRetryable(code) && nothingConsumed(credits)
}

// nothingConsumed accepts an absent, null or zero credits_consumed.
func nothingConsumed(credits json.RawMessage) bool {
	trimmed := bytes.TrimSpace(credits)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return true
	}
	var value float64
	return json.Unmarshal(trimmed, &value) == nil && value == 0
}

// reportsCharge accepts a positive credits_consumed only. A task shows its
// price from the queued poll on, so only one that ended failed, or succeeded,
// states a charge this way (#1329); a missing or unreadable value states none.
func reportsCharge(credits json.RawMessage) bool {
	var value float64
	return json.Unmarshal(credits, &value) == nil && value > 0
}

// chargedChildren counts the format's children that ended (not the ones of
// unknown outcome) and report a charge.
func chargedChildren(item conversionItem) int {
	charged := 0
	for _, attempt := range item.Attempts {
		if attempt.Outcome != conversionAttemptUnknown && reportsCharge(attempt.CreditsConsumed) {
			charged++
		}
	}
	return charged
}

// markPaidFailure marks a Task that failed after its base task or one of its
// private conversions reported a charge (#1329): the Task has no result for
// that money. A conversion that failed for a transient reason of the
// upstream's own then gives the Task that class, so the person may retry it in
// one step. A failure that charged nothing stays as it is, and so does one of
// unknown outcome, which already counts as possibly charged.
func (a *Adapter) markPaidFailure(observation generation.Observation, baseCredits json.RawMessage, conversions map[string]conversionItem) {
	failure := observation.Failure
	if observation.Phase != generation.UpstreamFailed || failure == nil || failure.Ambiguous {
		return
	}
	if !paidWork(baseCredits, conversions) {
		return
	}
	failure.Charged = true
	for _, format := range slices.Sorted(maps.Keys(conversions)) {
		item := conversions[format]
		class, known := a.mappedTaskErrorClass(item.LastErrorCode)
		if failure.UpstreamCode == "" && item.Status == conversionItemFailed && known && a.taskErrorCodeRetryable(item.LastErrorCode) {
			failure.Class, failure.UpstreamCode = class, item.LastErrorCode
		}
	}
}

// markPaidError is markPaidFailure for an observation that ends in an error: a
// conversion the upstream refused (an empty account, say) after a paid base
// ends the Task as well. A retryable error only defers the poll and stays as it
// is, and so does an ambiguous one.
func (a *Adapter) markPaidError(err error, baseCredits json.RawMessage, conversions map[string]conversionItem) error {
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.Retryable || provider.Failure.Ambiguous ||
		!paidWork(baseCredits, conversions) {
		return err
	}
	charged := *provider.Failure
	charged.Charged = true
	return &generation.ProviderError{Failure: &charged, Cause: err}
}

// paidWork reports whether the base task or an ended conversion of it reports
// a charge.
func paidWork(baseCredits json.RawMessage, conversions map[string]conversionItem) bool {
	if reportsCharge(baseCredits) {
		return true
	}
	for _, item := range conversions {
		if chargedChildren(item) > 0 {
			return true
		}
	}
	return false
}
