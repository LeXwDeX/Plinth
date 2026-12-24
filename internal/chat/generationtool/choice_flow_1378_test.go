package generationtool_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/harness/resolve"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1378: the card shows, and the click is held to, the price of the parameters
// the step runs with, not the price of the service's defaults.

const (
	meshyOn1378 = `{"source_task_id":"model-1","prompt":"stone"}`
	meshy8K1378 = `{"source_task_id":"model-1","prompt":"stone","resolution":"8k"}`
	tripoH1378  = "tripo-v3.1-full"
)

func purpose1378(id string) chat.TurnOptions {
	return chat.TurnOptions{ProductionBrief: chat.ProductionBrief{"purpose": json.RawMessage(`"` + id + `"`)}}
}

// save makes the Agent save quads for the session with set_params, 5 credits
// more on Tripo 3.1.
func (flow *cardFlow1376) saveQuads() {
	flow.t.Helper()
	flow.config.OfferingParameters = func(_, _, offering string) map[string]json.RawMessage {
		if offering != tripoH3x1361 {
			return nil
		}
		return map[string]json.RawMessage{"quad": json.RawMessage(`true`)}
	}
	flow.config.OfferingParameterStates = func(_, _, offering string) map[string]generationtool.RememberedParameter {
		return map[string]generationtool.RememberedParameter{"quad": {Value: json.RawMessage(`true`), Source: "agent"}}
	}
	flow.rebuild()
}

// rebuild applies a changed config.
func (flow *cardFlow1376) rebuild() {
	flow.t.Helper()
	executor, err := generationtool.New(flow.config)
	if err != nil {
		flow.t.Fatal(err)
	}
	executor.SetChoices(flow.repo)
	flow.executor = executor
}

func imagePurpose1378(id string) chat.TurnOptions {
	return chat.TurnOptions{ProductionBrief: chat.ProductionBrief{"image_use": json.RawMessage(`"` + id + `"`)}}
}

func newCardFlow1378(t *testing.T, options chat.TurnOptions) *cardFlow1376 {
	flow := newCardFlow1376(t)
	flow.options, flow.picked = options, options
	return flow
}

func (flow *cardFlow1376) wantShown(id, unit, total string) {
	flow.t.Helper()
	if quote := flow.option(id).NativeQuote; quote == nil || quote.Unit != unit || quote.TotalAmount != total {
		flow.t.Fatalf("option %s shows %+v, want %s %s", id, quote, total, unit)
	}
}

// wantRan requires one submission in all, frozen at this price.
func (flow *cardFlow1376) wantRan(result chat.ToolResult, total string) {
	flow.t.Helper()
	quote := flow.gateway.submittedQuote
	if result.NoSubmission || flow.gateway.submitCount != 1 || quote == nil || quote.TotalAmount != total {
		flow.t.Fatalf("result = %+v submits=%d quote=%+v; want one run at %s", result, flow.gateway.submitCount, quote, total)
	}
}

func (flow *cardFlow1376) wantHeld(result chat.ToolResult) {
	flow.t.Helper()
	if !result.NoSubmission || flow.gateway.submitCount != 0 || !strings.Contains(result.AgentContent, "没有扣费") {
		flow.t.Fatalf("result = %+v submits=%d; want no charge and the reason", result, flow.gateway.submitCount)
	}
}

func twoOptions1378(label, model string) [][3]string {
	return [][3]string{{"a", label, model}, {"b", label + "，换一种", model}}
}

// The reported case, whole: the game purpose keeps the texture at 2K (10
// credits), the Agent asks for 8K (15). Nothing is charged; the new card of the
// same reply shows 15, and one click runs it once.
func TestADearerParameterReopensTheCardAtItsPrice_1378(t *testing.T) {
	for _, model := range []string{"", meshyTexture1376} {
		flow := newCardFlow1378(t, purpose1378("game_prop"))
		flow.options.Selection = []chat.Attachment{{Kind: chat.AttachmentKindModel, TaskID: "model-1"}}
		flow.wantOpen(flow.ask("retexture_model", "retexture", twoOptions1378("重做贴图", model)...))
		flow.wantShown("a", "meshy.credit", "10")
		flow.wantHeld(flow.pick("a", "call-1", meshy8K1378))

		flow.wantOpen(flow.askAgain("retexture_model", "retexture", twoOptions1378("重做 8K 贴图", model)...))
		flow.wantShown("a", "meshy.credit", "15")
		flow.wantRan(flow.pick("a", "call-2", meshy8K1378), "15")
	}
}

