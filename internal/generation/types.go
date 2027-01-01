package generation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

type TaskID string
type AttemptID string
type AssetID string
type OwnerID string
type OfferingID = schema.OfferingID
type NativeQuote = schema.NativeQuote
type NativeAmount = schema.NativeAmount

// B5 契约解耦：叶子词表迁入 internal/schema，此处别名再导出保持
// 既有调用面（generation.X = schema.X，同一底层类型）。
type Capability = schema.Capability

const (
	TextToImage      = schema.TextToImage
	ImageToImage     = schema.ImageToImage
	TextTo3D         = schema.TextTo3D
	ImageTo3D        = schema.ImageTo3D
	ImageToMultiview = schema.ImageToMultiview
	EditMultiview    = schema.EditMultiview
	Remesh           = schema.Remesh
	Retexture        = schema.Retexture
	Rigging          = schema.Rigging
	Animation        = schema.Animation
	BackgroundRemove = schema.BackgroundRemove
	FormatConversion = schema.FormatConversion
	AssetRecovery    = schema.AssetRecovery
	RigCheck         = schema.RigCheck
	ModelSplit       = schema.ModelSplit
	ModelMerge       = schema.ModelMerge
	ModelImport      = schema.ModelImport
)

type CapabilityDomain = schema.CapabilityDomain

const (
	DomainImage      = schema.DomainImage
	DomainModel3D    = schema.DomainModel3D
	DomainProcessing = schema.DomainProcessing
)

type TaskState = schema.TaskState

const (
	TaskQueued        = schema.TaskQueued
	TaskRunning       = schema.TaskRunning
	TaskMaterializing = schema.TaskMaterializing
	TaskSucceeded     = schema.TaskSucceeded
	TaskFailed        = schema.TaskFailed
	TaskCanceled      = schema.TaskCanceled
)

type AttemptState string

const (
	AttemptQueued            AttemptState = "QUEUED"
	AttemptSubmitting        AttemptState = "SUBMITTING"
	AttemptRunning           AttemptState = "RUNNING"
	AttemptUpstreamSucceeded AttemptState = "UPSTREAM_SUCCEEDED"
	AttemptFailed            AttemptState = "FAILED"
	AttemptSubmissionUnknown AttemptState = "SUBMISSION_UNKNOWN"
	AttemptCanceled          AttemptState = "CANCELED"
	// AttemptDeliveryCompleted is a local terminal Attempt (#330): the
	// failed Task's own bytes were validated and registered from a related
	// delivered conversion. It has no Job, Opaque, dispatch or observation.
	AttemptDeliveryCompleted AttemptState = "DELIVERY_COMPLETED"
)

type UpstreamPhase string

const (
	// UpstreamPreparing persists a private prerequisite receipt before a real Job exists.
	UpstreamPreparing UpstreamPhase = "PREPARING"
	UpstreamAccepted  UpstreamPhase = "ACCEPTED"
	UpstreamRunning   UpstreamPhase = "RUNNING"
	UpstreamCompleted UpstreamPhase = "COMPLETED"
	UpstreamFailed    UpstreamPhase = "FAILED"
	UpstreamCanceled  UpstreamPhase = "CANCELED"
)

type FailureClass = schema.FailureClass

const (
	FailureInvalidInput        = schema.FailureInvalidInput
	FailureAuthentication      = schema.FailureAuthentication
	FailureRateLimited         = schema.FailureRateLimited
	FailureTransport           = schema.FailureTransport
	FailureTimedOut            = schema.FailureTimedOut
	FailureRejected            = schema.FailureRejected
	FailureInsufficientBalance = schema.FailureInsufficientBalance
	FailureCredentialQuota     = schema.FailureCredentialQuota
	FailurePlanUpgradeRequired = schema.FailurePlanUpgradeRequired
	FailureUpstreamDenied      = schema.FailureUpstreamDenied
	FailureUpstreamUnavailable = schema.FailureUpstreamUnavailable
	FailureSubmissionUnknown   = schema.FailureSubmissionUnknown
	FailureIntegrity           = schema.FailureIntegrity
	FailureProtocol            = schema.FailureProtocol
	FailureInternal            = schema.FailureInternal
	FailureSourceExpired       = schema.FailureSourceExpired
	FailureContentRejected     = schema.FailureContentRejected
	// FailureUpstreamQueueTimeout: an accepted job waited in the upstream
	// queue past the Offering's queue wait limit (#136).
	FailureUpstreamQueueTimeout = schema.FailureUpstreamQueueTimeout
)

// FailureReasonAdapterUnavailable is the Schema message key of the reason of a
// Task whose Offering's adapter is not registered (#1169).
const FailureReasonAdapterUnavailable = schema.FailureReasonAdapterUnavailable

// FailureReasonAdapterUnavailableAfterSubmit is the same cause found after the
// upstream accepted the job, which may have been charged (#1196).
const FailureReasonAdapterUnavailableAfterSubmit = schema.FailureReasonAdapterUnavailableAfterSubmit

// FailureReasonCanceledByUser is the Schema message key of the reason of a
// Task the person stopped (#1242).
const FailureReasonCanceledByUser = schema.FailureReasonCanceledByUser

// FailureReasonCanceledByUserMayCharge is the same stop of a Task the provider
// may still charge for (#1413).
const FailureReasonCanceledByUserMayCharge = schema.FailureReasonCanceledByUserMayCharge

// FailureReasonModelTooLarge is the Schema message key of the reason of a Task
// whose required model file is larger than its limit (#1395).
const FailureReasonModelTooLarge = schema.FailureReasonModelTooLarge

type Failure struct {
	Class      FailureClass `json:"class"`
	Retryable  bool         `json:"retryable"`
	Ambiguous  bool         `json:"ambiguous,omitempty"`
	SafeDetail string       `json:"detail"`
	// Charged is the upstream's own statement that the job behind this failure
	// was charged (#1329): a finished upstream task that reports a positive
	// consumption. Unlike Ambiguous the outcome is known, so the person may
	// retry in one step; a repeat by the Agent or MCP waits for a person. It is
	// never set from silence: a Provider that does not report a consumption, or
	// a failure stored before the field existed, leaves it false.
	Charged bool `json:"charged,omitempty"`
	// NotCharged is the opposite statement about a job the upstream itself ended
	// as canceled (#1398) or failed (#1360): it reports that nothing was
	// consumed, or its billing rules say a canceled job is free. Like Charged it
	// is never set from silence.
	NotCharged bool `json:"not_charged,omitempty"`
	// ChargeUnconfirmed marks a paid job the upstream accepted and then ended as
	// timed out without either statement (#1360). The kernel sets it, together
	// with Retryable false: the system does not send the job again, a repeat by
	// the Agent or MCP waits for a person, and the person may retry in one step
	// on a card that says it may charge again. A failure stored before the field
	// existed leaves it false.
	ChargeUnconfirmed bool `json:"charge_unconfirmed,omitempty"`
	// Reason is the Schema message key (failure.reason.<code>) of a specific,
	// person-facing cause the Provider can name without an upstream: the file
	// a person chose cannot be imported because of Draco compression, say
	// (#953). The public projection resolves it in the reader's language and
	// it replaces the generic class text; ReasonArg fills the message's one
	// {detail} placeholder (a format or extension name). Platform-written,
	// never taken from an upstream response.
	Reason    string `json:"reason,omitempty"`
	ReasonArg string `json:"reason_arg,omitempty"`
	// UserCancellation is what a person's own stop of the Task cost, as the
	// kernel could prove it then (#1444); read it with UserCanceled.
	UserCancellation UserCancellation `json:"user_cancellation,omitempty"`
	// RateLimitQueued 标记这次失败是被上游明确限流拒绝、任务排队等待而不是
	// 消耗重试次数的尝试（attempt.rate_limit_queued）。只落库在 Attempt 的
	// failure_json 里，用来把"排队"与"已计入 max_attempts 的限流重试"区分开。
	RateLimitQueued bool `json:"rate_limit_queued,omitempty"`
	// SystemRetry marks an Attempt's failure the kernel answered with a new
	// Attempt of the same Task, by which budget (#1215, #1309). It is written
	// in the commit that schedules the retry, so a restart counts the same
	// retries; a Task's final failure never carries it.
	SystemRetry SystemRetryKind `json:"system_retry,omitempty"`
	// JobResendable is the Provider's fact that an accepted job ended failed
	// for a transient reason of the upstream's own, with a code the connection
	// declares retryable (#1215). Retryable stays false: whether such a job was
	// charged is not proven, which the person's retry card has to say. The
	// kernel sends the job again within Offering.FailedJobRetry. Never stored.
	JobResendable bool `json:"-"`
	// UpstreamStatus/UpstreamCode/UpstreamExcerpt 是内部取证字段：仅落库、
	// 日志与管理侧诊断使用，禁止进入面向用户的文案投影。
	UpstreamStatus  int           `json:"upstream_status,omitempty"`
	UpstreamCode    string        `json:"upstream_code,omitempty"`
	UpstreamExcerpt string        `json:"upstream_excerpt,omitempty"`
	RetryAfter      time.Duration `json:"-"`
}

