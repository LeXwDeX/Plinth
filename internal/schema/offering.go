package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type OfferingID string
type RetryPolicy struct {
	MaxAttempts    int            `json:"max_attempts"`
	InitialBackoff time.Duration  `json:"initial_backoff_ns"`
	MaxBackoff     time.Duration  `json:"max_backoff_ns"`
	Retryable      []FailureClass `json:"retryable"`
}

func (p RetryPolicy) Allows(class FailureClass, nextOrdinal int) bool {
	if p.MaxAttempts <= 1 || nextOrdinal > p.MaxAttempts {
		return false
	}
	for _, allowed := range p.Retryable {
		if allowed == class {
			return true
		}
	}
	return false
}

// MaxFailedTaskRetries bounds both budgets of a FailedTaskRetry.
const MaxFailedTaskRetries = 5

// FailedTaskRetry declares, per connection, how a failed upstream task whose
// own error code is declared retryable is sent again (#1215). Sending it again
// makes another upstream task, so the budget rests on the Provider not charging
// a failed one; a budget of zero turns it off, as the default Catalog does for
// the public Task until that is confirmed.
type FailedTaskRetry struct {
	// Statuses are the status words that count; each is declared with the
	// failed phase in the connection's status_mapping. They bound the public
	// Task only: a private child ends failed by its phase.
	Statuses []string `json:"statuses"`
	// MaxRetries is how often one public Task sends its job again, each time
	// as a new Attempt.
	MaxRetries int `json:"max_retries"`
	// PrivateMaxRetries is how often one private child job (a format
	// conversion) is sent again inside its Attempt.
	PrivateMaxRetries int `json:"private_max_retries"`
	// PrivateMaxChargedRetries is the part of PrivateMaxRetries that may follow
	// a child that failed and reports it was charged (#1329). It is spent only
	// while the public Task still needs the child, whose failure would lose the
	// paid main job; absent means never.
	PrivateMaxChargedRetries int `json:"private_max_charged_retries,omitempty"`
	// The wait doubles from the first value up to the second.
	InitialBackoffSeconds int `json:"initial_backoff_seconds"`
	MaxBackoffSeconds     int `json:"max_backoff_seconds"`
}

// TaskRetry is the budget in force. A Catalog written before failed_task_retry
// existed keeps what it had: a public Task is never sent again, a private child
// up to 5 times after 1, 2, 4… seconds. So an upgrade spends nothing new
// that the Catalog did not declare.
func (m *ErrorMapping) TaskRetry() FailedTaskRetry {
	if m == nil {
		return FailedTaskRetry{}
	}
	if m.FailedTaskRetry == nil {
		return FailedTaskRetry{PrivateMaxRetries: MaxFailedTaskRetries, InitialBackoffSeconds: 1, MaxBackoffSeconds: 32}
	}
	return *m.FailedTaskRetry
}

// Backoff is the wait before the retry-th (1-based) resend.
func (p FailedTaskRetry) Backoff(retry int) time.Duration {
	wait, limit := time.Duration(p.InitialBackoffSeconds)*time.Second, time.Duration(p.MaxBackoffSeconds)*time.Second
	for ; retry > 1 && wait < limit; retry-- {
		wait *= 2
	}
	return min(wait, limit)
}

// FailedJobRetryPolicy is the public half of the connection's FailedTaskRetry
// as an Offering freezes it: how often the kernel sends an accepted job that
// ended failed again.
type FailedJobRetryPolicy struct {
	MaxRetries     int           `json:"max_retries"`
	InitialBackoff time.Duration `json:"initial_backoff_ns"`
	MaxBackoff     time.Duration `json:"max_backoff_ns"`
}

// 资源交付类别：空串为旧语义（仅 role，任意变体，等效 required 阻断）。
const (
	AssetDeliveryRequired   = "required"
	AssetDeliveryBackground = "background"
	AssetDeliveryOnDemand   = "on-demand"
)

