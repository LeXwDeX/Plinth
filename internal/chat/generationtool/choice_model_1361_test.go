package generationtool_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1361, #1362: the turn that answers a direction card runs the step whose
// price the person saw. These run the shipped tools on the shipped Offerings
// under automatic approval, where a call that passes is submitted at once.

const (
	nano31361     = "meshy/nano-banana-3/"
	meshy71x1361  = "meshy/meshy-7.5/text-to-3d"
	tripoP2x1361  = "tripo/tripo-p2/text-to-3d"
	tripoH3x1361  = "tripo/tripo-h3.5/text-to-3d"
	textOnly1361  = `{"prompt":"a wooden chair"}`
	correct1361   = "按卡上的步骤重新调用一次"
	unchosen1361  = "不在所选范围内"
	noModelText61 = `{"tool":"refine_image","capability":"image-to-image"}`
)

type cardRun1361 struct {
	*processingHarness
	scope *chat.ChoiceScope
}

// pickedCard1361 is the turn after the person picked an option whose step the
// card quoted at the Offering quoted.
func pickedCard1361(t *testing.T, mode string, step chat.ChoiceStep, quoted generation.OfferingID) *cardRun1361 {
	t.Helper()
	h := newProcessingHarness(t, mode, meshyCatalogTasks)
	offering, found := h.gateway.product.Get(quoted)
	if !found {
		t.Fatalf("offering %s is missing", quoted)
	}
	// Without the gateway's picture model the session's own is Meshy Nano Banana 3.
	h.gateway.unavailable = map[generation.OfferingID]bool{
		"gemini/gemini-nano-banana-3/text-to-image": true, "gemini/gemini-nano-banana-3/image-to-image": true}
	// The kernel freezes the quote of the normalized input, which the card's is
	// compared with (#1378).
	h.gateway.normalize = true
	amount := budget.EstimateOffering(offering)
	scope := &chat.ChoiceScope{ChoiceID: "choice-1", OptionID: "redraw", OptionLabel: "重画概念图", Step: &step, Quote: &amount,
		CostHidden: offering.NativePricing == nil && !offering.CreditsMetered}
	for _, kind := range h.app.Chat.Choice.Kinds {
		if kind.ID == "next_step" {
			scope.Refusal, scope.MismatchCorrection = kind.Step.UnchosenRefusal, kind.Step.MismatchCorrection
		}
	}
	return &cardRun1361{processingHarness: h, scope: scope}
}

// showed makes the card's price this many Meshy credits, as a cheaper model's was.
func (run *cardRun1361) showed(credits string) {
	run.t.Helper()
	micros, err := schema.ParseNativeAmount(credits)
	if err != nil {
		run.t.Fatal(err)
	}
	run.scope.Quote = &budget.Amount{Unit: "meshy.credit", Micros: micros}
}

func (run *cardRun1361) call(id, tool, arguments string, options chat.TurnOptions) chat.ToolResult {
	run.t.Helper()
	result, _ := run.execute(chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: id, Name: tool, Arguments: []byte(arguments)}, Tool: run.tool(tool),
		Options: options, ChoiceScope: run.scope})
	return result
}

// wantRun requires exactly one submission, of this Offering.
func (run *cardRun1361) wantRun(result chat.ToolResult, offering generation.OfferingID) {
	run.t.Helper()
	if run.gateway.submitCount != 1 || result.NoSubmission || run.gateway.frozen[len(run.gateway.frozen)-1].OfferingID != offering {
		run.t.Fatalf("result = %+v submits=%d frozen=%+v; want one run of %s", result, run.gateway.submitCount, run.gateway.frozen, offering)
	}
}

// wantRefused requires that nothing was submitted, with this text. A step held
// for its price was frozen to read it (#1378); a frozen step costs nothing.
func (run *cardRun1361) wantRefused(result chat.ToolResult, text string) {
	run.t.Helper()
	if run.gateway.submitCount != 0 || !result.NoSubmission ||
		!strings.Contains(result.AgentContent, text) {
		run.t.Fatalf("result = %+v submits=%d; want no submission and %q", result, run.gateway.submitCount, text)
	}
}

func imageStep1361(capability, model string) chat.ChoiceStep {
	return chat.ChoiceStep{Tool: "refine_image", Capability: capability, Model: model}
}

// The reported case: the option said "redraw" as an edit of the picture, the
// Agent redrew without one, and the person had to pick again.
func TestARedrawRunsWithOrWithoutTheReferencePicture_1362(t *testing.T) {
	t.Parallel()
	run := pickedCard1361(t, "auto", imageStep1361("image-to-image", ""), nano31361+"image-to-image")
	run.wantRun(run.call("call-1", "refine_image", textOnly1361, chat.TurnOptions{}), nano31361+"text-to-image")

	// The same when the option names the model: it stays that model.
	run = pickedCard1361(t, "auto", imageStep1361("image-to-image", "nano-banana-3"), nano31361+"image-to-image")
	run.wantRun(run.call("call-1", "refine_image", textOnly1361, chat.TurnOptions{}), nano31361+"text-to-image")
}