func (f *Failure) Error() string {
	if f == nil {
		return ""
	}
	return f.SafeDetail
}

// SystemRetryKind names the budget a system retry was spent from.
type SystemRetryKind string

const (
	// SystemRetryAttempt: Offering.Retry, by failure class.
	SystemRetryAttempt SystemRetryKind = "attempt"
	// SystemRetryFailedJob: Offering.FailedJobRetry (#1215).
	SystemRetryFailedJob SystemRetryKind = "failed_job"
)

// SystemRetry says which Attempt of a Task the system is on and why the one
// before failed (#1309).
type SystemRetry struct {
	// Attempt is the 1-based number of the current run: the system retries so
	// far plus one. Waiting out an upstream rate limit is not a run.
	Attempt     int
	LastFailure *Failure
}

type RetryPolicy = schema.RetryPolicy

type PresentationSurface = schema.PresentationSurface

const (
	SurfaceTask     = schema.SurfaceTask
	SurfaceProvider = schema.SurfaceProvider
	SurfaceHidden   = schema.SurfaceHidden
	SurfaceReadOnly = schema.SurfaceReadOnly
)

type PresentationControl = schema.PresentationControl

const (
	ControlSelect      = schema.ControlSelect
	ControlText        = schema.ControlText
	ControlBoolean     = schema.ControlBoolean
	ControlNumber      = schema.ControlNumber
	ControlSlider      = schema.ControlSlider
	ControlAsset       = schema.ControlAsset
	ControlMultiSelect = schema.ControlMultiSelect
)

type ParameterPresentation = schema.ParameterPresentation

type ParameterCondition = schema.ParameterCondition
type ParameterNotice = schema.ParameterNotice

type ParameterSemantic = schema.ParameterSemantic

const (
	SemanticPrompt         = schema.SemanticPrompt
	SemanticMask           = schema.SemanticMask
	SemanticNegativePrompt = schema.SemanticNegativePrompt
	SemanticReferenceImage = schema.SemanticReferenceImage
	SemanticReferenceViews = schema.SemanticReferenceViews
	SemanticPolycount      = schema.SemanticPolycount
	SemanticOutputSize     = schema.SemanticOutputSize
	SemanticQuality        = schema.SemanticQuality
	SemanticTextureSize    = schema.SemanticTextureSize

	SemanticSourceTask  = schema.SemanticSourceTask
	SemanticSourceAsset = schema.SemanticSourceAsset
	SemanticSourceURL   = schema.SemanticSourceURL
	SemanticAction      = schema.SemanticAction
)

// SemanticReferenceImageLabels is its own declaration: it is longer than the
// names above, and adding it to their block would realign every line of it.
const SemanticReferenceImageLabels = schema.SemanticReferenceImageLabels

type ImageSizeConstraint = schema.ImageSizeConstraint

type Parameter = schema.Parameter

type ParameterOption = schema.ParameterOption

// 资源交付类别与产物槽位契约（B5 迁入 internal/schema）。
type AssetRequirement = schema.AssetRequirement

const (
	AssetDeliveryRequired   = schema.AssetDeliveryRequired
	AssetDeliveryBackground = schema.AssetDeliveryBackground
	AssetDeliveryOnDemand   = schema.AssetDeliveryOnDemand
	VariantCaseVerbatim     = schema.VariantCaseVerbatim
	VariantCaseLower        = schema.VariantCaseLower
	VariantCaseUpper        = schema.VariantCaseUpper
)

// SelectionVariant 按声明从选中值派生逐项槽位的变体（唯一实现：内核槽位
// 展开与 Provider 产物/断言身份共用）。未声明 VariantPrefix 时返回空串
// （不可派生 → 调用方按未声明处理）。
func SelectionVariant(requirement AssetRequirement, value string) string {
	if requirement.VariantPrefix == "" || value == "" {
		return ""
	}
	switch requirement.VariantCase {
	case VariantCaseLower:
		return requirement.VariantPrefix + strings.ToLower(value)
	case VariantCaseUpper:
		return requirement.VariantPrefix + strings.ToUpper(value)
	default:
		return requirement.VariantPrefix + value
	}
}

type PostSuccessPolicy = schema.PostSuccessPolicy

// 0022 资源态（内核所有，§6.5）。状态机：pending → ready（合并落地）|
// incomplete（deadline finalizer）| failed/denied/abandoned（Provider 经
// Observation.ResourceUpdates 断言，内核只做通用合法性校验，不解释
// Provider 私有语义）；终态资源态不可逆。
type ResourceStateCode string

const (
	ResourcePending    ResourceStateCode = "pending"
	ResourceReady      ResourceStateCode = "ready"
	ResourceIncomplete ResourceStateCode = "incomplete"
	ResourceFailed     ResourceStateCode = "failed"
	ResourceDenied     ResourceStateCode = "denied"
	ResourceAbandoned  ResourceStateCode = "abandoned"
)

// ResourceState 是单个声明槽位的持久状态；Reason 是文案键（公开投影只
// 输出解析后的安全文本，不泄漏原始键调度语义），Deadline 为 RFC3339。
type ResourceState struct {
	State    ResourceStateCode `json:"state"`
	Reason   string            `json:"reason,omitempty"`
	Deadline time.Time         `json:"deadline,omitempty"`
	// SettledAt 是该槽位离开 pending 的时间（#1358）；升级前已结束的槽位没有。
	SettledAt time.Time `json:"settled_at,omitzero"`
}

// ResourceUpdate 是 Provider 对非必需资源槽位的通用状态断言（有限枚举，
// 无 per-format 语义）：目标按 (Role, Variant 或 VariantPrefix) 指向
// 冻结快照声明的 background/on-demand 槽位；失败族（failed/denied/
// abandoned）是 Provider 可独立断言的降级事实；ready 只是"上游工作已
// 完成"的声明——内核仍要求已提交的本地持久资产证据才落 READY（回顾性
// 整改 P1：上游完成 ≠ 本地 READY），无证据时保守忽略（槽位保持 pending，
// 由后续轮次或 deadline finalizer 依据资产事实收尾）。内核校验声明存在
// 与 pending → 终态的单向转移后落库。
type ResourceUpdate struct {
	Role          string            `json:"role"`
	Variant       string            `json:"variant,omitempty"`
	VariantPrefix string            `json:"variant_prefix,omitempty"`
	State         ResourceStateCode `json:"state"`
	Reason        string            `json:"reason,omitempty"`
}

