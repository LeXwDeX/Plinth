package catalog_test

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

func TestChatReferenceValidationMessagesAreRequired(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		old  string
		new  string
	}{
		{"missing array message", `"invalid_reference_indices": "参考图序号必须是数组"`, `"invalid_reference_indices": ""`},
		{"missing index placeholder", `"reference_index_out_of_range_template": "参考图序号 {index} 无效；当前共有 {count} 张图片"`, `"reference_index_out_of_range_template": "当前共有 {count} 张图片"`},
		{"missing count placeholder", `"reference_index_out_of_range_template": "参考图序号 {index} 无效；当前共有 {count} 张图片"`, `"reference_index_out_of_range_template": "参考图序号 {index} 无效"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed := bytes.Replace(source, []byte(test.old), []byte(test.new), 1)
			if bytes.Equal(changed, source) {
				t.Fatalf("missing fixture field %q", test.old)
			}
			if _, err := catalog.Load(bytes.NewReader(changed)); err == nil {
				t.Fatal("invalid chat reference message was accepted")
			}
		})
	}
}

func TestDefaultProductSchemaOwnsChatRuntimeWireAndPresentation(t *testing.T) {
	t.Parallel()
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chat := taskCatalog.Application().Chat

	if chat.Defaults.Title == "" ||
		chat.State.PendingContent == "" ||
		chat.Agent.AdapterKey == "" ||
		chat.Agent.ModelSetting == "" {
		t.Fatalf("incomplete chat schema: %#v", chat)
	}
	if chat.API.Fields.Content == "" ||
		chat.API.Fields.ImageURLs == "" ||
		chat.API.ResponseFields.MessageID == "" {
		t.Fatalf("incomplete chat wire schema: %#v", chat.API)
	}
	if chat.Stream.RetryMilliseconds <= 0 ||
		chat.Stream.HeartbeatMilliseconds <= 0 ||
		chat.Stream.EventFields.Type == "" {
		t.Fatalf("incomplete chat stream schema: %#v", chat.Stream)
	}
	if chat.Frontend.ConnectionTimeoutMilliseconds <= 0 ||
		chat.Frontend.FallbackPollMilliseconds <= 0 ||
		chat.Frontend.ReconnectCheckDelayMilliseconds <= 0 ||
		chat.Frontend.TextareaMaximumHeightPixels <= 0 ||
		chat.Frontend.DownloadFilenameMaxCharacters <= 0 ||
		chat.Frontend.DownloadTaskIDCharacters <= 0 ||
		chat.Frontend.ProgressMaximum <= 0 {
		t.Fatalf("incomplete chat frontend schema: %#v", chat.Frontend)
	}
	for name, value := range map[string]string{
		"option storage key":       chat.Frontend.OptionStorageKey,
		"add-images event":         chat.Frontend.AddImagesEventName,
		"image MIME prefix":        chat.Frontend.ImageMIMEPrefix,
		"image file accept":        chat.Frontend.ImageFileAccept,
		"skill feature":            chat.Skills.Feature,
		"send key":                 chat.Frontend.SendKey,
		"send modifier":            chat.Frontend.SendModifier,
		"lightbox close key":       chat.Frontend.LightboxCloseKey,
		"lightbox previous key":    chat.Frontend.LightboxPreviousKey,
		"lightbox next key":        chat.Frontend.LightboxNextKey,
		"optimistic ID prefix":     chat.Frontend.OptimisticMessageIDPrefix,
		"optimistic user ID":       chat.Frontend.OptimisticUserMessageID,
		"optimistic assistant ID":  chat.Frontend.OptimisticAssistantMessageID,
		"filename query parameter": chat.Frontend.FilenameQueryParameter,
		"download extension":       chat.Frontend.DownloadExtension,
		"fallback download ID":     chat.Frontend.FallbackDownloadIdentifier,
		"internal API path prefix": chat.Frontend.InternalAPIPathPrefix,
		"hidden content prefix":    chat.Frontend.LegacyHiddenContentPrefix,
		"hidden content suffix":    chat.Frontend.LegacyHiddenContentSuffix,
	} {
		if value == "" {
			t.Fatalf("missing chat.frontend %s", name)
		}
	}
	if len(chat.Tools) == 0 ||
		chat.Tools[0].Name == "" ||
		chat.Tools[0].Capability == "" {
		t.Fatalf("incomplete chat tool schema: %#v", chat.Tools)
	}
	if chat.Presentation.Messages.SessionNotFound == "" ||
		chat.Presentation.Messages.EmptyMessage == "" ||
		chat.Presentation.Status.Generating == "" {
		t.Fatalf(
			"incomplete chat presentation schema: %#v",
			chat.Presentation,
		)
	}
	for _, key := range []string{
		"ui.chat.pending.generation",
		"ui.chat.pending.edit",
		"ui.chat.pending.template",
		"ui.chat.toast.load_messages_failed",
		"ui.chat.toast.create_session_failed",
		"ui.chat.toast.request_failed",
		"ui.chat.toast.send_failed",
		"ui.chat.toast.delete_message_retry",
		"ui.chat.toast.delete_failed",
		"ui.chat.header.title",
		"ui.chat.header.subtitle",
		"ui.chat.header.close",
		"ui.chat.empty.title",
		"ui.chat.empty.description",
		"ui.chat.empty.example.1",
		"ui.chat.empty.example.2",
		"ui.chat.empty.example.3",
		"ui.chat.empty.example.4",
		"ui.chat.loading",
		"ui.chat.history.load_earlier",
		"ui.chat.history.loading_earlier",
		"ui.chat.history.load_earlier_failed",
		"ui.chat.sessions.create",
		"ui.chat.sessions.empty",
		"ui.chat.sessions.delete_title",
		"ui.chat.lightbox.close",
		"ui.chat.lightbox.previous",
		"ui.chat.lightbox.next",
		"ui.chat.lightbox.image_alt",
		"ui.chat.lightbox.jump",
		"ui.chat.message.image_basename",
		"ui.chat.message.resend",
		"ui.chat.message.delete",
		"ui.chat.message.generating",
		"ui.chat.message.uploaded_image",
		"ui.chat.message.generated_image",
		"ui.chat.message.processing",
		"ui.chat.input.upload_limit",
		"ui.chat.input.upload_limit_dropped",
		"ui.chat.input.images_added",
		"ui.chat.input.history_reference_limit",
		"ui.chat.input.enhance.enter_prompt",
		"ui.chat.input.enhance.failed",
		"ui.chat.input.enhance.no_change",
		"ui.chat.input.enhance.success",
		"ui.chat.input.enhance.generic_failed",
		"ui.chat.input.file.not_image",
		"ui.chat.input.file.too_large",
		"ui.chat.input.paste.too_large",
		"ui.chat.input.skill_locked",
		"ui.chat.input.attachment_alt",
		"ui.chat.input.remove_attachment",
		"ui.chat.input.multi_image_hint",
		"ui.chat.input.cancel_reference",
		"ui.chat.input.history_image_alt",
		"ui.chat.input.reference_chip",
		"ui.chat.input.clear",
		"ui.chat.input.upload_title",
		"ui.chat.input.upload",
		"ui.chat.input.history_reference_title",
		"ui.chat.input.history_reference",
		"ui.chat.input.history_reference_selected",
		"ui.chat.input.history_picker_title",
		"ui.chat.input.source.user",
		"ui.chat.input.source.generated",
		"ui.chat.input.legend.user_color",
		"ui.chat.input.legend.user_description",
		"ui.chat.input.legend.separator",
		"ui.chat.input.legend.generated_color",
		"ui.chat.input.legend.generated_description",
		"ui.chat.input.skill_title",
		"ui.chat.input.skill",
		"ui.chat.input.enhance_title",
		"ui.chat.input.enhance",
		"ui.chat.input.placeholder.edit",
		"ui.chat.input.placeholder.generate",
		"ui.chat.input.send",
		"ui.chat.input.model_selection",
		"ui.chat.input.recommended",
		"ui.chat.input.parameter.aspect_ratio",
		"ui.chat.input.parameter.size",
		"ui.chat.input.parameter.resolution",
		"ui.chat.input.parameter.pose_mode",
		"ui.chat.input.canvas_warning_title",
		"ui.chat.input.canvas_warning",
		"ui.chat.input.retry",
		"ui.chat.skills.category",
		"ui.chat.skills.loading",
		"ui.chat.skills.empty",
		"ui.chat.skills.load_failed",
		"ui.chat.skills.collapse",
		"ui.chat.skills.expand",
		"ui.chat.skills.use",
		"ui.chat.skills.badge",
		"ui.chat.skills.remove",
	} {
		if taskCatalog.Application().Content.Messages[key] == "" {
			t.Fatalf("missing configured Chat UI text %q", key)
		}
	}
}

func TestApplicationSchemaRejectsSkillPromptTemplateWithoutDeclaredFields(
	t *testing.T,
) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := taskCatalog.Application()
	application.Chat.Skills.Execution.PromptTemplates[generation.Capability("text-to-image")] = "template without configured fields"

	err = catalog.ValidateApplicationSchema(application)
	if err == nil || !strings.Contains(err.Error(), "skill prompt template") {
		t.Fatalf("validation error = %v", err)
	}
}

func TestDefaultProductSchemaOwnsSkillExecutionBehavior(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chat := taskCatalog.Application().Chat
	execution := chat.Skills.Execution
	if execution.PromptTemplateFields.UserInput != "{user_input}" ||
		execution.PromptTemplateFields.SkillPrompt != "{skill_prompt}" {
		t.Fatalf(
			"skill prompt template fields = %#v",
			execution.PromptTemplateFields,
		)
	}
	for _, capability := range []generation.Capability{generation.TextToImage, generation.ImageToImage} {
		template := execution.PromptTemplates[capability]
		if !strings.HasPrefix(template, execution.PromptTemplateFields.UserInput) ||
			!strings.HasSuffix(template, execution.PromptTemplateFields.SkillPrompt) {
			t.Fatalf("%s template lost user intent or selected Skill content", capability)
		}
		policy := strings.Index(template, "Composition priority:")
		reference := strings.Index(template, "Selected Skill reference:")
		if policy < 0 || reference <= policy ||
			!strings.Contains(template, "only when the user explicitly requests that scene") {
			t.Fatalf("%s template lacks subject priority before scene reference", capability)
		}
	}
	quality, exists := execution.ParameterOverrides[generation.SemanticQuality]
	if !exists || !json.Valid(quality) || string(quality) != `"max"` {
		t.Fatalf("skill parameter overrides = %#v", execution.ParameterOverrides)
	}
}

func TestApplicationSchemaRejectsSkillOverrideOfSourceSemantics(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	document, err := catalog.LoadDefaultSkillCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for semantic, raw := range map[schemacontract.ParameterSemantic]json.RawMessage{
		schemacontract.SemanticSourceTask:  json.RawMessage(`"task-1"`),
		schemacontract.SemanticSourceAsset: json.RawMessage(`"asset-1"`),
		schemacontract.SemanticAction:      json.RawMessage(`1`),
	} {
		application := taskCatalog.Application()
		// Application() 的 clone 不深拷 Chat.Skills.Execution，这里显式换新
		// map，避免把越界 override 写回共享目录对象。
		overrides := map[schemacontract.ParameterSemantic]json.RawMessage{}
		for declared, declaredRaw := range application.Chat.Skills.Execution.ParameterOverrides {
			overrides[declared] = declaredRaw
		}
		overrides[semantic] = raw
		application.Chat.Skills.Execution.ParameterOverrides = overrides

		err = catalog.ValidateSkillCatalogAgainstProductSchema(
			document,
			application,
			taskCatalog.List(""),
		)
		if err == nil ||
			!strings.Contains(err.Error(), "skill 可覆盖闭包") {
			t.Fatalf("semantic %q 校验错误 = %v", semantic, err)
		}
	}
}

// approvalPolicyWithPrompt declares the shipped policy with the given
// "prompt" member, so a case changes only the Agent-facing texts under test.
func approvalPolicyWithPrompt(prompt string) string {
	return `"approval_policy": {"default_mode": "manual", "modes": ["auto", "manual"],
		"manual_approval_capabilities": ["text-to-3d"], "prompt": ` + prompt + `}`
}

const validApprovalPrompt = `{"context_template": "mode {mode}: {description}", "modes": [
	{"id": "auto", "label": "A", "description": "a"},
	{"id": "manual", "label": "M", "description": "m"}]}`

func TestApprovalPolicyValidationRejectsUnsafeDeclarations(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	// The policy is the object from its key to the next chat member.
	start := bytes.Index(source, []byte(`"approval_policy": {`))
	length := bytes.Index(source[start:], []byte(`"choice": {`))
	if start < 0 || length < 0 {
		t.Fatal("default approval policy fixture not found")
	}
	end := start + length
	if _, err := catalog.Load(bytes.NewReader(replaceRange(source, start, end,
		approvalPolicyWithPrompt(validApprovalPrompt)+",\n      "))); err != nil {
		t.Fatalf("the minimal policy fixture is rejected: %v", err)
	}
	// #490: a declared cost threshold loads, and a policy without one (every
	// Catalog written before it) still loads with the rule off.
	withThreshold := approvalPolicyWithPrompt(validApprovalPrompt)[:len(approvalPolicyWithPrompt(validApprovalPrompt))-1] +
		`, "manual_credits_threshold": 20}`
	if _, err := catalog.Load(bytes.NewReader(replaceRange(source, start, end, withThreshold+",\n      "))); err != nil {
		t.Fatalf("a declared credit threshold is rejected: %v", err)
	}
	promptWith := func(from, to string) string { return strings.Replace(validApprovalPrompt, from, to, 1) }
	for name, testCase := range map[string]struct{ replacement, detail string }{
		"no modes":     {`"approval_policy": {"default_mode": "manual", "modes": [], "manual_approval_capabilities": []}`, "modes"},
		"unknown mode": {`"approval_policy": {"default_mode": "manual", "modes": ["manual", "yolo"], "manual_approval_capabilities": []}`, "yolo"},
		"manual mode missing": {
			`"approval_policy": {"default_mode": "auto", "modes": ["auto"], "manual_approval_capabilities": []}`, "manual"},
		"default not offered": {
			`"approval_policy": {"default_mode": "auto", "modes": ["manual"], "manual_approval_capabilities": []}`, "default_mode"},
		"unknown capability": {
			`"approval_policy": {"default_mode": "manual", "modes": ["auto", "manual"], "manual_approval_capabilities": ["text-to-video"]}`, "text-to-video"},
		"duplicate capability": {
			`"approval_policy": {"default_mode": "manual", "modes": ["auto", "manual"], "manual_approval_capabilities": ["text-to-3d", "text-to-3d"]}`, "重复"},
		"prompt missing": {
			`"approval_policy": {"default_mode": "manual", "modes": ["auto", "manual"], "manual_approval_capabilities": []}`, "context_template"},
		"template without mode": {
			approvalPolicyWithPrompt(promptWith("{mode}: ", "")), "{mode}"},
		"negative credit threshold": {
			`"approval_policy": {"default_mode": "manual", "modes": ["auto", "manual"], "manual_approval_capabilities": [], "manual_credits_threshold": -1}`,
			"manual_credits_threshold"},
		"template without description": {
			approvalPolicyWithPrompt(promptWith("{description}", "")), "{description}"},
		"mode without label": {
			approvalPolicyWithPrompt(promptWith(`"label": "M"`, `"label": " "`)), "label"},
		"mode without description": {
			approvalPolicyWithPrompt(promptWith(`"description": "m"`, `"description": ""`)), "description"},
		"offered mode without text": {
			approvalPolicyWithPrompt(`{"context_template": "{mode}{description}", "modes": [{"id": "manual", "label": "M", "description": "m"}]}`), "auto"},
		"text for a mode the policy does not offer": {
			approvalPolicyWithPrompt(promptWith(`"id": "auto"`, `"id": "yolo"`)), "yolo"},
		"duplicate mode text": {
			approvalPolicyWithPrompt(promptWith(`"id": "auto"`, `"id": "manual"`)), "重复"},
	} {
		changed := replaceRange(source, start, end, testCase.replacement+",\n      ")
		_, err := catalog.Load(bytes.NewReader(changed))
		if err == nil || !strings.Contains(err.Error(), testCase.detail) {
			t.Errorf("%s: error = %v, want detail %q", name, err, testCase.detail)
		}
	}
}

func replaceRange(source []byte, start, end int, replacement string) []byte {
	changed := append([]byte{}, source[:start]...)
	changed = append(changed, replacement...)
	return append(changed, source[end:]...)
}

func TestDefaultCatalogApprovalPolicyMatchesProductRule(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := taskCatalog.Application()
	declared := application.Chat.ApprovalPolicy
	manual := make([]string, 0, len(declared.ManualApprovalCapabilities))
	for _, capability := range declared.ManualApprovalCapabilities {
		manual = append(manual, string(capability))
	}
	known := make([]string, 0, len(application.Capabilities))
	for _, capability := range application.Capabilities {
		known = append(known, string(capability.ID))
	}
	policy := approvalpolicy.New(declared.DefaultMode, declared.Modes, manual, known)
	if policy.DefaultMode != "auto" {
		t.Fatalf("default mode = %q, want auto (#406)", policy.DefaultMode)
	}
	if !policy.Allows("budget") || !policy.Allows("manual") || !policy.Allows("auto") {
		t.Fatalf("offered modes = %v", policy.Modes)
	}
	humanCapabilities := map[string]bool{"text-to-3d": true, "image-to-3d": true, "image-to-splat": true, "retexture": true}
	for _, capability := range []string{"text-to-image", "image-to-image", "background-removal",
		"remesh", "rigging", "animation", "format-conversion", "text-to-3d", "image-to-3d", "image-to-splat", "retexture"} {
		if !slices.Contains(policy.KnownCapabilities, capability) {
			t.Fatalf("default Schema does not declare capability %s", capability)
		}
		// #702: strict asks for every step; the budget ("approve") mode for
		// the 3D list.
		if !approvalpolicy.RequiresHuman(policy, "manual", capability) {
			t.Errorf("manual %s does not require a human", capability)
		}
		if got := approvalpolicy.RequiresHuman(policy, "budget", capability); got != humanCapabilities[capability] {
			t.Errorf("budget %s requires human = %v, want %v", capability, got, humanCapabilities[capability])
		}
		if approvalpolicy.RequiresHuman(policy, "auto", capability) {
			t.Errorf("auto mode waits for a human on %s", capability)
		}
	}
}

// 并行生成提交的声明：单批并发上限不得超过每所有者在途任务准入上限（#parallel-generation）。
func TestDefaultCatalogDeclaresParallelGeneration(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	agent := taskCatalog.Application().Chat.Agent
	admission := taskCatalog.Application().Runtime.HTTP.TaskAdmission.PerOwnerMaxInflightTasks
	// #702: the per-reply bound is only a runaway guard now.
	if agent.MaxGenerationCallsPerTurn != 200 || !agent.ParallelToolCalls ||
		agent.MaxParallelGenerationSubmissions != admission || admission != 8 {
		t.Fatalf("agent = %d parallel=%v submissions=%d admission=%d", agent.MaxGenerationCallsPerTurn,
			agent.ParallelToolCalls, agent.MaxParallelGenerationSubmissions, admission)
	}
	if agent.SystemPrompt == "" || !strings.Contains(agent.SystemPrompt, "互不依赖的付费步骤在同一次回复里一起发出") {
		t.Fatal("system prompt lacks the batch rule")
	}
}

// #360, #873: an open 2D request draws 1 image by default and may offer the
// quantity card after it, without blocking; a chosen count draws exactly that
// many sketches. The prompt keeps the no-question rules for stated counts,
// clear styles, references and direct requests; the per-reply tool budget is
// 100.
func TestDefaultCatalogDeclaresConceptQuantityFlow(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	concept := taskCatalog.Application().Chat.ConceptDirections
	if !concept.Enabled {
		t.Fatal("concept_directions must ship enabled")
	}
	if concept.MinCount != 2 || concept.MaxCount != 4 ||
		concept.SketchTool != "create_concept_sketch" || concept.Kind != "concept_direction" {
		t.Fatalf("concept_directions = %+v", concept)
	}
	quantity := concept.Quantity
	if quantity.Kind != "concept_quantity" || quantity.MinCount != 1 || quantity.MaxCount != 4 {
		t.Fatalf("quantity = %+v", quantity)
	}
	if !strings.Contains(quantity.OptionLabel, "{count}") ||
		!strings.Contains(quantity.OptionDescription, "{count}") ||
		!strings.Contains(quantity.AnswerTemplate, "{count}") {
		t.Fatalf("quantity copy lacks the count: %+v", quantity)
	}
	for _, rule := range []string{
		"{quantity_kind}", "默认 1 张", "直接用 refine_image", "不阻塞", "用户一开始就说了张数时不再询问",
		"已有明确风格、参考图", "N=1", "3D 模式不画概念草图",
	} {
		if !strings.Contains(concept.ContextTemplate, rule) {
			t.Fatalf("concept_directions.context_template lacks %q", rule)
		}
	}
	// The open request is no longer blocked behind the card (#873).
	for _, gone := range []string{"这一轮不要调用", "不要调用 {sketch_tool} 或任何其他生成工具", "这一轮先用 ask_choice"} {
		if strings.Contains(concept.ContextTemplate, gone) {
			t.Fatalf("concept_directions.context_template still has %q", gone)
		}
	}
	english := taskCatalog.Application().Localization.Bundles["en"].Fields["chat.concept_directions.context_template"]
	for _, rule := range []string{"the default is 1 image", "call refine_image right away", "blocks nothing"} {
		if !strings.Contains(english, rule) {
			t.Fatalf("the English concept_directions.context_template lacks %q", rule)
		}
	}
	if strings.Contains(english, "call no {sketch_tool} or any other generation tool") {
		t.Fatal("the English concept_directions.context_template still blocks every generation tool")
	}
}

// #808: approval_policy.series_continuation says, per mode, how a group of
// views goes on. A typo or a consent in a mode that never asks a person for the
// group's first view is refused at load, not silently ignored.
func TestApprovalPolicySeriesContinuationValidation808(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	start := bytes.Index(source, []byte(`"approval_policy": {`))
	length := bytes.Index(source[start:], []byte(`"choice": {`))
	if start < 0 || length < 0 {
		t.Fatal("default approval policy fixture not found")
	}
	end := start + length
	withSeries := func(series string) string {
		policy := approvalPolicyWithPrompt(validApprovalPrompt)
		return policy[:len(policy)-1] + `, "series_continuation": ` + series + `}`
	}
	load := func(series string) error {
		_, err := catalog.Load(bytes.NewReader(replaceRange(source, start, end, withSeries(series)+",\n      ")))
		return err
	}
	for name, series := range map[string]string{
		"every view in auto and consent in strict": `{"auto": "every_view", "manual": "after_first_approval"}`,
		"strict going on every view":               `{"manual": "every_view"}`,
		"empty":                                    `{}`,
	} {
		if err := load(series); err != nil {
			t.Errorf("%s: a valid declaration is rejected: %v", name, err)
		}
	}
	for name, testCase := range map[string]struct{ series, detail string }{
		"unknown mode":                      {`{"yolo": "every_view"}`, "yolo"},
		"unknown value":                     {`{"auto": "always"}`, "always"},
		"consent in a mode that never asks": {`{"auto": "after_first_approval"}`, "after_first_approval"},
		"consent in the approve-style mode": {`{"manual": "after_first_approval", "auto": "after_first_approval"}`, "after_first_approval"},
	} {
		if err := load(testCase.series); err == nil || !strings.Contains(err.Error(), testCase.detail) {
			t.Errorf("%s: error = %v, want detail %q", name, err, testCase.detail)
		}
	}
}