// AssetRequirement 声明一类公开产物。旧语义（Variant/VariantPrefix/
// Delivery 均空）按 role 匹配任意变体，Minimum 缺省等效 1；显式
// delivery 必须带显式变体范围与显式 minimum，由 catalog 加载期校验。
//
// VariantFrom/VariantCase 声明"逐项展开"的 on-demand 槽位（回顾性整改
// P2）：槽位身份逐个派生自某个多选参数的选中项，成功提交时每个选中项
// 展开为一个独立槽位（变体 = VariantPrefix + 规范化选中值）。这是通用
// 声明式规则——内核不含任何格式枚举，也不为 Provider 子作业建表；
// Provider 与内核共用 SelectionVariant 的同一实现（无第二真源）。
type AssetRequirement struct {
	// RetainDependencyIdentity preserves private claim evidence bound to actual stored bytes.
	RetainDependencyIdentity bool `json:"retain_dependency_identity,omitempty"`
	// DeliveryProfile freezes an opt-in byte/container identity boundary. Empty preserves legacy delivery.
	DeliveryProfile string `json:"delivery_profile,omitempty"`
	Role            string `json:"role"`
	Variant         string `json:"variant,omitempty"`
	VariantPrefix   string `json:"variant_prefix,omitempty"`
	Delivery        string `json:"delivery,omitempty"`
	Group           string `json:"group,omitempty"`
	Minimum         *int   `json:"minimum,omitempty"`
	// RequiredWhen makes an exact required slot conditional on the frozen,
	// normalized input. An unmatched slot has minimum zero; supplied bytes must
	// still pass the declared delivery checks.
	RequiredWhen *ParameterCondition `json:"required_when,omitempty"`
	// RequestedWhen makes an exact non-blocking slot exist only for an input
	// that asks for it (#462). Unlike RequiredWhen the slot is not merely
	// relaxed: an unmatched slot is removed from the frozen Offering at submit,
	// so it never enters the success gate, the resource-state projection or the
	// post-success work list, and no slot is created for a format the request
	// did not select. The condition value names the selected value (a
	// multi-select "contains"), and the Provider reads that value as the format
	// it converts; the kernel still holds no format table. Supplied bytes must
	// pass the declared delivery checks like any other slot.
	RequestedWhen *ParameterCondition `json:"requested_when,omitempty"`
	MediaTypes    []string            `json:"media_types,omitempty"`
	MaxBytes      int64               `json:"max_bytes,omitempty"`
	// OnOversize says what a success-blocking exact slot does when its file is
	// refused for its size alone (#1395): "skip" leaves the slot empty, the Task
	// still succeeds with its other files and names the format in a notice.
	// Empty keeps the slot required; every other refusal is unaffected.
	OnOversize string `json:"on_oversize,omitempty"`
	// Fidelity is a structural delivery gate; animation also requires a skeleton.
	Fidelity string `json:"fidelity,omitempty"`
	// VariantFrom 指向驱动逐项展开的多选参数名（string-array + options）。
	VariantFrom string `json:"variant_from,omitempty"`
	// VariantCase 声明选中值到变体的大小写规范化：""（原样）/"lower"/"upper"。
	VariantCase string `json:"variant_case,omitempty"`
	// TextureSizeParameter names the select parameter (of the texture-size
	// semantic) of the Offering whose frozen value is the edge, in pixels, of the
	// textures this exact output is written with (#292). An output that declares
	// it is one the session purpose sized, such as an export the purpose bounds;
	// one that does not carries the resolution the upstream gave it, which only
	// its file can tell. The purpose's texture budget judges the sized output, and
	// the inspected file is reported beside it, never as a pass.
	TextureSizeParameter string `json:"texture_size_parameter,omitempty"`
}

// AssetOversizeSkip is the only declared OnOversize policy.
const AssetOversizeSkip = "skip"

// 变体大小写规范化枚举（VariantCase 的合法取值）。
const (
	VariantCaseVerbatim = ""
	VariantCaseLower    = "lower"
	VariantCaseUpper    = "upper"
)

const (
	DeliveryProfileBinaryFBXV1  = "binary-fbx-v1"
	DeliveryProfile3MFPackageV1 = "3mf-package-v1"
)

// DeliveryProfileFormat returns the exact format identity of a supported byte
// profile. It does not establish animation, topology, printability or color.
func DeliveryProfileFormat(profile string) (variant, mediaType string, known bool) {
	switch profile {
	case DeliveryProfileBinaryFBXV1:
		return "fbx", "model/fbx", true
	case DeliveryProfile3MFPackageV1:
		return "3mf", "model/3mf", true
	case DeliveryProfileGaussianSplat32V1:
		return GaussianSplatVariant, GaussianSplatMediaType, true
	default:
		return "", "", false
	}
}

// RequestedSlotValue decodes the value a requested_when condition selects: the
// multi-select entry whose presence creates the slot (#462). It is the one rule
// the Provider's post-success work list and the Catalog's load-time validation
// both read, so a slot and the work it authorizes cannot drift apart.
func RequestedSlotValue(condition ParameterCondition) (string, bool) {
	var value string
	if json.Unmarshal(condition.Value, &value) != nil || value == "" {
		return "", false
	}
	return value, true
}

// InputRule 描述跨参数的存在性约束。参数本身负责类型和值域校验，
// Rule 只负责声明一组参数至少/至多允许出现几个。
type InputRule struct {
	MaxTotalItems int                  `json:"max_total_items,omitempty"`
	ForbiddenWhen []ParameterCondition `json:"forbidden_when,omitempty"`
	Message       string               `json:"message,omitempty"`
	Parameters    []string             `json:"parameters"`
	Minimum       int                  `json:"minimum"`
	Maximum       int                  `json:"maximum"`
}

// InputRuleViolation is a count InputRule (minimum/maximum) the normalized
// input broke. It is the structured cause of the kernel's invalid_input
// refusal, so a caller can name the rule's parameters, its bounds and the
// rule's own Schema message instead of a generic text. It carries only
// Schema facts: parameter names and counts, never an input value.
type InputRuleViolation struct {
	OfferingID OfferingID
	Capability Capability
	Index      int
	Parameters []string
	// Present are the rule's parameters the input gave, in rule order.
	Present []string
	Minimum int
	Maximum int
	// Message is the rule's own Schema copy (default language), or "".
	Message string
}

func (v *InputRuleViolation) Error() string {
	return fmt.Sprintf("输入规则 %d 要求参数 %v 至少出现 %d 个、至多出现 %d 个", v.Index, v.Parameters, v.Minimum, v.Maximum)
}

