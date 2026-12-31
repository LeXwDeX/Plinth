package generationtool_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1367, #1381: a pick never takes a price its card did not show, and a call
// held for its price runs on the first pick of the next card.

const (
	drawGPT1367  = "openai/gpt-image-2/text-to-image"
	gptModel1367 = "gpt-image-2.6-sunburst"
	meshy75x1367 = "meshy-7.5"
)

// clickRuns checks the call that just answered option a. A submitted one cost
// no more than the card showed, in the unit it showed, or shows no cost at all.
// A held one opens the same card again, whose first pick runs the same call at
// exactly the service and price shown. It reports whether the call was held.
func (flow *cardFlow1376) clickRuns(result chat.ToolResult, tool, capability, arguments string, options ...[3]string) (held bool) {
	flow.t.Helper()
	shown := flow.option("a")
	if held = flow.gateway.submitCount == 0; held {
		if len(result.Summary) == 0 {
			flow.t.Fatalf("result = %+v; want a call held for its price", result)
		}
		flow.wantOpen(flow.askAgain(tool, capability, options...))
		shown = flow.option("a")
		result = flow.pick("a", "call-again", arguments)
	}
	if flow.gateway.submitCount != 1 || len(flow.gateway.submitted) != 1 {
		flow.t.Fatalf("held=%v result = %+v submits=%d, card %+v %+v; want one run", held, result, flow.gateway.submitCount, shown, shown.Step)
	}
	ran, found := flow.gateway.product.Get(flow.gateway.frozen[len(flow.gateway.frozen)-1].OfferingID)
	if !found {
		flow.t.Fatal("the service that ran is unknown")
	}
	if ran.NativePricing == nil && !ran.CreditsMetered {
		return held // it shows no cost
	}
	quote := flow.gateway.submittedQuote
	price, card := chat.StepAmount(quote, 0), chat.StepAmount(shown.NativeQuote, shown.EstimatedCredits)
	if price == nil || card == nil || price.Unit != card.Unit || price.Micros > card.Micros {
		flow.t.Fatalf("held=%v ran %s at %+v; the card showed %+v", held, ran.ID, price, card)
	}
	if held && (shown.Step.Capability != string(ran.Capability) || shown.Step.Model != "" && !chat.ModelNameMatches(ran, shown.Step.Model)) {
		flow.t.Fatalf("ran %s; the card's step is %+v", ran.ID, shown.Step)
	}
	return held
}

func argumentsWith1367(arguments, name, value string) string {
	if value == "" {
		return arguments
	}
	return fmt.Sprintf(`%s,%q:%q}`, arguments[:len(arguments)-1], name, value)
}

// withPictures gives the flow's messages this many pictures.
func (flow *cardFlow1376) withPictures(names ...string) {
	flow.t.Helper()
	for _, name := range names {
		flow.pictures = append(flow.pictures, "/api/v1/input-assets/"+name)
	}
	flow.config.References = &fakeReferences{perURL: true}
	flow.rebuild()
}

// saveFour makes the Agent save four pictures with set_params.
func (flow *cardFlow1376) saveFour() {
	flow.t.Helper()
	flow.config.OfferingParameters = func(_, _, offering string) map[string]json.RawMessage {
		if offering != drawGPT1367 {
			return nil
		}
		return map[string]json.RawMessage{"n": json.RawMessage(`4`)}
	}
	flow.config.OfferingParameterStates = func(_, _, _ string) map[string]generationtool.RememberedParameter {
		return map[string]generationtool.RememberedParameter{"n": {Value: json.RawMessage(`4`), Source: "agent"}}
	}
	flow.rebuild()
}

