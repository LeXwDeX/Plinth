package chat

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func priced1361(id, model string, capability generation.Capability, unit, amount string) generation.Offering {
	return generation.Offering{ID: generation.OfferingID(id), ProviderID: "vendor", ModelID: model, ModelName: model,
		Capability: capability, Enabled: true, CreditsMetered: true,
		NativePricing: &schema.NativePricing{Version: 1, Unit: unit, UnitLabel: unit, BaseAmount: amount}}
}

// What a card-answer turn may run (#549, #1361, #1362): the option's tool, its
// model, and nothing dearer than the card.
func TestChoiceScopeCoversWhatTheCardShowed_1361(t *testing.T) {
	const edit, draw = generation.ImageToImage, generation.TextToImage
	nine := budget.Amount{Unit: "meshy.credit", Micros: 9_000_000}
	image := func(capability, model string) *ChoiceStep {
		return &ChoiceStep{Tool: "refine_image", Capability: capability, Model: model}
	}
	at := func(capability generation.Capability, unit, amount string) generation.Offering {
		return priced1361("vendor/pro/"+string(capability), "pro", capability, unit, amount)
	}
	for _, tc := range []struct {
		name     string
		step     *ChoiceStep
		quote    *budget.Amount
		tool     string
		offering generation.Offering
		want     bool
	}{
		{"an edit drawn without its picture", image("image-to-image", ""), &nine, "refine_image", at(draw, "meshy.credit", "9"), true},
		{"a new picture drawn from one", image("text-to-image", ""), &nine, "refine_image", at(edit, "meshy.credit", "9"), true},
		{"the other shape is cheaper", image("image-to-image", ""), &nine, "refine_image", at(draw, "meshy.credit", "6"), true},
		{"the other shape is dearer", image("image-to-image", ""), &nine, "refine_image", at(draw, "meshy.credit", "10"), false},
		{"the other shape in another unit", image("image-to-image", ""), &nine, "refine_image", at(draw, "tripo.credit", "1"), false},
		{"the other shape and no known price", image("image-to-image", ""), nil, "refine_image", at(draw, "meshy.credit", "9"), false},
		{"the other shape on the option's model", image("image-to-image", "pro"), &nine, "refine_image", at(draw, "meshy.credit", "9"), true},
		{"the other shape on another model", image("image-to-image", "lite"), &nine, "refine_image", at(draw, "meshy.credit", "9"), false},
		{"another tool", image("image-to-image", ""), &nine, "create_concept_sketch", at(edit, "meshy.credit", "9"), false},
		{"a 3D step's other shape", &ChoiceStep{Tool: "create", Capability: "image-to-3d"}, &nine, "create",
			at(generation.TextTo3D, "meshy.credit", "1"), false},
		{"another processing step", &ChoiceStep{Tool: "process_model", Capability: "remesh"}, &nine, "process_model",
			at("resize", "meshy.credit", "1"), false},
		{"the option's model", image("image-to-image", "pro"), &nine, "refine_image", at(edit, "meshy.credit", "9"), true},
		{"the option's model became dearer", image("image-to-image", "pro"), &nine, "refine_image", at(edit, "meshy.credit", "10"), false},
		{"another model at a lower price", image("image-to-image", "lite"), &nine, "refine_image", at(edit, "meshy.credit", "1"), false},
		{"no model anywhere and another unit (#1367)", image("image-to-image", ""), &nine, "refine_image", at(edit, "tripo.credit", "50"), false},
		{"no model anywhere and dearer (#1378)", image("image-to-image", ""), &nine, "refine_image", at(edit, "meshy.credit", "10"), false},
		{"no model anywhere and no known price", image("image-to-image", ""), nil, "refine_image", at(edit, "meshy.credit", "10"), false},
		{"an option without a step", nil, nil, "refine_image", at(edit, "meshy.credit", "1"), false},
	} {
		scope := &ChoiceScope{Step: tc.step, Quote: tc.quote}
		if got := scope.Covers(tc.tool, tc.offering.Capability, tc.offering) &&
			scope.CoversPrice(budget.EstimateOffering(tc.offering)); got != tc.want {
			t.Errorf("%s: covers = %v, want %v", tc.name, got, tc.want)
		}
	}
	var unscoped *ChoiceScope
	if !unscoped.Covers("any", draw, at(draw, "meshy.credit", "99")) ||
		!unscoped.CoversPrice(budget.Amount{Unit: "meshy.credit", Micros: 99_000_000}) || unscoped.ModelFor("any", draw) != "" {
		t.Error("a turn without a scope is limited")
	}
}

