package catalog

import (
	"fmt"
	"time"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// validateFailedTaskRetry checks a connection's error_mapping.failed_task_retry
// (#1215). It may be absent: a Catalog from before it keeps its old behavior
// (schemacontract.ErrorMapping.TaskRetry). A budget needs a task-level code
// declared retryable, or it would do nothing.
func validateFailedTaskRetry(connection ProviderConnectionSchema) error {
	mapping := connection.ErrorMapping
	if mapping == nil || mapping.FailedTaskRetry == nil {
		return nil
	}
	policy, retryable := mapping.FailedTaskRetry, false
	for _, rule := range mapping.TaskErrorCodeMap {
		retryable = retryable || rule.Retryable
	}
	if !retryable {
		return fmt.Errorf("连接 %q 的 error_mapping.failed_task_retry 需要 task_error_code_map 里有可重试的码", connection.ID)
	}
	for name, value := range map[string]int{"max_retries": policy.MaxRetries, "private_max_retries": policy.PrivateMaxRetries} {
		if value < 0 || value > schemacontract.MaxFailedTaskRetries {
			return fmt.Errorf("连接 %q 的 error_mapping.failed_task_retry.%s 必须在 0 到 %d 之间", connection.ID, name, schemacontract.MaxFailedTaskRetries)
		}
	}
	if policy.PrivateMaxChargedRetries < 0 || policy.PrivateMaxChargedRetries > policy.PrivateMaxRetries {
		return fmt.Errorf("连接 %q 的 error_mapping.failed_task_retry.private_max_charged_retries 必须在 0 到 private_max_retries 之间", connection.ID)
	}
	if policy.InitialBackoffSeconds <= 0 || policy.MaxBackoffSeconds < policy.InitialBackoffSeconds {
		return fmt.Errorf("连接 %q 的 error_mapping.failed_task_retry 退避秒数必须为正且上限不小于初始值", connection.ID)
	}
	if len(policy.Statuses) == 0 {
		return fmt.Errorf("连接 %q 的 error_mapping.failed_task_retry.statuses 不能为空", connection.ID)
	}
	for _, status := range policy.Statuses {
		if connection.StatusMapping == nil || connection.StatusMapping.UpstreamStatus[status].Phase != "failed" {
			return fmt.Errorf("连接 %q 的 error_mapping.failed_task_retry.statuses 含未声明为 failed 相位的状态词 %q", connection.ID, status)
		}
	}
	return nil
}

// failedJobRetry is the public half of the failed_task_retry declaration of the
// connection serving adapterKey, as an Offering freezes it; nil when the
// connection declares none or a budget of zero.
func failedJobRetry(connections []ProviderConnectionSchema, adapterKey string) *schemacontract.FailedJobRetryPolicy {
	for _, connection := range connections {
		if connection.AdapterKey != adapterKey {
			continue
		}
		policy := connection.ErrorMapping.TaskRetry()
		if policy.MaxRetries <= 0 {
			return nil
		}
		return &schemacontract.FailedJobRetryPolicy{
			MaxRetries:     policy.MaxRetries,
			InitialBackoff: time.Duration(policy.InitialBackoffSeconds) * time.Second,
			MaxBackoff:     time.Duration(policy.MaxBackoffSeconds) * time.Second,
		}
	}
	return nil
}
