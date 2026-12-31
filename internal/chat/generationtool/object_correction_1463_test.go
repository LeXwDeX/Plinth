package generationtool_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

var (
	model1463   = chat.Attachment{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"}
	picture1463 = chat.Attachment{Handle: "@img1", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, URL: "old-url"}
)

const single1463 = "create_model_3d_from_image"

func fixture1463(t *testing.T, text, picture string, selection ...chat.Attachment) *board753 {
	t.Helper()
	f := newBoard753(t)
	f.command.Options.CanvasContext = nil
	f.command.Options.Selection = selection
	f.command.History[1].Attachments = []chat.Attachment{model1463}
	f.command.History[2].Content = text
	f.call(round0Of, single1463, `{"prompt":"model","reference_handles":["`+picture+`"]}`)
	return f
}

func (fixture *board753) wantCorrected(name, contains string) {
	fixture.t.Helper()
	result := fixture.run()
	if !result.NoSubmission || !result.NotFailure || result.TaskID != "" || fixture.gateway.submitted.OfferingID != "" ||
		!strings.Contains(result.Error, contains) || strings.ContainsAny(result.Error, "{}") {
		fixture.t.Errorf("%s: %+v submitted %q; want a correction naming %s", name, result, fixture.gateway.submitted.OfferingID, contains)
	}
}

func TestANewModelInsteadOfAStepIsHandedBackOnce_1463(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"用 @img1 给这个模型换贴图", "给它换成木头材质，参考 @img1", "retexture this model with @img1"} {
		fixture1463(t, text, "@img1", model1463).wantCorrected(text, "@model1")
	}
	fixture1463(t, "用 @img1 给 @model1 换贴图", "@img1").wantCorrected("named model", "@model1")
	english := fixture1463(t, "retexture this model with @img1", "@img1", model1463)
	english.command.Options.Locale = "en"
	english.wantCorrected("English", "not submitted")

	// The same call in the next round runs: no loop.
	again := fixture1463(t, "用 @img1 给这个模型换贴图", "@img1", model1463)
	again.command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: single1463, Arguments: again.command.Call.Arguments}}
	again.call(round1Of, single1463, string(again.command.Call.Arguments))
	again.wantSubmitted("repeated call")

	for _, text := range []string{"用 @img1 做一个新模型，再换贴图", "把 @img1 转成 3D", "参考 @img1 做成 3D，材质用木头"} {
		fixture1463(t, text, "@img1", model1463).wantSubmitted(text)
	}
	fixture1463(t, "用 @img1 换贴图风格建一座楼", "@img1").wantSubmitted("no model selected or named")
	// A thing made beside or for the selected model is no rebuild of it (#1465).
	for _, text := range []string{"给它换贴图，再做一把椅子并拆分", "给它做一个尾巴，换成木头材质"} {
		fixture1463(t, text, "@img1", model1463).wantSubmitted(text)
	}

	// "换成" before a service asks for the model from that service, not for a step.
	for _, text := range []string{"不满意，换成 Tripo 重新生成", "换成Meshy再做一遍", "换成 Meshy", "换成 Meshy 最新版本", "贴图不满意，换成 Meshy"} {
		fixture1463(t, text, "@img1", model1463).wantSubmitted(text)
	}
	for _, text := range []string{"换贴图，换成 Meshy 的服务", "换成 Tripo 那种木头材质，再换成红色", "换贴图 Meshy", "用 @img1 换材质Tripo",
		"换成 Meshy 的贴图", "把它的材质换成 Tripo 的"} {
		fixture1463(t, text, "@img1", model1463).wantCorrected(text, "@model1")
	}
}

func TestAnotherPictureThanThePersonMeantIsHandedBackOnce_1463(t *testing.T) {
	t.Parallel()
	fixture1463(t, "把 @img1 做成 3D", "@img2").wantCorrected("named picture", "@img1")
	fixture1463(t, "把这张做成 3D", "@img2", picture1463).wantCorrected("selected picture", "@img1")
	fixture1463(t, "把 @img2 做成 3D", "@img2", picture1463).wantSubmitted("a named picture wins over the selected one")
	fixture1463(t, "把 @img1 做成 3D", "@img1").wantSubmitted("the right picture")
	fixture1463(t, "做成 3D", "@img2").wantSubmitted("nothing named or selected")

	made := fixture1463(t, "把 @img1 去背景后做成 3D", "@img3")
	made.command.Turn = chat.Message{Role: "assistant", ImageURLs: []string{"clean-url"}, Attachments: []chat.Attachment{
		{Handle: "@img3", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleGenerated, TaskID: "clean", URL: "clean-url", ImageSlot: 1}}}
	made.wantSubmitted("a picture this reply made")

	again := fixture1463(t, "把 @img1 做成 3D", "@img2")
	again.command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: single1463, Arguments: again.command.Call.Arguments}}
	again.call(round1Of, single1463, string(again.command.Call.Arguments))
	again.wantSubmitted("repeated call")

	plan := fixture1463(t, "把 @img1 做成 3D", "@img2")
	plan.command.Options.PlanContinuation = "plan"
	plan.wantSubmitted("an approved plan going on")

	off := fixture1463(t, "把 @img1 做成 3D", "@img2")
	off.schema.Processing.PictureCorrection = ""
	off.wantSubmitted("a Catalog without the text")
}

