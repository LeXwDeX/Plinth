package generationtool_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func maskOffering(id, model string, mask bool, defaultOffering bool) generation.Offering {
	parameters := []generation.Parameter{
		{Name: "prompt", Type: "string", Semantic: generation.SemanticPrompt, Required: true},
		{Name: "reference", Type: "asset-array", Semantic: generation.SemanticReferenceImage},
	}
	if mask {
		parameters = append(parameters, generation.Parameter{Name: "mask", Type: "asset", Semantic: generation.SemanticMask})
	}
	return generation.Offering{
		ID: generation.OfferingID(id), ModelID: model, ModelName: model,
		Capability: generation.ImageToImage, Enabled: true, Default: defaultOffering,
		PollInterval: time.Second, Timeout: 5 * time.Second,
		Parameters: parameters,
	}
}

// maskRig prepares the default refine_image tool over Offerings of the image
// workspace, with one history picture so the call is an image edit.
func maskRig(t *testing.T, offerings []generation.Offering, completed generation.Offering) (*generationtool.Executor, catalog.ChatToolSchema, *fakeGateway) {
	t.Helper()
	return maskRigWith(t, offerings, completed, nil)
}

// maskRigWith is maskRig over a chat Schema that adjust changes first (a 2D
// purpose's recommendations, for instance).
func maskRigWith(t *testing.T, offerings []generation.Offering, completed generation.Offering,
	adjust func(*catalog.ChatSchema)) (*generationtool.Executor, catalog.ChatToolSchema, *fakeGateway) {
	t.Helper()
	return maskRigResolving(t, offerings, completed, adjust, &fakeReferences{})
}