// ResourceSlotState 是成功后观察期内核持有的公开资源槽位身份与状态
// （§6.5 通用键；回顾性整改 P1/P2）。只读地告知 Provider 哪些期望项仍未
// 兑现，使其能只对未决槽位继续私有工作（重发产物声明/刷新签名定位符），
// 而不必猜测内核是否已落盘；不含任何 Provider 私有语义，也不允许
// Provider 反向驱动内核状态（断言仍只经 Observation.ResourceUpdates）。
type ResourceSlotState struct {
	Role          string            `json:"role"`
	Variant       string            `json:"variant,omitempty"`
	VariantPrefix string            `json:"variant_prefix,omitempty"`
	Group         string            `json:"group,omitempty"`
	State         ResourceStateCode `json:"state"`
}

type InputRule = schema.InputRule

type Offering = schema.Offering

type CostDeclaration = schema.CostDeclaration

type CostPolicy = schema.CostPolicy

type CostPolicyMessages = schema.CostPolicyMessages

type ExecutionMessages = schema.ExecutionMessages

type CancellationPolicy = schema.CancellationPolicy

type Task struct {
	NativeQuote    *NativeQuote    `json:"native_quote,omitempty"`
	ID             TaskID          `json:"id"`
	OwnerID        OwnerID         `json:"owner_id"`
	SessionID      string          `json:"session_id,omitempty"`
	Capability     Capability      `json:"capability"`
	Offering       Offering        `json:"offering"`
	Input          json.RawMessage `json:"input"`
	RequestHash    string          `json:"-"`
	IdempotencyKey string          `json:"-"`
	// Admission is a server-constructed, single-operation grant reference.
	// The repository verifies it against its persisted human decision and the
	// frozen PreparedInput in the same transaction that creates this Task.
	Admission *ExecutionAdmission `json:"-"`
	// Conversion names the declared paid format conversion this new Task runs,
	// when the frozen Offering and input match one. It is not persisted: the
	// repository re-reads each stored Task through the same Schema rule. A
	// guarded repository refuses a new conversion whose exact source and
	// target formats already belong to an active Task of the same owner and
	// session (#330).
	Conversion          *ConversionIntent `json:"-"`
	State               TaskState         `json:"state"`
	Progress            int               `json:"progress"`
	Failure             *Failure          `json:"failure,omitempty"`
	CurrentAttemptID    AttemptID         `json:"-"`
	MaterializeFailures int               `json:"-"`
	NextActionAt        time.Time         `json:"-"`
	Version             int64             `json:"version"`
	CreatedAt           time.Time         `json:"created_at"`
	UpdatedAt           time.Time         `json:"updated_at"`
	FinishedAt          *time.Time        `json:"finished_at,omitempty"`
	Assets              []Asset           `json:"assets"`
	ProviderData        json.RawMessage   `json:"-"`
	// Resources 是 0022 资源态（generation_tasks.resource_state_json，
	// §6.5）：nil = 无成功后观察（旧任务/未声明 observe）。内核所有，
	// 不进入任务 JSON 序列化，公开面只走 resources[] 投影。
	Resources map[string]ResourceState `json:"-"`
	// UpstreamJobCreatedAt is when the Task that holds this Task's upstream
	// job was created, when that is another Task (#326: a #295 refetch is
	// delivered by its failed source's job); zero means CreatedAt. Read
	// only, filled by the kernel's task reads.
	UpstreamJobCreatedAt time.Time `json:"-"`
	// UpstreamJobGone: a later step naming this Task's upstream job failed
	// because the Provider no longer keeps it (source_expired, #326). Read
	// only, filled by the kernel's task reads.
	UpstreamJobGone bool `json:"-"`
	// RetryOutlook is where the person goes on after this Task failed as a #295
	// refetch, a flow's step or a charged Task; nil for any other failure
	// (#1348). Read only, filled by the kernel's task reads.
	RetryOutlook *RetryOutlook `json:"-"`
	// DeliveryCompleted reports that the current Attempt is a local delivery
	// completion (#330). Read only; ordinary execution never sets it.
	DeliveryCompleted bool `json:"-"`
	// RateLimitQueued reports that the task is waiting in the queue because its
	// current Attempt was refused by an upstream rate limit and the Task was
	// queued again without spending a retry. Read only, derived from the
	// current Attempt's failure; the public state stays QUEUED.
	RateLimitQueued bool `json:"-"`
	// UpstreamQueue is the upstream queue the running Attempt's last
	// observation reported (#131). Read only, derived from the current
	// Attempt; nil when the Task is not running or the upstream reports no
	// queue.
	UpstreamQueue *UpstreamQueue `json:"-"`
	// Notices are the public, non-fatal facts of a SUCCEEDED Task (#284): the
	// pictures a batch did not matte, so the Task is a success that did not
	// deliver everything it was asked for. Read only, derived from the current
	// Attempt's completion observation; written only by the kernel. Empty for
	// a Task that is not succeeded or delivered everything.
	Notices []TaskNotice `json:"-"`
	// SystemRetry is set once the system retried the Task by itself (#1309).
	// Read only, derived from the failures of its earlier Attempts.
	SystemRetry *SystemRetry `json:"-"`
}

// NoticePartialInputs is the notice of a completed batch in which some of the
// submitted pictures produced no result (#284). The Schema message
// task.notice.partial_inputs says it without naming them; when Inputs are
// listed, task.notice.partial_inputs_named names them.
const NoticePartialInputs = "partial_inputs"

// TaskNotice is one public, non-fatal fact about a Task that succeeded (#284):
// the Provider's completion observation says part of the request did not come
// out, and the Task, which is still a success, carries that so the person and
// the Agent can say it. Code is a stable name whose copy the Schema owns
// (messages task.notice.<code>, and task.notice.<code>_named when Inputs are
// listed); Inputs are 1-based positions among the pictures the Task submitted,
// in the order submitted, and are empty when the Provider cannot say which. A
// notice never changes the Task's state, assets or failure.
type TaskNotice struct {
	Code   string `json:"code"`
	Inputs []int  `json:"inputs,omitempty"`
	// Formats are the output variants a formats_oversize notice names (#1395),
	// which only the kernel writes, or a Provider's formats_source_oversize
	// notice (#1467); LimitBytes is the limit the latter exceeded.
	Formats    []string `json:"formats,omitempty"`
	LimitBytes int64    `json:"limit_bytes,omitempty"`
}

const (
	// maxTaskNotices and maxNoticeInputs bound what one completion can carry:
	// a notice is a sentence for a person, not a payload.
	maxTaskNotices  = 4
	maxNoticeInputs = 200
)

// normalizeNotices keeps the notices a completion observation reported that
// the public projection can carry: a code of lowercase letters, digits and
// underscores that no earlier notice already used, with its positions as
// positive, distinct, ascending integers. Anything else is dropped rather than
// refused: a notice is advice, and a malformed one must never cost a paid
// result its delivery. It returns nil when nothing is left.
func normalizeNotices(notices []TaskNotice) []TaskNotice {
	var kept []TaskNotice
	seen := map[string]bool{}
	for _, notice := range notices {
		if len(kept) == maxTaskNotices {
			break
		}
		if !validNoticeCode(notice.Code) || seen[notice.Code] {
			continue
		}
		if notice.Code == schema.NoticeFormatsSourceOversize {
			if notice, valid := normalizeSourceOversize(notice); valid {
				seen[notice.Code] = true
				kept = append(kept, notice)
			}
			continue
		}
		seen[notice.Code] = true
		positions := map[int]bool{}
		var inputs []int
		for _, position := range notice.Inputs {
			if position > 0 && !positions[position] && len(inputs) < maxNoticeInputs {
				positions[position] = true
				inputs = append(inputs, position)
			}
		}
		sort.Ints(inputs)
		kept = append(kept, TaskNotice{Code: notice.Code, Inputs: inputs})
	}
	return kept
}

