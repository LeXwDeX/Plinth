package catalog

import (
	"encoding/json"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// The tools of the external MCP service the code implements (#332). The Schema
// decides which of them are served and how they are described; a tool the code
// does not implement cannot be declared. The names are the fixed vocabulary of
// the code that dispatches them; MCPPublicToolNames lists them in order.
const (
	MCPToolListServices  = "list_services"
	MCPToolGetStatus     = "get_status"
	MCPToolGetTask       = "get_task"
	MCPToolListTasks     = "list_tasks"
	MCPToolGetTaskAssets = "get_task_assets"
	// MCPToolInspectModel reads one saved model the way the platform's
	// inspect_model tool does; it writes no self-check evidence.
	MCPToolInspectModel = "inspect_model"
	// MCPToolInspectImage reads one picture the way the platform's
	// inspect_image tool does; it writes no self-check evidence and takes no
	// round.
	MCPToolInspectImage = "inspect_image"
	// The tools that start work (scope generate). upload_image only stores a
	// picture; the others create a Task through the generation kernel.
	MCPToolUploadImage      = "upload_image"
	MCPToolGenerateImage    = "generate_image"
	MCPToolRemoveBackground = "remove_background"
	MCPToolCreateModel      = "create_model"
	MCPToolProcessModel     = "process_model"
	// MCPToolCallService runs any service with the input the caller wrote
	// (#1496).
	MCPToolCallService = "call_service"
)

// MCPPublicToolNames is the tools the code implements, in declaration order.
func MCPPublicToolNames() []string {
	return []string{
		MCPToolListServices, MCPToolGetStatus, MCPToolGetTask, MCPToolListTasks, MCPToolGetTaskAssets,
		MCPToolInspectModel,
		MCPToolInspectImage,
		MCPToolUploadImage, MCPToolGenerateImage, MCPToolRemoveBackground, MCPToolCreateModel, MCPToolProcessModel,
		MCPToolCallService,
	}
}

// The property names of the status block the code writes. The Schema declares
// the block as a JSON Schema, and validation requires these names in it, so
// the declared contract and the emitted block cannot drift apart.
const (
	MCPStatusStepMode       = "step_mode"
	MCPStatusStepModeLabel  = "step_mode_label"
	MCPStatusStepCap        = "step_cap"
	MCPStatusAsset          = "asset"
	MCPStatusTotalUsedSteps = "total_used_steps"
	MCPStatusBalances       = "balances"
	MCPStatusStepCosts      = "step_costs"
	MCPStatusFailure        = "failure"
	// MCPStatusInspection is the platform's last 3D self-check of a succeeded
	// task; null when the platform recorded none (2D and MCP-only tasks).
	MCPStatusInspection = "inspection"
)

// The Tasks extension (#332 stage 2) the discover capabilities advertise.
// The extension identifier and its methods are the fixed vocabulary of the
// code; a Catalog only enables the extension and lists the methods it serves.
const (
	MCPTasksExtension   = "io.modelcontextprotocol/tasks"
	MCPTaskMethodGet    = "tasks/get"
	MCPTaskMethodCancel = "tasks/cancel"
)

// MCPTaskMethods is the extension's methods, in the order they are declared.
func MCPTaskMethods() []string {
	return []string{MCPTaskMethodGet, MCPTaskMethodCancel}
}

// MCPPublicTasks is application.mcp_public.tasks (#332 stage 2): whether
// server/discover advertises the Tasks extension and which of its methods the
// endpoint serves. Without the extension a generation tool answers with its
// ordinary result and the extension methods are method-not-found; a client
// that declared the extension receives a CreateTaskResult from a generation
// tool and polls it with tasks/get.
type MCPPublicTasks struct {
	Enabled bool `json:"enabled"`
	// Methods are the extension methods served; the fixed vocabulary is
	// tasks/get and tasks/cancel.
	Methods []string `json:"methods"`
	// ResultTTLSeconds is the ttlMs the answers carry: how long the client may
	// keep polling a Task ID. The Task itself follows the platform's retention.
	ResultTTLSeconds int `json:"result_ttl_seconds"`
}

// MCPPublicSchema is application.mcp_public (#332): the external MCP service.
// It is served by its own listener of the process, never by the main web
// server, and only on an address the runtime configuration names. Its
// identity is a personal access key (application.access_keys) and nothing
// else; the 3D steps follow application.step_policy.
//
// The section is optional so older Catalog documents stay valid. Without it,
// or with enabled false, no listener starts. The whole section is server-side:
// nothing of it reaches the browser's public Schema.
type MCPPublicSchema struct {
	// Enabled turns the service on. The listener also needs an address in the
	// runtime configuration (mcp_public_listen_addr).
	Enabled bool `json:"enabled"`
	// Path is the JSON-RPC endpoint (POST). DownloadPath is the asset
	// download route of the same listener (GET), with {taskID} and {assetID}.
	Path         string `json:"path"`
	DownloadPath string `json:"download_path"`
	// SignedDownloadPath is the short-lived signed download route of the same
	// listener (GET), with exactly one {token} parameter. It is a sub-path of
	// Path and differs from DownloadPath. SignedDownloadTTLSeconds is how long
	// a signed link stays valid; SignedDownloadMaxTTLSeconds is the largest
	// value a Schema may declare.
	SignedDownloadPath          string `json:"signed_download_path"`
	SignedDownloadTTLSeconds    int    `json:"signed_download_ttl_seconds"`
	SignedDownloadMaxTTLSeconds int    `json:"signed_download_max_ttl_seconds"`
	// ProtocolVersion is the MCP wire revision the endpoint speaks.
	ProtocolVersion string `json:"protocol_version"`
	// ServerName is the name server/discover reports; Instructions is the
	// usage note it carries (the status block, the step modes).
	ServerName   string `json:"server_name"`
	Instructions string `json:"instructions"`
	// MaxRequestBytes bounds a request body, MaxResponseBytes a JSON
	// response. The timeouts are those of the listener's http.Server.
	MaxRequestBytes          int64 `json:"max_request_bytes"`
	MaxResponseBytes         int64 `json:"max_response_bytes"`
	ReadHeaderTimeoutSeconds int   `json:"read_header_timeout_seconds"`
	ReadTimeoutSeconds       int   `json:"read_timeout_seconds"`
	WriteTimeoutSeconds      int   `json:"write_timeout_seconds"`
	IdleTimeoutSeconds       int   `json:"idle_timeout_seconds"`
	// PollIntervalSeconds is the polling interval a task result suggests
	// while the task is not finished.
	PollIntervalSeconds int `json:"poll_interval_seconds"`
	// Tasks is the Tasks extension (#332 stage 2) the service advertises.
	Tasks MCPPublicTasks `json:"tasks"`
	// ListPageSize and ListMaxPageSize are the default and largest page of
	// list_tasks.
	ListPageSize    int `json:"list_page_size"`
	ListMaxPageSize int `json:"list_max_page_size"`
	// InspectImage bounds the picture inspect_image decodes (#332 step 7b).
	// MaxPixels is the pixel cap of one MCP inspection; it must stay within
	// chat.image_review.limits.max_pixels, which remains the hard cap.
	InspectImage MCPPublicInspectImage `json:"inspect_image"`
	// ServiceGroups groups the capabilities list_services shows. A capability
	// outside every group is not offered through the service.
	ServiceGroups []MCPPublicServiceGroup `json:"service_groups"`
	StatusBlock   MCPPublicStatusBlock    `json:"status_block"`
	// Assets names the assets the generation tools work on, Generation the rules
	// of starting a Task through them, Upload the picture upload and Audit how
	// those calls are told apart in the product audit.
	Assets     MCPPublicAssets     `json:"assets"`
	Generation MCPPublicGeneration `json:"generation"`
	Upload     MCPPublicUpload     `json:"upload"`
	Audit      MCPPublicAudit      `json:"audit"`
	Tools      []MCPPublicTool     `json:"tools"`
	Messages   MCPPublicMessages   `json:"messages"`
}

// MCPPublicAssets is how a caller's asset name becomes a chat session (#332):
// a name maps, per person, to one session that is made the first time the name
// is used and marked as coming from MCP.
type MCPPublicAssets struct {
	// NameMaxLength is the longest asset name, in characters, once whitespace
	// is folded.
	NameMaxLength int `json:"name_max_length"`
	// TitleTemplate is the session's title ({name} is the asset name);
	// DefaultTitle the title of the person's default asset, the one a call that
	// names no asset works on.
	TitleTemplate string `json:"title_template"`
	DefaultTitle  string `json:"default_title"`
}

// MCPPublicGeneration is what the tools that start a Task share.
type MCPPublicGeneration struct {
	// IdempotencyKeyPrefix is put before the caller's idempotency_key to make
	// the key of the Task and of its grant, so a caller's key can never meet the
	// key another entry (the browser, the Agent) made: the person's keys are one
	// namespace.
	IdempotencyKeyPrefix string `json:"idempotency_key_prefix"`
	// SourceVariantPreference orders the saved model files of a source Task
	// when a processing service takes a file and the caller named none, the
	// main model first (as the Agent's processing tools do).
	SourceVariantPreference []string `json:"source_variant_preference"`
}

// MCPPublicUpload bounds upload_image. The picture goes through the same
// ingestion as a browser upload; this is the cap of the base64 route.
type MCPPublicUpload struct {
	// MaxBytes bounds the decoded picture. The base64 text of it, and the rest
	// of the request, must fit max_request_bytes.
	MaxBytes int64 `json:"max_bytes"`
	// MediaTypes are the picture types the tool accepts. The type is read from
	// the bytes, never taken from the caller.
	MediaTypes        []string `json:"media_types"`
	FilenameMaxLength int      `json:"filename_max_length"`
}

// MCPPublicInspectImage is the bound of inspect_image (#332 step 7b): one
// picture may be decoded up to MaxPixels in total; anything larger is refused
// with image_too_large instead of spending the listener's memory on it.
type MCPPublicInspectImage struct {
	MaxPixels int64 `json:"max_pixels"`
}

// MCPPublicAudit names how a Task or a picture the external service made is
// marked in the product audit: the same actions the browser writes, with the
// entry and the access key in the detail.
type MCPPublicAudit struct {
	EntryField     string `json:"entry_field"`
	EntryValue     string `json:"entry_value"`
	AccessKeyField string `json:"access_key_field"`
}

// MCPPublicServiceGroup is one group of list_services.
type MCPPublicServiceGroup struct {
	ID           string                      `json:"id"`
	Label        string                      `json:"label"`
	Capabilities []schemacontract.Capability `json:"capabilities"`
}

// MCPPublicTool declares one tool. InputSchema describes the arguments (closed
// objects only); OutputSchema describes the tool's own result. The status
// block is added to the served output schema under StatusBlock.Key, unless the
// tool leaves it out.
type MCPPublicTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Scope is the access key scope the tool needs (read or generate).
	Scope string `json:"scope"`
	// Capabilities are the capabilities a tool that starts a Task may start,
	// among them the ones whose earlier failed attempts of a session count when
	// the step is checked for a repeated charge. Empty for a tool that starts
	// none.
	Capabilities []schemacontract.Capability `json:"capabilities,omitempty"`
	InputSchema  json.RawMessage             `json:"input_schema"`
	OutputSchema json.RawMessage             `json:"output_schema"`
	// OmitStatusBlock answers without the status block and its summary line
	// (#1496). Only call_service may declare it.
	OmitStatusBlock bool `json:"omit_status_block,omitempty"`
}