// The scope of the answer turn carries the price and the model of the stored
// card, native or historical, and the correction of its kind.
func TestTurnChoiceScopeCarriesTheCardsModelAndPrice_1361(t *testing.T) {
	application := suspendTestSchema()
	application.Choice.Kinds = []catalog.ChatChoiceKindSchema{{ID: "next_step", OptionSource: "agent",
		Step: &catalog.ChatChoiceStepSchema{OneStepRefusal: "x", UnchosenRefusal: "y", MismatchCorrection: "z {step}"}}}
	service := newChatServiceForInternal(t)
	service.repository = choicePromptRepository{}
	option := ChoiceOption{ID: "a", Label: "换 Meshy 7.5", Step: &ChoiceStep{Tool: "create", Capability: "text-to-3d", Model: "meshy-7.5"},
		CreditsMetered: true, NativeQuote: &schema.NativeQuote{Unit: "meshy.credit", UnitLabel: "Meshy credits", TotalAmount: "30"}}
	scopeOf := func(option ChoiceOption) *ChoiceScope {
		service.SetChoices(fixedChoices{choices: []Choice{{ID: "choice-1", Kind: "next_step", State: ChoiceAnswered,
			Options: []ChoiceOption{option}, AnswerOptionID: option.ID, AnswerSource: ChoiceAnsweredOnCard, AnswerMessageID: "user-1"}}}, 20)
		return (&Orchestrator{schema: application, service: service}).turnChoiceScope(context.Background(), "owner", "session",
			[]Message{{ID: "user-1", Role: application.Roles.User}})
	}
	scope := scopeOf(option)
	if scope == nil || scope.Step.Model != "meshy-7.5" || scope.Quote == nil || scope.Quote.Unit != "meshy.credit" ||
		scope.Quote.Micros != 30_000_000 || scope.SwitchesFunction {
		t.Fatalf("scope = %+v", scope)
	}
	if got := scope.MismatchFor("create", "", nil); got != `z {"tool":"create","capability":"text-to-3d","model":"meshy-7.5"}` {
		t.Fatalf("correction = %q", got)
	}
	option.Action = &ChoiceAction{Type: catalog.ChoiceActionSwitchOperation, OperationID: "create"}
	if !scopeOf(option).SwitchesFunction {
		t.Fatal("the scope lost the switch of the function")
	}
	option.NativeQuote, option.EstimatedCredits = nil, 6
	if scope := scopeOf(option); scope.Quote == nil || scope.Quote.Unit != budget.LegacyUnit || scope.Quote.Micros != 6_000_000 {
		t.Fatalf("historical price = %+v", scope.Quote)
	}
}