func validNoticeCode(code string) bool {
	if code == "" || len(code) > 48 || code[0] < 'a' || code[0] > 'z' {
		return false
	}
	for _, character := range code {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '_' {
			return false
		}
	}
	return true
}

// UpstreamQueuedReason is the public queue reason of a running Task whose
// accepted upstream job waits in the Provider's own queue (#131).
const UpstreamQueuedReason = "upstream_queued"

// UpstreamQueue reports that the upstream accepted a job but holds it in its
// own queue (#131). Ahead is how many upstream jobs are ahead of it, when the
// upstream says so.
type UpstreamQueue struct {
	Ahead *int `json:"ahead,omitempty"`
}

// UpstreamQueuedAt is the Attempt's upstream queue time up to now (#136).
func (a Attempt) UpstreamQueuedAt(now time.Time) time.Duration {
	queued := a.UpstreamQueuedFor
	if !a.UpstreamQueuedSince.IsZero() && now.After(a.UpstreamQueuedSince) {
		queued += now.Sub(a.UpstreamQueuedSince)
	}
	return queued
}

// trackUpstreamQueue records the queue an observation reports and keeps the
// Attempt's queue clock (#136): a stretch opens when the job is first
// reported queued and closes, adding to UpstreamQueuedFor, when it is not.
func trackUpstreamQueue(attempt *Attempt, queue *UpstreamQueue, now time.Time) {
	attempt.UpstreamQueue = queue
	switch {
	case queue != nil && attempt.UpstreamQueuedSince.IsZero():
		attempt.UpstreamQueuedSince = now
	case queue == nil && !attempt.UpstreamQueuedSince.IsZero():
		attempt.UpstreamQueuedFor = attempt.UpstreamQueuedAt(now)
		attempt.UpstreamQueuedSince = time.Time{}
	}
}

// normalizeUpstreamQueue drops a negative count; a queue without a valid
// count still reports that the job is queued.
func normalizeUpstreamQueue(queue *UpstreamQueue) *UpstreamQueue {
	if queue == nil {
		return nil
	}
	if queue.Ahead == nil || *queue.Ahead < 0 {
		return &UpstreamQueue{}
	}
	ahead := *queue.Ahead
	return &UpstreamQueue{Ahead: &ahead}
}

// UpstreamJobFacts are the read-only facts about a Task's upstream job that
// the age rule needs (#326).
type UpstreamJobFacts struct {
	CreatedAt time.Time
	Gone      bool
}

// UpstreamJobFactsReader is implemented by the durable repository: for each
// listed Task of owner, when the Task holding its upstream job was created
// (a refetch's source) and whether a step naming it failed as
// source_expired. Tasks with neither are left out.
type UpstreamJobFactsReader interface {
	UpstreamJobFacts(ctx context.Context, owner OwnerID, ids []TaskID) (map[TaskID]UpstreamJobFacts, error)
}

type Attempt struct {
	ID                  AttemptID       `json:"id"`
	TaskID              TaskID          `json:"task_id"`
	Ordinal             int             `json:"ordinal"`
	Offering            Offering        `json:"offering"`
	State               AttemptState    `json:"state"`
	SubmissionKey       string          `json:"submission_key"`
	UpstreamJob         *UpstreamJob    `json:"upstream_job,omitempty"`
	Failure             *Failure        `json:"failure,omitempty"`
	Opaque              json.RawMessage `json:"opaque,omitempty"`
	LastObservationKey  string          `json:"-"`
	ObservationFailures int             `json:"-"`
	// RateLimitQueued 是本任务截至该 Attempt（含它自己，若它被限流排队）
	// 累计的"限流排队"次数。排队的 Attempt 不消耗 Retry.MaxAttempts：
	// 下一个 Attempt 逐值继承，重试判定用 Ordinal - RateLimitQueued 作为
	// 有效序号。
	RateLimitQueued int `json:"-"`
	// FailedJobRetries is how many times this Task already sent a failed job
	// again (#1215), up to and including this Attempt. Read only: derived from
	// the Attempts' SystemRetry marks, carried into the next Attempt.
	FailedJobRetries        int           `json:"-"`
	LastObservationSequence int64         `json:"-"`
	LastObservationAt       time.Time     `json:"-"`
	LastObservationPhase    UpstreamPhase `json:"-"`
	StartedAt               time.Time     `json:"started_at"`
	UpdatedAt               time.Time     `json:"updated_at"`
	FinishedAt              *time.Time    `json:"finished_at,omitempty"`
	// UpstreamQueue is the upstream queue the last accepted/running
	// observation reported (#131); nil when it reported none.
	UpstreamQueue *UpstreamQueue `json:"-"`
	// UpstreamQueuedSince is when the current stretch of upstream queueing
	// began (zero while the job is not queued); UpstreamQueuedFor is the
	// queue time of this Attempt's earlier stretches (#136).
	UpstreamQueuedSince time.Time     `json:"-"`
	UpstreamQueuedFor   time.Duration `json:"-"`
	// DeliveryCompletion is the provenance of a local terminal Attempt that
	// completed a failed conversion from an exactly related delivered Task.
	// Ordinary Attempts leave it nil.
	DeliveryCompletion *DeliveryCompletion `json:"delivery_completion,omitempty"`
	// Notices are the notices the Attempt's completion observation reported,
	// as the kernel kept them (#284). Written once, by the completion; the
	// Task projects them only when it is SUCCEEDED.
	Notices []TaskNotice `json:"-"`
}

// Delivery completion relation kinds.
const (
	DeliveryCompletionRefetch   = "refetch"
	DeliveryCompletionPlanRetry = "plan_retry"
)

// DeliveryCompletion is the immutable provenance of one local completion of a
// failed conversion Task. It records only the facts needed to audit the
// relation, the original failure and charge, and the bytes registered.
type DeliveryCompletion struct {
	Kind                 string                 `json:"kind"`
	Refetch              *DeliveryRefetch       `json:"refetch,omitempty"`
	PlanRetry            *DeliveryPlanRetry     `json:"plan_retry,omitempty"`
	OriginalAttemptID    AttemptID              `json:"original_attempt_id"`
	DeliveryTaskID       TaskID                 `json:"delivery_task_id"`
	DeliveryAttemptID    AttemptID              `json:"delivery_attempt_id"`
	OriginalFailureClass FailureClass           `json:"original_failure_class"`
	OriginalFinishedAt   time.Time              `json:"original_finished_at"`
	ChargedCredits       int                    `json:"charged_credits,omitempty"`
	ChargedAmount        *schema.NativeAmount   `json:"charged_amount,omitempty"`
	CreditsMetered       bool                   `json:"credits_metered,omitempty"`
	ContractSHA256       string                 `json:"contract_sha256"`
	Assets               []DeliveryAssetMapping `json:"assets"`
}

type DeliveryRefetch struct {
	Ordinal         int       `json:"ordinal"`
	SourceAttemptID AttemptID `json:"source_attempt_id"`
}

type DeliveryPlanRetry struct {
	PlanID            string          `json:"plan_id"`
	StepIndex         int             `json:"step_index"`
	Retry             int             `json:"retry"`
	GrantRequestID    string          `json:"grant_request_id"`
	PreparedInputID   PreparedInputID `json:"prepared_input_id"`
	PreparedInputHash string          `json:"prepared_input_hash"`
}