type Offering struct {
	NativePricing *NativePricing `json:"native_pricing,omitempty"`
	ID            OfferingID     `json:"id"`
	Revision      string         `json:"revision"`
	ProviderID    string         `json:"provider_id"`
	ProviderName  string         `json:"provider_name"`
	// ProviderShortLabel is the vendor's short name for compact controls (such as "GPT");
	// every Offering of one provider declares the same value.
	ProviderShortLabel string `json:"provider_short_label"`
	// ProviderOrder ranks the provider in model tables (ascending, from 1); 0 means undeclared and sorts
	// last. Every Offering of one provider carries the same value.
	ProviderOrder int    `json:"provider_order,omitempty"`
	ModelID       string `json:"model_id"`
	ModelName     string `json:"model_name"`
	// ModelFamily names the upstream model an Offering is a step shape of:
	// the text, single-picture and multiview shapes of one model share it, so
	// the model resolver can run the shape a request needs instead of
	// reporting the person's lock as a conflict (#380 step 1). The resolver
	// only substitutes within one provider and one workspace domain, so a lock
	// never runs another vendor's model. Empty means the Offering belongs to no
	// declared family. Since #759 it also scopes the person's settings panel
	// values: a value saved for one shape is saved, in the same atomic write,
	// for every enabled shape of the family (same provider and domain) that
	// lets the person set that parameter, so the frozen input of another
	// shape follows the person's value. It does not change the wire
	// protocol, the price rules or the user > Agent > default priority.
	ModelFamily      string           `json:"model_family,omitempty"`
	Capability       Capability       `json:"capability"`
	Domain           CapabilityDomain `json:"domain"`
	AdapterKey       string           `json:"adapter_key"`
	Enabled          bool             `json:"enabled"`
	Features         []string         `json:"features,omitempty"`
	Default          bool             `json:"default,omitempty"`
	Recommended      bool             `json:"recommended,omitempty"`
	DisplayOrder     int              `json:"display_order"`
	CapabilityOrder  int              `json:"capability_order"`
	Priority         int              `json:"priority,omitempty"`
	EstimatedCredits int              `json:"estimated_credits,omitempty"`
	// Description states what the step does and what it does not keep (for
	// example textures or size), so the Agent can choose and chain steps from
	// list_offerings (#130). It is Offering copy: the copy guards and the
	// English offering_texts apply to it.
	Description string `json:"description,omitempty"`
	// Knowledge is what the Offering says about itself (#249): its strengths,
	// weaknesses, known limitations, prompt craft, how it uses reference
	// pictures, and the sources that support the statements. It lets the
	// Agent learn a model without a hand-written prompt and keeps the
	// generated tool descriptions and the public model list derived from the
	// same declaration. Missing statements render as unknown; they are not
	// guessed.
	Knowledge *OfferingKnowledge `json:"knowledge,omitempty"`
	// CreditsMetered 声明该 Offering 的 Provider 按积分计费；未声明的
	// Offering 不向用户展示积分（estimated_credits 仍用于内部审批与预估）：
	// 批准卡、结果卡与 Agent 的工具结果都不写积分数（#719）。
	CreditsMetered bool `json:"credits_metered,omitempty"`
	// EstimatedCreditsUnitParameter 声明"按数量计费"的数值参数
	// （如 n / max_images）：预计积分 = estimated_credits × 参数值
	// （值 clamp 到 >=1，缺失或不可解码按单件计）。加载期校验该参数
	// 必须在 Offering 参数中声明。
	EstimatedCreditsUnitParameter string             `json:"estimated_credits_unit_parameter,omitempty"`
	ReferenceSelectionPolicy      string             `json:"reference_selection_policy,omitempty"` // Empty keeps legacy rewriting; preserve retains the selected image sequence.
	ExecutionMessages             ExecutionMessages  `json:"execution_messages"`
	Cancellation                  CancellationPolicy `json:"cancellation"`
	IdempotentSubmission          bool               `json:"idempotent_submission,omitempty"`
	Timeout                       time.Duration      `json:"timeout_ns"`
	// JobTimeout 作业级总时长（attempt 启动起的上限）；0 = 继承 Timeout。
	// （B17：request 超时管单次上游 HTTP 调用，job 超时管整个作业。）
	JobTimeout   time.Duration `json:"job_timeout_ns,omitempty"`
	PollInterval time.Duration `json:"poll_interval_ns"`
	Retry        RetryPolicy   `json:"retry"`
	// FailedJobRetry is the budget of sending an accepted job that ended failed
	// again (#1215), from the connection's error_mapping.failed_task_retry. It
	// is separate from Retry, which covers submissions. nil: never.
	FailedJobRetry      *FailedJobRetryPolicy `json:"failed_job_retry,omitempty"`
	MaterializeAttempts int                   `json:"materialize_attempts"`
	Parameters          []Parameter           `json:"parameters"`
	InputRules          []InputRule           `json:"input_rules,omitempty"`
	Outputs             []AssetRequirement    `json:"outputs"`
	AssetHosts          []string              `json:"asset_hosts,omitempty"`
	ProviderOptions     json.RawMessage       `json:"provider_options,omitempty"`
	// SourceModelLimit 声明该步骤接受的来源 3D 模型的三角面与文件大小上限（见
	// SourceModelLimit）；OutputTriangles 声明该步骤交付模型的三角面数如何由
	// 请求参数推出，供处理计划在付费前核对下游上限。两者都只在 Schema 中写一次。
	SourceModelLimit *SourceModelLimit       `json:"source_model_limit,omitempty"`
	OutputTriangles  *OutputTriangleEstimate `json:"output_triangles,omitempty"`
	// Cost 声明本供给项的积分成本结构（§5.2 有限原语）：金额计算只允许
	// 存在于共享声明式评估器一处（internal/catalog.EvaluateExtraCredits），
	// 提交期校验与 Provider 私有规划器都必须调用它。
	Cost *CostDeclaration `json:"cost,omitempty"`
	// CostPolicy 声明既有提交同意内的额外积分授权上限与拒绝文案；
	// 公开投影禁止泄漏其原始值（§8.1）。
	CostPolicy *CostPolicy `json:"cost_policy,omitempty"`
	// PostSuccess 声明成功后观察（§6.1，W6）；nil = 现状（零观察）。
	PostSuccess *PostSuccessPolicy `json:"post_success,omitempty"`
	// UpstreamQueueTimeout is the upstream queue wait limit (#136): the
	// Offering's upstream_queue_timeout_seconds, else its connection's
	// status_mapping.queue_timeout_seconds. Queue time is excluded from the
	// job timeout only while this limit bounds it; 0 counts it as before.
	UpstreamQueueTimeout time.Duration `json:"upstream_queue_timeout_ns,omitempty"`
	// Multiview declares that the Offering takes several views of one object
	// (#752). Read it through MultiviewSpec, which also covers a labelled
	// Offering without the field and the frozen snapshots of historical Tasks.
	Multiview *MultiviewDeclaration `json:"multiview,omitempty"`
}