// MCPPublicStatusBlock declares the facts every tool response carries so the
// calling Agent can manage its own 3D steps: the step mode, the steps used by
// the asset and by the person through the service, the balances of the 3D
// providers, the approximate cost of a step and, for a failed task, why it
// failed and what to do. Reading it never counts a step and never charges.
type MCPPublicStatusBlock struct {
	// Key is the one fixed key of structuredContent that holds the block.
	Key string `json:"key"`
	// Schema is the block as a JSON Schema; its properties are the names the
	// code writes (the MCPStatus constants).
	Schema json.RawMessage `json:"schema"`
	// BalanceAccounts are the provider accounts (runtime.provider_accounts)
	// whose balance the block reads (the 3D providers), in display order. One
	// the deployment does not declare is left out of the block.
	BalanceAccounts []string `json:"balance_accounts"`
	// MaxAssets bounds the assets get_status lists.
	MaxAssets int `json:"max_assets"`
	// CostTaskWindow is how many of an asset's latest tasks name the services
	// whose per-step cost the block shows.
	CostTaskWindow int `json:"cost_task_window"`
	// Summary is the one short line appended to the text content.
	Summary MCPPublicStatusSummary `json:"summary"`
}

// MCPPublicStatusSummary is the copy of the status line. Template carries
// {mode}, {asset_steps}, {total_steps} and {balances}; TemplateNoAsset is the
// same without the asset. BalanceItem carries {label}, {amount} and
// {unit_label}; BalanceUnknown carries {label}. Unknown is the word for a
// number that could not be read.
type MCPPublicStatusSummary struct {
	Template        string `json:"template"`
	TemplateNoAsset string `json:"template_no_asset"`
	BalanceItem     string `json:"balance_item"`
	BalanceUnknown  string `json:"balance_unknown"`
	Unknown         string `json:"unknown"`
	Separator       string `json:"separator"`
}