// The purpose, the panel and the values the Agent saved for the session are on
// the first card, so the click they already cover is not held.
func TestTheFirstCardCountsTheSessionsParameters_1378(t *testing.T) {
	flow := newCardFlow1378(t, purpose1378("game_prop"))
	flow.options.Selection = []chat.Attachment{{Kind: chat.AttachmentKindModel, TaskID: "model-1"}}
	flow.wantOpen(flow.ask("retexture_model", "retexture", twoOptions1378("重做贴图", "")...))
	flow.wantShown("a", "meshy.credit", "10")
	flow.wantRan(flow.pick("a", "call-1", meshyOn1378), "10")

	// What the Agent saved with set_params, and where: before the card opened,
	// or after the click, a price the person has not read.
	for _, model := range []string{"", tripoH1378} {
		quads := newCardFlow1378(t, purpose1378("render"))
		quads.saveQuads()
		quads.wantOpen(quads.ask("create_model_3d", "text-to-3d", twoOptions1378("重新生成", model)...))
		quads.wantShown("a", "tripo.credit", "95")
		quads.wantRan(quads.pick("a", "call-1", textOnly1361), "95")

		late := newCardFlow1378(t, purpose1378("render"))
		late.wantOpen(late.ask("create_model_3d", "text-to-3d", twoOptions1378("重新生成", model)...))
		late.wantShown("a", "tripo.credit", "90")
		late.saveQuads()
		late.wantHeld(late.pick("a", "call-1", textOnly1361))
		late.wantOpen(late.askAgain("create_model_3d", "text-to-3d", twoOptions1378("重新生成", model)...))
		late.wantShown("a", "tripo.credit", "95")
		late.wantRan(late.pick("a", "call-2", textOnly1361), "95")
	}
}

// No service and no purpose makes a plain click dearer than its own card.
func TestAPlainClickIsNeverHeld_1378(t *testing.T) {
	for tool, capability := range map[string]generation.Capability{"create_model_3d": generation.TextTo3D, "refine_image": generation.TextToImage} {
		for _, purpose := range []string{"", "render", "game_character", "game_prop", "web_ar", "print"} {
			models := []string{""}
			for _, offering := range newCardFlow1378(t, chat.TurnOptions{}).gateway.Offerings(capability) {
				if offering.Enabled {
					models = append(models, offering.ModelID)
				}
			}
			for _, model := range models {
				options := chat.TurnOptions{}
				if purpose != "" {
					options = purpose1378(purpose)
				}
				flow := newCardFlow1378(t, options)
				flow.wantOpen(flow.ask(tool, string(capability), twoOptions1378("重新生成", model)...))
				if result := flow.pick("a", "call-1", textOnly1361); flow.gateway.submitCount != 1 {
					t.Errorf("%s %q %q: result = %+v, card %+v", tool, purpose, model, result, flow.option("a"))
				}
			}
		}
	}
}

// A card of the multiview tool shows the multiview model the tool runs for the
// purpose, or the multiview shape of the model the person locked, not the
// single-picture one of the same capability.
func TestAMultiviewStepShowsTheMultiviewModelsPrice_1378(t *testing.T) {
	for _, purpose := range []string{"", "render", "game_character", "game_prop", "web_ar", "print"} {
		for _, lock := range []string{"", tripoH1378, "tripo-p2", "meshy-7.5", "tripo-v3.1-multiview", "rodin-gen-2.5"} {
			options := chat.TurnOptions{}
			if purpose != "" {
				options = purpose1378(purpose)
			}
			options.ExplicitModel3D = lock
			flow := newCardFlow1378(t, options)
			flow.pictures = []string{"/api/v1/input-assets/front", "/api/v1/input-assets/left"}
			flow.config.References = &fakeReferences{perURL: true}
			flow.rebuild()
			flow.wantOpen(flow.ask("create_model_3d_from_views", "image-to-3d", twoOptions1378("多视图生成", "")...))
			result := flow.pick("a", "call-1", `{"prompt":"a chair"}`)
			shown, ran := flow.option("a").NativeQuote, flow.gateway.submittedQuote
			if flow.gateway.submitCount != 1 || shown == nil || ran == nil || shown.Unit != ran.Unit || shown.TotalAmount != ran.TotalAmount {
				t.Errorf("%q, lock %q: shown %+v, ran %+v, submits=%d, result = %+v", purpose, lock, shown, ran, flow.gateway.submitCount, result)
			}
		}
	}
}