// CostDeclaration 是 Offering 级成本声明（§5.2）：基础积分 + 额外积分
// 的有限触发条件（复用 ParameterCondition 算子）。任一 extra_when 条件
// 命中即计一次 extra_credits（不按命中数累加）。
type CostDeclaration struct {
	BaseCredits  int                  `json:"base_credits"`
	ExtraCredits int                  `json:"extra_credits,omitempty"`
	ExtraWhen    []ParameterCondition `json:"extra_when,omitempty"`
	// ConsentParameter 指向承担"额外积分显式同意"语义的布尔参数；
	// 额外积分 >0 时该参数必须为真值，否则提交期拒绝（§5.3）。
	ConsentParameter string `json:"consent_parameter,omitempty"`
	// FormatParameter 指向承担"目标格式"语义的 select 参数；Provider
	// 私有规划器按冻结 options 对其取值 fail-closed（未知格式零发送）。
	FormatParameter string `json:"format_parameter,omitempty"`
	// SelectionParameter 指向承担"多选转换"语义的 string-array 参数
	//（W6 生成期同意形态）：评估器按选中项数计算 estimated_extra =
	// extra_credits × len(selection)；与 extra_when 互斥（加载期校验），
	// 每个选中项至多计费一次（不按 extra 条件重复累计）。
	SelectionParameter string `json:"selection_parameter,omitempty"`
	// ExtraLabel is the display name of what the extra credits pay for (for
	// example "附加导出格式"). Approval cards word the extra-credit line with it.
	ExtraLabel string `json:"extra_label,omitempty"`
}

