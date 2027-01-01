// Package schema 承载 catalog 与 generation 共享的契约词表与叶子类型
// （B5 解耦：catalog 不得依赖 generation，业务层单向依赖本包）。
package schema

import "encoding/json"

type Capability string

const (
	TextToImage      Capability = "text-to-image"
	ImageToImage     Capability = "image-to-image"
	TextTo3D         Capability = "text-to-3d"
	ImageTo3D        Capability = "image-to-3d"
	ImageToMultiview Capability = "image-to-multiview"
	EditMultiview    Capability = "edit-multiview"
	Remesh           Capability = "remesh"
	Retexture        Capability = "retexture"
	Rigging          Capability = "rigging"
	RigCheck         Capability = "rig-check"
	Animation        Capability = "animation"
	BackgroundRemove Capability = "background-removal"
	FormatConversion Capability = "format-conversion"
	AssetRecovery    Capability = "asset-recovery"
	ModelSplit       Capability = "model-split"
	ModelMerge       Capability = "model-merge"
	// ModelImport turns a person's own uploaded model file into a platform
	// Task result (#949). It is free and local, and reads only a native upload.
	ModelImport Capability = "model-import"
)

func (c Capability) Valid() bool {
	return validSchemaIdentifier(string(c))
}

func validSchemaIdentifier(value string) bool {
	if len(value) == 0 || len(value) > 64 ||
		value[0] < 'a' || value[0] > 'z' ||
		value[len(value)-1] == '-' {
		return false
	}
	previousHyphen := false
	for _, character := range []byte(value[1:]) {
		switch {
		case character >= 'a' && character <= 'z',
			character >= '0' && character <= '9':
			previousHyphen = false
		case character == '-' && !previousHyphen:
			previousHyphen = true
		default:
			return false
		}
	}
	return true
}

type CapabilityDomain string

const (
	DomainImage      CapabilityDomain = "image"
	DomainModel3D    CapabilityDomain = "model-3d"
	DomainProcessing CapabilityDomain = "processing"
)

func (domain CapabilityDomain) Valid() bool {
	return validSchemaIdentifier(string(domain))
}

type FailureClass string

// FailureInsufficientBalance means the upstream refused because the account
// behind the key has no balance left (arrears, exhausted credits). It is a
// definite refusal that we never retry, and the user hears it as "the provider
// account is out of balance" rather than as a generic rejection.
const (
	FailureInvalidInput        FailureClass = "invalid_input"
	FailureAuthentication      FailureClass = "authentication"
	FailureRateLimited         FailureClass = "rate_limited"
	FailureTransport           FailureClass = "transport"
	FailureTimedOut            FailureClass = "timed_out"
	FailureRejected            FailureClass = "rejected"
	FailureInsufficientBalance FailureClass = "insufficient_balance"
	// FailureCredentialQuota: the account has balance, but the API key itself
	// reached the credit limit its owner set in the provider console (#93).
	// Another key or a larger key limit fixes it; topping up the account does
	// not. A definite refusal that is never retried.
	FailureCredentialQuota FailureClass = "credential_quota"
	// FailurePlanUpgradeRequired: the provider account's plan does not include
	// what the request asks for (a Meshy 402 plan_upgrade_required, #1194).
	// Topping up does not help; another model, a request without the feature or
	// a higher plan does. A definite refusal that is never retried.
	FailurePlanUpgradeRequired FailureClass = "plan_upgrade_required"
	FailureUpstreamUnavailable FailureClass = "upstream_unavailable"
	FailureSubmissionUnknown   FailureClass = "submission_unknown"
	FailureIntegrity           FailureClass = "integrity_failure"
	FailureProtocol            FailureClass = "protocol"
	FailureInternal            FailureClass = "internal"
	// FailureSourceExpired: the Provider no longer keeps the job a task
	// dependency refers to (#325: an expired Meshy task answers 404). The same
	// input fails again, so it is never retried; a new request can use the
	// saved model file instead.
	FailureSourceExpired FailureClass = "source_expired"
	// FailureContentRejected: the Provider's content-safety review refused
	// the prompt or pictures (#35: moderation_blocked, a safety filter). The
	// same input fails again, so it is never retried; other input may pass.
	FailureContentRejected FailureClass = "content_rejected"
	// FailureUpstreamDenied: the upstream image service refused to serve the
	// request (HTTP 403, e.g. a gateway whose IP allow-list misses us). It is
	// about access, not about the prompt or pictures, so rewriting the input
	// does not help and it is never retried; an administrator has to fix it.
	FailureUpstreamDenied FailureClass = "upstream_denied"
	// FailureUpstreamQueueTimeout: the upstream accepted the job but kept it in
	// its own queue past the declared queue wait limit (#136). The job may
	// still run and bill, so the failure is ambiguous and never retried.
	FailureUpstreamQueueTimeout FailureClass = "upstream_queue_timeout"
)