// The session's own picture model is a gateway one without native credits: its
// card shows the estimate, and the other shape at the same estimate runs too.
func TestARedrawOnAGatewayModelRuns_1362(t *testing.T) {
	t.Parallel()
	const gateway = "gemini/gemini-nano-banana-3/"
	run := pickedCard1361(t, "auto", imageStep1361("image-to-image", ""), gateway+"image-to-image")
	run.gateway.unavailable = nil
	run.wantRun(run.call("call-1", "refine_image", textOnly1361, chat.TurnOptions{}), gateway+"text-to-image")
}

// #549 stays: the other shape is no way to a dearer picture, to a second
// model, to another tool or to a 3D step.
func TestTheOtherImageShapeIsNoWayAroundTheCard_1362(t *testing.T) {
	t.Parallel()
	// The card showed 3 credits; the call would run Nano Banana 3 (4).
	run := pickedCard1361(t, "auto", imageStep1361("image-to-image", ""), nano31361+"image-to-image")
	run.showed("3")
	result := run.call("call-1", "refine_image", textOnly1361, chat.TurnOptions{})
	run.wantRefused(result, correct1361)
	if !strings.Contains(result.AgentContent, noModelText61) {
		t.Fatalf("the correction does not show the card's step: %s", result.AgentContent)
	}
	// Another tool that also draws pictures is not the chosen one.
	run = pickedCard1361(t, "auto", imageStep1361("image-to-image", ""), nano31361+"image-to-image")
	run.wantRefused(run.call("call-1", "create_concept_sketch", textOnly1361, chat.TurnOptions{}), unchosen1361)
	// A 3D tool with two shapes keeps the strict rule: their prices differ.
	run = pickedCard1361(t, "auto", chat.ChoiceStep{Tool: "create_model_3d_from_image", Capability: "image-to-3d"}, meshy71x1361)
	run.wantRefused(run.call("call-1", "create_model_3d_from_image", `{"prompt":"a chair","model":"meshy-7.5"}`, chat.TurnOptions{}), correct1361)
}

// A run that waits on its approval card is the one run of the option, in
// whichever shape: a second call raises no second card.
func TestTheOtherImageShapeStillRunsOnce_1362(t *testing.T) {
	t.Parallel()
	run := pickedCard1361(t, "manual", imageStep1361("image-to-image", ""), nano31361+"image-to-image")
	first := run.call("call-1", "refine_image", textOnly1361, chat.TurnOptions{})
	if len(run.gateway.frozen) != 1 || strings.Contains(first.AgentContent, correct1361) {
		t.Fatalf("first call = %+v; want its approval card", first)
	}
	second := run.call("call-2", "refine_image", `{"prompt":"a steel chair"}`, chat.TurnOptions{})
	if len(run.gateway.frozen) != 1 || !strings.Contains(second.AgentContent, unchosen1361) {
		t.Fatalf("second call = %+v frozen=%d; want the #549 refusal", second, len(run.gateway.frozen))
	}
}

// The option said "Meshy 7.5" and the card quoted it: that
// model runs, whether or not the Agent repeats it, and another one does not.
func TestThePickedOptionRunsTheModelItNames_1361(t *testing.T) {
	t.Parallel()
	step := chat.ChoiceStep{Tool: "create_model_3d", Capability: "text-to-3d", Model: "meshy-7.5"}
	// The purpose would recommend Tripo P2: the model of the card wins.
	game := chat.TurnOptions{ProductionBrief: chat.ProductionBrief{"purpose": json.RawMessage(`"game_character"`)}}
	for name, arguments := range map[string]string{
		"the Agent leaves the model out": textOnly1361,
		"the Agent repeats the model":    `{"prompt":"a wooden chair","model":"meshy-7.5"}`,
	} {
		t.Run(name, func(t *testing.T) {
			run := pickedCard1361(t, "auto", step, meshy71x1361)
			run.wantRun(run.call("call-1", "create_model_3d", arguments, game), meshy71x1361)
			// The approval evidence says that the person chose the model.
			if choice := run.gateway.frozen[0].ModelChoice; choice == nil || choice.Source == "default" || choice.Source == "profile" {
				t.Fatalf("model choice = %+v", choice)
			}
		})
	}
	run := pickedCard1361(t, "auto", step, meshy71x1361)
	result := run.call("call-1", "create_model_3d", `{"prompt":"a wooden chair","model":"tripo-p2-text"}`, chat.TurnOptions{})
	run.wantRefused(result, correct1361)
	if !strings.Contains(result.AgentContent, `"model":"meshy-7.5"`) {
		t.Fatalf("the correction does not name the card's model: %s", result.AgentContent)
	}
	// Corrected in the same reply, it runs without asking the person again.
	run.wantRun(run.call("call-2", "create_model_3d", `{"prompt":"a wooden chair","model":"meshy-7.5"}`, chat.TurnOptions{}), meshy71x1361)
}

