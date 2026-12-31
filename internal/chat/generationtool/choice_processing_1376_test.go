package generationtool_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1376: a processing step whose option names no service runs the one that
// takes the model, which the card did not price. It runs by itself only when
// it costs no more than the card showed, in the same unit.

const (
	meshyTexture1376 = "meshy/processing/retexture"
	tripoTexture1376 = "tripo/processing/texture"
	meshyRemesh1376  = "meshy/processing/remesh"
	meshyRigging1376 = "meshy/processing/rigging"
	meshyConvert1376 = "meshy/processing/convert"
	freeToGLTF1376   = "local/static-glb/to-gltf"
	onTripo1376      = `{"source_task_id":"tripo-1","prompt":"stone"}`
	onMeshy1376      = `{"source_task_id":"model-1","prompt":"stone"}`
)

func pickedStep1376(t *testing.T, mode, tool, capability, model string, quoted generation.OfferingID) *cardRun1361 {
	t.Helper()
	run := pickedCard1361(t, mode, chat.ChoiceStep{Tool: tool, Capability: capability, Model: model}, quoted)
	for _, task := range tripoProcessingTasks(run.processingHarness) {
		run.gateway.tasks[task.ID] = task
	}
	for id, task := range run.gateway.tasks {
		for index := range task.Assets {
			if strings.HasSuffix(string(task.Assets[index].ID), "-glb") {
				task.Assets[index].MediaType = "model/gltf-binary"
			}
		}
		run.gateway.tasks[id] = task
	}
	return run
}

// say runs a call of the turn whose message is the pick: the page sends the
// option's label, own is what the person wrote besides it.
func (run *cardRun1361) say(id, tool, arguments, label, own string) chat.ToolResult {
	run.t.Helper()
	run.scope.OptionLabel = label
	result, _ := run.execute(chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: id, Name: tool, Arguments: []byte(arguments)}, Tool: run.tool(tool), ChoiceScope: run.scope,
		History: []chat.Message{{ID: "user-1", Role: run.app.Chat.Roles.User, Content: "选择：" + label + own}}})
	return result
}

// The reported charge: 15 Meshy credits on the card, 80 Tripo credits taken.
func TestAnUnnamedServiceNeverCostsMoreThanTheCard_1376(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, tool, capability, arguments, label string
		quoted                                   generation.OfferingID
		runs                                     string
	}{
		{"texture", "retexture_model", "retexture", onTripo1376, "用 Tripo 换贴图", meshyTexture1376, tripoTexture1376},
		{"remesh", "process_model", "remesh", `{"step":"remesh","source_task_id":"tripo-1"}`, "用 Tripo 减面",
			meshyRemesh1376, "tripo/geometry/decimate-triangle"},
		{"rigging follows the maker of the model", "process_model", "rigging", `{"step":"rigging","source_task_id":"tripo-1"}`, "绑上骨骼",
			meshyRigging1376, "tripo/processing/rigging"},
		{"a paid conversion on a card that showed the free one", "convert_model_format", "format-conversion",
			`{"source_task_id":"model-1","format":"fbx"}`, "导出 FBX", freeToGLTF1376, meshyConvert1376},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := pickedStep1376(t, "auto", tc.tool, tc.capability, "", tc.quoted)
			result := run.say("call-1", tc.tool, tc.arguments, tc.label, "")
			run.wantRefused(result, "没有扣费")
			// The Agent reads which service the new card has to name.
			if !strings.Contains(result.AgentContent, tc.runs) || strings.Contains(result.AgentContent, "{offering}") {
				t.Fatalf("the correction does not name %s: %s", tc.runs, result.AgentContent)
			}
			// The card that names it shows its price, and one pick runs it.
			run = pickedStep1376(t, "auto", tc.tool, tc.capability, tc.runs, generation.OfferingID(tc.runs))
			run.wantRun(run.say("call-1", tc.tool, tc.arguments, tc.label, ""), generation.OfferingID(tc.runs))
			// The same call replayed is the same run: the kernel accepts one
			// Task per idempotency key.
			run.say("call-1", tc.tool, tc.arguments, tc.label, "")
			for _, submitted := range run.gateway.submitted {
				if submitted.IdempotencyKey != run.gateway.submitted[0].IdempotencyKey || len(run.gateway.frozen) != 1 {
					t.Fatalf("a replay is another run: %+v", run.gateway.submitted)
				}
			}
		})
	}
}

// Nothing else stops: the quoted service, another one that costs no more, a
// free one, and a card without a model as every card stored before #1361.
func TestAnUnnamedServiceWithinTheCardsPriceRuns_1376(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, tool, capability, arguments string
		quoted, runs                      generation.OfferingID
	}{
		{"the quoted texture", "retexture_model", "retexture", onMeshy1376, meshyTexture1376, meshyTexture1376},
		{"the quoted remesh", "process_model", "remesh", `{"step":"remesh","source_task_id":"model-1"}`, meshyRemesh1376, meshyRemesh1376},
		{"the quoted conversion", "convert_model_format", "format-conversion", `{"source_task_id":"model-1","format":"fbx"}`, meshyConvert1376, meshyConvert1376},
		{"another service at the same price", "process_model", "rigging", `{"step":"rigging","source_task_id":"tripo-1"}`,
			"tripo/processing/rigging-v3", "tripo/processing/rigging"},
		{"a free service, whatever the card showed", "convert_model_format", "format-conversion", `{"source_task_id":"model-1","format":"gltf"}`,
			meshyConvert1376, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := pickedStep1376(t, "auto", tc.tool, tc.capability, "", tc.quoted)
			result := run.say("call-1", tc.tool, tc.arguments, "就这么做", "")
			if tc.runs == "" {
				if run.gateway.submitCount != 1 || !strings.HasPrefix(string(run.gateway.frozen[0].OfferingID), "local/") {
					t.Fatalf("result = %+v frozen=%+v; want the free conversion", result, run.gateway.frozen)
				}
				return
			}
			run.wantRun(result, tc.runs)
		})
	}
}