type DeliveryAssetMapping struct {
	SourceAssetID AssetID `json:"source_asset_id"`
	AssetID       AssetID `json:"asset_id"`
}

type UpstreamJob struct {
	ProviderID string `json:"provider_id"`
	RemoteID   string `json:"remote_id"`
}

type ArtifactClaim struct {
	StoredAsset *Asset          `json:"-"`
	ID          string          `json:"id"`
	Role        string          `json:"role"`
	Variant     string          `json:"variant,omitempty"`
	Locator     string          `json:"locator,omitempty"`
	Inline      []byte          `json:"-"`
	MediaType   string          `json:"media_type,omitempty"`
	ExpiresAt   *time.Time      `json:"expires_at,omitempty"`
	Metadata    json.RawMessage `json:"metadata,omitempty"`
	// SameBytesAs is the ID of another claim of the same Observation that this
	// claim has the same bytes as (#300): the Provider built both from one file
	// (Tripo's GLTF export is both the converted.gltf slot and the model slot),
	// so materialization downloads them once. Only the Provider can know that;
	// the kernel never infers it from equal locators, because OpenAsset may
	// depend on more than the locator. Every slot is still stored and checked on
	// its own contract. A name that matches no downloadable claim of the
	// Observation is ignored and the claim is downloaded like any other.
	SameBytesAs string `json:"same_bytes_as,omitempty"`
}

type Asset struct {
	DeliveryProfile string    `json:"delivery_profile,omitempty"`
	ID              AssetID   `json:"id"`
	TaskID          TaskID    `json:"task_id"`
	AttemptID       AttemptID `json:"attempt_id"`
	Role            string    `json:"role"`
	Variant         string    `json:"variant,omitempty"`
	Required        bool      `json:"required"`
	Ordinal         int       `json:"ordinal"`
	StorageKey      string    `json:"storage_key"`
	MediaType       string    `json:"media_type"`
	Size            int64     `json:"size"`
	SHA256          string    `json:"sha256"`
	CreatedAt       time.Time `json:"created_at"`
}

// DispatchReceipt 是 Provider 对一次私有派发检查点的回执：回带当次授予的
// sequence/ack，向内核声明该次许可的实际派发结果。只在获得 ack 的同一调用
// 栈内有效；重复、伪造或陈旧回执由内核保守丢弃（§4.3）。
type DispatchReceipt struct {
	Sequence int64  `json:"sequence"`
	AckToken string `json:"ack_token"`
	Result   string `json:"result"` // "dispatched" | "not_dispatched"
}

// 私有派发回执结果（有限枚举，非 per-provider 语义）。
const (
	DispatchResultDispatched    = "dispatched"
	DispatchResultNotDispatched = "not_dispatched"
)

type Observation struct {
	// CheckpointBaseSHA256 opts a leased polling response into a private-only
	// checkpoint update at unchanged phase/progress. It binds the update to the
	// exact Opaque received by the adapter and is never a public wire field.
	CheckpointBaseSHA256 string `json:"-"`

	Sequence   int64            `json:"sequence,omitempty"`
	ObservedAt time.Time        `json:"observed_at,omitempty"`
	Phase      UpstreamPhase    `json:"phase"`
	Job        *UpstreamJob     `json:"job,omitempty"`
	Progress   int              `json:"progress,omitempty"`
	Artifacts  []ArtifactClaim  `json:"artifacts,omitempty"`
	Failure    *Failure         `json:"failure,omitempty"`
	PollAfter  time.Duration    `json:"-"`
	DedupeKey  string           `json:"dedupe_key,omitempty"`
	Opaque     json.RawMessage  `json:"opaque,omitempty"`
	Dispatch   *DispatchReceipt `json:"dispatch,omitempty"`
	// ResourceUpdates 是 Provider 对非必需资源槽位的通用状态断言
	//（§6.2 触点 3 的唯一 Provider → 资源态通道；W6）。内核不解释
	// 内容，只校验声明匹配与 pending → 终态的单向转移。
	ResourceUpdates []ResourceUpdate `json:"resources,omitempty"`
	// Queue reports that the upstream holds the accepted job in its own
	// queue (#131). The kernel records it only for accepted/running phases.
	Queue *UpstreamQueue `json:"queue,omitempty"`
	// Notices are the Provider's one channel for saying that a completed job
	// did not deliver everything it was asked for (#284): a batch of pictures
	// of which some were not matted. A completion carries no failure, so
	// without this the Task would succeed in silence. The kernel keeps them
	// only from a completed observation, bounded and normalized; they never
	// change the Task's state, assets or failure.
	Notices []TaskNotice `json:"notices,omitempty"`
	// ResultExpired is the Provider's assertion on a completed job that the
	// upstream no longer keeps its result (Tripo's files_expired: past the
	// retention period the files are deleted and the task answers without
	// output, #836). Artifacts are empty then. The kernel ends the Task with
	// the Schema's result_expired text instead of retrying materialization or
	// offering another refetch; the deadline the upstream reported while the
	// result was still there travels as the claims' ExpiresAt.
	ResultExpired bool `json:"result_expired,omitempty"`
}

type SubmitCommand struct {
	OwnerID        OwnerID
	SessionID      string
	Capability     Capability
	OfferingID     OfferingID
	Input          json.RawMessage
	IdempotencyKey string
	Admission      *ExecutionAdmission
}

type ExecutionAdmission struct {
	Harness           harness.Binding `json:"harness,omitempty"`
	RequestID         string
	PreparedInputID   PreparedInputID
	PreparedInputHash string
	OperationID       string
	PlanStepID        string
	// RetryOf are the failed Tasks this Task pays for again. The store refuses it
	// with RepositoryResultRefetched, in the transaction that consumes the grant,
	// while a free refetch of one of them runs or once one delivered (#1430).
	RetryOf []TaskID
}

type TaskDeletionPolicy struct {
	LocalRecordPolicy     string
	UpstreamPolicy        string
	UpstreamFailurePolicy string
	GeneratedAssetPolicy  string
	AuditEventType        string
}

type DeleteCommand struct {
	Scope              TaskListScope
	ActorID            OwnerID
	TaskID             TaskID
	ExpectedCapability Capability
	Policy             TaskDeletionPolicy
}

type Accepted struct {
	TaskID   TaskID `json:"task_id"`
	Replayed bool   `json:"replayed"`
}

type ListQuery struct {
	SessionID string
	// IncludeBranchRefs widens a SessionID query to Tasks a branch may read
	// from its ancestors (chat_branch_task_refs). It is read-only scope, never
	// an execution grant; callers still require the Task's own state checks.
	IncludeBranchRefs bool
	States            []TaskState
	ExcludedStates    []TaskState
	// OfferingIDs restricts the page to Tasks whose frozen Offering is one of
	// these. The format projection reads only declared conversions, so a long
	// session is not scanned Task by Task.
	OfferingIDs []OfferingID
	Capability  Capability
	SearchID    string
	Cursor      string
	Offset      int
	Limit       int
	ActiveFirst bool
}

type TaskPage struct {
	Tasks      []Task `json:"tasks"`
	Total      int    `json:"total"`
	NextCursor string `json:"next_cursor,omitempty"`
}

type TaskListScope struct {
	ownerID   OwnerID
	allOwners bool
}

func OwnTasks(owner OwnerID) TaskListScope {
	return TaskListScope{ownerID: owner}
}

func AllTasks() TaskListScope {
	return TaskListScope{allOwners: true}
}

func (scope TaskListScope) OwnerID() OwnerID {
	return scope.ownerID
}

func (scope TaskListScope) AllOwners() bool {
	return scope.allOwners
}