// The session's model changes between the card and the pick: the person locks
// another one, changes the purpose, or the service goes away. A dearer price,
// or one in another unit, is shown first; the same or a lower one is not.
func TestTheDefaultModelChangesAfterTheCard_1367(t *testing.T) {
	t.Parallel()
	lock := func(model string) func(*cardFlow1376) {
		return func(flow *cardFlow1376) {
			flow.options.ExplicitModel3D, flow.picked.ExplicitModel3D = model, model
		}
	}
	purpose := func(id string) func(*cardFlow1376) {
		return func(flow *cardFlow1376) { flow.options, flow.picked = purpose1378(id), purpose1378(id) }
	}
	for _, tc := range []struct {
		name, from, tool, capability string
		change                       func(*cardFlow1376)
		held                         bool
	}{
		{"nothing changes", "web_ar", "create_model_3d", "text-to-3d", func(*cardFlow1376) {}, false},
		{"locked, dearer", "render", "create_model_3d", "text-to-3d", lock("tripo-p2-text"), true},
		{"locked, the same model", "render", "create_model_3d", "text-to-3d", lock(tripoH1378), false},
		{"locked, another unit", "render", "create_model_3d", "text-to-3d", lock(meshy75x1367), true},
		{"locked, another unit, from pictures", "render", "create_model_3d_from_views", "image-to-3d", lock(meshy75x1367), true},
		{"another purpose, dearer", "render", "create_model_3d", "text-to-3d", purpose("game_character"), true},
		{"another purpose, cheaper", "game_character", "create_model_3d", "text-to-3d", purpose("render"), false},
		{"the service went away", "render", "create_model_3d", "text-to-3d", func(flow *cardFlow1376) {
			flow.gateway.unavailable = map[generation.OfferingID]bool{tripoH3x1361: true}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow := newCardFlow1378(t, purpose1378(tc.from))
			if tc.capability == "image-to-3d" {
				flow.withPictures("front", "left")
			}
			options := twoOptions1378("重新生成", "")
			flow.wantOpen(flow.ask(tc.tool, tc.capability, options...))
			tc.change(flow)
			result := flow.pick("a", "call-1", textOnly1361)
			if held := flow.clickRuns(result, tc.tool, tc.capability, textOnly1361, options...); held != tc.held {
				t.Fatalf("held = %v, want %v", held, tc.held)
			}
		})
	}
}

// A service that shows no cost is not held for the number of pictures: the new
// card would show the same. The Agent may repeat the model the option names.
func TestAServiceWithoutAShownCostIsNotHeld_1381(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ model, called string }{{"", ""}, {drawGPT1367, ""}, {drawGPT1367, gptModel1367}} {
		flow := newCardFlow1378(t, imagePurpose1378("icon_prop"))
		options := twoOptions1378("画图标", tc.model)
		flow.wantOpen(flow.ask("refine_image", "text-to-image", options...))
		if option := flow.option("a"); option.CreditsMetered || option.NativeQuote != nil {
			t.Fatalf("option = %+v; want no cost shown", option)
		}
		flow.saveFour()
		arguments := argumentsWith1367(textOnly1361, "model", tc.called)
		if flow.clickRuns(flow.pick("a", "call-1", arguments), "refine_image", "text-to-image", arguments, options...) {
			t.Fatalf("%+v: held; want the first pick to run", tc)
		}
	}
	// The person locks such a service after a card in credits: that number is not
	// its cost, so the next card says so first, and one more click runs it.
	flow := newCardFlow1378(t, imagePurpose1378("model3d_input"))
	redraw := twoOptions1378("重画", "")
	flow.wantOpen(flow.ask("refine_image", "text-to-image", redraw...))
	flow.wantShown("a", "meshy.credit", "4")
	flow.options.ExplicitModelImage, flow.picked.ExplicitModelImage = gptModel1367, gptModel1367
	if !flow.clickRuns(flow.pick("a", "call-1", textOnly1361), "refine_image", "text-to-image", textOnly1361, redraw...) {
		t.Fatal("ran a service without a shown cost on a card that showed one")
	}
	if option := flow.option("a"); option.CreditsMetered || option.NativeQuote != nil {
		t.Fatalf("option = %+v; want no cost shown", option)
	}
	// A card that showed no cost never leads to one unseen.
	flow = newCardFlow1378(t, imagePurpose1378("icon_prop"))
	options := twoOptions1378("画图标", "")
	flow.wantOpen(flow.ask("refine_image", "text-to-image", options...))
	flow.options.ExplicitModelImage, flow.picked.ExplicitModelImage = "nano-banana-3", "nano-banana-3"
	if !flow.clickRuns(flow.pick("a", "call-1", textOnly1361), "refine_image", "text-to-image", textOnly1361, options...) {
		t.Fatal("ran at a price the card did not show")
	}
}

