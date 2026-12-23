package schema

// ErrorClassRule 声明一条上游错误词汇到失败分类的映射结果。
type ErrorClassRule struct {
	Class     string `json:"class"`
	Retryable bool   `json:"retryable,omitempty"`
	// BeforeStatusRanges makes a code of upstream_code_map outrank
	// http_status_ranges, for a refusal whose code is more specific than its
	// status (a Meshy 402 plan_upgrade_required is no empty account, #1194).
	BeforeStatusRanges bool `json:"before_status_ranges,omitempty"`
}

// HTTPStatusClass 声明一段 HTTP 状态码区间的通用分类。
type HTTPStatusClass struct {
	Min       int    `json:"min"`
	Max       int    `json:"max"`
	Class     string `json:"class"`
	Retryable bool   `json:"retryable,omitempty"`
}

// ErrorMessageMatcher 按上游错误消息文本匹配分类。
type ErrorMessageMatcher struct {
	Equals      string   `json:"equals,omitempty"`
	ContainsAll []string `json:"contains_all,omitempty"`
	ContainsAny []string `json:"contains_any,omitempty"`
	Class       string   `json:"class"`
	Retryable   bool     `json:"retryable,omitempty"`
	// BeforeStatusRanges makes a hit outrank http_status_ranges, for a refusal
	// whose message is more specific than its status (a Meshy 402 that names
	// the key's credit limit, not the account balance, #93).
	BeforeStatusRanges bool `json:"before_status_ranges,omitempty"`
	// HTTPStatus limits the matcher to responses whose HTTP status lies in the
	// range. Absent, the matcher applies to every status. A message that is
	// only meaningful under one status (Meshy's "credit limit" under 402)
	// declares it here instead of classifying the same words under any status.
	HTTPStatus *StatusRange `json:"http_status,omitempty"`
}

// StatusRange is an inclusive range of HTTP status codes.
type StatusRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// Contains reports whether status lies in the range.
func (r StatusRange) Contains(status int) bool { return status >= r.Min && status <= r.Max }

// ErrorFieldPaths 声明错误证据在响应 JSON 中的取值路径（点分段）。
type ErrorFieldPaths struct {
	TypePath    string `json:"type_path,omitempty"`
	CodePath    string `json:"code_path,omitempty"`
	MessagePath string `json:"message_path,omitempty"`
	StatusPath  string `json:"status_path,omitempty"`
}

// ErrorMapping 是连接级错误词汇表：HTTP 状态区间、上游状态/错误码映射、
// 消息匹配器与证据字段路径。未命中任何规则时由通用安全兜底分类。
type ErrorMapping struct {
	HTTPStatusRanges  []HTTPStatusClass         `json:"http_status_ranges,omitempty"`
	UpstreamStatusMap map[string]ErrorClassRule `json:"upstream_status_map,omitempty"`
	UpstreamCodeMap   map[string]ErrorClassRule `json:"upstream_code_map,omitempty"`
	// TaskErrorCodeMap classifies a failed task's own error_code. The request
	// level code (UpstreamCodeMap) and the task level error_code are two
	// vocabularies: a Provider states so explicitly and the same number may
	// carry another meaning, so a task's code is read from this table only. A
	// code absent here stays unclassified (it is kept as evidence and never
	// refines a FailureClass). Empty means the connection declares no task
	// level vocabulary at all.
	TaskErrorCodeMap map[string]ErrorClassRule `json:"task_error_code_map,omitempty"`
	// FailedTaskRetry is the one budget (#1215) of sending again a task the
	// upstream accepted and then reported failed with a TaskErrorCodeMap code
	// declared retryable. The kernel reads it for a public Task, the Adapter
	// for the private child jobs of a Task. Absent in a Catalog from before it:
	// see TaskRetry.
	FailedTaskRetry *FailedTaskRetry      `json:"failed_task_retry,omitempty"`
	MessageMatchers []ErrorMessageMatcher `json:"message_matchers,omitempty"`
	ErrorFields     ErrorFieldPaths       `json:"error_fields,omitempty"`
	// RetryAfterHeader names the header carrying how long to wait after a
	// refusal (Tripo: Retry-After).
	RetryAfterHeader string `json:"retry_after_header,omitempty"`
	// RateLimitResetHeader names the header carrying when the rate limit
	// window resets, as a Unix timestamp in seconds (Tripo:
	// X-RateLimit-Reset). It is the fallback of RetryAfterHeader: a refusal
	// without the former still has a documented wait. Empty means the
	// connection declares no such header.
	RateLimitResetHeader string `json:"rate_limit_reset_header,omitempty"`
}

// StatusRule 声明一个上游任务状态词到观察相位（及失败分类）的映射。
type StatusRule struct {
	Phase     string `json:"phase"`
	Class     string `json:"class,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
	// MaxConsecutive bounds how many polls in a row may return this status
	// word (accepted/running phases only). The poll after the bound ends the
	// attempt as a failure of Class. Zero means no bound.
	//
	// A Provider that documents its bound in time rather than in polls declares
	// MaxDurationSeconds instead: the two bounds answer different questions and
	// a poll count says nothing about how long the upstream has been asked to
	// keep the job open. A Provider that declares both is bounded by whichever
	// passes first.
	MaxConsecutive int `json:"max_consecutive,omitempty"`
	// MaxDurationSeconds bounds how long, in wall-clock time, this status word
	// may be reported in a row (accepted/running phases only). The window opens
	// with the first poll that reports the word and closes as soon as another
	// status word is reported. When it passes, the attempt ends as an ambiguous
	// failure: the upstream result is unknown, so the job is never sent again
	// and the failure is not presented as a retryable one. Zero means no bound.
	MaxDurationSeconds int `json:"max_duration_seconds,omitempty"`
	// Queued marks a status word (accepted phase only) that means the
	// upstream accepted the job but holds it in its own queue (#131).
	Queued bool `json:"queued,omitempty"`
}

// StatusMapping 是连接级任务状态词表：键为上游状态词（小写），
// 值为内核观察相位。未声明的状态词按未知状态协议错误处理。
type StatusMapping struct {
	UpstreamStatus map[string]StatusRule `json:"upstream_status,omitempty"`
	// QueueAheadField is the dot path, within the object that carries the
	// status word, of the count of upstream jobs ahead of a queued job
	// (#131). Optional; read only for a status word declared queued.
	QueueAheadField string `json:"queue_ahead_field,omitempty"`
	// QueueTimeoutSeconds is the Provider's upstream queue wait limit (#136):
	// time an accepted job spends queued does not count toward the job
	// timeout, and an Attempt queued longer than this fails. Each Offering of
	// the connection inherits it unless the Offering declares its own. Zero
	// leaves queue time counted toward the job timeout.
	QueueTimeoutSeconds int `json:"queue_timeout_seconds,omitempty"`
}

// ResponseAlias 声明一类产物在上游响应 output 中的候选字段名：
// 按声明顺序取第一个 HTTP URL 值；Key 参与 claim 幂等标识，
// ClaimID 缺省为 Key（兼容既有 claim ID 模板可显式覆盖）；
// Variant 声明产出的逻辑变体（如转换任务的 "converted"），
// 用于对齐 outputs 的 (role, variant) 资源契约。
type ResponseAlias struct {
	Key     string   `json:"key"`
	ClaimID string   `json:"claim_id,omitempty"`
	Role    string   `json:"role"`
	Variant string   `json:"variant,omitempty"`
	Fields  []string `json:"fields"`
}