// SessionTaskScope answers whether a Task is readable as a source of a chat
// session. It is the one place that knows about branch ancestry: the Task
// belongs to the session itself, or a branch ref copied from an ancestor
// session names it. It never widens owner checks and never grants execution,
// budget or approval.
type SessionTaskScope interface {
	TaskInSession(context.Context, OwnerID, string, TaskID) (bool, error)
}

type Event struct {
	Sequence  int64           `json:"sequence"`
	TaskID    TaskID          `json:"task_id"`
	Type      string          `json:"type"`
	Data      json.RawMessage `json:"data"`
	CreatedAt time.Time       `json:"created_at"`
}

type ErrorCode = schema.ErrorCode

const (
	ErrInvalidCapability     = schema.ErrInvalidCapability
	ErrInvalidInput          = schema.ErrInvalidInput
	ErrInvalidModelInput     = schema.ErrInvalidModelInput
	ErrUnsupportedModelInput = schema.ErrUnsupportedModelInput
	ErrModelInputLimit       = schema.ErrModelInputLimit
	ErrUnknownOffering       = schema.ErrUnknownOffering
	ErrNoOffering            = schema.ErrNoOffering
	ErrIdempotencyConflict   = schema.ErrIdempotencyConflict
	ErrNotFound              = schema.ErrNotFound
	ErrForbidden             = schema.ErrForbidden
	ErrConflict              = schema.ErrConflict
	ErrUnavailable           = schema.ErrUnavailable
	ErrTooManyRequests       = schema.ErrTooManyRequests
	ErrInternal              = schema.ErrInternal
)

type Error = schema.Error

func IsCode(err error, code ErrorCode) bool { return schema.IsCode(err, code) }

// UserFacingDetail is the Schema-sourced reason a refusal carries for the
// requester, or "" (#288). See schema.Error.UserFacing.
func UserFacingDetail(err error) string { return schema.UserFacingDetail(err) }

// UserFacingError is the refusal in err's chain that carries that reason, or
// nil; its LocalizedDetail writes the reason in the requester's language.
func UserFacingError(err error) *Error { return schema.UserFacingError(err) }

type StartRequest struct {
	SessionID        string
	OwnerID          OwnerID
	TaskID           TaskID
	AttemptID        AttemptID
	SubmissionKey    string
	Offering         Offering
	Input            json.RawMessage
	InputAssets      map[string][]InputAsset
	TaskDependencies map[string]TaskDependency
}

// InputValidationRequest contains only already resolved, owned inputs. All
// fields are read-only. Validation may inspect those local assets, but must not
// submit work, request a dispatch permit, mutate a Task, or contact upstream.
type InputValidationRequest struct {
	SessionID        string
	OwnerID          OwnerID
	Offering         Offering
	Input            json.RawMessage
	InputAssets      map[string][]InputAsset
	TaskDependencies map[string]TaskDependency
}

// ProviderInputValidator is an optional pre-admission validation capability.
// Providers without it retain the existing preparation and submission contract.
type ProviderInputValidator interface {
	ValidateInput(context.Context, InputValidationRequest) error
}

// PreparationRequest resumes the frozen private preparation checkpoint. It is
// not a new Task submission and cannot change the admitted input or Offering.
type PreparationRequest struct {
	TaskID        TaskID
	AttemptID     AttemptID
	SubmissionKey string
	OwnerID       OwnerID
	Offering      Offering
	Input         json.RawMessage
	Opaque        json.RawMessage
}

// ProviderPreparationResumer is optional. Only a leased PREPARING Attempt with
// no committed Job can call it; once a Job is committed normal Observe resumes.
type ProviderPreparationResumer interface {
	ResumePreparation(context.Context, PreparationRequest) (Observation, error)
}

type TaskDependency struct {
	// SessionID is populated only for an explicit same_session source constraint.
	SessionID       string
	ProviderBinding json.RawMessage
	TaskID          TaskID
	Capability      Capability
	OfferingID      OfferingID
	ProviderID      string
	ModelID         string
	// UpstreamJob references the delivered result, not necessarily the source submission.
	UpstreamJob UpstreamJob
	Assets      []Asset
	// Input is the source Task's own frozen input: what its model was asked to be.
	Input json.RawMessage
}

// ErrWebhookNotApplicable 由 Provider 的 DecodeWebhook 返回，表示该载荷
// 不能单独推进此任务（例如多阶段私有子作业只由轮询驱动）。内核确认收到
// 并丢弃它，不改任务状态，也不当作非法载荷。
var ErrWebhookNotApplicable = errors.New("provider webhook not applicable")

// WebhookNotApplicableError is an ErrWebhookNotApplicable that says why the
// delivery was dropped (for example a payload of the wrong version). Reason is
// a fixed, secret-free sentence the transport layer logs with the request ID;
// it is never projected to the user.
type WebhookNotApplicableError struct {
	Reason string
}

func (e *WebhookNotApplicableError) Error() string {
	if e.Reason == "" {
		return ErrWebhookNotApplicable.Error()
	}
	return ErrWebhookNotApplicable.Error() + ": " + e.Reason
}

func (e *WebhookNotApplicableError) Is(target error) bool {
	return target == ErrWebhookNotApplicable
}

type ObserveRequest struct {
	TaskID    TaskID
	AttemptID AttemptID
	Offering  Offering
	Job       UpstreamJob
	Opaque    json.RawMessage
	// Input 是冻结的任务输入（W6）：成功后观察期的 Provider 私有规划器
	// 需要读取冻结的同意选择（如 output_formats）。加性字段；不需要
	// 输入的 Provider 忽略即可。
	Input json.RawMessage
	// PostSuccess 标记本次观察来自独立的成功后观察入口（observePostSuccess，
	// §6.2 触点 2）：父任务已终态，Provider 只可能推进可选资源/私有子
	// 转换，绝不能把父任务当运行中处理。
	PostSuccess bool
	// ResourceSlots 是内核当前持有的公开资源槽位身份与状态（仅成功后
	// 观察期填充；回顾性整改 P1/P2）。Provider 只读消费：据此判断哪些
	// 期望项仍未兑现（例如上游已完成但本地下载失败的转换产物），只对
	// 未决槽位继续私有工作；不得据此回写内核状态。
	ResourceSlots []ResourceSlotState
}

type WebhookDecodeRequest struct {
	TaskID    TaskID
	AttemptID AttemptID
	Offering  Offering
	Job       UpstreamJob
	Payload   []byte
}

type OpenAssetRequest struct {
	TaskID    TaskID
	AttemptID AttemptID
	Offering  Offering
	Job       *UpstreamJob
	Claim     ArtifactClaim
}

type DeleteProviderRequest struct {
	TaskID    TaskID
	AttemptID AttemptID
	Offering  Offering
	Job       UpstreamJob
}

type AssetMetadata struct {
	MediaType string
	Size      int64
}

type InputAsset struct {
	ID               AssetID
	OwnerID          OwnerID
	StorageKey       string
	OriginalFilename string
	AssetType        string
	MediaType        string
	Size             int64
	SHA256           string
	CreatedAt        time.Time
	// Role and Variant identify an output projected from a successful Task.
	// Direct uploads leave both empty. Consumers of model-source parameters
	// use Role to keep non-model artifacts (splat, texture, converted files)
	// out of model inputs.
	Role    string
	Variant string
	// TaskID and SessionID identify the successful Task that produced this
	// asset. They are empty for direct uploads. Parameters that require a
	// same-session task source check them before reading bytes.
	TaskID    TaskID
	SessionID string
	// Ordinal is the stored output slot ordinal of a Task asset (0 for uploads).
	Ordinal int
}

type InputAssetUpload struct {
	Body             io.Reader
	OriginalFilename string
	AssetType        string
	MediaType        string
	MaxBytes         int64
	// ModelTarget is the Offering parameter a model upload is made for (#1013).
	// The upload validator judges the file under that parameter's frozen
	// uploaded_model snapshot, so a file over its budget is refused before the
	// asset is registered. Nil: the global upload profile alone applies.
	ModelTarget *Parameter
}

