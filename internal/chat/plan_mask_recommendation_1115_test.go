package chat_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1115: a plan step that makes a new picture (text-to-image) and names no tool
// does not bind the turn's frozen selection mask, so the mask test takes no
// part in its quote at all: the purpose's recommendation is quoted as the
// execution would choose it (create_concept_sketch ignores the mask), not
// skipped for lacking a mask parameter and replaced by the Catalog default.
func TestAPlanTextToImageStepIsQuotedOnThePurposeRecommendationOnAMaskTurn1115(t *testing.T) {
	text := func(id string, credits int, flagged bool) generation.Offering {
		return generation.Offering{ID: generation.OfferingID(id), Revision: "v1", ProviderID: "vendor",
			ModelID: id, ModelName: id, Capability: generation.TextToImage, Domain: generation.DomainImage,
			Enabled: true, Default: flagged, EstimatedCredits: credits, Parameters: []generation.Parameter{
				{Name: "prompt", Type: "string", Semantic: generation.SemanticPrompt},
			}}
	}
	const recommended = "vendor/recommended/text-to-image"
	offerings := append(maskQuoteOfferings(), text("vendor/default/text-to-image", 4, true), text(recommended, 7, false))
	for _, test := range []struct {
		name string
		mask *chat.SelectionMask
	}{
		{name: "a frozen mask", mask: &chat.SelectionMask{MaskAssetID: "mask"}},
		{name: "no mask", mask: nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &recordingProductionPlans{}
			service := &chat.Service{}
			service.SetProductionPlans(chat.ProductionPlanPolicy{
				Budget:    shippedBudgetSchema(t),
				Offerings: func() []generation.Offering { return offerings },
				Store:     store,
				Image2D: catalog.ChatImage2DUsageSchema{
					DefaultProfile: "icon",
					Profiles: []catalog.ChatImage2DUsageProfile{{
						ID: "icon", Label: "图标",
						RecommendedOfferings: map[string][]string{"text-to-image": {recommended}},
					}},
				},
			})
			command := planCommand(`{"title":"出新图","steps":[{"capability":"text-to-image","purpose":"新概念图"}],
				"budgets":[{"unit":"legacy.credits","amount":30}]}`)
			command.Options = chat.TurnOptions{CreativeDomain: string(generation.DomainImage), SelectionMask: test.mask}
			result, err := service.ProposeProductionPlan(context.Background(), command)
			if err != nil || result.Error != "" || len(store.plans) != 1 {
				t.Fatalf("proposal = %+v err=%v stored=%d", result, err, len(store.plans))
			}
			if step := store.plans[0].Steps[0]; step.Estimate != budget.Legacy(7) {
				t.Fatalf("the plan quoted %+v, want the recommended model's 7 credits (what the execution runs)", step)
			}
		})
	}
}
