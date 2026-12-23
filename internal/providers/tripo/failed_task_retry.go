package tripo

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// A task the upstream accepted and then reported failed may be sent again only
// for a transient reason of its own. Both callers read one declaration, the
// connection's error_mapping (#1215): task_error_code_map says which codes are
// transient, failed_task_retry how often and after how long. The kernel spends
// the public Task's budget (generation.Failure.JobResendable), the Adapter the
// private conversion children's.

// failedTaskRetry is the declared budget; the zero value sends nothing again.
func (a *Adapter) failedTaskRetry() schema.FailedTaskRetry {
	if a.errorMapping == nil || a.errorMapping.FailedTaskRetry == nil {
		return schema.FailedTaskRetry{}
	}
	return *a.errorMapping.FailedTaskRetry
}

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
	return slices.Contains(a.failedTaskRetry().Statuses, status) && a.taskErrorCodeRetryable(code) && nothingConsumed(credits)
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