// InputAssetDerivation records how a derived input asset was made from its
// source (#276: an image re-encoded to fit an Offering's limit). The source
// asset is never changed.
type InputAssetDerivation struct {
	SourceAssetID AssetID
	Method        string
	SourceSize    int64
}

// InputFitter rewrites a normalized input before it is resolved so each input
// image fits its Offering parameter, replacing an image that does not with a
// derived input asset of the same width and height. It returns the input
// unchanged when nothing needs fitting, and a domain ErrInvalidInput naming
// the sizes when an image cannot fit. The same source and limits always yield
// the same derived asset, so a repeated submission is idempotent.
type InputFitter interface {
	Fit(context.Context, OwnerID, Offering, json.RawMessage) (json.RawMessage, error)
}

type InputAssetResolver interface {
	Resolve(
		context.Context,
		OwnerID,
		Offering,
		json.RawMessage,
	) (map[string][]InputAsset, error)
	Open(context.Context, InputAsset) (io.ReadCloser, error)
}

// AcceptedTaskInputResolver may preserve the input contract of an already
// persisted Task when new submissions use a narrower contract. Only the
// coordinator calls it with the leased Task; PrepareInput and SubmitPrepared
// always use InputAssetResolver.Resolve. It does not grant execution admission.
type AcceptedTaskInputResolver interface {
	ResolveAccepted(context.Context, Task) (map[string][]InputAsset, error)
}

type InputAssetPublisher interface {
	ExternalURL(context.Context, InputAsset, time.Duration) (string, error)
}

type InputAssetRepository interface {
	CreateInputAsset(context.Context, InputAsset) error
	GetInputAsset(context.Context, AssetID) (InputAsset, error)
	LoadInputAssets(context.Context, OwnerID, []AssetID) (map[AssetID]InputAsset, error)
}

type AssetContent struct {
	Body      io.ReadCloser
	MediaType string
	Size      int64
	SHA256    string
	// Role is the asset's declared output role (model, thumbnail, ...); the
	// delivery layer uses it to pick a cache policy, never a URL hint.
	Role string
	// Variant is the asset's saved variant; with Role and MediaType it lets
	// the delivery layer name a model file by its format.
	Variant string
}

type ProviderPort interface {
	Start(context.Context, StartRequest) (Observation, error)
	Observe(context.Context, ObserveRequest) (Observation, error)
	OpenAsset(context.Context, OpenAssetRequest) (io.ReadCloser, AssetMetadata, error)
}

// DependencyJobResolver is a pure, optional projection of a successful source's
// frozen snapshot. Implementations must not perform I/O or mutate the snapshot.
type DependencyJobResolver interface {
	ResolveDependencyJob(DependencyJobRequest) (UpstreamJob, error)
}

type DependencyJobRequest struct {
	Offering Offering
	Job      UpstreamJob
	Opaque   json.RawMessage
}

type ProviderWebhookDecoder interface {
	DecodeWebhook(context.Context, WebhookDecodeRequest) (Observation, error)
}

// ProviderTaskDeleter 是可选能力；没有远端任务删除协议的 Provider
// 仍可执行本地 tombstone，而无需伪造一个空实现。
type ProviderTaskCanceler interface {
	CancelProviderTask(context.Context, DeleteProviderRequest) error
}

type ProviderTaskDeleter interface {
	DeleteProviderTask(context.Context, DeleteProviderRequest) error
}

type ProviderRegistry interface {
	Provider(Offering) (ProviderPort, bool)
}

type Catalog interface {
	Normalize(capability Capability, offeringID OfferingID, input json.RawMessage) (Offering, json.RawMessage, error)
	Get(OfferingID) (Offering, bool)
	List(Capability) []Offering
}

// sharedOfferingCatalog is a Catalog that can hand out its immutable Offerings
// without deep-copying them (#413). The running Catalog
// (internal/catalog.Catalog) implements it; a test Catalog that does not keeps
// working through List.
type sharedOfferingCatalog interface {
	ListShared(Capability) []Offering
}

// successorCatalog is a Catalog that names what replaces a retired model's
// Offering (#1430). The running Catalog implements it; a test Catalog may not.
type successorCatalog interface {
	SuccessorOffering(OfferingID) (OfferingID, bool)
}

type AssetWrite struct {
	DeliveryProfile string
	AssetID         AssetID
	OwnerID         OwnerID
	TaskID          TaskID
	AttemptID       AttemptID
	Role            string
	Variant         string
	Ordinal         int
	Required        bool
	MediaType       string
	MaxBytes        int64
	Body            io.Reader
}

type ProviderError struct {
	Failure *Failure
	Cause   error
}

// ErrDeclaredSubmitRetry is the Cause of a Start failure whose task-creation
// request the upstream refused with the one answer a connection may declare
// retryable (retry_submit_server_error: HTTP 503 with Retry-After, #563). The
// coordinator resends it while the Offering's retry allows; the attempt that
// can no longer be retried ends as an ambiguous submission, because a 5xx is
// no proof the create was not taken and billed.
var ErrDeclaredSubmitRetry = errors.New("declared retryable submission refusal")