// MCPPublicMessages is the copy of the service's answers.
type MCPPublicMessages struct {
	Unauthenticated string `json:"unauthenticated"`
	// AccessKeysDisabled answers every request of the listener while an
	// administrator has turned access keys off: no key is looked up and no
	// signed download is served.
	AccessKeysDisabled string `json:"access_keys_disabled"`
	// InsufficientScope carries {scope}; InvalidArguments carries {detail}.
	InsufficientScope string `json:"insufficient_scope"`
	InvalidArguments  string `json:"invalid_arguments"`
	TaskNotFound      string `json:"task_not_found"`
	AssetNotFound     string `json:"asset_not_found"`
	NotFound          string `json:"not_found"`
	MethodNotAllowed  string `json:"method_not_allowed"`
	RequestTooLarge   string `json:"request_too_large"`
	Internal          string `json:"internal"`
	// The refusals of the listener's limits (access_keys.rate_limit), both
	// 429 with Retry-After. RateLimited answers a key that made too many
	// requests; AuthThrottled a client address that failed to authenticate too
	// often. Both carry {seconds}, the wait.
	RateLimited   string `json:"rate_limited"`
	AuthThrottled string `json:"auth_throttled"`

	// The answers of the tools that start work. NeedsPerson carries {task_id};
	// ServiceUnavailable and ServiceMismatch {service}; TooManyInFlight
	// {seconds}; AssetNameInvalid {max}; UploadTooLarge
	// {max}; UploadTypeNotAllowed {types}. A step that hit the asset's 3D step
	// cap is worded by step_policy.messages.cap_reached.
	NeedsPerson string `json:"needs_person"`
	// NeedsPersonUnconfirmed is NeedsPerson for an earlier Task that only may
	// have been charged (#1321); it carries {task_id} too. Optional: NeedsPerson
	// stands in.
	NeedsPersonUnconfirmed string `json:"needs_person_unconfirmed,omitempty"`
	ServiceUnavailable     string `json:"service_unavailable"`
	ServiceMismatch        string `json:"service_mismatch"`
	NoService              string `json:"no_service"`
	InputRefused           string `json:"input_refused"`
	SourceNotFound         string `json:"source_not_found"`
	SourceNotReady         string `json:"source_not_ready"`
	SourceIncompatible     string `json:"source_incompatible"`
	ImageNotFound          string `json:"image_not_found"`
	AssetNameInvalid       string `json:"asset_name_invalid"`
	AssetProjectMismatch   string `json:"asset_project_mismatch"`
	ProjectNotFound        string `json:"project_not_found"`
	IdempotencyConflict    string `json:"idempotency_conflict"`
	InProgress             string `json:"in_progress"`
	TooManyInFlight        string `json:"too_many_in_flight"`
	UploadTooLarge         string `json:"upload_too_large"`
	UploadInvalid          string `json:"upload_invalid"`
	UploadTypeNotAllowed   string `json:"upload_type_not_allowed"`
	// SourcePartRequired ({parts}) refuses a paid step on a split model whose call
	// names none of its files (#1476). Optional: without it the first part's file is
	// taken. SourceFirstPartNote ({part}, {parts}) is process_model's source_note: a
	// free step took that part's file. Optional: without it the answer has no source_note.
	SourcePartRequired  string `json:"source_part_required,omitempty"`
	SourceFirstPartNote string `json:"source_first_part_note,omitempty"`
	// The mask of an image-to-image call (#332). MaskInvalid carries {max};
	// MaskSizeMismatch carries the four pixel sizes; MaskFormatMismatch
	// carries {mask_format} and {image_format}, the formats the bytes of the
	// mask and of the first picture are (#582); MaskNotSupported words a
	// service without a mask parameter and a mask given without a picture.
	MaskInvalid        string `json:"mask_invalid"`
	MaskSizeMismatch   string `json:"mask_size_mismatch"`
	MaskFormatMismatch string `json:"mask_format_mismatch"`
	MaskNotSupported   string `json:"mask_not_supported"`
	// MaskedSizeNote is generate_image's size_note: the output size does not fit
	// the first picture, so a masked result is not composed back onto it
	// (#1328). It carries {size}, {image_width} and {image_height}. Optional:
	// without it size_note stays null.
	MaskedSizeNote string `json:"masked_size_note,omitempty"`
	// SignedDownloadUnavailable answers a signed:true tool result when the
	// server has no signing key configured.
	SignedDownloadUnavailable string `json:"signed_download_unavailable"`
	// ModelUnavailable answers inspect_model when the server has no model
	// inspector assembled. The other refusals of the inspection are worded by
	// the platform's own inspect_model texts (chat.model_review).
	ModelUnavailable string `json:"model_unavailable"`
	// The answers of inspect_image (#332 step 7b). ImageTooLarge carries
	// {bytes} and {pixels}; ImageBusy carries {seconds}. AssetNotImage words a
	// Task output that exists but is not a saved picture.
	ImageNotReady    string `json:"image_not_ready"`
	ImageUnreadable  string `json:"image_unreadable"`
	ImageTooLarge    string `json:"image_too_large"`
	ImageUnavailable string `json:"image_unavailable"`
	ImageBusy        string `json:"image_busy"`
	AssetNotImage    string `json:"asset_not_image"`
	// TaskTerminal answers tasks/cancel for a Task that already reached a
	// terminal status; carries {state}. It is required when tasks is enabled.
	TaskTerminal string `json:"task_terminal"`
	// InvalidDetails are the {detail} texts of invalid_arguments (#517). The
	// server prefixes each with the JSON path it names, such as "$.images: ";
	// ToolNotOffering carries {capability}, PurposeUnknown {purposes}.
	InvalidDetails MCPPublicInvalidDetails `json:"invalid_details"`
	// The texts of call_service (#1496), required only with the tool.
	// ServiceNotFound carries {service}; CallerSetReason is frozen as the reason
	// of an advised parameter the caller wrote.
	ServiceNotFound string `json:"service_not_found,omitempty"`
	CallerSetReason string `json:"caller_set_reason,omitempty"`
	// ServicesHint says in a summary of list_services how to get the details
	// (#1496). It and ServiceNotFound are required when the tool declares the
	// service argument; without the argument the listing is never a summary.
	ServicesHint string `json:"services_hint,omitempty"`
}