// FailureReasonAdapterUnavailable is the Schema message key of the reason a
// Task fails when its Offering's adapter is not registered (a connection the
// Catalog no longer declares, a Provider that is off, #1169). The wording
// belongs to the Product Schema, in each language; Go keeps neither the
// sentence nor the adapter key, which is an internal name.
const FailureReasonAdapterUnavailable = "failure.reason.adapter_unavailable"

// FailureReasonAdapterUnavailableAfterSubmit is the same cause found after the
// upstream accepted the job (#1196): the job may have run and billed, so the
// text tells the person to have the charge checked. The class and the retry
// and billing rules are those of FailureReasonAdapterUnavailable.
const FailureReasonAdapterUnavailableAfterSubmit = "failure.reason.adapter_unavailable_after_submit"

// FailureReasonCanceledByUser is the Schema message key of the reason of a
// Task the person stopped (generation.Module.Cancel: the task centre, an MCP
// cancel, or stopping the turn, #1242). The class stays rejected, so retry and
// billing rules do not change; only the text tells the person's own stop apart
// from an upstream that refused or cancelled the job.
const FailureReasonCanceledByUser = "failure.reason.canceled_by_user"

// FailureReasonCanceledByUserMayCharge is the same stop when the Task had been
// submitted and nothing proves that it was not charged (#1413). The text is
// optional: without it the person reads FailureReasonCanceledByUser.
const FailureReasonCanceledByUserMayCharge = "failure.reason.canceled_by_user_may_charge"

// FailureReasonModelTooLarge is the Schema message key of the reason of a Task
// whose required file is larger than its limit (#1395), for an Offering that
// skips its other oversized formats: the provider finished and charged, and
// fetching the same result again meets the same limit.
const FailureReasonModelTooLarge = "failure.reason.model_too_large"

// NoticeFormatsOversize is the notice of a succeeded Task that did not save
// some formats because their files are too large (#1395). The Schema messages
// task.notice.formats_oversize and task.notice.formats_oversize_named say it.
const NoticeFormatsOversize = "formats_oversize"

// NoticeFormatsSourceOversize is the notice of a succeeded Task that has no
// file of some formats because its result is larger than the file the provider
// exports them from (#1467): nothing was exported or charged for them. The
// Schema messages task.notice.formats_source_oversize and _named say it, with
// {limit} filled from the declared limit.
const NoticeFormatsSourceOversize = "formats_source_oversize"

// Valid 报告声明的失败分类词是否属于封闭枚举。
func (class FailureClass) Valid() bool {
	switch class {
	case FailureInvalidInput,
		FailureAuthentication,
		FailureRateLimited,
		FailureTransport,
		FailureTimedOut,
		FailureRejected,
		FailureInsufficientBalance,
		FailureCredentialQuota,
		FailurePlanUpgradeRequired,
		FailureUpstreamUnavailable,
		FailureSubmissionUnknown,
		FailureIntegrity,
		FailureProtocol,
		FailureInternal,
		FailureSourceExpired,
		FailureContentRejected,
		FailureUpstreamDenied,
		FailureUpstreamQueueTimeout:
		return true
	default:
		return false
	}
}