// CostPolicy 是 Offering 级同意边界（§5.2/§5.3）：额外积分超出上限的
// 转换必须走新的显式公开任务；Messages 是拒绝/拒绝发送时的用户可见
// 文案（产品内容归 Schema）。
type CostPolicy struct {
	MaxAuthorizedExtraCredits int                `json:"max_authorized_extra_credits"`
	Messages                  CostPolicyMessages `json:"messages,omitempty"`
}
type CostPolicyMessages struct {
	ConsentRequired string `json:"consent_required,omitempty"`
	OverLimit       string `json:"over_limit,omitempty"`
	UnknownCost     string `json:"unknown_cost,omitempty"`
}
type ExecutionMessages struct {
	InlineStoreFailed  string `json:"inline_store_failed"`
	StoredAssetInvalid string `json:"stored_asset_invalid"`
	SubmissionUnknown  string `json:"submission_unknown"`
	// RefetchSourceUnavailable / RefetchResultUnavailable are the failure texts
	// of an upstream result refetch (#295): the failed source Task or its
	// accepted job is no longer readable, or the upstream no longer returns a
	// complete result for it. Required when a connection declares
	// result_refetch.
	RefetchSourceUnavailable string `json:"refetch_source_unavailable,omitempty"`
	RefetchResultUnavailable string `json:"refetch_result_unavailable,omitempty"`
	// ResultExpired is the failure text of a Task whose upstream result is past
	// the provider's retention period, as the provider itself reported it
	// (Tripo files_expired, #836). Required when a connection declares
	// result_refetch; an older frozen snapshot without it falls back to
	// RefetchResultUnavailable.
	ResultExpired string `json:"result_expired,omitempty"`
	// UpstreamJobConflict is the failure text when the upstream returned a job
	// ID already recorded for another Task (#298). The upstream may have
	// accepted and charged the submission, so it is not sent again. Empty
	// falls back to SubmissionUnknown.
	UpstreamJobConflict string `json:"upstream_job_conflict,omitempty"`
	// RetiredModel is the reason a direct generation request naming a retired
	// model's Offering is refused before anything is frozen or sent ({from},
	// {to}; #329 follow-up). ReferenceLimit is the note that only the first
	// {count} of {total} reference pictures are used because the Offering
	// ({model}) takes no more; ReferenceLimitOne is the same note for a model
	// that takes exactly one, worded for one picture in every language ("第 1
	// 张", "only the first is used"). The pair is the one text for this (#329
	// note 99647): the task API's answer, the Agent's tool result, the
	// approval card, the finished message and the composer all read it.
	RetiredModel      string `json:"retired_model,omitempty"`
	ReferenceLimit    string `json:"reference_limit,omitempty"`
	ReferenceLimitOne string `json:"reference_limit_one,omitempty"`
	// ReferenceSelectionNote is the neutral count for a step whose pictures
	// were replaced or de-duplicated, where "only the first N" would be false
	// ({model}, {count}; #80). It never names a source that was not retained.
	ReferenceSelectionNote string `json:"reference_selection_note,omitempty"`
	// ReferenceCapacity is the composer's pre-send statement of the model's
	// reference-picture capacity ({model}, {count}, {total}). It never predicts
	// which pictures will be used (#80).
	ReferenceCapacity string `json:"reference_capacity,omitempty"`
	// ReferenceCapacityMultiview is ReferenceCapacity while the composer also
	// offers the multiview model for these pictures ({multiview}): sent as is,
	// the single-picture model takes {count} of {total}; confirmed as views,
	// the multiview model takes them all (#86).
	ReferenceCapacityMultiview string `json:"reference_capacity_multiview,omitempty"`
	// ReferenceLimitExceeded is the reason a step that keeps its selected
	// reference pictures is refused because the Offering takes fewer
	// ({label} {max} {actual}). It is a refusal, not the cut reported by
	// ReferenceLimit: no input is frozen and nothing is sent (#329).
	ReferenceLimitExceeded string `json:"reference_limit_exceeded,omitempty"`
	// ExtraCreditsConsentRequired / ExtraCreditsOverLimit are the reasons a
	// step whose quote shows extra credits is refused before preparation when
	// the explicit consent is missing or the extra exceeds the authorized
	// limit (#329). Per-Offering cost_policy messages win over them.
	ExtraCreditsConsentRequired string `json:"extra_credits_consent_required,omitempty"`
	ExtraCreditsOverLimit       string `json:"extra_credits_over_limit,omitempty"`
	// InputSource* are the reasons a Provider's synchronous input check
	// refuses a step before admission (#358): the source no longer matches the
	// frozen input, the server cannot read it now, or it is too large, of an
	// unsupported type, outside the image dimensions, unreadable as the
	// declared format, or not a native same-Provider Task for Rig Check. Each
	// is Schema copy with the values named in InputRefusal, so the Agent's
	// tool result follows the turn's language. Empty means the Provider keeps
	// its own diagnostic.
	InputSourceMismatch    string `json:"input_source_mismatch,omitempty"`
	InputSourceUnavailable string `json:"input_source_unavailable,omitempty"`
	InputSourceTooLarge    string `json:"input_source_too_large,omitempty"`
	// InputSourceModelTooLarge is InputSourceTooLarge for a 3D source model
	// over source_model_limit.max_bytes (#1495). Empty uses the former.
	InputSourceModelTooLarge string `json:"input_source_model_too_large,omitempty"`
	InputSourceMediaType     string `json:"input_source_media_type,omitempty"`
	// InputSourceModelMediaType is InputSourceMediaType for a 3D model source;
	// it adds the way to a supported format (#1062). Empty uses the former.
	InputSourceModelMediaType string `json:"input_source_model_media_type,omitempty"`
	InputSourceDimensions     string `json:"input_source_dimensions,omitempty"`
	InputSourceInvalid        string `json:"input_source_invalid,omitempty"`
	InputSourceRigRequired    string `json:"input_source_rig_required,omitempty"`
	// InputSourcePixels is the pixel-limit refusal for an image; it names the
	// actual dimensions and the maximum pixel count without inventing a
	// minimum width or height.
	InputSourcePixels string `json:"input_source_pixels,omitempty"`
	// InputImagePixels is the pixel-limit refusal for an image input the
	// person can shrink (#801): {label}, {width}, {height}, {max_pixels} and
	// the suggested {suggested_width}×{suggested_height} within the limit.
	InputImagePixels string `json:"input_image_pixels,omitempty"`
	// InputImageTooLarge is the byte-limit refusal for an input file at
	// request encoding (#801): {label}, {size} and {limit}.
	InputImageTooLarge string `json:"input_image_too_large,omitempty"`
	// InputImageFlattenedTooLarge is the refusal for a transparent image that
	// is over the byte limit once alpha_flatten was applied (#1485): {label},
	// {index} (its place in the parameter), {size} and {limit}.
	InputImageFlattenedTooLarge string `json:"input_image_flattened_too_large,omitempty"`
	// InputMaskedPictureShape is the refusal for a masked edit of a picture whose
	// shape the model cannot draw (#1483): {label}, {width}, {height} and
	// {max_ratio}, the longest side the model draws for a short side of 1.
	InputMaskedPictureShape string `json:"input_masked_picture_shape,omitempty"`
	// InputParameterInvalid is the refusal for one input parameter with an
	// invalid value; {label} is the parameter's public Schema label.
	// InputParametersInvalid is the same refusal when no public label exists.
	InputParameterInvalid  string `json:"input_parameter_invalid,omitempty"`
	InputParametersInvalid string `json:"input_parameters_invalid,omitempty"`
	// InputSourceTaskExpired / InputSourceTaskUnsupported are the reasons a
	// Task-dependency source is refused at the kernel boundary; {label} is the
	// source parameter's public Schema label. They keep the two common causes
	// distinct instead of returning a raw internal dependency diagnostic.
	InputSourceTaskExpired     string `json:"input_source_task_expired,omitempty"`
	InputSourceTaskUnsupported string `json:"input_source_task_unsupported,omitempty"`
	// InputSourceFaceLimit is the refusal for a 3D source whose triangle-face
	// count is over the step's declared limit (#103); {faces} is the counted
	// value and {limit} the declared maximum.
	InputSourceFaceLimit string `json:"input_source_face_limit,omitempty"`
	// InputSourceFaceLimitAlternative is the same refusal for a step whose
	// source_model_limit declares triangle_alternative (#1495); {faces},
	// {limit} and {alternative}. Empty uses the former.
	InputSourceFaceLimitAlternative string `json:"input_source_face_limit_alternative,omitempty"`
	// InputParameterRange is the refusal for a number the caller gave outside
	// the range the parameter's maximum_when entries allow for the chosen
	// combination (#139: Tripo's face limit with smart low poly); {label},
	// {value}, {minimum} and {maximum}. Nothing is sent upstream.
	InputParameterRange string `json:"input_parameter_range,omitempty"`
	// PlanSourceFaceLimit is the refusal of a whole Processing Plan before any
	// step is paid (#121): an earlier step's declared output (Offering.
	// OutputTriangles) is estimated over the SourceModelLimit of a later step.
	// {source_service} is the earlier step's service, {service} the limited
	// one, {estimate} the estimated triangles, {limit} the declared maximum and
	// {choices} the compatible "topology ≤ target face count" pairs.
	PlanSourceFaceLimit string `json:"plan_source_face_limit,omitempty"`
}