// A service billed in platform credits, on a card that showed no cost: even a
// lower number is shown first, whoever changed the model, and one more pick
// runs it.
func TestAPlatformCreditCostIsShownBeforeItRuns_1367(t *testing.T) {
	t.Parallel()
	const metered, metered2 = "meshy/nano-banana-3/text-to-image", "nano-banana-3"
	for _, tc := range []struct{ name, locked, called string }{{"the person locks it", metered2, ""}, {"the Agent names it", "", metered2}} {
		t.Run(tc.name, func(t *testing.T) {
			flow := newCardFlow1378(t, imagePurpose1378("icon_prop"))
			flow.gateway.parameterFixture = func(offering generation.Offering) generation.Offering {
				if offering.ID == metered {
					offering.NativePricing, offering.CreditsMetered, offering.EstimatedCredits = nil, true, 5
				}
				return offering
			}
			flow.gateway.offering = func(id generation.OfferingID) (generation.Offering, bool) {
				offering, found := flow.gateway.product.Get(id)
				return flow.gateway.parameterFixture(offering), found
			}
			options := twoOptions1378("画图标", "")
			flow.wantOpen(flow.ask("refine_image", "text-to-image", options...))
			if option := flow.option("a"); option.CreditsMetered || option.NativeQuote != nil || option.EstimatedCredits < 5 {
				t.Fatalf("option = %+v; want no cost shown, and a hidden number that would cover 5", option)
			}
			flow.options.ExplicitModelImage, flow.picked.ExplicitModelImage = tc.locked, tc.locked
			arguments := argumentsWith1367(textOnly1361, "model", tc.called)
			flow.wantHeld(flow.pick("a", "call-1", arguments))
			flow.wantOpen(flow.askAgain("refine_image", "text-to-image", options...))
			if option := flow.option("a"); !option.CreditsMetered || option.NativeQuote != nil || option.EstimatedCredits != 5 {
				t.Fatalf("option = %+v; want 5 platform credits shown", option)
			}
			result := flow.pick("a", "call-again", arguments)
			if frozen := flow.gateway.frozen; flow.gateway.submitCount != 1 || frozen[len(frozen)-1].OfferingID != metered {
				t.Fatalf("result = %+v submits=%d; want one run of %s", result, flow.gateway.submitCount, metered)
			}
		})
	}
}

// Every generation model the Agent can call, on a card that names none: held at
// most once, whatever the purpose and the shape of the picture.
func TestAModelTheAgentNamesIsHeldAtMostOnce_1381(t *testing.T) {
	t.Parallel()
	for _, step := range []struct{ tool, capability, arguments string }{
		{"create_model_3d", "text-to-3d", textOnly1361},
		{"refine_image", "text-to-image", textOnly1361},
		{"refine_image", "text-to-image", `{"prompt":"a chair","reference_image_indices":[1]}`},
		{"refine_image", "image-to-image", textOnly1361},
	} {
		held := 0
		for _, purpose := range []chat.TurnOptions{purpose1378("render"), purpose1378("game_character"), imagePurpose1378("model3d_input"), imagePurpose1378("icon_prop")} {
			for _, offering := range newCardFlow1378(t, purpose).gateway.Offerings(generation.Capability(step.capability)) {
				if !offering.Enabled {
					continue
				}
				flow := newCardFlow1378(t, purpose)
				flow.withPictures("front")
				options := twoOptions1378("再来一次", "")
				flow.wantOpen(flow.ask(step.tool, step.capability, options...))
				arguments := argumentsWith1367(step.arguments, "model", offering.ModelID)
				if flow.clickRuns(flow.pick("a", "call-1", arguments), step.tool, step.capability, arguments, options...) {
					held++
				}
			}
		}
		if held == 0 {
			t.Errorf("%+v: no call was held; the case proves nothing", step)
		}
	}
}

// The same for processing steps opened without a service, on every service and
// with a parameter that costs more.
func TestAHeldProcessingStepRunsOnTheNextCard_1381(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ source, tool, capability, arguments, service string }{
		{"tripo-full", "retexture_model", "retexture", `"prompt":"stone"`, hyper3DTexture1376},
		{"tripo-full", "retexture_model", "retexture", `"prompt":"stone"`, tripoTexture1376},
		{"model-1", "retexture_model", "retexture", `"prompt":"stone","resolution":"8k"`, meshyTexture1376},
		{"rodin-1", "retexture_model", "retexture", `"reference_image_indices":[1]`, hyper3DTexture1376},
		{"tripo-full", "process_model", "remesh", `"step":"remesh"`, tripoDecimate1376},
		{"rodin-1", "process_model", "rigging", `"step":"rigging"`, hyper3DRigging1376},
	} {
		t.Run(tc.tool+" "+tc.source+" "+tc.service, func(t *testing.T) {
			// Several models in the session: the service is not certain.
			flow := newCardFlow1378(t, purpose1378("game_prop"))
			options := twoOptions1378("就这么做", "")
			flow.wantHandedBack(flow.ask(tc.tool, tc.capability, options...))
			flow.wantOpen(flow.ask(tc.tool, tc.capability, options...))
			if model := flow.option("a").Step.Model; model != "" {
				t.Fatalf("step.model = %q; want none", model)
			}
			arguments := argumentsWith1367(`{"source_task_id":"`+tc.source+`",`+tc.arguments+`}`, "offering_id", tc.service)
			if !flow.clickRuns(flow.pick("a", "call-1", arguments), tc.tool, tc.capability, arguments, options...) {
				t.Fatal("not held; the case proves nothing")
			}
		})
	}
}