func TestATextureStepWithAnotherPictureIsHandedBack_1463(t *testing.T) {
	t.Parallel()
	for picture, back := range map[string]bool{"@img2": true, "@img1": false} {
		h := newProcessingHarness(t, "auto", hyper3DGLBTasks)
		var id generation.TaskID
		for task := range h.gateway.tasks {
			id = task
		}
		model := chat.Attachment{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: string(id)}
		history := []chat.Message{
			{Role: "user", ImageURLs: []string{"/api/v1/input-assets/a1", "/api/v1/input-assets/a2"}, Attachments: []chat.Attachment{
				{Handle: "@img1", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, ImageSlot: 1},
				{Handle: "@img2", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, ImageSlot: 2}}},
			{Role: "assistant", Attachments: []chat.Attachment{model}},
			{Role: "user", Content: "用 @img1 给这个模型换贴图"}}
		result, _ := h.runWith("owner-a", "session-a", "retexture_model",
			`{"source_task_id":"@model1","offering_id":"hyper3d/texture/local-model","prompt":"wood","reference_handles":["`+picture+`"]}`,
			history, chat.TurnOptions{Selection: []chat.Attachment{model}})
		if result.NoSubmission != back || (len(h.gateway.frozen) == 0) != back || back != strings.Contains(result.Error, "@img1") {
			t.Errorf("%s: %+v frozen %d", picture, result, len(h.gateway.frozen))
		}
	}
}

// The correction names the models as the person wrote them: it must not turn a
// part into the whole model, one of several into the source, or a model that is
// gone into the selected one.
func TestARebuildCorrectionNamesTheModelsAsWritten_1463(t *testing.T) {
	t.Parallel()
	both := []chat.Attachment{model1463, {Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-2"}}
	two := fixture1463(t, "参考 @model1 的风格，用 @img1 给 @model2 换贴图", "@img1")
	two.command.History[1].Attachments = both
	two.wantCorrected("several models", "@model1, @model2")
	fixture1463(t, "用 @img1 给 @model1#3 换贴图", "@img1").wantCorrected("a part", "@model1#3")

	gone := fixture1463(t, "用 @img1 给 @3Dv9 换贴图", "@img1", model1463)
	gone.command.Options.UnavailableModels = []string{"@3Dv9"}
	gone.wantSubmitted("a model that is gone is not the selected one")
}

// The English words stand alone: "split it" is not in "split item".
func TestStepWordsAreWholeWords_1463(t *testing.T) {
	t.Parallel()
	fixture1463(t, "@img1 shows a split item, model that one", "@img1", model1463).wantSubmitted("part of a word")
	fixture1463(t, "I want it retextured like @img1", "@img1", model1463).wantCorrected("past tense", "@model1")
	fixture1463(t, "rig it, see @img1", "@img1", model1463).wantCorrected("the word itself", "@model1")
}

func TestATextOnlyModelOfANamedPictureIsHandedBack_1463(t *testing.T) {
	t.Parallel()
	f := fixture1463(t, "把 @img1 做成 3D", "@img1")
	f.call(round0Of, "create_model_3d", `{"prompt":"a chair"}`)
	f.wantCorrected("named picture", "@img1")
}

func TestAStepThatSendsNoPicture_1463(t *testing.T) {
	t.Parallel()
	const retexture, remesh = `{"source_task_id":"@model1","offering_id":"hyper3d/texture/local-model","prompt":"wood"}`,
		`{"source_task_id":"@model1","step":"remesh"}`
	for name, test := range map[string]struct {
		text, tool, arguments string
		attached              bool
	}{
		"texture from text":         {"@img1 那个模型换成木头", "retexture_model", retexture, false},
		"another attached, texture": {"@img1 那个模型换成木头", "retexture_model", retexture, true},
		"another attached, remesh":  {"@img1 那个模型减面", "process_model", remesh, true},
	} {
		h := newProcessingHarness(t, "auto", hyper3DGLBTasks)
		var id generation.TaskID
		for task := range h.gateway.tasks {
			id = task
		}
		model := chat.Attachment{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: string(id)}
		latest := chat.Message{Role: "user", Content: test.text}
		if test.attached {
			latest.ImageURLs = []string{"/api/v1/input-assets/a2"}
			latest.Attachments = []chat.Attachment{{Handle: "@img2", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, ImageSlot: 1}}
		}
		history := []chat.Message{
			{Role: "user", ImageURLs: []string{"/api/v1/input-assets/a1"}, Attachments: []chat.Attachment{
				{Handle: "@img1", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, ImageSlot: 1}}},
			{Role: "assistant", Attachments: []chat.Attachment{model}}, latest}
		result, _ := h.runWith("owner-a", "session-a", test.tool, test.arguments, history, chat.TurnOptions{Selection: []chat.Attachment{model}})
		if strings.Contains(result.Error, "用户写明、选中或附上的图是") {
			t.Errorf("%s: handed back: %+v", name, result)
		}
	}
}
