package catalog

import (
	"encoding/json"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// Schema types define the catalog document, application configuration and public DTOs.
// Loading, domain validation, public projection and cloning live in separate catalog files.

type Catalog struct {
	application ApplicationSchema
	byID        generationMap
	// sharedLists holds the sorted, enabled Offerings per capability, built
	// once at Load (#413). They are the Catalog's own immutable values: List
	// deep-copies, ListShared hands these out as read-only.
	sharedLists map[schemacontract.Capability][]schemacontract.Offering
}

type generationMap map[schemacontract.OfferingID]schemacontract.Offering

type document struct {
	Version     int                `json:"version"`
	Application *ApplicationSchema `json:"application"`
	Offerings   []rawOffering      `json:"offerings"`
}

// ApplicationSchema 是运行策略、权限和展示文本的统一配置真源。
// 它与 Offering 放在同一份严格校验的 Product Schema Catalog 中，
// 以便运行时、HTTP 投影和前端展示消费同一版本的配置。
type ApplicationSchema struct {
	AgentConfiguration AgentConfigurationSchema `json:"agent_configuration"`
	// LLMSettings is the administrator's LLM settings page and the
	// environment contract of chat model connections (#322). Optional so
	// older external Catalog documents stay valid.
	LLMSettings *LLMSettingsSchema `json:"llm_settings,omitempty"`
	// Diagnostics is the administrator's read-only runtime view (#233). Server
	// side only and optional, like LLMSettings.
	Diagnostics *DiagnosticsSchema `json:"diagnostics,omitempty"`
	Revision    string             `json:"revision"`
	// Terminology declares the user-facing words for one concept and the
	// aliases Catalog loading rejects. Server-side only: the browser consumes
	// the copy itself, not the glossary.
	Terminology       *TerminologySchema       `json:"terminology,omitempty"`
	Runtime           RuntimeSchema            `json:"runtime"`
	Content           ContentSchema            `json:"content"`
	Chat              ChatSchema               `json:"chat"`
	Canvas            CanvasSchema             `json:"canvas"`
	ProviderWebhooks  []ProviderWebhookSchema  `json:"provider_webhooks"`
	ProviderDiscovery ProviderDiscoverySchema  `json:"provider_discovery"`
	TaskHistory       TaskHistorySchema        `json:"task_history"`
	TaskStream        TaskStreamSchema         `json:"task_stream"`
	Administration    AdministrationSchema     `json:"administration"`
	Capabilities      []CapabilityPresentation `json:"capabilities"`
	TaskStates        []TaskStatePresentation  `json:"task_states"`
	AuditActions      []ValueLabel             `json:"audit_actions"`
	Authentication    AuthenticationSchema     `json:"authentication"`
	// ModelDelivery is server-side only: it is not part of the public
	// projection (the workspace consumes the coverage API instead).
	ModelDelivery ModelDeliverySchema `json:"model_delivery"`
	// Localization declares the UI locales and every non-default locale's
	// copy. Omitted, the application has one locale: runtime.frontend.display_locale.
	Localization *LocalizationSchema `json:"localization,omitempty"`
	// Project is the owner-scoped project contract (#240): the reusable
	// style guide, character/prop references and production conventions a
	// session inherits. Optional so older external Catalog documents stay
	// valid; omitted, the project routes are not registered.
	Project *ProjectSchema `json:"project,omitempty"`
	// AssetList is the project's work list (#327): the kinds, routes, states and
	// copy of a list of assets to make. Optional so older external Catalog
	// documents stay valid; omitted, no list can be proposed. It requires
	// application.step_policy so 3D planned steps always have one definition.
	AssetList *AssetListSchema `json:"asset_list,omitempty"`
	// StepPolicy is the 3D step mode (#330): the person's settings for how many
	// 3D steps an asset list or an external MCP session may use. Optional so
	// older external Catalog documents stay valid; omitted, the internal steps
	// approval mode and the settings route do not exist.
	StepPolicy     *StepPolicySchema     `json:"step_policy,omitempty"`
	ProviderStatus *ProviderStatusSchema `json:"provider_status,omitempty"`
	// AccessKeys is the personal access keys (#332): keys a person issues so a
	// program, such as an external MCP client, can act as them. Optional so
	// older external Catalog documents stay valid; omitted, the key management
	// routes are not registered and no key can be issued.
	AccessKeys *AccessKeysSchema `json:"access_keys,omitempty"`
	// MCPPublic is the external MCP service (#332): a listener of its own that
	// serves personal access keys only. Optional so older external Catalog
	// documents stay valid; omitted, no listener starts. Server-side only.
	MCPPublic *MCPPublicSchema `json:"mcp_public,omitempty"`
	// ProviderDeprecations lists, per Provider, the models, wire fields and
	// values its current documentation has deprecated or retired (#329).
	// Catalog loading rejects an Offering that would send one. Server-side
	// only: not part of the public projection.
	ProviderDeprecations []ProviderDeprecationSchema `json:"provider_deprecations,omitempty"`
}

// ProviderDeprecationSchema is one Provider's deprecation baseline, checked
// against its official documentation on VerifiedAt (#329).
type ProviderDeprecationSchema struct {
	ProviderID string   `json:"provider_id"`
	VerifiedAt string   `json:"verified_at"`
	Sources    []string `json:"sources"`
	// ModelFields are the wire fields that carry the upstream model, such as
	// Meshy's ai_model.
	ModelFields []string `json:"model_fields"`
	// HistoryOfferings are disabled Offerings kept only so historical tasks
	// and legacy mappings keep their identity. They are exempt from the
	// checks below and must stay disabled.
	HistoryOfferings []schemacontract.OfferingID `json:"history_offerings,omitempty"`
	Models           []DeprecatedWireValue       `json:"models,omitempty"`
	Parameters       []DeprecatedWireField       `json:"parameters,omitempty"`
	Values           []DeprecatedWireFieldValue  `json:"values,omitempty"`
	// Exemptions keep one deprecated field on one Offering while its
	// replacement is not yet delivered. Each names the tracking Issue.
	Exemptions []DeprecationExemption `json:"exemptions,omitempty"`
}

// DeprecationExemption allows one deprecated field on one Offering.
type DeprecationExemption struct {
	OfferingID schemacontract.OfferingID `json:"offering_id"`
	Field      string                    `json:"field"`
	Issue      string                    `json:"issue"`
	Reason     string                    `json:"reason"`
}

// DeprecatedWireValue is a model value no Offering may send. Endpoints
// limits the entry to those provider_options.endpoint values; empty means
// every endpoint.
type DeprecatedWireValue struct {
	Value       string   `json:"value"`
	Endpoints   []string `json:"endpoints,omitempty"`
	Replacement string   `json:"replacement,omitempty"`
	Reason      string   `json:"reason"`
}

// DeprecatedWireField is a request field no Offering may send.
type DeprecatedWireField struct {
	Name        string   `json:"name"`
	Endpoints   []string `json:"endpoints,omitempty"`
	Replacement string   `json:"replacement,omitempty"`
	Reason      string   `json:"reason"`
}

// DeprecatedWireFieldValue is one value of a request field no Offering may
// send.
type DeprecatedWireFieldValue struct {
	Field       string   `json:"field"`
	Value       string   `json:"value"`
	Endpoints   []string `json:"endpoints,omitempty"`
	Replacement string   `json:"replacement,omitempty"`
	Reason      string   `json:"reason"`
}

// ProviderWebhookSchema 拥有 Provider 回调入口的路径、认证、payload 定位和响应线协议。
type ProviderWebhookSchema struct {
	ID                 string                   `json:"id"`
	ProviderID         string                   `json:"provider_id"`
	Route              string                   `json:"route"`
	PathParameter      string                   `json:"path_parameter"`
	PathSecretSetting  string                   `json:"path_secret_setting"`
	KeySetting         string                   `json:"key_setting"`
	KeyHeaders         []string                 `json:"key_headers"`
	PayloadJobIDFields []string                 `json:"payload_job_id_fields"`
	EventType          string                   `json:"event_type"`
	API                ProviderWebhookAPISchema `json:"api"`
}

type ProviderWebhookAPISchema struct {
	TimestampLayout string                     `json:"timestamp_layout"`
	Fields          ProviderWebhookAPIFields   `json:"fields"`
	Values          ProviderWebhookAPIValues   `json:"values"`
	Statuses        ProviderWebhookAPIStatuses `json:"statuses"`
}

type ProviderWebhookAPIFields struct {
	Error     string `json:"error"`
	Received  string `json:"received"`
	Timestamp string `json:"timestamp"`
	Status    string `json:"status"`
	Service   string `json:"service"`
}

type ProviderWebhookAPIValues struct {
	NotFound     string `json:"not_found"`
	Unauthorized string `json:"unauthorized"`
	BadRequest   string `json:"bad_request"`
	Unavailable  string `json:"unavailable"`
	OK           string `json:"ok"`
	Service      string `json:"service"`
}

type ProviderWebhookAPIStatuses struct {
	OK           int `json:"ok"`
	BadRequest   int `json:"bad_request"`
	Unauthorized int `json:"unauthorized"`
	NotFound     int `json:"not_found"`
	Unavailable  int `json:"unavailable"`
}

// ProviderDiscoverySchema 拥有 Provider/Offering 浏览器发现接口的公开线协议。
type ProviderDiscoverySchema struct {
	API                          ProviderDiscoveryAPISchema     `json:"api"`
	LegacyModels                 []ProviderDiscoveryLegacyModel `json:"legacy_models"`
	LegacyConstraintOptionLabels map[string]map[string]string   `json:"legacy_constraint_option_labels"`
}

type ProviderDiscoveryLegacyModel struct {
	ModelID               string                                                                    `json:"model_id"`
	NativePricing         bool                                                                      `json:"native_pricing,omitempty"`
	ProviderKey           string                                                                    `json:"provider_key"`
	Name                  string                                                                    `json:"name,omitempty"`
	Recommended           *bool                                                                     `json:"recommended,omitempty"`
	ParameterProjections  map[schemacontract.Capability]ProviderDiscoveryLegacyParameterProjection  `json:"parameter_projections,omitempty"`
	ConstraintProjections map[schemacontract.Capability]ProviderDiscoveryLegacyConstraintProjection `json:"constraint_projections,omitempty"`
}

type ProviderDiscoveryLegacyParameterProjection struct {
	Order  []string                                               `json:"order,omitempty"`
	Omit   []string                                               `json:"omit,omitempty"`
	Fields map[string]ProviderDiscoveryLegacyParameterFieldSchema `json:"fields,omitempty"`
}

type ProviderDiscoveryLegacyParameterFieldSchema struct {
	Omit        []string        `json:"omit,omitempty"`
	Required    *bool           `json:"required,omitempty"`
	Description *string         `json:"description,omitempty"`
	Default     json.RawMessage `json:"default,omitempty"`
}

type ProviderDiscoveryLegacyConstraintProjection struct {
	Omit      []string                                        `json:"omit,omitempty"`
	Overrides ProviderDiscoveryLegacyConstraintOverrideSchema `json:"overrides,omitempty"`
}

type ProviderDiscoveryLegacyConstraintOverrideSchema struct {
	PromptMaxLength         *int     `json:"prompt_max_length,omitempty"`
	NegativePromptMaxLength *int     `json:"negative_prompt_max_length,omitempty"`
	ReferenceImageMin       *int     `json:"reference_image_min,omitempty"`
	ReferenceImageMax       *int     `json:"reference_image_max,omitempty"`
	ReferenceImageMaxSize   *int64   `json:"reference_image_max_size,omitempty"`
	PolycountMin            *float64 `json:"polycount_min,omitempty"`
	PolycountMax            *float64 `json:"polycount_max,omitempty"`
}

type ProviderDiscoveryAPISchema struct {
	Query             ProviderDiscoveryQuerySchema            `json:"query"`
	ProjectionValues  ProviderDiscoveryProjectionValueSchema  `json:"projection_values"`
	EnvelopeFields    ProviderDiscoveryEnvelopeFieldSchema    `json:"envelope_fields"`
	ProviderFields    ProviderDiscoveryProviderFieldSchema    `json:"provider_fields"`
	ParameterFields   ProviderDiscoveryParameterFieldSchema   `json:"parameter_fields"`
	OptionFields      ProviderDiscoveryOptionFieldSchema      `json:"option_fields"`
	ConditionFields   ProviderDiscoveryConditionFieldSchema   `json:"condition_fields"`
	NoticeFields      ProviderDiscoveryNoticeFieldSchema      `json:"notice_fields"`
	ForcedValueFields ProviderDiscoveryForcedValueFieldSchema `json:"forced_value_fields"`
	InputFields       ProviderDiscoveryInputFieldSchema       `json:"input_fields"`
	ConstraintFields  ProviderDiscoveryConstraintFieldSchema  `json:"constraint_fields"`
}

type ProviderDiscoveryQuerySchema struct {
	Capability string `json:"capability"`
	Domain     string `json:"domain"`
	Projection string `json:"projection"`
}

type ProviderDiscoveryProjectionValueSchema struct {
	Extended string `json:"extended"`
}

type ProviderDiscoveryEnvelopeFieldSchema struct {
	Providers    string `json:"providers"`
	DefaultModel string `json:"default_model"`
}

type ProviderDiscoveryProviderFieldSchema struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Capabilities     string `json:"capabilities"`
	Domain           string `json:"domain"`
	Features         string `json:"features"`
	ParameterSchemas string `json:"parameter_schemas"`
	InputSchemas     string `json:"input_schemas"`
	Constraints      string `json:"constraints"`
	Recommended      string `json:"recommended"`
	EstimatedCredits string `json:"estimated_credits"`
	NativeQuotes     string `json:"native_quotes,omitempty"`
	ProviderKey      string `json:"provider_key"`
	// EstimatedExtraCredits 是安全派生的额外积分估算线名（extended
	// 投影专用，§8.2）：只输出数字，不输出 cost 原始声明。
	EstimatedExtraCredits string `json:"estimated_extra_credits,omitempty"`
}

type ProviderDiscoveryParameterFieldSchema struct {
	AdjustmentPolicy string `json:"adjustment_policy,omitempty"`
	AdjustmentReason string `json:"adjustment_reason,omitempty"`
	ReadOnly         string `json:"readonly,omitempty"`
	Validation       string `json:"validation,omitempty"`
	Name             string `json:"name"`
	Label            string `json:"label"`
	Type             string `json:"type"`
	Options          string `json:"options"`
	Default          string `json:"default"`
	Required         string `json:"required"`
	Minimum          string `json:"minimum"`
	Maximum          string `json:"maximum"`
	Step             string `json:"step"`
	Description      string `json:"description"`
	DisabledWhen     string `json:"disabled_when"`
	VisibleWhen      string `json:"visible_when"`
	ForcedWhen       string `json:"forced_when"`
	Notices          string `json:"notices"`
	// CostExtra 是安全派生的参数级"参与额外计费"标记线名（extended
	// 投影专用）：布尔值，由 cost.extra_when 派生，不泄漏条件本身。
	CostExtra string `json:"cost_extra,omitempty"`
	// Semantic 是参数语义线名（extended 投影专用）：前端按语义而非
	// 参数名判定能力（B7），缺省不输出。
	Semantic string `json:"semantic,omitempty"`
}

type ProviderDiscoveryOptionFieldSchema struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Group string `json:"group"`
}

// ProviderDiscoveryForcedValueFieldSchema 声明 forced_when 条目对象的线名称。
type ProviderDiscoveryForcedValueFieldSchema struct {
	When  string `json:"when"`
	Value string `json:"value"`
}

type ProviderDiscoveryConditionFieldSchema struct {
	Parameter string `json:"parameter"`
	Operator  string `json:"operator"`
	Value     string `json:"value"`
}

type ProviderDiscoveryNoticeFieldSchema struct {
	When       string `json:"when"`
	MessageKey string `json:"message_key"`
	Tone       string `json:"tone"`
}

type ProviderDiscoveryInputFieldSchema struct {
	SameSession       string `json:"same_session,omitempty"`
	TaskSourceBinding string `json:"task_source_binding,omitempty"`
	ImageInput        string `json:"image_input,omitempty"`
	UploadedModel     string `json:"uploaded_model,omitempty"`
	TaskSourceKind    string `json:"task_source_kind,omitempty"`
	TaskOfferings     string `json:"task_offerings,omitempty"`
	TaskCapabilities  string `json:"task_capabilities,omitempty"`
	SameProvider      string `json:"same_provider,omitempty"`
	Name              string `json:"name"`
	Label             string `json:"label"`
	Type              string `json:"type"`
	MediaTypes        string `json:"media_types"`
	Extensions        string `json:"extensions"`
	MaxBytes          string `json:"max_bytes"`
	MinItems          string `json:"min_items"`
	MaxItems          string `json:"max_items"`
}

type ProviderDiscoveryConstraintFieldSchema struct {
	PromptMaxLength         string `json:"prompt_max_length"`
	NegativePromptMaxLength string `json:"negative_prompt_max_length"`
	ReferenceImageMin       string `json:"reference_image_min"`
	ReferenceImageMax       string `json:"reference_image_max"`
	ReferenceImageFormats   string `json:"reference_image_formats"`
	ReferenceImageMaxSize   string `json:"reference_image_max_size"`
	PolycountMin            string `json:"polycount_min"`
	PolycountMax            string `json:"polycount_max"`
	OutputSizes             string `json:"output_sizes"`
}

// TaskHistorySchema 拥有任务历史兼容接口的查询、响应字段和控制值。
// Transport 与浏览器只实现分页和投影算法，不拥有公开线协议名称。
type TaskHistorySchema struct {
	API           TaskHistoryAPISchema     `json:"api"`
	Assets        TaskHistoryAssetSchema   `json:"assets"`
	Values        TaskHistoryValueSchema   `json:"values"`
	Labels        TaskHistoryLabelSchema   `json:"labels"`
	HiddenFields  map[string][]string      `json:"hidden_fields"`
	AssetRecovery *TaskAssetRecoverySchema `json:"asset_recovery,omitempty"`
}

// TaskAssetRecoverySchema is optional so historical Product Schema stays readable.
// All recovery UI copy is public Schema; it does not grant recovery eligibility.
type TaskAssetRecoverySchema struct {
	Action             string `json:"action"`
	EligibilityLoading string `json:"eligibility_loading"`
	EligibilityFailed  string `json:"eligibility_failed"`
	Preparing          string `json:"preparing"`
	PrepareFailed      string `json:"prepare_failed"`
	AwaitingApproval   string `json:"awaiting_approval"`
	Approve            string `json:"approve"`
	Deny               string `json:"deny"`
	Submitting         string `json:"submitting"`
	SubmitFailed       string `json:"submit_failed"`
	Submitted          string `json:"submitted"`
	OpenRecoveryTask   string `json:"open_recovery_task"`
	OpenSourceTask     string `json:"open_source_task"`
	SourceLabel        string `json:"source_label"`
	Description        string `json:"description"`
}

// TaskHistoryLabelSchema 声明任务详情展示层的公开标签：
// models 是仅用于展示的历史模型名（不激活任何 Offering），
// parameters 按 capability 作用域声明任务参数字段的展示标签。
type TaskHistoryLabelSchema struct {
	Models     map[string]string            `json:"models"`
	Parameters map[string]map[string]string `json:"parameters"`
}

type TaskHistoryAssetSchema struct {
	PreviewRoles   []string                         `json:"preview_roles"`
	Attachments    TaskAttachmentPresentationSchema `json:"attachments"`
	PrintReport    PrintReportPresentationSchema    `json:"print_report"`
	RigCheckReport RigCheckReportPresentationSchema `json:"rig_check_report"`
}

type TaskAttachmentPresentationSchema struct {
	Title        string            `json:"title"`
	RoleLabels   map[string]string `json:"role_labels"`
	FallbackRole string            `json:"fallback_role"`
	Format       string            `json:"format"`
	MediaType    string            `json:"media_type"`
	Size         string            `json:"size"`
	UnknownSize  string            `json:"unknown_size"`
	Download     string            `json:"download"`
	NoPreview    string            `json:"no_preview"`
}

// PrintReportPresentationSchema describes the public normalized report protocol
// and its presentation. Provider wire fields never enter the browser.
type PrintReportPresentationSchema struct {
	MediaType           string            `json:"media_type"`
	Format              string            `json:"format"`
	MaxBytes            int64             `json:"max_bytes"`
	Title               string            `json:"title"`
	Loading             string            `json:"loading"`
	LoadFailed          string            `json:"load_failed"`
	Retry               string            `json:"retry"`
	Unsupported         string            `json:"unsupported"`
	DiagnosticNotice    string            `json:"diagnostic_notice"`
	UnknownValue        string            `json:"unknown_value"`
	NotReported         string            `json:"not_reported"`
	KindLabels          map[string]string `json:"kind_labels"`
	StatusLabels        map[string]string `json:"status_labels"`
	DetailsStatusLabels map[string]string `json:"details_status_labels"`
	FieldLabels         map[string]string `json:"field_labels"`
	ValueLabels         map[string]string `json:"value_labels"`
}

// RigCheckReportPresentationSchema describes only the normalized compatibility report.
// It neither declares a successful rig nor authorizes a follow-up operation.
type RigCheckReportPresentationSchema struct {
	MediaType     string            `json:"media_type"`
	Format        string            `json:"format"`
	MaxBytes      int64             `json:"max_bytes"`
	Title         string            `json:"title"`
	Loading       string            `json:"loading"`
	LoadFailed    string            `json:"load_failed"`
	Retry         string            `json:"retry"`
	Unsupported   string            `json:"unsupported"`
	Limitation    string            `json:"limitation"`
	FieldLabels   map[string]string `json:"field_labels"`
	BooleanLabels map[string]string `json:"boolean_labels"`
	SpeciesLabels map[string]string `json:"species_labels"`
}

type TaskHistoryAPISchema struct {
	Query  TaskHistoryQuerySchema `json:"query"`
	Fields TaskHistoryFieldSchema `json:"fields"`
}

type TaskHistoryQuerySchema struct {
	Page         string `json:"page"`
	PageSize     string `json:"page_size"`
	Recent       string `json:"recent"`
	Type         string `json:"type"`
	Search       string `json:"search"`
	Status       string `json:"status"`
	HideFailures string `json:"hide_failures"`
	// Optional (#1401): GET /api/v1/tasks lists the Tasks at work only, with values.enabled.
	Unfinished string `json:"unfinished,omitempty"`
}

type TaskHistoryFieldSchema struct {
	Data         string `json:"data"`
	Total        string `json:"total"`
	Page         string `json:"page"`
	PageSize     string `json:"page_size"`
	ID           string `json:"id"`
	TaskType     string `json:"task_type"`
	Status       string `json:"status"`
	Progress     string `json:"progress"`
	ThumbnailURL string `json:"thumbnail_url"`
	CreatedAt    string `json:"created_at"`
	Prompt       string `json:"prompt"`
}

type TaskHistoryValueSchema struct {
	AllCapability string `json:"all_capability"`
	Enabled       string `json:"enabled"`
}

type TaskStreamSchema struct {
	API          TaskStreamAPISchema          `json:"api"`
	Aliases      []TaskStreamCapabilityAlias  `json:"aliases"`
	Events       TaskStreamEventSchema        `json:"events"`
	Timing       TaskStreamTimingSchema       `json:"timing"`
	Presentation TaskStreamPresentationSchema `json:"presentation"`
}

type TaskStreamAPISchema struct {
	Fields         TaskStreamFieldSchema         `json:"fields"`
	PathParameters TaskStreamPathParameterSchema `json:"path_parameters"`
	Query          TaskStreamQuerySchema         `json:"query"`
}

// TaskStreamQuerySchema 声明 SSE 查询参数名（W6 §6.2 触点 6）：
// completion 参数是声明式 opt-in——值 "post_success" 时终态任务在
// resources_pending 期间续流，资源落地或截止后断流；缺省（不携带或
// 值不匹配）保持旧契约（终态立即断流）。字段名归 Schema，opt-in 值
// "post_success" 是协议常量。
type TaskStreamQuerySchema struct {
	Completion string `json:"completion"`
}

type TaskStreamFieldSchema struct {
	TaskID     string `json:"task_id"`
	Type       string `json:"type"`
	Status     string `json:"status"`
	Progress   string `json:"progress"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
	TaskError  string `json:"task_error"`
	Message    string `json:"message"`
	StatusCode string `json:"status_code"`
	Error      string `json:"error"`
}

type TaskStreamPathParameterSchema struct {
	Type   string `json:"type"`
	TaskID string `json:"task_id"`
}

type TaskStreamCapabilityAlias struct {
	ExternalType string                    `json:"external_type"`
	Capability   schemacontract.Capability `json:"capability"`
}

type TaskStreamEventSchema struct {
	Message string `json:"message"`
	Error   string `json:"error"`
}

type TaskStreamTimingSchema struct {
	PollIntervalMilliseconds int `json:"poll_interval_milliseconds"`
}

type TaskStreamPresentationSchema struct {
	UnsupportedType string `json:"unsupported_type"`
	StreamFailed    string `json:"stream_failed"`
	TaskNotFound    string `json:"task_not_found"`
}

// AdministrationSchema 拥有管理域的 HTTP 线协议、约束、审计语义与 UI 文本。
// 管理服务只负责业务不变量，不拥有公开字段名或可见文本。
type AdministrationSchema struct {
	Navigation     []AdministrationNavigationSchema   `json:"navigation"`
	Users          AdministrationUsersSchema          `json:"users"`
	AuditLogs      AdministrationAuditLogsSchema      `json:"audit_logs"`
	Generations    AdministrationGenerationsSchema    `json:"generations"`
	Usage          AdministrationUsageSchema          `json:"usage"`
	UserAssets     AdministrationUserAssetsSchema     `json:"user_assets"`
	BackfillStatus AdministrationBackfillStatusSchema `json:"backfill_status"`
	AccessKeys     AdministrationAccessKeysSchema     `json:"access_keys"`
}

// AdministrationAccessKeysSchema is the administrator's view of the personal
// access keys (#332): every person's keys with their usage and state, the
// revoke, and the service's overall switch. The view only ever shows a key's
// ID, visible prefix, owner and dates; never the key or its digest.
type AdministrationAccessKeysSchema struct {
	API          AdministrationAccessKeysAPISchema          `json:"api"`
	Permission   string                                     `json:"permission"`
	Limits       AdministrationAccessKeysLimitsSchema       `json:"limits"`
	Audit        AdministrationAccessKeysAuditSchema        `json:"audit"`
	Messages     AdministrationAccessKeysMessageSchema      `json:"messages"`
	Presentation AdministrationAccessKeysPresentationSchema `json:"presentation"`
}

type AdministrationAccessKeysAPISchema struct {
	Fields         AdministrationAccessKeyFieldSchema         `json:"fields"`
	Query          AdministrationAccessKeyQuerySchema         `json:"query"`
	PathParameters AdministrationAccessKeyPathParameterSchema `json:"path_parameters"`
}

type AdministrationAccessKeyFieldSchema struct {
	Data          string `json:"data"`
	Error         string `json:"error"`
	Total         string `json:"total"`
	Page          string `json:"page"`
	PageSize      string `json:"page_size"`
	ID            string `json:"id"`
	OwnerID       string `json:"owner_id"`
	OwnerUsername string `json:"owner_username"`
	OwnerName     string `json:"owner_name"`
	Name          string `json:"name"`
	Prefix        string `json:"prefix"`
	Scopes        string `json:"scopes"`
	CreatedAt     string `json:"created_at"`
	LastUsedAt    string `json:"last_used_at"`
	RequestCount  string `json:"request_count"`
	ExpiresAt     string `json:"expires_at"`
	RevokedAt     string `json:"revoked_at"`
	Active        string `json:"active"`
	Enabled       string `json:"enabled"`
}

type AdministrationAccessKeyQuerySchema struct {
	Page     string `json:"page"`
	PageSize string `json:"page_size"`
	Search   string `json:"search"`
	OwnerID  string `json:"owner_id"`
}

type AdministrationAccessKeyPathParameterSchema struct {
	KeyID string `json:"key_id"`
}

type AdministrationAccessKeysLimitsSchema struct {
	DefaultPageSize int `json:"default_page_size"`
	MaxPageSize     int `json:"max_page_size"`
	SearchMaxLength int `json:"search_max_length"`
}

type AdministrationAccessKeysAuditSchema struct {
	ReadAction    string `json:"read_action"`
	RevokeAction  string `json:"revoke_action"`
	EnableAction  string `json:"enable_action"`
	DisableAction string `json:"disable_action"`
	ResourceType  string `json:"resource_type"`
}

type AdministrationAccessKeysMessageSchema struct {
	InvalidRequest string `json:"invalid_request"`
	KeyNotFound    string `json:"key_not_found"`
	InternalError  string `json:"internal_error"`
}

type AdministrationAccessKeysPresentationSchema struct {
	DateLocale       string            `json:"date_locale"`
	EmptyPlaceholder string            `json:"empty_placeholder"`
	LoadingRows      int               `json:"loading_rows"`
	DateTimeOptions  map[string]string `json:"date_time_options"`
	Text             map[string]string `json:"text"`
}

type AdministrationNavigationSchema struct {
	Key   string `json:"key"`
	Href  string `json:"href"`
	Label string `json:"label"`
	Icon  string `json:"icon"`
	Match string `json:"match"`
}

type AdministrationBackfillStatusSchema struct {
	API               AdministrationBackfillStatusAPISchema        `json:"api"`
	Permission        string                                       `json:"permission"`
	Audit             AdministrationTriggerAuditSchema             `json:"audit"`
	Statuses          AdministrationBackfillStatusStateSchema      `json:"statuses"`
	SyncProviderIDs   []string                                     `json:"sync_provider_ids"`
	CacheResultFields AdministrationBackfillCacheResultFieldSchema `json:"cache_result_fields"`
	Messages          AdministrationBackfillStatusMessageSchema    `json:"messages"`
}

type AdministrationBackfillStatusAPISchema struct {
	Fields AdministrationBackfillStatusFieldSchema `json:"fields"`
}

type AdministrationBackfillStatusFieldSchema struct {
	Error      string `json:"error"`
	Message    string `json:"message"`
	Fixed      string `json:"fixed"`
	Total      string `json:"total"`
	SyncFixed  string `json:"sync_fixed"`
	AsyncFixed string `json:"async_fixed"`
	Unchanged  string `json:"unchanged"`
}

type AdministrationBackfillStatusStateSchema struct {
	Pending   string `json:"pending"`
	Succeeded string `json:"succeeded"`
}

type AdministrationBackfillCacheResultFieldSchema struct {
	ModelURLs    string `json:"model_urls"`
	ThumbnailURL string `json:"thumbnail_url"`
	ImageURLs    string `json:"image_urls"`
	TextureURLs  string `json:"texture_urls"`
	BaseColor    string `json:"base_color"`
	VideoURL     string `json:"video_url"`
}

type AdministrationBackfillStatusMessageSchema struct {
	NoPending     string `json:"no_pending"`
	Complete      string `json:"complete"`
	InternalError string `json:"internal_error"`
}

type AdministrationUsersSchema struct {
	API          AdministrationUsersAPISchema          `json:"api"`
	Permission   string                                `json:"permission"`
	Guards       AdministrationUsersGuardsSchema       `json:"guards"`
	Limits       AdministrationUsersLimitsSchema       `json:"limits"`
	Defaults     AdministrationUsersDefaultsSchema     `json:"defaults"`
	Audit        AdministrationUsersAuditSchema        `json:"audit"`
	Messages     AdministrationUsersMessageSchema      `json:"messages"`
	Presentation AdministrationUsersPresentationSchema `json:"presentation"`
}

// AdministrationUsersGuardsSchema 声明管理员数量的不变量。
// 没有它，一次误操作（降权或停用最后一个管理员）就会让系统永久失去管理入口，
// 只能改库恢复。
type AdministrationUsersGuardsSchema struct {
	MinimumActiveAdministrators int `json:"minimum_active_administrators"`
}

type AdministrationUsersAPISchema struct {
	Fields         AdministrationUserFieldSchema         `json:"fields"`
	PathParameters AdministrationUserPathParameterSchema `json:"path_parameters"`
	Identity       AdministrationUserIdentitySchema      `json:"identity"`
}

// AdministrationUserIdentitySchema 声明登录身份对管理写入的约束：
// 会话签发要求 email 非空（见 authentication.validUser），因此建号与改号
// 必须按同一契约校验，否则账号会被创建成无法登录的"死号"。
type AdministrationUserIdentitySchema struct {
	EmailRequired      bool `json:"email_required"`
	EmailMustContainAt bool `json:"email_must_contain_at"`
}

type AdministrationUserFieldSchema struct {
	Data      string `json:"data"`
	Success   string `json:"success"`
	Error     string `json:"error"`
	ID        string `json:"id"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	Nickname  string `json:"nickname"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	IsAdmin   string `json:"is_admin"`
	IsActive  string `json:"is_active"`
	CreatedAt string `json:"created_at"`
	LastLogin string `json:"last_login"`
	OpenID    string `json:"open_id"`
	// ProjectGroupKey 是用户「项目组」KEY 的 wire 字段（#599）；只出现在管理端
	// 用户接口，账户自助端点不带它。
	ProjectGroupKey string `json:"project_group_key"`
}

type AdministrationUserPathParameterSchema struct {
	UserID string `json:"user_id"`
}

type AdministrationUsersLimitsSchema struct {
	UsernameMinimumCharacters int `json:"username_minimum_characters"`
	PasswordMinimumCharacters int `json:"password_minimum_characters"`
	// ProjectGroupKeyPattern 是项目组 KEY 的格式（Go RE2 正则，#599）。服务端
	// trim 后按它严格校验、不改大小写；空值表示未分组，不经过它。
	ProjectGroupKeyPattern string `json:"project_group_key_pattern"`
}

type AdministrationUsersDefaultsSchema struct {
	IDPrefix string `json:"id_prefix"`
	Active   bool   `json:"active"`
}

// AdministrationReadAuditSchema 声明管理读路径的审计动作。
// 管理读此前完全不写审计，"管理员看了什么"不可追溯；动作名由 Schema 提供，
// 代码只消费，不在 handler 里硬编码第二个真源。
type AdministrationReadAuditSchema struct {
	ReadAction   string `json:"read_action"`
	ResourceType string `json:"resource_type"`
}

// AdministrationTriggerAuditSchema 声明管理写/触发类动作（如补数回填）。
// 它不是读路径，语义上与读审计分开，避免把状态变更记成"读"。
type AdministrationTriggerAuditSchema struct {
	TriggerAction string `json:"trigger_action"`
	ResourceType  string `json:"resource_type"`
}

type AdministrationUsersAuditSchema struct {
	ReadAction       string                                    `json:"read_action"`
	CreateAction     string                                    `json:"create_action"`
	UpdateAction     string                                    `json:"update_action"`
	DeactivateAction string                                    `json:"deactivate_action"`
	DeleteAction     string                                    `json:"delete_action"`
	ResourceType     string                                    `json:"resource_type"`
	DetailFields     AdministrationUsersAuditDetailFieldSchema `json:"detail_fields"`
}

type AdministrationUsersAuditDetailFieldSchema struct {
	Username string `json:"username"`
	IsAdmin  string `json:"is_admin"`
	IsActive string `json:"is_active"`
	// ProjectGroupKey/PreviousProjectGroupKey 记录项目组变更后与变更前的值
	// （#599）；建号只记新值。
	ProjectGroupKey         string `json:"project_group_key"`
	PreviousProjectGroupKey string `json:"previous_project_group_key"`
}

type AdministrationUsersMessageSchema struct {
	UserNotFound      string `json:"user_not_found"`
	SelfDeactivate    string `json:"self_deactivate"`
	SelfDelete        string `json:"self_delete"`
	DuplicateUsername string `json:"duplicate_username"`
	InvalidUsername   string `json:"invalid_username"`
	InvalidPassword   string `json:"invalid_password"`
	InvalidEmail      string `json:"invalid_email"`
	LastAdministrator string `json:"last_administrator"`
	InvalidRequest    string `json:"invalid_request"`
	InternalError     string `json:"internal_error"`
	// InvalidProjectGroup 是项目组 KEY 格式非法时的 400 文案（#599）。
	InvalidProjectGroup string `json:"invalid_project_group"`
}

type AdministrationUsersPresentationSchema struct {
	DateLocale       string            `json:"date_locale"`
	LoadingRows      int               `json:"loading_rows"`
	DateTimeOptions  map[string]string `json:"date_time_options"`
	EmptyPlaceholder string            `json:"empty_placeholder"`
	Text             map[string]string `json:"text"`
}

type AdministrationAuditLogsSchema struct {
	API            AdministrationAuditLogsAPISchema          `json:"api"`
	Permission     string                                    `json:"permission"`
	Audit          AdministrationReadAuditSchema             `json:"audit"`
	Defaults       AdministrationAuditLogsDefaultsSchema     `json:"defaults"`
	RequestHeaders AdministrationAuditRequestHeadersSchema   `json:"request_headers"`
	WritePolicy    AdministrationAuditWritePolicySchema      `json:"write_policy"`
	Limits         AdministrationAuditLogsLimitsSchema       `json:"limits"`
	Messages       AdministrationAuditLogsMessageSchema      `json:"messages"`
	Presentation   AdministrationAuditLogsPresentationSchema `json:"presentation"`
}

type AdministrationAuditLogsDefaultsSchema struct {
	IDPrefix string `json:"id_prefix"`
}

type AdministrationAuditRequestHeadersSchema struct {
	ForwardedFor string `json:"forwarded_for"`
	RealIP       string `json:"real_ip"`
	UserAgent    string `json:"user_agent"`
}

type AdministrationAuditWritePolicySchema struct {
	MaximumAttempts        int `json:"maximum_attempts"`
	RetryDelayMilliseconds int `json:"retry_delay_milliseconds"`
}

type AdministrationAuditLogsAPISchema struct {
	Fields AdministrationAuditLogFieldSchema      `json:"fields"`
	Query  AdministrationAuditLogQueryFieldSchema `json:"query"`
}

type AdministrationAuditLogFieldSchema struct {
	Data         string `json:"data"`
	Error        string `json:"error"`
	Total        string `json:"total"`
	Page         string `json:"page"`
	PageSize     string `json:"page_size"`
	ID           string `json:"id"`
	Action       string `json:"action"`
	UserID       string `json:"user_id"`
	UserName     string `json:"user_name"`
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
	Detail       string `json:"detail"`
	IPAddress    string `json:"ip_address"`
	UserAgent    string `json:"user_agent"`
	CreatedAt    string `json:"created_at"`
}

type AdministrationAuditLogQueryFieldSchema struct {
	Page     string `json:"page"`
	PageSize string `json:"page_size"`
	UserID   string `json:"user_id"`
	Action   string `json:"action"`
	From     string `json:"from"`
	To       string `json:"to"`
}

type AdministrationAuditLogsLimitsSchema struct {
	DefaultPage     int `json:"default_page"`
	DefaultPageSize int `json:"default_page_size"`
	MaximumPageSize int `json:"maximum_page_size"`
}

type AdministrationAuditLogsMessageSchema struct {
	InternalError string `json:"internal_error"`
}

type AdministrationAuditLogsPresentationSchema struct {
	DefaultRecentDays           int               `json:"default_recent_days"`
	LoadingRows                 int               `json:"loading_rows"`
	UserIDPreviewCharacters     int               `json:"user_id_preview_characters"`
	ResourceIDPreviewCharacters int               `json:"resource_id_preview_characters"`
	PreviewSuffix               string            `json:"preview_suffix"`
	EmptyPlaceholder            string            `json:"empty_placeholder"`
	DateLocale                  string            `json:"date_locale"`
	DateTimeOptions             map[string]string `json:"date_time_options"`
	ActionBadgeClasses          map[string]string `json:"action_badge_classes"`
	ActionPrefixBadgeClasses    map[string]string `json:"action_prefix_badge_classes"`
	DefaultBadgeClass           string            `json:"default_badge_class"`
	Text                        map[string]string `json:"text"`
}

type AdministrationGenerationsSchema struct {
	API          AdministrationGenerationsAPISchema          `json:"api"`
	Permission   string                                      `json:"permission"`
	Limits       AdministrationGenerationsLimitsSchema       `json:"limits"`
	Assets       AdministrationGenerationAssetSchema         `json:"assets"`
	Audit        AdministrationGenerationsAuditSchema        `json:"audit"`
	Messages     AdministrationGenerationsMessageSchema      `json:"messages"`
	Presentation AdministrationGenerationsPresentationSchema `json:"presentation"`
}

type AdministrationGenerationsAPISchema struct {
	Fields         AdministrationGenerationFieldSchema         `json:"fields"`
	Query          AdministrationGenerationQueryFieldSchema    `json:"query"`
	PathParameters AdministrationGenerationPathParameterSchema `json:"path_parameters"`
}

type AdministrationGenerationFieldSchema struct {
	Data             string `json:"data"`
	Error            string `json:"error"`
	Total            string `json:"total"`
	Page             string `json:"page"`
	PageSize         string `json:"page_size"`
	ID               string `json:"id"`
	UserID           string `json:"user_id"`
	UserName         string `json:"user_name"`
	UserEmail        string `json:"user_email"`
	TaskType         string `json:"task_type"`
	TaskID           string `json:"task_id"`
	EstimatedCredits string `json:"estimated_credits"`
	TaskStatus       string `json:"task_status"`
	Params           string `json:"params"`
	ResultURLs       string `json:"result_urls"`
	ThumbnailURL     string `json:"thumbnail_url"`
	CreatedAt        string `json:"created_at"`
	FinishedAt       string `json:"finished_at"`
	Ledger           string `json:"ledger"`
	TaskCache        string `json:"task_cache"`
	// InputDerivations is optional: when empty the detail omits re-encoded
	// input images (#276).
	InputDerivations string `json:"input_derivations,omitempty"`
	Status           string `json:"status"`
	ProviderID       string `json:"provider_id"`
	CacheData        string `json:"cache_data"`
	CachedAt         string `json:"cached_at"`
	UpdatedAt        string `json:"updated_at"`
	Redirect         string `json:"redirect"`
}

type AdministrationGenerationQueryFieldSchema struct {
	Page     string `json:"page"`
	PageSize string `json:"page_size"`
	UserID   string `json:"user_id"`
	TaskType string `json:"task_type"`
	Status   string `json:"status"`
	From     string `json:"from"`
	To       string `json:"to"`
}

type AdministrationGenerationPathParameterSchema struct {
	TaskID string `json:"task_id"`
}

type AdministrationGenerationsLimitsSchema struct {
	DefaultPage       int `json:"default_page"`
	DefaultPageSize   int `json:"default_page_size"`
	MaximumPageSize   int `json:"maximum_page_size"`
	DefaultRecentDays int `json:"default_recent_days"`
}

type AdministrationGenerationAssetSchema struct {
	ThumbnailRole                     string            `json:"thumbnail_role"`
	DownloadFilenameTemplate          string            `json:"download_filename_template"`
	AssetFilenameTemplate             string            `json:"asset_filename_template"`
	VariantSeparator                  string            `json:"variant_separator"`
	DuplicateSeparator                string            `json:"duplicate_separator"`
	OrdinalBase                       int               `json:"ordinal_base"`
	ArchiveMediaType                  string            `json:"archive_media_type"`
	DefaultMediaType                  string            `json:"default_media_type"`
	UnknownExtension                  string            `json:"unknown_extension"`
	MaximumPackageBytes               int64             `json:"maximum_package_bytes"`
	MediaTypeExtensions               map[string]string `json:"media_type_extensions"`
	DownloadExcludedRoles             []string          `json:"download_excluded_roles"`
	LegacyCacheRootSetting            string            `json:"legacy_cache_root_setting"`
	LegacyCachePrefixCharacters       int               `json:"legacy_cache_prefix_characters"`
	LegacyCacheMetadataSuffix         string            `json:"legacy_cache_metadata_suffix"`
	LegacyCacheContentTypeField       string            `json:"legacy_cache_content_type_field"`
	RemoteDownloadTimeoutMilliseconds int               `json:"remote_download_timeout_milliseconds"`
	MaximumRemoteRedirects            int               `json:"maximum_remote_redirects"`
	RemoteThumbnailURLQuery           string            `json:"remote_thumbnail_url_query"`
	RemoteThumbnailTaskIDQuery        string            `json:"remote_thumbnail_task_id_query"`
	PreviewImageExtensions            []string          `json:"preview_image_extensions"`
}

type AdministrationGenerationsAuditSchema struct {
	ReadAction     string `json:"read_action"`
	DownloadAction string `json:"download_action"`
	ResourceType   string `json:"resource_type"`
}

type AdministrationGenerationsMessageSchema struct {
	TaskNotFound            string `json:"task_not_found"`
	CacheNotFound           string `json:"cache_not_found"`
	NoDownloadableAssets    string `json:"no_downloadable_assets"`
	AllDownloadsFailed      string `json:"all_downloads_failed"`
	InvalidRequest          string `json:"invalid_request"`
	InternalError           string `json:"internal_error"`
	DownloadFailed          string `json:"download_failed"`
	UnknownDownloadResponse string `json:"unknown_download_response"`
}

type AdministrationGenerationsPresentationSchema struct {
	LoadingRows             int               `json:"loading_rows"`
	UserIDPreviewCharacters int               `json:"user_id_preview_characters"`
	TaskIDPreviewCharacters int               `json:"task_id_preview_characters"`
	PreviewSuffix           string            `json:"preview_suffix"`
	EmptyPlaceholder        string            `json:"empty_placeholder"`
	DateLocale              string            `json:"date_locale"`
	DateTimeOptions         map[string]string `json:"date_time_options"`
	Text                    map[string]string `json:"text"`
}

type AdministrationUsageSchema struct {
	API          AdministrationUsageAPISchema          `json:"api"`
	Permission   string                                `json:"permission"`
	Audit        AdministrationReadAuditSchema         `json:"audit"`
	Defaults     AdministrationUsageDefaultsSchema     `json:"defaults"`
	Validation   AdministrationUsageValidationSchema   `json:"validation"`
	Balance      AdministrationUsageBalanceSchema      `json:"balance"`
	Messages     AdministrationUsageMessageSchema      `json:"messages"`
	Presentation AdministrationUsagePresentationSchema `json:"presentation"`
}

type AdministrationUsageBalanceSchema struct {
	AccountID           string `json:"account_id"`
	HistoryDays         int    `json:"history_days"`
	SnapshotIDPrefix    string `json:"snapshot_id_prefix"`
	SnapshotWritePolicy string `json:"snapshot_write_policy"`
}

type AdministrationUsageAPISchema struct {
	Fields        AdministrationUsageFieldSchema        `json:"fields"`
	Query         AdministrationUsageQuerySchema        `json:"query"`
	BalanceFields AdministrationUsageBalanceFieldSchema `json:"balance_fields"`
}

type AdministrationUsageBalanceFieldSchema struct {
	CurrentBalance string `json:"current_balance"`
	History        string `json:"history"`
	Balance        string `json:"balance"`
	CapturedAt     string `json:"captured_at"`
}

type AdministrationUsageFieldSchema struct {
	Data             string `json:"data"`
	Error            string `json:"error"`
	UserID           string `json:"user_id"`
	UserName         string `json:"user_name"`
	UserEmail        string `json:"user_email"`
	TotalTasks       string `json:"total_tasks"`
	SucceededTasks   string `json:"succeeded_tasks"`
	FailedTasks      string `json:"failed_tasks"`
	EstimatedCredits string `json:"estimated_credits"`
	LastActiveAt     string `json:"last_active_at"`
	ByType           string `json:"by_type"`
	// Total holds the estimate of every listed user together (#327).
	Total string `json:"total"`
	// ProjectGroupKey is the user's current project group on a user row and the
	// group of a by_group row (#599); null when ungrouped. Only the
	// administration usage endpoint states it, never the account endpoint.
	ProjectGroupKey string `json:"project_group_key"`
	// ByGroup lists the spending per project group (#599). Each row carries the
	// task counts (TotalTasks, SucceededTasks, FailedTasks) and Amounts.
	ByGroup string `json:"by_group"`
	// Amounts lists a group's amount per unit; each item has Unit, UnitLabel,
	// Amount and ShareBasisPoints (null when the unit's total is 0).
	Amounts          string `json:"amounts"`
	Unit             string `json:"unit"`
	UnitLabel        string `json:"unit_label"`
	Amount           string `json:"amount"`
	ShareBasisPoints string `json:"share_basis_points"`
}

type AdministrationUsageQuerySchema struct {
	Days      string `json:"days"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

type AdministrationUsageDefaultsSchema struct {
	Days            int `json:"days"`
	CustomRangeDays int `json:"custom_range_days"`
}

type AdministrationUsageValidationSchema struct {
	MaximumDays int    `json:"maximum_days"`
	DatePattern string `json:"date_pattern"`
	DateLayout  string `json:"date_layout"`
	Timezone    string `json:"timezone"`
}

type AdministrationUsageMessageSchema struct {
	InvalidRange  string `json:"invalid_range"`
	InternalError string `json:"internal_error"`
}

type AdministrationUsageRangeSchema struct {
	Days  int    `json:"days"`
	Label string `json:"label"`
}

type AdministrationUsagePresentationSchema struct {
	QuickRanges         []AdministrationUsageRangeSchema `json:"quick_ranges"`
	LoadingRows         int                              `json:"loading_rows"`
	EmptyPlaceholder    string                           `json:"empty_placeholder"`
	ApproximationPrefix string                           `json:"approximation_prefix"`
	RangeSeparator      string                           `json:"range_separator"`
	DateSeparator       string                           `json:"date_separator"`
	DateLocale          string                           `json:"date_locale"`
	DateTimeOptions     map[string]string                `json:"date_time_options"`
	Text                map[string]string                `json:"text"`
}

type AdministrationUserAssetsSchema struct {
	API          AdministrationUserAssetsAPISchema          `json:"api"`
	Permission   string                                     `json:"permission"`
	Audit        AdministrationReadAuditSchema              `json:"audit"`
	Limits       AdministrationUserAssetsLimitsSchema       `json:"limits"`
	Filters      AdministrationUserAssetsFiltersSchema      `json:"filters"`
	Messages     AdministrationUserAssetsMessageSchema      `json:"messages"`
	Presentation AdministrationUserAssetsPresentationSchema `json:"presentation"`
}

type AdministrationUserAssetsAPISchema struct {
	EnvelopeFields   AdministrationUserAssetsEnvelopeFieldSchema   `json:"envelope_fields"`
	PageFields       AdministrationUserAssetsPageFieldSchema       `json:"page_fields"`
	UserFields       AdministrationUserAssetsUserFieldSchema       `json:"user_fields"`
	SummaryFields    AdministrationUserAssetsSummaryFieldSchema    `json:"summary_fields"`
	UploadFields     AdministrationUserAssetsUploadFieldSchema     `json:"upload_fields"`
	GenerationFields AdministrationUserAssetsGenerationFieldSchema `json:"generation_fields"`
	DownloadFields   AdministrationUserAssetsDownloadFieldSchema   `json:"download_fields"`
	Query            AdministrationUserAssetsQuerySchema           `json:"query"`
	PathParameters   AdministrationUserAssetsPathParameterSchema   `json:"path_parameters"`
}

type AdministrationUserAssetsEnvelopeFieldSchema struct {
	Error       string `json:"error"`
	User        string `json:"user"`
	Summary     string `json:"summary"`
	Uploads     string `json:"uploads"`
	Generations string `json:"generations"`
	Downloads   string `json:"downloads"`
}

type AdministrationUserAssetsPageFieldSchema struct {
	Data     string `json:"data"`
	Total    string `json:"total"`
	Page     string `json:"page"`
	PageSize string `json:"page_size"`
}

type AdministrationUserAssetsUserFieldSchema struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Nickname  string `json:"nickname"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	IsAdmin   string `json:"is_admin"`
	IsActive  string `json:"is_active"`
	CreatedAt string `json:"created_at"`
	LastLogin string `json:"last_login"`
}

type AdministrationUserAssetsSummaryFieldSchema struct {
	TotalUploads      string `json:"total_uploads"`
	TotalGenerations  string `json:"total_generations"`
	TotalDownloads    string `json:"total_downloads"`
	TotalStorageBytes string `json:"total_storage_bytes"`
}

type AdministrationUserAssetsUploadFieldSchema struct {
	ID               string `json:"id"`
	AssetType        string `json:"asset_type"`
	OriginalFilename string `json:"original_filename"`
	StoredFilename   string `json:"stored_filename"`
	MimeType         string `json:"mime_type"`
	FileSize         string `json:"file_size"`
	StoragePath      string `json:"storage_path"`
	CreatedAt        string `json:"created_at"`
}

type AdministrationUserAssetsGenerationFieldSchema struct {
	ID               string `json:"id"`
	TaskType         string `json:"task_type"`
	TaskID           string `json:"task_id"`
	TaskStatus       string `json:"task_status"`
	ResultURLs       string `json:"result_urls"`
	Params           string `json:"params"`
	EstimatedCredits string `json:"estimated_credits"`
	ThumbnailURL     string `json:"thumbnail_url"`
	CreatedAt        string `json:"created_at"`
	FinishedAt       string `json:"finished_at"`
}

type AdministrationUserAssetsDownloadFieldSchema struct {
	ID           string `json:"id"`
	Action       string `json:"action"`
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
	Detail       string `json:"detail"`
	CreatedAt    string `json:"created_at"`
}

type AdministrationUserAssetsQuerySchema struct {
	PageSize        string `json:"page_size"`
	UploadsPage     string `json:"uploads_page"`
	GenerationsPage string `json:"generations_page"`
	DownloadsPage   string `json:"downloads_page"`
	From            string `json:"from"`
	To              string `json:"to"`
}

type AdministrationUserAssetsPathParameterSchema struct {
	UserID string `json:"user_id"`
}

type AdministrationUserAssetsLimitsSchema struct {
	DefaultPage       int `json:"default_page"`
	DefaultPageSize   int `json:"default_page_size"`
	MaximumPageSize   int `json:"maximum_page_size"`
	FrontendPageSize  int `json:"frontend_page_size"`
	DefaultRecentDays int `json:"default_recent_days"`
}

type AdministrationUserAssetsFiltersSchema struct {
	DownloadActions            []AdministrationUserAssetsDownloadActionSchema `json:"download_actions"`
	ImageAssetType             string                                         `json:"image_asset_type"`
	ModelAssetType             string                                         `json:"model_asset_type"`
	ImageMediaTypePrefix       string                                         `json:"image_media_type_prefix"`
	GeneratedImageResourceType string                                         `json:"generated_image_resource_type"`
}

type AdministrationUserAssetsDownloadActionSchema struct {
	Action    string `json:"action"`
	Label     string `json:"label"`
	TextClass string `json:"text_class"`
	DotClass  string `json:"dot_class"`
}

type AdministrationUserAssetsMessageSchema struct {
	UserNotFound  string `json:"user_not_found"`
	InternalError string `json:"internal_error"`
}

type AdministrationUserAssetsPresentationSchema struct {
	LoadingRows                 int               `json:"loading_rows"`
	FilenamePreviewCharacters   int               `json:"filename_preview_characters"`
	TaskIDPreviewCharacters     int               `json:"task_id_preview_characters"`
	ResourceIDPreviewCharacters int               `json:"resource_id_preview_characters"`
	PreviewSuffix               string            `json:"preview_suffix"`
	EmptyPlaceholder            string            `json:"empty_placeholder"`
	DateLocale                  string            `json:"date_locale"`
	DateTimeOptions             map[string]string `json:"date_time_options"`
	BytesPerUnit                int               `json:"bytes_per_unit"`
	SizeDecimalPlaces           int               `json:"size_decimal_places"`
	SizeUnits                   []string          `json:"size_units"`
	AssetTypeLabels             map[string]string `json:"asset_type_labels"`
	Text                        map[string]string `json:"text"`
}

// PublicApplicationSchema 是可以交给浏览器消费的 Product Schema 投影。
// 服务端环境变量接线和敏感设置元数据只保留在 ApplicationSchema。
type PublicApplicationSchema struct {
	AgentConfiguration PublicAgentConfigurationSchema `json:"agent_configuration"`
	LLMSettings        *PublicLLMSettingsSchema       `json:"llm_settings,omitempty"`
	Revision           string                         `json:"revision"`
	Runtime            PublicRuntimeSchema            `json:"runtime"`
	Content            ContentSchema                  `json:"content"`
	Chat               PublicChatSchema               `json:"chat"`
	Canvas             PublicCanvasSchema             `json:"canvas"`
	TaskHistory        TaskHistorySchema              `json:"task_history"`
	TaskStream         PublicTaskStreamSchema         `json:"task_stream"`
	Administration     PublicAdministrationSchema     `json:"administration"`
	Capabilities       []CapabilityPresentation       `json:"capabilities"`
	TaskStates         []TaskStatePresentation        `json:"task_states"`
	AuditActions       []ValueLabel                   `json:"audit_actions"`
	// DeliveryFormats lists the formats a finished 3D task is expected to
	// deliver, in presentation order, so the workspace can always show every
	// one of them. It carries only id and label; the conversion routes and
	// source rules stay server-side and reach the browser as the coverage
	// projection of one task.
	DeliveryFormats []PublicDeliveryFormat     `json:"delivery_formats"`
	Authentication  PublicAuthenticationSchema `json:"authentication"`
	Localization    PublicLocalizationSchema   `json:"localization"`
	// Project is the browser-visible project contract (#240). Omitted when
	// the Catalog predates projects.
	Project *PublicProjectSchema `json:"project,omitempty"`
	// AssetList is the browser-visible project work list (#327): limits, kinds,
	// routes and states by role. Server copy and reserved item blocks stay
	// server-side. Omitted when the Catalog predates it.
	AssetList *PublicAssetListSchema `json:"asset_list,omitempty"`
	// StepPolicy is the browser-visible 3D step mode (#330): modes, defaults
	// and the cap range. Omitted when the Catalog predates it.
	StepPolicy     *PublicStepPolicySchema     `json:"step_policy,omitempty"`
	ProviderStatus *PublicProviderStatusSchema `json:"provider_status,omitempty"`
	// AccessKeys is the browser-visible access key contract (#332): limits,
	// lifetimes and scope labels. Omitted when the Catalog predates it.
	AccessKeys *PublicAccessKeysSchema `json:"access_keys,omitempty"`
}

// PublicDeliveryFormat is the browser-visible part of ModelFormatSchema.
type PublicDeliveryFormat struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type PublicRuntimeSchema struct {
	HTTP          PublicHTTPRuntimeSchema          `json:"http"`
	InputAssets   PublicInputAssetRuntimeSchema    `json:"input_assets"`
	Cache         PublicCacheRuntimeSchema         `json:"cache"`
	AssetDelivery PublicAssetDeliveryRuntimeSchema `json:"asset_delivery"`
	Frontend      FrontendRuntimeSchema            `json:"frontend"`
	// GenerationMessages publishes only the reference-limit pair, so the
	// composer says what the server answers in the same words (#329 note
	// 99647); the other generation messages stay server-side.
	GenerationMessages PublicGenerationMessagesSchema `json:"generation_messages"`
}

// PublicGenerationMessagesSchema is the reference-limit text pair of
// runtime.generation_messages (see schema.ExecutionMessages).
type PublicGenerationMessagesSchema struct {
	ReferenceLimit    string `json:"reference_limit,omitempty"`
	ReferenceLimitOne string `json:"reference_limit_one,omitempty"`
	ReferenceCapacity string `json:"reference_capacity,omitempty"`
	// ReferenceCapacityMultiview: see schema.ExecutionMessages (#86).
	ReferenceCapacityMultiview string `json:"reference_capacity_multiview,omitempty"`
}

// Public DTOs list browser-owned fields explicitly. Adding a server setting to
// ApplicationSchema cannot publish it without a deliberate change here.
type PublicHTTPRuntimeSchema struct {
	Routes                CoreHTTPRoutesSchema        `json:"routes"`
	LegacyRoutes          LegacyHTTPRoutesSchema      `json:"legacy_routes"`
	LegacyProviderBalance LegacyProviderBalanceSchema `json:"legacy_provider_balance"`
}

type PublicInputAssetRuntimeSchema struct {
	ModelProfile     *ModelInputProfile   `json:"model_profile,omitempty"`
	ModelImport      *ModelImportProfile  `json:"model_import,omitempty"`
	UploadFieldName  string               `json:"upload_field_name"`
	UploadMaxBytes   int64                `json:"upload_max_bytes"`
	DefaultAssetType string               `json:"default_asset_type"`
	API              InputAssetAPISchema  `json:"api"`
	TypeRules        []InputAssetTypeRule `json:"type_rules"`
}

type PublicCacheRuntimeSchema struct {
	BytesPerMegabyte int64             `json:"bytes_per_megabyte"`
	Fields           CacheStatusFields `json:"fields"`
}

type PublicAssetDeliveryRuntimeSchema struct {
	Proxy        PublicAssetProxyRuntimeSchema `json:"proxy"`
	AssetPreview struct {
		Query        string `json:"query"`
		RequestValue string `json:"request_value"`
	} `json:"asset_preview"`
}

type PublicAssetProxyRuntimeSchema struct {
	API struct {
		Query AssetProxyQuerySchema `json:"query"`
	} `json:"api"`
	Security struct {
		AllowedSchemes []string `json:"allowed_schemes"`
		AllowedHosts   []string `json:"allowed_hosts,omitempty"`
	} `json:"security"`
	Thumbnail struct {
		RequestValue string `json:"request_value"`
	} `json:"thumbnail"`
}

type PublicChatSchema struct {
	API      PublicChatAPISchema `json:"api"`
	Defaults ChatDefaultsSchema  `json:"defaults"`
	Roles    ChatRolesSchema     `json:"roles"`
	State    ChatStateSchema     `json:"state"`
	Frontend ChatFrontendSchema  `json:"frontend"`
	Context  struct {
		ImageIndexBase                int    `json:"image_index_base"`
		MaximumSessionNotesCharacters int    `json:"maximum_session_notes_characters"`
		CanvasInputSource             string `json:"canvas_input_source"`
		// ReferenceFilename names a composer picture uploaded as an input asset at send time (#292), the
		// same base name the server gives a data URI it uploads as a reference.
		ReferenceFilename string `json:"reference_filename"`
	} `json:"context"`
	Stream PublicChatStreamSchema `json:"stream"`
	Tools  []PublicChatToolSchema `json:"tools"`
	Skills struct {
		Fields     ChatSkillCatalogFields    `json:"fields"`
		Creation   ChatSkillCreationSchema   `json:"creation"`
		Categories []ChatSkillCategorySchema `json:"categories"`
	} `json:"skills"`
	Presentation   ChatPresentationSchema   `json:"presentation"`
	ApprovalPolicy PublicChatApprovalPolicy `json:"approval_policy"`
	AgentScope     PublicChatAgentScope     `json:"agent_scope"`
	Harness        PublicHarnessSchema      `json:"harness"`
	// ContextCompaction is what the composer's context meter needs (#322);
	// the prompts stay on the server.
	ContextCompaction PublicChatContextCompaction `json:"context_compaction"`
	AgentStatus       PublicChatAgentStatus       `json:"agent_status"`
	// ThreeViewLimits is the one three-view value the page needs to queue a
	// refused view (#59); chat.three_view itself stays server-only.
	ThreeViewLimits PublicChatThreeViewLimits `json:"three_view_limits"`
	// ModelReview names the read-only review tools so the conversation can
	// recognise their calls (#103); the limits, prompts, cache and text
	// templates stay server-only.
	ModelReview *PublicChatModelReviewSchema `json:"model_review,omitempty"`
	// SelfCheck publishes the persisted 3D self-check contract (#246): the tool
	// names, the three delivery states and the display limits. Thresholds, the
	// record wire shape and the prompt templates stay server-only.
	SelfCheck *PublicChatSelfCheckSchema `json:"self_check,omitempty"`
	// Model3DUsage publishes the purpose labels and brief field declarations
	// the approval card and brief panel render (#103); recommendations,
	// parameter overrides, reasons, budgets and brief prompt templates stay
	// server-only.
	Model3DUsage *PublicChatModel3DUsageSchema `json:"model3d_usage,omitempty"`
	// Image2DUsage publishes the 2D purpose labels the brief panel and the
	// choice card render (#239); recommendations, parameter overrides,
	// requirements and reasons stay server-only.
	Image2DUsage *PublicChatImage2DUsageSchema `json:"image2d_usage,omitempty"`
	// StyleLock publishes the bounds the browser needs (#154); the prompt and
	// edit-scope templates stay server-only.
	StyleLock PublicChatStyleLockSchema `json:"style_lock"`
	// Preferences publishes the bounds and the declared rejection reason ids
	// the sidebar needs (#241); the framing templates, markers and prompt
	// paragraph stay server-only.
	Preferences *PublicChatPreferencesSchema `json:"preferences,omitempty"`
}

// PublicChatPreferencesSchema is the browser contract of session preferences
// (#241): the entry and text bounds and the reason preset ids. Labels reach the
// browser through the localized UI messages, not through this projection.
type PublicChatPreferencesSchema struct {
	MaximumEntries             int      `json:"maximum_entries"`
	MaximumDirectionCharacters int      `json:"maximum_direction_characters"`
	MaximumReasonCharacters    int      `json:"maximum_reason_characters"`
	ReasonPresets              []string `json:"reason_presets"`
}

// PublicChatStyleLockSchema is the browser contract of the session style lock
// (#154).
type PublicChatStyleLockSchema struct {
	MaximumTextCharacters  int `json:"maximum_text_characters"`
	MaximumReferenceImages int `json:"maximum_reference_images"`
	// Sources is the three-state style source the panel offers (#240):
	// project, session, off. The provider prompt templates stay server-side.
	Sources []string `json:"sources,omitempty"`
}

// PublicChatModelReviewSchema is the browser contract of the read-only model
// review tools (#103).
type PublicChatModelReviewSchema struct {
	Tools ChatModelReviewToolsSchema `json:"tools"`
}

// PublicChatSelfCheckSchema is the browser contract of the persisted 3D
// self-check contract (#246). The browser recognises the tools, renders the
// delivery states by role and shows the limits; the record thresholds, metric
// definitions and prompt templates stay server-only.
type PublicChatSelfCheckSchema struct {
	Tools    ChatSelfCheckToolsSchema    `json:"tools"`
	Statuses []PublicChatSelfCheckStatus `json:"statuses"`
	Limits   PublicChatSelfCheckLimits   `json:"limits"`
	// Checkpoints are the declared plan check ids with their labels (#246):
	// the plan card shows the label, never the internal id.
	Checkpoints []PublicChatSelfCheckCheckpoint `json:"checkpoints"`
}

// PublicChatSelfCheckCheckpoint is one plan checkpoint the browser can label.
type PublicChatSelfCheckCheckpoint struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// PublicChatSelfCheckStatus is one declared delivery state. Role is the only
// semantic the code depends on (unchecked, passed or issues); ID is the wire
// value a conclusion stores.
type PublicChatSelfCheckStatus struct {
	ID    string `json:"id"`
	Role  string `json:"role"`
	Label string `json:"label"`
}

// PublicChatSelfCheckLimits are the display values of the counters.
type PublicChatSelfCheckLimits struct {
	MaxRoundsPerResult      int `json:"max_rounds_per_result"`
	MaxCorrectionsPerResult int `json:"max_corrections_per_result"`
	MaxRendersPerRound      int `json:"max_renders_per_round"`
}

// PublicChatModel3DUsageSchema is the public part of the 3D production
// purposes (#103).
type PublicChatModel3DUsageSchema struct {
	Profiles []PublicChatModel3DUsageProfile `json:"profiles"`
	Brief    PublicChatProductionBriefSchema `json:"brief"`
}

// PublicChatModel3DUsageProfile is one purpose the page can label.
type PublicChatModel3DUsageProfile struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// PublicChatImage2DUsageSchema is the public part of the 2D production
// purposes (#239): only the labels the brief panel and the choice card need.
type PublicChatImage2DUsageSchema struct {
	Profiles []PublicChatImage2DUsageProfile `json:"profiles"`
}

// PublicChatImage2DUsageProfile is one 2D purpose the page can label.
type PublicChatImage2DUsageProfile struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// PublicChatProductionBriefSchema declares the session brief fields the panel
// edits.
type PublicChatProductionBriefSchema struct {
	Fields []ChatProductionBriefField `json:"fields"`
}

// PublicChatThreeViewLimits carries chat.three_view.queue_limit_seconds: how
// long the page resubmits a view refused because admission was full. Zero means
// the deployment declares no three-view group.
type PublicChatThreeViewLimits struct {
	QueueLimitSeconds int `json:"queue_limit_seconds"`
}

// PublicChatAgentStatus tells the browser whether the deployment's Agent can
// answer (chat.agent itself stays server-only); while it cannot, the reason
// is presentation.messages.agent_not_configured.
// Which setting is missing stays in the server log.
type PublicChatAgentStatus struct {
	Available bool `json:"available"`
}

// PublicChatAgentScope is what the browser needs of the Agent scopes: which
// ones exist and which workspace domains each leaves usable. The labels are
// content messages (ui.workspace.agent_scope.*); tool classes and the Agent's
// texts stay on the server.
type PublicChatAgentScope struct {
	DefaultMode string                     `json:"default_mode"`
	Modes       []PublicChatAgentScopeMode `json:"modes"`
}

// PublicChatContextCompaction is the browser's view of
// chat.context_compaction: whether compaction exists and the shares of the
// context window the meter colors and the server compacts at.
type PublicChatContextCompaction struct {
	Enabled            bool    `json:"enabled"`
	AutoThresholdRatio float64 `json:"auto_threshold_ratio"`
	WarningRatio       float64 `json:"warning_ratio"`
	KeepRecentRounds   int     `json:"keep_recent_rounds"`
}

// PublicChatAgentScopeMode is one scope as the browser sees it.
type PublicChatAgentScopeMode struct {
	ID               string   `json:"id"`
	WorkspaceDomains []string `json:"workspace_domains"`
}

type PublicChatAPISchema struct {
	Fields         ChatAPIFields           `json:"fields"`
	ResponseFields ChatAPIResponseFields   `json:"response_fields"`
	Attachment     ChatAttachmentAPIFields `json:"attachment"`
	// SessionGroups is how the browser groups the session list by where a
	// session came from (#332); see ChatAPISchema.SessionGroups.
	SessionGroups []ChatSessionGroupSchema `json:"session_groups,omitempty"`
	Preference    ChatPreferenceAPIFields  `json:"preference,omitempty"`
	StyleLock     ChatStyleLockAPIFields   `json:"style_lock"`
	PromptEnhance struct {
		PromptField               string `json:"prompt_field"`
		CapabilityField           string `json:"capability_field"`
		ModelField                string `json:"model_field"`
		ResultField               string `json:"result_field"`
		PromptResultField         string `json:"prompt_result_field"`
		NegativePromptResultField string `json:"negative_prompt_result_field"`
		ErrorField                string `json:"error_field"`
	} `json:"prompt_enhance"`
}

type PublicChatStreamSchema struct {
	EventFields ChatStreamEventFields `json:"event_fields"`
	EventTypes  ChatStreamEventTypes  `json:"event_types"`
}

type PublicChatToolSchema struct {
	RequireUniqueOffering bool                      `json:"require_unique_offering,omitempty"`
	Name                  string                    `json:"name"`
	PendingCapability     string                    `json:"pending_capability"`
	Capability            schemacontract.Capability `json:"capability"`
	FallbackCapability    schemacontract.Capability `json:"fallback_capability"`
	// WorkspaceDomain is the workspace the tool's result belongs to; the
	// client shows that workspace when a result of the other domain arrives.
	WorkspaceDomain string `json:"workspace_domain"`
	// ArgumentDefaults are the model settings a call makes for itself only
	// (#1315): "generate again" says them in the message instead of pinning them.
	ArgumentDefaults []PublicChatToolArgumentDefaults `json:"argument_defaults,omitempty"`
}

// PublicChatToolArgumentDefaults is a ChatToolArgumentDefaults entry by the
// Offering parameter its argument sets.
type PublicChatToolArgumentDefaults struct {
	Parameter  string                                `json:"parameter"`
	Value      json.RawMessage                       `json:"value"`
	Parameters map[string]map[string]json.RawMessage `json:"parameters"`
}

type PublicCanvasSchema struct {
	API      CanvasAPISchema `json:"api"`
	Defaults struct {
		BGStyle string `json:"bg_style"`
		// CoordinateVersion is sent with every canvas frame save (#246).
		CoordinateVersion int `json:"coordinate_version"`
	} `json:"defaults"`
	Limits       CanvasLimitsSchema       `json:"limits"`
	Frontend     CanvasFrontendSchema     `json:"frontend"`
	Presentation CanvasPresentationSchema `json:"presentation"`
}

type PublicTaskStreamSchema struct {
	Aliases []TaskStreamCapabilityAlias `json:"aliases"`
}

type PublicAdministrationSchema struct {
	Navigation  []AdministrationNavigationSchema      `json:"navigation"`
	Users       PublicAdministrationUsersSchema       `json:"users"`
	AuditLogs   PublicAdministrationAuditLogsSchema   `json:"audit_logs"`
	Generations PublicAdministrationGenerationsSchema `json:"generations"`
	Usage       PublicAdministrationUsageSchema       `json:"usage"`
	UserAssets  PublicAdministrationUserAssetsSchema  `json:"user_assets"`
	AccessKeys  *PublicAdministrationAccessKeysSchema `json:"access_keys,omitempty"`
}

// PublicAdministrationAccessKeysSchema is the browser-visible part of the
// administrator's access key view. The permission and the audit declaration
// stay server-side.
type PublicAdministrationAccessKeysSchema struct {
	API          AdministrationAccessKeysAPISchema          `json:"api"`
	Limits       AdministrationAccessKeysLimitsSchema       `json:"limits"`
	Messages     AdministrationAccessKeysMessageSchema      `json:"messages"`
	Presentation AdministrationAccessKeysPresentationSchema `json:"presentation"`
}

type PublicAdministrationUsersSchema struct {
	API          AdministrationUsersAPISchema          `json:"api"`
	Limits       AdministrationUsersLimitsSchema       `json:"limits"`
	Messages     AdministrationUsersMessageSchema      `json:"messages"`
	Presentation AdministrationUsersPresentationSchema `json:"presentation"`
}

type PublicAdministrationAuditLogsSchema struct {
	API          AdministrationAuditLogsAPISchema          `json:"api"`
	Limits       AdministrationAuditLogsLimitsSchema       `json:"limits"`
	Messages     AdministrationAuditLogsMessageSchema      `json:"messages"`
	Presentation AdministrationAuditLogsPresentationSchema `json:"presentation"`
}

type PublicAdministrationGenerationAssets struct {
	DownloadFilenameTemplate   string   `json:"download_filename_template"`
	RemoteThumbnailURLQuery    string   `json:"remote_thumbnail_url_query"`
	RemoteThumbnailTaskIDQuery string   `json:"remote_thumbnail_task_id_query"`
	PreviewImageExtensions     []string `json:"preview_image_extensions"`
}

type PublicAdministrationGenerationsSchema struct {
	API          AdministrationGenerationsAPISchema          `json:"api"`
	Limits       AdministrationGenerationsLimitsSchema       `json:"limits"`
	Assets       PublicAdministrationGenerationAssets        `json:"assets"`
	Messages     AdministrationGenerationsMessageSchema      `json:"messages"`
	Presentation AdministrationGenerationsPresentationSchema `json:"presentation"`
}

type PublicAdministrationUsageSchema struct {
	API          AdministrationUsageAPISchema          `json:"api"`
	Defaults     AdministrationUsageDefaultsSchema     `json:"defaults"`
	Messages     AdministrationUsageMessageSchema      `json:"messages"`
	Presentation AdministrationUsagePresentationSchema `json:"presentation"`
}

type PublicAdministrationUserAssetsSchema struct {
	API          AdministrationUserAssetsAPISchema          `json:"api"`
	Limits       AdministrationUserAssetsLimitsSchema       `json:"limits"`
	Filters      AdministrationUserAssetsFiltersSchema      `json:"filters"`
	Messages     AdministrationUserAssetsMessageSchema      `json:"messages"`
	Presentation AdministrationUserAssetsPresentationSchema `json:"presentation"`
}

type PublicAuthenticationSchema struct {
	API          PublicAuthenticationAPI `json:"api"`
	PublicPaths  []string                `json:"public_paths"`
	SessionRetry SessionRetrySchema      `json:"session_retry"`
	Messages     AuthenticationTexts     `json:"messages"`
	Login        LoginPresentation       `json:"login"`
}

type PublicAuthenticationAPI struct {
	IDField       string `json:"id_field"`
	UsernameField string `json:"username_field"`
	PasswordField string `json:"password_field"`
	NameField     string `json:"name_field"`
	EmailField    string `json:"email_field"`
	ErrorField    string `json:"error_field"`
	UserField     string `json:"user_field"`
	IsAdminField  string `json:"is_admin_field"`
}

// CanvasSchema 同时拥有画板领域默认值、旧 HTTP 线协议和可见文本。
// 领域服务只实现项目/节点状态算法，不拥有产品字段名、路由或显示文本。
type CanvasSchema struct {
	API          CanvasAPISchema          `json:"api"`
	Defaults     CanvasDefaultsSchema     `json:"defaults"`
	Limits       CanvasLimitsSchema       `json:"limits"`
	Audit        CanvasAuditSchema        `json:"audit"`
	Frontend     CanvasFrontendSchema     `json:"frontend"`
	Presentation CanvasPresentationSchema `json:"presentation"`
}

type CanvasAPISchema struct {
	Fields         CanvasAPIFields         `json:"fields"`
	PathParameters CanvasAPIPathParameters `json:"path_parameters"`
}

type CanvasAPIFields struct {
	ID        string `json:"id"`
	Created   string `json:"created"`
	UserID    string `json:"user_id"`
	Name      string `json:"name"`
	SessionID string `json:"session_id"`
	Viewport  string `json:"viewport"`
	BGStyle   string `json:"bg_style"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Nodes     string `json:"nodes"`
	Count     string `json:"count"`
	NodeCount string `json:"node_count"`
	OK        string `json:"ok"`
	Error     string `json:"error"`
	ProjectID string `json:"project_id"`
	Type      string `json:"type"`
	X         string `json:"x"`
	Y         string `json:"y"`
	Width     string `json:"width"`
	Height    string `json:"height"`
	ZIndex    string `json:"z_index"`
	Data      string `json:"data"`
	Visible   string `json:"visible"`
	Locked    string `json:"locked"`
	Revision  string `json:"revision"`
	AssetID   string `json:"asset_id"`
	URL       string `json:"url"`
	ImageURL  string `json:"image_url"`
	// PlacedResults 是画板已放置结果清单（#239/#262）的线协议字段名：
	// GET 项目时 null 表示尚未初始化，节点保存请求可选携带同名数组。
	PlacedResults string `json:"placed_results"`
	// CanvasWidth、CanvasHeight 与 CoordinateVersion 是画布像素尺寸（#246）的线协议
	// 字段名：GET 项目时三者为 null 表示旧画布尚未迁移；节点保存请求可同时携带。
	CanvasWidth       string `json:"canvas_width"`
	CanvasHeight      string `json:"canvas_height"`
	CoordinateVersion string `json:"coordinate_version"`
}

type CanvasAPIPathParameters struct {
	ProjectID string `json:"project_id"`
}

type CanvasDefaultsSchema struct {
	ProjectName         string  `json:"project_name"`
	Viewport            string  `json:"viewport"`
	BGStyle             string  `json:"bg_style"`
	ProjectIDPrefix     string  `json:"project_id_prefix"`
	NodeIDPrefix        string  `json:"node_id_prefix"`
	NodeX               float64 `json:"node_x"`
	NodeY               float64 `json:"node_y"`
	NodeWidth           float64 `json:"node_width"`
	NodeHeight          float64 `json:"node_height"`
	NodeZIndex          int     `json:"node_z_index"`
	NodeData            string  `json:"node_data"`
	NodeVisible         bool    `json:"node_visible"`
	NodeLocked          bool    `json:"node_locked"`
	MergeFilenamePrefix string  `json:"merge_filename_prefix"`
	MergeExtension      string  `json:"merge_extension"`
	MergeMediaType      string  `json:"merge_media_type"`
	MergeAssetType      string  `json:"merge_asset_type"`
	// CoordinateVersion 是当前画布坐标契约版本（#246）：2 = 世界坐标 1 单位 = 1 像素。
	// 未记录版本的旧画布按 frontend.artboard.legacy_max_edge 一次性迁移。
	CoordinateVersion int `json:"coordinate_version"`
}

type CanvasLimitsSchema struct {
	MaximumMergeNodes  int `json:"maximum_merge_nodes"`
	MaximumBitmapNodes int `json:"maximum_bitmap_nodes"`
	// BitmapWarningRemaining 是画板剩余图片名额降到多少张时，截图到 2D 等入口开始提前提示
	// “接近上限”（#149）；必须小于 MaximumBitmapNodes。
	BitmapWarningRemaining int `json:"bitmap_warning_remaining"`
	MaximumDimension       int `json:"maximum_dimension"`
	// MinimumDimension 是画布像素尺寸（#246）的最小边长；最大边长沿用 MaximumDimension。
	MinimumDimension int `json:"minimum_dimension"`
	// MaximumPlacedResults 与 MaximumPlacedResultKeyCharacters 约束已放置结果清单
	// 的条目数（去重后）和单个键的字符数。
	MaximumPlacedResults             int `json:"maximum_placed_results"`
	MaximumPlacedResultKeyCharacters int `json:"maximum_placed_result_key_characters"`
}

type CanvasAuditSchema struct {
	CreateAction        string                        `json:"create_action"`
	DeleteAction        string                        `json:"delete_action"`
	MergeAction         string                        `json:"merge_action"`
	ProjectResourceType string                        `json:"project_resource_type"`
	MergeResourceType   string                        `json:"merge_resource_type"`
	DetailFields        CanvasAuditDetailFieldsSchema `json:"detail_fields"`
}

type CanvasAuditDetailFieldsSchema struct {
	Name string `json:"name"`
}

type CanvasFrontendSchema struct {
	FocusDelayMilliseconds           int     `json:"focus_delay_milliseconds"`
	AutoSaveDelayMilliseconds        int     `json:"auto_save_delay_milliseconds"`
	SavedIndicatorMilliseconds       int     `json:"saved_indicator_milliseconds"`
	ContextMenuBindDelayMilliseconds int     `json:"context_menu_bind_delay_milliseconds"`
	PermissionRedirectPath           string  `json:"permission_redirect_path"`
	InitialNodeX                     float64 `json:"initial_node_x"`
	InitialNodeY                     float64 `json:"initial_node_y"`
	NodeGapPixels                    float64 `json:"node_gap_pixels"`
	MinimumNodeSize                  float64 `json:"minimum_node_size"`
	MaximumNodeEdge                  float64 `json:"maximum_node_edge"`
	// HandleBadgeMinimumScreenPixels is the shorter on-screen edge a picture layer needs before its chat
	// handle badge ("img3") is drawn in its top-right corner; smaller layers show none.
	HandleBadgeMinimumScreenPixels float64 `json:"handle_badge_minimum_screen_pixels"`
	// SendSaveWaitMilliseconds bounds how long a chat send waits for the board's pending saves
	// (the debounced node save, unuploaded brush bitmaps) before it goes out anyway (#709): the
	// server then reads the board as it is on screen. The wait puts nothing of the board into the turn.
	SendSaveWaitMilliseconds   int `json:"send_save_wait_milliseconds"`
	ModelCaptureLongEdgePixels int `json:"model_capture_long_edge_pixels"`
	// ToThreeDLongEdgePixels is the long edge of the board picture handed to an image-to-3D Offering when no
	// 2D output size names exact pixels (the artboard itself is only max_edge units across).
	ToThreeDLongEdgePixels int                  `json:"to_3d_long_edge_pixels"`
	Artboard               CanvasArtboardSchema `json:"artboard"`
	// InitialLayer is the blank bitmap layer the first brush stroke creates on demand (#246 phase 2, #1002).
	InitialLayer CanvasInitialLayerSchema `json:"initial_layer"`
	Brush        CanvasBrushSchema        `json:"brush"`
	Selection    CanvasSelectionSchema    `json:"selection"`
	// Mask is the tint of the quick-mask area on the board (#310), separate from the selection tint.
	Mask                   CanvasMaskSchema         `json:"mask"`
	Snap                   CanvasSnapSchema         `json:"snap"`
	UploadTaskID           string                   `json:"upload_task_id"`
	ExportFilenameFallback string                   `json:"export_filename_fallback"`
	ExportExtension        string                   `json:"export_extension"`
	Export                 CanvasExportSchema       `json:"export"`
	Viewport               CanvasViewportSchema     `json:"viewport"`
	Drawing                CanvasDrawingSchema      `json:"drawing"`
	History                CanvasHistorySchema      `json:"history"`
	Clipboard              CanvasClipboardSchema    `json:"clipboard"`
	Style                  CanvasStyleSchema        `json:"style"`
	Backgrounds            []CanvasBackgroundSchema `json:"backgrounds"`
	Keyboard               CanvasKeyboardSchema     `json:"keyboard"`
	Text                   CanvasTextSchema         `json:"text"`
	RelativeTime           CanvasRelativeTimeSchema `json:"relative_time"`
	// StageActions declares every button of the stage toolbar in display order; the frontend only binds
	// a handler to each id and never keeps a second list of names, icons or hints.
	StageActions []CanvasStageActionSchema `json:"stage_actions"`
	// ProcessingAction controls only the presentation of capability-derived processing navigation.
	// It neither chooses an Offering nor declares its execution kind or actual cost.
	ProcessingAction CanvasActionPresentationSchema `json:"processing_action"`
	// Tools declares every button of the stage's left rails in display order: the 2D canvas tool rail and the
	// 3D viewer's view bar. The frontend only binds a handler to each id and never keeps a second list of
	// names, icons, hints or shortcuts.
	Tools []CanvasToolSchema `json:"tools"`
	// PanelTabs declares the right panel: its width and, per kind of stage object, which tabs it has, in what
	// order, which one opens first, and the tab to open instead when the first has nothing to offer. The
	// frontend only binds a body to each tab id and never keeps a second list of tabs, names, icons or hints.
	PanelTabs CanvasPanelTabsSchema `json:"panel_tabs"`
}

// CanvasActionPresentationSchema shares the stage-action group, cost-hint and display-marker vocabulary.
// A process_panel hint may be unmarked navigation; approval_card requires a mark and free forbids it.
// CallsModel is a legacy display name, never an execution or authorization decision.
type CanvasActionPresentationSchema struct {
	Group      string `json:"group"`
	CallsModel bool   `json:"calls_model"`
	CostHint   string `json:"cost_hint"`
}

// CanvasStageActionSchema is one stage-toolbar button. Kinds say on which stage object it appears (a
// picture, a 3D model, or the board while no version is on the stage); Group places it in the toolbar
// (produce / output / view). CallsModel marks a button that may spend credits, and CostHint says which
// cost sentence the hover hint carries (application.content.messages "ui.studio.hint.cost.<cost_hint>").
// Icon is a lucide kebab-case name; the *Key fields name application.content.messages entries.
// Shortcut, when set, names a canvas.frontend.keyboard setting whose key is printed beside the name.
// 3D processing steps are not listed here: they are generated from the processing capabilities.
type CanvasStageActionSchema struct {
	ID         string   `json:"id"`
	Kinds      []string `json:"kinds"`
	Group      string   `json:"group"`
	CallsModel bool     `json:"calls_model"`
	CostHint   string   `json:"cost_hint"`
	Icon       string   `json:"icon"`
	LabelKey   string   `json:"label_key"`
	HintKey    string   `json:"hint_key"`
	TargetKey  string   `json:"target_key"`
	Shortcut   string   `json:"shortcut,omitempty"`
}

// CanvasToolSchema is one button of a stage rail. Rail says which rail draws it: "canvas" is the 2D
// board's tool rail, "viewer" is the 3D viewer's view bar. Section groups buttons inside the rail (a thin
// line separates sections): canvas has select / draw / snap / history, viewer has views. Rail tools never
// call a model, so unlike CanvasStageActionSchema there is no cost line: the hover hint is the name with its
// shortcut, what the tool does, and (code-supplied) why it is unavailable right now.
// Icon is a lucide kebab-case name; LabelKey and HintKey name application.content.messages entries.
// Shortcut, when set, names a canvas.frontend.keyboard setting that holds a single key; Modifiers (any of
// mod, shift, alt) are printed before it, so undo_key "z" with [mod] reads Ctrl+Z.
type CanvasToolSchema struct {
	ID        string   `json:"id"`
	Rail      string   `json:"rail"`
	Section   string   `json:"section"`
	Icon      string   `json:"icon"`
	LabelKey  string   `json:"label_key"`
	HintKey   string   `json:"hint_key"`
	Shortcut  string   `json:"shortcut,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"`
}

// CanvasPanelTabsSchema declares the right panel (the one column at the right of the stage, always open).
// Tabs lists every tab it can show; Kinds says which of them each kind of stage object gets.
// WidthPixels is the column's width.
type CanvasPanelTabsSchema struct {
	WidthPixels int                     `json:"width_pixels"`
	Tabs        []CanvasPanelTabSchema  `json:"tabs"`
	Kinds       []CanvasPanelKindSchema `json:"kinds"`
}

// CanvasPanelTabSchema is one tab of the right panel. ID is one of the bodies the frontend can draw
// (layers, history, details, process, formats, parts); Icon is a lucide kebab-case name; LabelKey and HintKey
// name application.content.messages entries (the hover hint is the name, its shortcut and the one-line hint).
// Shortcut, when set, names a canvas.frontend.keyboard setting that holds a single key or shortcut: pressing
// it switches to this tab. The tab bar prints that key beside the name.
type CanvasPanelTabSchema struct {
	ID       string `json:"id"`
	Icon     string `json:"icon"`
	LabelKey string `json:"label_key"`
	HintKey  string `json:"hint_key"`
	Shortcut string `json:"shortcut,omitempty"`
}

// CanvasPanelKindSchema lists the tabs of one kind of stage object, left to right: "image" is a picture on
// the stage, "board" is the canvas with content but no version on the stage, "model" is a 3D model.
// Default is the tab that opens when the person has not chosen one for this kind (2D and 3D each remember
// the last tab for the visit). DefaultWhenUnavailable, when set, replaces Default while the default tab has
// nothing to offer; today only the "process" tab can be empty, when no processing step has a usable Offering.
type CanvasPanelKindSchema struct {
	Kind                   string   `json:"kind"`
	Tabs                   []string `json:"tabs"`
	Default                string   `json:"default"`
	DefaultWhenUnavailable string   `json:"default_when_unavailable,omitempty"`
}

// CanvasArtboardSchema 声明 2D 虚线画板区的世界坐标锚点与最大边长；
// 宽高比优先由 Offering 参数驱动，独立作图使用声明的默认比例。
type CanvasArtboardSchema struct {
	// CenterX/CenterY anchor the canvas centre in world coordinates; the canvas is
	// its pixel size around this point (coordinate version 2: one unit = one pixel).
	CenterX float64 `json:"center_x"`
	CenterY float64 `json:"center_y"`
	// Resize declares the anchor a canvas resize keeps content at.
	Resize CanvasResizeSchema `json:"resize"`
	// LegacyMaxEdge is the long edge, in world units, of the artboard of a canvas
	// saved before coordinate version 2; it is read only to migrate such a canvas.
	LegacyMaxEdge float64 `json:"legacy_max_edge"`
	// DefaultWidth/DefaultHeight size a new canvas when no 2D model names a size.
	DefaultWidth  int `json:"default_width"`
	DefaultHeight int `json:"default_height"`
	// RatioPixels maps an aspect ratio to the pixels a ratio-only Offering
	// (aspect_ratio without a pixel size) produces; it sizes the canvas for such a model.
	RatioPixels map[string]CanvasPixelSize `json:"ratio_pixels"`
	// RatioPixelTiers overrides RatioPixels for an Offering that also has a resolution
	// tier parameter: parameter name -> tier value -> ratio -> pixels (Gemini image_size 1K/2K/4K).
	RatioPixelTiers map[string]map[string]map[string]CanvasPixelSize `json:"ratio_pixel_tiers"`
	// RatioPixelIdentificationKeys names the RatioPixelTiers keys that are no Offering
	// parameter: the tables of a retired model's resolution tiers, kept only to read old
	// canvas and reference pixels as their ratio (#1137, #1139). They never size an output.
	// The declaration, not the key's spelling, is what marks them (#1156): a key that is
	// neither declared here nor an Offering parameter name is refused when loading.
	RatioPixelIdentificationKeys []string `json:"ratio_pixel_identification_keys,omitempty"`
	// FrameStrokeWidth and FrameLineDash style the dashed artboard outline in
	// screen pixels at any zoom (the board draws it with stroke scaling off).
	// They are separate from export.frame, which styles legacy frame nodes.
	FrameStrokeWidth float64                   `json:"frame_stroke_width"`
	FrameLineDash    []float64                 `json:"frame_line_dash"`
	Label            CanvasArtboardLabelSchema `json:"label"`
	// Transparency is the checkerboard drawn inside the frame while the exported canvas background is
	// transparent (#246): the pixel area is visible and so is what will export as alpha 0.
	Transparency CanvasTransparencySchema `json:"transparency"`
}

// CanvasInitialLayerSchema declares the bitmap layer the brush creates where no picture is under it (#246;
// #1002: not when a canvas opens, a new canvas has no layer): a normal, unlocked picture layer covering the
// canvas that the brush paints on without inserting a picture first. Enabled turns that creation on.
// Fill is export.transparent_background_value (transparent) or a #rrggbb colour.
type CanvasInitialLayerSchema struct {
	Enabled bool   `json:"enabled"`
	Fill    string `json:"fill"`
	// MaximumBitmapPixels caps the bitmap the brush paints the layer in (width*height); a larger canvas
	// gets a proportionally smaller bitmap stretched over the frame, so an 8192x8192 canvas never
	// allocates a 256 MB bitmap or uploads one per stroke batch.
	MaximumBitmapPixels int `json:"maximum_bitmap_pixels"`
}

// CanvasResizeSchema declares where a canvas resize keeps content (#246): the default anchor and the
// anchors offered. Content keeps its pixel size and its position relative to the anchor.
type CanvasResizeSchema struct {
	DefaultAnchor string   `json:"default_anchor"`
	Anchors       []string `json:"anchors"`
}

// CanvasPixelSize is a whole-pixel width and height.
type CanvasPixelSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// CanvasTransparencySchema is the checkerboard of the transparent canvas area: CellPixels is one square
// in screen pixels (it keeps its size at any zoom), the two colours alternate at Opacity (0,1].
type CanvasTransparencySchema struct {
	CellPixels float64 `json:"cell_pixels"`
	LightColor string  `json:"light_color"`
	DarkColor  string  `json:"dark_color"`
	Opacity    float64 `json:"opacity"`
}

// CanvasBrushSchema bounds the pixel brush (also the quick-mask brush) in canvas pixels.
type CanvasBrushSchema struct {
	MinimumSize float64 `json:"minimum_size"`
	MaximumSize float64 `json:"maximum_size"`
	DefaultSize float64 `json:"default_size"`
}

// CanvasSelectionSchema styles the marching-ants outline and the tint of the canvas-level selection.
type CanvasSelectionSchema struct {
	AntsDash             []float64 `json:"ants_dash"`
	AntsTickMilliseconds int       `json:"ants_tick_milliseconds"`
	TintColor            string    `json:"tint_color"`
	TintOpacity          float64   `json:"tint_opacity"`
	// PreviewMaxEdge caps the pixel size of the raster preview of the selection.
	PreviewMaxEdge int `json:"preview_max_edge"`
}

// CanvasMaskSchema tints the quick-mask area on the board (#310): every stroke, region, erase and inversion is
// merged into one area and this tint is laid over it once, so overlaps never darken. It is its own key rather
// than the selection tint so the mask stays clearly readable (#309).
type CanvasMaskSchema struct {
	// TintColorToken names a CSS custom property such as --info.
	TintColorToken string  `json:"tint_color_token"`
	TintOpacity    float64 `json:"tint_opacity"`
	// ReferencePreviewBackground (#rrggbb) is what the inpaint dialog lays the board picture over in its
	// "picture that will be sent" preview (#687): a masked edit's reference is flattened over the image-to-image
	// Offering's alpha_flatten background before it goes upstream, so the preview shows the same picture.
	ReferencePreviewBackground string `json:"reference_preview_background"`
}

// CanvasArtboardLabelSchema styles the size label inside the artboard's top-left corner (#282), in screen
// pixels at any zoom.
type CanvasArtboardLabelSchema struct {
	CommonRatios   []string `json:"common_ratios"`
	FontSizePixels float64  `json:"font_size_pixels"`
	// OffsetPixels is the inset from the dashed frame.
	OffsetPixels float64 `json:"offset_pixels"`
	// ColorToken names a CSS custom property such as --muted-foreground.
	ColorToken string `json:"color_token"`
	// PaddingPixels, BackgroundToken and BackgroundOpacity draw the plate that keeps the label readable over pictures.
	PaddingPixels     float64 `json:"padding_pixels"`
	BackgroundToken   string  `json:"background_token"`
	BackgroundOpacity float64 `json:"background_opacity"`
}

// CanvasSnapSchema declares drag and resize snapping: the default of the
// toolbar toggle, the screen-pixel capture distance, the guide line style,
// whether group members are snap targets of their own, and the key held to
// turn it off for one gesture.
type CanvasSnapSchema struct {
	DefaultEnabled   bool    `json:"default_enabled"`
	ThresholdPixels  float64 `json:"threshold_pixels"`
	GuideStrokeWidth float64 `json:"guide_stroke_width"`
	// GuideColorToken names a CSS custom property such as --reminder.
	GuideColorToken string `json:"guide_color_token"`
	// GroupMemberTargets: a group is always one snap target (the box of its
	// visible members); true also keeps each member's own edges as secondary
	// targets, used only on an axis no unit is within reach of (#273).
	GroupMemberTargets bool `json:"group_member_targets"`
	// BypassModifier is held to turn snapping off for the current move or
	// resize: "mod" (Ctrl, or Command on macOS), "alt" or "shift".
	BypassModifier string `json:"bypass_modifier"`
}

type CanvasExportSchema struct {
	PaddingPixels              float64 `json:"padding_pixels"`
	DefaultBackgroundColor     string  `json:"default_background_color"`
	TransparentBackgroundValue string  `json:"transparent_background_value"`
	// ArtboardBackgroundColor is what every artboard picture is drawn over (upload, inpaint, to-3D,
	// merge, export): transparent_background_value keeps empty canvas transparent (#271), or #rrggbb.
	ArtboardBackgroundColor string                   `json:"artboard_background_color"`
	OutputMediaType         string                   `json:"output_media_type"`
	ImagePlaceholderColor   string                   `json:"image_placeholder_color"`
	Frame                   CanvasExportFrameSchema  `json:"frame"`
	Arrow                   CanvasExportArrowSchema  `json:"arrow"`
	Pencil                  CanvasExportPencilSchema `json:"pencil"`
}

type CanvasExportFrameSchema struct {
	StrokeColor string    `json:"stroke_color"`
	StrokeWidth float64   `json:"stroke_width"`
	LineDash    []float64 `json:"line_dash"`
}

type CanvasExportArrowSchema struct {
	HeadLength       float64 `json:"head_length"`
	HeadAngleDivisor float64 `json:"head_angle_divisor"`
}

type CanvasExportPencilSchema struct {
	LineCap  string `json:"line_cap"`
	LineJoin string `json:"line_join"`
}

// CanvasTextSchema declares how text layers look: the canvas and the exported picture read the
// same family, line height and default colour, so a text node is the same in both. The colour is
// fixed and never follows the interface theme.
type CanvasTextSchema struct {
	DefaultColor string  `json:"default_color"`
	FontFamily   string  `json:"font_family"`
	LineHeight   float64 `json:"line_height"`
}

type CanvasViewportSchema struct {
	DefaultZoom          float64 `json:"default_zoom"`
	DefaultPanX          float64 `json:"default_pan_x"`
	DefaultPanY          float64 `json:"default_pan_y"`
	MinimumZoom          float64 `json:"minimum_zoom"`
	MaximumZoom          float64 `json:"maximum_zoom"`
	ZoomStep             float64 `json:"zoom_step"`
	DecimalPlaces        int     `json:"decimal_places"`
	PercentageMultiplier float64 `json:"percentage_multiplier"`
	FitPaddingPixels     float64 `json:"fit_padding_pixels"`
	// WheelLineHeightPixels converts line-mode wheel deltas (some mice) to pixels for panning.
	WheelLineHeightPixels float64 `json:"wheel_line_height_pixels"`
}

type CanvasDrawingSchema struct {
	DefaultNodeSize              float64 `json:"default_node_size"`
	TextNodeWidth                float64 `json:"text_node_width"`
	TextNodeHeight               float64 `json:"text_node_height"`
	InitialShapeSize             float64 `json:"initial_shape_size"`
	PencilMinimumPoints          int     `json:"pencil_minimum_points"`
	PencilPadding                float64 `json:"pencil_padding"`
	MinimumDrawSize              float64 `json:"minimum_draw_size"`
	LineHeight                   float64 `json:"line_height"`
	MinimumCommittedShapeSize    float64 `json:"minimum_committed_shape_size"`
	SelectionDragThresholdPixels float64 `json:"selection_drag_threshold_pixels"`
	// BrushIdleCommitMilliseconds is how long a pause in brush or eraser strokes waits before the
	// local bitmap is uploaded as one canvas step.
	BrushIdleCommitMilliseconds int `json:"brush_idle_commit_milliseconds"`
}

type CanvasHistorySchema struct {
	MaximumDepth                 int `json:"maximum_depth"`
	RecentLimit                  int `json:"recent_limit"`
	SnapshotThrottleMilliseconds int `json:"snapshot_throttle_milliseconds"`
}

type CanvasClipboardSchema struct {
	OffsetX float64 `json:"offset_x"`
	OffsetY float64 `json:"offset_y"`
}

type CanvasStyleSchema struct {
	DefaultStrokeWidth      float64 `json:"default_stroke_width"`
	DefaultStrokeColor      string  `json:"default_stroke_color"`
	DefaultShapeStrokeColor string  `json:"default_shape_stroke_color"`
	DefaultFillColor        string  `json:"default_fill_color"`
	// DefaultBackgroundColor is the background colour that D restores (the foreground is DefaultStrokeColor).
	DefaultBackgroundColor string    `json:"default_background_color"`
	TransparentFillValue   string    `json:"transparent_fill_value"`
	PresetColors           []string  `json:"preset_colors"`
	StrokeWidths           []float64 `json:"stroke_widths"`
	// FontSizes are the text size presets of the selection controls; DefaultFontSize must be one of them.
	FontSizes           []float64 `json:"font_sizes"`
	DefaultFontSize     float64   `json:"default_font_size"`
	RGBMinimum          int       `json:"rgb_minimum"`
	RGBMaximum          int       `json:"rgb_maximum"`
	SelectionBorder     string    `json:"selection_border"`
	SelectionBackground string    `json:"selection_background"`
}

type CanvasBackgroundSchema struct {
	Value           string  `json:"value"`
	LabelKey        string  `json:"label_key"`
	Pattern         string  `json:"pattern"`
	BackgroundColor string  `json:"background_color"`
	PatternColor    string  `json:"pattern_color"`
	CellSize        float64 `json:"cell_size"`
	PatternWidth    float64 `json:"pattern_width"`
}

type CanvasKeyboardSchema struct {
	SpaceCode string `json:"space_code"`
	// SpaceTapMilliseconds is the longest Space press that still counts as a tap (recenter).
	SpaceTapMilliseconds float64 `json:"space_tap_milliseconds"`
	// RecenterKey is pressed with Ctrl/Cmd to fit the dashed artboard, like the toolbar fit button.
	RecenterKey      string `json:"recenter_key"`
	UndoKey          string `json:"undo_key"`
	RedoKey          string `json:"redo_key"`
	AlternateRedoKey string `json:"alternate_redo_key"`
	CopyKey          string `json:"copy_key"`
	PasteKey         string `json:"paste_key"`
	SelectAllKey     string `json:"select_all_key"`
	GroupKey         string `json:"group_key"`
	// LayerForwardKey and LayerBackwardKey reorder layers with Ctrl/Cmd (Shift = to the edge).
	LayerForwardKey  string `json:"layer_forward_key"`
	LayerBackwardKey string `json:"layer_backward_key"`
	// Tool keys follow Photoshop: one bare key per tool. Shift on the brush key swaps brush and pencil,
	// Shift on the shape key steps through ShapeCycle.
	SelectToolKey     string   `json:"select_tool_key"`
	HandToolKey       string   `json:"hand_tool_key"`
	MarqueeToolKey    string   `json:"marquee_tool_key"`
	LassoToolKey      string   `json:"lasso_tool_key"`
	MaskToolKey       string   `json:"mask_tool_key"`
	CropToolKey       string   `json:"crop_tool_key"`
	BrushToolKey      string   `json:"brush_tool_key"`
	EraserToolKey     string   `json:"eraser_tool_key"`
	TextToolKey       string   `json:"text_tool_key"`
	ShapeToolKey      string   `json:"shape_tool_key"`
	ShapeCycle        []string `json:"shape_cycle"`
	ZoomToolKey       string   `json:"zoom_tool_key"`
	EyedropperToolKey string   `json:"eyedropper_tool_key"`
	// BrushSizeDownKey / BrushSizeUpKey resize the brush by BrushSizeStepRatio of its current size.
	BrushSizeDownKey   string  `json:"brush_size_down_key"`
	BrushSizeUpKey     string  `json:"brush_size_up_key"`
	BrushSizeStepRatio float64 `json:"brush_size_step_ratio"`
	// SwapColorsKey swaps foreground and background colour (in the quick mask it swaps paint and erase);
	// DefaultColorsKey restores the default pair.
	SwapColorsKey    string `json:"swap_colors_key"`
	DefaultColorsKey string `json:"default_colors_key"`
	// HelpKey opens the keyboard-shortcut panel (outside text fields).
	HelpKey string `json:"help_key"`
	// MaskConfirmKey finishes the mask (hands the painted area to inpainting); MaskExitKey leaves the mask tool.
	MaskConfirmKey string   `json:"mask_confirm_key"`
	MaskExitKey    string   `json:"mask_exit_key"`
	DeleteKeys     []string `json:"delete_keys"`
	// Shortcuts are written as "mod+alt+shift+e": modifiers (mod = Ctrl or Cmd) joined with the key by "+".
	GenerateShortcut      string `json:"generate_shortcut"`
	LockShortcut          string `json:"lock_shortcut"`
	MergeVisibleShortcut  string `json:"merge_visible_shortcut"`
	CutShortcut           string `json:"cut_shortcut"`
	DuplicateShortcut     string `json:"duplicate_shortcut"`
	DeselectShortcut      string `json:"deselect_shortcut"`
	ZoomInShortcut        string `json:"zoom_in_shortcut"`
	ZoomOutShortcut       string `json:"zoom_out_shortcut"`
	ZoomActualShortcut    string `json:"zoom_actual_shortcut"`
	ZoomSelectionShortcut string `json:"zoom_selection_shortcut"`
	LayersPanelShortcut   string `json:"layers_panel_shortcut"`
	HistoryPanelShortcut  string `json:"history_panel_shortcut"`
	// NudgePixels / NudgeLargePixels are the arrow-key (and Shift+arrow) move distances in canvas pixels.
	NudgePixels      float64 `json:"nudge_pixels"`
	NudgeLargePixels float64 `json:"nudge_large_pixels"`
	// ReservedShortcuts are canvas keys whose browser default (select page text, bookmark, zoom the page...)
	// is always cancelled while the pointer or focus is on the canvas.
	ReservedShortcuts []string `json:"reserved_shortcuts"`
}

type CanvasRelativeTimeSchema struct {
	MillisecondsPerMinute int    `json:"milliseconds_per_minute"`
	MinutesPerHour        int    `json:"minutes_per_hour"`
	HoursPerDay           int    `json:"hours_per_day"`
	DaysPerMonth          int    `json:"days_per_month"`
	Locale                string `json:"locale"`
}

type CanvasPresentationSchema struct {
	Messages CanvasMessageSchema `json:"messages"`
	Text     map[string]string   `json:"text"`
}

type CanvasMessageSchema struct {
	Forbidden           string `json:"forbidden"`
	ProjectNotFound     string `json:"project_not_found"`
	NodesMustArray      string `json:"nodes_must_array"`
	BitmapLimitExceeded string `json:"bitmap_limit_exceeded"`
	InvalidMerge        string `json:"invalid_merge"`
	DimensionLimit      string `json:"dimension_limit"`
	MergeFailed         string `json:"merge_failed"`
	InternalError       string `json:"internal_error"`
	RevisionConflict    string `json:"revision_conflict"`
	// PlacedResultsInvalid 是已放置结果清单类型、空键、控制字符或上限校验失败的提示。
	PlacedResultsInvalid string `json:"placed_results_invalid"`
	// CanvasFrameInvalid 是画布像素尺寸或坐标契约版本校验失败的提示（#246）。
	CanvasFrameInvalid string `json:"canvas_frame_invalid"`
}

type ContentSchema struct {
	Brand             BrandPresentation              `json:"brand"`
	Service           ServicePresentation            `json:"service"`
	Home              HomePresentation               `json:"home"`
	Navigation        []NavigationPresentation       `json:"navigation"`
	AssetKinds        []ValueLabel                   `json:"asset_kinds"`
	AssetKindPatterns []AssetKindPatternPresentation `json:"asset_kind_patterns"`
	Messages          map[string]string              `json:"messages"`
}

type AssetKindPatternPresentation struct {
	Prefix          string `json:"prefix"`
	MessageKey      string `json:"message_key"`
	UppercaseSuffix bool   `json:"uppercase_suffix,omitempty"`
}

type BrandPresentation struct {
	Title               string `json:"title"`
	MetadataTitle       string `json:"metadata_title"`
	MetadataDescription string `json:"metadata_description"`
	VersionPrefix       string `json:"version_prefix"`
}

type NavigationPresentation struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Href      string `json:"href"`
	Icon      string `json:"icon"`
	Order     int    `json:"order"`
	Placement string `json:"placement"`
	AdminOnly bool   `json:"admin_only,omitempty"`
}

type ServicePresentation struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
}

type HomePresentation struct {
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	Links       []HomeLinkPresentation `json:"links"`
}

type HomeLinkPresentation struct {
	Href   string `json:"href"`
	Label  string `json:"label"`
	Method string `json:"method,omitempty"`
}

type StorageMaintenanceSchema struct {
	MinimumAgeSeconds int64 `json:"minimum_age_seconds"`
}

type RuntimeSchema struct {
	TaskRetention      schemacontract.TaskRetentionPolicy `json:"task_retention"`
	StorageMaintenance StorageMaintenanceSchema           `json:"storage_maintenance"`
	Configuration      RuntimeConfigurationSchema         `json:"configuration"`
	LegacyMigration    LegacyMigrationRuntimeSchema       `json:"legacy_migration"`
	Coordinator        CoordinatorRuntimeSchema           `json:"coordinator"`
	ProviderAccounts   map[string]ProviderAccountSchema   `json:"provider_accounts"`
	// ProviderConnections 声明运行时 Provider 连接（协议、设置引用、能力
	// 可用性、错误/状态词表等）。它是服务端接线真源，禁止进入公开投影。
	ProviderConnections []ProviderConnectionSchema `json:"provider_connections"`
	HTTP                HTTPRuntimeSchema          `json:"http"`
	InputAssets         InputAssetRuntimeSchema    `json:"input_assets"`
	TaskDeletion        TaskDeletionRuntimeSchema  `json:"task_deletion"`
	// TaskEvents 是公开事件面白名单（§8.1；P3），服务端专用：
	// PublicRuntimeSchema 按构造不含本节，公开 Schema 投影字节不变。
	TaskEvents         TaskEventsRuntimeSchema           `json:"task_events"`
	TaskAdmission      TaskAdmissionRuntimeSchema        `json:"task_admission"`
	TaskCancellation   schemacontract.CancellationPolicy `json:"task_cancellation"`
	GenerationMessages schemacontract.ExecutionMessages  `json:"generation_messages"`
	TaskAudit          TaskAuditRuntimeSchema            `json:"task_audit"`
	Cache              CacheRuntimeSchema                `json:"cache"`
	AssetDelivery      AssetDeliveryRuntimeSchema        `json:"asset_delivery"`
	// Agent 为 AGENTS 模式生成策略（服务端专用，不入公开投影）。
	Frontend FrontendRuntimeSchema `json:"frontend"`
}

type ProviderConditionalCapabilitySchema struct {
	Capabilities  []schemacontract.Capability `json:"capabilities"`
	AllOfSettings []string                    `json:"all_of_settings"`
}

type ProviderConnectionSchema struct {
	ID string `json:"id"`
	// DisplayName is the upstream's name in the text a person reads for its
	// HTTP errors ("MeshyAI 网关返回 429，…"); empty: those errors keep the
	// failure class text.
	DisplayName           string `json:"display_name,omitempty"`
	Protocol              string `json:"protocol"`
	AdapterKey            string `json:"adapter_key"`
	BaseURLSetting        string `json:"base_url_setting,omitempty"`
	APIKeySetting         string `json:"api_key_setting,omitempty"`
	AuthHeader            string `json:"auth_header,omitempty"`
	AuthPrefix            string `json:"auth_prefix,omitempty"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds,omitempty"`
	// PollRequestTimeoutSeconds bounds one status poll of this connection
	// (#487). The connection request timeout also covers artifact downloads,
	// which must be allowed to run long; an official GET guidance (Meshy: 30 s)
	// only fits the poll. Zero: polls keep the connection timeout.
	PollRequestTimeoutSeconds int                                   `json:"poll_request_timeout_seconds,omitempty"`
	AllowHTTPAssets           bool                                  `json:"allow_http_assets,omitempty"`
	Capabilities              []schemacontract.Capability           `json:"capabilities,omitempty"`
	ConditionalCapabilities   []ProviderConditionalCapabilitySchema `json:"conditional_capabilities,omitempty"`
	ErrorMapping              *schemacontract.ErrorMapping          `json:"error_mapping,omitempty"`
	StatusMapping             *schemacontract.StatusMapping         `json:"status_mapping,omitempty"`
	// ResultRefetch declares that an accepted result of this connection can be
	// fetched again from its upstream job after the Task failed to store it
	// (#295). Absent: the provider's results cannot be fetched again.
	ResultRefetch *schemacontract.ResultRefetchPolicy `json:"result_refetch,omitempty"`
	// Concurrency declares the connection's upstream concurrency pools (#468).
	// A pool is enabled by registering it here; a dispatch path that asks for a
	// registered pool queues when it is full, and one that asks for an
	// unregistered pool is never queued.
	Concurrency *ProviderConcurrencySchema `json:"concurrency,omitempty"`
	// RetrySubmitServerError declares that the upstream's explicit "not now"
	// to a task-creation submission, HTTP 503 with Retry-After, may be resent
	// (#460 C25, narrowed by #563). Any other 5xx may follow a create the
	// upstream took and billed, so it stays "unknown, never resend", as it does
	// for a connection that does not declare it; the last refused attempt the
	// Offering's retry no longer allows ends as an ambiguous submission.
	RetrySubmitServerError bool `json:"retry_submit_server_error,omitempty"`
}

// ProviderConcurrencySchema declares named upstream concurrency pools shared by
// a connection's dispatch paths.
type ProviderConcurrencySchema struct {
	Pools map[string]ProviderPoolSchema `json:"pools,omitempty"`
	// ConversionPool names the pool that the private format conversions of every
	// Offering queue through, when the upstream counts them by themselves and not
	// with the job they convert (#1439). Absent: through the Offering's own pool.
	ConversionPool string `json:"conversion_pool,omitempty"`
}

// ProviderPoolSchema is one upstream pool's declaration. LimitEnv names an
// environment variable that overrides Default per deployment (the stacks share
// one upstream account, so each sets its own quota, #468); Default is the
// official default used when the variable is unset. QueuePollSeconds,
// IdleTTLSeconds and WaitHintSeconds are optional policy values, each with its
// own default and environment override; absent means the code fallback.
type ProviderPoolSchema struct {
	LimitEnv string `json:"limit_env,omitempty"`
	Default  int    `json:"default,omitempty"`
	// QueuePollSeconds bounds how long a queued Adapter waits before polling
	// again (1..300 seconds).
	QueuePollSeconds *ProviderPoolSettingSchema `json:"queue_poll_seconds,omitempty"`
	// IdleTTLSeconds is how long an untouched holder keeps its slot; it must be
	// at least the largest poll interval of the connection's Offerings.
	IdleTTLSeconds *ProviderPoolSettingSchema `json:"idle_ttl_seconds,omitempty"`
	// WaitHintSeconds is the wait Acquire suggests when the pool is full.
	WaitHintSeconds *ProviderPoolSettingSchema `json:"wait_hint_seconds,omitempty"`
}

// ProviderPoolSettingSchema is one optional pool policy value: a default and an
// environment variable that overrides it per deployment.
type ProviderPoolSettingSchema struct {
	Env     string `json:"env,omitempty"`
	Default int    `json:"default,omitempty"`
}

// LegacyMigrationRuntimeSchema 只服务一次性旧生产数据迁移。它不进入公开
// Product Schema 投影，避免把历史数据清理规则变成浏览器运行时接口。
type LegacyMigrationRuntimeSchema struct {
	CacheOnlyTaskExclusions []LegacyTaskExclusionSchema    `json:"cache_only_task_exclusions"`
	TaskOutputExcludedRoles []string                       `json:"task_output_excluded_roles"`
	AuditAssetRecovery      LegacyAuditAssetRecoverySchema `json:"audit_asset_recovery"`
	ThumbnailBackfill       LegacyThumbnailBackfillSchema  `json:"thumbnail_backfill"`
}

type LegacyThumbnailBackfillSchema struct {
	SourceCacheSubdirectory  string                                 `json:"source_cache_subdirectory"`
	BatchSize                int                                    `json:"batch_size"`
	MaximumAssetBytes        int64                                  `json:"maximum_asset_bytes"`
	OfferingMappings         []LegacyThumbnailOfferingMappingSchema `json:"offering_mappings,omitempty"`
	AcknowledgedSourceLosses []LegacyThumbnailSourceLossSchema      `json:"acknowledged_source_losses,omitempty"`
}

type LegacyThumbnailOfferingMappingSchema struct {
	LegacyProviderID string                    `json:"legacy_provider_id"`
	Capability       schemacontract.Capability `json:"capability"`
	OfferingID       schemacontract.OfferingID `json:"offering_id"`
}

type LegacyThumbnailSourceLossSchema struct {
	TaskID string `json:"task_id"`
	Reason string `json:"reason"`
}

// LegacyAuditAssetRecoverySchema 描述旧 Next 运行时写入审计副本时使用的
// 私有存储约定。ETL 只按精确文件名恢复，不把目录布局或命名规则写死在代码中。
type LegacyAuditAssetRecoverySchema struct {
	RootSubdirectory string `json:"root_subdirectory"`
	FilenameTemplate string `json:"filename_template"`
}

// LegacyTaskExclusionSchema 精确声明一个不是用户业务任务的旧缓存哨兵。
// task_id 与 external_type 必须同时匹配才可排除，防止宽泛规则吞掉异常数据。
type LegacyTaskExclusionSchema struct {
	TaskID       string `json:"task_id"`
	ExternalType string `json:"external_type"`
	Reason       string `json:"reason"`
}

// ChatModelReviewSchema is application.chat.model_review: the read-only
// tools that inspect, render and compare 3D models of the session (#103).
// They never create a Task and never spend credits. Every bound, enumeration
// and Agent-facing text they use is declared here; the tools themselves stay
// server-side.
type ChatModelReviewSchema struct {
	Inspect ChatModelInspectSchema      `json:"inspect"`
	Render  ChatModelRenderSchema       `json:"render"`
	Compare ChatModelCompareSchema      `json:"compare"`
	Cache   ChatModelReviewCacheSchema  `json:"cache"`
	Source  ChatModelReviewSourceSchema `json:"source"`
	Texts   ChatModelReviewTextsSchema  `json:"texts"`
	// Tools names the three read-only tool implementations the public Agent
	// tool list registers; the frontend uses these names to recognise the
	// compact self-check record (#103).
	Tools ChatModelReviewToolsSchema `json:"tools"`
	// ResultViewsField names the result array that pairs each rendered
	// picture with the handle the reply gave it. Entries are in the order the
	// pictures were attached, so the first view carries the first handle.
	ResultViewsField string `json:"result_views_field"`
}

// ChatModelReviewToolsSchema names the public Agent tool of each read-only
// model review capability.
type ChatModelReviewToolsSchema struct {
	Inspect string `json:"inspect"`
	Render  string `json:"render"`
	Compare string `json:"compare"`
}

// ChatSelfCheckSchema is application.chat.self_check (#246): the persisted
// self-check record of every 3D result, the tool that writes its conclusion,
// the reference-comparison tool and the three delivery states. The record is
// session data: it never rewrites the Task's terminal state and an unchecked
// result stays downloadable.
type ChatSelfCheckSchema struct {
	// Tools names the two public Agent tools: the reference comparison and
	// the conclusion writer.
	Tools ChatSelfCheckToolsSchema `json:"tools"`
	// Limits bound one result's self-check work. The server counts them; a
	// read-only check at its limit is refused with the Schema's text.
	Limits ChatSelfCheckLimitsSchema `json:"limits"`
	// Statuses are the delivery states, declared by id and role. Role is the
	// only semantic the code reads: unchecked, passed or issues.
	Statuses []ChatSelfCheckStatusSchema `json:"statuses"`
	// RequiredChecks say what a passed conclusion needs: at least one real
	// inspect check and one render, compare or reference check.
	RequiredChecks ChatSelfCheckRequiredSchema `json:"required_checks"`
	// Conclusion bounds the Agent's written conclusion.
	Conclusion ChatSelfCheckConclusionSchema `json:"conclusion"`
	// Reference declares compare_model_reference: the views it may render, its
	// output size and the deterministic subject-metric thresholds.
	Reference ChatSelfCheckReferenceSchema `json:"reference"`
	// Context declares the facts the system prompt injects every turn.
	Context ChatSelfCheckContextSchema `json:"context"`
	// Texts word the tools' results and refusals.
	Texts ChatSelfCheckTextsSchema `json:"texts"`
	// Checkpoints are the check ids a production plan step may declare. The
	// interface is defined here and #251 owns revising plans.
	Checkpoints []ChatSelfCheckCheckpointSchema `json:"checkpoints"`
}

// ChatSelfCheckToolsSchema names the public Agent tool of each self-check
// capability.
type ChatSelfCheckToolsSchema struct {
	Record           string `json:"record"`
	ReferenceCompare string `json:"reference_compare"`
}

// ChatSelfCheckLimitsSchema bounds one result's self-check work.
type ChatSelfCheckLimitsSchema struct {
	MaxRoundsPerResult      int `json:"max_rounds_per_result"`
	MaxCorrectionsPerResult int `json:"max_corrections_per_result"`
	MaxRendersPerRound      int `json:"max_renders_per_round"`
}

// ChatSelfCheckStatusSchema is one delivery state. Role is unchecked, passed,
// issues or the optional uncheckable (the latest inspection was refused, for
// example above the inspection limit, #281); id is what a stored conclusion
// names.
type ChatSelfCheckStatusSchema struct {
	ID    string `json:"id"`
	Role  string `json:"role"`
	Label string `json:"label"`
}

// ChatSelfCheckRequiredSchema is what a passed conclusion requires.
type ChatSelfCheckRequiredSchema struct {
	Inspect           bool `json:"inspect"`
	RenderOrReference bool `json:"render_or_reference"`
	// UsageClean makes a passed conclusion also require that the latest
	// successful inspect_model judged no purpose check as failed, unless the
	// conclusion carries a waiver reason (#281).
	UsageClean bool `json:"usage_clean,omitempty"`
}

// ChatSelfCheckConclusionSchema bounds the written conclusion.
type ChatSelfCheckConclusionSchema struct {
	MaxItems             int `json:"max_items"`
	MaxItemCharacters    int `json:"max_item_characters"`
	MaxSummaryCharacters int `json:"max_summary_characters"`
}

// ChatSelfCheckReferenceSchema declares compare_model_reference.
type ChatSelfCheckReferenceSchema struct {
	// Views is a subset of model_review.render.views.
	Views []string `json:"views"`
	// DefaultView is used when the call names no view.
	DefaultView string `json:"default_view"`
	// Mode must be declared in model_review.render.modes.
	Mode string `json:"mode"`
	// Size is the output edge; never above model_review.render.max_size.
	Size int `json:"size"`
	// Supersample is the renderer's oversampling factor.
	Supersample int `json:"supersample"`
	// MaxPairsPerCall bounds one call's reference/render pairs.
	MaxPairsPerCall int `json:"max_pairs_per_call"`
	// Layout is side_by_side.
	Layout string `json:"layout"`
	// AssetType must equal model_review.render.asset_type, so the derived
	// picture attaches with the render role.
	AssetType string `json:"asset_type"`
	// SubjectThreshold is the squared RGB distance from the background that
	// makes a pixel part of the subject (the same meaning as imageinspect).
	SubjectThreshold float64 `json:"subject_threshold"`
	// NormalizedSide is the square edge the two silhouettes are scaled to
	// before the intersection is measured.
	NormalizedSide int `json:"normalized_side"`
}

// ChatSelfCheckContextSchema is the per-turn prompt injection.
type ChatSelfCheckContextSchema struct {
	MaxResults        int    `json:"max_results"`
	MaxCharacters     int    `json:"max_characters"`
	ContextTemplate   string `json:"context_template"`
	TaskLineTemplate  string `json:"task_line_template"`
	UncheckedRuleText string `json:"unchecked_rule_text"`
	// BackgroundText marks a result the person stopped waiting for; the
	// prompt lists it as pending self-check on the next turn.
	BackgroundText string `json:"background_text"`
}

// ChatSelfCheckTextsSchema words compare_model_reference and record_self_check.
type ChatSelfCheckTextsSchema struct {
	CheckRecorded            string `json:"check_recorded"`
	RoundsRemaining          string `json:"rounds_remaining"`
	RendersRemaining         string `json:"renders_remaining"`
	CorrectionsRemaining     string `json:"corrections_remaining"`
	LimitReached             string `json:"limit_reached"`
	RecordSaved              string `json:"record_saved"`
	RecordNeedsCheck         string `json:"record_needs_check"`
	RecordUnknownStatus      string `json:"record_unknown_status"`
	RecordNotWritable        string `json:"record_not_writable"`
	RecordRemainingRequired  string `json:"record_remaining_required"`
	RecordRemainingForbidden string `json:"record_remaining_forbidden"`
	RecordTooLong            string `json:"record_too_long"`
	RecordInvalidArguments   string `json:"record_invalid_arguments"`
	RecordUnknownTask        string `json:"record_unknown_task"`
	// RecordUsageFailed refuses a passed conclusion over failed purpose
	// checks ({checks}); RecordUncheckableUnproven refuses the uncheckable
	// status ({status}) without a refused inspection; RecordDefaultPurpose
	// tells the Agent the checks used the default purpose ({purpose}) (#281).
	RecordUsageFailed         string `json:"record_usage_failed,omitempty"`
	RecordUncheckableUnproven string `json:"record_uncheckable_unproven,omitempty"`
	RecordDefaultPurpose      string `json:"record_default_purpose,omitempty"`
	ReferenceReady            string `json:"reference_ready"`
	ReferenceUnreadable       string `json:"reference_unreadable"`
	ReferenceNoReference      string `json:"reference_no_reference"`
	Caveats                   string `json:"caveats"`
}

// ChatSelfCheckCheckpointSchema is one checkpoint a plan step may declare.
type ChatSelfCheckCheckpointSchema struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// ChatImageReviewSchema declares the read-only image inspection tool and the
// image-to-3D input gate (#245). Server-side only, like the tool itself.
type ChatImageReviewSchema struct {
	Limits ImageInspectLimitsSchema `json:"limits"`
	// Delivery and Input3D are the deterministic requirements of the two
	// checklists the Agent (and the 3D input gate) can ask for.
	Delivery ChatImageChecklistSchema `json:"delivery"`
	Input3D  ChatImageChecklistSchema `json:"input_3d"`
	// DeliveryChecklist and Input3DChecklist are the Agent-facing checklists:
	// what a person can see that the deterministic report cannot.
	DeliveryChecklist string `json:"delivery_checklist"`
	Input3DChecklist  string `json:"input_3d_checklist"`
	// RefusedTemplate words a refused 3D input: {reasons} names the failed
	// checks, {override_argument} is the argument that lets the Agent proceed
	// when the person explicitly asked for that picture.
	RefusedTemplate  string `json:"refused_template"`
	OverrideArgument string `json:"override_argument"`
	// OverrideNote is attached to the result when the Agent used that
	// argument: {reason} is the reason it gave.
	OverrideNote string `json:"override_note"`
	// UnreadableTemplate words a picture whose bytes cannot be read or decoded:
	// {handle} and {reason}.
	UnreadableTemplate string `json:"unreadable_template"`
	// MaxRounds bounds inspect_image calls per reply; RoundsExhaustedTemplate
	// is returned once the budget is spent.
	MaxRounds               int    `json:"max_rounds"`
	RoundsExhaustedTemplate string `json:"rounds_exhausted_template"`
	// Usage declares the 2D purpose checks of the delivery checklist: the
	// session's purpose (image2d_usage) sets a minimum resolution, seamless
	// tiling and a transparent background, and these are the thresholds and
	// words that judge a picture against them (#282, #284, #287). Nil keeps the
	// historical delivery checklist.
	Usage *ChatImageUsageReviewSchema `json:"usage,omitempty"`
	// Input3DVisualItems are the checks of the 3d_input checklist only a look
	// at the picture can judge: pose, perspective, cast shadows (#286). The
	// tool lists them with the checklist; the Agent's verdicts come back in
	// VisualReviewArgument and are recorded beside the deterministic checks.
	// They are judged by the Agent, never by a pixel algorithm.
	Input3DVisualItems []ChatImageVisualItem `json:"input_3d_visual_items,omitempty"`
	// VisualReviewArgument is the inspect_image argument carrying those
	// verdicts, and VisualNoteMaxCharacters bounds the note of each. Both are
	// required once visual items are declared.
	VisualReviewArgument    string `json:"visual_review_argument,omitempty"`
	VisualNoteMaxCharacters int    `json:"visual_note_max_characters,omitempty"`
}

// ChatImageVisualItem is one Agent-judged item of a picture checklist (#286).
// Instruction tells the Agent what to look at and when the item does not
// apply; FixHint is what to do about a failed one.
type ChatImageVisualItem struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Instruction string `json:"instruction"`
	FixHint     string `json:"fix_hint"`
}

// ChatImageUsageReviewSchema is application.chat.image_review.usage. Every
// number is a threshold of a deterministic measurement made by
// internal/imageinspect; every text is read by the Agent.
type ChatImageUsageReviewSchema struct {
	// TransparentField names the production brief boolean that records the
	// person asked for a transparent background. When it is true the alpha
	// check demands a real alpha channel whatever the purpose accepts. Empty
	// leaves the purpose alone to decide.
	TransparentField string `json:"transparent_field,omitempty"`
	// BriefPurposeNote and DefaultPurposeNote say which purpose judged the
	// picture ({purpose}); the second is used when the brief names none and
	// the Schema's default purpose applies, so the Agent can tell the person.
	BriefPurposeNote   string `json:"brief_purpose_note"`
	DefaultPurposeNote string `json:"default_purpose_note"`
	// Tiling, Alpha and EdgeFringe are the thresholds of the seamless, alpha
	// and edge_fringe checks.
	Tiling     ChatImageTilingReviewSchema `json:"tiling"`
	Alpha      ChatImageAlphaReviewSchema  `json:"alpha"`
	EdgeFringe ChatImageFringeReviewSchema `json:"edge_fringe"`
	// Hints is the Agent's next step for each failed check, by check name
	// (short_edge, seamless, alpha, edge_fringe). Placeholders: {actual},
	// {expected}, {purpose}, {minimum} (the purpose's minimum short edge) and
	// {models} (the purpose's recommended models that can reach it). The
	// short_edge hint must carry {models}: a failed resolution always names a
	// way out and never switches the model silently.
	Hints map[string]string `json:"hints"`
	// ModelsTemplate renders the models of {models} ({models} is their names
	// joined by ModelsSeparator); NoModelsText stands in for it when no
	// recommendation can be shown to reach the minimum.
	ModelsTemplate  string `json:"models_template"`
	ModelsSeparator string `json:"models_separator"`
	NoModelsText    string `json:"no_models_text"`
}

// ChatImageTilingReviewSchema judges the seam measurement. A stretch of a seam
// is broken when its edge difference is at least MinSeamDelta (0..255) and more
// than MaxSeamRatio times the difference between neighbouring pixels inside
// it. Segments is how many stretches each seam is divided into, so a break is
// reported with its position.
type ChatImageTilingReviewSchema struct {
	Segments     int     `json:"segments"`
	MaxSeamRatio float64 `json:"max_seam_ratio"`
	MinSeamDelta float64 `json:"min_seam_delta"`
}

// ChatImageAlphaReviewSchema judges the alpha channel. MinTransparentRatio is
// the share of fully transparent pixels a channel must show to count as real;
// MaxBackgroundSpread is the border colour spread up to which an opaque
// background counts as plain where the purpose takes a solid background too.
type ChatImageAlphaReviewSchema struct {
	MinTransparentRatio float64 `json:"min_transparent_ratio"`
	MaxBackgroundSpread float64 `json:"max_background_spread"`
}

// ChatImageFringeReviewSchema judges the light rim along a transparent edge.
// BandRatio is the edge band width as a share of the picture's longer edge;
// an edge pixel is rim when its luma is at least LightLuma and LumaGap above
// the subject next to it; MaxRatio is the largest accepted share of the edge
// that is rim.
type ChatImageFringeReviewSchema struct {
	BandRatio float64 `json:"band_ratio"`
	LightLuma float64 `json:"light_luma"`
	LumaGap   float64 `json:"luma_gap"`
	MaxRatio  float64 `json:"max_ratio"`
}

// ChatSelectionMaskPreviewSchema bounds and styles the server-composed
// selection preview of a canvas turn (#244): the snapshot dimmed and the
// selected region tinted. MaxPixels bounds the composed picture; a larger
// snapshot is downscaled to it. DimOpacity (0..1) is how much the picture
// outside the selection is darkened; TintColor (#rrggbb) and TintOpacity
// (0..1) style the selected region.
type ChatSelectionMaskPreviewSchema struct {
	MaxPixels   int64   `json:"max_pixels"`
	DimOpacity  float64 `json:"dim_opacity"`
	TintColor   string  `json:"tint_color"`
	TintOpacity float64 `json:"tint_opacity"`
	MediaType   string  `json:"media_type"`
}

// ChatImageMaskSchema is application.chat.image_mask (#244): the read-only
// create_selection_mask tool. It builds a mask locally from deterministic
// pixels (a subject split, a rectangle, or a subject-inverted selection),
// uploads it as the owner's input asset and names its URL, so refine_image can
// take it as its mask argument. No upstream call, no Task, no credits.
type ChatImageMaskSchema struct {
	// Tool names the control tool that implements it.
	Tool string `json:"tool"`
	// Limits bound the picture read and its decoded pixels.
	Limits ImageInspectLimitsSchema `json:"limits"`
	// Modes are the supported mask modes: subject, region, invert.
	Modes []string `json:"modes"`
	// Preview bounds the picture handed back to the Agent and the user.
	Preview ChatImageMaskPreviewSchema `json:"preview"`
	// Texts are the Agent-facing refusal and result copy.
	Texts ChatImageMaskTexts `json:"texts"`
}

type ChatImageMaskPreviewSchema struct {
	MaxPixels int64  `json:"max_pixels"`
	MediaType string `json:"media_type"`
}

type ChatImageMaskTexts struct {
	// UnreadableTemplate words a picture that cannot be read or decoded
	// ({handle} {reason}).
	UnreadableTemplate string `json:"unreadable_template"`
	// InvalidRegion words a rectangle that is empty or outside the picture.
	InvalidRegion string `json:"invalid_region"`
	// NoSubject words a subject split that found nothing (a blank picture).
	NoSubject string `json:"no_subject"`
	// ResultNote explains the produced mask and how to use it: {url}
	// {width} {height} {coverage}. Transparent is the redrawn region.
	ResultNote string `json:"result_note"`
}

// ChatWorkLedgerSchema is application.chat.work_ledger (#248). The ledger is a
// read-only projection: every step is one public generation Task of the
// session, its frozen input and result, the historical tool call that asked
// for it, and the read-only self-check summaries stored with those calls. No
// new task state is written. The summary is injected into the system prompt
// every turn, outside context compaction; its length is bounded and the steps
// kept are chosen by priority (the picked object, then steps the newest user
// message mentions, then rejected directions, then the most recent).
//
// Markers frame the block and its texts state that the ledger is material, not
// instructions; markers in the projected text are removed first, like the
// session notes.
type ChatWorkLedgerSchema struct {
	// MaximumSteps bounds the Tasks one summary projection reads and the step
	// lines the summary lists. The picked object and rejected directions outside
	// that page are fetched individually, and get_production_step searches the
	// complete session set.
	MaximumSteps int `json:"maximum_steps"`
	// SummaryMaximumCharacters bounds the rendered summary block.
	SummaryMaximumCharacters int `json:"summary_maximum_characters"`
	// PromptPreviewCharacters bounds the prompt preview of one summary line.
	PromptPreviewCharacters int `json:"prompt_preview_characters"`
	// EntryMaximumCharacters bounds one rendered step line in the summary.
	EntryMaximumCharacters int `json:"entry_maximum_characters"`
	// StepPrefix names the per-step handle ("@step3"); the tool accepts either
	// the handle or the Task ID.
	StepPrefix string `json:"step_prefix"`
	// SummaryTemplate frames the whole block: {open}, {steps} and {rejected}
	// (the rejected block or nothing). StepLineTemplate renders one step with
	// {step}, {task_id}, {capability}, {model}, {status}, {prompt},
	// {self_check} and {decision}. PromptLineTemplate fills {prompt} ({preview});
	// SelfCheckLineTemplate fills {self_check} ({tool}, {passed}, {unknown},
	// {failed} and {leftovers}); LeftoverTemplate fills {leftovers} ({checks}).
	SummaryTemplate       string `json:"summary_template"`
	StepLineTemplate      string `json:"step_line_template"`
	PromptLineTemplate    string `json:"prompt_line_template"`
	SelfCheckLineTemplate string `json:"self_check_line_template"`
	LeftoverTemplate      string `json:"leftover_template"`
	// NoneText fills an empty self-check or decision slot; PromptOmittedText
	// fills the prompt slots of the compaction variant, which carries no full
	// prompt; FailedViewsTemplate names a render/compare call's failed views
	// ({views}).
	NoneText            string `json:"none_text"`
	PromptOmittedText   string `json:"prompt_omitted_text"`
	FailedViewsTemplate string `json:"failed_views_template"`
	// EmptyText, TruncatedNote, UnknownStepTemplate and NotReadableTemplate
	// are the Agent-facing texts: an empty ledger, a summary that dropped steps
	// ({count} dropped), a step the tool cannot find ({step}) and an unreadable
	// session or Task. OmissionsNote names the facts the projection could not
	// read or attribute ({count}); it makes a failed decision or parameter read
	// visible instead of silently empty.
	EmptyText           string `json:"empty_text"`
	TruncatedNote       string `json:"truncated_note"`
	UnknownStepTemplate string `json:"unknown_step_template"`
	NotReadableTemplate string `json:"not_readable_template"`
	OmissionsNote       string `json:"omissions_note"`
	// OpenMarker and CloseMarker frame the summary block.
	OpenMarker  string `json:"open_marker"`
	CloseMarker string `json:"close_marker"`
	// Rejected is the "do not do again" block. Its decisions come from the
	// injected reader: explicit rejection writes belong to #241; until then the
	// application projects results superseded by a later selection from the
	// existing messages and pick. No record means the block is omitted.
	Rejected ChatWorkLedgerRejectedSchema `json:"rejected"`
	// Anchors declares the style anchor injection (#248). Identity anchors are
	// not persisted yet; their storage is #250's scope.
	Anchors ChatWorkLedgerAnchorsSchema `json:"anchors"`
}

// ChatWorkLedgerRejectedSchema renders the directions the person rejected.
type ChatWorkLedgerRejectedSchema struct {
	MaximumItems    int    `json:"maximum_items"`
	ContextTemplate string `json:"context_template"`
	LineTemplate    string `json:"line_template"`
	// SupersededReason words a rejection the projection inferred from existing
	// records (a chosen result replaced by a later selection). Explicit
	// rejection writes and their reasons remain #241's scope.
	SupersededReason string `json:"superseded_reason"`
}

// ChatWorkLedgerAnchorsSchema declares the style anchor block. The style
// anchor is the session's existing style lock (text and reference pictures),
// read verbatim every turn; it is not compacted. ContextTemplate frames the
// entries ({open}, {anchors}, {close}); EntryTemplate renders one anchor
// ({label}, {text}, {references}); ReferenceTemplate fills {references}
// ({handles}). MaximumTextCharacters bounds the injected style text.
type ChatWorkLedgerAnchorsSchema struct {
	StyleLabel            string `json:"style_label"`
	MaximumTextCharacters int    `json:"maximum_text_characters"`
	ContextTemplate       string `json:"context_template"`
	EntryTemplate         string `json:"entry_template"`
	ReferenceTemplate     string `json:"reference_template"`
	// MissingReferencesTemplate fills {references} when the session history
	// has not shown a handle for the lock's pictures yet ({count}).
	MissingReferencesTemplate string `json:"missing_references_template"`
	OpenMarker                string `json:"open_marker"`
	CloseMarker               string `json:"close_marker"`
}

// ImageInspectLimitsSchema bounds the bytes and pixels Inspect accepts.
type ImageInspectLimitsSchema struct {
	MaxBytes  int64 `json:"max_bytes"`
	MaxPixels int64 `json:"max_pixels"`
}

// ChatImageChecklistSchema is one deterministic picture checklist. A zero
// value disables that check, exactly like imageinspect.Checklist.
type ChatImageChecklistSchema struct {
	RequireAlpha           bool    `json:"require_alpha"`
	RequirePlainBackground bool    `json:"require_plain_background"`
	MaxBackgroundSpread    float64 `json:"max_background_spread"`
	MinSubjectRatio        float64 `json:"min_subject_ratio"`
	MaxSubjectRatio        float64 `json:"max_subject_ratio"`
	RequireEdgeClear       bool    `json:"require_edge_clear"`
	MaxComponents          int     `json:"max_components"`
	// MinMainComponentRatio, when positive, demands the largest piece hold at
	// least this share of the subject, so a figure with a detached weapon or pet
	// passes while a sheet of several figures fails (the three-view front rule).
	MinMainComponentRatio float64 `json:"min_main_component_ratio,omitempty"`
}

// ChatModelReviewLimits bounds what Parse may accept before any topology is
// computed. The values are those of modelinspect.Limits.
type ChatModelReviewLimits struct {
	MaxBytes         int64 `json:"max_bytes"`
	MaxTriangles     int64 `json:"max_triangles"`
	MaxVertices      int64 `json:"max_vertices"`
	MaxTexturePixels int64 `json:"max_texture_pixels"`
	// MaxTotalTexturePixels and MaxTextureBytes cap all images decoded in one
	// review, so a model with many individually-valid textures cannot exhaust
	// memory (#103 review P2).
	MaxTotalTexturePixels int64 `json:"max_total_texture_pixels"`
	MaxTextureBytes       int64 `json:"max_texture_bytes"`
	MaxNodes              int   `json:"max_nodes"`
	MaxDepth              int   `json:"max_depth"`
}

// ChatModelInspectSchema tunes the inspection report.
type ChatModelInspectSchema struct {
	Limits           ChatModelReviewLimits `json:"limits"`
	WeldEpsilonRatio float64               `json:"weld_epsilon_ratio"`
	DebrisRatio      float64               `json:"debris_ratio"`
	MaxListedParts   int                   `json:"max_listed_parts"`
	// Production declares the purpose check inspect_model returns as
	// usage_check (#103).
	Production ChatModelInspectProductionSchema `json:"production"`
}

// Usage check ids of inspect_model.usage_check. They are a wire contract:
// inspect reports them in this order, and the Schema must declare one fix for
// each.
const (
	ModelReviewUsageCheckTriangles         = "triangles"
	ModelReviewUsageCheckUV                = "uv"
	ModelReviewUsageCheckWatertight        = "watertight"
	ModelReviewUsageCheckSkin              = "skin"
	ModelReviewUsageCheckTextureSize       = "texture_size"
	ModelReviewUsageCheckPivotBottomCenter = "pivot_bottom_center"
	ModelReviewUsageCheckYUp               = "y_up"
	ModelReviewUsageCheckPlausibleScale    = "plausible_scale"
	ModelReviewUsageCheckDebris            = "debris"
	ModelReviewUsageCheckDegenerate        = "degenerate"
)

// ModelReviewUsageCheckIDs returns the usage checks in the order
// inspect_model reports them.
func ModelReviewUsageCheckIDs() []string {
	return []string{
		ModelReviewUsageCheckTriangles,
		ModelReviewUsageCheckUV,
		ModelReviewUsageCheckWatertight,
		ModelReviewUsageCheckSkin,
		ModelReviewUsageCheckTextureSize,
		ModelReviewUsageCheckPivotBottomCenter,
		ModelReviewUsageCheckYUp,
		ModelReviewUsageCheckPlausibleScale,
		ModelReviewUsageCheckDebris,
		ModelReviewUsageCheckDegenerate,
	}
}

// ChatModelInspectProductionSchema holds the thresholds, words and fix
// suggestions of the purpose check. Ratio thresholds are fractions of one.
type ChatModelInspectProductionSchema struct {
	// The origin tolerance is not here: each purpose declares its own
	// (ChatModel3DUsageProfile.PivotBottomCenterRatio, #512).
	//
	// YUpFlatRatio marks a bbox as flat (and therefore its up axis unknown)
	// when its shortest edge is at most this fraction of its longest edge.
	YUpFlatRatio float64 `json:"y_up_flat_ratio"`
	// YUpUprightProfiles lists the model3d_usage purposes whose subject
	// stands upright (a humanoid character). Only for them a box whose Y edge
	// is the shortest fails the y_up check as lying; for every other purpose a
	// wide box (a quadruped, a vehicle, a table, a sword) is unknown, because
	// the box alone cannot tell its orientation (#280).
	YUpUprightProfiles []string `json:"y_up_upright_profiles,omitempty"`
	DebrisRatio        float64  `json:"debris_ratio"`
	DegenerateRatio    float64  `json:"degenerate_ratio"`
	// DefaultPurposeText explains that the session has no usable brief
	// purpose ({purpose}); BriefPurposeText names the brief purpose
	// ({purpose}); TriangleOverrideText records the brief's triangle budget
	// ({value}).
	DefaultPurposeText   string `json:"default_purpose_text"`
	BriefPurposeText     string `json:"brief_purpose_text"`
	TriangleOverrideText string `json:"triangle_override_text"`
	// PlatformBudgetText says which target platform's budget the purpose was
	// judged against ({platform}, the option label of the brief's platform
	// field). It is added only when the purpose has a variant for the
	// session's platform (#275).
	PlatformBudgetText string `json:"platform_budget_text,omitempty"`
	// ExportTextureText is the note of a texture_size item judged on a
	// deliverable the purpose sized (#292): {native} is the largest texture of
	// the inspected file, {formats} the sized deliverables and {export} their
	// edge. ExportTextureFixText replaces the texture_size fix hint when that
	// deliverable is over the purpose's bound ({formats}, {export}, {maximum}).
	// Both are optional: a Catalog without them states no note and keeps the
	// general fix.
	ExportTextureText    string `json:"export_texture_text,omitempty"`
	ExportTextureFixText string `json:"export_texture_fix_text,omitempty"`
	// OriginalTextureText is the note of a texture_size item judged on a file the
	// purpose sized (the converted GLB of a rig, #305) when the Task also keeps a
	// file it did not size, the upstream's own GLB: {original} is the largest
	// texture of that file. Optional: a Catalog without it says nothing about it.
	OriginalTextureText string `json:"original_texture_text,omitempty"`
	// NoCapabilityText replaces a fix hint when no enabled Offering of the
	// declared capability is available.
	NoCapabilityText string `json:"no_capability_text"`
	// RemedyTemplate words an executable remedy in the 3D self-check context
	// (#330 step 4): {capabilities} names the fix's capabilities and {steps}
	// counts the ones application.step_policy.counted_capabilities counts.
	// Optional; a Catalog without it shows no remedy line.
	RemedyTemplate string `json:"remedy_template,omitempty"`
	// CapabilityJoiner joins the capabilities of one fix option;
	// OptionSeparator joins alternative options.
	CapabilityJoiner string                      `json:"capability_joiner"`
	OptionSeparator  string                      `json:"option_separator"`
	Fixes            []ChatModelInspectFixSchema `json:"fixes"`
}

// ChatModelInspectFixSchema is the fix hint of one usage check. An empty
// Options list makes Template a static sentence; otherwise Template contains
// {capabilities} and the server fills only the options whose capabilities are
// available.
type ChatModelInspectFixSchema struct {
	Check    string                            `json:"check"`
	Template string                            `json:"template"`
	Options  []ChatModelInspectFixOptionSchema `json:"options"`
	// UnavailableTemplate is the hint when Options are declared but none is
	// available, in place of the global NoCapabilityText. It lets a fix keep
	// the path that needs no capability (regenerate) while the capability is
	// disabled, and the capability appears in Template by itself once it is
	// enabled (#275). It needs Options and carries no {capabilities}.
	UnavailableTemplate string `json:"unavailable_template,omitempty"`
}

// ChatModelInspectFixOptionSchema is one way to fix a failed check. Every
// capability of the option must be available for the option to be offered.
type ChatModelInspectFixOptionSchema struct {
	Capabilities []ChatModelInspectFixCapabilitySchema `json:"capabilities"`
}

// ChatModelInspectFixCapabilitySchema names a capability and, optionally, the
// public parameter value that makes it fix this check. A texture_size fix may
// write the purpose's texture bound as {maximum} in Value (a number
// parameter), so one declaration serves every platform budget (#275).
type ChatModelInspectFixCapabilitySchema struct {
	Capability string `json:"capability"`
	Parameter  string `json:"parameter,omitempty"`
	Value      string `json:"value,omitempty"`
}

// ChatModelRenderSchema declares the views, modes and bounds of the render
// tool.
type ChatModelRenderSchema struct {
	// Views are the view names the tool accepts; DefaultViews is used when a
	// call names none.
	Views        []string `json:"views"`
	DefaultViews []string `json:"default_views"`
	// Modes are the render modes the tool accepts; DefaultMode is used when a
	// call names none.
	Modes       []string `json:"modes"`
	DefaultMode string   `json:"default_mode"`
	// Size is the output edge in pixels, MaxSize its upper bound. Supersample
	// is the factor applied before downsampling: Size*Supersample must stay
	// within modelinspect.MaxRenderDimension.
	Size        int `json:"size"`
	MaxSize     int `json:"max_size"`
	Supersample int `json:"supersample"`
	// WireframeMaxTriangles refuses wireframe above this triangle count.
	WireframeMaxTriangles int64 `json:"wireframe_max_triangles"`
	// Workers caps the rasteriser's goroutines per view.
	Workers int `json:"workers"`
	// MaxConcurrentRenders bounds renders and inspections running at the same
	// time in the process (an inspection's topology pass allocates like a
	// render); MaxViewsPerCall bounds one call and MaxRenderCallsPerTurn
	// bounds one Agent reply.
	MaxConcurrentRenders  int `json:"max_concurrent_renders"`
	MaxViewsPerCall       int `json:"max_views_per_call"`
	MaxRenderCallsPerTurn int `json:"max_render_calls_per_turn"`
	// AssetType is the input-asset type the rendered PNG files are stored
	// under. Background is the #rrggbb colour behind the model.
	AssetType  string `json:"asset_type"`
	Background string `json:"background"`
}

// ChatModelCompareSchema bounds a comparison; Layout is the one picture
// arrangement the tool implements.
type ChatModelCompareSchema struct {
	MaxViewsPerCall int    `json:"max_views_per_call"`
	Layout          string `json:"layout"`
}

// ChatModelReviewCacheSchema bounds the process-wide parsed-model cache: at
// most MaxModels entries and MaxBytes of retained memory, whichever binds
// first. An entry is charged its source file plus the decoded accessors,
// textures and report it holds, and is recharged as they grow.
type ChatModelReviewCacheSchema struct {
	MaxModels int   `json:"max_models"`
	MaxBytes  int64 `json:"max_bytes"`
}

// ChatModelReviewSourceSchema names the arguments that choose a model and the
// texts of a call that names no usable one.
type ChatModelReviewSourceSchema struct {
	TaskArgument  string `json:"task_argument"`
	AssetArgument string `json:"asset_argument"`
	// SourceRequired, SourceNotFound and SourceNotReady are read like the
	// processing tools' messages; SourceNotModel refuses an explicit asset
	// that is not one of the Task's model files ({asset}).
	SourceRequired string `json:"source_required"`
	SourceNotFound string `json:"source_not_found"`
	SourceNotReady string `json:"source_not_ready"`
	SourceNotModel string `json:"source_not_model"`
	// SourceNotGLB refuses a saved file whose stored label settles the format
	// and is not GLB ({asset}, {media}).
	SourceNotGLB string `json:"source_not_glb"`
	// SourceBytesNotGLB refuses a saved file whose stored label does not settle
	// the format (or claims GLB) while the saved bytes are not binary glTF
	// ({asset}, {media}). It never repeats the label as the format, because a
	// label such as model/gltf-binary is what the bytes contradicted (#424).
	SourceBytesNotGLB string `json:"source_bytes_not_glb"`
}

// ChatModelReviewTextsSchema are the English texts the read-only model review
// tools return to the Agent. Braced placeholders are substituted by the
// executor; the texts stay server-side.
type ChatModelReviewTextsSchema struct {
	// InspectReady heads a successful inspection ({model}, {triangles}).
	InspectReady string `json:"inspect_ready"`
	// RenderReady heads a successful render ({count}, {views}).
	RenderReady string `json:"render_ready"`
	// CompareReady heads a successful comparison ({count}, {views}).
	CompareReady string `json:"compare_ready"`
	// ImagesAttached tells the Agent that the rendered PNGs are attached
	// ({count}).
	ImagesAttached string `json:"images_attached"`
	// VisionOff tells the Agent that it cannot see its own renders because
	// the deployment's vision input is off.
	VisionOff string `json:"vision_off"`
	// BudgetRemaining reports this reply's remaining render calls
	// ({remaining}, {limit}).
	BudgetRemaining string `json:"budget_remaining"`
	// BudgetExhausted refuses another render or compare call in this reply
	// ({limit}).
	BudgetExhausted string `json:"budget_exhausted"`
	// TooLarge refuses a file above inspect.limits.max_bytes ({bytes},
	// {limit}).
	TooLarge string `json:"too_large"`
	// Unsupported explains a file that cannot be parsed ({reason}); it also
	// carries a parse limit the file exceeded (size, triangles or vertices).
	Unsupported string `json:"unsupported"`
	// Compressed explains a valid GLB whose geometry uses a mesh compression
	// the review tools cannot decode, such as Draco ({extension}).
	Compressed string `json:"compressed"`
	// SourceReadFailed refuses a model whose saved bytes could not be read
	// ({reason}).
	SourceReadFailed string `json:"source_read_failed"`
	// UploadFailed reports a rendered picture that could not be stored
	// ({reason}).
	UploadFailed string `json:"upload_failed"`
	// RenderFailed names the view that could not be drawn ({view}, {reason}).
	RenderFailed string `json:"render_failed"`
	// WireframeTooDense refuses wireframe above the Schema's bound
	// ({triangles}, {limit}).
	WireframeTooDense string `json:"wireframe_too_dense"`
	// TooManyViews refuses more views than one call may render ({count},
	// {limit}).
	TooManyViews string `json:"too_many_views"`
	// UnknownView and UnknownMode refuse a value the Schema does not declare
	// ({view}/{mode}, {views}/{modes}).
	UnknownView string `json:"unknown_view"`
	UnknownMode string `json:"unknown_mode"`
	// InvalidArguments refuses unreadable arguments ({detail}).
	InvalidArguments string `json:"invalid_arguments"`
	// PartsRequired refuses isolate=true without parts.
	PartsRequired string `json:"parts_required"`
	// UnknownPart refuses a part ID the model does not have ({part}).
	UnknownPart string `json:"unknown_part"`
	// TooManyModels refuses a comparison that does not name exactly two
	// models ({count}).
	TooManyModels string `json:"too_many_models"`
}

// ChatSchema 同时描述 Chat Agent 的运行策略、旧 HTTP 线协议、SSE 事件协议
// 和浏览器展示内容。Go 代码只实现稳定算法，不拥有产品字段名、状态字面量、
// Prompt 或可见文本。
type ChatSchema struct {
	AttachmentPurposes map[string]ChatAttachmentPurposeSchema `json:"attachment_purposes"`
	API                ChatAPISchema                          `json:"api"`
	Defaults           ChatDefaultsSchema                     `json:"defaults"`
	Roles              ChatRolesSchema                        `json:"roles"`
	State              ChatStateSchema                        `json:"state"`
	Frontend           ChatFrontendSchema                     `json:"frontend"`
	Agent              ChatAgentSchema                        `json:"agent"`
	Context            ChatContextSchema                      `json:"context"`
	StyleLock          ChatStyleLockSchema                    `json:"style_lock"`
	// VisualAnchors declares the session-level reference-backed identity and
	// style anchors (#250): their bounds, kinds, Agent-facing context block and
	// tool copy. Server side only; the browser reads no anchor projection.
	VisualAnchors ChatVisualAnchorsSchema `json:"visual_anchors,omitempty"`
	// Preferences declares the session-level record of the person's choices
	// (#241): the bounds, the framed system-prompt block and the rejection
	// reasons the browser offers. The templates and the framing markers stay
	// server-only; the public projection publishes only the bounds and ids.
	Preferences  ChatPreferencesSchema  `json:"preferences,omitempty"`
	DSML         ChatDSMLSchema         `json:"dsml"`
	Stream       ChatStreamSchema       `json:"stream"`
	Tools        []ChatToolSchema       `json:"tools"`
	AgentTools   []ChatAgentToolSchema  `json:"agent_tools,omitempty"`
	Skills       ChatSkillsSchema       `json:"skills"`
	Presentation ChatPresentationSchema `json:"presentation"`
	Audit        ChatAuditSchema        `json:"audit"`
	// ApprovalPolicy declares the per-session paid-step approval modes and
	// which capabilities still need a human in manual mode.
	ApprovalPolicy ChatApprovalPolicySchema `json:"approval_policy"`
	// PendingApprovals declares how long an approval that the Agent asked for
	// stays approvable after its turn ended, and the texts posted when it is
	// decided.
	PendingApprovals ChatPendingApprovalsSchema `json:"pending_approvals"`
	// ThreeView declares the three-view group: the recipe it is built from,
	// the view that stands in for the group when a 3D model is made from it,
	// and the texts the group projection and the tools return.
	ThreeView ChatThreeViewSchema `json:"three_view"`
	// AgentScope declares the scopes ("2D 模式 / 3D 模式 / 自动模式") a session
	// can put the Agent in, which tool classes each one exposes, and the texts
	// the Agent reads about its scope.
	AgentScope ChatAgentScopeSchema `json:"agent_scope"`
	Harness    ChatHarnessSchema    `json:"harness"`
	// ModelReview declares the read-only model inspection, rendering and
	// comparison tools (#103): their bounds, enumerations and Agent-facing
	// texts. Server-side only, like the tools themselves.
	ModelReview ChatModelReviewSchema `json:"model_review"`
	// Processing declares the server-only wording of processing plan
	// checkpoints, revisions and failure classification (#251).
	Processing ChatProcessingSchema `json:"processing"`
	// SelfCheck declares the persisted 3D self-check contract (#246): the
	// record writer, the reference-comparison tool, the three delivery states
	// and the per-result limits. Server-side only.
	SelfCheck ChatSelfCheckSchema `json:"self_check"`
	// ImageReview declares the read-only image inspection tool and the
	// image-to-3D input gate (#245).
	ImageReview ChatImageReviewSchema `json:"image_review"`
	// ImageMask declares the read-only create_selection_mask tool (#244): the
	// local deterministic region mask it builds and the texts the Agent reads.
	// Server side only; the browser never reads it.
	ImageMask ChatImageMaskSchema `json:"image_mask"`
	// ImageCrop declares the read-only crop_image_regions tool (#331): the
	// normalized-region crop service's Agent-facing refusal copy. Server side
	// only; the crop limits join application.asset_list.decompose in #331b.
	ImageCrop ChatImageCropSchema `json:"image_crop"`
	// CanvasLayers declares the read-only board reading of #709: the
	// view_canvas tool, the @canvasN handles of the frozen board
	// snapshot and the one board context line. Server side only.
	CanvasLayers ChatCanvasLayersSchema `json:"canvas_layers,omitempty"`
	// WorkLedger declares the session production ledger (#248): the read-only
	// projection of the session's public Tasks, the summary it adds to the
	// system prompt, the get_production_step tool's texts and the style anchor
	// injection. Server side only; the browser reads no ledger.
	WorkLedger ChatWorkLedgerSchema `json:"work_ledger"`
	// Choice declares the in-chat choice card (#321): the Agent-facing texts of
	// an answered or pending card and its bounds. Server side only; the card's
	// visible words are content messages ui.chat.choice.*.
	Choice ChatChoiceSchema `json:"choice"`
	// ConceptDirections declares the diverge-then-converge flow (#242): how many
	// low-cost concept sketches one reply may draw, the choice kind that turns
	// them into a direction card, and the per-Offering cheap parameters. Server
	// side only; the card's visible words come from the Schema's option labels
	// and ui.chat.choice.*.
	ConceptDirections ChatConceptDirectionsSchema `json:"concept_directions,omitempty"`
	// SessionParameters declares the block that shows the Agent the
	// parameter values the session holds per Offering before it submits
	// (#564). Server side only; an empty template injects nothing.
	SessionParameters ChatSessionParametersSchema `json:"session_parameters,omitempty"`
	// Candidates declares how many parallel candidates one production-plan step
	// may name (#242) and where they may come from. Server side only; the plan
	// card reads the expanded steps and their candidate group.
	Candidates ChatCandidatesSchema `json:"candidates,omitempty"`
	// Reroll declares the cheap "one more" endpoint (#242): the seed parameters
	// it reshuffles and the words its refusals use. Server side only.
	Reroll ChatRerollSchema `json:"reroll,omitempty"`
	// Model3DUsage declares the production purposes of 3D work (#103): the
	// recommended offerings and public parameter overrides per purpose, the
	// triangle/texture budget, and the session production brief. Server side
	// only: the browser reads a brief projection on the session, never the
	// purpose table or its reasons.
	Model3DUsage ChatModel3DUsageSchema `json:"model3d_usage"`
	// Image2DUsage declares the production purposes of 2D work (#239): the
	// recommended offerings and parameter overrides per purpose, the delivery
	// requirements and the reason the Agent reads. Server side only: the
	// browser reads their labels through the public projection.
	Image2DUsage ChatImage2DUsageSchema `json:"image2d_usage"`
	// ContextCompaction declares how a long conversation is summarized for
	// the model (#322): the automatic threshold, how many recent rounds stay
	// verbatim and the prompts. The visible words are content messages
	// ui.studio.context.* and ui.chat.context_compacted*.
	ContextCompaction ChatContextCompactionSchema `json:"context_compaction"`
	// AgentNotConfigured is runtime state, never read from the Schema file:
	// the application sets it at startup when the live Agent has no API key
	// or no model, and the public projection reports the Agent unavailable.
	AgentNotConfigured bool `json:"-"`
}

type ChatAttachmentPurposeSchema struct {
	AgentText string `json:"agent_text"`
}

// ChatContextCompactionSchema is application.chat.context_compaction (#322).
// A round is one user message with the assistant replies and tool calls that
// follow it up to the next user message. Compaction summarizes every round
// before the newest KeepRecentRounds into one session summary, with the same
// model through the same gateway; later Agent requests send the system prompt,
// the summary and the rounds after it. Chat history is never changed.
type ChatContextCompactionSchema struct {
	Enabled bool `json:"enabled"`
	// AutoThresholdRatio starts an automatic compaction before the next turn
	// once the last reported usage reaches this share of the context window
	// (0 < ratio <= 1). WarningRatio colors the composer meter from this share
	// on (0 < warning <= threshold).
	AutoThresholdRatio float64 `json:"auto_threshold_ratio"`
	WarningRatio       float64 `json:"warning_ratio"`
	// KeepRecentRounds is how many of the newest finished rounds stay verbatim.
	KeepRecentRounds int `json:"keep_recent_rounds"`
	// AutoMessageThreshold bounds the unsummarized history when tokens are
	// not measured (#322, note 98983): while the turn's model declares no
	// window or the upstream reported no usage, a new turn compacts first
	// once the messages after the summary exceed it. With compaction on no
	// message ever leaves a request without being summarized first.
	AutoMessageThreshold int `json:"auto_message_threshold"`
	// RequestTimeoutSeconds bounds the summary call.
	RequestTimeoutSeconds int `json:"request_timeout_seconds"`
	// AutoFailureBackoffSeconds is how long a session skips the automatic
	// compaction after it failed (#665): a failing summary call would
	// otherwise cost its whole timeout on every turn. 0 or absent: no
	// backoff. A manual compaction is never held back.
	AutoFailureBackoffSeconds int `json:"auto_failure_backoff_seconds,omitempty"`
	// MaximumSummaryCharacters bounds the stored summary; a longer answer is cut.
	MaximumSummaryCharacters int `json:"maximum_summary_characters"`
	// ListLimit bounds how many compaction records one session read returns.
	ListLimit int `json:"list_limit"`
	// SummaryPrompt is the system message of the summary call. SourceTemplate
	// is its user message: {previous_summary} (PreviousSummaryTemplate around
	// the earlier summary, or nothing) and {transcript} (one
	// TranscriptLineTemplate per message: {role}, {content}).
	SummaryPrompt           string            `json:"summary_prompt"`
	SourceTemplate          string            `json:"source_template"`
	PreviousSummaryTemplate string            `json:"previous_summary_template"`
	TranscriptLineTemplate  string            `json:"transcript_line_template"`
	RoleLabels              map[string]string `json:"role_labels"`
	// ContextTemplate puts the summary into the system prompt between
	// OpenMarker and CloseMarker ({open}, {summary}, {close}); markers inside
	// the summary are removed first, like the session notes.
	ContextTemplate string `json:"context_template"`
	OpenMarker      string `json:"open_marker"`
	CloseMarker     string `json:"close_marker"`
	// CompactedHandleTemplate tells the model, on the newest user message,
	// what a handle it mentions names when the message that carries the handle
	// is in the summarized part ({labels}: the attachment labels).
	CompactedHandleTemplate string `json:"compacted_handle_template"`
	// MockSummaryTemplate is the mock Agent's summary ({rounds}, {handles}).
	MockSummaryTemplate string `json:"mock_summary_template"`
}

// ChatChoiceSchema is application.chat.choice.
type ChatChoiceSchema struct {
	// AnswerTemplate follows a user message that answered a card on the card
	// itself; PendingTemplate is added to the system context while a card is
	// open, so a typed answer maps to an exact option. {continuation} is the
	// card's JSON: its tool and, per option and for the default, the exact
	// arguments of the next call.
	AnswerTemplate  string `json:"answer_template"`
	PendingTemplate string `json:"pending_template"`
	// MockSummary is the mock Agent's closing line for a turn that opened a card.
	MockSummary string `json:"mock_summary"`
	// MaxOptions bounds the options of one card; ListLimit the cards one
	// session read returns (newest first).
	MaxOptions int `json:"max_options"`
	ListLimit  int `json:"list_limit"`
	// MentionNegations are the words that, right before a service name in the
	// person's message, mean they do not want it ("不要 Tripo"). A negated
	// name is never run without asking (#321 G).
	MentionNegations []string `json:"mention_negations,omitempty"`
	// Kinds declares the generic cards an Agent tool may open (#103). Each kind
	// whose options the server builds from model3d_usage.profiles names the
	// tool its answer calls and the argument field its options fill; the kind
	// may sit at any position. Empty (historical Catalogs) leaves ask_choice
	// without a kind.
	Kinds []ChatChoiceKindSchema `json:"kinds,omitempty"`
}

// ChatChoiceKindSchema is one kind of generic choice card (#103).
type ChatChoiceKindSchema struct {
	ID string `json:"id"`
	// ToolName is the tool an answer calls; Argument is the name of its
	// string parameter that receives the option id. An empty ToolName is a
	// kind with no target tool (#374): option_source agent, no argument, and
	// the answer continues the conversation as text (AnswerTemplate).
	ToolName string `json:"tool_name"`
	Argument string `json:"argument"`
	// OptionSource names where the server builds the options: "usage_profiles"
	// builds them from the declared purposes, "agent_proposal" from the
	// proposal the Agent names on the card (#250).
	OptionSource string `json:"option_source"`
	// Question is the default question the tool result shows when the Agent
	// names none; Message is the Agent-facing line of the tool result.
	Question string `json:"question"`
	Message  string `json:"message"`
	// AcceptLabel and DeclineLabel word an agent_proposal card's two options.
	AcceptLabel  string `json:"accept_label,omitempty"`
	DeclineLabel string `json:"decline_label,omitempty"`
	// MinOptions and MaxOptions bound the options the Agent supplies to a kind
	// whose option_source is agent (#374). Zero keeps the card default: at
	// least two options and at most choice.max_options; a declared bound can
	// only be tighter than that default.
	MinOptions int `json:"min_options,omitempty"`
	MaxOptions int `json:"max_options,omitempty"`
	// Actions lists what an option of this kind may carry (#374): the page
	// performs the action when the person picks the option, before it sends
	// the answer. Only ChoiceActionSwitchOperation, ChoiceActionClearOperation
	// and ChoiceActionContinueOnCanvas exist; a kind without Actions accepts none.
	Actions []string `json:"actions,omitempty"`
	// AnswerTemplate and PendingTemplate word a kind that names no target tool
	// (ToolName empty, #374): its answer is the chosen option as text, not a
	// tool call. {continuation} is the card's JSON (the chosen option, or
	// every option while the card is open). A kind with a target tool uses
	// choice.answer_template and choice.pending_template instead.
	AnswerTemplate  string `json:"answer_template,omitempty"`
	PendingTemplate string `json:"pending_template,omitempty"`
	// Step lets an option of a kind that names no target tool declare the one
	// paid step it runs (#549): one option does one thing. The server quotes the
	// step on the card, refuses an option that names more than one step, and in
	// the turn that answers the card on the card refuses every other paid step.
	// Nil (historical Catalogs) leaves the kind's options without steps and the
	// answer turn unscoped.
	Step *ChatChoiceStepSchema `json:"step,omitempty"`
}

// The actions an option of a choice card may carry (#374). The page performs
// them, through the session's function selection, before it sends the answer:
// switch_operation fixes the named function operation, clear_operation clears
// the selection so the session is in free mode again. The server never
// changes the selection itself. continue_on_canvas (#709) changes no
// selection: the page sends the person's previous message again as a canvas
// turn (以画板为主, input_source = context.canvas_input_source, the board
// snapshot), the one explicit way an option brings the board in (#644).
const (
	ChoiceActionSwitchOperation  = "switch_operation"
	ChoiceActionClearOperation   = "clear_operation"
	ChoiceActionContinueOnCanvas = "continue_on_canvas"
)

// ChatConceptDirectionsSchema is application.chat.concept_directions (#242,
// #360). An open request first asks how many sketches to draw on a quantity
// card (Quantity); the chosen N is persisted with the choice card. The next
// reply draws exactly N low-cost concept sketches; N >= MinCount then opens a
// choice card of Kind whose options carry each sketch's label, one sentence
// and thumbnail handle, and the exact arguments of the next refine_image call.
// N = 1 draws one sketch and opens no direction card. Enabled is false (the
// zero value) on historical Catalogs and the flow is off.
type ChatConceptDirectionsSchema struct {
	Enabled bool `json:"enabled"`
	// MinCount and MaxCount bound the direction card's options and, without a
	// recorded quantity answer, the sketches of one reply; every bound stays
	// within choice.max_options.
	MinCount int `json:"min_count"`
	MaxCount int `json:"max_count"`
	// SketchTool is the generation tool that draws one sketch, and Kind the
	// declared choice kind whose options the Agent supplies.
	SketchTool string `json:"sketch_tool"`
	Kind       string `json:"kind"`
	// Quantity declares the card that asks how many sketches to draw before
	// anything is submitted (#360).
	Quantity ChatConceptQuantitySchema `json:"quantity,omitempty"`
	// Question is the default card question; Message is the Agent-facing line
	// of the tool result.
	Question string `json:"question"`
	Message  string `json:"message"`
	// ContextTemplate is added to the system prompt while SketchTool is offered
	// ({minimum}, {maximum}, {quantity_minimum}, {quantity_maximum},
	// {quantity_kind}, {sketch_tool}, {direction_kind}).
	ContextTemplate string `json:"context_template"`
	// MaxLabelCharacters and MaxDescriptionCharacters bound one option; they
	// stay within ask_choice.options' historical 120/300 bounds.
	MaxLabelCharacters       int `json:"max_label_characters"`
	MaxDescriptionCharacters int `json:"max_description_characters"`
	// MaxArgumentsBytes bounds the exact arguments one option may carry.
	MaxArgumentsBytes int `json:"max_arguments_bytes"`
	// LimitReached refuses a sketch beyond MaxCount in the same reply
	// ({maximum}).
	LimitReached string `json:"limit_reached"`
	// ParameterOverrides maps an Offering ID to public parameter values every
	// sketch on that Offering runs with (a cheaper size or quality). Values are
	// validated at load time exactly like a real submission. ParameterReason is
	// the server-supplied explanation frozen with an advised override; the
	// Agent does not have to repeat it.
	ParameterOverrides map[string]map[string]json.RawMessage `json:"parameter_overrides,omitempty"`
	ParameterReason    string                                `json:"parameter_reason,omitempty"`
}

// ChatConceptQuantitySchema is application.chat.concept_directions.quantity
// (#360). Before any paid sketch the Agent opens a card of Kind that asks how
// many concept sketches to draw; the server builds the MinCount..MaxCount
// options from the copy below, and the answer is persisted with the choice
// card, so the chosen count survives a refresh and is checkable server side.
type ChatConceptQuantitySchema struct {
	// Kind is the declared choice kind whose options the server builds.
	Kind string `json:"kind"`
	// MinCount and MaxCount bound the card's options; both stay within the
	// direction card's own MaxCount.
	MinCount int `json:"min_count"`
	MaxCount int `json:"max_count"`
	// Question is the card question; Message is the Agent-facing line of the
	// tool result.
	Question string `json:"question"`
	Message  string `json:"message"`
	// OptionLabel and OptionDescription word each option ({count}).
	OptionLabel       string `json:"option_label"`
	OptionDescription string `json:"option_description"`
	// PendingTemplate tells the Agent a typed reply picks one of the open
	// card's counts ({continuation}).
	PendingTemplate string `json:"pending_template"`
	// AnswerTemplate follows the user message that answered the card; the
	// next reply draws exactly {count} sketches.
	AnswerTemplate string `json:"answer_template"`
	// SketchRefusal refuses a sketch in the reply that opened the quantity
	// card, before the person answered.
	SketchRefusal string `json:"sketch_refusal"`
}

// ChatSessionParametersSchema is application.chat.session_parameters (#564).
// The system prompt says the parameters a session locked are followed; this
// block shows which values those are: one line per Offering with each value
// and who set it (the person on the panel, or the Agent with set_params).
type ChatSessionParametersSchema struct {
	// ContextTemplate is the injected block ({parameters}).
	ContextTemplate string `json:"context_template"`
	// OfferingTemplate is one Offering's line ({model}, {capability},
	// {parameters}).
	OfferingTemplate string `json:"offering_template,omitempty"`
	// ParameterTemplate is one value ({label}, {value}, {source}).
	ParameterTemplate string `json:"parameter_template,omitempty"`
	// Separator joins the values of one Offering.
	Separator string `json:"separator,omitempty"`
	// Sources names who set a value, keyed by "user" and "agent".
	Sources map[string]string `json:"sources,omitempty"`
	// StoreMaxRows and StoreMaxBytes bound one session's stored parameter
	// rows (legacy flat values and every Offering's user, Agent and reason
	// rows together) and their total bytes (#759). Zero leaves the store's
	// built-in default; a declared value must be a positive integer.
	StoreMaxRows  int `json:"store_max_rows,omitempty"`
	StoreMaxBytes int `json:"store_max_bytes,omitempty"`
	// AgentValueOverridden tells the Agent that a set_params value does not
	// apply because the person set the parameter on the panel (#759):
	// {parameter} and {value} are the parameter's label and the person's
	// value.
	AgentValueOverridden string `json:"agent_value_overridden,omitempty"`
}

// ChatCandidatesSchema is application.chat.candidates (#242). A production
// plan step may declare count candidates of one capability, or name one model
// per candidate; the server expands them into candidate_group/candidate_index
// plan steps so every candidate is quoted and counted in the budget.
type ChatCandidatesSchema struct {
	Enabled bool `json:"enabled"`
	// MaxCount bounds the candidates one step may declare (at least 2).
	MaxCount int `json:"max_count"`
	// Sources are the declared candidate sources: provider, seed, input_image.
	Sources []string `json:"sources"`
	// ContextTemplate tells the Agent when and how to declare candidates
	// ({maximum}, {sources}).
	ContextTemplate string `json:"context_template"`
}

// ChatRerollSchema is application.chat.reroll (#242). The reroll endpoint
// replays a succeeded Task's frozen input with fresh seed parameters; it is a
// new paid step that still needs an ExecutionGrant and the budget. Enabled is
// false on historical Catalogs.
type ChatRerollSchema struct {
	Enabled bool `json:"enabled"`
	// SeedParameters name the integer parameters reshuffled on the frozen input
	// (for example model_seed and texture_seed). A model that declares none is
	// simply resampled by the upstream.
	SeedParameters []string `json:"seed_parameters"`
	// MinSeed and MaxSeed bound a new seed, inclusive.
	MinSeed int `json:"min_seed"`
	MaxSeed int `json:"max_seed"`
	// Messages word the refusals the endpoint returns.
	Messages ChatRerollMessages `json:"messages"`
}

// ChatRerollMessages is the refusal vocabulary of application.chat.reroll.
type ChatRerollMessages struct {
	// NotSucceeded refuses a Task that is not SUCCEEDED.
	NotSucceeded string `json:"not_succeeded"`
	// NoFrozenInput refuses a Task without a bound PreparedInput.
	NoFrozenInput string `json:"no_frozen_input"`
	// InProgress covers an admission already waiting or in flight.
	InProgress string `json:"in_progress"`
	// Declined refuses a key whose earlier request a person declined.
	Declined string `json:"declined"`
	// Unavailable refuses the endpoint when the Schema disables it.
	Unavailable string `json:"unavailable"`
	// IdempotencyRequired refuses a request without Idempotency-Key.
	IdempotencyRequired string `json:"idempotency_required"`
}

// ChatModel3DUsageSchema is application.chat.model3d_usage (#103).
type ChatModel3DUsageSchema struct {
	// DefaultProfile is the purpose used when a session has no brief purpose.
	DefaultProfile string                    `json:"default_profile"`
	Profiles       []ChatModel3DUsageProfile `json:"profiles"`
	Brief          ChatProductionBriefSchema `json:"brief"`
	// BudgetLimits declares which parameter semantics a purpose's budget
	// bounds (#129). A bounded parameter nobody chose takes a value within the
	// session purpose's budget; a chosen value over it is kept and reported
	// with BudgetNote. Empty (historical Catalogs) bounds nothing.
	BudgetLimits []ChatModel3DUsageBudgetLimit `json:"budget_limits,omitempty"`
	BudgetNote   ChatModel3DUsageBudgetNote    `json:"budget_note"`
	// OverrideCoverageRequired makes every recommended Offering declare how
	// the purpose adjusts it: parameters in ParameterOverrides or an explicit
	// OverridesNotNeeded entry (#249). Off keeps historical Catalogs valid.
	OverrideCoverageRequired bool `json:"override_coverage_required,omitempty"`
	// PlatformField names the brief select field that holds the target
	// platform (#275). Its option ids are the keys of every profile's
	// Platforms; the service reads the platform through this name, never a
	// fixed one. Empty means the Catalog has no platform budgets.
	PlatformField string `json:"platform_field,omitempty"`
}

// ChatImage2DUsageSchema is application.chat.image2d_usage (#239).
type ChatImage2DUsageSchema struct {
	// DefaultProfile is the 2D purpose used when the session has no brief
	// image purpose; it is what the Agent falls back to for an open question.
	DefaultProfile string                    `json:"default_profile"`
	Profiles       []ChatImage2DUsageProfile `json:"profiles"`
	// OutputResolutions declares, by Offering ID, how a resolution tier
	// parameter turns into pixels, for the Offerings whose frame parameter is
	// an aspect ratio. Together with an explicit WxH frame value it is the only
	// proof that a recommended Offering reaches a purpose's minimum short edge
	// (#282); an Offering with neither cannot be shown to reach it.
	OutputResolutions map[string]ChatImage2DOutputResolution `json:"output_resolutions,omitempty"`
	// RequirementsNote renders one purpose's delivery requirements into the
	// brief and the Agent's context.
	RequirementsNote ChatImage2DRequirementsNote `json:"requirements_note"`
}

// ChatImage2DOutputResolution maps the options of one select parameter (a
// resolution tier such as 1K, 2K, 4K) to the total pixel count the tier
// delivers. Pixels is a lower bound over every frame the Offering offers: the
// short edge of a frame is then at least sqrt(pixels x short / long), so a
// requirement proven against it holds for any frame at least that large.
type ChatImage2DOutputResolution struct {
	Parameter string           `json:"parameter"`
	Pixels    map[string]int64 `json:"pixels"`
}

// ChatImage2DUsageProfile is one 2D production purpose.
type ChatImage2DUsageProfile struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// RecommendedOfferings maps an image input shape to Offering IDs in
	// preference order. Keys: text-to-image and image-to-image.
	RecommendedOfferings map[string][]string `json:"recommended_offerings"`
	// ParameterOverrides maps an Offering ID to public parameter values the
	// purpose applies. A value must pass the same normalization as a real
	// submission; fixed, hidden, protocol, reference and extra-credit consent
	// parameters are refused at load time.
	ParameterOverrides map[string]map[string]json.RawMessage `json:"parameter_overrides,omitempty"`
	Requirements       ChatImage2DRequirements               `json:"requirements"`
	// Reason explains the purpose once; every adjusted parameter frozen from
	// this purpose carries it and source "profile:<id>".
	Reason string `json:"reason"`
	// PromptGuidance is how to write the prompt for this purpose (for a
	// texture: flat-on view, even light, no single focal point). It is rendered
	// into the production brief beside the requirements (#287).
	PromptGuidance string `json:"prompt_guidance,omitempty"`
	// ResolutionUnverifiedOfferings lists the first recommendation of a shape
	// whose resolution cannot be shown from the Schema (no frame size and no
	// resolution tier declaration) and that the purpose accepts anyway, because
	// no recommendation that can express the purpose's other requirements (the
	// pose, say) can. The delivered picture is still checked against the
	// minimum short edge by inspect_image (#282).
	ResolutionUnverifiedOfferings []string `json:"resolution_unverified_offerings,omitempty"`
}

// ChatImage2DRequirements is what the delivered image must satisfy for the
// purpose. Background and subjects are enumerated; an empty Pose means the
// purpose imposes no pose.
type ChatImage2DRequirements struct {
	// AspectRatio is one of 1:1, 2:3, 3:2, 3:4, 4:3, 16:9, 9:16.
	AspectRatio string `json:"aspect_ratio"`
	// MinimumShortEdge is the smallest accepted short edge in pixels.
	MinimumShortEdge int `json:"minimum_short_edge"`
	// Background is any, solid, transparent or solid_or_transparent.
	Background string `json:"background"`
	// Subjects is single or multiple.
	Subjects string `json:"subjects"`
	// Pose is empty, a-pose or t-pose.
	Pose string `json:"pose"`
	// Tileable demands that the picture tiles seamlessly: its opposite edges
	// continue into each other (#287).
	Tileable bool `json:"tileable,omitempty"`
}

// ChatImage2DRequirementsNote renders the purpose requirements as one text
// ({items} joined by Separator). Each requirement uses its own template, and a
// select value (background, subjects, pose) is named by its declared text.
type ChatImage2DRequirementsNote struct {
	Template                 string            `json:"template"`
	Separator                string            `json:"separator"`
	AspectRatioTemplate      string            `json:"aspect_ratio_template"`
	MinimumShortEdgeTemplate string            `json:"minimum_short_edge_template"`
	BackgroundTemplate       string            `json:"background_template"`
	SubjectsTemplate         string            `json:"subjects_template"`
	PoseTemplate             string            `json:"pose_template"`
	BackgroundTexts          map[string]string `json:"background_texts"`
	SubjectsTexts            map[string]string `json:"subjects_texts"`
	PoseTexts                map[string]string `json:"pose_texts"`
	// TileableText is the item a tileable purpose adds; GuidanceTemplate wraps
	// the purpose's PromptGuidance ({value}) as one more item (#287).
	TileableText     string `json:"tileable_text,omitempty"`
	GuidanceTemplate string `json:"guidance_template,omitempty"`
}

// ChatModel3DUsageBudgetLimit bounds the parameters of one semantic by one
// field of the purpose budget (#129).
type ChatModel3DUsageBudgetLimit struct {
	Semantic schemacontract.ParameterSemantic `json:"semantic"`
	// Bound names the budget field: max_triangles or max_texture_size.
	Bound string `json:"bound"`
	// OptionValues gives the amount, in the bound's unit, of each value of a
	// select parameter ("2k": 2048 pixels). Every option of a bounded select
	// parameter must be listed.
	OptionValues map[string]float64 `json:"option_values,omitempty"`
	// ItemTemplate words one value over the budget: {model}, {parameter},
	// {value}, {amount} (the value in the bound's unit), {maximum} and
	// {purpose}.
	ItemTemplate string `json:"item_template"`
}

// ChatModel3DUsageBudgetNote is the tool-result note listing a step's values
// over the session purpose's budget: Template wraps the items ({items},
// {purpose}) joined by Separator.
type ChatModel3DUsageBudgetNote struct {
	Template  string `json:"template"`
	Separator string `json:"separator"`
}

// ChatModel3DUsageProfile is one production purpose.
type ChatModel3DUsageProfile struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// RecommendedOfferings maps a 3D input shape to Offering IDs in preference
	// order. Keys: text-to-3d, image-to-3d and multiview-to-3d (an
	// image-to-3d Offering that declares the multiview views argument).
	RecommendedOfferings map[string][]string `json:"recommended_offerings"`
	// ParameterOverrides maps an Offering ID to public parameter values the
	// purpose applies. A value must pass the same normalization as a real
	// submission; fixed, hidden, protocol, reference and extra-credit consent
	// parameters are refused at load time.
	ParameterOverrides map[string]map[string]json.RawMessage `json:"parameter_overrides,omitempty"`
	// OverridesNotNeeded lists recommended Offerings that fit the purpose
	// without a parameter override. With OverrideCoverageRequired every
	// recommendation must appear here or in ParameterOverrides, once (#249).
	OverridesNotNeeded []string `json:"overrides_not_needed,omitempty"`
	// Reason explains the purpose once; every adjusted parameter frozen from
	// this purpose carries it and source "profile:<id>".
	Reason string `json:"reason"`
	// Pipeline is reference only: the processing capabilities that suit the
	// purpose after a generation, in order. It is never executed automatically
	// and no runtime code reads it: the Agent learns the route from the 3D craft
	// prompt, which is Schema text too. A game purpose names the reduction that
	// keeps the textures (#276), the step a high-detail generation needs and a
	// model that already fits the budget skips.
	Pipeline []ChatModel3DUsagePipelineStep `json:"pipeline,omitempty"`
	Budget   ChatModel3DUsageBudget         `json:"budget"`
	// Platforms are the variants of Budget and ParameterOverrides for the
	// target platforms a session can name (#275). A session without a platform,
	// or with one no entry covers, keeps Budget and ParameterOverrides as they
	// are, so a historical session is judged exactly as before.
	Platforms []ChatModel3DUsagePlatform `json:"platforms,omitempty"`
	// ScaleRangeM is the plausible longest-edge range in metres. Nil means
	// the purpose does not judge scale (render).
	ScaleRangeM *ChatModel3DUsageScaleRange `json:"scale_range_m,omitempty"`
	// PivotBottomCenterRatio is the purpose's tolerance for the origin: the
	// distance from the bbox bottom centre to the origin, relative to the bbox
	// diagonal, in (0, 1]. Only a purpose whose model is placed by its feet or
	// base (a game character or prop) declares it; nil means the purpose does not
	// judge where the origin sits (display, Web/AR, print), so the check stays
	// unknown and never fails (#512).
	PivotBottomCenterRatio *float64 `json:"pivot_bottom_center_ratio,omitempty"`
}

// ChatModel3DUsagePlatform is one platform variant of a purpose (#275). IDs
// are option ids of the platform brief field that share this variant, so
// platforms of the same class (a phone, a browser and a standalone headset)
// are declared once. Budget names the bounds that differ from the purpose's;
// every bound it leaves out is the purpose's. ParameterOverrides are merged
// over the purpose's, Offering by Offering and parameter by parameter, so a
// platform states only the face counts its budget changes.
type ChatModel3DUsagePlatform struct {
	IDs                []string                              `json:"ids"`
	Budget             ChatModel3DUsagePlatformBudget        `json:"budget"`
	ParameterOverrides map[string]map[string]json.RawMessage `json:"parameter_overrides,omitempty"`
}

// ChatModel3DUsagePlatformBudget is the part of the purpose budget a platform
// changes. The delivery requirements (UV, watertight, skin) belong to the
// purpose and never vary by platform.
type ChatModel3DUsagePlatformBudget struct {
	MinTriangles   *int `json:"min_triangles,omitempty"`
	MaxTriangles   *int `json:"max_triangles,omitempty"`
	MaxTextureSize *int `json:"max_texture_size,omitempty"`
}

// ChatModel3DUsageScaleRange is a closed longest-edge range in metres.
type ChatModel3DUsageScaleRange struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// ChatModel3DUsagePipelineStep names a later capability and, optionally, the
// Offering and public parameters that fit the purpose.
type ChatModel3DUsagePipelineStep struct {
	Capability string                     `json:"capability"`
	OfferingID string                     `json:"offering_id,omitempty"`
	Parameters map[string]json.RawMessage `json:"parameters,omitempty"`
}

// ChatModel3DUsageBudget is the purpose's triangle and delivery budget.
type ChatModel3DUsageBudget struct {
	MinTriangles      *int `json:"min_triangles,omitempty"`
	MaxTriangles      int  `json:"max_triangles"`
	MaxTextureSize    *int `json:"max_texture_size,omitempty"`
	RequireUV         bool `json:"require_uv"`
	RequireWatertight bool `json:"require_watertight"`
	RequireSkin       bool `json:"require_skin"`
}

// ChatProductionBriefSchema declares the session production brief: its field
// names, types and bounds, and the words of the system-context block. The
// brief is replaced as a whole by the Agent tool and by the session API.
type ChatProductionBriefSchema struct {
	Fields []ChatProductionBriefField `json:"fields"`
	// ParameterDefaults give Offerings parameter values by the option a select
	// field of the brief holds (#277: the target engine picks the skeleton
	// naming of a rigging step). They are server-only: the browser reads the
	// fields, not what an option does.
	ParameterDefaults []ChatProductionBriefDefault `json:"parameter_defaults,omitempty"`
	// ContextTemplate adds the brief to the system prompt ({brief}); a session
	// without a brief adds EmptyText in its place.
	ContextTemplate string `json:"context_template"`
	EmptyText       string `json:"empty_text"`
	// FieldTemplate renders one non-empty field ({label}, {value}); FlagTemplate
	// renders a true boolean ({label}); Separator joins them.
	FieldTemplate string `json:"field_template"`
	FlagTemplate  string `json:"flag_template"`
	Separator     string `json:"separator"`
	// PurposeTemplate renders the purpose label with its budget ({label},
	// {budget}).
	PurposeTemplate string `json:"purpose_template"`
	// BudgetTemplate renders a budget with a minimum ({minimum}, {maximum},
	// {requirements}); OpenBudgetTemplate renders one without
	// ({maximum}, {requirements}); OverrideBudgetTemplate renders a session
	// triangle override ({value}, {requirements}).
	BudgetTemplate         string `json:"budget_template"`
	OpenBudgetTemplate     string `json:"open_budget_template"`
	OverrideBudgetTemplate string `json:"override_budget_template"`
	// RequirementsTemplate wraps the requirement texts ({items}); each text is
	// one of UVText, WatertightText and SkinText, joined by
	// RequirementSeparator.
	RequirementsTemplate string `json:"requirements_template"`
	RequirementSeparator string `json:"requirement_separator"`
	// ImagePurposeTemplate renders the 2D purpose label with its delivery
	// requirements ({label}, {requirements}); ImageRequirementsTemplate wraps
	// the requirement items ({items}) joined by ImageRequirementSeparator
	// (#239).
	ImagePurposeTemplate      string `json:"image_purpose_template"`
	ImageRequirementsTemplate string `json:"image_requirements_template"`
	ImageRequirementSeparator string `json:"image_requirement_separator"`
	UVText                    string `json:"uv_text"`
	WatertightText            string `json:"watertight_text"`
	SkinText                  string `json:"skin_text"`
	SavedMessage              string `json:"saved_message"`
	InvalidTemplate           string `json:"invalid_template"`
	// Messages are the Agent-facing refusal reasons; invalid_template wraps
	// them (#103 review C3).
	Messages ChatProductionBriefMessages `json:"messages"`
}

// FieldNameOfType returns the name of the first declared field of a type. The
// service reads the purpose (profile) and the triangle override (integer) by
// type, so a renamed Schema field keeps working without a code change (#103
// review C3). Catalog validation guarantees exactly one field of each.
func (brief ChatProductionBriefSchema) FieldNameOfType(fieldType string) string {
	for _, field := range brief.Fields {
		if field.Type == fieldType {
			return field.Name
		}
	}
	return ""
}

// ChatProductionBriefField declares one brief member and its bound.
type ChatProductionBriefField struct {
	Name string `json:"name"`
	// Type is profile, image_profile, select, text, boolean or integer. A
	// profile names a 3D purpose and an image_profile a 2D purpose (#239); a
	// select names one of its own Options (#286).
	Type  string `json:"type"`
	Label string `json:"label"`
	// MaximumCharacters bounds a text field; Minimum and Maximum bound an
	// integer. Zero leaves the bound unset.
	MaximumCharacters int `json:"maximum_characters,omitempty"`
	Minimum           int `json:"minimum,omitempty"`
	Maximum           int `json:"maximum,omitempty"`
	// Multiline asks the panel for a textarea instead of one line, and
	// Placeholder is the hint an empty text field shows. Both are declared
	// here so the panel keeps no name-based heuristics (#103 review F11/F7).
	Multiline   bool   `json:"multiline,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	// Options are the choices of a select field, in display order (#286). A
	// stored value outside them (a free-text value written before the field
	// became a select) still reads and is kept unchanged on write-back, but a
	// new value must be an option id.
	Options []ChatProductionBriefOption `json:"options,omitempty"`
}

// ChatProductionBriefOption is one choice of a select brief field: a stable
// id the brief stores and the Agent writes, and the label people and the Agent
// read (#286).
type ChatProductionBriefOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// ChatProductionBriefDefault is what one option of a select brief field gives
// the Offerings (#277): public parameter values a step that did not set them
// takes while the brief holds that option. Like a purpose's parameter_overrides,
// every value must be a public Agent parameter and pass the same normalization
// as a real submission; a value the person or the Agent set for the step itself
// always wins over it.
type ChatProductionBriefDefault struct {
	// Field names a select field of the brief and Value one of its option ids.
	Field string `json:"field"`
	Value string `json:"value"`
	// ParameterOverrides maps an Offering ID to the parameter values.
	ParameterOverrides map[string]map[string]json.RawMessage `json:"parameter_overrides"`
}

// OptionByID returns the declared option of a select field with that id.
func (field ChatProductionBriefField) OptionByID(id string) (ChatProductionBriefOption, bool) {
	for _, option := range field.Options {
		if option.ID == id {
			return option, true
		}
	}
	return ChatProductionBriefOption{}, false
}

// OptionIDs lists a select field's option ids in declaration order.
func (field ChatProductionBriefField) OptionIDs() []string {
	ids := make([]string, 0, len(field.Options))
	for _, option := range field.Options {
		ids = append(ids, option.ID)
	}
	return ids
}

// ChatProductionBriefMessages are the Agent-facing refusals of a brief write.
// Each template names the refused field and rule; the rejected text never
// appears. The suffix is the reason inside invalid_template.
type ChatProductionBriefMessages struct {
	// UnknownField: {field}.
	UnknownField string `json:"unknown_field"`
	// NotObject is the whole brief being something other than a JSON object.
	NotObject string `json:"not_object"`
	// NotString, NotBoolean and NotInteger: {field}.
	NotString  string `json:"not_string"`
	NotBoolean string `json:"not_boolean"`
	NotInteger string `json:"not_integer"`
	// ProfileUndeclared: {value}.
	ProfileUndeclared string `json:"profile_undeclared"`
	// TextTooLong: {field}, {maximum}.
	TextTooLong string `json:"text_too_long"`
	// OutOfRange: {field}, {minimum}, {maximum}.
	OutOfRange string `json:"out_of_range"`
	// UnsupportedType: {field}, {type}.
	UnsupportedType string `json:"unsupported_type"`
	// SelectUndeclared refuses a select value that is none of the field's
	// option ids: {field}, {options} (#286). Required once a Schema declares
	// both a select field and any other refusal wording.
	SelectUndeclared string `json:"select_undeclared,omitempty"`
}

// ChatAgentScopeSchema is application.chat.agent_scope. The scope of a session
// harnesses the Agent: each tool declares one class in its execution policy
// (execution.agent_scope: "2d", "3d", "cross" or "utility") and a mode exposes
// the classes it allows. The server filters the tool list of every turn by it
// and refuses an out-of-scope call; the Agent is told its scope in the system
// context. Only the mode ids and workspace domains reach the browser.
type ChatAgentScopeSchema struct {
	// DefaultMode is the scope of a new session and the fallback for a stored
	// value the Schema no longer offers.
	DefaultMode string               `json:"default_mode"`
	Modes       []ChatAgentScopeMode `json:"modes"`
	// ContextTemplate is appended to the Agent's system context on every turn.
	// Fields: {mode} (label), {description}, {allowed_tools}, {blocked_tools}.
	ContextTemplate string `json:"context_template"`
	// EmptyListText stands in for an empty tool list in ContextTemplate.
	EmptyListText string `json:"empty_list_text"`
	// RejectionTemplate is the tool result of a call the scope does not allow.
	// Fields: {tool}, {mode} (label).
	RejectionTemplate string `json:"rejection_template"`
	// MockRefusal is what the mock Agent answers when the user asks for
	// something the scope withholds. Field: {tool}.
	MockRefusal string `json:"mock_refusal"`
}

// ChatAgentScopeMode is one scope a session can use.
type ChatAgentScopeMode struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Description tells the Agent what this scope means for the session.
	Description string `json:"description"`
	// Allows lists the tool classes the scope exposes. "utility" tools are
	// available in every scope.
	Allows []string `json:"allows"`
	// WorkspaceDomains lists the workspace domains ("image", "model-3d") whose
	// model picker the scope leaves usable; the browser greys the others.
	WorkspaceDomains []string `json:"workspace_domains"`
}

// ChatThreeViewSchema is application.chat.three_view. It is server-only: the
// browser reads the group's label and notes from the group projection.
type ChatThreeViewSchema struct {
	// RecipeID is the skill recipe whose runs form three-view groups. Every
	// step of the recipe is one view (slot) of the group. It is the recipe of
	// the default purpose and the one a historical run used.
	RecipeID string `json:"recipe_id"`
	// DefaultPurpose is the use a call that names none takes.
	DefaultPurpose string `json:"default_purpose,omitempty"`
	// Purposes are the uses the tool declares: a design sheet keeps the source's
	// shape and pose, a model input renders an orthographic set for 3D. Each
	// names its recipe and may replace the shared frame and consistency rules;
	// absent leaves the historical single-recipe behavior.
	Purposes []ChatThreeViewPurpose `json:"purposes,omitempty"`
	// ModelSourceStepKey is the view used as the picture for a 3D model made
	// from the group; the other views take no part in it.
	ModelSourceStepKey string `json:"model_source_step_key"`
	// Label is the group's title on its card and in the version strip.
	Label string `json:"label"`
	// MaximumListed bounds one session's group projection.
	MaximumListed int `json:"maximum_listed"`
	// ModelSourceNote tells the user and the Agent that only the model-source
	// view is used for 3D.
	ModelSourceNote string `json:"model_source_note"`
	// QueueLimitSeconds bounds how long the page keeps resubmitting a view the
	// server refused because admission was full (429 with Retry-After, #59).
	// The browser reads it from chat.three_view_limits.
	QueueLimitSeconds int                   `json:"queue_limit_seconds"`
	Messages          ChatThreeViewMessages `json:"messages"`
	// Multiview binds the groups, and pictures the person labelled with their
	// views, to the multiview image-to-3D tool (#65).
	Multiview ChatThreeViewMultiviewSchema `json:"multiview"`
	// SubjectArgument names the create_three_view argument whose value picks
	// one of SubjectTypes; an absent or empty value means DefaultSubjectType
	// (#243). The recipe prompt is resolved with that type's constraints.
	SubjectArgument    string `json:"subject_argument,omitempty"`
	DefaultSubjectType string `json:"default_subject_type,omitempty"`
	// SubjectTypes are the subject classes the recipe templates can express.
	// Every type carries the constraint text substituted for the front view
	// and for the other views.
	SubjectTypes []ChatThreeViewSubjectType `json:"subject_types,omitempty"`
	// Consistency bounds the automatic check of each later view against the
	// accepted front view (#243).
	Consistency ChatThreeViewConsistencySchema `json:"consistency,omitempty"`
	// Continuation lets the server finish the required views of one group
	// inside an approved budget plan, without a card per view (#243).
	Continuation ChatThreeViewContinuationSchema `json:"continuation,omitempty"`
	// Frame makes the views' frame follow the source subject's shape instead
	// of the Offering's default (#283).
	Frame ChatThreeViewFrameSchema `json:"frame,omitzero"`
	// Review is the Agent's visual checklist for the finished views (#283).
	Review ChatThreeViewReviewSchema `json:"review,omitzero"`
}

// ChatThreeViewPurpose is one declared use of the multi-view tool (#409): the
// recipe its runs use and, when the use needs its own rules, the frame and the
// consistency check that replace the shared ones. A nil override keeps the
// shared rule.
type ChatThreeViewPurpose struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	RecipeID string `json:"recipe_id"`
	// Frame follows the source picture as a whole, with no subject measurement
	// and no subject-type bounds, when it is declared.
	Frame *ChatThreeViewFrameSchema `json:"frame,omitempty"`
	// Consistency replaces the shared consistency bounds for this use.
	Consistency *ChatThreeViewConsistencySchema `json:"consistency,omitempty"`
}

// ChatThreeViewSubjectType is one subject class of the three-view recipe. The
// strings are substituted into the step prompts: FrontConstraints for the
// front view and ViewConstraints (or PerspectiveConstraints) for a later view.
type ChatThreeViewSubjectType struct {
	ID               string `json:"id"`
	Label            string `json:"label"`
	FrontConstraints string `json:"front_constraints"`
	ViewConstraints  string `json:"view_constraints"`
	// PerspectiveConstraints replaces ViewConstraints in a view that is not an
	// orthographic one ({subject_perspective_constraints}, #1429). Required for
	// every type once a step uses that placeholder.
	PerspectiveConstraints string `json:"perspective_constraints,omitempty"`
	// FrameMinimumRatio and FrameMaximumRatio bound the frame's width over
	// height for this class (#283). The pose the front view is asked for can be
	// wider than the source (a humanoid asked for an A-pose from a picture with
	// the arms down), and a side view can be wider than the front view (a
	// quadruped), so the frame never follows the source outside these bounds.
	// Zero leaves a bound open.
	FrameMinimumRatio float64 `json:"frame_minimum_ratio,omitempty"`
	FrameMaximumRatio float64 `json:"frame_maximum_ratio,omitempty"`
}

// ChatThreeViewConsistencySchema declares how a finished later view is judged
// against the accepted front view (#243). Zero thresholds disable the
// corresponding comparison; MaxAttemptsPerView bounds the automatic redraws of
// one rejected view before the group waits for a person.
type ChatThreeViewConsistencySchema struct {
	MaxSubjectRatioDelta float64 `json:"max_subject_ratio_delta"`
	// SubjectSizeViews: the views with the front's outline (the back) whose subject
	// share is compared; a flat subject's side is a thin strip (#1242).
	SubjectSizeViews    []string `json:"subject_size_views,omitempty"`
	MaxBackgroundSpread float64  `json:"max_background_spread"`
	MaxBBoxHeightDelta  float64  `json:"max_bbox_height_delta"`
	// SilhouetteHeightViews: the later views whose outline height is compared with
	// the front's. A perspective view's height follows its camera, not the subject,
	// so it is left out (#1429). Empty compares every later view.
	SilhouetteHeightViews []string `json:"silhouette_height_views,omitempty"`
	MaxAttemptsPerView    int      `json:"max_attempts_per_view"`
	// Front is how the front view, which has no earlier view to be compared
	// with, is accepted (#283).
	Front ChatThreeViewFrontSchema `json:"front,omitzero"`
	// Appearance compares what a later view looks like with the front view:
	// dominant colours, detached parts and mirrored sides (#283).
	Appearance ChatThreeViewAppearanceSchema `json:"appearance,omitzero"`
	// Reasons words each failed check for the Agent, keyed by the check name.
	// Fields: {actual} (what was measured), {expected} (the bound) and, for a
	// mirror check, {partner} (the other view). A check without a declared
	// reason is reported by its name and measurement. The words fill the
	// {reasons} of messages.consistency_retry and consistency_failed, joined by
	// ReasonSeparator.
	Reasons         map[string]string `json:"reasons,omitempty"`
	ReasonSeparator string            `json:"reason_separator,omitempty"`
}

// ChatThreeViewFrontSchema declares how the front view is accepted (#283). A
// character with a floating weapon or a pet is one subject in several pieces,
// so the piece count is a Schema bound instead of being fixed at one; several
// figures side by side are still refused by the main-piece share.
type ChatThreeViewFrontSchema struct {
	// MaxComponents bounds the pieces of the subject; zero leaves it open.
	MaxComponents int `json:"max_components"`
	// MinMainComponentRatio is the share of the subject the largest piece must
	// hold; zero disables the check.
	MinMainComponentRatio float64 `json:"min_main_component_ratio"`
}

// ChatThreeViewAppearanceSchema declares the appearance comparison of a later
// view with the accepted front view (#283). Every bound is deterministic pixel
// arithmetic; the Agent's own visual review (Review) covers what the numbers
// cannot see.
type ChatThreeViewAppearanceSchema struct {
	// SubjectThreshold is the colour distance from the background that makes a
	// pixel part of the subject (the measure of model_review.reference); the
	// palette reads the pixels that pass it.
	SubjectThreshold float64 `json:"subject_threshold"`
	// SilhouetteThreshold is the colour distance from the background within
	// which a pixel still counts as background when the views' silhouettes are
	// found: the background is filled in from the picture edge through such
	// pixels and whatever it cannot reach is the subject, holes included, so a
	// pale subject on a light backdrop keeps a whole outline (#826). Zero uses
	// SubjectThreshold.
	SilhouetteThreshold float64                    `json:"silhouette_threshold,omitempty"`
	Palette             ChatThreeViewPaletteSchema `json:"palette"`
	Parts               ChatThreeViewPartsSchema   `json:"parts"`
	Mirror              ChatThreeViewMirrorSchema  `json:"mirror"`
}

// ChatThreeViewPaletteSchema bounds the dominant-colour difference. MaxDistance
// is the weighted nearest-colour distance on a 0..1 scale (zero disables);
// Colours, MinShare and MergeDistance say how the palette is read: at most
// Colours colours of at least MinShare of the subject, colours closer than
// MergeDistance (RGB) counting as one.
type ChatThreeViewPaletteSchema struct {
	MaxDistance   float64 `json:"max_distance"`
	Colours       int     `json:"colours"`
	MinShare      float64 `json:"min_share"`
	MergeDistance float64 `json:"merge_distance"`
}

// ChatThreeViewPartsSchema bounds the difference in the number of detached
// parts (accessories) of the subject. MaxCountDelta zero disables it; a piece
// needs MinShare of the subject's pixels to count as a part.
type ChatThreeViewPartsSchema struct {
	MaxCountDelta int     `json:"max_count_delta"`
	MinShare      float64 `json:"min_share"`
}

// ChatThreeViewMirrorSchema lists the pairs of views whose silhouettes must be
// mirror images (#283). NormalizedSide is the edge of the square the
// silhouettes are scaled to.
type ChatThreeViewMirrorSchema struct {
	NormalizedSide int                             `json:"normalized_side"`
	Pairs          []ChatThreeViewMirrorPairSchema `json:"pairs,omitempty"`
}

// ChatThreeViewMirrorPairSchema is one pair of opposite views (recipe step
// keys). The check runs on the view that finishes later, against the other
// when it is already accepted; an optional view that was never made is skipped.
// MinOverlap is the least overlap of the mirrored silhouettes and
// MaxOrientationMargin the most the unmirrored silhouettes may overlap better
// (a view that faces the same way as the other has its sides swapped). Zero
// disables the bound.
type ChatThreeViewMirrorPairSchema struct {
	Views                []string `json:"views"`
	MinOverlap           float64  `json:"min_overlap"`
	MaxOrientationMargin float64  `json:"max_orientation_margin"`
}

// ChatThreeViewFrameSchema makes the frame of a new group follow its source
// (#283). The server measures the source's subject, adds MarginRatio of its
// longer side on every side, and gives each output-size parameter the legal
// value closest to that shape (the rule of the canvas and the reference
// picture, #284/#296) at the Offering's own long edge. A source whose subject
// cannot be told from its background (under MinSubjectRatio of the picture)
// is measured as a whole picture; a failure to measure keeps the Offering's
// default frame.
type ChatThreeViewFrameSchema struct {
	Enabled          bool    `json:"enabled"`
	SubjectThreshold float64 `json:"subject_threshold"`
	MinSubjectRatio  float64 `json:"min_subject_ratio"`
	MarginRatio      float64 `json:"margin_ratio"`
	// SourceRatio takes the source picture's own width over height as the frame
	// instead of measuring a subject with a margin, and skips the subject
	// type's bounds (#409). A design sheet keeps its source's shape.
	SourceRatio bool `json:"source_ratio,omitempty"`
}

// ChatThreeViewReviewSchema is the Agent's visual checklist for the finished
// views (#283): the automatic checks compare silhouettes and colours, not
// meaning, so the Agent compares each view with the front view item by item.
// It reaches the Agent through the {checklist} field of messages.agent_completed.
type ChatThreeViewReviewSchema struct {
	// ChecklistTemplate fields: {views} (the finished views other than the
	// front, joined by multiview.view_separator), {items} and {view_notes}.
	ChecklistTemplate string `json:"checklist_template,omitempty"`
	// ItemTemplate renders one item ({text}); the items are joined by lines.
	ItemTemplate string                    `json:"item_template,omitempty"`
	Items        []ChatThreeViewReviewItem `json:"items,omitempty"`
	// ViewNoteTemplate renders the note of one finished view ({view}, {note});
	// ViewNotes are keyed by view key.
	ViewNoteTemplate string            `json:"view_note_template,omitempty"`
	ViewNotes        map[string]string `json:"view_notes,omitempty"`
}

// ChatThreeViewReviewItem is one thing to compare with the front view.
type ChatThreeViewReviewItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// ChatThreeViewContinuationSchema enables the budget continuation (#243).
// Reasons word why a continuation stopped, keyed by the stable codes the
// three-view service returns.
type ChatThreeViewContinuationSchema struct {
	Enabled bool `json:"enabled"`
	// Reasons keys: budget_not_covered, view_not_finished,
	// view_already_started, view_awaiting_approval, view_approval_may_lapse,
	// view_not_started_continue, view_rejected_continue, view_refetch_held,
	// consistency_retries_exhausted, generation_checkpoint. The text of
	// view_rejected_continue may carry {reasons}, the failed checks of the
	// rejected picture, worded by consistency.reasons (#978).
	Reasons map[string]string `json:"reasons,omitempty"`
}

// ChatThreeViewMultiviewSchema says how a group (or labelled uploads) becomes
// one multiview image-to-3D step (#65). Which Offering takes several views is
// the Offering's own declaration, read through schema.Offering.MultiviewSpec
// (#752): its multiview field, or a parameter with the reference-views
// semantic whose options are the view keys. The group's views are the recipe
// step keys; a key the Offering does not name takes no part.
type ChatThreeViewMultiviewSchema struct {
	// Tool is the Agent tool that runs the step.
	Tool string `json:"tool"`
	// GroupArgument is the tool argument that names a group by its run ID; the
	// server then reads the pictures and views from the group.
	GroupArgument string `json:"group_argument"`
	// ViewsArgument is the tool argument with the view of each picture.
	ViewsArgument string `json:"views_argument"`
	// RequiredView must be among the views, and MinimumViews is the fewest
	// views a labelled step takes; an ordered Offering's own min_items bounds
	// it instead (#752).
	RequiredView string `json:"required_view"`
	MinimumViews int    `json:"minimum_views"`
	// ViewOrder is the recipe step order and the order of a call's unnamed
	// pictures. An ordered Offering reads the first picture as the RequiredView
	// (#752) and may take further named views, such as top and bottom (#1391).
	ViewOrder []string `json:"view_order,omitempty"`
	// ExcludedViews are optional recipe views that are only shown (the perspective
	// view, #1429): a group's multiview step leaves them out, and a call that names
	// such a picture itself is refused with messages.view_excluded.
	ExcludedViews []string `json:"excluded_views,omitempty"`
	// GroupDirective is the turn's system block when the person pressed the
	// group's button: {tool}, {group}, {model}, {views}. UploadDirective is the
	// block for uploads the person labelled: {tool}, {model}, {views}.
	GroupDirective  string `json:"group_directive"`
	UploadDirective string `json:"upload_directive"`
	// ViewsNote says which views a step used: {views}, joined by ViewSeparator.
	ViewsNote     string `json:"views_note"`
	ViewSeparator string `json:"view_separator"`
	// OrderedViewsNote is ViewsNote for an Offering that declares an ordered
	// multiview (#752 review): the upstream reads only the first picture as the
	// front, and a picture that is no three-view group's view cannot be checked,
	// so the note says so. {views}. Required when an Offering declares an
	// ordered multiview.
	OrderedViewsNote string `json:"ordered_views_note,omitempty"`
	// OtherViewLabel names a picture of an ordered multiview step after the
	// first (#752): the Offering reads the first picture as the front and the
	// others in any order, so they carry no view of their own. Required when an
	// Offering declares an ordered multiview.
	OtherViewLabel string `json:"other_view_label,omitempty"`
}

// MultiviewDefaults are the settings an Offering's normalized multiview spec
// reads (#752): the required view, the fewest views of a labelled step and the
// view order.
func (multiview ChatThreeViewMultiviewSchema) MultiviewDefaults() schemacontract.MultiviewDefaults {
	return schemacontract.MultiviewDefaults{
		RequiredView: multiview.RequiredView,
		MinimumViews: multiview.MinimumViews,
		ViewOrder:    append([]string(nil), multiview.ViewOrder...),
	}
}

// ChatThreeViewMessages are the texts of the three-view tools. Fields of
// AgentStarted: {run}, {view}, {approval}, {credits}, {task}. AdmissionFull is
// the Agent's receipt when a view stayed refused by admission past the queue
// deadline (#59): nothing was submitted or charged.
type ChatThreeViewMessages struct {
	// AgentStarted is the receipt of the first view when the other views wait
	// for the person on the card (the strict mode, or the budget mode without a
	// plan covering every required view); AgentStartedContinuing is the same
	// receipt when the server finishes the required views in the turn (the
	// auto mode, or a covering budget plan) (#665). Both take {run}, {view},
	// {approval}, {credits} and {task}.
	AgentStarted           string `json:"agent_started"`
	AgentStartedContinuing string `json:"agent_started_continuing,omitempty"`
	// AgentStartedUnmetered and AgentStartedContinuingUnmetered are the same
	// receipts for an Offering that does not bill in credits (#719): they take
	// {run}, {view}, {approval} and {task} but no {credits}, so the Agent is not
	// told an internal estimate as credits. Empty falls back to the receipts above.
	AgentStartedUnmetered           string `json:"agent_started_unmetered,omitempty"`
	AgentStartedContinuingUnmetered string `json:"agent_started_continuing_unmetered,omitempty"`
	// The texts the three-view tool answers with when it submits nothing
	// (#665): the turn was stopped, the session's model has no image-to-image
	// Offering for the recipe, the chosen picture cannot be used, the
	// arguments do not have the declared shape, and the step was not approved
	// (a refusal on the card, a stopped turn or an expired card all deny the
	// grant, so Denied names none of them). They are the Agent's recovery
	// guidance, so they live here, not in code. Optional for a Catalog written
	// before #665: a missing one takes a declared text of the same meaning or
	// the built-in Catalog's (fillThreeViewMessageFallbacks).
	TurnStopped      string `json:"turn_stopped,omitempty"`
	ModelUnavailable string `json:"model_unavailable,omitempty"`
	ImageUnavailable string `json:"image_unavailable,omitempty"`
	ArgumentsInvalid string `json:"arguments_invalid,omitempty"`
	Denied           string `json:"denied,omitempty"`
	AdmissionFull    string `json:"admission_full"`
	// DuplicateRun refuses a second group of the same source picture while
	// an earlier group of the session still waits on its card or runs
	// (#665): nothing new is created, submitted or charged. Fields: {run}.
	// Optional: a Catalog without it takes the built-in Catalog's.
	DuplicateRun      string `json:"duplicate_run,omitempty"`
	ApprovalHuman     string `json:"approval_human"`
	ApprovalPolicy    string `json:"approval_policy"`
	ModelSourceNotYet string `json:"model_source_not_yet"`
	ReferenceRequired string `json:"reference_required"`
	// AgentCompleted is the receipt once every required view of the group is
	// accepted; {run}, {views}, {group} and {model_source} are filled (#243),
	// and {checklist} is the Agent's visual checklist (Review, #283).
	AgentCompleted string `json:"agent_completed,omitempty"`
	// AgentPaused says the budget continuation stopped without finishing the
	// group and what the person can do. Fields: {run}, {view}, {reason}.
	AgentPaused string `json:"agent_paused,omitempty"`
	// AgentPausedStarted is AgentPaused for a view that was already started,
	// waits for its approval, was left unstarted for the person, or was rejected
	// by the consistency check and left for the person to redraw
	// (view_already_started, view_awaiting_approval, view_approval_may_lapse,
	// view_not_started_continue, view_rejected_continue): it is not a failure. The turn stops there and the
	// Agent tells the person the other views continue with the card's 「继续生成」
	// (#905), and a rejected view is redrawn with its 「重试」 (#976); it does not
	// say who started the view. Same fields; a Catalog without it uses
	// AgentPaused.
	AgentPausedStarted string `json:"agent_paused_started,omitempty"`
	// ConsistencyRetry reports one automatically redrawn view: {view},
	// {attempt}, {maximum}, {reasons}. The reasons are worded by
	// consistency.reasons, one per failed check (#283). Every approval mode
	// redraws within consistency.max_attempts_per_view (#1242).
	ConsistencyRetry string `json:"consistency_retry,omitempty"`
	// ConsistencyFailed reports a view that stayed inconsistent; the group
	// waits for a person. Fields: {view}, {reasons}.
	ConsistencyFailed string `json:"consistency_failed,omitempty"`
	// SubjectInvalid refuses an unknown subject_type: {subject}, {choices}.
	SubjectInvalid string `json:"subject_invalid,omitempty"`
	// PurposeInvalid refuses an unknown purpose: {purpose}, {choices}.
	PurposeInvalid string `json:"purpose_invalid,omitempty"`
	// GroupNotFound, GroupNotReady, ViewsChanged and ViewsInvalid refuse a
	// multiview step (#65) before anything is prepared.
	GroupNotFound string `json:"group_not_found"`
	GroupNotReady string `json:"group_not_ready"`
	ViewsChanged  string `json:"views_changed"`
	ViewsInvalid  string `json:"views_invalid"`
	// FrontNotFirst refuses an ordered multiview step whose first picture is
	// a three-view group's view other than the front (#752 review): the
	// Offering would read it as the front. A Catalog without this copy words
	// the refusal as ViewsInvalid.
	FrontNotFirst string `json:"front_not_first,omitempty"`
	// ViewExcluded refuses a multiview step whose call names a picture that is
	// one of multiview.excluded_views (#1429): {view} is that view's label.
	// Required once excluded_views is declared.
	ViewExcluded string `json:"view_excluded,omitempty"`
	// ViewsUnsupported refuses a multiview step whose chosen Offering takes no
	// several views at all, such as the single-image shape of a locked model
	// (#433): {model} is the Offering's public name. Nothing runs, so a call
	// never degrades to a single-image step with one of the pictures. A
	// Catalog without this copy words the refusal as ViewsInvalid.
	ViewsUnsupported string `json:"views_unsupported,omitempty"`
	// GroupNotReadyOrdered refuses the Agent's three-view group call for an
	// ordered multiview Offering when the group's front view is not finished
	// (#752); a group with its front but too few finished views keeps
	// GroupNotReady (#796 review). Empty falls back to GroupNotReady.
	GroupNotReadyOrdered string `json:"group_not_ready_ordered,omitempty"`
	// GroupsContext is the Agent's per-turn block of the session's listed
	// three-view groups (#630): {groups} is one GroupsContextLine per group,
	// newest first. A view the person started on the card never reaches the
	// Agent as a tool result, so the run ID and the view states are read from
	// the groups every turn. It also follows GroupNotFound, so a refusal names
	// the right run IDs. Empty keeps the block out.
	GroupsContext string `json:"groups_context,omitempty"`
	// GroupsContextLine is one group of GroupsContext: {run} is its run ID and
	// {views} each view as key=status, joined by multiview.view_separator.
	GroupsContextLine string `json:"groups_context_line,omitempty"`
	// GroupTaskNamed follows GroupNotFound when the value the Agent passed as
	// the group is the Task or the picture of one view of a listed group
	// (#630): {value} is that value and {run} the group's run ID.
	GroupTaskNamed string `json:"group_task_named,omitempty"`
}

// ChatPendingApprovalsSchema is application.chat.pending_approvals. It is
// server-only: the browser learns each approval's expiry from the projection.
type ChatPendingApprovalsSchema struct {
	// TTLSeconds is how long a pending approval stays approvable, counted from
	// the moment it started waiting.
	TTLSeconds int `json:"ttl_seconds"`
	// MaximumListed bounds one session's pending-approval projection.
	MaximumListed int `json:"maximum_listed"`
	// MonitorIntervalMilliseconds and MonitorBatchSize drive the background
	// sweep that posts results of approvals decided after their turn ended.
	MonitorIntervalMilliseconds int `json:"monitor_interval_milliseconds"`
	MonitorBatchSize            int `json:"monitor_batch_size"`
	// Messages are the assistant messages posted into the session. Fields:
	// {model}.
	Messages ChatPendingApprovalMessages `json:"messages"`
}

// ChatToolReferenceCapacityNote words what the turn's picked model does with
// reference pictures: Single for a model that takes one ({model}), Multiple for
// one that takes up to {count} pictures ({model}, {count}). Settings lists the
// settings the selected Offering declares for the person ({model},
// {settings}); the runtime fills {settings} from the Offering's parameters.
type ChatToolReferenceCapacityNote struct {
	Single   string `json:"single"`
	Multiple string `json:"multiple"`
	NoPrompt string `json:"no_prompt,omitempty"`
	Settings string `json:"settings,omitempty"`
}

// ChatPendingApprovalMessages are the texts of a late decision's messages.
type ChatPendingApprovalMessages struct {
	Started   string `json:"started"`
	Succeeded string `json:"succeeded"`
	// SucceededWithNote replaces Succeeded when the step used only some of the
	// reference pictures it was given (#329 E). Fields: {note} (the
	// reference-limit note, runtime.generation_messages, which already names
	// the model, so this text does not: #329 note 99647). Empty keeps
	// Succeeded.
	SucceededWithNote string `json:"succeeded_with_note,omitempty"`
	// SourceModel adds the 3D model a processing step really used to the
	// finished text (#1462): {result} is that text, {source} the model, written
	// as SourceVersion ({handle}, {version}) when its version is known, else by
	// its handle. Empty leaves the finished text alone.
	SourceModel   string `json:"source_model,omitempty"`
	SourceVersion string `json:"source_version,omitempty"`
	Denied        string `json:"denied"`
	SubmitFailed  string `json:"submit_failed"`
	// FailedMayHaveCharged frames the public text of an approved step's failed
	// Task ({detail}) when the provider may already have charged for it and
	// the failure names no reason of its own (#1285). Empty posts the public
	// text alone.
	FailedMayHaveCharged string `json:"failed_may_have_charged,omitempty"`
	// Expired is posted once when an approval waited past its expiry without a
	// decision; Cancelled when the turn was stopped before the approval card
	// could be handed over to the person.
	Expired   string `json:"expired"`
	Cancelled string `json:"cancelled"`
	// DeniedExtraCredits (credit-priced Offerings) and DeniedNativeExtra
	// (native-quote Offerings) replace Denied when the refused step also asked
	// to spend extra credits (extra export formats, billed options). They say in
	// one or two sentences that the step was not done and how to continue, and
	// repeat no amount (the approval card showed them, #870). The only field is
	// {model}.
	DeniedExtraCredits string `json:"denied_extra_credits"`
	DeniedNativeExtra  string `json:"denied_native_extra,omitempty"`
	// ExtraItemsSeparator joined the add-on names of the former denial text; no
	// text reads it since #870. The key stays so a Schema that declares it still
	// loads (the Catalog decoder rejects unknown fields).
	ExtraItemsSeparator string `json:"extra_items_separator"`
}

// ChatApprovalPolicySchema is application.chat.approval_policy. Modes are
// "auto", "manual" and "budget". Capabilities listed here need a human
// decision in manual mode; every other capability is approved by policy.
// Budget mode approves an Agent step inside the plan and total credit budget a
// person approved (#103); the manual rules still decide a step no active plan
// covers and every step the browser started.
type ChatApprovalPolicySchema struct {
	DefaultMode                string                      `json:"default_mode"`
	Modes                      []string                    `json:"modes"`
	ManualApprovalCapabilities []schemacontract.Capability `json:"manual_approval_capabilities"`
	// ManualCreditsThreshold is the per-step credit estimate from which manual
	// mode asks a person, whatever the capability is (#490). The capability list
	// answers "which kinds of step this deployment cards"; this answers "and
	// which steps are too expensive to run without one", so a costly processing
	// step cannot slip through on a capability that is not listed. It is the
	// same estimate the approval card shows (base plus extra). 0 disables the
	// rule and leaves the capability list as the only manual rule; a Catalog
	// that does not declare the field (every one written before #490) reads as 0.
	// Server-only: the browser cannot price a step before it is frozen.
	ManualCreditsThreshold int `json:"manual_credits_threshold"`
	// GenerationCheckpoint is, per approval mode, the checkpoint window of a
	// session (#702): after every that many approved steps of the session,
	// the next step asks a person once on its approval card. Only auto and
	// budget have one; strict asks for every step. Server-only.
	GenerationCheckpoint map[string]int `json:"generation_checkpoint,omitempty"`
	// SeriesContinuation is, per approval mode, how the later views of a
	// three-view group go on without a person (#808): "every_view" (auto and
	// approve: the views only count toward the checkpoint window) or
	// "after_first_approval" (strict: the person's approval of the group's
	// first view is the consent of the whole group). A mode without a value
	// never continues a group by itself. Server-only.
	SeriesContinuation map[string]string `json:"series_continuation,omitempty"`
	// Budget is the production-plan budget of budget mode. Server-only.
	Budget ChatApprovalBudgetSchema `json:"budget"`
	// Prompt is what the Agent is told about the session's approval mode
	// (#7). It is server-only: the browser reads the three fields above and
	// the mode names from content messages (ui.workspace.approval.*).
	Prompt ChatApprovalPromptSchema `json:"prompt"`
}

// ChatApprovalBudgetSchema is application.chat.approval_policy.budget. It
// bounds a production plan the Agent proposes and the credits a person
// approves per credit unit (#120: units are limited separately and never
// added); the server re-estimates every step from the Catalog instead of
// trusting the Agent's numbers.
type ChatApprovalBudgetSchema struct {
	// MaxCredits bounds the limit of each unit of a plan.
	MaxCredits           int `json:"max_credits"`
	MaxSteps             int `json:"max_steps"`
	MaxTitleCharacters   int `json:"max_title_characters"`
	MaxPurposeCharacters int `json:"max_purpose_characters"`
	// #251: bounds of the plan's acceptance criteria, checkpoints and
	// contingencies. The thresholds themselves are server-derived, so the
	// Agent's arguments name check ids only.
	MaxAcceptanceCriteria  int `json:"max_acceptance_criteria"`
	MaxChecksPerCheckpoint int `json:"max_checks_per_checkpoint"`
	MaxContingencies       int `json:"max_contingencies"`
	MaxWaivedCheckpoints   int `json:"max_waived_checkpoints"`
	// Acceptance words the final-delivery criteria the server derives from the
	// purpose budget and the frozen brief.
	Acceptance ChatApprovalBudgetAcceptanceSchema `json:"acceptance"`
	// ContextTemplate is appended to the Agent's system context in budget mode.
	// Fields: {state} (the state's label), {limit}, {spent}, {reserved},
	// {remaining}, {plan}. The amounts are listed per unit, each with its
	// label, joined by UnitSeparator.
	ContextTemplate string `json:"context_template"`
	// LegacyUnitLabel names the legacy bucket (historical integer credit
	// estimates) in the Agent context and the session messages; a provider
	// unit keeps its own label from the Offering's native pricing (#120).
	LegacyUnitLabel string `json:"legacy_unit_label"`
	// UnitSeparator joins the amounts of different units, which are listed
	// side by side and never added.
	UnitSeparator string `json:"unit_separator"`
	// AutoApprovalNote and CompletedNote fill the ContextTemplate's
	// {auto_approval} placeholder (#410). They are one sentence each because the
	// plan's state decides which one is true: a plan that may still spend says
	// its steps are approved by budget, and a finished one says nothing more is.
	AutoApprovalNote string `json:"auto_approval_note"`
	CompletedNote    string `json:"completed_note"`
	// NoPlanState and NoPlanText render {state} and {plan} before the session
	// has a plan at all.
	NoPlanState string `json:"no_plan_state"`
	NoPlanText  string `json:"no_plan_text"`
	// States labels the plan states the runtime may report and declares what
	// each one means to the browser (its role). The IDs are fixed by
	// internal/budget.
	States []ChatApprovalBudgetState `json:"states"`
	// Messages are the session messages posted when a plan card is decided or
	// expires. Fields: {title}, {limit}, {remaining}, each listed per unit.
	Messages ChatApprovalBudgetMessages `json:"messages"`
	// ToolMessages are the Agent-facing tool result of propose_production_plan
	// in each state, so the execution layer keeps no English copy (#103
	// review B4).
	ToolMessages ChatApprovalBudgetToolMessages `json:"tool_messages"`
	// Continuation is the turn the server starts when the person approves a
	// plan, so the Agent runs it without being told to start (#134).
	Continuation ChatApprovalBudgetContinuation `json:"continuation"`
}

// ChatApprovalBudgetAcceptanceSchema words the plan's acceptance criteria
// (#251). Criteria maps a server check id to a template filled from the
// purpose budget: {minimum}, {maximum}, {purpose}. A range template replaces
// it when the frozen check declares both a lower and an upper bound, so the
// card states the same standard the checkpoint evaluates. A check without a
// template produces no criterion. PurposeLine names the purpose the plan was
// built for ({purpose}); Report tells the Agent to answer each criterion in
// its final report.
type ChatApprovalBudgetAcceptanceSchema struct {
	PurposeLine   string            `json:"purpose_line"`
	Criteria      map[string]string `json:"criteria"`
	RangeCriteria map[string]string `json:"range_criteria,omitempty"`
	Report        string            `json:"report"`
}

// ChatApprovalBudgetContinuation is the turn that follows a plan approval
// (#134), like the turn that carries a choice card's answer (#321).
type ChatApprovalBudgetContinuation struct {
	// Message is the turn's user message, shown in the chat as the person's
	// go-ahead. Field: {title}.
	Message string `json:"message"`
	// AgentTemplate follows that message in the Agent's request only: it says
	// the plan was approved on its card and the steps run now.
	AgentTemplate string `json:"agent_template"`
}

// ChatApprovalBudgetToolMessages is the Agent-facing result of the plan tool.
type ChatApprovalBudgetToolMessages struct {
	Proposed  string `json:"proposed"`
	Active    string `json:"active"`
	Exhausted string `json:"exhausted"`
	Closed    string `json:"closed"`
}

// ChatApprovalBudgetState is the person-facing label of one plan state and
// its role (#120): the meaning the browser acts on, so the UI never keeps its
// own table of which state waits for a decision, spends, ended or was refused.
type ChatApprovalBudgetState struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Role is one of the ChatApprovalBudgetRole* values.
	Role string `json:"role"`
	// Note replaces the budget block's {auto_approval} sentence while a plan
	// is in this state (#564): only a plan that may spend is approved by
	// budget. Empty keeps auto_approval_note (completed_note for completed).
	Note string `json:"note,omitempty"`
}

// Roles of a production plan state (#120). Pending waits for the person's
// decision; active may spend; ended is decided and finished (used up or
// replaced) but still shown; denied was refused and is not shown.
const (
	ChatApprovalBudgetRolePending = "pending"
	ChatApprovalBudgetRoleActive  = "active"
	ChatApprovalBudgetRoleEnded   = "ended"
	ChatApprovalBudgetRoleDenied  = "denied"
)

// PublicChatApprovalBudgetState is one plan state the browser may see: its ID
// and role. Labels reach the browser as ui.studio.plan.state.* messages.
type PublicChatApprovalBudgetState struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

// ChatApprovalBudgetMessages are the texts posted to the session for a plan
// decision. None of them posts an approval card: a plan decision is read from
// the pending-approvals projection.
type ChatApprovalBudgetMessages struct {
	Approved string `json:"approved"`
	Denied   string `json:"denied"`
	Expired  string `json:"expired"`
	// Exhausted is posted once when the approved plan spends its last credit.
	Exhausted string `json:"exhausted"`
}

// PublicChatApprovalPolicy is the browser's view of
// chat.approval_policy: the modes and the capabilities a person still decides
// in manual mode. The Agent's texts (ChatApprovalPolicySchema.Prompt) stay on
// the server.
type PublicChatApprovalPolicy struct {
	DefaultMode                string                      `json:"default_mode"`
	Modes                      []string                    `json:"modes"`
	ManualApprovalCapabilities []schemacontract.Capability `json:"manual_approval_capabilities"`
	// BudgetStates are the plan states the runtime may report with their
	// roles, so the browser labels a state and acts on its role instead of
	// keeping its own list (#103 review F7, #120). Empty means the deployment
	// declares no budget plan.
	BudgetStates []PublicChatApprovalBudgetState `json:"budget_states,omitempty"`
}

// ChatApprovalPromptSchema is application.chat.approval_policy.prompt. The
// server appends ContextTemplate to the Agent's system context on every model
// request, filled with the session's real (normalized) approval mode, so the
// Agent states the mode from a fact instead of guessing it.
type ChatApprovalPromptSchema struct {
	// ContextTemplate fields: {mode} (the mode's label), {description}.
	ContextTemplate string `json:"context_template"`
	// Modes carries the label and description of every mode the policy offers.
	Modes []ChatApprovalPromptMode `json:"modes"`
}

// ChatApprovalPromptMode is the Agent-facing text of one approval mode.
type ChatApprovalPromptMode struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Description tells the Agent which paid steps wait for the person's
	// approval card in this mode.
	Description string `json:"description"`
}

// Mode returns the Agent-facing text of an approval mode.
func (prompt ChatApprovalPromptSchema) Mode(id string) (ChatApprovalPromptMode, bool) {
	for _, mode := range prompt.Modes {
		if mode.ID == id {
			return mode, true
		}
	}
	return ChatApprovalPromptMode{}, false
}

type ChatAPISchema struct {
	Fields         ChatAPIFields           `json:"fields"`
	ResponseFields ChatAPIResponseFields   `json:"response_fields"`
	Attachment     ChatAttachmentAPIFields `json:"attachment"`
	// SelectionMask names the members of the selectionMask request object
	// (#244). It is server-side only; the public projection publishes the
	// field name above.
	SelectionMask ChatAPISelectionMaskSchema `json:"selection_mask"`
	// Preference names the members of the preference rejection and signal
	// request and the edit body (#241). The browser reads them from the public
	// projection.
	Preference    ChatPreferenceAPIFields    `json:"preference,omitempty"`
	StyleLock     ChatStyleLockAPIFields     `json:"style_lock"`
	PromptEnhance ChatPromptEnhanceAPISchema `json:"prompt_enhance"`
	// SessionList bounds the paged session list (server side only).
	SessionList ChatSessionListSchema `json:"session_list"`
	// MessageList bounds a paged read of one conversation (server side only).
	MessageList ChatMessageListSchema `json:"message_list"`
	// TurnIdempotency bounds the optional Idempotency-Key of the request that
	// starts a turn (#665): how long a key keeps naming the turn it started and
	// the longest key accepted. Server side only.
	TurnIdempotency ChatTurnIdempotencySchema `json:"turn_idempotency"`
	// SessionGroups is how the browser groups the session list by where a
	// session came from (#332): the declared order is the order the groups are
	// shown in, and each group's label is the content.messages key of its name.
	// Empty leaves the list flat, as it was before. The browser reads it from
	// the public projection; it never keeps its own list of sources.
	SessionGroups []ChatSessionGroupSchema `json:"session_groups,omitempty"`
}

// ChatSessionGroupSchema is one group of the session list (#332): the sessions
// whose source member equals Source are listed under Label, which is the
// content.messages key of the group's name in the reader's locale.
type ChatSessionGroupSchema struct {
	Source string `json:"source"`
	Label  string `json:"label"`
}

// ChatPreferencesSchema is application.chat.preferences (#241): the session's
// record of chosen and refused directions. Entry and direction bounds are in
// characters. The context template frames the rendered items between two
// markers and says they are background, not instructions; the item templates
// name a direction, its handle and, for a rejection, its reason. The reason
// presets are the declared rejection reasons the browser offers and the prompt
// labels.
type ChatPreferencesSchema struct {
	MaximumEntries             int                          `json:"maximum_entries"`
	MaximumPromptItems         int                          `json:"maximum_prompt_items"`
	MaximumDirectionCharacters int                          `json:"maximum_direction_characters"`
	MaximumReasonCharacters    int                          `json:"maximum_reason_characters"`
	ContextTemplate            string                       `json:"context_template"`
	OpenMarker                 string                       `json:"open_marker"`
	CloseMarker                string                       `json:"close_marker"`
	SelectedItemTemplate       string                       `json:"selected_item_template"`
	RejectedItemTemplate       string                       `json:"rejected_item_template"`
	SignalItemTemplate         string                       `json:"signal_item_template"`
	ReasonJoinTemplate         string                       `json:"reason_join_template"`
	ReasonPresets              []ChatPreferenceReasonSchema `json:"reason_presets"`
}

// ChatPreferenceReasonSchema is one declared rejection reason. The ID is
// stored with a preference, so it is stable and language independent; the
// label is the browser and prompt text.
type ChatPreferenceReasonSchema struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// ChatPreferenceAPIFields names the members of a preference write. A rejection
// names the claimed candidate through the attachment member names plus a
// reason preset and free text; a weak signal names the signal and the claimed
// handles. An edit carries a direction, a reason and the active flag.
type ChatPreferenceAPIFields struct {
	ReasonPreset string `json:"reason_preset"`
	ReasonText   string `json:"reason_text"`
	Signal       string `json:"signal"`
	Handles      string `json:"handles"`
	Direction    string `json:"direction"`
	Active       string `json:"active"`
	// The read members. kind and source name the stored fact, alternatives
	// lists the unselected handles of the same result card, explicit marks a
	// person's action rather than a weak signal and user_edited marks an
	// edited record. ID, task_id, asset_id, handle and created_at reuse the
	// response and attachment member names.
	Kind         string `json:"kind"`
	Source       string `json:"source"`
	Alternatives string `json:"alternatives"`
	Explicit     string `json:"explicit"`
	UserEdited   string `json:"user_edited"`
}

type ChatStyleLockSchema struct {
	MaximumTextCharacters  int `json:"maximum_text_characters"`
	MaximumReferenceImages int `json:"maximum_reference_images"`
	// DirectTaskCapabilities names the capabilities whose direct prepare
	// requests (POST /api/v1/tasks/prepare) carry the lock. It is server-only:
	// the public projection keeps publishing the two bounds above.
	DirectTaskCapabilities []schemacontract.Capability `json:"direct_task_capabilities,omitempty"`
	// ReferenceCapabilities names the capabilities whose generation and
	// processing steps may carry the lock's reference pictures (#250). The
	// declared image capabilities keep the historical text and edit-scope
	// prompt; retexture takes the reference picture but never the style text.
	ReferenceCapabilities []schemacontract.Capability `json:"reference_capabilities,omitempty"`
	// PromptTemplate and EditScopeTemplate are English provider-prompt copy;
	// the generation tool and direct prepare fill them only for the declared
	// image capabilities.
	PromptTemplate    string `json:"prompt_template,omitempty"`
	EditScopeTemplate string `json:"edit_scope_template,omitempty"`
	// AgentContextTemplate states the lock to the Agent in the system prompt
	// ({enabled}, {text}, {references}). EnabledText and DisabledText are the
	// words the enabled placeholder takes.
	AgentContextTemplate string `json:"agent_context_template,omitempty"`
	EnabledText          string `json:"enabled_text,omitempty"`
	DisabledText         string `json:"disabled_text,omitempty"`
	// ReferencePurposeTemplate labels a retained style-lock picture in the
	// final prompt, keyed to its position by the reference_purposes mechanism.
	ReferencePurposeTemplate string `json:"reference_purpose_template,omitempty"`
	// SkipNote explains, in a processing result, why a style reference was not
	// written into a step that already carried a picture. UnsupportedNote
	// explains that the chosen service takes no reference picture at all.
	SkipNote        string `json:"skip_note,omitempty"`
	UnsupportedNote string `json:"unsupported_note,omitempty"`
	// Sources is the three-state origin of the effective style guide (#240):
	// project inherits the session's project, session uses this session's
	// lock, off injects nothing. The values are the only writable ones.
	Sources []string `json:"sources,omitempty"`
	// ProjectPromptTemplate is the provider-prompt suffix used when the
	// effective source is the project guide ({style}, {project}). It is
	// server-only and never enters the public projection.
	ProjectPromptTemplate string `json:"project_prompt_template,omitempty"`
}

// ChatVisualAnchorsSchema is application.chat.visual_anchors (#250). Anchors
// are session-level identity and style references that a generation call can
// name without the person re-selecting pictures. Bounds are in characters and
// pictures; templates are Server-owned Agent copy.
type ChatVisualAnchorsSchema struct {
	MaximumAnchors               int `json:"maximum_anchors"`
	MaximumReferences            int `json:"maximum_references"`
	MaximumNameCharacters        int `json:"maximum_name_characters"`
	MaximumDescriptionCharacters int `json:"maximum_description_characters"`
	// Kinds declares the anchor kinds. A kind's reference purpose template
	// labels its pictures in the final generation prompt ({name}).
	Kinds           []ChatVisualAnchorKindSchema `json:"kinds"`
	ContextTemplate string                       `json:"context_template"`
	OpenMarker      string                       `json:"open_marker"`
	CloseMarker     string                       `json:"close_marker"`
	EmptyText       string                       `json:"empty_text"`
	ItemTemplate    string                       `json:"item_template"`
	PrecedenceNote  string                       `json:"precedence_note"`
	PromptHint      string                       `json:"prompt_hint"`
	NoteTemplate    string                       `json:"note_template"`
	InvalidTemplate string                       `json:"invalid_template"`
	// ReferenceCountTemplate fills an anchor item's {references}.
	ReferenceCountTemplate string `json:"reference_count_template"`
	// ReferenceLabelTemplate and DroppedLabelTemplate label an anchor picture
	// in the vision context ({name}, {index}, {kind}).
	ReferenceLabelTemplate string `json:"reference_label_template"`
	DroppedLabelTemplate   string `json:"dropped_label_template"`
	// ReferenceUnavailableTemplate refuses a generation step whose anchor
	// picture cannot be read any more (deleted or expired), naming the stored
	// anchor handle ({handle}) instead of a generic generation failure (#250).
	ReferenceUnavailableTemplate string `json:"reference_unavailable_template"`
	// ReferenceInvalidMessage refuses an anchor write whose picture did not verify (#1300). Empty uses InvalidTemplate.
	ReferenceInvalidMessage string `json:"reference_invalid_message"`
	// SavedMessage, RemovedMessage and DeclinedMessage word the anchor tool's
	// result; the turn's locale translates them.
	SavedMessage    string `json:"saved_message"`
	RemovedMessage  string `json:"removed_message"`
	DeclinedMessage string `json:"declined_message"`
}

type ChatVisualAnchorKindSchema struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// ReferencePurposeTemplate labels one picture of this kind in the final
	// generation prompt ({name}).
	ReferencePurposeTemplate string `json:"reference_purpose_template"`
}

type ChatStyleLockAPIFields struct {
	Enabled    string `json:"enabled"`
	Text       string `json:"text"`
	References string `json:"references"`
	// Source is the three-state style-lock origin (#240): project, session
	// or off. Empty leaves the field out for historical Catalogs.
	Source string `json:"source,omitempty"`
}

// ChatMessageListSchema is the paging contract of a conversation's messages:
// the page size used when a request asks for paging without a limit, and the
// largest page a request may ask for. A request without paging parameters
// still reads the whole conversation.
type ChatMessageListSchema struct {
	DefaultPageSize int `json:"default_page_size"`
	MaximumPageSize int `json:"maximum_page_size"`
}

// ChatTurnIdempotencySchema is the contract of the Idempotency-Key a browser
// sends with the request that starts a turn (#665). A repeat of the same key
// with the same request, within RetentionSeconds of the turn it started,
// answers that turn again instead of starting another; a key longer than
// MaximumKeyBytes is refused before anything is read.
type ChatTurnIdempotencySchema struct {
	RetentionSeconds int `json:"retention_seconds"`
	MaximumKeyBytes  int `json:"maximum_key_bytes"`
}

// ChatSessionListSchema is the paging contract of the session list: the page
// size used when a request asks for paging without a limit, and the largest
// page a request may ask for.
type ChatSessionListSchema struct {
	DefaultPageSize int `json:"default_page_size"`
	MaximumPageSize int `json:"maximum_page_size"`
}

// ChatAttachmentAPIFields names the members of one attachment object, in
// message responses and in the attachment and selection request fields.
type ChatAttachmentAPIFields struct {
	Handle    string `json:"handle"`
	Kind      string `json:"kind"`
	Role      string `json:"role"`
	AssetID   string `json:"asset_id"`
	TaskID    string `json:"task_id"`
	CaptureID string `json:"capture_id"`
	ImageSlot string `json:"image_slot"`
	Purpose   string `json:"purpose"`
	URL       string `json:"url"`
	// Token is the member of a mention that holds the text the person wrote
	// (a request-only member of the `mentions` field).
	Token string `json:"token"`
	// CanvasLayers is the request-only member of the artboard snapshot claim
	// that counts the visible layers it flattens (#272).
	CanvasLayers string `json:"canvas_layers"`
	// CanvasSources is the request-only member of the artboard snapshot claim
	// that lists the picture URLs of the layers it flattens (#189). Optional:
	// without it a snapshot names no source Tasks.
	CanvasSources string `json:"canvas_sources"`
}

// ChatAPISelectionMaskSchema names the members of the selectionMask request
// object of a canvas turn (#244): the mask asset the person painted. The
// service verifies the asset for the owner, measures it and freezes the result
// with the turn; a mask that does not hold refuses the turn.
type ChatAPISelectionMaskSchema struct {
	MaskAssetID string `json:"mask_asset_id"`
}

type ChatPromptEnhanceAPISchema struct {
	PromptField               string                                    `json:"prompt_field"`
	CapabilityField           string                                    `json:"capability_field"`
	ModelField                string                                    `json:"model_field"`
	ResultField               string                                    `json:"result_field"`
	PromptResultField         string                                    `json:"prompt_result_field"`
	NegativePromptResultField string                                    `json:"negative_prompt_result_field"`
	ErrorField                string                                    `json:"error_field"`
	DefaultProfile            string                                    `json:"default_profile"`
	CapabilityProfiles        map[schemacontract.Capability]string      `json:"capability_profiles"`
	Profiles                  map[string]ChatPromptEnhanceProfileSchema `json:"profiles"`
	Temperature               float64                                   `json:"temperature"`
}

type ChatPromptEnhanceProfileSchema struct {
	SystemPrompt          string `json:"system_prompt"`
	LengthRulePlaceholder string `json:"length_rule_placeholder"`
	BoundedLengthRule     string `json:"bounded_length_rule"`
	UnboundedLengthRule   string `json:"unbounded_length_rule"`
	MaxLengthPlaceholder  string `json:"max_length_placeholder"`
	PromptField           string `json:"prompt_field"`
	NegativePromptField   string `json:"negative_prompt_field"`
	DefaultNegativePrompt string `json:"default_negative_prompt"`
}

type ChatAPIFields struct {
	Title                 string `json:"title"`
	CreativeDomain        string `json:"creative_domain"`
	Content               string `json:"content"`
	ImageURLs             string `json:"image_urls"`
	AspectRatio           string `json:"aspect_ratio"`
	PoseMode              string `json:"pose_mode"`
	AIModel               string `json:"ai_model"`
	Size                  string `json:"size"`
	ImageSize             string `json:"image_size"`
	Parameters            string `json:"parameters"`
	Skill                 string `json:"skill"`
	SkillID               string `json:"skill_id"`
	SkillName             string `json:"skill_name"`
	ReferenceImageIndices string `json:"reference_image_indices"`
	// DomainModels carries the model chosen per workspace domain, so a tool of
	// the other domain than the one in view still uses the user's choice.
	DomainModels string `json:"domain_models"`
	// Attachments carries structured claims about the images of the message
	// (capture lineage); Selection carries the objects selected on the
	// workspace. Both are verified server-side before use.
	Attachments        string `json:"attachments"`
	AttachmentPurposes string `json:"attachment_purposes"`
	Selection          string `json:"selection"`
	// Mentions carries the `@` references written in the message text; the
	// server verifies them, gives their objects handles and rewrites the text.
	Mentions string `json:"mentions"`
	// InputSource names the source the person chose for the turn (#266). The
	// only declared value is context.canvas_input_source: the selection is the
	// artboard snapshot taken at send time and the system binds it.
	InputSource string `json:"input_source"`
	// SelectionMask is the request member carrying the frozen selection mask
	// of a canvas turn (#244): an object holding mask_asset_id. Its claims are
	// verified by the service; a mask that does not hold refuses the turn.
	SelectionMask string `json:"selection_mask"`
	// Multiview carries the person's structured multiview request (#65):
	// {"group", "model", "views": [{"view", "task_id", "asset_id"}]}.
	Multiview    string `json:"multiview,omitempty"`
	FromID       string `json:"from_id"`
	TurnCanceled string `json:"turn_canceled"`
	// LastTurn is the repeated query member of a message deletion that
	// replaces the last turn (#645, regenerate or edit and resend): the IDs
	// of the turn's messages still to delete, this one included. The server
	// deletes only when they are exactly the session's last turn now.
	LastTurn string `json:"last_turn,omitempty"`
	// TurnBackgrounded is the response member of the background-continue
	// request (#137): true once the waiting turn was set to end without
	// cancelling its Tasks. TurnBackgroundAvailable is the member of the
	// availability read of the same route. Both are declared with
	// runtime.http.legacy_routes.chat_turn_background.
	TurnBackgrounded        string `json:"turn_backgrounded,omitempty"`
	TurnBackgroundAvailable string `json:"turn_background_available,omitempty"`
	// ApprovalMode is the request field of the session approval-mode write.
	ApprovalMode string `json:"approval_mode"`
	// Notes is the request field of the session settings-summary write.
	Notes string `json:"notes"`
	// Brief is the request field of the session production-brief write
	// (#103): a whole brief object.
	Brief string `json:"brief"`
	// ExplicitModel3D carries the 3D model the person explicitly picked for
	// this session (#103), so a production purpose may not replace it.
	ExplicitModel3D string `json:"explicit_model_3d,omitempty"`
	// ExplicitModelImage carries the 2D model the person explicitly picked for
	// this session (#239), so the Agent and a 2D purpose may not replace it.
	ExplicitModelImage string `json:"explicit_model_2d,omitempty"`
	// AgentScope is the request field of the session Agent-scope write.
	AgentScope string `json:"agent_scope"`
	// Decision is the request field of a pending-approval decision: approve,
	// deny, rerequest or drop, as the pending-approvals API declares.
	Decision string `json:"decision"`
	// ChoiceAnswer carries the answer to an in-chat choice card with a turn
	// (#321): {"choice_id", "option_id"} or {"choice_id", "use_default": true}.
	ChoiceAnswer string `json:"choice_answer"`
	// ReasoningEffort is the request field of the session thinking-level
	// write (#322): one of the levels the session's model offers.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// ChatModel is the request field of the session chat-model write (#322
	// Scope 5): the ID of an available model, or "" to follow the default.
	ChatModel string `json:"chat_model,omitempty"`
	// ProjectID carries the optional project a new session belongs to
	// (#240). Empty creates an unassigned session.
	ProjectID           string `json:"project_id,omitempty"`
	StyleLockEnabled    string `json:"style_lock_enabled,omitempty"`
	StyleLockText       string `json:"style_lock_text,omitempty"`
	StyleLockReferences string `json:"style_lock_references,omitempty"`
	StyleLockSkipped    string `json:"style_lock_skipped,omitempty"`
}

type ChatAPIResponseFields struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Count     string `json:"count"`
	Messages  string `json:"messages"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	ImageURLs string `json:"image_urls"`
	// Attachments is the message member listing its attachment objects.
	Attachments string `json:"attachments"`
	// Preferences is the session read member listing the active preference
	// records of the preference routes (#241).
	Preferences string `json:"preferences,omitempty"`
	// Multiview is the message member with the structured multiview request
	// a user message was sent with (#65); empty leaves it out.
	Multiview     string `json:"multiview,omitempty"`
	ToolCalls     string `json:"tool_calls"`
	ToolName      string `json:"tool_name"`
	ToolArguments string `json:"tool_arguments"`
	// ToolSummary is the compact result summary a read-only tool attaches to
	// its tool call (#103); empty leaves it out.
	ToolSummary string `json:"tool_summary,omitempty"`
	// UsedSkills is the assistant message member listing the Skills the turn
	// used, read from its persisted tool calls (#548); empty leaves it out.
	UsedSkills   string `json:"used_skills,omitempty"`
	MessageID    string `json:"message_id"`
	SessionID    string `json:"session_id"`
	Error        string `json:"error"`
	IsPending    string `json:"is_pending"`
	PendingTypes string `json:"pending_task_types"`
	Images       string `json:"images"`
	URL          string `json:"url"`
	TaskID       string `json:"task_id"`
	// ApprovalMode and EstimatedCredits carry the session approval mode and
	// the estimated credits of accepted tasks (session DTO) or of one step
	// (tool call DTO).
	ApprovalMode     string `json:"approval_mode"`
	EstimatedCredits string `json:"estimated_credits"`
	ParentSessionID  string `json:"parent_session_id,omitempty"`
	ParentMessageID  string `json:"parent_message_id,omitempty"`
	ParentTitle      string `json:"parent_title,omitempty"`
	ParentDeleted    string `json:"parent_deleted,omitempty"`
	// BranchCanvasCopied, BranchSceneCopied and BranchCapturesCopied are the
	// immediate branch creation result flags (#186). The 3D ones name whether
	// the current scene / captures were copied, never a point-in-time state.
	BranchCanvasCopied   string `json:"branch_canvas_copied,omitempty"`
	BranchSceneCopied    string `json:"branch_scene_copied,omitempty"`
	BranchCapturesCopied string `json:"branch_captures_copied,omitempty"`
	// Notes is the member carrying the session settings summary.
	Notes string `json:"notes"`
	// SelfCheck members (#246): the session's persisted 3D self-check records,
	// and the fields of one record. Status is the derived delivery state;
	// rounds/corrections are the server-side counters; checks and conclusion
	// are the record's evidence and written conclusion.
	SelfChecks       string `json:"self_checks,omitempty"`
	Status           string `json:"status,omitempty"`
	RoundsUsed       string `json:"rounds_used,omitempty"`
	RoundsLimit      string `json:"rounds_limit,omitempty"`
	RendersInRound   string `json:"renders_in_round,omitempty"`
	RendersLimit     string `json:"renders_limit,omitempty"`
	CorrectionsUsed  string `json:"corrections_used,omitempty"`
	CorrectionsLimit string `json:"corrections_limit,omitempty"`
	Checks           string `json:"checks,omitempty"`
	Conclusion       string `json:"conclusion,omitempty"`
	// Brief is the member carrying the session production brief (#103).
	Brief string `json:"brief,omitempty"`
	// Budget is the member carrying the session's current production budget:
	// limit, spent, reserved, remaining, state and the approved plan (#103).
	// Empty when the session has no plan or the Catalog predates budgets.
	Budget string `json:"budget,omitempty"`
	// ExplicitModel3D is the member carrying the 3D model the person
	// explicitly picked in the session (#103); empty leaves it out.
	ExplicitModel3D string `json:"explicit_model_3d,omitempty"`
	// ExplicitModelImage is the member carrying the 2D model the person
	// explicitly picked in the session (#239); empty leaves it out.
	ExplicitModelImage string `json:"explicit_model_2d,omitempty"`
	// Pick is the member carrying the session's picked candidate.
	Pick string `json:"pick"`
	// AgentScope is the member carrying the session's Agent scope.
	AgentScope string `json:"agent_scope"`
	// ApprovalSource is the tool-call field saying who approved the step.
	ApprovalSource string `json:"approval_source"`
	// GenerationModels is the session member carrying the model last sent in
	// each workspace domain (#318), so another browser restores the picker.
	// Empty (historical Catalogs) leaves the member out.
	GenerationModels string `json:"generation_models,omitempty"`
	// GenerationModelsRetired is the session member naming, per domain, the
	// retired model the session last sent with when GenerationModels carries
	// its successor instead (#329 follow-up), so the workspace says it switched.
	GenerationModelsRetired string `json:"generation_models_retired,omitempty"`
	// Thinking level and context members of the session reads (#322):
	// ReasoningEffort is the level the next turn sends ("" when the model
	// offers none), ReasoningLevels the model's own level values and
	// ReasoningDefault its default. ContextTokens is the context the last
	// model request of the session used (null while unknown), ContextWindow
	// the model's window (null when not declared). Compactions lists the
	// session's compaction records, each with CreatedAt, CompactionTrigger
	// ("manual" or "auto"), CompactedRounds and ThroughMessageID (the last
	// message the summary covers).
	ReasoningEffort  string `json:"reasoning_effort,omitempty"`
	ReasoningLevels  string `json:"reasoning_levels,omitempty"`
	ReasoningDefault string `json:"reasoning_default,omitempty"`
	ContextTokens    string `json:"context_tokens,omitempty"`
	// ContextVisionTokens is the estimated vision tokens of the session's
	// newest request (#247); ContextVisionTokenBudget is the effective
	// per-request token bound and ContextVisionBudget the effective picture
	// places, both for the session's current model. The estimates are never
	// the upstream's own count.
	ContextVisionTokens      string `json:"context_vision_tokens,omitempty"`
	ContextVisionTokenBudget string `json:"context_vision_token_budget,omitempty"`
	ContextVisionBudget      string `json:"context_vision_budget,omitempty"`
	ContextWindow            string `json:"context_window,omitempty"`
	Compactions              string `json:"compactions,omitempty"`
	CompactionTrigger        string `json:"compaction_trigger,omitempty"`
	CompactedRounds          string `json:"compacted_rounds,omitempty"`
	ThroughMessageID         string `json:"through_message_id,omitempty"`
	// Chat model members of the session model read (#322 Scope 5): ChatModel
	// is the model ID the next turn uses, ChatModelChosen the session's own
	// choice ("" when it follows the default), ChatModelDefault the
	// administrator's default, ChatModelFallback whether the choice is no
	// longer available so the default is used, ChatModels the available
	// models (each with ID and ChatModelName, the upstream model name).
	ChatModel         string `json:"chat_model,omitempty"`
	ChatModelChosen   string `json:"chat_model_chosen,omitempty"`
	ChatModelDefault  string `json:"chat_model_default,omitempty"`
	ChatModelFallback string `json:"chat_model_fallback,omitempty"`
	ChatModels        string `json:"chat_models,omitempty"`
	ChatModelName     string `json:"chat_model_name,omitempty"`
	// StyleLock is the session DTO member carrying the session style lock.
	StyleLock string `json:"style_lock,omitempty"`
	// ProjectID is the session DTO member naming the project the session
	// belongs to (#240); empty means unassigned and leaves the member out.
	ProjectID string `json:"project_id,omitempty"`
	// StyleLockSource is the session DTO member carrying the effective
	// three-state style source (#240): project, session or off.
	StyleLockSource string `json:"style_lock_source,omitempty"`
	// Source is the session DTO member saying where the session came from
	// (#332): the code's chat source for an ordinary session, its mcp source
	// for one an outside caller reached through the external MCP service. The
	// browser groups the session list by it (chat.api.session_groups). Empty
	// leaves the member out and the list flat.
	Source string `json:"source,omitempty"`
	// HasUnread and UnreadTaskCount are the session list members of the
	// unread marker (#1174): whether the owner has something in the session
	// they have not seen since they last viewed it, and how many items that
	// is. Only the session list carries them. Empty leaves the member out.
	HasUnread       string `json:"has_unread,omitempty"`
	UnreadTaskCount string `json:"unread_task_count,omitempty"`
}

type ChatDefaultsSchema struct {
	Title               string `json:"title"`
	BranchTitleTemplate string `json:"branch_title_template,omitempty"`
}

type ChatRolesSchema struct {
	System    string `json:"system"`
	User      string `json:"user"`
	Assistant string `json:"assistant"`
	Tool      string `json:"tool"`
}

type ChatStateSchema struct {
	PendingContent               string `json:"pending_content"`
	Active                       string `json:"active"`
	Done                         string `json:"done"`
	Error                        string `json:"error"`
	TurnQueued                   string `json:"turn_queued"`
	TurnRunning                  string `json:"turn_running"`
	TurnWaitingTask              string `json:"turn_waiting_task"`
	TurnDone                     string `json:"turn_done"`
	TurnError                    string `json:"turn_error"`
	PlaceholderStaleMilliseconds int    `json:"placeholder_stale_milliseconds"`
	FailedPromptPreviewChars     int    `json:"failed_prompt_preview_characters"`
	// TurnEndReasons are the strings stored with a finished turn to say why it
	// ended (#328). Optional: left out, no reason is recorded.
	TurnEndReasons ChatTurnEndReasonsSchema `json:"turn_end_reasons,omitzero"`
}

type ChatFrontendSchema struct {
	ConnectionTimeoutMilliseconds   int    `json:"connection_timeout_milliseconds"`
	FallbackPollMilliseconds        int    `json:"fallback_poll_milliseconds"`
	ReconnectCheckDelayMilliseconds int    `json:"reconnect_check_delay_milliseconds"`
	OptionStorageKey                string `json:"option_storage_key"`
	AddImagesEventName              string `json:"add_images_event_name"`
	ImageMIMEPrefix                 string `json:"image_mime_prefix"`
	ImageFileAccept                 string `json:"image_file_accept"`
	SendKey                         string `json:"send_key"`
	SendModifier                    string `json:"send_modifier"`
	LightboxCloseKey                string `json:"lightbox_close_key"`
	LightboxPreviousKey             string `json:"lightbox_previous_key"`
	LightboxNextKey                 string `json:"lightbox_next_key"`
	TextareaMaximumHeightPixels     int    `json:"textarea_maximum_height_pixels"`
	// ApprovalCardMaxHeightPixels bounds the approval card; the card scrolls
	// inside instead of growing the conversation (#103).
	ApprovalCardMaxHeightPixels int `json:"approval_card_max_height_pixels"`
	// ReviewThumbnailPixels is the edge of one self-check render thumbnail
	// (#103).
	ReviewThumbnailPixels int `json:"review_thumbnail_pixels"`
	// ReplyCollapseLines is how many lines of a settled Agent reply show
	// before it is folded (#103).
	ReplyCollapseLines            int    `json:"reply_collapse_lines"`
	OptimisticMessageIDPrefix     string `json:"optimistic_message_id_prefix"`
	OptimisticUserMessageID       string `json:"optimistic_user_message_id"`
	OptimisticAssistantMessageID  string `json:"optimistic_assistant_message_id"`
	FilenameQueryParameter        string `json:"filename_query_parameter"`
	DownloadFilenameMaxCharacters int    `json:"download_filename_max_characters"`
	DownloadTaskIDCharacters      int    `json:"download_task_id_characters"`
	DownloadExtension             string `json:"download_extension"`
	FallbackDownloadIdentifier    string `json:"fallback_download_identifier"`
	InternalAPIPathPrefix         string `json:"internal_api_path_prefix"`
	LegacyHiddenContentPrefix     string `json:"legacy_hidden_content_prefix"`
	LegacyHiddenContentSuffix     string `json:"legacy_hidden_content_suffix"`
	ProgressMaximum               int    `json:"progress_maximum"`
	// HandlePreviewDelayMilliseconds is how long the pointer rests on a picture handle ("@img3") in an
	// Agent message before its large preview shows; HandlePreviewMaximumPixels bounds the preview's
	// longer edge. The preview never takes pointer events.
	HandlePreviewDelayMilliseconds int `json:"handle_preview_delay_milliseconds"`
	HandlePreviewMaximumPixels     int `json:"handle_preview_maximum_pixels"`
	// BackgroundWaitPollMilliseconds is how often the composer asks, while a
	// turn streams and a Task of the session runs, whether the turn may stop
	// waiting with its Task continuing in the background (#137). Zero, or a
	// deployment without runtime.http.legacy_routes.chat_turn_background,
	// keeps the single stop button.
	BackgroundWaitPollMilliseconds int `json:"background_wait_poll_milliseconds,omitempty"`
	// StreamSilenceMilliseconds is how long the open chat stream may deliver no
	// frame before the client closes it and reconnects from its last event id
	// (#375). It must outlast chat.stream.heartbeat_milliseconds, or a healthy
	// quiet turn would read as a dead connection.
	StreamSilenceMilliseconds int `json:"stream_silence_milliseconds"`
	// StreamReconnectAttempts bounds those reconnects in a row without any frame
	// arriving on the new connection; past it the client reports the stream as
	// interrupted and recovers by polling (#375).
	StreamReconnectAttempts int `json:"stream_reconnect_attempts"`
}

type ChatThinkingSchema struct {
	// Enabled switches every vendor profile on or off. A model that matches
	// no profile is sent only standard OpenAI chat-completions fields (#253).
	Enabled bool `json:"enabled"`
	// ModelProfiles are the vendor extensions of models whose vendor declares
	// its own contract. The configured model name is matched
	// case-insensitively by prefix; the first matching profile wins.
	ModelProfiles []ChatThinkingModelProfile `json:"model_profiles,omitempty"`
}

// The wire APIs a chat model profile can be served on (wire_api).
const (
	ChatWireCompletions = "chat_completions"
	ChatWireResponses   = "responses"
)

// The kinds of thinking a chat model profile declares (thinking_kind, #377):
// none carries no thinking content at all, plaintext is the OpenAI-compatible
// reasoning_content string, encrypted is the vendor's own opaque reasoning item
// (Anthropic's signature and redacted_thinking, the Responses API's
// encrypted_content) that only the protocol which produced it can replay. The
// values are the Agent port's (agents.Reasoning*); a Catalog test holds the two
// vocabularies together.
const (
	ChatThinkingNone      = "none"
	ChatThinkingPlaintext = "plaintext"
	ChatThinkingEncrypted = "encrypted"
)

type ChatThinkingModelProfile struct {
	ModelPrefixes []string `json:"model_prefixes"`
	// RequestFields are top-level request body fields sent verbatim, e.g. a
	// vendor's thinking switch. The thinking level is not one of them: it is
	// EffortField (#322).
	RequestFields map[string]json.RawMessage `json:"request_fields,omitempty"`
	// EffortField is the top-level request field the session's thinking level
	// is written to (for example "reasoning_effort"). EffortLevels are the
	// vendor's own level values for this model family, in display order, and
	// DefaultEffort is sent when the session chose none or chose a level this
	// profile does not offer (another model). The three are declared together
	// or not at all; without them the model offers no level choice (#322).
	EffortField   string   `json:"effort_field,omitempty"`
	EffortLevels  []string `json:"effort_levels,omitempty"`
	DefaultEffort string   `json:"default_effort,omitempty"`
	// TurnEfforts are the levels of the requests that are not a conversation
	// turn, by kind: title (the first turn's title), summary (a context
	// compaction) and prompt_enhance (#382). A conversation turn keeps the
	// level the session chose; these requests run beside it and need far less
	// thinking, so the model family declares a cheaper level for each. A kind
	// the map leaves out, or a level the profile does not offer, falls back to
	// DefaultEffort, as a session's choice does.
	TurnEfforts map[string]string `json:"turn_efforts,omitempty"`
	// ContextWindowTokens is the model family's context window in tokens, as
	// the vendor documents it; 0 means not declared, and the composer then
	// shows only the tokens used (#322).
	ContextWindowTokens int `json:"context_window_tokens,omitempty"`
	// StreamIncludeUsage overrides chat.agent.stream_include_usage for this
	// model family: whether a streamed request asks for token usage with
	// stream_options.include_usage. Nil keeps the agent-level value (#322).
	StreamIncludeUsage *bool `json:"stream_include_usage,omitempty"`
	// OmitTemperature leaves temperature out of every request to this model
	// family (Agent turn, title, compaction summary, prompt enhancement and
	// the connection test): the upstream accepts only its own default value
	// (#401). Without it a request carries chat.agent.temperature.
	OmitTemperature bool `json:"omit_temperature,omitempty"`
	// WireAPI is the HTTP API the model family is served on: chat_completions
	// (the default, chat.agent.endpoint_path) or responses (the OpenAI
	// Responses API, chat.agent.responses_endpoint_path, #401). One connection
	// can carry models of both: each request goes to the wire its model's
	// profile declares, for every kind of request (Agent turn, title,
	// compaction summary, prompt enhancement, connection test). On the
	// responses wire the thinking level is always written to reasoning.effort
	// whatever effort_field's name says (the field then only declares that the
	// profile offers levels), and the wire has no request_fields,
	// reasoning_passback or stream_include_usage: the catalog refuses them
	// together with it.
	WireAPI string `json:"wire_api,omitempty"`
	// ChatCompletionsTools says whether the model family can run function
	// tools on /v1/chat/completions. false marks a family whose tool calling
	// needs another wire: an Agent turn always carries tools, so such a model
	// is not offered for conversation turns on chat completions, while
	// requests without tools (title, summary, prompt enhancement, the
	// connection test) may still use it. A family served on the responses wire
	// (wire_api) runs its tools there, whatever this says. Omitted means it
	// can (#401).
	ChatCompletionsTools *bool `json:"chat_completions_tools,omitempty"`
	// ReasoningPassback returns each assistant message's reasoning_content in
	// later requests of the same tool loop, as the vendor contract requires.
	ReasoningPassback bool `json:"reasoning_passback"`
	// ThinkingKind is how the model family carries its thinking: none (also the
	// value of a profile that declares nothing), plaintext as reasoning_content
	// or encrypted as the vendor's opaque reasoning item. It is what marks a
	// reply's reasoning with its source, so that an item is only ever sent back
	// to the same connection, model, wire and kind, and a model that carries no
	// thinking is sent none. A profile that passes reasoning back must declare
	// plaintext; a profile on the responses wire carries encrypted items (#377).
	ThinkingKind string `json:"thinking_kind,omitempty"`
	// DSMLToolCalls lets the orchestrator read DeepSeek-style DSML tool calls
	// written into the reply text (#253); chat.dsml stays off otherwise.
	DSMLToolCalls bool `json:"dsml_tool_calls,omitempty"`
}

// ChatAgentRetrySchema is the retry of a model call after a transient failure
// (#509): HTTP 408, 429 that error_mapping does not read as a used-up quota,
// 500, 502, 503 and 504, a broken connection, no first byte in time, and a
// stream that reported an error or stopped before its end. Only streamed Agent
// rounds are retried, and only while they have passed nothing on to the
// person; a non-streamed call (title, context summary, prompt enhancement,
// connection test) is sent once.
type ChatAgentRetrySchema struct {
	// MaxAttempts is how many times one call is sent at most, the first
	// included.
	MaxAttempts int `json:"max_attempts"`
	// InitialBackoffMillis is the wait before the second attempt; each later
	// wait doubles, up to MaxBackoffMillis.
	InitialBackoffMillis int `json:"initial_backoff_millis"`
	MaxBackoffMillis     int `json:"max_backoff_millis"`
	// MaxRetryAfterSeconds bounds the upstream's Retry-After: a failure that
	// asks for a longer wait is not retried. The wait is the longer of the
	// backoff and the Retry-After.
	MaxRetryAfterSeconds int `json:"max_retry_after_seconds"`
	// EmptyResponseRetries is how many times a streamed Agent round that
	// answered with no text and no tool call is sent again, apart from
	// MaxAttempts (#638). 0 sends it once; the turn then ends with the
	// empty_response end reason. A round in which the model drew a picture
	// itself is never sent again (it is billed as a generated image): the turn
	// ends with the inline_image end reason.
	EmptyResponseRetries int `json:"empty_response_retries,omitempty"`
}

// ChatAgentQuotaMuteSchema is chat.agent.quota_mute (#640): how a gateway's
// mute after a used-up quota is read. A gateway that saw a connection's
// upstream refuse with a used-up quota (429 quota_exceeded) mutes the target
// and answers later calls itself with HTTPStatus ("all targets muted until
// ..."). Within WindowSeconds of the connection's last used-up quota, such an
// answer whose body contains one of ContainsAny (case-insensitive) is the same
// used-up quota, with the class it had: it is not retried, and the person reads
// the quota text, not a generic failure. Outside the window, or without an
// earlier used-up quota, it stays the transient status it is.
type ChatAgentQuotaMuteSchema struct {
	WindowSeconds int      `json:"window_seconds"`
	HTTPStatus    int      `json:"http_status"`
	ContainsAny   []string `json:"contains_any"`
}

// ChatAgentRequestPicturesSchema is chat.agent.request_pictures: every picture
// the Agent may see is re-encoded into Format before the vision budget counts
// its bytes and before the request goes out. A picture with transparency is
// first composited over BackgroundColor (the alpha_flatten convention); a JPEG
// that needs no EXIF rotation is kept as it is; a picture over MaxPixels is
// not decoded and is kept as it is. Pictures are never resized here.
//
// Upstream limits as confirmed so far: OpenAI confirmed a single request body
// limit of 30 MB (asked on 2026-11-24). Plinth sets no request body limit and
// no downscaling ladder today; it only sends inline pictures as JPEG to make
// them smaller. context.vision.maximum_bytes (16 MiB) is a picture byte budget
// and counts the encoded bytes. /v1/responses requests of 10–12 MB were once
// seen to fail at once while being sent over the internal LLMS gateway's
// WebSocket channel; that channel has since been closed on the gateway side,
// and the failure is still being watched.
type ChatAgentRequestPicturesSchema struct {
	// Format is the declared encoding; only "jpeg" is supported.
	Format string `json:"format"`
	// Quality is the JPEG quality, 1–100.
	Quality         int    `json:"quality"`
	BackgroundColor string `json:"background_color"`
	MaxPixels       int64  `json:"max_pixels"`
}

type ChatAgentSchema struct {
	AdapterKey        string              `json:"adapter_key"`
	ConnectionID      string              `json:"connection_id,omitempty"`
	BaseURLSetting    string              `json:"base_url_setting"`
	APIKeySetting     string              `json:"api_key_setting"`
	ModelSetting      string              `json:"model_setting"`
	EndpointPath      string              `json:"endpoint_path"`
	AuthorizationName string              `json:"authorization_header"`
	AuthorizationType string              `json:"authorization_type"`
	Temperature       float64             `json:"temperature"`
	Thinking          *ChatThinkingSchema `json:"thinking,omitempty"`
	Stream            bool                `json:"stream"`
	// ResponsesEndpointPath is the Responses API's path under the connection's
	// base URL, for the model profiles that declare wire_api responses; it is
	// required when one does, and not read otherwise (#401).
	ResponsesEndpointPath string `json:"responses_endpoint_path,omitempty"`
	// StreamIncludeUsage asks a streamed request for token usage with
	// stream_options.include_usage, unless the model's thinking profile says
	// otherwise (#322). The usage feeds the composer's context meter.
	StreamIncludeUsage bool `json:"stream_include_usage,omitempty"`
	// ContextWindowSetting names the runtime setting that may override the
	// context window of the configured model per deployment (#322); its empty
	// value keeps the profile's context_window_tokens.
	ContextWindowSetting  string `json:"context_window_setting,omitempty"`
	Vision                bool   `json:"vision"`
	RequestTimeoutSeconds int    `json:"request_timeout_seconds"`
	// FirstByteTimeoutSeconds bounds how long one streamed model call waits
	// for its first frame, the response headers included; a call that gets
	// none in time fails as transient and may be retried (#509). 0 or absent:
	// only request_timeout_seconds bounds the call.
	FirstByteTimeoutSeconds int `json:"first_byte_timeout_seconds,omitempty"`
	// RoundTimeoutSeconds bounds one streamed Agent round: a call with all its
	// retries and the waits between them (#509). 0 or absent: no bound beyond
	// each attempt's request_timeout_seconds.
	RoundTimeoutSeconds int `json:"round_timeout_seconds,omitempty"`
	// Retry is how a model call meets a transient failure (#509); absent: it
	// is sent once.
	Retry *ChatAgentRetrySchema `json:"retry,omitempty"`
	// QuotaMute reads a gateway's mute after a used-up quota as that quota
	// (#640); absent: such an answer stays transient.
	QuotaMute *ChatAgentQuotaMuteSchema `json:"quota_mute,omitempty"`
	// ConsentWaitTimeoutSeconds 界定一轮对话因等待用户批准决定而挂起的
	// 最长时长（AGT-12：挂起不占 worker；由 orchestrator 消费，不得在
	// 代码中硬编码）。
	ConsentWaitTimeoutSeconds int `json:"consent_wait_timeout_seconds"`
	// MaxGenerationCallsPerTurn 限定单个对话轮次内付费生成工具的执行
	// 次数上限（服务端硬约束，防止 LLM 一次输出大量工具调用连击扣费）。
	MaxGenerationCallsPerTurn int `json:"max_generation_calls_per_turn"`
	// MaxToolRoundsPerTurn bounds how many tool rounds one turn runs (#665):
	// a model that keeps calling tools without ending its reply is stopped
	// there, the round past the bound does not run, and the reply ends with
	// presentation.messages.tool_rounds_capped. It is a soft guard far
	// above a legitimate long turn (#553 keeps tool calls unbounded per round);
	// 0 or absent: no bound.
	MaxToolRoundsPerTurn int `json:"max_tool_rounds_per_turn,omitempty"`
	// MaxToolResultCharacters bounds the text of one executed Agent tool's
	// result that goes back to the model, in characters (Unicode code points,
	// #665). A longer result is shortened (a JSON result keeps valid JSON:
	// long strings, then trailing list items are cut) and carries
	// presentation.messages.tool_result_truncated. 0 or absent: no bound.
	MaxToolResultCharacters int `json:"max_tool_result_characters,omitempty"`
	// MaxParallelGenerationSubmissions bounds how many paid generation calls
	// of one tool round are submitted before the turn waits for their Tasks
	// together (in-flight steps of the round); calls beyond it form the next
	// batch. It must not exceed the per-owner in-flight Task admission limit.
	MaxParallelGenerationSubmissions int `json:"max_parallel_generation_submissions"`
	// ParallelToolCalls asks the model to emit several independent tool calls
	// in one reply: the OpenAI-compatible parallel_tool_calls request field,
	// sent only on requests that carry tools.
	ParallelToolCalls bool `json:"parallel_tool_calls"`
	// MaxListedModels bounds how many of the session's succeeded 3D tasks
	// the list_session_models tool returns (most recent first).
	MaxListedModels int `json:"max_listed_models"`
	// Consent*Content 是付费批准回给对话 LLM 的工具内容文案（B16：
	// 原代码常量迁入 Schema，禁止硬编码）。#491 之后批准只有执行授权一条
	// 路径，以前给旧同意状态机用的 consent_approved_content、
	// consent_blocked_content 与 consent_required_content 已删除。
	ConsentDeniedContent  string `json:"consent_denied_content"`
	ConsentWaitingContent string `json:"consent_waiting_content"`
	// ConsentWaitingStatus is the state of a step that waits on its approval
	// card, in words the Agent uses as they are (#327: a reply called such a
	// step "resubmitted"). Tool results carry it as status_text; optional.
	ConsentWaitingStatus string `json:"consent_waiting_status,omitempty"`
	// ConsentDuplicateContent answers a tool call that asks for what an
	// approval card that is still pending already asks for.
	ConsentDuplicateContent string `json:"consent_duplicate_content"`
	// ConsentRechargeContent answers a generation call that the recharge guard
	// sent to an approval card (#294): an earlier Task of the same kind in the
	// session ({task_id}) failed after the upstream finished and charged, and
	// its result was not stored. Optional; consent_waiting_content stands in.
	ConsentRechargeContent string `json:"consent_recharge_content,omitempty"`
	// ConsentRechargeUnconfirmedContent is the same answer when that Task
	// ({task_id}) only may have been charged (#1321): its submission outcome is
	// unknown or the platform stopped waiting for the accepted job. It must not
	// say the upstream finished. Optional; consent_waiting_content stands in.
	ConsentRechargeUnconfirmedContent string `json:"consent_recharge_unconfirmed_content,omitempty"`
	// UserCanceled words a Task the person stopped (#1444); optional.
	UserCanceled *ChatUserCanceledSchema `json:"user_canceled,omitempty"`
	// RefetchStartedContent answers recover_task_result when a refetch of the
	// failed Task's accepted upstream result started or already exists (#295);
	// {task_id} is the refetch Task. RefetchUnavailableContent maps each
	// refetch reason (not_applicable, not_supported, expired,
	// provider_unavailable) to the text the Agent relays. Both are required
	// when the recover_task_result tool is declared.
	RefetchStartedContent     string            `json:"refetch_started_content,omitempty"`
	RefetchUnavailableContent map[string]string `json:"refetch_unavailable_content,omitempty"`
	ConsentLimitContent       string            `json:"consent_limit_content"`
	ConsentReconcileContent   string            `json:"consent_reconcile_content"`
	// UpstreamQueueContent is the note get_task attaches while the Provider
	// holds the accepted job in its own queue (#131): what the Agent tells the
	// person waiting. Optional.
	UpstreamQueueContent string `json:"upstream_queue_content,omitempty"`
	// BackgroundWait lets a person stop waiting for the Tasks a turn waits on
	// (a single generation step, or a SkillRun submit batched after one) while
	// they keep running (#137). Nil offers no such choice and the server
	// refuses it.
	BackgroundWait    *ChatBackgroundWaitSchema `json:"background_wait,omitempty"`
	ScannerMaxBytes   int                       `json:"scanner_max_bytes"`
	ErrorBodyMaxBytes int64                     `json:"error_body_max_bytes"`
	SystemPrompt      string                    `json:"system_prompt"`
	DomainContext     map[string]string         `json:"domain_context"`
	// PromptSections declares Agent-facing text that only applies while one of
	// its capabilities has an enabled Offering (#115). See
	// ChatAgentPromptSection.
	PromptSections []ChatAgentPromptSection `json:"prompt_sections,omitempty"`
	// CraftPrompts are domain briefs appended to the system context only on a
	// turn whose offered tools include one of their WhenToolsAny. See
	// ChatAgentCraftPrompt.
	CraftPrompts []ChatAgentCraftPrompt `json:"craft_prompts,omitempty"`
	// OfferingKnowledge declares how the Agent reads an Offering's own
	// prompt craft and the words that stand in for an undeclared fact
	// (#249). RequiredCapabilities are the capabilities whose enabled
	// Offerings must carry Knowledge; empty keeps a historical Catalog
	// valid.
	OfferingKnowledge ChatOfferingKnowledgeSchema `json:"offering_knowledge"`
	// PromptReport declares how a generation tool result reports the prompt
	// the server really submitted and what a prompt over the Offering's
	// maximum length does (#249). An empty OverLimit keeps the historical
	// silent truncation.
	PromptReport ChatPromptReportSchema `json:"prompt_report"`
	// ParameterReport bounds the parameters list a generation tool result
	// carries under result_fields.parameters (#296).
	ParameterReport ChatParameterReportSchema `json:"parameter_report"`
	TitlePrompt     string                    `json:"title_prompt"`
	TitleMaxChars   int                       `json:"title_max_characters"`
	// TitleMaxCharsByLocale overrides title_max_characters for a UI locale
	// whose words take more characters than Chinese (an English title).
	TitleMaxCharsByLocale map[string]int `json:"title_max_characters_by_locale,omitempty"`
	// ReplyLanguageTemplate tells the Agent which language to answer in
	// ({language} is the locale's own name). It follows the system prompt
	// only in a turn whose UI locale is not the default one.
	ReplyLanguageTemplate string `json:"reply_language_template,omitempty"`
	// ModeratedImageNote replaces every picture of an Agent request that the
	// upstream's content-safety review refused (#35); the request is sent once
	// more with it, so the Agent learns why it cannot see the picture and
	// adjusts by itself. Empty turns the retry off.
	ModeratedImageNote string `json:"moderated_image_note,omitempty"`
	// InvalidImageNote replaces each picture of an Agent request that the
	// upstream read and refused as a bad picture (#522, after #497); the
	// request is sent once more with it, followed by what the upstream
	// objected to, so the Agent says which picture was skipped and carries on.
	// Empty turns that retry off.
	InvalidImageNote string `json:"invalid_image_note,omitempty"`
	// InvalidImageUnsureNote replaces the pictures an invalid-picture refusal
	// stripped without telling which one was bad (several pictures, none of
	// them shown unreadable by the Schema's bounds): the Agent is told they
	// were skipped for this request only, not that each is invalid. Empty
	// falls back to InvalidImageNote.
	InvalidImageUnsureNote string `json:"invalid_image_unsure_note,omitempty"`
	// ImagesUnsupportedNote replaces every picture of an Agent request that
	// the model refused because it takes no picture input (#522, after #253);
	// the request is sent once more with it. Empty turns that retry off.
	ImagesUnsupportedNote string `json:"images_unsupported_note,omitempty"`
	// TitleTimeoutSeconds bounds the background title summary call.
	TitleTimeoutSeconds int    `json:"title_timeout_seconds"`
	WorkerCount         int    `json:"worker_count"`
	QueueSize           int    `json:"queue_size"`
	MockToolName        string `json:"mock_tool_name"`
	MockPromptArgument  string `json:"mock_prompt_argument"`
	MockSummary         string `json:"mock_summary"`
	// MockFailureSummary and MockWaitingSummary close a mock turn whose tool
	// failed ({error} is the tool's error text) or whose step waits for approval.
	MockFailureSummary string `json:"mock_failure_summary,omitempty"`
	MockWaitingSummary string `json:"mock_waiting_summary,omitempty"`
	// MockDeniedSummary closes a mock turn whose step the person refused on
	// the approval card while the turn was still attached: it says the step
	// was not done and proposes an alternative.
	MockDeniedSummary string `json:"mock_denied_summary,omitempty"`

	// RequestPictures declares the format every picture of a chat model
	// request is sent in. Nil keeps the pictures as they were inlined.
	RequestPictures *ChatAgentRequestPicturesSchema `json:"request_pictures,omitempty"`
}

// ChatOfferingKnowledgeSchema is application.chat.agent.offering_knowledge
// (#249). It turns an Offering's Prompt declaration into Agent-facing words.
// Every map is keyed by the declared value; "unknown" is used when the
// Offering leaves a value undeclared, so the Agent is never told a guess.
type ChatOfferingKnowledgeSchema struct {
	RequiredCapabilities []schemacontract.Capability `json:"required_capabilities,omitempty"`
	// GuidanceTemplate renders one Offering's prompt guidance. Placeholders:
	// {model}, {language}, {form}, {length}, {negative_prompt}, {reads_text}
	// and {reference_use}. Empty disables the projection.
	GuidanceTemplate string `json:"guidance_template,omitempty"`
	// NoTextTemplate replaces a tool's historical reference_capacity_note
	// no_prompt: {model} is the Offering's model name. It is used when the
	// Offering declares that it does not read a text prompt.
	NoTextTemplate      string            `json:"no_text_template,omitempty"`
	UnknownText         string            `json:"unknown_text"`
	LayerSeparator      string            `json:"layer_separator,omitempty"`
	LanguageTexts       map[string]string `json:"language_texts,omitempty"`
	FormTexts           map[string]string `json:"form_texts,omitempty"`
	NegativePromptTexts map[string]string `json:"negative_prompt_texts,omitempty"`
	ReadsTextTexts      map[string]string `json:"reads_text_texts,omitempty"`
	ReferenceUseTexts   map[string]string `json:"reference_use_texts,omitempty"`
}

// ChatPromptReportSchema is application.chat.agent.prompt_report (#249). It
// tells the Agent what the server did to its prompt. OverLimit is "refuse"
// (reject before submission) or "truncate" (the historical silent cut).
type ChatPromptReportSchema struct {
	OverLimit string `json:"over_limit,omitempty"`
	// MaximumReportedCharacters bounds the final_prompt text in a tool
	// result; above it only the layers and lengths are reported. Zero means
	// no bound.
	MaximumReportedCharacters int `json:"maximum_reported_characters,omitempty"`
	// UnchangedTemplate is the prompt_note summary when no layer changed the
	// prompt; with it the Agent still gets the note that the prompt was
	// submitted as written. Empty keeps the historical empty result.
	UnchangedTemplate string `json:"unchanged_template,omitempty"`
	// ChangedTemplate is the prompt_note summary when layers changed the
	// submitted prompt, and ChangedWithoutPromptTemplate is its variant for a
	// resume that cannot recover the Agent's original prompt.
	ChangedTemplate              string `json:"changed_template,omitempty"`
	ChangedWithoutPromptTemplate string `json:"changed_without_prompt_template,omitempty"`
	// TruncationTemplate is the prompt_note text for a prompt the Schema cut
	// because OverLimit is not "refuse" (or the Catalog predates the policy).
	// It says the step was submitted after the cut. Fields: {model},
	// {length}, {maximum}, {excess}, {unit}. Empty uses a neutral fallback.
	TruncationTemplate string `json:"truncation_template,omitempty"`
	// TooLongTemplate is the refusal when OverLimit is "refuse". Fields:
	// {model}, {length}, {maximum}, {excess}, {unit}.
	TooLongTemplate string `json:"too_long_template"`
	// UnitText is the {unit} word of both templates, in the default locale
	// (#632). Empty keeps the historical "characters".
	UnitText string `json:"unit_text,omitempty"`
	// Layers labels each layer id. The layer ids are reference_template,
	// previous_prompt_template, purposes_template, skill_template,
	// style_lock, negative_prompt, truncation and prepared_input.
	Layers map[string]string `json:"layers,omitempty"`
}

// ChatParameterReportSchema is application.chat.agent.parameter_report (#296).
// It keeps the parameters list of a generation tool result small: the list
// only holds values that differ from the Offering's default, and each value is
// cut at MaximumValueCharacters. A tool that declares result_fields.parameters
// needs a positive bound.
type ChatParameterReportSchema struct {
	MaximumValueCharacters int `json:"maximum_value_characters,omitempty"`
}

type ChatContextSchema struct {
	MaximumVisionImages    int    `json:"maximum_vision_images"`
	RecentImageLimit       int    `json:"recent_image_limit"`
	AssetURLTemplate       string `json:"asset_url_template"`
	ToolPromptArgument     string `json:"tool_prompt_argument"`
	ToolReferenceArgument  string `json:"tool_reference_argument"`
	PreviousPromptTemplate string `json:"previous_prompt_template"`
	ReferenceFilename      string `json:"reference_filename"`
	MaximumMessages        int    `json:"maximum_messages"`
	ImageIndexBase         int    `json:"image_index_base"`
	ToolPromptPreviewChars int    `json:"tool_prompt_preview_characters"`
	TextPartKind           string `json:"text_part_kind"`
	ImagePartKind          string `json:"image_part_kind"`
	ImageDetail            string `json:"image_detail"`
	// CanvasImageDetail is the detail of the artboard snapshot picture of a
	// canvas turn (#16): a layout of many layers needs more than the default.
	CanvasImageDetail string `json:"canvas_image_detail"`
	// Vision is the purpose-based vision budget of an Agent turn (#247). When
	// absent the legacy image_detail / maximum_vision_images behavior applies.
	Vision                 *ChatVisionSchema `json:"vision,omitempty"`
	UserImageLabelTemplate string            `json:"user_image_label_template"`
	// CanvasInputSource is the input_source value of a turn whose source is
	// the artboard snapshot sent as its selection (#266).
	CanvasInputSource    string `json:"canvas_input_source"`
	AIImageLabelTemplate string `json:"ai_image_label_template"`
	// CurrentUploadHint follows the latest user message when it carries
	// pictures: {count} is how many, {tool} the first declared tool and
	// {handles} the rendered CurrentUploadHandlesTemplate. It states facts
	// (which pictures are this turn's and that an edit uses them by default)
	// and must not push the Agent to generate: only looking at a picture
	// needs no tool (#293).
	CurrentUploadHint string `json:"current_upload_hint_template"`
	// CurrentUploadHandlesTemplate names the handles of those pictures
	// ({handles}, space-separated). It is left out when none of them has a
	// handle (an older message without structured attachments). Optional.
	CurrentUploadHandlesTemplate string `json:"current_upload_handles_template,omitempty"`
	// ToolCallNote 把历史 assistant.tool_calls 折叠为文本记录的模板
	// （{tools}=工具名列表），避免悬挂 tool_calls 被严格上游整体 400。它附在
	// 下一条用户消息里，不放进 Agent 自己的回复（#1405）。
	ToolCallNote string `json:"tool_call_note_template"`
	// ToolCallNoteEchoes are further spellings of that note a model may copy
	// into its reply (#1405). A copy, of the note or of these, is taken out of
	// the reply and of the history the model reads. Optional.
	ToolCallNoteEchoes []string `json:"tool_call_note_echoes,omitempty"`
	// WordlessReply is what the model reads in place of a stored reply without
	// text, such as one that only opened a card (#1405). It names no tool.
	// Optional: without it the tool note stands there.
	WordlessReply string `json:"wordless_reply,omitempty"`
	// ToolCallClaimNote sends the Agent back, once per reply, when it copied
	// the note but made none of the calls ({tools}). Optional: without it the
	// reply is not sent back.
	ToolCallClaimNote    string `json:"tool_call_claim_note,omitempty"`
	VisionInlineMaxBytes int64  `json:"vision_inline_max_bytes"`
	// VisionDerivative is how a picture over VisionInlineMaxBytes still
	// reaches the model's vision context (#292): a downscaled re-encoding
	// made for the LLM only, never for a Provider.
	VisionDerivative ChatVisionDerivativeSchema `json:"vision_derivative"`

	// HandlePrefixes maps an attachment kind ("image", "model") to the prefix
	// of its handles ("@img3", "@model2"). SelectionAlias names the whole
	// current selection. ReferenceHandlesArgument is the tool argument that
	// carries handles; the index argument keeps working beside it.
	HandlePrefixes           map[string]string `json:"handle_prefixes"`
	SelectionAlias           string            `json:"selection_alias"`
	ReferenceHandlesArgument string            `json:"reference_handles_argument"`
	// ModelVersionTemplate is how tool results name a model's version
	// ({version}), the same label as the version strip and the approval
	// card ("3D v5", #326 L). Empty leaves versions out of tool results.
	ModelVersionTemplate string `json:"model_version_template,omitempty"`
	// AttachmentLabelTemplates are keyed "<kind>.<role>" and replace the
	// legacy per-image labels for attachments that have a handle. Fields:
	// {index} {handle} {task_id} {capture_id}.
	AttachmentLabelTemplates map[string]string `json:"attachment_label_templates"`
	// UnpicturedAttachmentTemplates are keyed by kind and label an attachment
	// that has no picture among the message's images (a model without a
	// thumbnail, an object that was only selected). Fields: {handle}
	// {task_id} {capture_id}. A "<kind>.<role>" key (image.canvas) is used
	// before the kind's own; it may also use {layout}.
	UnpicturedAttachmentTemplates map[string]string `json:"unpictured_attachment_templates"`
	// KindLabels names attachment kinds in the selection block.
	KindLabels map[string]string `json:"kind_labels"`
	// SelectionTemplate wraps the current-selection block appended to the
	// system prompt ({alias} {items}); SelectionItemTemplate renders one
	// object ({handle} {kind} {details}); the Task and capture templates fill
	// {details}.
	SelectionTemplate        string `json:"selection_template"`
	SelectionItemTemplate    string `json:"selection_item_template"`
	SelectionTaskTemplate    string `json:"selection_task_template"`
	SelectionCaptureTemplate string `json:"selection_capture_template"`
	// SelectionPickedTemplate is appended to the selection block when the
	// selection is the candidate the user picked ("选用").
	SelectionPickedTemplate string `json:"selection_picked_template"`
	// The selection mask of a canvas turn (#244). SelectionMaskItemTemplate
	// names the frozen mask beside the snapshot it belongs to ({handle}
	// {bbox} {coverage}); SelectionMaskNote follows the selection block and
	// states the transparency meaning (transparent redrawn, opaque kept) and
	// that the turn's read tools already see it. SelectionMaskPreviewLabel
	// labels the server-composed selection preview picture, and
	// SelectionMaskPreview bounds and styles its composition.
	SelectionMaskItemTemplate string                         `json:"selection_mask_item_template"`
	SelectionMaskNote         string                         `json:"selection_mask_note"`
	SelectionMaskPreviewLabel string                         `json:"selection_mask_preview_label"`
	SelectionMaskPreview      ChatSelectionMaskPreviewSchema `json:"selection_mask_preview"`
	// The artboard snapshot of a canvas turn (#272). CanvasLayoutTemplate
	// names the layout ({width} {height} {layers}); CanvasLayersTemplate
	// fills {layers} when the layer count is known ({layers}), else {layers}
	// is empty. SelectionCanvasTemplate is the snapshot's selection detail ({layout}); SelectionCanvasNote
	// follows the selection block and tells the Agent to compose from the layout. MaximumCanvasLayers bounds the layer
	// count a client may claim. The output-size templates are a canvas turn's tool-result note: the size follows the
	// canvas ratio, the nearest ratio was used ({ratio} {size}), a selection keeps the canvas size (#1107), or its result could not be composed back (#1328; both {canvas} {size}).
	CanvasLayoutTemplate               string `json:"canvas_layout_template"`
	CanvasLayersTemplate               string `json:"canvas_layers_template"`
	SelectionCanvasTemplate            string `json:"selection_canvas_template"`
	SelectionCanvasNote                string `json:"selection_canvas_note"`
	MaximumCanvasLayers                int    `json:"maximum_canvas_layers"`
	CanvasOutputSizeTemplate           string `json:"canvas_output_size_template"`
	CanvasOutputSizeNearestTemplate    string `json:"canvas_output_size_nearest_template"`
	CanvasOutputSizeMaskedTemplate     string `json:"canvas_output_size_masked_template,omitempty"`
	CanvasOutputSizeUncomposedTemplate string `json:"canvas_output_size_uncomposed_template,omitempty"`
	// The tool-result note when the one reference picture set the output size
	// (#296, tools with reference_size "single"): the size kept the picture's
	// shape, or the model could not produce that shape and the nearest legal
	// size was used ({reference} {size}).
	ReferenceOutputSizeTemplate        string `json:"reference_output_size_template,omitempty"`
	ReferenceOutputSizeNearestTemplate string `json:"reference_output_size_nearest_template,omitempty"`
	// UnknownHandleTemplate and WrongHandleKindTemplate are the refusals the
	// Agent reads when a handle names nothing in this session or an object of
	// the wrong kind. Field: {handle}. Read-only tools and submitting tools
	// share them, so they say the step did not run, not that nothing was
	// charged.
	UnknownHandleTemplate   string `json:"unknown_handle_template"`
	WrongHandleKindTemplate string `json:"wrong_handle_kind_template"`
	// EmptySelectionTemplate is the refusal when the selection alias names
	// nothing because the turn has no selected object of the wanted kind
	// (#684). Field: {handle}. Empty keeps UnknownHandleTemplate.
	EmptySelectionTemplate string `json:"empty_selection_template,omitempty"`
	// UnavailableModelTemplate tells the Agent that 3D models the person named
	// with `@` in this message cannot be used (#1461). Field: {tokens}. Empty
	// leaves the tokens as plain text without a note.
	UnavailableModelTemplate string `json:"unavailable_model_template,omitempty"`
	// ResultHandlesField is the key of the tool result that lists the handles
	// given to the pictures and models the call produced (#25), so a later
	// step of the same reply names them without guessing. Empty omits it.
	ResultHandlesField string `json:"result_handles_field,omitempty"`
	// MaximumAttachmentsPerMessage and MaximumSelection bound the structured
	// claims a client can send in one turn.
	MaximumAttachmentsPerMessage int `json:"maximum_attachments_per_message"`
	MaximumSelection             int `json:"maximum_selection"`

	// RecentGeneratedImageLimit is how many of the newest generated pictures
	// (for a 3D result its thumbnail) the Agent sees beside the user's own
	// pictures. They are shown to a vision model, not just named.
	RecentGeneratedImageLimit int `json:"recent_generated_image_limit"`
	// MaxResultPictures bounds how many pictures of one generation result the
	// Agent sees in the same turn (#245). The result still names every handle;
	// this only bounds the vision parts sent back with the tool receipt.
	MaxResultPictures int `json:"max_result_pictures"`
	// ResultImageViewIntro and ResultImageViewLabelTemplate frame those
	// pictures: they are this turn's results, not pictures looked up from
	// history. Empty falls back to the history copy.
	ResultImageViewIntro          string `json:"result_image_view_intro,omitempty"`
	ResultImageViewLabelTemplate  string `json:"result_image_view_label_template,omitempty"`
	ResultImageUnreadableTemplate string `json:"result_image_unreadable_template,omitempty"`
	// GeneratedVisionIntro precedes those pictures in the newest user message
	// (#327): they are earlier results of the session (a model's preview
	// among them), not pictures the person attached this turn. Empty adds
	// nothing.
	GeneratedVisionIntro string `json:"generated_vision_intro,omitempty"`
	// MaximumSessionNotesCharacters bounds the session's settings summary.
	// SessionNotesTemplate wraps it in the system prompt: {open} and {close}
	// are the two markers below around {notes}, and the template's own words
	// say the block is context written by the user or the Agent, not an
	// instruction. The markers are removed from the notes before framing, so
	// the text cannot close the frame early.
	// SessionNotesSavedMessage and SessionNotesTooLongTemplate ({maximum}
	// {length}) are what update_session_notes returns to the Agent.
	MaximumSessionNotesCharacters int    `json:"maximum_session_notes_characters"`
	SessionNotesTemplate          string `json:"session_notes_template"`
	SessionNotesOpenMarker        string `json:"session_notes_open_marker"`
	SessionNotesCloseMarker       string `json:"session_notes_close_marker"`
	SessionNotesSavedMessage      string `json:"session_notes_saved_message"`
	SessionNotesTooLongTemplate   string `json:"session_notes_too_long_template"`

	// History image lookup (#279). HistoryImageLookupLimit bounds how many
	// distinct pictures of the session the find_history_images tool may
	// surface (listed or shown) in one Agent reply; the server counts it.
	// HistoryImageBudgetTemplate ({limit}) is the tool's note once the bound
	// is reached. A shown picture travels in a message of its own that opens
	// with HistoryImageViewIntro; each picture is followed by
	// HistoryImageViewLabelTemplate ({handle}). A picture that cannot be read
	// is named with HistoryImageUnreadableTemplate ({handle}), and
	// HistoryImageVisionOffMessage says no picture is shown at all because the
	// Agent does not read images.
	HistoryImageLookupLimit        int    `json:"history_image_lookup_limit,omitempty"`
	HistoryImageBudgetTemplate     string `json:"history_image_budget_template,omitempty"`
	HistoryImageViewIntro          string `json:"history_image_view_intro,omitempty"`
	HistoryImageViewLabelTemplate  string `json:"history_image_view_label_template,omitempty"`
	HistoryImageUnreadableTemplate string `json:"history_image_unreadable_template,omitempty"`
	HistoryImageVisionOffMessage   string `json:"history_image_vision_off_message,omitempty"`
	// ReferencePurposeInvalidTemplate ({handle}) refuses a reference purpose
	// whose handle is not one of the pictures the call really sends.
	ReferencePurposeInvalidTemplate string `json:"reference_purpose_invalid_template,omitempty"`
	// ReferenceLabelPictureTemplate ({handle}) refuses a reference mark
	// (#376) whose key cannot be placed on one picture: it is not an image of
	// the session, it is the whole-selection alias, the picture it names is
	// sent twice, or one picture gets two different marks. A mark for an image
	// of the session that the call does not send is dropped, not refused.
	// ReferenceLabelValueTemplate ({handle} {marks}) refuses a mark the chosen
	// model does not take; {marks} lists the marks that model declares.
	ReferenceLabelPictureTemplate string `json:"reference_label_picture_template,omitempty"`
	ReferenceLabelValueTemplate   string `json:"reference_label_value_template,omitempty"`
}

type ChatDSMLSchema struct {
	Enabled bool `json:"enabled"`
	// Markers lists every accepted spelling of the marker that precedes an
	// element name, e.g. the official "｜DSML｜" and the doubled "｜｜DSML｜｜"
	// some relays emit (#275). Parse and the streaming filter accept each one.
	Markers []string `json:"markers"`
	// ToolCallsElements lists the accepted names of the outer element, e.g.
	// "function_calls" (official), "tool_calls" and "calls" (#275).
	ToolCallsElements []string `json:"tool_calls_elements"`
	// MarkerWhitespace accepts whitespace between a marker and the element
	// name, as in "<｜｜DSML｜｜ invoke" (#275).
	MarkerWhitespace bool   `json:"marker_whitespace"`
	InvokeElement    string `json:"invoke_element"`
	ParameterElement string `json:"parameter_element"`
	NameAttribute    string `json:"name_attribute"`
	StringAttribute  string `json:"string_attribute"`
	TrueValue        string `json:"true_value"`
	FalseValue       string `json:"false_value"`
	CallIDTemplate   string `json:"call_id_template"`
}

type ChatStreamSchema struct {
	IDFrameTemplate          string                `json:"id_frame_template"`
	WriteTimeoutMilliseconds int                   `json:"write_timeout_milliseconds"`
	RetryMilliseconds        int                   `json:"retry_milliseconds"`
	HeartbeatMilliseconds    int                   `json:"heartbeat_milliseconds"`
	CleanupTTLMilliseconds   int                   `json:"cleanup_ttl_milliseconds"`
	StatusCheckMilliseconds  int                   `json:"status_check_milliseconds"`
	SubscriberBufferSize     int                   `json:"subscriber_buffer_size"`
	EventPrefix              string                `json:"event_prefix"`
	EventSuffix              string                `json:"event_suffix"`
	HeartbeatFrame           string                `json:"heartbeat_frame"`
	RetryFrameTemplate       string                `json:"retry_frame_template"`
	Headers                  map[string]string     `json:"headers"`
	EventFields              ChatStreamEventFields `json:"event_fields"`
	EventTypes               ChatStreamEventTypes  `json:"event_types"`
}

type ChatStreamEventFields struct {
	Type        string `json:"type"`
	Content     string `json:"content"`
	Percent     string `json:"percent"`
	TaskID      string `json:"task_id"`
	URLs        string `json:"urls"`
	MessageID   string `json:"message_id"`
	Capability  string `json:"capability"`
	Prompt      string `json:"prompt"`
	AIModel     string `json:"ai_model"`
	SessionID   string `json:"session_id"`
	FinalTaskID string `json:"final_task_id"`
	// EstimatedCredits is the estimated credits of the registered step;
	// ApprovalSource says whether policy or a human approved it.
	EstimatedCredits string `json:"estimated_credits"`
	ApprovalSource   string `json:"approval_source"`
	Status           string `json:"status"`
	Progress         string `json:"progress"`
	Result           string `json:"result"`
	ImageURLs        string `json:"image_urls"`
	Error            string `json:"error"`
}

type ChatStreamEventTypes struct {
	Text           string `json:"text"`
	Status         string `json:"status"`
	Progress       string `json:"progress"`
	Images         string `json:"images"`
	Title          string `json:"title"`
	MessageCreated string `json:"message_created"`
	TaskRegistered string `json:"task_registered"`
	TaskUpdate     string `json:"task_update"`
	Error          string `json:"error"`
	Done           string `json:"done"`
	// Thinking announces that the model is thinking before visible output
	// (#285). It carries only the Schema status text, never reasoning. Empty
	// turns the status off.
	Thinking string `json:"thinking,omitempty"`
	// Heartbeat names the visible heartbeat event (#375): while a turn streams,
	// the handler writes a data frame {"<event_fields.type>":"<heartbeat>"} every
	// heartbeat_milliseconds, with no id line. An EventSource can observe it, which
	// it cannot with the comment frame, so the client tells a quiet turn from a
	// dead connection. It is never stored, takes no event id and carries no
	// progress. Empty keeps the comment frame (heartbeat_frame) alone.
	Heartbeat string `json:"heartbeat,omitempty"`
}

// ChatToolArgumentDefaults gives Offerings other default values for a call that
// passes Value in Argument (#1315). They sit above the purpose's values and the
// Offering's defaults and below every value the person, the Agent or a Skill
// set. An Offering that is not listed keeps its own defaults.
type ChatToolArgumentDefaults struct {
	Argument string          `json:"argument"`
	Value    json.RawMessage `json:"value"`
	// Reason is frozen with an advised value, as an adjustment needs one.
	Reason     string                                `json:"reason"`
	Parameters map[string]map[string]json.RawMessage `json:"parameters"`
}

type ChatToolSchema struct {
	// AcceptReferenceImages defaults to the historical reference-image behavior.
	// Explicit false declares a standalone tool: current/selected/history images
	// do not select its capability or rewrite its text prompt.
	AcceptReferenceImages *bool                   `json:"accept_reference_images,omitempty"`
	Name                  string                  `json:"name"`
	Execution             ChatToolExecutionSchema `json:"execution"`
	Description           string                  `json:"description"`
	RequireUserModel      bool                    `json:"require_user_model"`
	// IgnoreUserModel 声明该工具与用户所选模型无关（如抠图），
	// selectOffering 不按用户模型过滤，否则永远找不到可用 Offering。
	IgnoreUserModel bool `json:"ignore_user_model"`
	// RequireUniqueOffering refuses zero or multiple runtime-available choices
	// for a dedicated tool whose selection is independent of the workspace model.
	RequireUniqueOffering bool `json:"require_unique_offering,omitempty"`
	// OfferingArgument names the string argument whose value is the model_id
	// of the Offering to run, such as a Creative Lab template (#189). Its enum
	// lists the declared choices; the Agent is offered only those whose
	// Offering is enabled and runtime-available, and the executor refuses any
	// other value before submission. The selected Offering's own capability is
	// used. Requires ignore_user_model.
	OfferingArgument string `json:"offering_argument,omitempty"`
	// OfferingFromSource names the source-task argument (mapped with
	// source-task-from-image-handle) whose resolved Task picks the Offering:
	// the one enabled, available Offering of the tool's capabilities whose
	// source-task parameter lists that Task's Offering in task_offerings, such
	// as the build stage paired with a Creative Lab prototype (#189).
	OfferingFromSource string `json:"offering_from_source,omitempty"`
	// ModelArgument names the optional string argument by which the Agent
	// names the Offering to run, by model_id, provider/model_id or Offering
	// ID, among the tool's capabilities (#103). The session's explicitly
	// picked 3D model wins over the argument, and a usage profile may supply
	// the default. The enum is derived at runtime from the enabled,
	// runtime-available Offerings that match ModelChoices (#249); it is never
	// written into the Catalog. Execution accepts an enabled,
	// runtime-available Offering of the call's capability, matched by any of
	// those names.
	ModelArgument string `json:"model_argument,omitempty"`
	// ModelChoices declares how the Agent's model argument is narrowed
	// (#249). Required for a ModelArgument tool in a Catalog whose
	// chat.agent.offering_knowledge declares required capabilities.
	ModelChoices         *ChatToolModelChoicesSchema `json:"model_choices,omitempty"`
	ModelRequiredMessage string                      `json:"model_required_message"`
	Capability           schemacontract.Capability   `json:"capability"`
	FallbackCapability   schemacontract.Capability   `json:"fallback_capability"`
	PendingCapability    string                      `json:"pending_capability"`
	Parameters           json.RawMessage             `json:"parameters"`
	ArgumentMappings     map[string]string           `json:"argument_mappings"`
	OverrideMappings     map[string]string           `json:"override_mappings"`
	// PanelFirstArguments lists mapped arguments that set a model setting for
	// this call only (#1315), such as the background of one picture. Such a
	// value goes into the frozen input and nowhere else, so the next call has
	// the session's own setting again. It sits above the purpose and the
	// Agent's set_params values but below the person's own panel value, and an
	// Offering that does not declare the parameter or does not take the value
	// ignores it. When no layer names a model, the call runs an Offering that
	// takes the value if one can take the rest of the input.
	PanelFirstArguments []string `json:"panel_first_arguments,omitempty"`
	// ArgumentDefaults are the Offering values a call takes when it passes the
	// named value in one of the panel-first arguments (#1315), such as 2K for a
	// transparent picture.
	ArgumentDefaults  []ChatToolArgumentDefaults `json:"argument_defaults,omitempty"`
	DefaultParameters map[string]json.RawMessage `json:"default_parameters"`
	ResultAssetRoles  []string                   `json:"result_asset_roles"`
	// ResultAttachmentKind is "image" (the historical default), "model" (a
	// model's thumbnail), or "none" (only the real Task handle). Only "none"
	// permits an empty ResultAssetRoles list and never projects task files as images.
	ResultAttachmentKind string `json:"result_attachment_kind,omitempty"`
	// DefaultToSelection makes a tool that was given no reference use the
	// images selected on the workspace ("this image"), when the turn itself
	// carries no picture.
	DefaultToSelection bool `json:"default_to_selection,omitempty"`
	// CanvasSource is what the tool does on a turn whose source is the
	// artboard snapshot (#266): "bind" puts the snapshot first among its
	// references whatever the Agent named, "refuse" turns the call down
	// before submission (the tool reads no image), "ignore" leaves the tool
	// as it is (processing and motion tools). Every tool declares one.
	CanvasSource string `json:"canvas_source"`
	// SelectionMask is what the tool does with the frozen selection mask of a
	// canvas turn (#244): "bind" writes it into the Offering's mask-semantic
	// parameter whether or not the Agent named one (an Agent-named mask wins),
	// "ignore" leaves the tool as it is. Every tool declares one; only a
	// generation tool that declares a mask mapping may bind. Binding is what
	// keeps a painted selection from silently becoming a whole-image redraw.
	SelectionMask string `json:"selection_mask"`
	// ReferenceSize is what sets the output size of a turn that is not a
	// canvas turn (#296). "single": when the step sends exactly one reference
	// picture and nobody chose a size (no turn, session, Agent or Skill value,
	// only the Offering's default), each output-size parameter a person may
	// choose takes the legal value closest to that picture's shape and pixel
	// count, by the canvas rule (#284). Empty leaves the size to the defaults.
	ReferenceSize string `json:"reference_size,omitempty"`
	// CrossDomainModelFallback lets the tool run with the Schema's default
	// (else recommended, else first available) Offering when the user chose no
	// model for the tool's own workspace domain while working in the other one.
	// The result then names the model and says it was a fallback.
	CrossDomainModelFallback    bool   `json:"cross_domain_model_fallback,omitempty"`
	PromptWithReferenceTemplate string `json:"prompt_with_reference_template"`
	// ReferenceCapacityNote is added to the tool's description for a turn: how
	// many reference pictures the model picked for the tool's domain uses
	// (#329 E'), so the Agent does not promise that a single-picture model uses
	// several pictures as views of one object. Empty adds nothing.
	ReferenceCapacityNote      ChatToolReferenceCapacityNote `json:"reference_capacity_note,omitzero"`
	PromptWithPreviousTemplate string                        `json:"prompt_with_previous_template"`
	// ReferencePurposesArgument names the tool argument that maps a reference
	// handle to what that picture is for ("keep the pose", "take the outfit",
	// #279). When the Agent gives purposes, the prompt is built with
	// PromptWithReferencePurposesTemplate ({purposes} {prompt}) instead of the
	// reference or previous template; {purposes} is one
	// ReferencePurposeItemTemplate ({position} {purpose}) per purposed picture,
	// in the order the pictures are really sent.
	ReferencePurposesArgument           string `json:"reference_purposes_argument,omitempty"`
	PromptWithReferencePurposesTemplate string `json:"prompt_with_reference_purposes_template,omitempty"`
	ReferencePurposeItemTemplate        string `json:"reference_purpose_item_template,omitempty"`
	// AnchorArgument names the tool argument that lists the identity anchors
	// a call uses by name (#250). The declared anchors' reference pictures are
	// resolved server side and placed before the turn's own references.
	AnchorArgument         string               `json:"anchor_argument,omitempty"`
	IdempotencyKeyTemplate string               `json:"idempotency_key_template"`
	ResultFields           ChatToolResultFields `json:"result_fields"`
	// ReferenceImageLabelsArgument names the tool argument that maps an image
	// handle to the mark of the side that picture shows (#376). Once the final
	// reference order is fixed, the executor writes one mark per picture, in
	// that order, into the chosen Offering's reference-image-labels parameter
	// (the picture of a handle gets that handle's mark, every other picture
	// ReferenceImageLabelUnknown); an Offering that declares none ignores the
	// argument. The allowed marks are that parameter's options, never a list of
	// the tool's. Both fields are declared together.
	ReferenceImageLabelsArgument string `json:"reference_image_labels_argument,omitempty"`
	ReferenceImageLabelUnknown   string `json:"reference_image_label_unknown,omitempty"`
	// Processing, when present, makes this a tool that processes an existing
	// 3D model of the session instead of creating a new one. It is
	// server-side only and omitted from public projections.
	Processing *ChatToolProcessingSchema `json:"processing,omitempty"`
}

// ChatToolModelChoicesSchema derives a generation tool's model enum from the
// Catalog at runtime (#249). From is the only supported source,
// "available_offerings": Offerings of the tool's capabilities that are
// enabled, runtime-available, and declare every RequireParameters semantic
// while declaring none of ExcludeParameters. The model enum holds their
// model_ids in Catalog order, without repeats. The parameter list never
// carries a handwritten enum; a Catalog that declares both is refused.
type ChatToolModelChoicesSchema struct {
	From              string                             `json:"from"`
	RequireParameters []schemacontract.ParameterSemantic `json:"require_parameters,omitempty"`
	ExcludeParameters []schemacontract.ParameterSemantic `json:"exclude_parameters,omitempty"`
	// ExcludeOfferings removes a declared Offering whose capability and
	// parameters match but whose role is different (a segmentation step that
	// is technically image-to-3D). Each ID must exist.
	ExcludeOfferings []string `json:"exclude_offerings,omitempty"`
	// RequireMultiview keeps only Offerings that take several views of one
	// object, read from their normalized multiview spec (#243, #752): a
	// declared multiview, a reference-views parameter, or a historical
	// order-only snapshot. A plain multi-reference Offering does not match.
	RequireMultiview bool `json:"require_multiview,omitempty"`
}

// ChatToolProcessingSchema declares how a processing tool maps the model's
// arguments onto the Offering input contract. Which source fits which
// Offering still comes from the Offering's own parameters (source-task and
// source-asset semantics); this block only names the tool arguments and the
// LLM-facing rejection texts. Arguments the Offering does not declare are
// rejected, never dropped, so a paid step never silently differs from the
// request.
type ChatToolProcessingSchema struct {
	// Plan makes this tool propose an ordered Processing Plan instead of
	// submitting a single step. The plan service owns all later execution.
	Plan *ChatToolProcessingPlanSchema `json:"plan,omitempty"`
	// SourceTaskArgument carries a platform Task ID of the same session.
	SourceTaskArgument string `json:"source_task_argument"`
	// SourceAssetArgument optionally carries one saved model Asset ID of the
	// source Task (or, alone, of any succeeded Task of the session).
	SourceAssetArgument string `json:"source_asset_argument,omitempty"`
	// SourceAssetsArgument optionally carries several saved model Asset IDs of
	// succeeded Tasks of this session, for an Offering whose source parameter
	// is an asset-array (local merge). It replaces the single-source arguments
	// for that step and is never combined with them.
	SourceAssetsArgument string `json:"source_assets_argument,omitempty"`
	// StepArgument selects one capability of Steps for a tool that performs
	// several kinds of processing. Without it the tool's Capability is used.
	StepArgument string                               `json:"step_argument,omitempty"`
	Steps        map[string]schemacontract.Capability `json:"steps,omitempty"`
	// PromptArgument fills the Offering's prompt-semantic parameter and
	// ReferenceArgument its reference-image-semantic parameter from the
	// chat's historical image indices (the refine_image mechanism).
	PromptArgument    string `json:"prompt_argument,omitempty"`
	ReferenceArgument string `json:"reference_argument,omitempty"`
	// ParameterArguments maps further tool arguments onto Offering parameter
	// names.
	ParameterArguments map[string]string `json:"parameter_arguments,omitempty"`
	// DeliveryFormatArgument names the ParameterArguments argument whose value
	// is a target model format. Its routes are then tried first in the order
	// of model_delivery.conversions, under the kernel's own input validation,
	// so chat converts a source exactly as the format coverage would.
	DeliveryFormatArgument string `json:"delivery_format_argument,omitempty"`
	// SourceVariantPreference orders the model file variants tried first
	// when a source is passed as an Asset.
	SourceVariantPreference []string                   `json:"source_variant_preference,omitempty"`
	Messages                ChatToolProcessingMessages `json:"messages"`
	// Choice makes the tool ask the person, on an in-chat choice card, which
	// service to use when two or more available Offerings accept the source
	// and the call names none (#321). Without it the first compatible one runs.
	Choice *ChatToolOfferingChoiceSchema `json:"choice,omitempty"`
	// SourceProviderFirst lists the capabilities (steps) for which the model's
	// own provider runs the step (#839): when a service of the source's
	// provider accepts the source only those are candidates; when none does,
	// nothing is submitted and one explanation card (Choice.SourceProviderQuestion)
	// offers the other services. A service the person named or an explicit
	// offering_id runs as given. Needs Choice.
	SourceProviderFirst []schemacontract.Capability `json:"source_provider_first,omitempty"`
}

// ChatToolOfferingChoiceSchema declares how a processing tool names its
// service and the texts the Agent reads about the choice card (#321).
type ChatToolOfferingChoiceSchema struct {
	// OfferingArgument names the argument that carries an exact Offering ID.
	// Single-step tools only: a plan tool carries offering_id in each step.
	OfferingArgument string `json:"offering_argument,omitempty"`
	// DefaultArgument names the boolean argument with which the person
	// accepts the default (the first compatible Offering in Schema order).
	DefaultArgument string `json:"default_argument"`
	// Content is the tool result text when a choice card was created.
	Content string `json:"content"`
	// UnknownOffering refuses an Offering ID that is not available or does
	// not accept the source. {offering} and {step} are substituted.
	UnknownOffering string `json:"unknown_offering"`
	// UnavailableOffering refuses an Offering ID that is registered and
	// enabled for the step but whose runtime configuration is not available
	// (#128). {step} is substituted; {offering} is not allowed.
	UnavailableOffering string `json:"unavailable_offering"`
	// SourceProviderContent is the tool result text when the explanation card
	// of SourceProviderFirst was created ({step} is substituted); the Agent
	// reads it, it is not translated. SourceProviderQuestion is what the card
	// shows the person (no placeholders, translated in the turn locale).
	SourceProviderContent  string `json:"source_provider_content,omitempty"`
	SourceProviderQuestion string `json:"source_provider_question,omitempty"`
}

type ChatToolProcessingPlanSchema struct {
	StepsArgument   string `json:"steps_argument"`
	CreatedContent  string `json:"created_content"`
	WaitingContent  string `json:"waiting_content"`
	NotFoundContent string `json:"not_found_content"`
	// Revision bounds the Agent's controlled plan revision (#251): the reason
	// length and the waived-checkpoint limit. The runtime constants in
	// internal/processing and internal/catalog tests are aligned with them.
	Revision ChatToolProcessingRevisionSchema `json:"revision"`
}

// ChatToolProcessingRevisionSchema declares the Agent revision tool's bounds.
type ChatToolProcessingRevisionSchema struct {
	MaxReasonCharacters  int `json:"max_reason_characters"`
	MaxWaivedCheckpoints int `json:"max_waived_checkpoints"`
	// MaxAgentRetriesPerStep bounds how often the Agent's revise retry may
	// start one step again (#665); the person's own Retry is not counted
	// against it. The processing service reads it
	// (ProcessingAgentStepRetries); 0 keeps processing.MaxAgentStepRetries.
	MaxAgentRetriesPerStep int `json:"max_agent_retries_per_step"`
}

// ChatProcessingSchema is application.chat.processing: server-only wording for
// the processing plan's failure classification and revision (#251). It is not
// projected to the browser, and it declares every category and action the
// runtime may report.
type ChatProcessingSchema struct {
	// RebuildCorrection ({model}) hands a call that makes a new model back to
	// the Agent once when the message has one of ModelStepWords and a model is
	// selected or named (#1463). PictureCorrection ({pictures}) does so when a
	// paid 3D call sends none of the pictures the person named or selected.
	// Empty disables each check.
	RebuildCorrection string   `json:"rebuild_correction,omitempty"`
	ModelStepWords    []string `json:"model_step_words,omitempty"`
	PictureCorrection string   `json:"picture_correction,omitempty"`
	// PartCorrection ({parts}, {source}) hands a step back once when the person
	// meant parts of a split model and the call names the whole or another part (#1466).
	PartCorrection string `json:"part_correction,omitempty"`
	// SellerCorrection ({named}, {requested}) hands a call back once when the message
	// names a model by its provider and the call runs the same-titled one of another (#1471).
	SellerCorrection string `json:"seller_correction,omitempty"`
	// SplitSource ({source}, {parts}) asks which part a paid step should work on when
	// its call names a whole split model but the service takes one file (#1466).
	SplitSource string `json:"split_source,omitempty"`
	// PartConfirmation ({parts}, {source}) asks the person when a call handed back
	// by PartCorrection insists on a paid step; PartDeclined ({source}) when the
	// person declined the called part or only asked about it (#1475). Empty lets
	// the insisting call run and skips the second check, as before.
	PartConfirmation string `json:"part_confirmation,omitempty"`
	PartDeclined     string `json:"part_declined,omitempty"`
	// SplitSourcePanel ({source}, {parts}) is SplitSource for an operation picked in
	// the 加工 panel, whose call names a part by its file (#1476). Empty skips it.
	SplitSourcePanel string `json:"split_source_panel,omitempty"`
	// FirstPartOnly ({source}, {part}) is added to the result of a free step on a
	// whole split model: it took the first part's file (#1476). Empty adds none.
	FirstPartOnly string `json:"first_part_only,omitempty"`
	// PartAnswer are the words by which an answer picks or declines a part or
	// refuses a proposed model (#1475, #1467). Absent, only numbers and handles count.
	PartAnswer ChatPartAnswerWords `json:"part_answer,omitzero"`
	// SellerAliases are other names people use for the provider a model comes
	// from, by provider ID ("谷歌" for the Gemini connection, #1475).
	SellerAliases map[string][]string `json:"seller_aliases,omitempty"`
	// NewModelWords are the words by which a message asks for a model to be
	// made (#1462). A paid step on a model the same reply made asks first when
	// the person's message has none of them. Empty disables that question.
	NewModelWords []string `json:"new_model_words,omitempty"`
	// NewObjectWords ask for something to be made ("make a chair") and count
	// the same way, unless the rest of the clause has one of StepObjectWords
	// ("make a new texture"), which asks for a step on an existing model.
	// ClauseBreakWords end that clause ("make a robot and rig it").
	NewObjectWords   []string                     `json:"new_object_words,omitempty"`
	StepObjectWords  []string                     `json:"step_object_words,omitempty"`
	ClauseBreakWords []string                     `json:"clause_break_words,omitempty"`
	ExistingModel    ChatExistingModelWords       `json:"existing_model"`
	Failures         ChatProcessingFailuresSchema `json:"failures"`
}

// ChatPartAnswerWords read the person's answer about a part of a split model.
type ChatPartAnswerWords struct {
	// PartWords name a part beside its number ("部件 3", "第 3 个部件").
	// FollowWords may come after "第 3 个" in an answer ("第 3 个吧"); any other
	// word there is what is counted ("第 3 个方案") and names no part.
	PartWords   []string `json:"part_words,omitempty"`
	FollowWords []string `json:"follow_words,omitempty"`
	// NegationWords decline the number before or after them; TurnWords after an
	// earlier number end that ("不要 1 号用 3 号"). QuestionWords only ask about it.
	NegationWords []string `json:"negation_words,omitempty"`
	TurnWords     []string `json:"turn_words,omitempty"`
	QuestionWords []string `json:"question_words,omitempty"`
	// AllWords pick every part when the question was about the whole model;
	// WholeWords do so after a question about one part too.
	AllWords   []string `json:"all_words,omitempty"`
	WholeWords []string `json:"whole_words,omitempty"`
	// RefusalWords are a first clause that says no; RefusalOpenings start one.
	RefusalWords    []string `json:"refusal_words,omitempty"`
	RefusalOpenings []string `json:"refusal_openings,omitempty"`
}

type ChatProcessingFailuresSchema struct {
	// Categories and Actions map the runtime ids to the wording the Agent
	// reads. Every id of internal/generation's vocabulary must be present.
	Categories map[string]string `json:"categories"`
	Actions    map[string]string `json:"actions"`
	// Advice is one suggested next action per category, without internal
	// detail or upstream text.
	Advice map[string]string `json:"advice"`
	// CheckpointFailed is the Agent-facing note when a step's checkpoint
	// failed and the plan stopped before the next step.
	CheckpointFailed string `json:"checkpoint_failed"`
	// RevisionApplied is the Agent-facing note after a revision.
	RevisionApplied string `json:"revision_applied"`
	// ReasonRequired refuses a revision without a reason.
	ReasonRequired string `json:"reason_required"`
}

// ChatToolProcessingMessages are the LLM-facing rejection texts of a
// processing tool. {argument}, {step} and {detail} are substituted.
type ChatToolProcessingMessages struct {
	SourceRequired       string `json:"source_required"`
	SourceNotFound       string `json:"source_not_found"`
	SourceNotReady       string `json:"source_not_ready"`
	SourceIncompatible   string `json:"source_incompatible"`
	StepUnknown          string `json:"step_unknown"`
	ArgumentUnsupported  string `json:"argument_unsupported"`
	ReferenceUnsupported string `json:"reference_unsupported"`
	// ReferenceRequired refuses a step whose service requires one reference
	// image when the call, the current turn and the workspace selection
	// supplied none (or several), before anything is frozen (#92). Required
	// when the tool declares reference_argument.
	ReferenceRequired string `json:"reference_required,omitempty"`
	NoOffering        string `json:"no_offering"`
	InvalidInput      string `json:"invalid_input"`
	Unavailable       string `json:"unavailable"`
	// #251 revision texts. RevisionOutsidePlan refuses a step the approved
	// plan does not cover; RevisionNotStarted refuses moving a step that
	// prepared, was granted or submitted; RevisionRetryPerson refuses a retry
	// that may have been charged; RevisionApplied confirms one. {detail} and
	// {step} are substituted where present.
	RevisionOutsidePlan string `json:"revision_outside_plan,omitempty"`
	RevisionNotStarted  string `json:"revision_not_started,omitempty"`
	RevisionRetryPerson string `json:"revision_retry_person,omitempty"`
	RevisionApplied     string `json:"revision_applied,omitempty"`
	// Optional (#1356): the failed step's result is being, or was, fetched again
	// for free, so no paid attempt of it starts.
	StepRefetching string `json:"step_refetching,omitempty"`
	StepDelivered  string `json:"step_delivered,omitempty"`
	// RevisionCheckpointBlocked refuses replace/skip while a failed
	// checkpoint still blocks the plan; the Agent must insert the declared
	// contingency or waive the checkpoint first (#251 fix).
	RevisionCheckpointBlocked string `json:"revision_checkpoint_blocked,omitempty"`
	ContingencyUnknown        string `json:"contingency_unknown,omitempty"`
	CheckpointUnavailable     string `json:"checkpoint_unavailable,omitempty"`
	// SourceConfirmation is the refusal of a paid step on another model than
	// the one selected on the workspace, before the person agreed (#321 D).
	// {selected}, {source}, {step} and {reason} are substituted; {reason} is
	// SelectedSourceIncompatible when no available service accepts the
	// selected model for the step, otherwise empty. Empty disables the check.
	SourceConfirmation string `json:"source_confirmation,omitempty"`
	// SourceChoice refuses a paid step when nothing is selected or named and
	// the session has several models the step takes (#1462). {step}, {source}
	// and {models} are substituted. Empty disables the check.
	SourceChoice               string `json:"source_choice,omitempty"`
	SelectedSourceIncompatible string `json:"selected_source_incompatible,omitempty"`
	// SelectedServiceRefused joins {reason} when the service the person (or
	// the call) asked for cannot take the selected model: {reasons} is each
	// such service's refusal (#326 K), so the person learns why whichever
	// model the Agent tried. With it, SourceConfirmation carries {options}:
	// only combinations that can be submitted (the asked service on the
	// proposed model, any service that takes the selected one). Optional.
	SelectedServiceRefused string `json:"selected_service_refused,omitempty"`
	// Service holds the texts of a call that would not run the service the
	// person named (#321 G). Without it the tool does not check named
	// services.
	Service *ChatToolServiceMessages `json:"service,omitempty"`
	// SourceExpired replaces SourceIncompatible when the only obstacle is
	// that the Provider no longer keeps the source's original task and no
	// available Offering takes the saved file instead (#325). {step} is
	// substituted. Empty falls back to SourceIncompatible.
	SourceExpired string `json:"source_expired,omitempty"`
	// FormatConverting refuses a target format the source Task is still
	// converting as a post-success resource of its own (#457/#459): the
	// platform is already producing it, so nothing is submitted and the call
	// says so. {format} is the Schema format id. Empty leaves the call on the
	// ordinary route order, where the guarded admission refuses it.
	FormatConverting string `json:"format_converting,omitempty"`
	// FormatOversize refuses a target format the source Task did not save
	// because the file was too large (#1395): converting it again would be
	// charged and give a file of the same size. {format} is the Schema format
	// id. Empty falls back to SourceIncompatible.
	FormatOversize string `json:"format_oversize,omitempty"`
	// FormatUnavailable refuses a delivery-format call when no route delivers
	// the requested format and the Offerings that still take the source are
	// each fixed to another target format (#1048): nothing is submitted, and
	// the call says no service can deliver {format} for this model, naming the
	// formats those services do deliver in {formats} so the person can go on
	// with one. Required for a tool that declares delivery_format_argument.
	FormatUnavailable string `json:"format_unavailable,omitempty"`
}

// ChatToolServiceMessages are the LLM-facing texts a processing tool returns
// when the person named a service in their latest message (or answered a
// choice card) and this call cannot or would not run it (#321 G). Services
// are named by provider and model; Offering IDs travel only in the result's
// own fields, never in these texts.
type ChatToolServiceMessages struct {
	// Refused: no service the person named can run {step} on {source};
	// {requested} names them, {reasons} says why, {options} lists what works.
	Refused string `json:"refused"`
	// Confirmation: the call would run {service} instead of the {requested}
	// one(s) the person named; {reasons} says why those cannot (may be empty),
	// {cost} is the price of {service}, {options} lists what works.
	Confirmation string `json:"confirmation"`
	// Declined: the call would run {service}, which the person said not to
	// use ({step}, {source}, {cost}, {options}).
	Declined string `json:"declined"`
	// Refusal reasons: over the size limit ({service}, {size}, {limit}), a
	// file type it does not take, only results of a provider's
	// {capabilities}, not available now.
	TooLarge    string `json:"too_large"`
	Media       string `json:"media"`
	Task        string `json:"task"`
	Unavailable string `json:"unavailable"`
	// Expired: {service} needs the model's original task, which the provider
	// no longer keeps (#325), and takes no saved model file.
	Expired string `json:"expired"`
	// Options wraps the list of workable options ({options}).
	Options string `json:"options"`
	// OptionSource: a named service on the model the selected one was made
	// from ({service}, {handle}, {selected}, {cost}). OptionService: another
	// service on the same model ({service}, {source}, {cost}).
	OptionSource  string `json:"option_source"`
	OptionService string `json:"option_service"`
	// ReasonsSentence wraps the reasons inside Confirmation ({reasons});
	// ReasonSeparator and OptionSeparator join reasons and options.
	ReasonsSentence string `json:"reasons_sentence"`
	ReasonSeparator string `json:"reason_separator"`
	OptionSeparator string `json:"option_separator"`
	// Prices: {total} credits; with extras {base}, {extra} and {extra_for};
	// native units {amount} {unit}.
	CostCredits      string `json:"cost_credits"`
	CostCreditsExtra string `json:"cost_credits_extra"`
	CostNative       string `json:"cost_native"`
	// NoService is the refusal of a step no available service takes the
	// model for (#326), in the 加工 panel's terms: {step}, {source},
	// {reasons} (each service's reason), {prerequisite} (one of the
	// Prerequisite texts or empty) and {options}. Empty keeps the older
	// source_incompatible / source_expired texts.
	NoService string `json:"no_service,omitempty"`
	// PrerequisiteRuns: the step whose results the services take
	// ({prerequisite}) can run on {source} first with {services}, and its
	// result feeds {step} (the panel brings that step in).
	PrerequisiteRuns string `json:"prerequisite_runs,omitempty"`
	// PrerequisiteRefused: that step cannot run on {source} either; {reasons}.
	PrerequisiteRefused string `json:"prerequisite_refused,omitempty"`
	// OptionPrerequisite: {prerequisite} with {service} on {handle}, the
	// model {selected} was made from ({cost}), then {step}.
	OptionPrerequisite string `json:"option_prerequisite,omitempty"`
}

// ChatToolExecutionSchema declares the runtime implementation and safety
// contract for a tool. It remains server-side and is omitted from public DTOs.
//
// There is deliberately no `consent` field. A tool declared consent: human
// until #490, but no runtime read it: whether a step waits for a person is
// decided by approvalpolicy from the session's approval mode, the step's
// capability and what the frozen step costs. The paid-ness of a tool is already
// stated by effects: ["PAID_TASK"], which the validator pins to
// idempotency: required and cancellation: task; a second, never-read word for
// the same fact only looked like a guarantee.
type ChatToolExecutionSchema struct {
	ImplementationKey string                      `json:"implementation_key"`
	Effects           []string                    `json:"effects"`
	Scope             string                      `json:"scope"`
	Domains           []string                    `json:"domains"`
	Capabilities      []schemacontract.Capability `json:"capabilities"`
	Idempotency       string                      `json:"idempotency"`
	Cancellation      string                      `json:"cancellation"`
	// AgentScope is the tool's class for the session Agent scope: "2d", "3d",
	// "cross" (moves between 2D and 3D) or "utility" (neither; always
	// available). Every tool declares one.
	AgentScope string `json:"agent_scope"`
}

type ChatToolResultFields struct {
	Success   string `json:"success"`
	TaskID    string `json:"task_id"`
	ImageURLs string `json:"image_urls"`
	Error     string `json:"error"`
	Warning   string `json:"warning"`
	// EstimatedCredits and Approval are optional keys of the tool result the
	// Agent reads: the step's estimated credits and who approved it
	// ("policy" or "human"). An empty key omits the value.
	EstimatedCredits string `json:"estimated_credits,omitempty"`
	Approval         string `json:"approval,omitempty"`
	// ExtraCredits is the optional key of the part of the estimate that is
	// extra credits (extra export formats, billed options). It is present only
	// for a step that spent some; the estimate above already includes it.
	ExtraCredits string `json:"extra_credits,omitempty"`
	// ModelFormats is the optional key listing the model file formats a
	// succeeded 3D step delivered, so the Agent can name them to the user.
	ModelFormats string `json:"model_formats,omitempty"`
	// Model names the model a step used; ModelFallback is true when the
	// Schema's fallback chose it because the user had picked none for this
	// domain. Empty keys omit the values.
	Model         string `json:"model,omitempty"`
	ModelFallback string `json:"model_fallback,omitempty"`
	// ModelChoice is the optional key of the object naming who chose the 3D
	// model (#103): source user, agent, profile or default, the purpose id when
	// the profile chose, and the reason. Empty omits it.
	ModelChoice string `json:"model_choice,omitempty"`
	// ModelNote is the optional key of chat.presentation.messages
	// retired_model_fallback: the model the person picked is retired and the
	// step ran on its successor (#329 follow-up). Present only then.
	ModelNote string `json:"model_note,omitempty"`
	// MaskNote is the optional key of chat.presentation.messages
	// mask_not_applied_note: the Agent passed a mask but this turn had no
	// frozen selection mask, so the argument was dropped (#244). Present only
	// then; it never replaces a refusal when a frozen mask could not be bound.
	MaskNote string `json:"mask_note,omitempty"`
	// ReferenceNote is the optional key of a note about the reference picture
	// a step really used, such as "only the front view of a three-view group
	// is used", or, when the turn gave more pictures than the Offering takes,
	// the Offering's runtime.generation_messages reference-limit note (#329;
	// the same text reaches the approval card and the finished message). It
	// is present only when the note applies.
	ReferenceNote string `json:"reference_note,omitempty"`
	// SizeNote is the optional key of the note that, on a canvas turn, the
	// output size followed the artboard or used the nearest legal size
	// (#272), or that it followed the one reference picture (#296). It is
	// present only when the canvas or the reference set the size.
	SizeNote string `json:"size_note,omitempty"`
	// Budget is the optional key of the plan balance object a budget-mode
	// step's result carries (#103): the plan's state, limit, spent, reserved
	// and remaining credits. Reason is the optional key of the explanation a
	// step gives when the plan cannot cover it and the step waits for the
	// person. Empty keys omit the values (#103 review B4).
	Budget string `json:"budget,omitempty"`
	// Steps is the optional key of the 3D step standing a generation tool
	// result carries in a steps session (#330 step 3B), beside the budget
	// object: the person's mode, the asset's used steps and, under the cap
	// mode, the cap and the steps left. The object's property names are
	// declared by application.step_policy.result.schema. Empty keys omit the
	// value; a result without it has no step context (a step the policy does
	// not count, a session another approval mode governs, or a standing that
	// could not be read).
	Steps  string `json:"steps,omitempty"`
	Reason string `json:"reason,omitempty"`
	// PurposeBudgetNote is the optional key of the model3d_usage.budget_note
	// naming the step's values over the session purpose's budget (#129). It
	// is present only when some value is over it.
	PurposeBudgetNote string `json:"purpose_budget_note,omitempty"`
	// FinalPrompt is the optional key of the exact text prompt the server
	// submitted, present only when a layer changed it (#249). PromptNote is
	// the optional key of the object naming the layers applied, the
	// truncation and the length.
	FinalPrompt string `json:"final_prompt,omitempty"`
	PromptNote  string `json:"prompt_note,omitempty"`
	// StyleSources is the optional key naming the project assets whose
	// pictures this step actually injected (#240). It is present only when
	// some project asset was used, so the Agent can cite them as they are.
	StyleSources string `json:"style_sources,omitempty"`
	// SkillNote is the optional key of the note that the person's own style
	// Skill was applied instead of the one the call named (#548).
	SkillNote string `json:"skill_note,omitempty"`
	// Parameters is the optional key of the list of model parameters the step
	// really froze that differ from the Offering's defaults, each with its
	// label, value and source (#296). An empty list says every parameter is at
	// its default. It is declared only on a tool that submits a Task; the
	// processing plan tool builds its result elsewhere.
	Parameters string `json:"parameters,omitempty"`
	// Notices is the optional key of the list of notices a succeeded Task
	// carries (#284): each has its code, the Schema text in the turn's locale
	// and the positions it names. The list is present only when the Task has
	// notices, so a result without the key says the Task delivered everything.
	// Declared only on a tool that submits a Task.
	Notices string `json:"notices,omitempty"`
}

// ChatAgentToolSchema 声明非生成类 agent 控制工具（set_params /
// list_offerings / get_task）。与生成工具（ChatToolSchema）分离：控制工具无
// capability/idempotency/结果资产语义，仅 name/description/parameters。
type ChatAgentToolSchema struct {
	Name        string                  `json:"name"`
	Execution   ChatToolExecutionSchema `json:"execution"`
	Description string                  `json:"description"`
	Parameters  json.RawMessage         `json:"parameters"`
}

type ChatSkillsSchema struct {
	Feature    string                    `json:"feature"`
	Fields     ChatSkillCatalogFields    `json:"fields"`
	Creation   ChatSkillCreationSchema   `json:"creation"`
	Categories []ChatSkillCategorySchema `json:"categories"`
	Execution  ChatSkillExecutionSchema  `json:"execution"`
	Recipes    []ChatSkillRecipeSchema   `json:"recipes,omitempty"`
	// SystemSkills are Skills the Product Schema itself declares (as opposed to
	// the editable Skill catalog and personal Skills). A system Skill binds an
	// Agent tool (SkillSchema.Tool) instead of styling a generation prompt; it
	// is offered to every owner whatever Agent configuration version is live.
	SystemSkills []SkillSchema `json:"system_skills,omitempty"`
	// ToolDirectiveTemplate is the system-context block that tells the Agent a
	// tool-binding Skill was chosen. It uses {name}, {prompt} and {tool}.
	ToolDirectiveTemplate string `json:"tool_directive_template,omitempty"`
	// StyleDirectiveTemplate tells the Agent which style Skill the turn chose
	// (#564), with {name} and {summary}: the style itself is applied to the
	// prompt at submission, so without it the Agent cannot tell a chosen style
	// from none.
	StyleDirectiveTemplate string `json:"style_directive_template,omitempty"`
	// StyleSummaryMaxCharacters bounds {summary}: the Skill prompt's first
	// sentence, cut to this many characters.
	StyleSummaryMaxCharacters int `json:"style_summary_max_characters,omitempty"`
	// Skill availability and the picked instruction Skill (#1447, skill_availability.go).
	ChatSkillAvailabilitySchema
	// Directory is the Agent's Skill directory and use_skill contract (#548).
	Directory ChatSkillDirectorySchema `json:"directory,omitempty"`
	// Authoring is the server-only prompt that drafts a personal Skill from a
	// name and a requirement (#548); never projected publicly.
	Authoring ChatSkillAuthoringSchema `json:"authoring,omitempty"`
}

type ChatSkillCreationSchema struct {
	Route string `json:"route"`
	// ItemRoute reads, replaces and deletes one of the caller's own personal
	// Skills; it is Route followed by "/{skillID}".
	ItemRoute         string `json:"item_route,omitempty"`
	MaxNameCharacters int    `json:"max_name_characters"`
	RecommendedSize   string `json:"recommended_size"` // of a new Skill; empty: none, the model's default applies (#1089)
	// DraftRoute drafts a Skill from a name and a requirement with one chat
	// model call (#548); the draft is not saved. It is Route followed by
	// "/draft".
	DraftRoute string `json:"draft_route,omitempty"`
	// MaxRequirementCharacters bounds the requirement a draft is made from.
	MaxRequirementCharacters int `json:"max_requirement_characters,omitempty"`
}

type ChatSkillExecutionSchema struct {
	PromptTemplateFields ChatSkillPromptTemplateFields                        `json:"prompt_template_fields"`
	PromptTemplates      map[schemacontract.Capability]string                 `json:"prompt_templates"`
	ParameterOverrides   map[schemacontract.ParameterSemantic]json.RawMessage `json:"parameter_overrides"`
}

type ChatSkillPromptTemplateFields struct {
	UserInput   string `json:"user_input"`
	SkillPrompt string `json:"skill_prompt"`
}

type ChatSkillCatalogFields struct {
	Revision             string `json:"revision"`
	Skills               string `json:"skills"`
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	NameZH               string `json:"name_zh"`
	Category             string `json:"category"`
	RecommendedSize      string `json:"recommended_size"`
	ThumbnailPath        string `json:"thumbnail_path"`
	RawImageURL          string `json:"raw_image_url"`
	Prompt               string `json:"prompt"`
	ImageToImageTemplate string `json:"image_to_image_template"`
	Tags                 string `json:"tags"`
	Tool                 string `json:"tool"`
	RequiresImage        string `json:"requires_image"`
	DefaultMessage       string `json:"default_message"`
	OneShot              string `json:"one_shot"`
	Error                string `json:"error"`
	// Slug, Description and DescriptionDerived project the standard name, the
	// description (derived for a Skill stored without one) and whether it was
	// derived (#548); empty leaves the member out.
	Slug               string `json:"slug,omitempty"`
	Description        string `json:"description,omitempty"`
	DescriptionDerived string `json:"description_derived,omitempty"`
	Apply              string `json:"apply,omitempty"` // generation-prompt or instruction (#1447); empty leaves it out
}

type ChatSkillCategorySchema struct {
	ID                 string                      `json:"id"`
	Label              string                      `json:"label"`
	HiddenCapabilities []schemacontract.Capability `json:"hidden_capabilities"`
}

type ChatPresentationSchema struct {
	Messages ChatMessageTexts `json:"messages"`
	Status   ChatStatusTexts  `json:"status"`
}

type ChatMessageTexts struct {
	TurnActive string `json:"turn_active"`
	// SessionDeleteBlocked answers 409 to the deletion of a session (or of the
	// canvas project that owns one) while a SkillRun of it has work in flight:
	// a Task that has not ended or a grant waiting for its decision (#384).
	SessionDeleteBlocked string `json:"session_delete_blocked"`
	// ChoiceAnswered refuses an answer to a choice card that is no longer open;
	// ChoiceRejected one whose option the card does not offer (#321).
	ChoiceAnswered string `json:"choice_answered"`
	ChoiceRejected string `json:"choice_rejected"`
	// NotLastTurn answers 409 to a last-turn replacement whose messages are no
	// longer the session's last turn (#645): the page is out of date.
	NotLastTurn string `json:"not_last_turn,omitempty"`
	// BudgetPlanInactive answers 409 when a continuation is asked of a plan
	// that is no longer the session's active one (#410): it was replaced by a
	// newer plan, refused, or already completed. Empty falls back to
	// InvalidParameters.
	BudgetPlanInactive string `json:"budget_plan_inactive,omitempty"`
	// CandidateRejected refuses to pick or reject a picture that is not a 2D
	// result of the session (#1300). Empty falls back to InvalidParameters.
	CandidateRejected string `json:"candidate_rejected,omitempty"`
	SessionNotFound   string `json:"session_not_found"`
	MessageNotFound   string `json:"message_not_found"`
	EmptyTitle        string `json:"empty_title"`
	EmptyMessage      string `json:"empty_message"`
	InvalidParameters string `json:"invalid_parameters"`
	// MultiviewModelUnavailable refuses, when the turn starts, a structured
	// multiview request whose model is not an available Offering that takes
	// several views of one object (#373). Empty falls back to
	// InvalidParameters.
	MultiviewModelUnavailable string `json:"multiview_model_unavailable,omitempty"`
	// ProductionBriefConflict refuses a whole-brief replacement that lost
	// every bounded retry to a concurrent writer, so the caller retries instead
	// of overwriting the other change (#103 review C5).
	ProductionBriefConflict       string `json:"production_brief_conflict,omitempty"`
	StyleLockTextTooLong          string `json:"style_lock_text_too_long,omitempty"`
	StyleLockReferenceLimit       string `json:"style_lock_reference_limit,omitempty"`
	StyleLockReferenceInvalid     string `json:"style_lock_reference_invalid,omitempty"`
	StyleLockReferenceUnavailable string `json:"style_lock_reference_unavailable,omitempty"`
	StyleLockReferencesTrimmed    string `json:"style_lock_references_trimmed,omitempty"`
	// ReferencePriorityTrimmed explains a cut of the turn's ordinary reference
	// pictures while the visual anchors and style references were kept (#250)
	// ({maximum}, {anchors}, {dropped}).
	ReferencePriorityTrimmed string `json:"reference_priority_trimmed,omitempty"`
	// VisualAnchorSaved, VisualAnchorRemoved and VisualAnchorDeclined word the
	// set_visual_anchor tool's result (#250).
	VisualAnchorSaved                string `json:"visual_anchor_saved,omitempty"`
	VisualAnchorRemoved              string `json:"visual_anchor_removed,omitempty"`
	VisualAnchorDeclined             string `json:"visual_anchor_declined,omitempty"`
	InvalidReferenceIndices          string `json:"invalid_reference_indices"`
	ReferenceIndexOutOfRangeTemplate string `json:"reference_index_out_of_range_template"`
	// InvalidInputSource rejects an undeclared input_source; CanvasSourceMissing
	// rejects a canvas turn whose snapshot did not arrive or did not verify;
	// CanvasSourceToolRefused tells the Agent that a tool which reads no image
	// cannot serve a canvas turn ({tools} lists the tools that can) (#266).
	InvalidInputSource      string `json:"invalid_input_source"`
	CanvasSourceMissing     string `json:"canvas_source_missing"`
	CanvasSourceToolRefused string `json:"canvas_source_tool_refused"`
	// SelectionMaskWithoutCanvas refuses a selection mask on a turn that is
	// not a canvas turn or whose artboard snapshot did not verify (#244). The
	// mask is an input, not a claim: unlike a stale attachment it is never
	// dropped silently.
	SelectionMaskWithoutCanvas string `json:"selection_mask_without_canvas,omitempty"`
	// SelectionMaskInvalid and SelectionMaskSizeMismatch are the plain HTTP
	// refusals of an unreadable mask and one whose size differs from the
	// snapshot (#244); the Agent-facing templates below phrase the same
	// failures with a reason.
	SelectionMaskInvalid      string `json:"selection_mask_invalid,omitempty"`
	SelectionMaskSizeMismatch string `json:"selection_mask_size_mismatch,omitempty"`
	// SelectionMaskFormatMismatch refuses a mask whose artboard snapshot is
	// not of the mask's format, PNG (#583): the image edit wire takes a mask
	// only of the picture's format, and nothing is converted.
	SelectionMaskFormatMismatch string `json:"selection_mask_format_mismatch,omitempty"`
	// MaskUnreadableTemplate, MaskSizeMismatchTemplate and MaskUnsupportedTemplate
	// are the Agent-facing refusals of a selection mask (#244): the mask asset
	// could not be read or is not owned ({reason}); its pixel size differs from
	// the artboard snapshot ({mask} {canvas}); or the chosen model declares no
	// mask parameter ({model} {choices} lists the models that do).
	MaskUnreadableTemplate   string `json:"mask_unreadable_template,omitempty"`
	MaskSizeMismatchTemplate string `json:"mask_size_mismatch_template,omitempty"`
	MaskUnsupportedTemplate  string `json:"mask_unsupported_template,omitempty"`
	// MaskNoSupportedModel refuses a frozen mask when no available Offering of
	// the capability declares a mask parameter (#244).
	MaskNoSupportedModel string `json:"mask_no_supported_model,omitempty"`
	// MaskModelSwitchNote says a step moved to a mask-capable model because the
	// person had not chosen one ({from} {to}); MaskNotAppliedNote explains that
	// the Agent's own mask argument was dropped because the turn carried no
	// frozen selection mask; MaskApprovalNote tells the approval card that only
	// the selected region changes (#244).
	MaskModelSwitchNote string `json:"mask_model_switch_note,omitempty"`
	MaskNotAppliedNote  string `json:"mask_not_applied_note,omitempty"`
	MaskApprovalNote    string `json:"mask_approval_note,omitempty"`
	// RetiredModelFallback is the note a generation step's result carries
	// (result_fields.model_note) when the turn named a retired model and the
	// service ran its successor instead ({from}, {to}; #329 follow-up).
	RetiredModelFallback string `json:"retired_model_fallback,omitempty"`
	// ModelChoiceConflict refuses a 3D call whose explicit model disagrees
	// with the model the person locked in this session ({locked}, {requested});
	// ModelChoiceUnavailable refuses a model the call named that is not
	// available or cannot take the input ({model}, {choices}) (#103). Neither
	// submits a Task.
	ModelChoiceConflict    string `json:"model_choice_conflict,omitempty"`
	ModelChoiceUnavailable string `json:"model_choice_unavailable,omitempty"`
	// ModelUsedNote is the line the server adds to the end of a reply that ran
	// generation steps (#810): which models ran and why, so the person sees
	// the model and can change it in one step. The server writes it, never the
	// Agent. {models} is the distinct models of the reply, each as
	// ModelUsedItem and joined by ModelUsedSeparator. Optional; when declared,
	// the item, the separator and every basis text below are required.
	ModelUsedNote string `json:"model_used_note,omitempty"`
	// ModelUsedItem words one model of the line ({model}, {basis}).
	ModelUsedItem      string `json:"model_used_item,omitempty"`
	ModelUsedSeparator string `json:"model_used_separator,omitempty"`
	// The basis texts say why a model ran, by the model_choice source:
	// the person's lock, request or approved plan; the Agent's reasoned
	// choice; a purpose's recommendation ({profile}); the Schema's default
	// purpose standing in for a brief that names none ({profile}); the
	// Offering's own default.
	ModelUsedBasisUser     string `json:"model_used_basis_user,omitempty"`
	ModelUsedBasisAgent    string `json:"model_used_basis_agent,omitempty"`
	ModelUsedBasisProfile  string `json:"model_used_basis_profile,omitempty"`
	ModelUsedBasisInferred string `json:"model_used_basis_inferred,omitempty"`
	ModelUsedBasisDefault  string `json:"model_used_basis_default,omitempty"`
	// ChoiceOptionInvalid refuses a direction card whose Agent-supplied
	// options are too few, too many, or not bounded tokens (#239).
	ChoiceOptionInvalid string `json:"choice_option_invalid,omitempty"`
	// ChoiceOpenInReply refuses a second choice card while a card the same
	// Agent reply opened is still pending: one reply asks one card (#615).
	ChoiceOpenInReply string `json:"choice_open_in_reply,omitempty"`
	// OfferingChoiceUnavailable tells the Agent that the Offering named by a
	// tool's offering_argument is not enabled or available ({choices} lists
	// the ones that are); SourceOfferingUnpaired that the source Task of an
	// offering_from_source tool pairs with no available Offering (#189).
	// SourceOfferingCanvas replaces it when the source named is the turn's
	// artboard snapshot that shows no single pairable Task, and
	// SourceOfferingCandidates ({handles}) follows either one with the image
	// handles of this session that would pair.
	OfferingChoiceUnavailable string `json:"offering_choice_unavailable"`
	SourceOfferingUnpaired    string `json:"source_offering_unpaired"`
	SourceOfferingCanvas      string `json:"source_offering_canvas"`
	SourceOfferingCandidates  string `json:"source_offering_candidates"`
	Interrupted               string `json:"interrupted"`
	InterruptedPrompt         string `json:"interrupted_prompt"`
	GenerationFailed          string `json:"generation_failed"`
	// GenerationPending is the tool result when the Agent's wait deadline passed
	// while the Task was still running or queued upstream (#468, #460 review 4):
	// the turn reports that it is still in progress instead of a failure, with
	// the Task ID ({task_id}) so the Agent can tell the person to keep waiting.
	GenerationPending string `json:"generation_pending,omitempty"`
	// GenerationInputStale is the tool result of a step the generation kernel
	// refused before writing any Task because its frozen input no longer
	// matches today's Schema, Offering, assets, dependencies or canvas, or its
	// adapter is gone (#516). Nothing was submitted or charged; the Agent
	// prepares the step again instead of the turn replaying it. Optional:
	// without it the generic generation error text is returned.
	GenerationInputStale string `json:"generation_input_stale,omitempty"`
	// SubmissionUnconfirmed is the failure text of a turn whose paid call could
	// not be confirmed submitted or not within the Agent request timeout: the
	// turn stops replaying it and ends failed, and a Task that was accepted
	// stays with the generation kernel (#516). Optional: without it the
	// unknown error text is shown.
	SubmissionUnconfirmed string `json:"submission_unconfirmed,omitempty"`
	GenerationError       string `json:"generation_error"`
	SummaryFailed         string `json:"summary_failed"`
	NoResult              string `json:"no_result"`
	UnknownError          string `json:"unknown_error"`
	// AgentImagesUnsupported replaces UnknownError when the Agent model
	// refused a request that carried pictures (#253).
	AgentImagesUnsupported string `json:"agent_images_unsupported"`
	// AgentImageInvalid replaces UnknownError when the upstream read the
	// request's picture and refused that picture: its dimensions, size, format
	// or number is outside what the model takes (#497). It says the picture is
	// the problem, so the person is not sent to change a model that reads
	// images fine. Optional: without it such a refusal reads as the unknown
	// error. AgentImageInvalidReasons follows it with what the upstream
	// objected to ({reasons}), labelled by AgentImageInvalidReasonLabels and
	// joined with AgentImageInvalidReasonSeparator, the way a content-safety
	// refusal reads its reasons.
	AgentImageInvalid                string            `json:"agent_image_invalid,omitempty"`
	AgentImageInvalidReasons         string            `json:"agent_image_invalid_reasons,omitempty"`
	AgentImageInvalidReasonLabels    map[string]string `json:"agent_image_invalid_reason_labels,omitempty"`
	AgentImageInvalidReasonSeparator string            `json:"agent_image_invalid_reason_separator,omitempty"`
	// AgentContentRejected replaces UnknownError when the upstream's content
	// moderation refused the request's pictures or text (#35).
	AgentContentRejected string `json:"agent_content_rejected"`
	// AgentQuotaExhausted replaces UnknownError when the chat connection's
	// error_mapping reads the refusal as a used-up account balance or key
	// quota (#120: the LLMs gateway's 429 quota_exceeded).
	AgentQuotaExhausted string `json:"agent_quota_exhausted"`
	// AgentInlineImageOutput replaces UnknownError when the Agent model drew
	// a picture itself instead of answering or calling a generation tool.
	AgentInlineImageOutput string `json:"agent_inline_image_output"`
	// AgentUpstreamInterrupted replaces UnknownError when the chat model call
	// failed transiently and its retries did not help, or the reply broke off
	// after it had started streaming (#509): the person may send the message
	// again. Optional: without it the unknown error is shown.
	AgentUpstreamInterrupted string `json:"agent_upstream_interrupted,omitempty"`
	// AgentEmptyResponse is what the reply says when a model round answered
	// with no text and no tool call and its retry (chat.agent.retry.
	// empty_response_retries) did not help (#638): the turn ends with the
	// empty_response end reason instead of passing as completed. Optional:
	// without it the no_result text is shown when the reply has nothing else.
	AgentEmptyResponse string `json:"agent_empty_response,omitempty"`
	// CardFailureNotice is what the reply says when it ends at an open card
	// while a tool of the same round failed and the follow-up round wrote
	// nothing (#832): {step} is the public name of the failed step or steps. The card stays,
	// and the person answers it or asks for the step again. Required, and
	// {step} is its only placeholder.
	CardFailureNotice string `json:"card_failure_notice,omitempty"`
	// AgentReplyTruncated is appended to a reply whose model round stopped at
	// its output token limit (finish_reason length, #665): the text may be cut
	// and the round's tool calls, whose arguments may be cut, did not run.
	// AgentReplyFiltered is appended when the upstream's content filter ended
	// the round (finish_reason content_filter). Optional: without them the
	// reply keeps what arrived and says nothing more.
	AgentReplyTruncated string `json:"agent_reply_truncated,omitempty"`
	AgentReplyFiltered  string `json:"agent_reply_filtered,omitempty"`
	// ToolRoundsCapped ends a reply that reached
	// chat.agent.max_tool_rounds_per_turn (#665); {limit} is that bound.
	// Optional: without it the reply ends without a note.
	ToolRoundsCapped string `json:"tool_rounds_capped,omitempty"`
	// ToolCallNotStarted ends a reply that copied the platform's tool note and
	// still made none of the calls after it was sent back (#1405). Optional.
	ToolCallNotStarted string `json:"tool_call_not_started,omitempty"`
	// ToolResultTruncated is the note on a tool result shortened to
	// chat.agent.max_tool_result_characters (#665): {tool} is the tool name,
	// {size} the original length and {limit} the bound, both in characters,
	// and {cut} one of the ToolResultCut* phrases saying what was cut. The
	// note asks the Agent to narrow the request. Required while the bound is
	// set.
	ToolResultTruncated  string `json:"tool_result_truncated,omitempty"`
	ToolResultCutStrings string `json:"tool_result_cut_strings,omitempty"`
	ToolResultCutItems   string `json:"tool_result_cut_items,omitempty"`
	ToolResultCutText    string `json:"tool_result_cut_text,omitempty"`
	// AgentReadOutOfScope answers get_task, and a picture compare_model_reference
	// names by ID, when the Task or asset is not readable from the session:
	// another session of the owner (not an ancestor of this branch, not
	// registered in the session's project) or one that does not exist. The
	// same words for both, so the answer never says whether the ID exists
	// (#665); {id} is the named ID. Optional: without it the tools keep their
	// generic refusal.
	AgentReadOutOfScope string `json:"agent_read_out_of_scope,omitempty"`
	// AgentRequestRejected replaces UnknownError when the upstream refused the
	// request for one of its own parameters (HTTP 400 invalid_request_error
	// that names the request field); {param} is that field's name. The
	// upstream's own wording stays in the log (#401). Optional: without it
	// such a refusal reads as the unknown error.
	AgentRequestRejected string `json:"agent_request_rejected,omitempty"`
	// AgentNotConfigured is what the person reads while the live Agent has no
	// API key or no model: Agent replies and prompt enhancement are off (#253).
	AgentNotConfigured string `json:"agent_not_configured"`
	// ErrorReference is appended to a failed reply with the assistant message
	// ID that the server log records, so users can quote it (#240).
	ErrorReference string `json:"error_reference,omitempty"`
	// ReasoningUnavailable refuses a thinking-level write while the session's
	// model offers no level. Compaction* answer a compaction request: a turn
	// is still running, nothing lies before the kept rounds ({rounds}), the
	// summary call failed (the session stays as it was), or the deployment
	// has compaction off (#322).
	ReasoningUnavailable  string `json:"reasoning_unavailable,omitempty"`
	CompactionTurnActive  string `json:"compaction_turn_active,omitempty"`
	CompactionNothing     string `json:"compaction_nothing,omitempty"`
	CompactionFailed      string `json:"compaction_failed,omitempty"`
	CompactionUnavailable string `json:"compaction_unavailable,omitempty"`
	BranchTurnActive      string `json:"branch_turn_active,omitempty"`
	BranchPendingApproval string `json:"branch_pending_approval,omitempty"`
	BranchScene           string `json:"branch_scene,omitempty"`
	// ChatModelUnavailable refuses a chat-model write while the deployment
	// keeps no per-session choice; ChatModelInvalid one naming a model that
	// is not available (#322 Scope 5).
	ChatModelUnavailable string `json:"chat_model_unavailable,omitempty"`
	ChatModelInvalid     string `json:"chat_model_invalid,omitempty"`
	SSEInterrupted       string `json:"sse_interrupted"`
	InternalError        string `json:"internal_error"`
	Unauthenticated      string `json:"unauthenticated"`
	AgentBusy            string `json:"agent_busy"`
	TurnStopped          string `json:"turn_stopped"`
	// ToolArgumentsInvalid is the tool result of a call whose arguments the
	// model wrote as invalid JSON: the tool did not run, and the Agent writes
	// the call again. ToolUnavailable ({tool}) is the result of a call to a tool
	// this reply cannot run. Both are ordinary tool results, not a failed turn
	// (#378).
	ToolArgumentsInvalid string `json:"tool_arguments_invalid"`
	ToolUnavailable      string `json:"tool_unavailable"`
	// ToolArgumentsSchemaInvalid ({tool}, {reason}) is the result of a call
	// to an Agent tool whose arguments are valid JSON but break the tool's
	// declared parameters; {reason} names the field and the rule (#665).
	ToolArgumentsSchemaInvalid string `json:"tool_arguments_schema_invalid,omitempty"`
	// ToolArgumentNotAllowed ({field}, {choices}) is the {reason} of a value
	// outside the parameter's enum; {choices} lists the declared values
	// (#665). Without it the reason is the validator's own wording, which
	// lists them too.
	ToolArgumentNotAllowed string `json:"tool_argument_not_allowed,omitempty"`
	// The InputGap* texts are how a processing tool names a required input its
	// call did not supply (#92, A3 #121): Missing joins {name}, {type},
	// {options} and {supply}. {type} is built from InputGapReferenceImage, or
	// InputGapTextLimit ({max}), and InputGapLabeled ({label}, {type}) when the
	// parameter has a public label; {options} from InputGapOptions ({values});
	// {supply} from the InputGapSupply* texts ({argument}). InputShape lists the
	// fields the call sent as {fields}, each from the InputShape* texts ({name},
	// {count}): a field name and a type or size, never a value.
	InputGapMissing           string `json:"input_gap_missing"`
	InputGapReferenceImage    string `json:"input_gap_reference_image"`
	InputGapTextLimit         string `json:"input_gap_text_limit"`
	InputGapLabeled           string `json:"input_gap_labeled"`
	InputGapOptions           string `json:"input_gap_options"`
	InputGapSupplyReference   string `json:"input_gap_supply_reference"`
	InputGapSupplyArgument    string `json:"input_gap_supply_argument"`
	InputGapSupplyUnavailable string `json:"input_gap_supply_unavailable"`
	InputShape                string `json:"input_shape"`
	InputShapeText            string `json:"input_shape_text"`
	InputShapeList            string `json:"input_shape_list"`
	InputShapeBoolean         string `json:"input_shape_boolean"`
	InputShapeNumber          string `json:"input_shape_number"`
	InputShapeValue           string `json:"input_shape_value"`
	// The InputRule* texts say which count input rule of the Offering a call
	// broke (an input group that takes at most or at least some of its
	// members, such as a prompt or a style picture but not both): TooMany
	// ({inputs}, {maximum}, {given}, {reason}) and TooFew ({inputs},
	// {minimum}, {given}, {reason}). {inputs} joins InputRuleMember ({name},
	// {argument}: the tool argument that carries it) or the bare parameter
	// name; {reason} is InputRuleReason ({reason}) around the rule's own
	// Schema message, or empty. Only Schema facts are filled, never a value.
	InputRuleTooMany string `json:"input_rule_too_many"`
	InputRuleTooFew  string `json:"input_rule_too_few"`
	InputRuleMember  string `json:"input_rule_member"`
	InputRuleReason  string `json:"input_rule_reason"`
	// GenerationFailedByClass replaces GenerationFailed in the tool result
	// when the Task failed with one of these failure classes, so the Agent and
	// the user hear the real cause (for example an exhausted provider balance)
	// instead of a generic failure. Keys are failure classes.
	GenerationFailedByClass map[string]string `json:"generation_failed_by_class,omitempty"`
	// ContentRejectedReasons follows a content-safety refusal's text, for a
	// failed Task and for the Agent's own request alike, with the reasons the
	// upstream's review gave ({reasons}, #35). ContentRejectedReasonLabels
	// names each reason (a vendor token, lower case with "-" and "/" read as
	// "_"); a reason without a label is shown as is. The labels are joined
	// with ContentRejectedReasonSeparator.
	ContentRejectedReasons         string            `json:"content_rejected_reasons,omitempty"`
	ContentRejectedReasonLabels    map[string]string `json:"content_rejected_reason_labels,omitempty"`
	ContentRejectedReasonSeparator string            `json:"content_rejected_reason_separator,omitempty"`
	// GenerationFailedMeteredByClass is the variant of GenerationFailedByClass
	// for an Offering that bills in credits (credits_metered). A class listed
	// here means: the upstream may already have finished and charged, so the
	// Agent must not resubmit on its own; the text states the cause and leaves
	// the retry to the user. It wins over GenerationFailedByClass.
	GenerationFailedMeteredByClass map[string]string `json:"generation_failed_metered_by_class,omitempty"`
	// GenerationFailedAmbiguous is the text of a failure whose upstream may
	// already have run and charged (an ambiguous failure: an unknown
	// submission, an accepted job that timed out; #136) when no class text
	// applies: the Agent does not resubmit and has the result checked first.
	// With credits_metered, this text or the class text also declares that a
	// repeat of the same kind waits for a person (#1321, UnstoredChargedTasks).
	GenerationFailedAmbiguous string `json:"generation_failed_ambiguous,omitempty"`
	// GenerationFailedCharged is the text of a job that ended failed and whose
	// upstream reports it was charged (generation.Failure.Charged, #1329): the
	// Agent does not resubmit, and a repeat of the same kind waits for a
	// person. Empty falls back to GenerationFailedAmbiguous.
	GenerationFailedCharged string `json:"generation_failed_charged,omitempty"`
	// GenerationFailedChargedReason joins that text ({message}) with the cause
	// of the failure and its next step ({detail}: the public text the task card
	// shows, #1343), so a person asked to pay again knows what refused the step.
	// Optional: without it the Agent reads the charge notice alone.
	GenerationFailedChargedReason string `json:"generation_failed_charged_reason,omitempty"`
	// GenerationFailedVendorMetered is the text of a vendor failure
	// (generation.VendorFailure: the provider was busy, unreachable or failed
	// the job on its side) of an Offering that bills in credits, when no
	// metered class text applies (#758): it says the vendor failed, not the
	// input, that the system did not resend it, and leaves the retry to the
	// user, who may be charged again. The Agent relays it and does not
	// resubmit on its own. Empty keeps the class text.
	GenerationFailedVendorMetered string `json:"generation_failed_vendor_metered,omitempty"`
	// UpstreamHTTPError is the one wording of an upstream HTTP error a person
	// reads: provider, status and the declared reason.
	UpstreamHTTPError UpstreamHTTPErrorTexts `json:"upstream_http_error"`
}

type ChatStatusTexts struct {
	Generating string `json:"generating"`
	// Thinking is shown while a model round has no visible output yet (#285).
	Thinking string `json:"thinking,omitempty"`
	// Compacting is shown while a turn first compacts the context;
	// CompactionFailed when that failed and the turn goes on with the full
	// context; Compacted when it succeeded (#322).
	Compacting       string `json:"compacting,omitempty"`
	CompactionFailed string `json:"compaction_failed,omitempty"`
	Compacted        string `json:"compacted,omitempty"`
	// QueuedSubmission is shown while a paid step waits to be submitted again
	// because the in-flight task admission is full.
	QueuedSubmission string `json:"queued_submission,omitempty"`
	// PreparingTool is shown from the first fragment of a tool call the model
	// is writing until the call runs, so a long argument stream does not keep
	// showing the thinking status (#375).
	PreparingTool string `json:"preparing_tool,omitempty"`
}

type ChatAuditSchema struct {
	CreateAction        string `json:"create_action"`
	DeleteAction        string `json:"delete_action"`
	SessionResourceType string `json:"session_resource_type"`
	MessageResourceType string `json:"message_resource_type"`
	// ApprovalModeAction records a change of the session approval mode.
	ApprovalModeAction string `json:"approval_mode_action"`
	// AgentScopeAction records a change of the session Agent scope.
	AgentScopeAction string `json:"agent_scope_action"`
	// ProductionBriefAction records a change of the session production brief.
	ProductionBriefAction string `json:"production_brief_action"`
	// TurnBackgroundAction records that a person stopped waiting for a turn
	// whose Task keeps running (#137). It is required with
	// runtime.http.legacy_routes.chat_turn_background.
	TurnBackgroundAction string `json:"turn_background_action,omitempty"`
}

type RuntimeConfigurationSchema struct {
	Settings map[string]RuntimeSettingSchema `json:"settings"`
	// RetiredEnvironment lists environment variables that earlier releases
	// read and this one ignores (#249). A deployment that still sets one
	// starts normally and logs one warning naming them, never their values.
	RetiredEnvironment []string `json:"retired_environment,omitempty"`
}

type RuntimeSettingSchema struct {
	Type                 string                    `json:"type"`
	Environment          []EnvironmentSourceSchema `json:"environment"`
	Default              string                    `json:"default"`
	DefaultByEnvironment map[string]string         `json:"default_by_environment,omitempty"`
	Separator            string                    `json:"separator,omitempty"`
	Secret               bool                      `json:"secret,omitempty"`
	Required             bool                      `json:"required,omitempty"`
	AllowedValues        []string                  `json:"allowed_values,omitempty"`
}

type EnvironmentSourceSchema struct {
	Name       string `json:"name"`
	TrimSuffix string `json:"trim_suffix,omitempty"`
	Append     string `json:"append,omitempty"`
	// Deprecated marks a historical alias that still works but is logged at
	// startup with the canonical name to use instead (#252).
	Deprecated bool `json:"deprecated,omitempty"`
}

type CoordinatorRuntimeSchema struct {
	PollIntervalMilliseconds int `json:"poll_interval_milliseconds"`
	LeaseSeconds             int `json:"lease_seconds"`
	BatchSize                int `json:"batch_size"`
	Concurrency              int `json:"concurrency"`
	LeaseRenewMilliseconds   int `json:"lease_renew_milliseconds"`
	MaxBackoffMilliseconds   int `json:"max_backoff_milliseconds"`
	// ShutdownGraceSeconds 界定停机排水窗口：停止领取新任务后，在飞
	// Provider 调用与租约续期最多再运行这么久，超时才强制中断（中断
	// 的提交按既有 SUBMISSION_UNKNOWN 语义处理）。0 视为未声明。
	ShutdownGraceSeconds int `json:"shutdown_grace_seconds,omitempty"`
	// DispatchCheckpointMaxBytes 声明私有派发意图（W4 §4.2）的大小上限；
	// 0 视为未声明，运行时按默认值处理。服务端内部调度参数，禁止进入
	// 公开投影（Public() 显式剥离）。
	DispatchCheckpointMaxBytes int64 `json:"dispatch_checkpoint_max_bytes,omitempty"`
	// DefaultRequestTimeoutSeconds 是 Offering 未声明 timeout_seconds 时
	// 的单次上游请求兜底时长（B17：原内核硬编码 30 分钟迁入 Schema）。
	// 0 视为未声明，运行时按默认值处理；服务端内部参数，禁止进入公开投影。
	DefaultRequestTimeoutSeconds int `json:"default_request_timeout_seconds,omitempty"`
}

type ProviderAccountSchema struct {
	ProviderID     string                `json:"provider_id"`
	BaseURLSetting string                `json:"base_url_setting"`
	APIKeySetting  string                `json:"api_key_setting"`
	Balance        ProviderBalanceSchema `json:"balance"`
}

type ProviderBalanceSchema struct {
	NativeUnit            string  `json:"native_unit,omitempty"`
	NativeUnitLabel       string  `json:"native_unit_label,omitempty"`
	MockNativeAmount      string  `json:"mock_native_amount,omitempty"`
	AdapterKey            string  `json:"adapter_key"`
	EndpointPath          string  `json:"endpoint_path"`
	AuthorizationHeader   string  `json:"authorization_header"`
	AuthorizationType     string  `json:"authorization_type"`
	UpstreamBalanceField  string  `json:"upstream_balance_field"`
	RequestTimeoutSeconds int     `json:"request_timeout_seconds"`
	ResponseMaxBytes      int64   `json:"response_max_bytes"`
	ErrorBodyMaxBytes     int64   `json:"error_body_max_bytes"`
	MockValue             float64 `json:"mock_value"`
}

type HTTPRuntimeSchema struct {
	ReadHeaderTimeoutSeconds int   `json:"read_header_timeout_seconds"`
	ReadTimeoutSeconds       int   `json:"read_timeout_seconds"`
	WriteTimeoutSeconds      int   `json:"write_timeout_seconds"`
	IdleTimeoutSeconds       int   `json:"idle_timeout_seconds"`
	ShutdownTimeoutSeconds   int   `json:"shutdown_timeout_seconds"`
	JSONBodyMaxBytes         int64 `json:"json_body_max_bytes"`
	MultipartBodyMaxBytes    int64 `json:"multipart_body_max_bytes"`
	// CSRFOriginEnforced 为 true 时，状态变更请求携带的 Origin 必须与
	// 站点同源（SEC-03）；SecurityHeaders 是全站响应安全头（SEC-04）。
	CSRFOriginEnforced bool                       `json:"csrf_origin_enforced"`
	SecurityHeaders    map[string]string          `json:"security_headers"`
	TaskAdmission      TaskAdmissionRuntimeSchema `json:"task_admission"`
	DefaultPageSize    int                        `json:"default_page_size"`
	MaximumPageSize    int                        `json:"maximum_page_size"`
	MaximumRecentTasks int                        `json:"maximum_recent_tasks"`
	// MaximumLineageTasks bounds how many tasks of one session the version
	// chain reads; older ones show as unknown parents.
	MaximumLineageTasks        int    `json:"maximum_lineage_tasks"`
	LineagePageSize            int    `json:"lineage_page_size"`
	PrivateCacheControl        string `json:"private_cache_control"`
	ImmutableAssetCacheControl string `json:"immutable_asset_cache_control"`
	SchemaCacheControl         string `json:"schema_cache_control"`
	// ThumbnailCacheControl lets the owner's browser reuse thumbnail bytes for
	// a short time (#225). It applies only to task assets whose role is in
	// ThumbnailAssetRoles and only after authorization; everything else keeps
	// PrivateCacheControl. ThumbnailCacheMaxAgeSeconds caps its max-age.
	ThumbnailCacheControl       string   `json:"thumbnail_cache_control"`
	ThumbnailCacheMaxAgeSeconds int      `json:"thumbnail_cache_max_age_seconds"`
	ThumbnailAssetRoles         []string `json:"thumbnail_asset_roles"`
	// SessionChangeClearSiteData is sent on login and logout so a browser drops
	// cached private bytes when the signed-in user changes.
	SessionChangeClearSiteData string                      `json:"session_change_clear_site_data,omitempty"`
	Routes                     CoreHTTPRoutesSchema        `json:"routes"`
	LegacyRoutes               LegacyHTTPRoutesSchema      `json:"legacy_routes"`
	LegacyProviderBalance      LegacyProviderBalanceSchema `json:"legacy_provider_balance"`
	CandidateProxy             CandidateProxySchema        `json:"candidate_proxy"`
	// ClientErrorReport bounds Routes.ClientErrors; server-only.
	ClientErrorReport ClientErrorReportSchema `json:"client_error_report"`
	// APIRateLimit caps requests per client address per minute under
	// PathPrefix (#256). Zero disables it (historical Catalogs).
	APIRateLimit APIRateLimitSchema `json:"api_rate_limit"`
}

type APIRateLimitSchema struct {
	PathPrefix        string `json:"path_prefix"`
	RequestsPerMinute int    `json:"requests_per_minute"`
}

type ClientErrorReportSchema struct {
	MaxBodyBytes      int64 `json:"max_body_bytes"`
	PerOwnerPerMinute int   `json:"per_owner_per_minute"`
	MaxTextCharacters int   `json:"max_text_characters"`
	// Anonymous* bound reports from signed-out pages (#317). Per client is
	// per address (an IPv6 /64); the global cap holds across all addresses.
	// AnonymousGlobalPerMinute 0 keeps the route signed-in only.
	AnonymousMaxBodyBytes       int64 `json:"anonymous_max_body_bytes,omitempty"`
	AnonymousPerClientPerMinute int   `json:"anonymous_per_client_per_minute,omitempty"`
	AnonymousGlobalPerMinute    int   `json:"anonymous_global_per_minute,omitempty"`
	AnonymousMaxTextCharacters  int   `json:"anonymous_max_text_characters,omitempty"`
}

type CoreHTTPRoutesSchema struct {
	Home             string `json:"home"`
	Liveness         string `json:"liveness"`
	Readiness        string `json:"readiness"`
	ProductSchema    string `json:"product_schema"`
	AccountUsage     string `json:"account_usage"`
	AccountResources string `json:"account_resources"`
	// AccountStepPolicy reads and writes the person's 3D step settings (#330);
	// empty (historical Catalogs) leaves the route unregistered.
	AccountStepPolicy string `json:"account_step_policy,omitempty"`
	// AccountAccessKeys lists (GET) and issues (POST) the person's personal
	// access keys (#332); AccountAccessKey revokes one (DELETE, {id}). Both
	// need a real browser session. Empty (historical Catalogs) leaves them
	// unregistered.
	AccountAccessKeys string `json:"account_access_keys,omitempty"`
	AccountAccessKey  string `json:"account_access_key,omitempty"`
	ChatSkills        string `json:"chat_skills"`
	// ClientErrors receives browser error reports for the server log (#233).
	ClientErrors        string `json:"client_errors,omitempty"`
	ProviderStatus      string `json:"provider_status,omitempty"`
	ChatSessionApproval string `json:"chat_session_approval"`
	ChatSessionBranch   string `json:"chat_session_branch,omitempty"`
	ChatSessionNotes    string `json:"chat_session_notes"`
	// ChatSessionSelfChecks reads the session's persisted 3D self-check
	// records (#246); the record is session data, not a Task projection.
	ChatSessionSelfChecks string `json:"chat_session_self_checks,omitempty"`
	ChatSessionStyleLock  string `json:"chat_session_style_lock,omitempty"`
	ChatSessionBrief      string `json:"chat_session_brief,omitempty"`
	// ChatSessionPurposeParameters reads the values the session's purpose gives
	// the parameters an Offering declares as following it (#306), for the 加工
	// panel to show before a step is confirmed. Empty (historical Catalogs)
	// disables the read.
	ChatSessionPurposeParameters string `json:"chat_session_purpose_parameters,omitempty"`
	// ChatSessionModel3D writes the 3D model the person explicitly picked in
	// the session (#103); it is a lock for the generation tools and submits
	// nothing. Empty (historical Catalogs) disables the write.
	ChatSessionModel3D string `json:"chat_session_model3d,omitempty"`
	// ChatSessionModel2D writes the 2D model the person explicitly picked in
	// the session (#239), the same kind of lock for the image tools. Empty
	// (historical Catalogs) disables the write.
	ChatSessionModel2D string `json:"chat_session_model2d,omitempty"`
	// ChatSessionBudget decides one production plan card of the session (#103):
	// PUT {sessionID, budgetID} with {"decision": "approve"|"deny"}.
	ChatSessionBudget string `json:"chat_session_budget,omitempty"`
	// ChatSessionBudgetContinue starts the turn that runs a plan the person left
	// unfinished (#410): POST {sessionID, budgetID}. Empty (historical Catalogs)
	// disables the route, and the card offers no continue button.
	ChatSessionBudgetContinue string `json:"chat_session_budget_continue,omitempty"`
	ChatSessionPick           string `json:"chat_session_pick"`
	// ChatSessionViewed records that the person opened the session (#1174):
	// POST {sessionID} sets its last viewed time, which the unread marker of
	// the session list reads. Empty (historical Catalogs) leaves the route
	// unregistered and the browser skips the call.
	ChatSessionViewed string `json:"chat_session_viewed,omitempty"`
	// ChatSessionCanvasUnavailable reads which board pictures the Agent would not get (#1300). Empty leaves it out.
	ChatSessionCanvasUnavailable string `json:"chat_session_canvas_unavailable,omitempty"`
	// ChatSessionPreferences lists the session's active preference records and
	// receives an explicit rejection or a weak signal (#241);
	// ChatSessionPreferenceItem edits or deletes one record. Empty (historical
	// Catalogs) keeps the handlers unregistered.
	ChatSessionPreferences    string `json:"chat_session_preferences,omitempty"`
	ChatSessionPreferenceItem string `json:"chat_session_preference_item,omitempty"`
	ChatSessionChoices        string `json:"chat_session_choices"`
	ChatSessionAgentScope     string `json:"chat_session_agent_scope"`
	// ChatSessionReasoning reads and writes the session thinking level;
	// ChatSessionContext reads the context usage and compaction records;
	// ChatSessionContextCompaction compacts the context now (#322).
	ChatSessionReasoning         string `json:"chat_session_reasoning,omitempty"`
	ChatSessionContext           string `json:"chat_session_context,omitempty"`
	ChatSessionContextCompaction string `json:"chat_session_context_compaction,omitempty"`
	// ChatSessionModel reads and writes the session's chat model (#322).
	ChatSessionModel            string `json:"chat_session_model,omitempty"`
	ChatSessionHarness          string `json:"chat_session_harness"`
	ChatSessionPendingApprovals string `json:"chat_session_pending_approvals"`
	ChatSessionThreeViews       string `json:"chat_session_three_views,omitempty"`
	ChatSessionThreeViewItem    string `json:"chat_session_three_view_item,omitempty"`
	ChatSessionLineage          string `json:"chat_session_lineage"`
	// Project routes (#240). Empty (historical Catalogs) keeps the handlers
	// unregistered. ProjectItem, ProjectAssets, ProjectAssetItem,
	// ProjectStyleGuide, ProjectConventions and ProjectPromote are the
	// per-project sub-routes; ChatSessionProject assigns a session to a
	// project.
	Project            string `json:"project,omitempty"`
	ProjectItem        string `json:"project_item,omitempty"`
	ProjectAssets      string `json:"project_assets,omitempty"`
	ProjectAssetItem   string `json:"project_asset_item,omitempty"`
	ProjectStyleGuide  string `json:"project_style_guide,omitempty"`
	ProjectConventions string `json:"project_conventions,omitempty"`
	ProjectPromote     string `json:"project_promote,omitempty"`
	ChatSessionProject string `json:"chat_session_project,omitempty"`
	// Project asset list routes (#327): ProjectAssetLists lists a project's
	// lists, ProjectAssetList reads and replaces one draft and
	// ProjectAssetListDecision confirms/rejects/replaces it;
	// ChatSessionAssetLists lists the lists a session proposed. Only the path
	// templates live here; the HTTP layer decides the methods. Empty
	// (historical Catalogs) leaves them unregistered.
	ProjectAssetLists        string `json:"project_asset_lists,omitempty"`
	ProjectAssetList         string `json:"project_asset_list,omitempty"`
	ProjectAssetListDecision string `json:"project_asset_list_decision,omitempty"`
	// ProjectAssetListBoard is the read-only acceptance board of one list
	// (#329a). ProjectAssetListItemReview accepts or returns reviewed items of
	// one list (#329b); one call may accept several item ids.
	ProjectAssetListBoard      string `json:"project_asset_list_board,omitempty"`
	ProjectAssetListItemReview string `json:"project_asset_list_item_review,omitempty"`
	// ProjectAssetListArchive is the batch ZIP of a list's accepted items
	// (#329c). Empty leaves the route unregistered.
	ProjectAssetListArchive string `json:"project_asset_list_archive,omitempty"`
	ChatSessionAssetLists   string `json:"chat_session_asset_lists,omitempty"`
	// Project run control routes (#328): presence heartbeats, run control
	// (pause/resume/stop/start) and per-item skip. PR2 declares the path
	// templates only; the handlers arrive with the runner. Empty (historical
	// Catalogs) leaves them unregistered.
	ProjectPresence      string `json:"project_presence,omitempty"`
	ProjectAssetListRun  string `json:"project_asset_list_run,omitempty"`
	ProjectAssetListItem string `json:"project_asset_list_item,omitempty"`
	// ProjectAssetListItemSteps grants one list item's asset a few more 3D
	// steps (#330 step 5C). Empty (historical Catalogs, or no step policy)
	// leaves the route unregistered. ChatSessionSteps grants one asset
	// session's asset (an external MCP asset, #332) the same way, keyed by the
	// session instead of the list item; both methods need a real browser
	// session.
	ProjectAssetListItemSteps  string `json:"project_asset_list_item_steps,omitempty"`
	ChatSessionSteps           string `json:"chat_session_steps,omitempty"`
	ProviderAsset              string `json:"provider_asset"`
	Offerings                  string `json:"offerings"`
	Assets                     string `json:"assets"`
	AssetItem                  string `json:"asset_item"`
	AssetModelPreview          string `json:"asset_model_preview,omitempty"`
	ModelCaptures              string `json:"model_captures,omitempty"`
	ModelCaptureItem           string `json:"model_capture_item,omitempty"`
	SceneObjects               string `json:"scene_objects,omitempty"`
	SceneObjectItem            string `json:"scene_object_item,omitempty"`
	SceneObjectRepresentations string `json:"scene_object_representations,omitempty"`
	SceneObjectApply           string `json:"scene_object_apply,omitempty"`
	SceneSnapshot              string `json:"scene_snapshot,omitempty"`
	RenderManifests            string `json:"render_manifests,omitempty"`
	RenderManifestItem         string `json:"render_manifest_item,omitempty"`
	SkillRuns                  string `json:"skill_runs,omitempty"`
	SkillRunItem               string `json:"skill_run_item,omitempty"`
	SkillRunStep               string `json:"skill_run_step,omitempty"`
	SkillRunReview             string `json:"skill_run_review,omitempty"`
	Tasks                      string `json:"tasks"`
	TaskPrepare                string `json:"task_prepare"`
	TaskGrants                 string `json:"task_grants"`
	TaskGrantDecision          string `json:"task_grant_decision"`
	TaskItem                   string `json:"task_item"`
	TaskRecovery               string `json:"task_recovery,omitempty"`
	TaskRecoveryPrepare        string `json:"task_recovery_prepare,omitempty"`
	// TaskRefetch: GET the owner's upstream refetch eligibility of a failed
	// Task, POST to start (or return) its refetch (#295).
	TaskRefetch             string `json:"task_refetch,omitempty"`
	ProcessingPlans         string `json:"processing_plans,omitempty"`
	ProcessingPlanItem      string `json:"processing_plan_item,omitempty"`
	ProcessingPlanRetry     string `json:"processing_plan_retry,omitempty"`
	ProcessingPlanResume    string `json:"processing_plan_resume,omitempty"`
	ProcessingPlanReconcile string `json:"processing_plan_reconcile,omitempty"`
	ModelFormats            string `json:"model_formats,omitempty"`
	ModelFormatsComplete    string `json:"model_formats_complete,omitempty"`
	ModelArchive            string `json:"model_archive,omitempty"`
	AgentParams             string `json:"agent_params"`
	AgentConsent            string `json:"agent_consent"`
	TaskCancel              string `json:"task_cancel"`
	TaskRetry               string `json:"task_retry"`
	TaskReroll              string `json:"task_reroll,omitempty"`
	TaskEvents              string `json:"task_events"`
	TaskAsset               string `json:"task_asset"`
}

type LegacyHTTPRoutesSchema struct {
	Health                  string `json:"health"`
	Providers               string `json:"providers"`
	Tasks                   string `json:"tasks"`
	Version                 string `json:"version"`
	AssetUpload             string `json:"asset_upload"`
	AssetItem               string `json:"asset_item"`
	PromptEnhance           string `json:"prompt_enhance"`
	AuthLogin               string `json:"auth_login"`
	AuthMock                string `json:"auth_mock"`
	AuthSession             string `json:"auth_session"`
	AuthPassword            string `json:"auth_password"`
	CacheStatus             string `json:"cache_status"`
	GeneratedImage          string `json:"generated_image"`
	ChatSessions            string `json:"chat_sessions"`
	ChatSession             string `json:"chat_session"`
	ChatMessages            string `json:"chat_messages"`
	ChatMessage             string `json:"chat_message"`
	ChatStream              string `json:"chat_stream"`
	ChatTurnCancel          string `json:"chat_turn_cancel"`
	ProviderBalance         string `json:"provider_balance"`
	CanvasProjects          string `json:"canvas_projects"`
	CanvasProject           string `json:"canvas_project"`
	CanvasNodes             string `json:"canvas_nodes"`
	CanvasMerge             string `json:"canvas_merge"`
	TaskStream              string `json:"task_stream"`
	AdminUsers              string `json:"admin_users"`
	AdminUser               string `json:"admin_user"`
	AdminAuditLogs          string `json:"admin_audit_logs"`
	AdminGenerations        string `json:"admin_generations"`
	AdminGeneration         string `json:"admin_generation"`
	AdminGenerationDownload string `json:"admin_generation_download"`
	AdminUsage              string `json:"admin_usage"`
	AdminBalanceSummary     string `json:"admin_balance_summary"`
	AdminUserAssets         string `json:"admin_user_assets"`
	AdminBackfillStatus     string `json:"admin_backfill_status"`
	AdminAccessKeys         string `json:"admin_access_keys"`
	AdminAccessKey          string `json:"admin_access_key"`
	AdminAccessKeysSwitch   string `json:"admin_access_keys_switch"`
	MeshyProxyAsset         string `json:"meshy_proxy_asset"`
	// ChatTurnBackground has the shape of chat_turn_cancel (#137): GET reads
	// whether the session's waiting turn may stop waiting while its Task
	// keeps running, POST does it. Empty disables both.
	ChatTurnBackground string `json:"chat_turn_background,omitempty"`
}

type ProviderBalanceConsumptionEstimate struct {
	Capability string  `json:"capability"`
	Credits    float64 `json:"credits"`
}

type ProviderBalanceAccountSchema struct {
	AccountID            string                               `json:"account_id"`
	Label                string                               `json:"label,omitempty"`
	ConsumptionEstimates []ProviderBalanceConsumptionEstimate `json:"consumption_estimates,omitempty"`
}

type LegacyProviderBalanceSchema struct {
	AccountsField string                         `json:"accounts_field"`
	ProviderField string                         `json:"provider_field"`
	BalanceField  string                         `json:"balance_field"`
	ErrorField    string                         `json:"error_field"`
	Accounts      []ProviderBalanceAccountSchema `json:"accounts"`
}

type CandidateProxySchema struct {
	TaskPrefix      string   `json:"task_prefix"`
	CorePrefix      string   `json:"core_prefix"`
	LegacyRouteKeys []string `json:"legacy_route_keys"`
}

type CacheRuntimeSchema struct {
	MillisecondsPerSecond int               `json:"milliseconds_per_second"`
	BytesPerMegabyte      int64             `json:"bytes_per_megabyte"`
	SizeDecimalPlaces     int               `json:"size_decimal_places"`
	Fields                CacheStatusFields `json:"fields"`
}

type CacheStatusFields struct {
	ActiveDownloads  string `json:"active_downloads"`
	ActiveItems      string `json:"active_items"`
	Filename         string `json:"filename"`
	Elapsed          string `json:"elapsed"`
	TaskID           string `json:"task_id"`
	TaskType         string `json:"task_type"`
	ProviderID       string `json:"provider_id"`
	AssetKind        string `json:"asset_kind"`
	TotalCachedFiles string `json:"total_cached_files"`
	TotalCacheSizeMB string `json:"total_cache_size_mb"`
}

type AssetDeliveryRuntimeSchema struct {
	LegacyGeneratedImage LegacyGeneratedImageRuntimeSchema `json:"legacy_generated_image"`
	TaskAssetAudit       TaskAssetAuditRuntimeSchema       `json:"task_asset_audit"`
	AssetPreview         AssetPreviewRuntimeSchema         `json:"asset_preview"`
	Proxy                AssetProxyRuntimeSchema           `json:"proxy"`
}

// AssetPreviewRuntimeSchema (#290) declares the downscaled copy of an owned picture (a task output or an
// input asset) that small views (chat result cards, the version strip, chips) ask for with
// Query=RequestValue instead of the original. Previews are cached under StorageRoot/CacheSubdirectory,
// keyed by the original's SHA-256; the route authorizes the asset before a preview is read or made.
type AssetPreviewRuntimeSchema struct {
	Query             string   `json:"query"`
	RequestValue      string   `json:"request_value"`
	CacheSubdirectory string   `json:"cache_subdirectory"`
	MaximumDimension  int      `json:"maximum_dimension"`
	MaximumInputBytes int64    `json:"maximum_input_bytes"`
	MaximumPixels     int64    `json:"maximum_pixels"`
	DecodeConcurrency int      `json:"decode_concurrency"`
	SourceMediaTypes  []string `json:"source_media_types"`
	OutputMediaType   string   `json:"output_media_type"`
}

type AssetProxyRuntimeSchema struct {
	API                 AssetProxyAPISchema       `json:"api"`
	Security            AssetProxySecuritySchema  `json:"security"`
	Cache               AssetProxyCacheSchema     `json:"cache"`
	HTTP                AssetProxyHTTPSchema      `json:"http"`
	Thumbnail           AssetProxyThumbnailSchema `json:"thumbnail"`
	Metadata            AssetProxyMetadataSchema  `json:"metadata"`
	Audit               AssetProxyAuditSchema     `json:"audit"`
	Messages            AssetProxyMessageSchema   `json:"messages"`
	MediaTypeExtensions map[string]string         `json:"media_type_extensions"`
	DefaultMediaType    string                    `json:"default_media_type"`
}

type AssetProxyAPISchema struct {
	Query    AssetProxyQuerySchema  `json:"query"`
	Fields   AssetProxyFieldSchema  `json:"fields"`
	Statuses AssetProxyStatusSchema `json:"statuses"`
}

type AssetProxyQuerySchema struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	TaskID   string `json:"task_id"`
	Size     string `json:"size"`
}

type AssetProxyFieldSchema struct {
	Error string `json:"error"`
}

type AssetProxyStatusSchema struct {
	Success    int `json:"success"`
	BadRequest int `json:"bad_request"`
	Forbidden  int `json:"forbidden"`
	NotFound   int `json:"not_found"`
	BadGateway int `json:"bad_gateway"`
}

type AssetProxySecuritySchema struct {
	HostSource     string   `json:"host_source"`
	AllowedSchemes []string `json:"allowed_schemes"`
	AllowedHosts   []string `json:"allowed_hosts,omitempty"`
}

type AssetProxyCacheSchema struct {
	RootSetting     string                        `json:"root_setting"`
	ShardCharacters int                           `json:"shard_characters"`
	MetadataSuffix  string                        `json:"metadata_suffix"`
	MetadataFields  AssetProxyMetadataFieldSchema `json:"metadata_fields"`
	Control         string                        `json:"control"`
	CORSOrigin      string                        `json:"cors_origin"`
	StatusHeader    string                        `json:"status_header"`
	HitValue        string                        `json:"hit_value"`
	MissValue       string                        `json:"miss_value"`
	RefreshedValue  string                        `json:"refreshed_value"`
}

type AssetProxyMetadataFieldSchema struct {
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	Size        string `json:"size"`
	CachedAt    string `json:"cached_at"`
}

type AssetProxyHTTPSchema struct {
	RequestTimeoutMilliseconds int64 `json:"request_timeout_milliseconds"`
	ResponseMaxBytes           int64 `json:"response_max_bytes"`
	MaximumRedirects           int   `json:"maximum_redirects"`
}

type AssetProxyThumbnailSchema struct {
	MaximumInputBytes int64  `json:"maximum_input_bytes"`
	MaximumPixels     int64  `json:"maximum_pixels"`
	DecodeConcurrency int    `json:"decode_concurrency"`
	RootSetting       string `json:"root_setting"`
	RequestValue      string `json:"request_value"`
	MaximumDimension  int    `json:"maximum_dimension"`
	OutputMediaType   string `json:"output_media_type"`
	FilenameSuffix    string `json:"filename_suffix"`
	Header            string `json:"header"`
	HeaderValue       string `json:"header_value"`
}

type AssetProxyMetadataSchema struct {
	SupportedMediaTypes []string `json:"supported_media_types"`
	CopyrightTemplate   string   `json:"copyright_template"`
	Artist              string   `json:"artist"`
	Software            string   `json:"software"`
}

type AssetProxyAuditSchema struct {
	Action                      string                           `json:"action"`
	ResourceType                string                           `json:"resource_type"`
	ResourceIDMaximumCharacters int                              `json:"resource_id_maximum_characters"`
	DetailFields                AssetProxyAuditDetailFieldSchema `json:"detail_fields"`
}

type AssetProxyAuditDetailFieldSchema struct {
	Filename string `json:"filename"`
	Size     string `json:"size"`
}

type AssetProxyMessageSchema struct {
	MissingURL    string `json:"missing_url"`
	InvalidURL    string `json:"invalid_url"`
	ForbiddenHost string `json:"forbidden_host"`
	FetchFailed   string `json:"fetch_failed"`
}

type TaskAssetAuditRuntimeSchema struct {
	DownloadAction string                          `json:"download_action"`
	ResourceType   string                          `json:"resource_type"`
	DetailFields   TaskAssetAuditDetailFieldSchema `json:"detail_fields"`
}

type TaskAssetAuditDetailFieldSchema struct {
	TaskID  string `json:"task_id"`
	AssetID string `json:"asset_id"`
}

type LegacyGeneratedImageRuntimeSchema struct {
	FilenameSeparator   string            `json:"filename_separator"`
	OrdinalBase         int               `json:"ordinal_base"`
	AssetRoles          []string          `json:"asset_roles"`
	ExtensionMediaTypes map[string]string `json:"extension_media_types"`
	DefaultMediaType    string            `json:"default_media_type"`
	CacheControl        string            `json:"cache_control"`
	NotFoundMessageKey  string            `json:"not_found_message_key"`
	AuditAction         string            `json:"audit_action"`
	AuditResourceType   string            `json:"audit_resource_type"`
}

type InputAssetRuntimeSchema struct {
	ModelProfile *ModelInputProfile `json:"model_profile,omitempty"`
	// GeneratedModelProfile bounds local conversions whose source is a model a
	// successful platform Task already stored. Server-only; never an upload
	// profile and never projected.
	GeneratedModelProfile *GeneratedModelProfile `json:"generated_model_profile,omitempty"`
	// ModelImport declares the upload identity of a raw model file made for
	// import (#949): its own asset type, the purpose that selects it, the
	// byte ceiling of that type and the formats it takes.
	ModelImport *ModelImportProfile `json:"model_import,omitempty"`

	// ModelUploadReadTimeoutSeconds is how long the server keeps reading the
	// body of one model upload (#952): the static-model profile's and the
	// import purpose's ceilings are far above upload_max_bytes, and the
	// server-wide read_timeout_seconds would cut a slow transfer of such a
	// file. It extends only those uploads, never pictures; 0 keeps the
	// server-wide value.
	ModelUploadReadTimeoutSeconds int `json:"model_upload_read_timeout_seconds,omitempty"`

	// ModelValidationConcurrency is how many whole-file GLB validations of a
	// large file run at once in one server process, and
	// ModelValidationQueueMinBytes is the size above which a file counts as
	// large (#952). One such validation holds several hundred MiB of heap, so
	// the ones beyond the limit wait for a free slot; nothing is refused, and
	// smaller files never wait. Both are required whenever a model profile or
	// import profile is declared. Server-only; never projected.
	ModelValidationConcurrency   int   `json:"model_validation_concurrency,omitempty"`
	ModelValidationQueueMinBytes int64 `json:"model_validation_queue_min_bytes,omitempty"`

	UploadFieldName          string                `json:"upload_field_name"`
	UploadMaxBytes           int64                 `json:"upload_max_bytes"`
	DefaultMediaType         string                `json:"default_media_type"`
	DefaultAssetType         string                `json:"default_asset_type"`
	StoredContentPolicy      string                `json:"stored_content_policy"`
	JSONFormatParameter      string                `json:"json_format_parameter"`
	JSONFormatValue          string                `json:"json_format_value"`
	BinaryCacheControl       string                `json:"binary_cache_control"`
	LegacyStorageRootSetting string                `json:"legacy_storage_root_setting"`
	AllowedUploadMediaTypes  []string              `json:"allowed_upload_media_types"`
	InlineMediaTypes         []string              `json:"inline_media_types"`
	API                      InputAssetAPISchema   `json:"api"`
	Audit                    InputAssetAuditSchema `json:"audit"`
	TypeRules                []InputAssetTypeRule  `json:"type_rules"`
	// GeneratedReferenceMaxBytes bounds copying an asset a platform Task
	// already generated into an input asset when it is used as a reference
	// (#276). upload_max_bytes is for files people upload and must not refuse
	// this platform's own results; the Offering a reference is submitted to
	// still checks its own limits. Messages and ImageFitting are the refusal
	// texts and the compression policy for input images over those limits.
	// Server-only; never projected.
	GeneratedReferenceMaxBytes int64                    `json:"generated_reference_max_bytes"`
	Messages                   InputAssetMessagesSchema `json:"messages"`
	ImageFitting               ImageFittingSchema       `json:"image_fitting"`
}

// InputAssetMessagesSchema is the text people and the Agent read when an input
// image cannot be sent within an Offering's declared limits (#276). Sizes
// ({size}, {compressed}, {limit}) are rendered with schema.SizeText; {label} is
// the refusing parameter's label. Each says the image, not the model or the
// service, is the cause.
type InputAssetMessagesSchema struct {
	GeneratedReferenceTooLargeTemplate string `json:"generated_reference_too_large_template"`
	ParameterTooLargeTemplate          string `json:"parameter_too_large_template"`
	CompressionInsufficientTemplate    string `json:"compression_insufficient_template"`
	TransparencyKeptTemplate           string `json:"transparency_kept_template"`
	TotalTooLargeTemplate              string `json:"total_too_large_template"`
	TooManyPixelsTemplate              string `json:"too_many_pixels_template"`
	EdgeTooLongTemplate                string `json:"edge_too_long_template"`
	TooSmallTemplate                   string `json:"too_small_template"`
	AspectRatioTemplate                string `json:"aspect_ratio_template"`
	UnreadableImageTemplate            string `json:"unreadable_image_template"`
}

// ImageFittingSchema declares how an input image over an Offering's byte
// limit is compressed before it is sent (#276). Steps run in order and stop at
// the first result within the limit; width and height never change. The
// result is a new input asset recording its source; the original is kept.
type ImageFittingSchema struct {
	// ParameterSemantics names the parameters whose images may be compressed
	// (reference images; never masks, whose pixels are exact).
	ParameterSemantics []string `json:"parameter_semantics"`
	// Steps: "lossless-png" (PNG at best compression) and "lossy" (JPEG for an
	// image without transparency at each of JPEGQualities, highest first).
	Steps         []string `json:"steps"`
	JPEGQualities []int    `json:"jpeg_qualities"`
	// MaxDecodePixels bounds the pixels decoded for compression.
	MaxDecodePixels int64 `json:"max_decode_pixels"`
}

type InputAssetAPISchema struct {
	Fields InputAssetAPIFieldSchema `json:"fields"`
}

type InputAssetAPIFieldSchema struct {
	ID               string `json:"id"`
	AssetID          string `json:"asset_id"`
	AssetType        string `json:"asset_type"`
	StoredSHA256     string `json:"stored_sha256"`
	OriginalFilename string `json:"original_filename"`
	MediaType        string `json:"media_type"`
	FileSize         string `json:"file_size"`
	DataURI          string `json:"data_uri"`
	CreatedAt        string `json:"created_at"`
}

type InputAssetAuditSchema struct {
	UploadAction string                           `json:"upload_action"`
	AccessAction string                           `json:"access_action"`
	ResourceType string                           `json:"resource_type"`
	DetailFields InputAssetAuditDetailFieldSchema `json:"detail_fields"`
}

type InputAssetAuditDetailFieldSchema struct {
	Filename  string `json:"filename"`
	MediaType string `json:"media_type"`
	FileSize  string `json:"file_size"`
}

type InputAssetTypeRule struct {
	AssetType  string   `json:"asset_type"`
	MediaTypes []string `json:"media_types,omitempty"`
	Extensions []string `json:"extensions,omitempty"`
}

// TaskAdmissionRuntimeSchema 声明任务提交准入策略（SEC-08）：按所有者
// 限制进行中（未终态）任务数量，防止付费生成被脚本滥用。
type TaskAdmissionRuntimeSchema struct {
	PerOwnerMaxInflightTasks int `json:"per_owner_max_inflight_tasks"`
}

// TaskDeletionRuntimeSchema 将外部 DELETE 契约拆为可独立演进的策略。
// 用户侧使用 tombstone 保持与物理删除相同的不可见性，同时保留任务事件供审计；
// 上游删除和生成资产回收则由独立策略决定。
type TaskDeletionRuntimeSchema struct {
	LocalRecordPolicy     string `json:"local_record_policy"`
	UpstreamPolicy        string `json:"upstream_policy"`
	UpstreamFailurePolicy string `json:"upstream_failure_policy"`
	GeneratedAssetPolicy  string `json:"generated_asset_policy"`
	AuditEventType        string `json:"audit_event_type"`
}

// TaskEventsRuntimeSchema 声明公开任务事件面的投影白名单（§8.1 SSE·事件
// 行；P3）：只有声明的事件类型可以进入公开事件面（未声明类型整体丢弃），
// 且类型内只有声明的字段可以出现（其余字段一律剥离；私有 Opaque/检查点/
// 去重与内部调度键/上游取证字段/原始定位符/原始错误内部永不声明）。
// 它是"什么事件数据是公开的"的唯一真源，服务端专用，禁止进入公开
// Schema 投影（PublicRuntimeSchema 按构造不含本节）。
type TaskEventsRuntimeSchema struct {
	PublicProjection []PublicEventProjectionSchema `json:"public_projection"`
}

// PublicEventProjectionSchema 是单个事件类型的公开字段白名单条目。
type PublicEventProjectionSchema struct {
	Type   string   `json:"type"`
	Fields []string `json:"fields"`
}

type TaskAuditRuntimeSchema struct {
	CreateAction string `json:"create_action"`
	DeleteAction string `json:"delete_action"`
	// ReadOtherAction 记录持有 tasks.read.any 的管理员按任务 ID 读取非本人任务
	// （详情、事件、旧兼容详情/流、模型格式）。本人任务不写。
	ReadOtherAction string                     `json:"read_other_action"`
	ResourceType    string                     `json:"resource_type"`
	DetailFields    TaskAuditDetailFieldSchema `json:"detail_fields"`
}

type TaskAuditDetailFieldSchema struct {
	Capability string `json:"capability"`
	OfferingID string `json:"offering_id"`
	Replayed   string `json:"replayed"`
	TaskID     string `json:"task_id"`
	OwnerID    string `json:"owner_id"`
}

type FrontendRuntimeSchema struct {
	ImageUpload                          ImageUploadSchema           `json:"image_upload"`
	ModelProcessingCapabilities          []schemacontract.Capability `json:"model_processing_capabilities,omitempty"`
	WebAssetPrefix                       string                      `json:"web_asset_prefix"`
	FaviconPath                          string                      `json:"favicon_path"`
	ClientRoutes                         FrontendClientRoutesSchema  `json:"client_routes"`
	ProviderMetadataCacheTTLMilliseconds int                         `json:"provider_metadata_cache_ttl_milliseconds"`
	TaskHistoryRefreshMilliseconds       int                         `json:"task_history_refresh_milliseconds"`
	TaskHistoryDedupingMilliseconds      int                         `json:"task_history_deduping_milliseconds"`
	TaskHistoryRevalidateOnFocus         bool                        `json:"task_history_revalidate_on_focus"`
	TaskHistoryKeepPreviousData          bool                        `json:"task_history_keep_previous_data"`
	BalanceRefreshMilliseconds           int                         `json:"balance_refresh_milliseconds"`
	CacheStatusRefreshMilliseconds       int                         `json:"cache_status_refresh_milliseconds"`
	DefaultPromptMaxLength               int                         `json:"default_prompt_max_length"`
	DefaultReferenceImageMin             int                         `json:"default_reference_image_min"`
	DefaultReferenceImageMax             int                         `json:"default_reference_image_max"`
	ProductVersionRefreshMilliseconds    int                         `json:"product_version_refresh_milliseconds"`
	TaskSubmissionCooldownSeconds        int                         `json:"task_submission_cooldown_seconds"`
	TaskQueueMaximum                     int                         `json:"task_queue_maximum"`
	BatchDownloadIntervalMilliseconds    int                         `json:"batch_download_interval_milliseconds"`
	TaskIdentifierPreviewCharacters      int                         `json:"task_identifier_preview_characters"`
	CountdownTickMilliseconds            int                         `json:"countdown_tick_milliseconds"`
	TaskPollingIntervalMilliseconds      int                         `json:"task_polling_interval_milliseconds"`
	// TaskReadTimeoutMilliseconds bounds one read of a tracked task's detail;
	// a read that has not answered by then counts as unavailable (#605).
	TaskReadTimeoutMilliseconds     int `json:"task_read_timeout_milliseconds"`
	HarnessRefreshMilliseconds      int `json:"harness_refresh_milliseconds"`
	HarnessSaveDebounceMilliseconds int `json:"harness_save_debounce_milliseconds"`
	// PendingApprovalsRefreshMilliseconds is how often the page re-reads the
	// pending paid steps of the session while a turn or a task is running
	// (#385; it was a constant in the page). It slows down the same way the
	// other repeating reads do (IdlePolling).
	PendingApprovalsRefreshMilliseconds int `json:"pending_approvals_refresh_milliseconds"`
	// IdlePolling is how the repeating reads slow down while nothing changes.
	IdlePolling IdlePollingSchema `json:"idle_polling"`
	// SessionMenuPageSize is how many sessions the top-bar switcher shows per
	// page; a page is requested only when the person turns to it. The debounce
	// delays the search request after typing.
	// The title refresh pair controls how long the page re-reads a session
	// whose automatic title is still pending after a turn completes.
	SessionMenuPageSize                     int     `json:"session_menu_page_size"`
	SessionMenuSearchDebounceMilliseconds   int     `json:"session_menu_search_debounce_milliseconds"`
	SessionTitleRefreshAttempts             int     `json:"session_title_refresh_attempts"`
	SessionTitleRefreshIntervalMilliseconds int     `json:"session_title_refresh_interval_milliseconds"`
	DisplayLocale                           string  `json:"display_locale"`
	TaskAPIPrefix                           string  `json:"task_api_prefix"`
	SpinnerFrameMilliseconds                int     `json:"spinner_frame_milliseconds"`
	PercentageMultiplier                    float64 `json:"percentage_multiplier"`
	PercentageSuffix                        string  `json:"percentage_suffix"`
	// TaskListPageSize is how many tasks the task drawer shows at first and adds with each "show more" (#546).
	TaskListPageSize         int                       `json:"task_list_page_size"`
	AdvancedModelFormFeature string                    `json:"advanced_model_form_feature"`
	AdvancedModelDefaultMode string                    `json:"advanced_model_default_mode"`
	TaskProgress             TaskProgressRuntimeSchema `json:"task_progress"`
	Toaster                  ToasterRuntimeSchema      `json:"toaster"`
	// ChatMessagePageSize is how many messages the chat column reads when it
	// opens a conversation and each time the person asks for earlier ones.
	ChatMessagePageSize int `json:"chat_message_page_size"`
	// SessionReadRetry bounds how the page reads a chat session's chat model
	// and thinking level again after a failed read (#314).
	SessionReadRetry SessionReadRetrySchema `json:"session_read_retry"`
	// RetiredGenerationModels maps a generation model that is no longer
	// offered to the model that replaces it (#329). A workspace whose saved
	// or restored pick is a retired model switches to the successor and says
	// so; frozen tasks keep the model they ran with.
	RetiredGenerationModels []RetiredGenerationModel `json:"retired_generation_models,omitempty"`
}

// IdlePollingSchema is how the page slows its repeating reads (agent parameters,
// consent, SkillRuns, pending approvals, provider balance) while they find
// nothing new and no turn or task of the session is running (#385). After each
// read that found nothing new the wait is multiplied by BackoffFactor, up to
// MaxIntervalMilliseconds, and it returns to the read's own interval on a
// change, when the tab becomes visible again, or while a turn or task runs. A
// hidden tab and an ended login do not poll at all; that is not configurable.
type IdlePollingSchema struct {
	BackoffFactor           float64 `json:"backoff_factor"`
	MaxIntervalMilliseconds int     `json:"max_interval_milliseconds"`
}

// SessionReadRetrySchema is how the browser reads a chat session's chat model
// and thinking level again after a failed read (429, 5xx, network): at most
// MaxRetries more reads, waiting exponentially from InitialDelayMilliseconds up
// to MaxBackoffMilliseconds, never shorter than the server's Retry-After, which
// is itself capped at MaxRetryAfterMilliseconds. Past MaxRetries the page waits
// for the person (a retry button), the window regaining focus or the network
// coming back, so a persistent failure cannot keep requesting.
type SessionReadRetrySchema struct {
	MaxRetries                int `json:"max_retries"`
	InitialDelayMilliseconds  int `json:"initial_delay_milliseconds"`
	MaxBackoffMilliseconds    int `json:"max_backoff_milliseconds"`
	MaxRetryAfterMilliseconds int `json:"max_retry_after_milliseconds"`
}

// RetiredGenerationModel is one retired provider model and its successor.
type RetiredGenerationModel struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
	// ModelName is the retired Offerings' model_name, for the notice.
	ModelName        string `json:"model_name"`
	SuccessorModelID string `json:"successor_model_id"`
	// OfferingIDs names the Offerings the model had, by capability, once they
	// are removed from the Catalog (#1471): a lock, plan pin or request saved
	// under one of these ids still moves to the successor or is refused naming
	// it. A disabled Offering that is kept needs no entry here.
	OfferingIDs map[schemacontract.Capability]schemacontract.OfferingID `json:"offering_ids,omitempty"`
}

type ImageUploadSchema struct {
	MaximumPixels int64                   `json:"maximum_pixels"`
	Conversions   []ImageUploadConversion `json:"conversions"`
}

type ImageUploadConversion struct {
	SourceMediaTypes []string `json:"source_media_types"`
	SourceExtensions []string `json:"source_extensions"`
	TargetMediaType  string   `json:"target_media_type"`
	// OnlyIfNotAccepted 为 true 时，只有入口的 accept 不接受该文件才转换；accept 已接受就原样放行（#1170）。
	OnlyIfNotAccepted bool `json:"only_if_not_accepted"`
}

type FrontendClientRoutesSchema struct {
	Account string `json:"account"`
	// Help is the page of the user guide (#1470). Optional: without it the top bar has no entry.
	Help  string `json:"help,omitempty"`
	Home  string `json:"home"`
	Login string `json:"login"`
}

type TaskProgressRuntimeSchema struct {
	FallbackState         string `json:"fallback_state"`
	InitialState          string `json:"initial_state"`
	NotFoundState         string `json:"not_found_state"`
	MillisecondsPerSecond int    `json:"milliseconds_per_second"`
	SecondsPerMinute      int    `json:"seconds_per_minute"`
	MinutesPerHour        int    `json:"minutes_per_hour"`
	HourDecimalPlaces     int    `json:"hour_decimal_places"`
}

type ToasterRuntimeSchema struct {
	Position   string `json:"position"`
	RichColors bool   `json:"rich_colors"`
	// DurationMilliseconds is how long every notice stays on screen, failure notices included (#651).
	DurationMilliseconds int `json:"duration_milliseconds"`
}

// CapabilityPresentation is the public presentation of one capability. Icon is a lucide kebab-case name for
// its button; it is required for the processing capabilities listed in
// runtime.frontend.model_processing_capabilities, because the stage toolbar draws one button per available one.
type CapabilityPresentation struct {
	// WorkspaceModelSelector defaults to true; false reserves this capability
	// for a dedicated action instead of the generic domain model picker.
	WorkspaceModelSelector *bool                           `json:"workspace_model_selector,omitempty"`
	ID                     schemacontract.Capability       `json:"id"`
	Domain                 schemacontract.CapabilityDomain `json:"domain"`
	Label                  string                          `json:"label"`
	LabelCN                string                          `json:"label_cn"`
	Icon                   string                          `json:"icon,omitempty"`
	Order                  int                             `json:"order"`
	Workflow               *CapabilityWorkflowSchema       `json:"workflow,omitempty"`
	LegacyAPI              *LegacyTaskAPISchema            `json:"legacy_api,omitempty"`
	PromptComposition      *PromptCompositionSchema        `json:"prompt_composition,omitempty"`
	ImageResultGroup       *ImageResultGroupSchema         `json:"image_result_group,omitempty"`
}

// ImageResultGroupSchema gives image assets a stable UI order and human labels.
// AssetRequirement.Group remains a delivery dependency and is not used here.
type ImageResultGroupSchema struct {
	Slots            []ImageResultSlotSchema `json:"slots"`
	SourceSelectable bool                    `json:"source_selectable,omitempty"`
	// PartialMessage declares that a result may deliver only some slots (an
	// edit of selected views) and names the message shown with it. A group
	// without it is complete: a result missing slots is shown as plain images.
	PartialMessage string `json:"partial_message,omitempty"`
}

type ImageResultSlotSchema struct {
	Variant string `json:"variant"`
	Label   string `json:"label"`
}

type CapabilityWorkflowSchema struct {
	InitialInputMode  string `json:"initial_input_mode"`
	InitialPhase      string `json:"initial_phase,omitempty"`
	DefaultAutoRemesh *bool  `json:"default_auto_remesh,omitempty"`
}

type PromptCompositionSchema struct {
	MinimumReferences  int    `json:"minimum_references"`
	TemplateMessageKey string `json:"template_message_key"`
}

type LegacyTaskAPISchema struct {
	Path              string                         `json:"path"`
	ModelParameter    string                         `json:"model_parameter"`
	OutputKind        string                         `json:"output_kind"`
	Fields            []LegacyFieldSchema            `json:"fields,omitempty"`
	AssetAliases      []LegacyAssetAliasSchema       `json:"asset_aliases,omitempty"`
	TaskAliases       []LegacyTaskAliasSchema        `json:"task_aliases,omitempty"`
	Multipart         *LegacyMultipartTaskSchema     `json:"multipart,omitempty"`
	AssetDownload     *LegacyAssetDownloadSchema     `json:"asset_download,omitempty"`
	OutputProjections []LegacyOutputProjectionSchema `json:"output_projections"`
	ResultField       string                         `json:"result_field,omitempty"`
	ResultAssets      []LegacyResultAssetSchema      `json:"result_assets,omitempty"`
	ResultCollections []LegacyResultCollectionSchema `json:"result_collections,omitempty"`
}

// LegacyOutputProjectionSchema 声明平台 Asset 如何还原成旧前端响应字段。
// role 使用 "*" 时选择全部输出 Asset；mode 只描述集合形态，不包含产品内容。
type LegacyOutputProjectionSchema struct {
	Name         string                    `json:"name"`
	Role         string                    `json:"role"`
	Mode         string                    `json:"mode"`
	RecordSource string                    `json:"record_source,omitempty"`
	DefaultKey   string                    `json:"default_key,omitempty"`
	RecordFields []LegacyRecordFieldSchema `json:"record_fields,omitempty"`
}

// LegacyRecordFieldSchema 是 records 输出投影的小型数据映射 DSL。
// Transport 只认识稳定的数据来源，不认识 task_id/status 等产品字段名或字面量。
type LegacyRecordFieldSchema struct {
	Name     string          `json:"name"`
	Semantic string          `json:"semantic"`
	Source   string          `json:"source,omitempty"`
	Literal  json.RawMessage `json:"literal,omitempty"`
}

// LegacyMultipartTaskSchema 把旧接口 multipart 线协议投影到稳定任务输入。
// 字段名、目标参数与所有可见错误文本都由 Product Schema 提供；解析器只实现协议算法。
type LegacyMultipartTaskSchema struct {
	// Empty preserves the legacy capability-wide contract.
	OfferingIDs                []schemacontract.OfferingID `json:"offering_ids,omitempty"`
	FileField                  string                      `json:"file_field"`
	ParamsField                string                      `json:"params_field"`
	TargetParameter            string                      `json:"target_parameter"`
	Cardinality                string                      `json:"cardinality"`
	MissingFileMessageKey      string                      `json:"missing_file_message_key"`
	InvalidCountMessageKey     string                      `json:"invalid_count_message_key,omitempty"`
	InvalidExtensionMessageKey string                      `json:"invalid_extension_message_key"`
	InvalidParamsMessageKey    string                      `json:"invalid_params_message_key"`
}

// LegacyAssetDownloadSchema 描述只有一个不透明 Asset token 的旧版下载路由。
type LegacyAssetDownloadSchema struct {
	Path                  string `json:"path"`
	TokenParameter        string `json:"token_parameter"`
	FilenameTemplate      string `json:"filename_template"`
	MediaType             string `json:"media_type"`
	CacheSubdirectory     string `json:"cache_subdirectory"`
	CacheFilenameTemplate string `json:"cache_filename_template"`
	CacheHeader           string `json:"cache_header,omitempty"`
	CacheValue            string `json:"cache_value,omitempty"`
}

type LegacyFieldSchema struct {
	// Empty preserves the legacy capability-wide contract.
	OfferingIDs     []schemacontract.OfferingID `json:"offering_ids,omitempty"`
	Name            string                      `json:"name"`
	TargetParameter string                      `json:"target_parameter,omitempty"`
	Required        bool                        `json:"required,omitempty"`
	Restore         bool                        `json:"restore,omitempty"`
	Forwarding      string                      `json:"forwarding"`
}

type LegacyAssetAliasSchema struct {
	// Empty preserves the legacy capability-wide contract.
	OfferingIDs         []schemacontract.OfferingID      `json:"offering_ids,omitempty"`
	Name                string                           `json:"name"`
	Semantic            schemacontract.ParameterSemantic `json:"semantic"`
	Cardinality         string                           `json:"cardinality"`
	Restore             bool                             `json:"restore,omitempty"`
	RestoreMinimumItems int                              `json:"restore_minimum_items,omitempty"`
}

type LegacyTaskAliasSchema struct {
	// Empty preserves the legacy capability-wide contract.
	OfferingIDs     []schemacontract.OfferingID `json:"offering_ids,omitempty"`
	Name            string                      `json:"name"`
	TargetParameter string                      `json:"target_parameter"`
	Restore         bool                        `json:"restore,omitempty"`
}

// LegacyResultAssetSchema 描述落盘资产到旧接口结果字段的通用投影。
// Variant 是 Adapter 提供的稳定产物语义；media_types 只用于旧数据或测试
// Adapter 尚无 Variant 时的兼容回退，不承载 Provider 特判。
type LegacyResultAssetSchema struct {
	// Empty preserves the legacy capability-wide contract.
	OfferingIDs []schemacontract.OfferingID `json:"offering_ids,omitempty"`
	Name        string                      `json:"name"`
	Role        string                      `json:"role"`
	Variant     string                      `json:"variant,omitempty"`
	MediaTypes  []string                    `json:"media_types,omitempty"`
	// An explicit Offering alias uses this exact variant and never MIME fallback.
	OfferingVariants map[schemacontract.OfferingID]string `json:"offering_variants,omitempty"`
}

// LegacyResultCollectionSchema 将具有稳定 Variant 前缀的多个资产投影为
// 旧接口中的动态键对象，例如 basic_animations.{idle,walk}。
type LegacyResultCollectionSchema struct {
	// Empty preserves the legacy capability-wide contract.
	OfferingIDs   []schemacontract.OfferingID `json:"offering_ids,omitempty"`
	Name          string                      `json:"name"`
	Role          string                      `json:"role"`
	VariantPrefix string                      `json:"variant_prefix"`
}

type TaskStatePresentation struct {
	InternalState string                        `json:"internal_state"`
	PublicState   string                        `json:"public_state"`
	Label         string                        `json:"label"`
	Color         string                        `json:"color"`
	Terminal      bool                          `json:"terminal"`
	Outcome       string                        `json:"outcome"`
	Progress      TaskStateProgressPresentation `json:"progress"`
}

type TaskStateProgressPresentation struct {
	Mode            string `json:"mode"`
	FixedValue      int    `json:"fixed_value,omitempty"`
	ShowError       bool   `json:"show_error,omitempty"`
	ErrorColor      string `json:"error_color,omitempty"`
	RetryBadgeColor string `json:"retry_badge_color,omitempty"`
	TrackColor      string `json:"track_color,omitempty"`
	CountdownColor  string `json:"countdown_color,omitempty"`
}

type ValueLabel struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type AuthenticationSessionSchema struct {
	LegacyAcceptUntil string `json:"legacy_accept_until"`
}

type AuthenticationSchema struct {
	Session         AuthenticationSessionSchema `json:"session"`
	Cookie          SessionCookieSchema         `json:"cookie"`
	API             AuthenticationAPI           `json:"api"`
	PublicPaths     []string                    `json:"public_paths"`
	SessionRetry    SessionRetrySchema          `json:"session_retry"`
	Permissions     []PermissionSchema          `json:"permissions"`
	Roles           []RoleSchema                `json:"roles"`
	DefaultRole     string                      `json:"default_role"`
	AdminRole       string                      `json:"admin_role"`
	DirectoryErrors string                      `json:"directory_errors"`
	Messages        AuthenticationTexts         `json:"messages"`
	Login           LoginPresentation           `json:"login"`
}

// SessionRetrySchema is how the browser retries a failed session request
// (429, 5xx, network): exponential backoff from InitialDelayMilliseconds up to
// MaxBackoffMilliseconds, never shorter than the server's Retry-After, which is
// itself capped at MaxRetryAfterMilliseconds.
type SessionRetrySchema struct {
	InitialDelayMilliseconds  int `json:"initial_delay_ms"`
	MaxBackoffMilliseconds    int `json:"max_backoff_ms"`
	MaxRetryAfterMilliseconds int `json:"max_retry_after_ms"`
}

type SessionCookieSchema struct {
	Name       string `json:"name"`
	Format     string `json:"format"`
	TTLSeconds int    `json:"ttl_seconds"`
	HTTPOnly   bool   `json:"http_only"`
	SameSite   string `json:"same_site"`
	Path       string `json:"path"`
	SecureMode string `json:"secure_mode"`
}

type AuthenticationAPI struct {
	IDField                    string `json:"id_field"`
	UsernameField              string `json:"username_field"`
	PasswordField              string `json:"password_field"`
	NameField                  string `json:"name_field"`
	EmailField                 string `json:"email_field"`
	ErrorField                 string `json:"error_field"`
	SuccessField               string `json:"success_field"`
	UserField                  string `json:"user_field"`
	IsAdminField               string `json:"is_admin_field"`
	MockIDPrefix               string `json:"mock_id_prefix"`
	PasswordHashAlgorithm      string `json:"password_hash_algorithm"`
	PasswordHashCost           int    `json:"password_hash_cost"`
	SessionSecretMissingPolicy string `json:"session_secret_missing_policy"`
	LoginAuditAction           string `json:"login_audit_action"`
	LogoutAuditAction          string `json:"logout_audit_action"`
	AuditResourceType          string `json:"audit_resource_type"`
	// AuthJSONBodyMaxBytes 界定鉴权端点请求体上限（SEC-05）：鉴权端点
	// 未认证即可达，不得与画布等大体积端点共用全局上限。
	AuthJSONBodyMaxBytes int64 `json:"auth_json_body_max_bytes"`
	// LoginMaxAttemptsPerMinute/LoginLockoutSeconds 界定登录失败限流
	// （SEC-01）：按 IP+用户名 维度的滑动窗口与锁定时长。
	LoginMaxAttemptsPerMinute int `json:"login_max_attempts_per_minute"`
	LoginLockoutSeconds       int `json:"login_lockout_seconds"`
	// 自助改密的请求字段、审计动作与密码下限。
	CurrentPasswordField      string `json:"current_password_field"`
	NewPasswordField          string `json:"new_password_field"`
	PasswordChangeAuditAction string `json:"password_change_audit_action"`
	PasswordMinimumCharacters int    `json:"password_minimum_characters"`
	// Audit actions of the startup administrator bootstrap (#319): creating a
	// missing administrator and an ADMIN_PASSWORD_RESET. Empty skips the
	// audit event; the service log line is written either way.
	BootstrapAdminCreatedAuditAction       string `json:"bootstrap_admin_created_audit_action,omitempty"`
	BootstrapAdminPasswordResetAuditAction string `json:"bootstrap_admin_password_reset_audit_action,omitempty"`
}

type PermissionSchema struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type RoleSchema struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Permissions []string `json:"permissions"`
}

type AuthenticationTexts struct {
	Unauthenticated        string `json:"unauthenticated"`
	Forbidden              string `json:"forbidden"`
	UserDeactivated        string `json:"user_deactivated"`
	MissingCredentials     string `json:"missing_credentials"`
	InvalidCredentials     string `json:"invalid_credentials"`
	PasswordChanged        string `json:"password_changed"`
	InvalidCurrentPassword string `json:"invalid_current_password"`
	WeakPassword           string `json:"weak_password"`
	LoginFailed            string `json:"login_failed"`
	RateLimited            string `json:"rate_limited"`
	NetworkError           string `json:"network_error"`
	InternalError          string `json:"internal_error"`
	MockDisabled           string `json:"mock_disabled"`
	MockUserMissing        string `json:"mock_user_missing"`
	MockUserInvalid        string `json:"mock_user_invalid"`
}

type LoginPresentation struct {
	Title               string `json:"title"`
	Description         string `json:"description"`
	UsernameLabel       string `json:"username_label"`
	UsernamePlaceholder string `json:"username_placeholder"`
	PasswordLabel       string `json:"password_label"`
	PasswordPlaceholder string `json:"password_placeholder"`
	SubmitLabel         string `json:"submit_label"`
	SubmittingLabel     string `json:"submitting_label"`
	ShowPassword        string `json:"show_password"`
	HidePassword        string `json:"hide_password"`
	LoadingLabel        string `json:"loading_label"`
	DefaultRedirect     string `json:"default_redirect"`
	// RedirectQuery names the login page query parameter that carries the
	// same-origin path to open after signing in.
	RedirectQuery string `json:"redirect_query"`
}

type rawOffering struct {
	NativePricing      *schemacontract.NativePricing `json:"native_pricing,omitempty"`
	ID                 schemacontract.OfferingID     `json:"id"`
	Revision           string                        `json:"revision"`
	ProviderID         string                        `json:"provider_id"`
	ProviderName       string                        `json:"provider_name"`
	ProviderShortLabel string                        `json:"provider_short_label"`
	ProviderOrder      *int                          `json:"provider_order,omitempty"`
	ModelID            string                        `json:"model_id"`
	ModelName          string                        `json:"model_name"`
	// ModelFamily names the upstream model this Offering is a shape of (#380);
	// see schema.Offering.ModelFamily.
	ModelFamily                   string                            `json:"model_family,omitempty"`
	Description                   string                            `json:"description,omitempty"`
	Knowledge                     *schemacontract.OfferingKnowledge `json:"knowledge,omitempty"`
	Capability                    schemacontract.Capability         `json:"capability"`
	Domain                        schemacontract.CapabilityDomain   `json:"domain"`
	AdapterKey                    string                            `json:"adapter_key"`
	Enabled                       bool                              `json:"enabled"`
	Features                      []string                          `json:"features"`
	Default                       bool                              `json:"default"`
	Recommended                   bool                              `json:"recommended"`
	DisplayOrder                  *int                              `json:"display_order"`
	CapabilityOrder               *int                              `json:"capability_order"`
	Priority                      int                               `json:"priority"`
	EstimatedCredits              int                               `json:"estimated_credits"`
	CreditsMetered                bool                              `json:"credits_metered"`
	EstimatedCreditsUnitParameter string                            `json:"estimated_credits_unit_parameter,omitempty"`
	ReferenceSelectionPolicy      string                            `json:"reference_selection_policy,omitempty"`
	IdempotentSubmission          bool                              `json:"idempotent_submission"`
	CancellationSupported         bool                              `json:"cancellation_supported"`
	TimeoutSeconds                int                               `json:"timeout_seconds"`
	// JobTimeoutSeconds 声明作业级总时长（attempt 从启动起的上限）；
	// 0 = 继承 timeout_seconds（B17：request/job 超时拆分）。
	JobTimeoutSeconds   int                                    `json:"job_timeout_seconds,omitempty"`
	PollIntervalSeconds int                                    `json:"poll_interval_seconds"`
	Retry               rawRetry                               `json:"retry"`
	MaterializeAttempts int                                    `json:"materialize_attempts"`
	Parameters          []schemacontract.Parameter             `json:"parameters"`
	InputRules          []schemacontract.InputRule             `json:"input_rules"`
	Outputs             []schemacontract.AssetRequirement      `json:"outputs"`
	AssetHosts          []string                               `json:"asset_hosts"`
	ProviderOptions     json.RawMessage                        `json:"provider_options"`
	SourceModelLimit    *schemacontract.SourceModelLimit       `json:"source_model_limit"`
	OutputTriangles     *schemacontract.OutputTriangleEstimate `json:"output_triangles"`
	Cost                *schemacontract.CostDeclaration        `json:"cost"`
	CostPolicy          *schemacontract.CostPolicy             `json:"cost_policy"`
	PostSuccess         *schemacontract.PostSuccessPolicy      `json:"post_success"`
	// UpstreamQueueTimeoutSeconds overrides the connection's
	// status_mapping.queue_timeout_seconds for this Offering (#136).
	UpstreamQueueTimeoutSeconds int `json:"upstream_queue_timeout_seconds,omitempty"`
	// Multiview declares that the Offering takes several views of one object
	// (#752); see schema.Offering.Multiview.
	Multiview *schemacontract.MultiviewDeclaration `json:"multiview,omitempty"`
}

type rawRetry struct {
	MaxAttempts           int                           `json:"max_attempts"`
	InitialBackoffSeconds int                           `json:"initial_backoff_seconds"`
	MaxBackoffSeconds     int                           `json:"max_backoff_seconds"`
	Retryable             []schemacontract.FailureClass `json:"retryable"`
}

// ChatVisionDerivativeSchema declares the vision copy of a picture whose bytes
// exceed vision_inline_max_bytes (#292). The picture is decoded, scaled so its
// long side fits each step in turn, and encoded (PNG while transparency
// matters and it fits, else JPEG over FlattenColor at each quality) until the
// result is within vision_inline_max_bytes. It is used for the LLM's vision
// context only; generation references keep the no-resize fitting of #276.
type ChatVisionDerivativeSchema struct {
	LongSideSteps     []int  `json:"long_side_steps"`
	JPEGQualities     []int  `json:"jpeg_qualities"`
	FlattenColor      string `json:"flatten_color"`
	MaximumInputBytes int64  `json:"maximum_input_bytes"`
	MaximumPixels     int64  `json:"maximum_pixels"`
	DecodeConcurrency int    `json:"decode_concurrency"`
	// CacheMaximumBytes bounds the in-memory cache of made copies, keyed by
	// the source's SHA-256 and the policy, so later turns do not re-encode.
	CacheMaximumBytes int64 `json:"cache_maximum_bytes"`
}

// ChatVisionSchema is the purpose-based visual budget of an Agent turn (#247):
// which pictures of the history reach the model under which role, at which
// detail, with how many places and how many estimated vision tokens, and what
// happens to the pictures that no longer fit.
//
// Roles are declared in priority order: when a bound is reached the pictures
// of later roles are dropped first, and every dropped handle is named in
// overflow_template. The legacy context keys stay hard caps: the effective
// image bound is min(maximum_images, maximum_vision_images); the generated
// role is additionally capped by recent_generated_image_limit and the history
// role by recent_image_limit.
type ChatVisionSchema struct {
	Roles         []ChatVisionRoleSchema `json:"roles"`
	MaximumImages int                    `json:"maximum_images"`
	MaximumTokens int                    `json:"maximum_tokens"`
	MaximumBytes  int64                  `json:"maximum_bytes"`
	// OverflowTemplate says which pictures were dropped ({handles}, the
	// dropped handles or index labels, space separated).
	OverflowTemplate string `json:"overflow_template,omitempty"`
	// VisionOffNote is added when no picture is sent at all because the Agent
	// or the turn's model does not read images.
	VisionOffNote string `json:"vision_off_note,omitempty"`
	// StyleAnchorIntro and StyleAnchorLabelTemplate frame the session style
	// lock's reference pictures ({index} is their 1-based position).
	// StyleAnchorDroppedTemplate names one of them when the budget refuses it
	// ({index}); UnnamedPictureLabel names a tool picture that carries no
	// handle, so no model-visible word is hardcoded in the code.
	StyleAnchorIntro           string `json:"style_anchor_intro,omitempty"`
	StyleAnchorLabelTemplate   string `json:"style_anchor_label_template,omitempty"`
	StyleAnchorDroppedTemplate string `json:"style_anchor_dropped_template,omitempty"`
	UnnamedPictureLabel        string `json:"unnamed_picture_label,omitempty"`
	// SelectionIntro and SelectionLabelTemplate frame the pictures of the
	// current selection that have no picture slot (#679): a board raster or
	// another newly selected picture the message itself does not carry
	// ({handle} is its handle). Both are required with a selection role.
	SelectionIntro         string `json:"selection_intro,omitempty"`
	SelectionLabelTemplate string `json:"selection_label_template,omitempty"`
	// ContactSheet folds pictures of one tool result over their quota into one
	// labelled sheet with every handle.
	ContactSheet ChatVisionContactSheetSchema `json:"contact_sheet"`
	// Crop is the inspect_image region/show_picture policy.
	Crop ChatVisionCropSchema `json:"crop"`
	// ModelProfiles narrow the budget or turn vision off for a model family,
	// matched case-insensitively by prefix; the first match wins.
	ModelProfiles []ChatVisionModelProfileSchema `json:"model_profiles,omitempty"`
	// InvalidPicture is the policy for a picture the upstream cannot read
	// (#522): the smallest picture worth sending and what a session remembers
	// of the pictures it refused. The zero value keeps the pictures as they are.
	InvalidPicture ChatVisionInvalidPictureSchema `json:"invalid_picture"`
}

// ChatVisionInvalidPictureSchema declares which pictures never reach the model
// and how a refused one is remembered (#522). Every bound is a Product Schema
// value: the code only compares.
type ChatVisionInvalidPictureSchema struct {
	// MinimumEdgePixels is the shortest edge of a picture that is sent; a
	// picture with a shorter edge is skipped before the request (an upstream
	// answers a one-pixel strip with a 400 that blocks every later round). 0
	// turns the check off.
	MinimumEdgePixels int `json:"minimum_edge_pixels"`
	// MaximumAspectRatio is the longest side divided by the shortest that is
	// sent; a longer strip is skipped. 0 turns the check off.
	MaximumAspectRatio int `json:"maximum_aspect_ratio"`
	// MaximumExcluded bounds the pictures one session remembers as refused;
	// the oldest are forgotten first. A refusal can only be remembered when
	// this is positive.
	MaximumExcluded int `json:"maximum_excluded"`
	// SkippedTemplate ({handles}, space separated) tells the Agent which
	// pictures of the session were skipped because the upstream refuses them,
	// so it can say so instead of describing a picture it cannot see.
	SkippedTemplate string `json:"skipped_template,omitempty"`
}

// Vision role sources. A picture belongs to exactly one source: the artboard
// snapshot, the current user's references, the style lock, a render of the
// model-review tools, another generated picture, or an older user picture.
// Selection is a picture of the current selection that no message carries as
// a picture slot and that is not the artboard snapshot (#679).
const (
	ChatVisionSourceCanvas    = "canvas"
	ChatVisionSourceTurn      = "turn"
	ChatVisionSourceSelection = "selection"
	ChatVisionSourceStyle     = "style"
	ChatVisionSourceRender    = "render"
	ChatVisionSourceGenerated = "generated"
	ChatVisionSourceHistory   = "history"
)

type ChatVisionRoleSchema struct {
	ID            string   `json:"id"`
	Sources       []string `json:"sources"`
	MaximumImages int      `json:"maximum_images"`
	Detail        string   `json:"detail"`
	// TokenCost is the declared estimate of one picture at Detail (#247).
	TokenCost int `json:"token_cost"`
}

type ChatVisionContactSheetSchema struct {
	Enabled       bool   `json:"enabled"`
	MaximumTiles  int    `json:"maximum_tiles"`
	Columns       int    `json:"columns"`
	TilePixels    int    `json:"tile_pixels"`
	LabelHeight   int    `json:"label_height"`
	JPEGQualities []int  `json:"jpeg_qualities"`
	MaximumBytes  int64  `json:"maximum_bytes"`
	Detail        string `json:"detail"`
	TokenCost     int    `json:"token_cost"`
	Intro         string `json:"intro,omitempty"`
	// LabelTemplate labels one tile; {handle} and {index} are filled.
	LabelTemplate string `json:"label_template,omitempty"`
}

type ChatVisionCropSchema struct {
	Enabled             bool   `json:"enabled"`
	Detail              string `json:"detail"`
	TokenCost           int    `json:"token_cost"`
	RegionArgument      string `json:"region_argument"`
	ShowPictureArgument string `json:"show_picture_argument"`
	MinimumSidePixels   int    `json:"minimum_side_pixels"`
	MaximumPixels       int    `json:"maximum_pixels"`
	TooLargeTemplate    string `json:"too_large_template,omitempty"`
	// PictureLabelTemplate labels the shown crop ({handle} {region} {width}
	// {height}); OriginalPictureLabelTemplate labels the whole picture
	// show_picture attaches beside it ({handle} {width} {height}), so the
	// original is never described as a crop or with the crop's size.
	PictureLabelTemplate         string `json:"picture_label_template,omitempty"`
	OriginalPictureLabelTemplate string `json:"original_picture_label_template,omitempty"`
}

type ChatVisionModelProfileSchema struct {
	ModelPrefixes []string `json:"model_prefixes"`
	// SupportsVision nil follows the Agent's vision switch.
	SupportsVision *bool `json:"supports_vision,omitempty"`
	// MaximumImages and MaximumTokens narrow the context budget when positive.
	MaximumImages int `json:"maximum_images,omitempty"`
	MaximumTokens int `json:"maximum_tokens,omitempty"`
}