// Cheaper parameters are no reason to ask.
func TestACheaperParameterRuns_1378(t *testing.T) {
	flow := newCardFlow1378(t, chat.TurnOptions{})
	flow.wantOpen(flow.ask("retexture_model", "retexture", twoOptions1378("重做贴图", meshyTexture1376)...))
	flow.wantShown("a", "meshy.credit", "15")
	flow.wantRan(flow.pick("a", "call-1", `{"source_task_id":"model-1","prompt":"stone","resolution":"2k"}`), "10")
}

// A held call prices only what it would have run: another service on the new
// card keeps its own price.
func TestAHeldCallPricesOnlyItsOwnStep_1378(t *testing.T) {
	flow := newCardFlow1378(t, purpose1378("game_prop"))
	flow.wantOpen(flow.ask("retexture_model", "retexture", twoOptions1378("重做贴图", meshyTexture1376)...))
	flow.wantHeld(flow.pick("a", "call-1", meshy8K1378))
	flow.wantOpen(flow.askAgain("retexture_model", "retexture",
		[3]string{"a", "Meshy 8K 贴图", meshyTexture1376}, [3]string{"b", "Tripo 贴图", tripoTexture1376}))
	flow.wantShown("a", "meshy.credit", "15")
	tripo, _ := flow.gateway.product.Get(tripoTexture1376)
	flow.wantShown("b", "tripo.credit", budget.EstimateOffering(tripo).Decimal())
	flow.wantOpen(flow.askAgain("process_model", "remesh", twoOptions1378("减面", meshyRemesh1376)...))
	remesh, _ := flow.gateway.product.Get(meshyRemesh1376)
	if quote := flow.option("a").NativeQuote; quote == nil || quote.TotalAmount != budget.EstimateOffering(remesh).Decimal() {
		t.Fatalf("quote = %+v; want the remesh price", quote)
	}
}

// Once the step has run, the card that follows it prices a new run: the price of
// the call held before it is over.
func TestAHeldPriceEndsWhenTheStepRuns_1378(t *testing.T) {
	flow := newCardFlow1378(t, purpose1378("game_prop"))
	flow.wantOpen(flow.ask("retexture_model", "retexture", twoOptions1378("重做贴图", meshyTexture1376)...))
	flow.wantHeld(flow.pick("a", "call-1", meshy8K1378))
	flow.wantRan(flow.pick("a", "call-2", meshyOn1378), "10")
	flow.wantOpen(flow.askAgain("retexture_model", "retexture", twoOptions1378("再换一种贴图", meshyTexture1376)...))
	flow.wantShown("a", "meshy.credit", "10")
}

// An option that names no model runs the session's own: it does not show the
// price of another provider's model the Agent called, which it would not run.
func TestAnotherModelsHeldPriceNeedsItsName_1378(t *testing.T) {
	flow := newCardFlow1378(t, purpose1378("render"))
	flow.wantOpen(flow.ask("create_model_3d", "text-to-3d", twoOptions1378("重新生成", "")...))
	flow.wantShown("a", "tripo.credit", "90")
	flow.wantHeld(flow.pick("a", "call-1", `{"prompt":"a chair","model":"meshy-7.5"}`))
	flow.wantOpen(flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378("重新生成", "")...))
	flow.wantShown("a", "tripo.credit", "90")
	flow.wantOpen(flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378("重新生成", "meshy-7.5")...))
	if quote := flow.option("a").NativeQuote; quote == nil || quote.Unit != "meshy.credit" {
		t.Fatalf("quote = %+v; want the named model's own price", quote)
	}
	// The same card again does not stay closed: the call the correction asks
	// for, without a model, runs at the price shown.
	flow.wantOpen(flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378("重新生成", "")...))
	flow.wantRan(flow.pick("a", "call-2", textOnly1361), "90")
}