// ReferenceLimitText is the reference-limit template for a model that takes
// count pictures: the one-picture text when count is 1 and it is declared,
// otherwise the general text.
func (messages ExecutionMessages) ReferenceLimitText(count int) string {
	if count == 1 && messages.ReferenceLimitOne != "" {
		return messages.ReferenceLimitOne
	}
	return messages.ReferenceLimit
}

// ReferenceLimitExceededText fills the refusal text for a reference-image
// list of actual pictures when the Offering takes at most maximum. It returns
// "" when the Schema declares no text; the pairs are DetailTemplate's
// {name}/value replacements for a requester-visible reason (#329).
func (messages ExecutionMessages) ReferenceLimitExceededText(label string, actual, maximum int) (string, []string) {
	if messages.ReferenceLimitExceeded == "" {
		return "", nil
	}
	values := []string{"{label}", label, "{actual}", strconv.Itoa(actual), "{max}", strconv.Itoa(maximum)}
	return strings.NewReplacer(values...).Replace(messages.ReferenceLimitExceeded), values
}

type CancellationPolicy struct {
	Supported      bool   `json:"supported"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	LocalOnly      string `json:"local_only"`
	Requesting     string `json:"requesting"`
	Confirmed      string `json:"confirmed"`
	Failed         string `json:"failed"`
	Unsupported    string `json:"unsupported"`
	Unknown        string `json:"unknown"`
}

// EstimateTotalCredits 按用户输入计算本次提交的预计积分：声明了
// estimated_credits_unit_parameter 时按参数值（>=1）乘算单件价；
// 缺失或不可解码按单件价。声明了 cost 的 Offering 另加该输入触发的
// 额外积分（同一共享评估器 EvaluateExtraCredits；输入不可评估时只计
// 基础价，提交期校验仍 fail-closed）。这是展示口径，不是结算。
func (o Offering) EstimateTotalCredits(input json.RawMessage) int {
	total := o.estimateBaseCredits(input)
	if o.Cost == nil || o.Cost.ExtraCredits <= 0 {
		return total
	}
	if extra, err := EvaluateExtraCredits(*o.Cost, input); err == nil && extra > 0 {
		total += extra
	}
	return total
}

// MaximumEstimatedCredits is the highest estimate the user's optional billed
// choices can reach, or 0 when no choice changes the price. It is a derived
// number for clients that cannot (and must not) read the cost declaration.
func (o Offering) MaximumEstimatedCredits() int {
	if o.Cost == nil || o.Cost.ExtraCredits <= 0 {
		return 0
	}
	multiplier := 1
	if o.Cost.SelectionParameter != "" {
		for _, parameter := range o.Parameters {
			if parameter.Name == o.Cost.SelectionParameter && len(parameter.Options) > 0 {
				multiplier = len(parameter.Options)
			}
		}
	}
	return o.EstimatedCredits + o.Cost.ExtraCredits*multiplier
}

// QuotedCredits is the estimate an Offering is quoted at before the person
// makes any optional billed choice: the base price plus the extra credits its
// fixed parameter values always incur (#324: Tripo's complete export delivery
// always includes every listed format, so segmentation is quoted at 90, not at
// its 40 base). Clients show it as the price, or as the low end of a range up
// to MaximumEstimatedCredits. It is evaluated by EstimateTotalCredits, so it is
// the same number a submission with only the fixed values is estimated at.
func (o Offering) QuotedCredits() int {
	if o.Cost == nil || o.Cost.ExtraCredits <= 0 {
		return o.EstimatedCredits
	}
	fixed := map[string]json.RawMessage{}
	for _, parameter := range o.Parameters {
		if parameter.Fixed && len(parameter.Default) > 0 {
			fixed[parameter.Name] = parameter.Default
		}
	}
	if len(fixed) == 0 {
		return o.EstimatedCredits
	}
	encoded, err := json.Marshal(fixed)
	if err != nil {
		return o.EstimatedCredits
	}
	return o.EstimateTotalCredits(encoded)
}

// AcceptsSavedModelSource reports whether the Offering declares a saved-file
// (asset) source parameter. A route that only names the original upstream task
// cannot convert the files the platform already stored.
func (o Offering) AcceptsSavedModelSource() bool {
	for _, parameter := range o.Parameters {
		if role, ok := SourceParameterRole(parameter); ok && role == SemanticSourceAsset {
			return true
		}
	}
	return false
}

// HighestEstimatedCredits is the most one run of the Offering can cost in
// credits over every input its contract accepts: the base estimate at the
// largest unit count it declares, plus its optional billed extras at their
// highest. Unlike MaximumEstimatedCredits it is the absolute bound, so a free
// Offering is 0 and an Offering without optional extras is its base price.
// The automatic delivery completion bounds what it may spend by it before it
// starts a paid run.
func (o Offering) HighestEstimatedCredits() int {
	base := o.EstimatedCredits
	if base <= 0 {
		base = 0
	} else if o.EstimatedCreditsUnitParameter != "" {
		// The largest declared unit count, capped the way estimateBaseCredits
		// caps a request, so the bound never falls below a real estimate.
		units := 1
		for _, parameter := range o.Parameters {
			if parameter.Name != o.EstimatedCreditsUnitParameter {
				continue
			}
			if parameter.MaxItems > 1 {
				units = parameter.MaxItems
			} else if len(parameter.Options) > 1 {
				units = len(parameter.Options)
			}
		}
		if units > 1000 {
			units = 1000
		}
		base *= units
	}
	if o.Cost != nil && o.Cost.ExtraCredits > 0 {
		multiplier := 1
		if o.Cost.SelectionParameter != "" {
			for _, parameter := range o.Parameters {
				if parameter.Name == o.Cost.SelectionParameter && len(parameter.Options) > 0 {
					multiplier = len(parameter.Options)
				}
			}
		}
		base += o.Cost.ExtraCredits * multiplier
	}
	return base
}

func (o Offering) estimateBaseCredits(input json.RawMessage) int {
	if o.EstimatedCreditsUnitParameter == "" || o.EstimatedCredits <= 0 {
		return o.EstimatedCredits
	}
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 {
		return o.EstimatedCredits
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var values map[string]any
	if err := decoder.Decode(&values); err != nil {
		return o.EstimatedCredits
	}
	number, ok := values[o.EstimatedCreditsUnitParameter].(json.Number)
	if !ok {
		return o.EstimatedCredits
	}
	units, err := number.Int64()
	if err != nil || units < 1 {
		return o.EstimatedCredits
	}
	if units > 1000 {
		units = 1000
	}
	return o.EstimatedCredits * int(units)
}

// PostSuccessPolicy 声明成功后观察生命周期（§6.1）：快照内嵌（Offering），
// 缺省 = 现状（成功后零观察）。公开投影禁止泄漏 interval/deadline 原始
// 调度字段（§8.1）；只有声明了 observe 时成功提交才初始化 0022 资源态。
type PostSuccessPolicy struct {
	Observe         bool `json:"observe"`
	IntervalSeconds int  `json:"interval_seconds,omitempty"`
	DeadlineSeconds int  `json:"deadline_seconds,omitempty"`
}

type TaskState string

const (
	TaskQueued        TaskState = "QUEUED"
	TaskRunning       TaskState = "RUNNING"
	TaskMaterializing TaskState = "MATERIALIZING"
	TaskSucceeded     TaskState = "SUCCEEDED"
	TaskFailed        TaskState = "FAILED"
	TaskCanceled      TaskState = "CANCELED"
)

func (s TaskState) Terminal() bool {
	return s == TaskSucceeded || s == TaskFailed || s == TaskCanceled
}

func (s TaskState) Valid() bool {
	switch s {
	case TaskQueued, TaskRunning, TaskMaterializing, TaskSucceeded, TaskFailed, TaskCanceled:
		return true
	default:
		return false
	}
}

// PromptWrap rewrites the wire text of the Offering's prompt parameter (semantic
// prompt) when the normalized input matches When (#687): Template holds
// {prompt} exactly once, and the user's prompt replaces it. The frozen input
// keeps the user's own words; only the upstream request carries the wrapped
// text. GPT Image follows a mask only when the prompt names the masked area.
type PromptWrap struct {
	When     ParameterCondition `json:"when"`
	Template string             `json:"template"`
}

// PromptPlaceholder is the slot of PromptWrap.Template the prompt fills.
const PromptPlaceholder = "{prompt}"

// MaskComposite declares that a masked edit is composed back onto the first
// reference picture (#1107): the mask only guides the upstream, which answers
// a whole opaque picture. Pixels the mask keeps are the stored reference's own,
// alpha included. Inside the selection the upstream's pixels are used, except
// that the backdrop colour of alpha_flatten becomes transparent where it connects
// to the transparent outside, unless the reference was that colour already or
// the upstream left it as it was (#1349). The request is the same with or
// without the declaration.
type MaskComposite struct {
	// BackgroundTolerance is the largest difference of any colour channel
	// (0-255) between a pixel and the reference parameter's
	// alpha_flatten.background_color that still reads as that backdrop.
	BackgroundTolerance int `json:"background_tolerance"`
}

// ComposesMask reports whether an Offering's provider_options declare
// mask_composite.
func ComposesMask(providerOptions json.RawMessage) bool {
	var options struct {
		MaskComposite *MaskComposite `json:"mask_composite"`
	}
	return json.Unmarshal(providerOptions, &options) == nil && options.MaskComposite != nil
}

type ImageProtocol struct {
	MaxResponseBytes int64           `json:"max_response_bytes"`
	AuthHeader       string          `json:"auth_header,omitempty"`
	AuthPrefix       string          `json:"auth_prefix,omitempty"`
	Endpoint         string          `json:"endpoint"`
	RequestEncoding  string          `json:"request_encoding,omitempty"`
	RequestTemplate  json.RawMessage `json:"request_template"`
	// PromptWraps are tried in order; the first whose condition matches wraps
	// the prompt (#687). None matching sends the prompt unchanged.
	PromptWraps []PromptWrap `json:"prompt_wraps,omitempty"`
	// MaskComposite is nil when a masked result is delivered as answered.
	MaskComposite *MaskComposite `json:"mask_composite,omitempty"`
	// MaskReference is nil when the mask is sent as the mask parameter's own field.
	MaskReference *MaskReference `json:"mask_reference,omitempty"`
	Response      struct {
		ImagesPath       string `json:"images_path"`
		DefaultMediaType string `json:"default_media_type"`
		Base64Field      string `json:"base64_field"`
		URLField         string `json:"url_field"`
		MediaTypeField   string `json:"media_type_field"`
		Role             string `json:"role"`
		// FinishReasonPath is the dot path of the reason word a 200 answer
		// carries when it produced no picture: Google's legacy finishReason
		// (SAFETY, IMAGE_SAFETY, IMAGE_PROHIBITED_CONTENT, IMAGE_RECITATION,
		// NO_IMAGE, …) on each candidate. The class of a word comes from the
		// connection's error_mapping code map, so an upstream that blocks the
		// prompt with 200 and no image is not reported as a protocol error.
		// Empty means the upstream has no such field and every picture-less 200
		// answer is a protocol failure.
		FinishReasonPath string `json:"finish_reason_path,omitempty"`
		// PromptFeedbackPath is the dot path of a prompt-level block reason the
		// answer carries instead of candidates: Google's
		// promptFeedback.blockReason (SAFETY, IMAGE_SAFETY, …). Read before
		// FinishReasonPath, because a blocked prompt has no candidate at all.
		PromptFeedbackPath string `json:"prompt_feedback_path,omitempty"`
	} `json:"response"`
}

// OfferingKnowledge is an Offering's self-description (#249). It is Schema
// copy: Strengths, Weaknesses and Limitations are public and translated by
// offering_texts; Prompt is Agent-facing prompt craft; ReferenceUse says what
// a reference picture controls; Sources name the provider documents the
// statements were checked against.
type OfferingKnowledge struct {
	Strengths    []string        `json:"strengths,omitempty"`
	Weaknesses   []string        `json:"weaknesses,omitempty"`
	Limitations  []string        `json:"limitations,omitempty"`
	Prompt       *OfferingPrompt `json:"prompt,omitempty"`
	ReferenceUse []string        `json:"reference_use,omitempty"`
	// AlphaOutput says whether the Offering can deliver a real alpha channel
	// (#775): "native" when it takes a transparent background option, "none"
	// when it never does. Empty is unknown. A model that cannot emit alpha
	// still draws a grey-and-white checkerboard when the prompt asks for a
	// transparent background, so the Agent must not pick one on the strength of
	// the prompt alone.
	AlphaOutput string                    `json:"alpha_output,omitempty"`
	Sources     []OfferingKnowledgeSource `json:"sources,omitempty"`
}

// OfferingPrompt states how an Offering wants its text prompt written.
// Language, Form and Unit are closed vocabularies; WordsMin/WordsMax bound the
// advised length in Unit. ReadsText and NegativePrompt are pointers so an
// undeclared value is unknown rather than false.
type OfferingPrompt struct {
	Language       string `json:"language,omitempty"`
	Form           string `json:"form,omitempty"`
	Unit           string `json:"unit,omitempty"`
	WordsMin       int    `json:"words_min,omitempty"`
	WordsMax       int    `json:"words_max,omitempty"`
	ReadsText      *bool  `json:"reads_text,omitempty"`
	NegativePrompt *bool  `json:"negative_prompt,omitempty"`
}

// OfferingKnowledgeSource is one provider document a knowledge statement was
// checked against. CheckedAt is an ISO calendar date (YYYY-MM-DD).
type OfferingKnowledgeSource struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	CheckedAt string `json:"checked_at"`
}

// Prompt writing vocabularies.
const (
	PromptLanguageEnglish = "en"
	PromptLanguageChinese = "zh"
	PromptLanguageUnknown = "unknown"

	PromptFormDescriptive = "descriptive"
	PromptFormKeywords    = "keywords"
	PromptFormUnknown     = "unknown"

	PromptUnitWords      = "words"
	PromptUnitCharacters = "characters"
)

// What an Offering declares about delivering a real alpha channel (#775).
const (
	AlphaOutputNative = "native"
	AlphaOutputNone   = "none"
)

// What a reference picture controls.
const (
	ReferenceUseNone        = "none"
	ReferenceUseGeometry    = "geometry"
	ReferenceUseTexture     = "texture"
	ReferenceUseStyle       = "style"
	ReferenceUseIdentity    = "identity"
	ReferenceUseComposition = "composition"
)

// PublicOfferingKnowledge is the public projection of OfferingKnowledge: the
// three model-quality statements a person reads. Prompt craft, reference use
// and sources stay Agent- or maintainer-facing.
type PublicOfferingKnowledge struct {
	Strengths   []string `json:"strengths,omitempty"`
	Weaknesses  []string `json:"weaknesses,omitempty"`
	Limitations []string `json:"limitations,omitempty"`
}

// Public returns the public projection, or nil when nothing public is
// declared (so an Offering without knowledge omits the field).
func (knowledge *OfferingKnowledge) Public() *PublicOfferingKnowledge {
	if knowledge == nil ||
		(len(knowledge.Strengths) == 0 && len(knowledge.Weaknesses) == 0 && len(knowledge.Limitations) == 0) {
		return nil
	}
	return &PublicOfferingKnowledge{
		Strengths:   append([]string(nil), knowledge.Strengths...),
		Weaknesses:  append([]string(nil), knowledge.Weaknesses...),
		Limitations: append([]string(nil), knowledge.Limitations...),
	}
}