// maskRigResolving is maskRigWith over a reference resolver of the test's own.
func maskRigResolving(t *testing.T, offerings []generation.Offering, completed generation.Offering,
	adjust func(*catalog.ChatSchema), resolver *fakeReferences) (*generationtool.Executor, catalog.ChatToolSchema, *fakeGateway) {
	t.Helper()
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := taskCatalog.Application()
	if adjust != nil {
		adjust(&application.Chat)
	}
	tool := application.Chat.Tools[0]
	if tool.Name != "refine_image" || tool.SelectionMask != "bind" {
		t.Fatalf("refine_image mask declaration = %q/%q", tool.Name, tool.SelectionMask)
	}
	gateway := &fakeGateway{
		offerings: offerings,
		tasks: []generation.Task{
			{ID: "configured-task", OwnerID: "owner-a", SessionID: "session-a", State: generation.TaskRunning},
			{ID: "configured-task", OwnerID: "owner-a", SessionID: "session-a", State: generation.TaskSucceeded,
				Offering: completed, Assets: []generation.Asset{{ID: "configured-asset", Role: "image"}}},
			{ID: "configured-task", OwnerID: "owner-a", SessionID: "session-a", State: generation.TaskSucceeded,
				Offering: completed, Assets: []generation.Asset{{ID: "configured-asset", Role: "image"}}},
		},
	}
	now := time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC)
	executor, err := generationtool.New(generationtool.Config{
		Gateway: gateway, References: resolver, Chat: application.Chat,
		TaskStates: application.TaskStates,
		Clock:      func() time.Time { return now },
		Sleep: func(_ context.Context, duration time.Duration) error {
			now = now.Add(duration)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return executor, tool, gateway
}

func maskCommand(tool catalog.ChatToolSchema, options chat.TurnOptions, arguments string) chat.ToolCommand {
	return chat.ToolCommand{
		OwnerID: "owner-a", SessionID: "session-a",
		History: []chat.Message{{Role: "user", ImageURLs: []string{"upload-url"}}},
		Call:    agents.ToolCall{ID: "call-mask", Name: tool.Name, Arguments: []byte(arguments)},
		Tool:    tool, Options: options,
	}
}

// finish consumes the accepted task's wait so the final result (with its
// notes) is available, as the orchestrator would do on the next round.
func finish(t *testing.T, executor *generationtool.Executor, command chat.ToolCommand, result chat.ToolResult) chat.ToolResult {
	t.Helper()
	if !result.AwaitTask {
		return result
	}
	command.BoundTaskID = result.TaskID
	command.TaskWaitDeadline = result.WaitUntil
	next, err := executor.Execute(context.Background(), command, nil)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func submittedInput(t *testing.T, gateway *fakeGateway) map[string]any {
	t.Helper()
	var input map[string]any
	if err := json.Unmarshal(gateway.submitted.Input, &input); err != nil {
		t.Fatal(err)
	}
	return input
}

func resultObject(t *testing.T, content string) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// #244: the frozen mask is written into the Offering's mask parameter by the
// Schema's binding, not guessed by the Agent.
func TestFrozenSelectionMaskIsBoundIntoTheOfferingMask(t *testing.T) {
	t.Parallel()
	executor, tool, gateway := maskRig(t, []generation.Offering{maskOffering("vendor/mask", "mask-model", true, true)},
		maskOffering("vendor/mask", "mask-model", true, true))
	options := chat.TurnOptions{
		ExplicitModelImage: "mask-model", ReferenceImageIndices: []int{1},
		SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
			BBox: [4]int{1, 1, 30, 30}, Coverage: 0.2},
	}
	result, err := executor.Execute(context.Background(), maskCommand(tool, options, `{"prompt":"fill the area"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if gateway.submitted.OfferingID != "vendor/mask" {
		t.Fatalf("offering = %q", gateway.submitted.OfferingID)
	}
	if submittedInput(t, gateway)["mask"] != "frozen-mask-asset" {
		t.Fatalf("mask input = %#v", submittedInput(t, gateway))
	}
	if result.TaskID != "configured-task" {
		t.Fatalf("result = %+v", result)
	}
}

// #244: an Agent-supplied mask that the Offering accepts wins over the frozen
// one.
func TestAgentMaskArgumentWinsOverTheFrozenMask(t *testing.T) {
	t.Parallel()
	executor, tool, gateway := maskRig(t, []generation.Offering{maskOffering("vendor/mask", "mask-model", true, true)},
		maskOffering("vendor/mask", "mask-model", true, true))
	options := chat.TurnOptions{
		ExplicitModelImage: "mask-model", ReferenceImageIndices: []int{1},
		SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
			BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
	}
	if _, err := executor.Execute(context.Background(),
		maskCommand(tool, options, `{"prompt":"fill","mask":"/configured/agent-mask.png"}`), nil); err != nil {
		t.Fatal(err)
	}
	if submittedInput(t, gateway)["mask"] != "configured-input-asset" {
		t.Fatalf("mask input = %#v", submittedInput(t, gateway))
	}
}

// #244: a tool that ignores the selection mask never receives it.
func TestMaskIgnoringToolReceivesNoFrozenMask(t *testing.T) {
	t.Parallel()
	executor, tool, gateway := maskRig(t, []generation.Offering{maskOffering("vendor/mask", "mask-model", true, true)},
		maskOffering("vendor/mask", "mask-model", true, true))
	tool.SelectionMask = "ignore"
	options := chat.TurnOptions{
		ExplicitModelImage: "mask-model", ReferenceImageIndices: []int{1},
		SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
			BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
	}
	if _, err := executor.Execute(context.Background(), maskCommand(tool, options, `{"prompt":"fill"}`), nil); err != nil {
		t.Fatal(err)
	}
	if _, exists := submittedInput(t, gateway)["mask"]; exists {
		t.Fatalf("ignore tool received a mask: %#v", submittedInput(t, gateway))
	}
}

// #244: the user picked a model without a mask parameter. Nothing is
// submitted: the refusal names the model and the mask-capable choices, so the
// selection never silently becomes a whole-image redraw.
func TestFrozenMaskRefusesAUserChosenModelWithoutMask(t *testing.T) {
	t.Parallel()
	executor, tool, gateway := maskRig(t, []generation.Offering{
		maskOffering("vendor/plain", "plain-model", false, true),
		maskOffering("vendor/mask", "mask-model", true, false),
	}, maskOffering("vendor/plain", "plain-model", false, true))
	options := chat.TurnOptions{
		ExplicitModelImage: "plain-model", ReferenceImageIndices: []int{1},
		SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
			BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
	}
	result, err := executor.Execute(context.Background(), maskCommand(tool, options, `{"prompt":"fill"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.NoSubmission || gateway.submitted.OfferingID != "" {
		t.Fatalf("submitted despite no mask support: %+v %#v", result, gateway.submitted)
	}
	for _, needle := range []string{"plain-model", "mask-model", "不会退化成整图重画"} {
		if !strings.Contains(result.Error, needle) {
			t.Fatalf("refusal %q lacks %q", result.Error, needle)
		}
	}
}

// #244: an Agent-named model without mask support is refused the same way.
func TestFrozenMaskRefusesAnAgentNamedModelWithoutMask(t *testing.T) {
	t.Parallel()
	executor, tool, gateway := maskRig(t, []generation.Offering{
		maskOffering("vendor/plain", "plain-model", false, false),
		maskOffering("vendor/mask", "mask-model", true, false),
	}, maskOffering("vendor/plain", "plain-model", false, false))
	options := chat.TurnOptions{
		ReferenceImageIndices: []int{1},
		SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
			BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
	}
	result, err := executor.Execute(context.Background(),
		maskCommand(tool, options, `{"prompt":"fill","model":"plain-model"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.NoSubmission || gateway.submitted.OfferingID != "" {
		t.Fatalf("submitted despite no mask support: %+v %#v", result, gateway.submitted)
	}
}

// #244: with no model named and no mask-capable model left, the refusal is
// about the mask; it does not offer the models that would refuse it again.
func TestFrozenMaskWithoutAnyCapableModelIsRefusedAsAMask(t *testing.T) {
	t.Parallel()
	plain := maskOffering("vendor/plain", "plain-model", false, true)
	executor, tool, gateway := maskRig(t, []generation.Offering{plain}, plain)
	options := chat.TurnOptions{
		ReferenceImageIndices: []int{1},
		SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
			BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
	}
	result, err := executor.Execute(context.Background(), maskCommand(tool, options, `{"prompt":"fill"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.NoSubmission || result.NotFailure || gateway.submitted.OfferingID != "" {
		t.Fatalf("want a mask refusal with nothing submitted: %+v %#v", result, gateway.submitted)
	}
	if !strings.Contains(result.Error, "没有支持蒙版的可用模型") || strings.Contains(result.Error, "plain-model") {
		t.Fatalf("refusal = %q, want the one that says no model takes a mask", result.Error)
	}
}

// #244: with no user model, the step moves to a mask-capable Offering and the
// result says which model ran instead.
func TestFrozenMaskSwitchesToAMaskCapableOfferingWhenNoUserModel(t *testing.T) {
	t.Parallel()
	executor, tool, gateway := maskRig(t, []generation.Offering{
		maskOffering("vendor/plain", "plain-model", false, true),
		maskOffering("vendor/mask", "mask-model", true, false),
	}, maskOffering("vendor/mask", "mask-model", true, false))
	options := chat.TurnOptions{
		ReferenceImageIndices: []int{1},
		SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
			BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
	}
	command := maskCommand(tool, options, `{"prompt":"fill"}`)
	result, err := executor.Execute(context.Background(), command, nil)
	if err != nil {
		t.Fatal(err)
	}
	if gateway.submitted.OfferingID != "vendor/mask" || submittedInput(t, gateway)["mask"] != "frozen-mask-asset" {
		t.Fatalf("offering/mask = %q %#v", gateway.submitted.OfferingID, submittedInput(t, gateway))
	}
	result = finish(t, executor, command, result)
	payload := resultObject(t, result.AgentContent)
	note, _ := payload[tool.ResultFields.ModelNote].(string)
	for _, needle := range []string{"plain-model", "mask-model"} {
		if !strings.Contains(note, needle) {
			t.Fatalf("model note %q lacks %q", note, needle)
		}
	}
}

// #810 / #244: the "switched because of the mask" note compares against the
// model the purpose would have run anyway. A purpose whose recommendation
// already binds the mask did not switch, so the step says nothing about a
// switch even though the Offering default cannot take the mask; a purpose whose
// first recommendation cannot bind it did switch, and the step is still
// attributed to the purpose.
func TestFrozenMaskSwitchNoteFollowsThePurposeRecommendation(t *testing.T) {
	t.Parallel()
	plain := maskOffering("vendor/plain", "plain-model", false, true)
	masked := maskOffering("vendor/mask", "mask-model", true, false)
	for name, testCase := range map[string]struct {
		recommended []string
		wantNote    bool
	}{
		"the recommendation binds the mask":       {recommended: []string{"vendor/mask"}, wantNote: false},
		"the first recommendation cannot bind it": {recommended: []string{"vendor/plain", "vendor/mask"}, wantNote: true},
	} {
		t.Run(name, func(t *testing.T) {
			executor, tool, gateway := maskRigWith(t, []generation.Offering{plain, masked}, masked,
				func(schema *catalog.ChatSchema) {
					for index := range schema.Image2DUsage.Profiles {
						schema.Image2DUsage.Profiles[index].RecommendedOfferings = map[string][]string{
							chat.ModelShapeImageToImage: testCase.recommended,
						}
					}
				})
			options := chat.TurnOptions{
				ReferenceImageIndices: []int{1},
				SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
					BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
			}
			command := maskCommand(tool, options, `{"prompt":"fill"}`)
			result, err := executor.Execute(context.Background(), command, nil)
			if err != nil {
				t.Fatal(err)
			}
			if gateway.submitted.OfferingID != "vendor/mask" {
				t.Fatalf("offering = %q, want the mask-capable recommendation", gateway.submitted.OfferingID)
			}
			result = finish(t, executor, command, result)
			payload := resultObject(t, result.AgentContent)
			note, _ := payload[tool.ResultFields.ModelNote].(string)
			if switched := strings.Contains(note, "plain-model"); switched != testCase.wantNote {
				t.Fatalf("model note %q: switch from the default reported = %v, want %v", note, switched, testCase.wantNote)
			}
			if result.ModelUse == nil || result.ModelUse.Source != "profile" {
				t.Fatalf("model use = %+v, want the purpose's recommendation", result.ModelUse)
			}
		})
	}
}

// #1087: the "switched because of the mask" note names the model the layers
// would otherwise have run, and those layers skip a recommendation that cannot
// take the step's reference pictures. A recommendation that the step's pictures
// were too many for never was the model the step would have used, so the switch
// to the mask-capable model is not put down to the mask; one that takes the
// pictures still is the model the mask moved the step away from. An
// image-to-image Offering cannot preserve a bounded list (Catalog validation:
// preserve is image-to-3d only), so the recommendation that cannot take the
// pictures is one with a single reference picture.
func TestFrozenMaskSwitchNoteSkipsARecommendationThePicturesDoNotFit(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		plainSingle bool
		pictures    int
		wantNote    bool
	}{
		"the recommendation takes the pictures":         {plainSingle: false, pictures: 2, wantNote: true},
		"too many pictures for the recommendation":      {plainSingle: true, pictures: 2, wantNote: false},
		"one picture fits a one-picture recommendation": {plainSingle: true, pictures: 1, wantNote: true},
	} {
		t.Run(name, func(t *testing.T) {
			plain := maskOffering("vendor/plain", "plain-model", false, true)
			if testCase.plainSingle {
				for index := range plain.Parameters {
					if plain.Parameters[index].Semantic == generation.SemanticReferenceImage {
						plain.Parameters[index].Type = "asset"
					}
				}
			}
			masked := maskOffering("vendor/mask", "mask-model", true, false)
			executor, tool, gateway := maskRigResolving(t, []generation.Offering{plain, masked}, masked,
				func(schema *catalog.ChatSchema) {
					for index := range schema.Image2DUsage.Profiles {
						schema.Image2DUsage.Profiles[index].RecommendedOfferings = map[string][]string{
							chat.ModelShapeImageToImage: {"vendor/plain", "vendor/mask"},
						}
					}
				}, &fakeReferences{perURL: true})
			options := chat.TurnOptions{
				SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
					BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
			}
			uploads := make([]string, testCase.pictures)
			for index := range uploads {
				uploads[index] = fmt.Sprintf("upload-url-%d", index+1)
				options.ReferenceImageIndices = append(options.ReferenceImageIndices, index+1)
			}
			command := maskCommand(tool, options, `{"prompt":"fill"}`)
			command.History = []chat.Message{{Role: "user", ImageURLs: uploads}}
			result, err := executor.Execute(context.Background(), command, nil)
			if err != nil {
				t.Fatal(err)
			}
			if gateway.submitted.OfferingID != "vendor/mask" {
				t.Fatalf("offering = %q, want the mask-capable recommendation", gateway.submitted.OfferingID)
			}
			// The note reads the Task's frozen input: the one this call submitted,
			// with all of its reference pictures.
			submitted, _ := submittedInput(t, gateway)["reference"].([]any)
			if len(submitted) != testCase.pictures {
				t.Fatalf("submitted references = %v, want %d", submitted, testCase.pictures)
			}
			for index := range gateway.tasks {
				gateway.tasks[index].Input = gateway.submitted.Input
			}
			result = finish(t, executor, command, result)
			payload := resultObject(t, result.AgentContent)
			note, _ := payload[tool.ResultFields.ModelNote].(string)
			if switched := strings.Contains(note, "plain-model"); switched != testCase.wantNote {
				t.Fatalf("model note %q: switch from the recommendation reported = %v, want %v", note, switched, testCase.wantNote)
			}
		})
	}
}

// #244: no mask-capable Offering at all submits nothing.
func TestFrozenMaskWithNoMaskCapableOfferingSubmitsNothing(t *testing.T) {
	t.Parallel()
	executor, tool, gateway := maskRig(t, []generation.Offering{maskOffering("vendor/plain", "plain-model", false, true)},
		maskOffering("vendor/plain", "plain-model", false, true))
	options := chat.TurnOptions{
		ReferenceImageIndices: []int{1},
		SelectionMask: &chat.SelectionMask{MaskAssetID: "frozen-mask-asset", Width: 64, Height: 64,
			BBox: [4]int{0, 0, 1, 1}, Coverage: 0.1},
	}
	result, err := executor.Execute(context.Background(), maskCommand(tool, options, `{"prompt":"fill"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.NoSubmission || gateway.submitted.OfferingID != "" || result.Error == "" {
		t.Fatalf("result=%+v submitted=%#v", result, gateway.submitted)
	}
}

// #244 + R1-7: an Agent mask with no frozen mask is still dropped, and the
// result explains that it was not applied.
func TestAgentMaskWithoutFrozenMaskIsDroppedWithANote(t *testing.T) {
	t.Parallel()
	executor, tool, gateway := maskRig(t, []generation.Offering{maskOffering("vendor/plain", "plain-model", false, true)},
		maskOffering("vendor/plain", "plain-model", false, true))
	options := chat.TurnOptions{ExplicitModelImage: "plain-model", ReferenceImageIndices: []int{1}}
	command := maskCommand(tool, options, `{"prompt":"fill","mask":"/configured/agent-mask.png"}`)
	result, err := executor.Execute(context.Background(), command, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := submittedInput(t, gateway)["mask"]; exists {
		t.Fatalf("undeclared mask was sent: %#v", submittedInput(t, gateway))
	}
	result = finish(t, executor, command, result)
	payload := resultObject(t, result.AgentContent)
	note, _ := payload[tool.ResultFields.MaskNote].(string)
	if note == "" || !strings.Contains(note, "没有用户圈选") {
		t.Fatalf("mask note = %q", note)
	}
}