// That call does not hide the price of an earlier one the option does run.
func TestAnotherModelsHeldPriceKeepsTheEarlierOne_1378(t *testing.T) {
	flow := newCardFlow1378(t, purpose1378("render"))
	flow.wantOpen(flow.ask("create_model_3d", "text-to-3d", twoOptions1378("重新生成", "")...))
	flow.saveQuads()
	flow.wantHeld(flow.pick("a", "call-1", textOnly1361))
	flow.config.OfferingParameters, flow.config.OfferingParameterStates = nil, nil
	flow.rebuild()
	flow.wantHeld(flow.pick("a", "call-2", `{"prompt":"a chair","model":"meshy-7.5"}`))
	flow.wantOpen(flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378("重新生成", "")...))
	flow.wantShown("a", "tripo.credit", "95")
}

// The purpose draws on a service with native prices; a transparent background
// moves an edit to one without (#1315). A call with a picture on an option
// without one is held once: the new card shows the edit and its price, and the
// same call then runs. A card that offers both shapes keeps each as written.
func TestAHeldEditIsNotHeldAgain_1378(t *testing.T) {
	const edit = `{"prompt":"a chair","reference_image_indices":[1],"background":"transparent"}`
	held := func() *cardFlow1376 {
		flow := newCardFlow1378(t, imagePurpose1378("model3d_input"))
		flow.pictures = []string{"/api/v1/input-assets/front"}
		flow.config.References = &fakeReferences{perURL: true}
		flow.rebuild()
		flow.wantOpen(flow.ask("refine_image", "text-to-image", twoOptions1378("重画", "")...))
		flow.wantShown("a", "meshy.credit", "9")
		flow.wantHeld(flow.pick("a", "call-1", edit))
		return flow
	}
	flow := held()
	flow.wantOpen(flow.askAgain("refine_image", "text-to-image", twoOptions1378("重画", "")...))
	if option := flow.option("a"); option.Step.Capability != "image-to-image" || option.NativeQuote != nil || option.EstimatedCredits != 6 {
		t.Fatalf("option = %+v, step = %+v; want the edit at its price", option, option.Step)
	}
	if result := flow.pick("a", "call-2", edit); flow.gateway.submitCount != 1 {
		t.Fatalf("result = %+v; want one run", result)
	}

	flow = held()
	flow.bothShapes = true
	flow.wantOpen(flow.askAgain("refine_image", "text-to-image", twoOptions1378("重画", "")...))
	if step := flow.option("a").Step; step.Capability != "text-to-image" {
		t.Fatalf("step = %+v; want the new picture, the other option is the edit", step)
	}
	flow.wantShown("a", "meshy.credit", "9")
	flow.pictures = nil
	flow.wantRan(flow.pick("a", "call-2", textOnly1361), "9")
}