// The held step goes only to an option that means it.
func TestTheHeldStepStaysOffOtherOptions_1381(t *testing.T) {
	t.Parallel()
	const onMeshy = `{"prompt":"a chair","model":"meshy-7.5"}`
	held := func() *cardFlow1376 {
		flow := newCardFlow1378(t, purpose1378("render"))
		flow.wantOpen(flow.ask("create_model_3d", "text-to-3d", twoOptions1378("重新生成", "")...))
		flow.wantHeld(flow.pick("a", "call-1", onMeshy))
		return flow
	}
	// Another option of the card is that step.
	flow := held()
	flow.wantOpen(flow.askAgain("create_model_3d", "text-to-3d", [3]string{"a", "重新生成", ""}, [3]string{"b", "换一家", meshy71x1361}))
	flow.wantShown("a", "tripo.credit", "105")
	if quote := flow.option("b").NativeQuote; quote == nil || quote.Unit != "meshy.credit" {
		t.Fatalf("quote = %+v; want the named model's", quote)
	}
	// The option names another model in its step, or in its text.
	flow = held()
	flow.wantOpen(flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378("重新生成", tripoH3x1361)...))
	flow.wantShown("a", "tripo.credit", "105")
	flow = held()
	if result := flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378("用 Rodin Gen-2.5 重新生成", "")...); result.ChoiceOpened {
		t.Fatalf("result = %+v; want the Agent to write the model", result)
	}
	flow = held()
	flow.wantOpen(flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378("用 Tripo H3.5 重新生成", "")...))
	flow.wantShown("a", "tripo.credit", "105")
	// Its text declines the model that was held, by name or by brand.
	for _, label := range []string{"不用 Meshy 7.5，重新生成", "不要 Meshy，重新生成"} {
		flow = held()
		if flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378(label, "")...).ChoiceOpened {
			flow.wantShown("a", "tripo.credit", "105")
			if model := flow.option("a").Step.Model; model != "" {
				t.Fatalf("%s: step.model = %q; want none", label, model)
			}
		}
	}
	// Its text names another brand, without a full model name: it may ask for that
	// one or only mention it, so the Agent says which before the person sees a
	// card (#1430). The card then shows the model that runs.
	for _, text := range []string{"用 Tripo 重新生成", "重新生成\n继续用 Tripo"} {
		flow = held()
		flow.wantReturned(flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378(text, "")...), meshy75x1367, tripoH1378)
		flow.wantOpen(flow.ask("create_model_3d", "text-to-3d", twoOptions1378(text, tripoH1378)...))
		flow.wantShown("a", "tripo.credit", "105")
	}
	flow = held()
	flow.wantOpen(flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378("用 Meshy 重新生成", "")...))
	flow.wantShown("a", "meshy.credit", "40")
	// The same for a processing service.
	flow = newCardFlow1378(t, chat.TurnOptions{})
	flow.wantHandedBack(flow.ask("retexture_model", "retexture", twoOptions1378("重做贴图", "")...))
	flow.wantOpen(flow.ask("retexture_model", "retexture", twoOptions1378("重做贴图", "")...))
	flow.wantHeld(flow.pick("a", "call-1", `{"source_task_id":"tripo-full","prompt":"stone","offering_id":"`+tripoTexture1376+`"}`))
	if result := flow.askAgain("retexture_model", "retexture", twoOptions1378("不用 Tripo，重做贴图", "")...); result.ChoiceOpened {
		t.Fatalf("result = %+v, option = %+v; want the Agent to choose the service", result, flow.option("a").Step)
	}
}

