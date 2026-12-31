package generationtool_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/harness/resolve"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// wantReturned requires a card handed back to the Agent after an earlier one was
// answered.
func (flow *cardFlow1376) wantReturned(result chat.ToolResult, names ...string) {
	flow.t.Helper()
	if result.ChoiceOpened || !result.NotFailure || !strings.Contains(result.Error, "用户没有看到它") {
		flow.t.Fatalf("result = %+v; want the card handed back to the Agent", result)
	}
	for _, name := range names {
		if !strings.Contains(result.Error, name) {
			flow.t.Fatalf("the correction does not say %q: %s", name, result.Error)
		}
	}
}

// #1430: the call was held for its price, and the card opened again names no
// model but mentions another brand. The person sees one more card, whose first
// pick runs: the Agent writes the model, or repeats the card unchanged to say
// that the brand is only mentioned.
func TestAMentionedBrandAsksForTheModelOnce_1430(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, tool, capability, arguments, label, model, unit, total string }{
		{"a new model", "create_model_3d", "text-to-3d", `{"prompt":"a chair","model":"meshy-7.5"}`,
			"重新生成，风格接近 Tripo 那张", meshy75x1367, "meshy.credit", "40"},
		{"a texture", "retexture_model", "retexture", `{"source_task_id":"tripo-full","prompt":"stone","offering_id":"` + tripoTexture1376 + `"}`,
			"重做贴图，质感接近 Meshy 那张", tripoTexture1376, "tripo.credit", ""},
	} {
		for _, written := range []string{"", tc.model} {
			t.Run(tc.name+" "+written, func(t *testing.T) {
				flow := newCardFlow1378(t, purpose1378("render"))
				first := twoOptions1378("就这么做", "")
				if result := flow.ask(tc.tool, tc.capability, first...); !result.ChoiceOpened {
					flow.wantOpen(flow.ask(tc.tool, tc.capability, first...))
				}
				flow.wantHeld(flow.pick("a", "call-1", tc.arguments))
				flow.wantReturned(flow.askAgain(tc.tool, tc.capability, twoOptions1378(tc.label, "")...), tc.model)
				flow.wantOpen(flow.ask(tc.tool, tc.capability, twoOptions1378(tc.label, written)...))
				if step := flow.option("a").Step; step.Model != tc.model {
					t.Fatalf("step = %+v; want %s", step, tc.model)
				}
				if tc.total != "" {
					flow.wantShown("a", tc.unit, tc.total)
				}
				shown := flow.option("a").NativeQuote
				flow.wantRan(flow.pick("a", "call-2", tc.arguments), shown.TotalAmount)
			})
		}
	}
}

// Three services can run the step: the card quotes one, the call was held on
// another and the text mentions the third. The correction lists the held one
// too, not only the mentioned one, and one only the description names.
func TestTheHeldServiceIsListedBesideAMentionedThird_1430(t *testing.T) {
	t.Parallel()
	const hyper3DTexture = "hyper3d/texture/local-model"
	for _, tc := range []struct{ held, brand, description, mentioned string }{
		{hyper3DTexture, "Tripo", "", tripoTexture1376},
		{tripoTexture1376, "Hyper3D", "", hyper3DTexture},
		{hyper3DTexture, "Meshy", "比 Tripo 那张更细", tripoTexture1376},
	} {
		flow := newCardFlow1378(t, purpose1378("render"))
		flow.calls = []chat.ToolCall{{ID: "call-1", Name: "retexture_model", Summary: chat.HeldStepSummary(chat.HeldStep{
			Capability: generation.Capability("retexture"), OfferingID: generation.OfferingID(tc.held), NamesModel: true,
			NativeQuote: &schema.NativeQuote{Version: 1, Unit: "test.credit", BaseAmount: "99", ExtraAmount: "0", TotalAmount: "99"}})}}
		label := "重做贴图，质感接近 " + tc.brand + " 那张"
		flow.wantReturned(flow.ask("retexture_model", "retexture",
			[3]string{"a", label + "\n" + tc.description, ""}, [3]string{"b", label + "，换一种\n" + tc.description, ""}), tc.held, tc.mentioned)
	}
}

// After a switch_operation option was picked, the turn runs with that function
// fixed. A call held there cannot reopen the card with the same switch: the
// Agent is told before the person sees it, and the option without the action
// shows the held price.
func TestAHeldCallCannotReopenTheSameSwitch_1430(t *testing.T) {
	t.Parallel()
	flow := newCardFlow1378(t, purpose1378("game_prop"))
	flow.options.Harness = &resolve.Snapshot{Selection: harness.Selection{OperationID: "retexture", OfferingID: meshyTexture1376,
		EnabledOperations: []string{"retexture", "remesh"}}, Input: map[string]json.RawMessage{"texture_resolution": json.RawMessage(`"2k"`)}}
	held := []chat.ToolCall{{ID: "call-1", Name: "retexture_model", Summary: chat.HeldStepSummary(chat.HeldStep{
		Capability: generation.Capability("retexture"), OfferingID: meshyTexture1376,
		NativeQuote: &schema.NativeQuote{Version: 1, Unit: "meshy.credit", BaseAmount: "15", ExtraAmount: "0", TotalAmount: "15"}})}}
	reopen := func(option func(id string) chat.ChoiceOptionInput) chat.ToolResult {
		result, err := flow.card.AskChoice(t.Context(), chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
			Call:         agents.ToolCall{ID: "ask-1", Name: "ask_choice", Arguments: json.RawMessage(`{}`)},
			EarlierCalls: held, Options: flow.options}, flow.kind(),
			chat.AskChoiceArguments{Kind: "next_step", Options: []chat.ChoiceOptionInput{option("a"), option("b")}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	result := reopen(func(id string) chat.ChoiceOptionInput {
		return chat.ChoiceOptionInput{ID: id, Label: "切换到换贴图 " + id,
			Action: &chat.ChoiceAction{Type: catalog.ChoiceActionSwitchOperation, OperationID: "retexture"}}
	})
	if result.ChoiceOpened || !strings.Contains(result.Error, "switch_operation needs an operation_id") {
		t.Fatalf("result = %+v; want the switch refused", result)
	}
	flow.wantOpen(reopen(func(id string) chat.ChoiceOptionInput {
		return chat.ChoiceOptionInput{ID: id, Label: "换 8K 贴图 " + id, Steps: []chat.ChoiceStep{{Tool: "retexture_model", Capability: "retexture"}}}
	}))
	flow.wantShown("a", "meshy.credit", "15")
}