// Four pictures of one prompt cost four times one: saved before the card opened
// they are on it, saved after the click they are held once.
func TestTheNumberOfPicturesCounts_1378(t *testing.T) {
	four := func(flow *cardFlow1376) {
		flow.config.OfferingParameters = func(_, _, offering string) map[string]json.RawMessage {
			if offering != "openai/gpt-image-2/text-to-image" {
				return nil
			}
			return map[string]json.RawMessage{"n": json.RawMessage(`4`)}
		}
		flow.config.OfferingParameterStates = func(_, _, offering string) map[string]generationtool.RememberedParameter {
			return map[string]generationtool.RememberedParameter{"n": {Value: json.RawMessage(`4`), Source: "agent"}}
		}
		flow.rebuild()
	}
	for _, before := range []bool{true, false} {
		flow := newCardFlow1378(t, imagePurpose1378("icon_prop"))
		if before {
			four(flow)
		}
		flow.wantOpen(flow.ask("refine_image", "text-to-image", twoOptions1378("画图标", "")...))
		if !before {
			if shown := flow.option("a").EstimatedCredits; shown != 6 {
				t.Fatalf("shows %d; want one picture", shown)
			}
			four(flow)
			flow.wantHeld(flow.pick("a", "call-1", textOnly1361))
			flow.wantOpen(flow.askAgain("refine_image", "text-to-image", twoOptions1378("画四张图标", "")...))
		}
		if shown := flow.option("a").EstimatedCredits; shown != 24 {
			t.Fatalf("shows %d; want four pictures", shown)
		}
		if result := flow.pick("a", "call-2", textOnly1361); flow.gateway.submitCount != 1 {
			t.Fatalf("before=%v: result = %+v; want one run", before, result)
		}
	}
}

// The person locks a dearer model after the card opened: held once, and the new
// card shows that model's price.
func TestALockAfterTheCardIsHeldOnce_1378(t *testing.T) {
	flow := newCardFlow1378(t, purpose1378("web_ar"))
	flow.pictures = []string{"/api/v1/input-assets/front", "/api/v1/input-assets/left"}
	flow.config.References = &fakeReferences{perURL: true}
	flow.rebuild()
	flow.wantOpen(flow.ask("create_model_3d_from_views", "image-to-3d", twoOptions1378("多视图生成", "")...))
	flow.wantShown("a", "tripo.credit", "90")
	flow.options.ExplicitModel3D, flow.picked.ExplicitModel3D = "tripo-p2", "tripo-p2"
	flow.wantHeld(flow.pick("a", "call-1", textOnly1361))
	flow.wantOpen(flow.askAgain("create_model_3d_from_views", "image-to-3d", twoOptions1378("多视图生成", "")...))
	flow.wantShown("a", "tripo.credit", "110")
	flow.wantRan(flow.pick("a", "call-2", textOnly1361), "110")
}

// The approved plan is the consent: a step it lists runs though the card showed
// less. Without a plan the same call is held.
func TestAnApprovedPlanCoversTheDearerStep_1378(t *testing.T) {
	low := budget.Legacy(5)
	scope := &chat.ChoiceScope{ChoiceID: "choice-1", OptionID: "a", OptionLabel: "重画",
		Step: &chat.ChoiceStep{Tool: "refine_image", Capability: "text-to-image"}, Quote: &low, Refusal: "refused", MismatchCorrection: "mismatch"}
	planned, command, gateway, repo := budgetHarness(t, "refine_image", "text-to-image")
	createActiveBudgetPlan(t, repo, "pb-run", 15, "text-to-image")
	command.ChoiceScope = scope
	if result := executeBudgetCall(t, planned, command, "call-a"); result.NoSubmission || gateway.submitCount != 1 {
		t.Fatalf("result = %+v submits=%d; want the planned step to run", result, gateway.submitCount)
	}
	unplanned, command, gateway, _ := policyHarness(t, sessionMode{mode: "auto"}, "refine_image", "text-to-image")
	command.ChoiceScope = scope
	if result := executeBudgetCall(t, unplanned, command, "call-a"); !result.NoSubmission || gateway.submitCount != 0 || result.AgentContent != "mismatch" {
		t.Fatalf("result = %+v submits=%d; want the correction", result, gateway.submitCount)
	}
}