func (e *ProviderError) Error() string {
	if e == nil {
		return ""
	}
	if e.Failure != nil && e.Failure.SafeDetail != "" {
		return e.Failure.SafeDetail
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return "上游调用失败"
}

func (e *ProviderError) Unwrap() error { return e.Cause }

type AssetStore interface {
	Put(context.Context, AssetWrite) (Asset, error)
	Open(context.Context, Asset) (io.ReadCloser, error)
	Delete(context.Context, Asset) error
}

// AssetFidelityChecker observes local bytes only. Generation owns the decision
// to fail a Task. A declared requirement fails closed if the store lacks it.
type AssetFidelityChecker interface {
	CheckFidelity(context.Context, Asset, string) error
}

type Aggregate struct {
	Task           Task
	CurrentAttempt *Attempt
	Claims         []ArtifactClaim
}

type Lease struct {
	Aggregate
	Token string
}

type Commit struct {
	LeaseToken      string
	ExpectedVersion int64
	Task            Task
	Attempt         *Attempt
	ReplaceClaims   bool
	Claims          []ArtifactClaim
	NewAssets       []Asset
	Events          []Event
	ClearLease      bool
	// ValidatedDeliveryCompletions complete failed conversion Tasks in the
	// same transaction as the ordinary Task commit. Only the delivery
	// completion preparation path may fill them.
	ValidatedDeliveryCompletions []ValidatedDeliveryCompletion
	// DispatchReceipt 非空时，本事务在校验检查点状态后将
	// dispatch_checkpoint_json 推进为 received（或 not_dispatched 清回
	// idle）；谓词不匹配则整个事务回滚（无生命周期突变）。只有回执
	// 路径可携带；普通提交不触碰该列（§4.2 非覆盖纪律）。
	DispatchReceipt *DispatchReceiptSettlement
	// PersistResources 为 true 时，本事务把 Task.Resources 写入
	// generation_tasks.resource_state_json（0022，§6.5）；false 时该列
	// 保持不变（非覆盖纪律：只有资源态写者——成功提交初始化、合并
	// 更新、deadline finalizer——可置 true）。
	PersistResources bool
}

// DispatchReceiptSettlement 是回执结算的内核侧描述。
// ValidatedDeliveryCompletion is one already validated local completion of a
// failed Task. It is committed atomically with the ordinary Task that
// delivered the result.
type ValidatedDeliveryCompletion struct {
	Task            Task
	ExpectedVersion int64
	Attempt         Attempt
	Assets          []Asset
	Events          []Event
}

// TaskGrant is the durable bound grant of a Task, as the conversion delivery
// relation reads it.
type TaskGrant struct {
	RequestID         string
	OperationID       string
	PlanStepID        string
	PreparedInputID   PreparedInputID
	PreparedInputHash string
	IdempotencyKey    string
	OfferingID        OfferingID
	OfferingRevision  string
	Status            string
	TaskID            TaskID
}

// TaskGrantReader optionally reads the bound grant of a Task.
type TaskGrantReader interface {
	BoundGrantForTask(context.Context, OwnerID, TaskID) (TaskGrant, bool, error)
}

// AttemptReader optionally reads one historical Attempt of a Task.
type AttemptReader interface {
	LoadAttemptForTask(context.Context, OwnerID, TaskID, AttemptID) (Attempt, error)
}

// UpstreamAcceptanceReader optionally says whether the upstream accepted a job
// of any Attempt of a Task, also one that later failed and was retried (#1289),
// or may have: the job request of a running PREPARING Attempt was permitted and
// has no receipt (#1302).
type UpstreamAcceptanceReader interface {
	TaskUpstreamAccepted(context.Context, TaskID) (bool, error)
}

// ConversionIntent names the exact model source and target formats of a
// declared paid format conversion. The Product Schema decides it; generation
// never names a conversion Offering or Provider itself.
type ConversionIntent struct {
	// SourceTaskID and SourceAssetID are the frozen source parameter. A
	// source-asset intent still resolves to one source Task when compared:
	// the same saved file and its Task are the same model source.
	SourceTaskID  TaskID
	SourceAssetID AssetID
	Formats       []string
}

// DeliveryConversionRule recognizes a Task whose frozen Offering and input run
// a Schema-declared format conversion, and names its source and formats. It
// also names the formats a stored Task still owes as post-success resources
// (#459), which the Product Schema maps from the resource slots to formats.
type DeliveryConversionRule interface {
	IsConversion(OfferingID, json.RawMessage) bool
	ConversionIntent(Offering, json.RawMessage) (ConversionIntent, bool)
	PendingFormats(Task) []string
}

// NoConversions is the DeliveryConversionRule of a Product Schema that declares
// no format conversions. Assembly passes it explicitly instead of leaving the
// dependency empty, so a forgotten rule fails at construction rather than
// silently disabling the duplicate paid-conversion guard (#467).
var NoConversions DeliveryConversionRule = noConversionsRule{}

type noConversionsRule struct{}

func (noConversionsRule) IsConversion(OfferingID, json.RawMessage) bool { return false }

func (noConversionsRule) ConversionIntent(Offering, json.RawMessage) (ConversionIntent, bool) {
	return ConversionIntent{}, false
}

func (noConversionsRule) PendingFormats(Task) []string { return nil }

// ConversionGuardReport is what the Product Schema's conversion rule tells the
// repository about one stored Task: the declared conversion it runs (Declared
// and Intent) and the formats it still owes as post-success resources
// (PendingFormats, #459). The repository needs both to refuse a second paid run
// for work the platform is already doing.
type ConversionGuardReport struct {
	Intent         ConversionIntent
	Declared       bool
	PendingFormats []string
}

// ConversionConflictChecker reads one stored Task's report for the guarded
// conversion admission. It is called inside the Task creation transaction for
// every active Task of the same owner and session, for the succeeded source
// Task whose resources may still be pending, and for every active Task of the
// same owner in another session once the source still owes a format (#459). An
// error aborts creation: a read failure must never admit a second paid
// conversion.
type ConversionConflictChecker func(Task) (ConversionGuardReport, error)

// ConversionGuardedRepository creates a Task after checking, in the same
// write transaction, that no active Task of the same owner and session runs a
// declared conversion with the same exact source and an overlapping target
// format. A repository without it cannot admit a paid conversion safely.
type ConversionGuardedRepository interface {
	CreateConversionGuarded(context.Context, Task, Event, int, ConversionConflictChecker) (Task, bool, error)
}

type DispatchReceiptSettlement struct {
	AttemptID     AttemptID
	Sequence      int64
	AckToken      string
	NotDispatched bool // result == "not_dispatched"：有证明未派发，清回 idle
}

type Tombstone struct {
	TaskID          TaskID
	ActorID         OwnerID
	ExpectedVersion int64
	DeletedAt       time.Time
	Event           Event
}

type Repository interface {
	// Create atomically checks idempotency and the owner's inflight admission limit
	// before inserting the task and its submitted event. A zero limit disables it.
	Create(context.Context, Task, Event, int) (Task, bool, error)
	Get(context.Context, OwnerID, TaskID) (Task, error)
	// GetByIdempotency recovers a committed public Task after its caller lost
	// the Submit response. Lookup is owner-scoped and never starts work.
	GetByIdempotency(context.Context, OwnerID, string) (Task, error)
	List(context.Context, TaskListScope, ListQuery) (TaskPage, error)
	Load(context.Context, TaskID) (Aggregate, error)
	LoadByUpstreamJob(context.Context, string, string) (Aggregate, error)
	ClaimReady(context.Context, string, time.Time, time.Duration, int) ([]Lease, error)
	RenewLease(context.Context, TaskID, string, time.Time, time.Duration) error
	Commit(context.Context, Commit) error
	Tombstone(context.Context, Tombstone) error
	// TaskTombstoned 报告任务是否已被删除（tombstone，GEN-02）：
	// legacy 旧图回退用它区分"从未入库"与"已删除任务"。
	TaskTombstoned(context.Context, TaskID) (bool, error)
	Events(context.Context, OwnerID, TaskID, int64, int) ([]Event, error)
	Close() error
}

type Clock interface {
	Now() time.Time
}

type IDGenerator interface {
	TaskID() TaskID
	AttemptID() AttemptID
	AssetID() AssetID
	Token() string
}

func eventData(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return data
}

func validateObservation(obs Observation) error {
	switch obs.Phase {
	case UpstreamPreparing:
		if obs.Job != nil || obs.Progress != 0 || len(obs.Artifacts) != 0 || len(obs.ResourceUpdates) != 0 || obs.Failure != nil || len(obs.Opaque) == 0 || !json.Valid(obs.Opaque) || strings.TrimSpace(string(obs.Opaque)) == "null" {
			return errors.New("准备 observation 必须只有私有检查点，不能携带作业、进度或产物")
		}
		if obs.Dispatch == nil || obs.Dispatch.Result != DispatchResultDispatched {
			return errors.New("准备 observation 缺少已派发回执")
		}
	case UpstreamAccepted, UpstreamRunning:
		if obs.Job == nil || obs.Job.RemoteID == "" || obs.Job.ProviderID == "" {
			return fmt.Errorf("阶段 %s 缺少上游作业身份", obs.Phase)
		}
	case UpstreamCompleted:
		if obs.Failure != nil {
			return errors.New("完成 observation 不能包含 failure")
		}
		if obs.ResultExpired && len(obs.Artifacts) != 0 {
			return errors.New("产物已过期的 observation 不能携带产物")
		}
	case UpstreamFailed, UpstreamCanceled:
		if obs.Failure == nil {
			return fmt.Errorf("阶段 %s 缺少 failure", obs.Phase)
		}
	default:
		return fmt.Errorf("未知上游阶段 %q", obs.Phase)
	}
	if obs.ResultExpired && obs.Phase != UpstreamCompleted {
		return errors.New("只有完成 observation 可以声明产物已过期")
	}
	if obs.Progress < 0 || obs.Progress > 100 {
		return fmt.Errorf("进度必须在 0 到 100 之间")
	}
	return nil
}

type ImageProtocol = schema.ImageProtocol