// A model that went away, or that the person locked out after the card opened,
// is said so; nothing else runs in its place.
func TestThePickedModelIsNeverReplaced_1361(t *testing.T) {
	t.Parallel()
	step := chat.ChoiceStep{Tool: "create_model_3d", Capability: "text-to-3d", Model: "meshy-7.5"}
	run := pickedCard1361(t, "auto", step, meshy71x1361)
	run.gateway.unavailable[meshy71x1361] = true
	run.wantRefused(run.call("call-1", "create_model_3d", textOnly1361, chat.TurnOptions{}), "meshy-7.5")

	run = pickedCard1361(t, "auto", step, meshy71x1361)
	run.wantRefused(run.call("call-1", "create_model_3d", textOnly1361, chat.TurnOptions{ExplicitModel3D: "tripo-p2-text"}), correct1361)
}

// Cards without a model: one stored before the field, or one whose text the
// server could not match. The session's model runs as before; a model the
// Agent names itself runs only within the price the person saw.
func TestAnOptionWithoutAModelKeepsItsPrice_1361(t *testing.T) {
	t.Parallel()
	step := chat.ChoiceStep{Tool: "create_model_3d", Capability: "text-to-3d"}
	run := pickedCard1361(t, "auto", step, tripoP2x1361)
	run.wantRun(run.call("call-1", "create_model_3d", textOnly1361, chat.TurnOptions{}), tripoH3x1361)

	// 110 Tripo credits on the card, Meshy credits in the call: the reported
	// card. The two units do not compare, so the person has to see the price.
	run = pickedCard1361(t, "auto", step, tripoP2x1361)
	run.wantRefused(run.call("call-1", "create_model_3d", `{"prompt":"a chair","model":"meshy-7.5"}`, chat.TurnOptions{}), correct1361)

	image := imageStep1361("text-to-image", "")
	run = pickedCard1361(t, "auto", image, nano31361+"text-to-image")
	run.showed("3")
	run.wantRefused(run.call("call-1", "refine_image", `{"prompt":"a chair","model":"nano-banana-3"}`, chat.TurnOptions{}), correct1361)
	run = pickedCard1361(t, "auto", image, nano31361+"text-to-image")
	run.wantRun(run.call("call-1", "refine_image", `{"prompt":"a chair","model":"nano-banana-3"}`, chat.TurnOptions{}), nano31361+"text-to-image")
}

// A processing tool takes its service as offering_id: the option's one runs
// without a second card asking for the service, and another one is refused.
func TestThePickedOptionRunsTheServiceItNames_1361(t *testing.T) {
	t.Parallel()
	const meshyTexture, tripoTexture = "meshy/processing/retexture", "tripo/processing/texture"
	picked := func(model string) *cardRun1361 {
		run := pickedCard1361(t, "auto", chat.ChoiceStep{Tool: "retexture_model", Capability: "retexture", Model: model}, generation.OfferingID(model))
		for _, task := range tripoProcessingTasks(run.processingHarness) {
			run.gateway.tasks[task.ID] = task
		}
		return run
	}
	const onTripo = `{"source_task_id":"tripo-1","prompt":"stone"}`
	// Left to itself this call runs Meshy; the option said Tripo.
	run := picked(tripoTexture)
	run.wantRun(run.call("call-1", "retexture_model", onTripo, chat.TurnOptions{}), tripoTexture)
	// A model that the option's service cannot take is said so.
	run = picked(tripoTexture)
	run.wantRefused(run.call("call-1", "retexture_model", `{"source_task_id":"model-1","prompt":"stone"}`, chat.TurnOptions{}), "Tripo Texture")
	run = picked(meshyTexture)
	run.wantRefused(run.call("call-1", "retexture_model",
		`{"source_task_id":"tripo-1","prompt":"stone","offering_id":"`+tripoTexture+`"}`, chat.TurnOptions{}), correct1361)
}

// A Catalog written before the correction text keeps the #549 wording.
func TestAMismatchWithoutItsTextUsesTheOldRefusal_1361(t *testing.T) {
	t.Parallel()
	run := pickedCard1361(t, "auto", imageStep1361("image-to-image", ""), nano31361+"image-to-image")
	run.showed("3")
	run.scope.MismatchCorrection = ""
	run.wantRefused(run.call("call-1", "refine_image", textOnly1361, chat.TurnOptions{}), unchosen1361)
}

// The option's text describes the model it works on by its maker. That is no
// request for another service than the one the card priced: the click runs it.
func TestThePickedServiceOutranksABrandInTheOptionText_1361(t *testing.T) {
	t.Parallel()
	const tripoTexture = "tripo/processing/texture"
	run := pickedCard1361(t, "auto", chat.ChoiceStep{Tool: "retexture_model", Capability: "retexture", Model: tripoTexture}, tripoTexture)
	for _, task := range tripoProcessingTasks(run.processingHarness) {
		run.gateway.tasks[task.ID] = task
	}
	result, _ := run.execute(chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: "call-1", Name: "retexture_model", Arguments: []byte(`{"source_task_id":"tripo-1","prompt":"stone"}`)},
		Tool: run.tool("retexture_model"), ChoiceScope: run.scope,
		History: []chat.Message{{ID: "user-1", Role: run.app.Chat.Roles.User, Content: "选择：换成比 Meshy 更细的石头贴图"}}})
	run.wantRun(result, tripoTexture)
}