// MCPPublicInvalidDetails words why an argument of a tool call was refused.
type MCPPublicInvalidDetails struct {
	PromptOrImages            string `json:"prompt_or_images"`
	ToolNotOffering           string `json:"tool_not_offering"`
	ReasonText                string `json:"reason_text"`
	ReasonRequired            string `json:"reason_required"`
	ReasonNotTaken            string `json:"reason_not_taken"`
	ParameterNotSettable      string `json:"parameter_not_settable"`
	PromptInParameters        string `json:"prompt_in_parameters"`
	ParametersNotEncodable    string `json:"parameters_not_encodable"`
	PromptNotTaken            string `json:"prompt_not_taken"`
	ImagesNotTaken            string `json:"images_not_taken"`
	ImagesExactlyOne          string `json:"images_exactly_one"`
	MaskNotDeclared           string `json:"mask_not_declared"`
	MaskWithoutImage          string `json:"mask_without_image"`
	NotACursor                string `json:"not_a_cursor"`
	CapabilityNotServed       string `json:"capability_not_served"`
	PurposeUnknown            string `json:"purpose_unknown"`
	ImageOrTaskID             string `json:"image_or_task_id"`
	ImageOrTaskIDMissing      string `json:"image_or_task_id_missing"`
	AssetIDNeedsTaskID        string `json:"asset_id_needs_task_id"`
	PurposeWithInputChecklist string `json:"purpose_with_input_checklist"`
	// Why call_service refuses a member of input (#1496), required only with the
	// tool. InputFixed and InputOverridden carry {value}, InputSourceParts {parts}.
	InputUnknown            string `json:"input_unknown,omitempty"`
	InputFixed              string `json:"input_fixed,omitempty"`
	InputClosed             string `json:"input_closed,omitempty"`
	InputConsent            string `json:"input_consent,omitempty"`
	InputOverridden         string `json:"input_overridden,omitempty"`
	InputNotApplied         string `json:"input_not_applied,omitempty"`
	InputSourceMissing      string `json:"input_source_missing,omitempty"`
	InputSourceIncompatible string `json:"input_source_incompatible,omitempty"`
	InputSourceParts        string `json:"input_source_parts,omitempty"`
}

// ToolOutputSchema is the output schema a tool is served with: its own result
// schema with the status block under the Schema's key, required, or its own
// schema alone when the tool leaves the block out. A caller gets
// an error when the tool is not declared or a stored schema is not an object.
func (m MCPPublicSchema) ToolOutputSchema(name string) (json.RawMessage, bool, error) {
	for _, tool := range m.Tools {
		if tool.Name != name {
			continue
		}
		if tool.OmitStatusBlock {
			return tool.OutputSchema, true, nil
		}
		var output map[string]any
		if err := json.Unmarshal(tool.OutputSchema, &output); err != nil {
			return nil, true, err
		}
		var block any
		if err := json.Unmarshal(m.StatusBlock.Schema, &block); err != nil {
			return nil, true, err
		}
		properties, _ := output["properties"].(map[string]any)
		if properties == nil {
			properties = map[string]any{}
		}
		properties[m.StatusBlock.Key] = block
		output["properties"] = properties
		required, _ := output["required"].([]any)
		output["required"] = append(required, m.StatusBlock.Key)
		encoded, err := json.Marshal(output)
		return encoded, true, err
	}
	return nil, false, nil
}
