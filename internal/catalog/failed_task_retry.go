package catalog

import (
	"fmt"
	"time"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// validateFailedTaskRetry checks a connection's error_mapping.failed_task_retry
// (#1215). A task-level code declared retryable needs the budget, or the
// declaration would promise a retry nothing bounds; the budget needs such a
// code, or it would do nothing.
func validateFailedTaskRetry(connection ProviderConnectionSchema) error {
	mapping := connection.ErrorMapping
	if mapping == nil {
		return nil
	}
	retryable := false
	for _, rule := range mapping.TaskErrorCodeMap {
		retryable = retryable || rule.Retryable
	}
	policy := mapping.FailedTaskRetry
	if retryable != (policy != nil) {
		return fmt.Errorf("连接 %q 的 error_mapping.failed_task_retry 须与 task_error_code_map 里可重试的码同时声明", connection.ID)
	}
	if policy == nil {
		return nil
	}
	for name, value := range map[string]int{"max_retries": policy.MaxRetries, "private_max_retries": policy.PrivateMaxRetries} {
		if value < 0 || value > schemacontract.MaxFailedTaskRetries {
			return fmt.Errorf("连接 %q 的 error_mapping.failed_task_retry.%s 必须在 0 到 %d 之间", connection.ID, name, schemacontract.MaxFailedTaskRetries)
		}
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
		if connection.ErrorMapping == nil || connection.ErrorMapping.FailedTaskRetry == nil ||
			connection.ErrorMapping.FailedTaskRetry.MaxRetries <= 0 {
			return nil
		}
		policy := connection.ErrorMapping.FailedTaskRetry
		return &schemacontract.FailedJobRetryPolicy{
			MaxRetries:     policy.MaxRetries,
			InitialBackoff: time.Duration(policy.InitialBackoffSeconds) * time.Second,
			MaxBackoff:     time.Duration(policy.MaxBackoffSeconds) * time.Second,
		}
	}
	return nil
}