type ParameterCondition struct {
	Parameter string          `json:"parameter"`
	Operator  string          `json:"operator"`
	Value     json.RawMessage `json:"value,omitempty"`
}

type ParameterNotice struct {
	When       ParameterCondition `json:"when"`
	MessageKey string             `json:"message_key"`
	Tone       string             `json:"tone"`
}

type ParameterSemantic string

const (
	SemanticPrompt         ParameterSemantic = "prompt"
	SemanticMask           ParameterSemantic = "mask"
	SemanticNegativePrompt ParameterSemantic = "negative-prompt"
	SemanticReferenceImage ParameterSemantic = "reference-image"
	SemanticPolycount      ParameterSemantic = "polycount"
	SemanticOutputSize     ParameterSemantic = "output-size"
	SemanticQuality        ParameterSemantic = "quality"
	// SemanticReferenceViews names the view (front, left, ...) of each
	// reference picture, in the same order. An Offering that declares it takes
	// several views of one object (#65); its options are the view keys.
	SemanticReferenceViews ParameterSemantic = "reference-views"
	// SemanticReferenceImageLabels names the orientation mark of each reference
	// picture, in the same order, for an upstream that takes marks next to
	// plain pictures (Hyper3D Rodin's image_label, #376). Unlike
	// SemanticReferenceViews it does not make an Offering a multi-view step:
	// the pictures stay one plain reference set and the marks only hint the
	// service which side each shows.
	SemanticReferenceImageLabels ParameterSemantic = "reference-image-labels"
	// SemanticTextureSize marks the texture resolution a 3D step delivers, by
	// its edge in pixels; a session purpose's max_texture_size bounds it (#129).
	SemanticTextureSize ParameterSemantic = "texture-size"

	// 来源/动作族标记处理链参数的稳定角色：跨 Provider 的参数名可由
	// Schema 自由声明，消费方按语义定位（同名回退见 SourceParameterRole）。
	SemanticSourceTask  ParameterSemantic = "source-task"
	SemanticSourceAsset ParameterSemantic = "source-asset"
	SemanticSourceURL   ParameterSemantic = "source-url"
	SemanticAction      ParameterSemantic = "action"
	// SemanticImportSource marks the one native upload a model-import step
	// reads (#949). It is deliberately not a source role: no Task output, no
	// source-asset resolver and no harness source binding may take it.
	SemanticImportSource ParameterSemantic = "import-source"
)

// ImportSourceAssetType is the stored asset type of a raw model upload made
// for import. It is a different identity from the uploaded static model so a
// downstream parameter that expects a validated GLB can never receive it.
const ImportSourceAssetType = "import-source"

// ImportFormat is one source format a model import may take. The list lives
// here, not next to the converters, so Catalog validation can check a declared
// format without importing the converter packages (#949). The converters are
// registered in internal/assets/modelimport and a test keeps the two in step.
type ImportFormat struct {
	ID        string
	Extension string
	MediaType string
}

var importFormats = []ImportFormat{
	{ID: "glb", Extension: ".glb", MediaType: "model/gltf-binary"},
	{ID: "gltf", Extension: ".gltf", MediaType: "model/gltf+json"},
	{ID: "obj", Extension: ".obj", MediaType: "model/obj"},
	{ID: "stl", Extension: ".stl", MediaType: "model/stl"},
	{ID: "ply", Extension: ".ply", MediaType: "model/ply"},
	{ID: "fbx", Extension: ".fbx", MediaType: "model/fbx"},
}

// ImportFormats lists the importable source formats.
func ImportFormats() []ImportFormat { return append([]ImportFormat(nil), importFormats...) }

// ImportFormatByID returns the importable format with this ID.
func ImportFormatByID(id string) (ImportFormat, bool) {
	for _, format := range importFormats {
		if format.ID == id {
			return format, true
		}
	}
	return ImportFormat{}, false
}

// ImportFormatByExtension returns the importable format of a lowercase file
// extension such as ".glb".
func ImportFormatByExtension(extension string) (ImportFormat, bool) {
	for _, format := range importFormats {
		if format.Extension == extension {
			return format, true
		}
	}
	return ImportFormat{}, false
}