// Passing a picture moves the step to the session's own edit model. A brand the
// text only mentions does not keep that step off the new card: the same call
// would be held on every pick.
func TestAMentionedBrandDoesNotHoldTheEditAgain_1381(t *testing.T) {
	t.Parallel()
	const edit = `{"prompt":"a chair","reference_image_indices":[1]}`
	flow := newCardFlow1378(t, imagePurpose1378("icon_prop"))
	flow.gateway.unavailable = map[generation.OfferingID]bool{}
	for _, offering := range flow.gateway.Offerings(generation.ImageToImage) {
		flow.gateway.unavailable[offering.ID] = offering.NativePricing == nil
	}
	flow.withPictures("front")
	options := twoOptions1378("重画，风格接近 Seedream 那张", "")
	flow.gateway.unavailable["jimeng/seedream-5-5/image-to-image"] = false
	flow.wantOpen(flow.ask("refine_image", "text-to-image", options...))
	if !flow.clickRuns(flow.pick("a", "call-1", edit), "refine_image", "text-to-image", edit, options...) {
		t.Fatal("not held; the case proves nothing")
	}
}

// A transparent background moves the call to another service (#1315) without the
// Agent naming one. The new card shows that service although the text mentions
// another brand or another option names it: the same call would be held on
// every pick.
func TestAServiceTheParametersPickIsNotHeldAgain_1381(t *testing.T) {
	t.Parallel()
	other := [3]string{"b", "换个模型", gptModel1367}
	for _, capability := range []string{"text-to-image", "image-to-image"} {
		for _, arguments := range []string{`{"prompt":"a chair","background":"transparent"}`,
			`{"prompt":"a chair","reference_image_indices":[1],"background":"transparent"}`} {
			for _, options := range [][][3]string{twoOptions1378("重画，风格接近 Seedream 那张", ""), {{"a", "重画", ""}, other}} {
				flow := newCardFlow1378(t, imagePurpose1378("model3d_input"))
				flow.withPictures("front")
				flow.wantOpen(flow.ask("refine_image", capability, options...))
				if !flow.clickRuns(flow.pick("a", "call-1", arguments), "refine_image", capability, arguments, options...) {
					t.Fatal("not held; the case proves nothing")
				}
			}
		}
	}
}

// The option wrote its model, and the call was held for a parameter saved since.
// On the new card that model stays with the option that writes it: another one,
// keeps the session's own, and one whose text names another brand goes back to
// the Agent (#1430).
func TestAHeldModelTheOptionWroteStaysOffOtherOptions_1381(t *testing.T) {
	t.Parallel()
	for _, arguments := range []string{textOnly1361, argumentsWith1367(textOnly1361, "model", tripoH1378)} {
		held := func() *cardFlow1376 {
			flow := newCardFlow1378(t, purpose1378("game_character"))
			flow.wantOpen(flow.ask("create_model_3d", "text-to-3d", twoOptions1378("重新生成", tripoH1378)...))
			flow.savePivot()
			flow.wantHeld(flow.pick("a", "call-1", arguments))
			return flow
		}
		flow := newCardFlow1378(t, purpose1378("game_character"))
		flow.wantOpen(flow.ask("create_model_3d", "text-to-3d", twoOptions1378("重新生成", "")...))
		own := flow.option("a").NativeQuote
		flow = held()
		flow.wantOpen(flow.askAgain("create_model_3d", "text-to-3d", [3]string{"a", "重新生成", ""}, [3]string{"b", "改原点", tripoH1378}))
		flow.wantShown("a", own.Unit, own.TotalAmount)
		if model := flow.option("a").Step.Model; model != "" {
			t.Fatalf("step.model = %q; want none", model)
		}
		flow = held()
		flow.wantReturned(flow.askAgain("create_model_3d", "text-to-3d", twoOptions1378("用 Meshy 重新生成", "")...), meshy75x1367)
	}
}

// A step that stops on its approval card shows its real price there, in
// whatever unit: the new default model needs no second direction card.
func TestTheApprovalCardShowsTheNewModelsPrice_1367(t *testing.T) {
	t.Parallel()
	step := chat.ChoiceStep{Tool: "create_model_3d", Capability: "text-to-3d"}
	for mode, frozen := range map[string]int{"auto": 0, "manual": 1} {
		run := pickedCard1361(t, mode, step, tripoP2x1361)
		result := run.call("call-1", "create_model_3d", textOnly1361, chat.TurnOptions{ExplicitModel3D: meshy75x1367})
		if held := strings.Contains(result.AgentContent, correct1361); held != (frozen == 0) || run.gateway.submitCount != 0 {
			t.Fatalf("%s: result = %+v submits=%d", mode, result, run.gateway.submitCount)
		}
	}
}