// Where the person reads the real price on an approval card (the strict mode,
// and texturing in the budget mode), the step waits there as before instead of
// being handed back. The budget mode runs a remesh by itself, so it is held to
// the card.
func TestAnUnnamedServiceStillWaitsOnItsApprovalCard_1376(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"manual", "budget"} {
		run := pickedStep1376(t, mode, "retexture_model", "retexture", "", meshyTexture1376)
		result := run.say("call-1", "retexture_model", onTripo1376, "用 Tripo 换贴图", "")
		if run.gateway.submitCount != 0 || len(run.gateway.frozen) != 1 || run.gateway.frozen[0].OfferingID != tripoTexture1376 ||
			strings.Contains(result.AgentContent, correct1361) {
			t.Fatalf("%s: result = %+v submits=%d frozen=%+v; want the approval card of Tripo", mode, result, run.gateway.submitCount, run.gateway.frozen)
		}
	}
	run := pickedStep1376(t, "budget", "process_model", "remesh", "", meshyRemesh1376)
	run.wantRefused(run.say("call-1", "process_model", `{"step":"remesh","source_task_id":"tripo-1"}`, "用 Tripo 减面", ""), correct1361)
}

// The option picked a service. A negation in the option's own words is about
// the work it describes; one the person wrote themselves still counts.
func TestANegationInTheOptionTextDeclinesNothing_1376(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, model, arguments, label, own string
		runs                               bool
	}{
		{"replace the texture of the Meshy model", meshyTexture1376, onMeshy1376, "换掉 Meshy 模型的贴图", "", true},
		{"no rebuild, Tripo directly", tripoTexture1376, onTripo1376, "不用重建直接用 Tripo 换贴图", "", true},
		{"the person declines another service", tripoTexture1376, onTripo1376, "换贴图", "，不要 Meshy", true},
		{"the person declines the picked one", tripoTexture1376, onTripo1376, "换贴图", "。不要用 Tripo", false},
		{"the option names it, the person declines it", tripoTexture1376, onTripo1376, "用 Tripo 换贴图", "。不要用 Tripo", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := pickedStep1376(t, "auto", "retexture_model", "retexture", tc.model, generation.OfferingID(tc.model))
			result := run.say("call-1", "retexture_model", tc.arguments, tc.label, tc.own)
			if tc.runs {
				run.wantRun(result, generation.OfferingID(tc.model))
				return
			}
			if run.gateway.submitCount != 0 || !result.NoSubmission || !strings.Contains(result.Error, "Tripo") {
				t.Fatalf("result = %+v submits=%d; want a refusal", result, run.gateway.submitCount)
			}
		})
	}
	// Typed instead of picked: every word is the person's.
	run := pickedStep1376(t, "auto", "retexture_model", "retexture", "", meshyTexture1376)
	run.scope = &chat.ChoiceScope{}
	typed, _ := run.execute(chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: "call-1", Name: "retexture_model", Arguments: []byte(onMeshy1376)}, Tool: run.tool("retexture_model"),
		History: []chat.Message{{ID: "user-1", Role: run.app.Chat.Roles.User, Content: "换贴图，不要用 Meshy"}}})
	if run.gateway.submitCount != 0 || !typed.NoSubmission || !strings.Contains(typed.Error, "Meshy") {
		t.Fatalf("typed = %+v submits=%d; want a refusal", typed, run.gateway.submitCount)
	}
}

// An option may name a conversion that cannot take the model (a file over its
// size limit). Another free one delivers the format without a second pick; a
// paid one is still handed back.
func TestAConversionMovesOnlyToAFreeService_1376(t *testing.T) {
	t.Parallel()
	const generated = "local/generated-glb/to-gltf"
	picked := func(model generation.OfferingID, refused ...generation.OfferingID) *cardRun1361 {
		run := pickedStep1376(t, "auto", "convert_model_format", "format-conversion", string(model), model)
		validator := &refusingValidator{processingGateway: run.gateway, code: generation.ErrModelInputLimit, refuse: map[generation.OfferingID]bool{}}
		for _, id := range refused {
			validator.refuse[id] = true
		}
		config := run.config
		config.Gateway = validator
		executor, err := generationtool.New(config)
		if err != nil {
			t.Fatal(err)
		}
		run.executor = executor
		return run
	}
	toGLTF, toFBX := `{"source_task_id":"model-1","format":"gltf"}`, `{"source_task_id":"model-1","format":"fbx"}`

	run := picked(freeToGLTF1376)
	run.wantRun(run.say("call-1", "convert_model_format", toGLTF, "导出 glTF", ""), freeToGLTF1376)
	run = picked(freeToGLTF1376, freeToGLTF1376)
	run.wantRun(run.say("call-1", "convert_model_format", toGLTF, "导出 glTF", ""), generated)
	run = picked(meshyConvert1376)
	run.wantRun(run.say("call-1", "convert_model_format", toGLTF, "导出 glTF", ""), generated)
	// A text that names the service still asks before another one runs (#321).
	run = picked(meshyConvert1376)
	if result := run.say("call-1", "convert_model_format", toGLTF, "用 Meshy 导出 glTF", ""); run.gateway.submitCount != 0 || !strings.Contains(result.Error, "Meshy") {
		t.Fatalf("result = %+v submits=%d; want the service question", result, run.gateway.submitCount)
	}

	run = picked(freeToGLTF1376)
	run.wantRefused(run.say("call-1", "convert_model_format", toFBX, "导出 FBX", ""), meshyConvert1376)
}