func (semantic ParameterSemantic) Valid() bool {
	switch semantic {
	case SemanticPrompt,
		SemanticMask,
		SemanticNegativePrompt,
		SemanticReferenceImage,
		SemanticPolycount,
		SemanticOutputSize,
		SemanticQuality,
		SemanticReferenceViews,
		SemanticReferenceImageLabels,
		SemanticTextureSize,
		SemanticSourceTask,
		SemanticSourceAsset,
		SemanticSourceURL,
		SemanticAction,
		SemanticImportSource:
		return true
	default:
		return false
	}
}

// ParameterSemantic 的三个闭包各自归属明确、不得互相推定：
//   - 词表闭包：Valid()，Schema 可声明的全部语义；
//   - 资源别名闭包：catalog 的 asset_aliases 校验
//     （knownParameterSemantic），只收服务端按语义定位资源的别名；
//   - skill 覆盖闭包：SkillSettable，skill 只能覆盖"用户可填"的生成
//     参数。来源与动作族不在此闭包：来源由处理规划器按计划注入，动作由
//     用户在处理面板显式选择（Schema 是 UI 唯一配置来源，AGENTS 工作区
//     交互契约），skill 无权代填。
//
// SkillSettable 是**显式白名单**而非"词表减来源动作族"：新增语义必须在此
// 表态后才能被 skill 覆盖，否则一个系统注入型语义会静默落入闭包并覆盖
// 规划器/用户已定的值（executor.buildInput 的 override 应用循环）。
func (semantic ParameterSemantic) SkillSettable() bool {
	switch semantic {
	case SemanticPrompt,
		SemanticMask,
		SemanticNegativePrompt,
		SemanticReferenceImage,
		SemanticPolycount,
		SemanticOutputSize,
		SemanticQuality:
		return true
	default:
		return false
	}
}

// SourceParameterRole 判定参数是否承担处理链来源角色，返回其角色语义：
// 已声明 semantic 时以其为准（非来源语义即非来源参数）；未声明时按遗留
// 名+类型回退（与 B7 mask 判定同款方法论）。回退分支只在 Schema 未标注
// semantic 的存量 Offering 上生效。
func SourceParameterRole(parameter Parameter) (ParameterSemantic, bool) {
	if parameter.Semantic != "" {
		switch parameter.Semantic {
		case SemanticSourceTask, SemanticSourceAsset, SemanticSourceURL:
			return parameter.Semantic, true
		}
		return "", false
	}
	switch {
	case parameter.Name == "source_task" && parameter.Type == "task":
		return SemanticSourceTask, true
	case parameter.Name == "source_asset" && parameter.Type == "asset":
		return SemanticSourceAsset, true
	case parameter.Name == "source_url" && parameter.Type == "text":
		return SemanticSourceURL, true
	case parameter.Name == "source_assets":
		return SemanticSourceAsset, true
	}
	return "", false
}

// StepInputParameter reports whether parameter is an ordinary input the person
// or the Agent supplies for a step: not fixed by the Schema, not one of the
// step's source parameters and not hidden from the person. It is the one
// filter every projection of "what this step takes" starts from (A2, #121).
func StepInputParameter(parameter Parameter) bool {
	if _, source := SourceParameterRole(parameter); source || parameter.Fixed {
		return false
	}
	return parameter.Presentation == nil || parameter.Presentation.Surface != SurfaceHidden
}

// ConversationReferenceImage reports whether parameter takes its value from the
// conversation: a reference image the person attaches to a message or names by
// its handle (#187 D, #92). Such a picture belongs to one request, so the Agent
// passes the handle and the executor resolves it to an owned input asset; the
// saved settings never fix or fill it. A caller that also keeps the step's
// extra-credit consent parameter out excludes Offering.ExtraConsentParameter
// itself.
func ConversationReferenceImage(parameter Parameter) bool {
	return StepInputParameter(parameter) && parameter.Semantic == SemanticReferenceImage &&
		(parameter.Type == "asset" || parameter.Type == "asset-array")
}