// An option that switches to a function opens its empty panel: the held call's
// parameters are not in it.
func TestASwitchOptionIgnoresTheHeldPrice_1378(t *testing.T) {
	ask := func(held ...chat.ToolCall) *cardFlow1376 {
		flow := newCardFlow1378(t, purpose1378("game_prop"))
		arguments := chat.AskChoiceArguments{Kind: "next_step"}
		for _, id := range []string{"a", "b"} {
			arguments.Options = append(arguments.Options, chat.ChoiceOptionInput{ID: id, Label: "切换到换贴图 " + id,
				Action: &chat.ChoiceAction{Type: catalog.ChoiceActionSwitchOperation, OperationID: "retexture"}})
		}
		result, err := flow.card.AskChoice(t.Context(), chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
			Call: agents.ToolCall{ID: "ask-1", Name: "ask_choice", Arguments: json.RawMessage(`{}`)}, EarlierCalls: held, Options: flow.options}, flow.kind(), arguments)
		if err != nil {
			t.Fatal(err)
		}
		flow.wantOpen(result)
		return flow
	}
	want := ask().option("a").NativeQuote
	dear := chat.HeldStepSummary(chat.HeldStep{Capability: "retexture", OfferingID: tripoTexture1376,
		NativeQuote: &schema.NativeQuote{Version: 1, Unit: want.Unit, UnitLabel: want.UnitLabel, BaseAmount: "500", ExtraAmount: "0", TotalAmount: "500"}})
	ask(chat.ToolCall{ID: "call-1", Name: "retexture_model", Summary: dear}).wantShown("a", want.Unit, want.TotalAmount)
}

// Where the step stops on its approval card the person reads the real price
// there, so the parameters need no second card. A model the Agent switched to
// itself is still not what was picked.
func TestAnApprovalCardAlreadyShowsThePrice_1378(t *testing.T) {
	texture := chat.ChoiceStep{Tool: "retexture_model", Capability: "retexture", Model: meshyTexture1376}
	low := budget.Amount{Unit: "meshy.credit", Micros: 10_000_000}
	for mode, frozen := range map[string]int{"auto": 0, "manual": 1} {
		run := pickedCard1361(t, mode, texture, meshyTexture1376)
		run.scope.Quote = &low
		result := run.call("call-1", "retexture_model", meshy8K1378, chat.TurnOptions{})
		if held := strings.Contains(result.AgentContent, correct1361); held != (frozen == 0) || run.gateway.submitCount != 0 {
			t.Fatalf("%s: result = %+v submits=%d", mode, result, run.gateway.submitCount)
		}
	}
	run := pickedCard1361(t, "manual", imageStep1361("text-to-image", ""), nano2x1361+"text-to-image")
	result := run.call("call-1", "refine_image", `{"prompt":"a chair","model":"nano-banana-pro"}`, chat.TurnOptions{})
	if !result.NoSubmission || !strings.Contains(result.AgentContent, correct1361) {
		t.Fatalf("result = %+v; want the correction", result)
	}
}

// A fixed function runs with what the person set in its panel: the card counts
// it, and an option that switched to the function is held to the panel's price.
func TestAFixedFunctionIsPricedWithItsPanel_1378(t *testing.T) {
	flow := newCardFlow1378(t, chat.TurnOptions{})
	fixed := func(resolution string) *resolve.Snapshot {
		return &resolve.Snapshot{Selection: harness.Selection{OperationID: "retexture", OfferingID: meshyTexture1376},
			Input: map[string]json.RawMessage{"texture_resolution": json.RawMessage(`"` + resolution + `"`)}}
	}
	flow.options.Harness = fixed("2k")
	flow.wantOpen(flow.ask("retexture_model", "retexture", twoOptions1378("重做贴图", "")...))
	flow.wantShown("a", "meshy.credit", "10")

	for _, tc := range []struct {
		name     string
		switches bool
		runs     bool
	}{{"the card's own function", false, false}, {"switched by the option", true, true}} {
		h, command := activeHarness(t)
		low := budget.Amount{Unit: "meshy.credit", Micros: 10_000_000}
		command.ChoiceScope = &chat.ChoiceScope{ChoiceID: "choice-1", OptionID: "texture", OptionLabel: "换贴图",
			Step: &chat.ChoiceStep{Tool: "retexture_model", Capability: "retexture"}, Quote: &low,
			SwitchesFunction: tc.switches, Refusal: "refused", MismatchCorrection: "mismatch"}
		result, err := h.executor.Execute(t.Context(), command, nil)
		if ran := len(h.gateway.submitted) == 1; err != nil || ran != tc.runs || result.NoSubmission == tc.runs {
			t.Errorf("%s: result = %+v %v submits=%d; want run=%v", tc.name, result, err, len(h.gateway.submitted), tc.runs)
		}
	}
}