// The option texts of the reported cards against the shipped model names.
func TestAnOptionTextThatNamesAnotherModel_1361(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{productionPlans: &ProductionPlanPolicy{
		Offerings: func() []generation.Offering { return product.List("") },
		StepModels: func(tool, capability string) []string {
			if tool == "process_model" {
				return []string{"meshy/processing/remesh"}
			}
			var models []string
			for _, offering := range product.List(generation.Capability(capability)) {
				models = append(models, offering.ModelID)
			}
			return models
		},
	}}
	for _, tc := range []struct {
		text, tool string
		quoted     generation.OfferingID
		want       bool
	}{
		{"换 Meshy 7.5 出高细节版\n消耗 30 Meshy credits", "create", "tripo/tripo-p2/image-to-3d", true},
		{"换 Meshy T2.5 智能拓扑再试一次", "create", "tripo/tripo-p2/image-to-3d", true},
		{"用 Rodin Gen-2.5 文生 3D 另出一版", "create", "tripo/tripo-v3.1-full/text-to-3d", true},
		{"Switch to rodin gen 2.5", "create", "tripo/tripo-v3.1-full/text-to-3d", true},
		{"豆包 Seedream 5.5 重画正面图", "refine_image", "meshy/nano-banana-3/image-to-image", true},
		{"改用 meshy-7.5 重做", "create", "tripo/tripo-p2/image-to-3d", true}, // a hyphen reads as a space
		// The model that is quoted, in any of its shapes, is not another one.
		{"继续用 Tripo P2 出一版", "create", "tripo/tripo-p2/image-to-3d", false},
		{"用 Meshy 7.5 多视图重做", "create", "meshy/meshy-7.5/image-to-3d", false},
		// Two providers sell Nano Banana 3 (#1471): the full name, the model ID or
		// the provider next to the title says which one, the shared title does not.
		{"换成 Nano Banana 3 (Meshy) 重画", "refine_image", "gemini/gemini-nano-banana-3/image-to-image", true},
		{"换成 Nano Banana 3（Meshy）重画", "refine_image", "gemini/gemini-nano-banana-3/image-to-image", true},
		{"改用 Meshy 的 Nano Banana 3 重画", "refine_image", "gemini/gemini-nano-banana-3/image-to-image", true},
		{"Redraw with Meshy Nano Banana 3", "refine_image", "gemini/gemini-nano-banana-3/image-to-image", true},
		{"Redraw with Meshy's Nano Banana 3", "refine_image", "gemini/gemini-nano-banana-3/image-to-image", true},
		{"改用 Gemini Nano Banana 3 重画", "refine_image", "meshy/nano-banana-3/image-to-image", true},
		{"改用 gemini-nano-banana-3 重画", "refine_image", "meshy/nano-banana-3/image-to-image", true},
		{"换成 Nano Banana 3 (最新) 重画", "refine_image", "meshy/nano-banana-3/image-to-image", true},
		{"继续用 Nano Banana 3（Meshy）重画", "refine_image", "meshy/nano-banana-3/image-to-image", false},
		{"继续用 gemini-nano-banana-3 重画", "refine_image", "gemini/gemini-nano-banana-3/image-to-image", false},
		{"用 Nano Banana 3 重画，再用 Meshy 做成 3D", "refine_image", "gemini/gemini-nano-banana-3/image-to-image", false},
		{"继续用 Nano Banana 3 重画", "refine_image", "gemini/gemini-nano-banana-3/image-to-image", false},
		{"继续用 Nano Banana 3 重画", "refine_image", "meshy/nano-banana-3/image-to-image", false},
		{"换成 Nano Banana 3 重画", "refine_image", "openai/gpt-image-2/image-to-image", true},
		// No model, a bare brand, or a longer name.
		{"重画概念图，不参考前两张", "refine_image", "meshy/nano-banana-3/image-to-image", false},
		{"换 Meshy 再出一版", "create", "tripo/tripo-p2/image-to-3d", false},
		{"Meshy 7.52 beta", "create", "tripo/tripo-p2/image-to-3d", false},
		// Not one of the services this tool takes.
		{"用 Tripo Retopology Triangle 减面", "process_model", "meshy/processing/remesh", false},
	} {
		offering, found := product.Get(tc.quoted)
		if !found {
			t.Fatalf("offering %s is missing", tc.quoted)
		}
		quote := choiceStepQuote{step: &ChoiceStep{Tool: tc.tool, Capability: string(offering.Capability)}, offering: offering}
		if got := len(service.otherModelsInChoiceText(quote, nil, tc.text)) > 0; got != tc.want {
			t.Errorf("%q at %s = %v, want %v", tc.text, tc.quoted, got, tc.want)
		}
		quote.step.Model = "named"
		if len(service.otherModelsInChoiceText(quote, nil, tc.text)) > 0 {
			t.Errorf("%q with a step model is judged", tc.text)
		}
	}
	// Every model an image or 3D option can switch to has a name to match.
	for _, capability := range []generation.Capability{generation.TextToImage, generation.ImageToImage, generation.TextTo3D, generation.ImageTo3D} {
		for _, offering := range product.List(capability) {
			title := modelWords(modelTitle(offering))
			if offering.Enabled && !namesModel("用 "+title+" 重做", title) {
				t.Errorf("%s has no name to match: %q", offering.ID, title)
			}
		}
	}
}
