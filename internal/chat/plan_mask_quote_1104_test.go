package chat_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1104 (#1084 review): a plan quotes a step at the Offering the step will run
// on. A turn that carries a frozen selection mask runs an image-to-image step
// only on an Offering that binds it; when the purpose recommends none that does
// and the step names no model, the quote must follow the execution to the
// default layer's mask-capable Offering instead of quoting the Catalog default
// that cannot bind the mask (a unit the approved budget would not cover).

func maskQuoteOfferings() []generation.Offering {
	image := func(id, model string, mask, flagged bool, credits int) generation.Offering {
		parameters := []generation.Parameter{
			{Name: "prompt", Type: "string", Semantic: generation.SemanticPrompt},
			{Name: "reference", Type: "asset-array", Semantic: generation.SemanticReferenceImage},
		}
		if mask {
			parameters = append(parameters, generation.Parameter{Name: "mask", Type: "asset", Semantic: generation.SemanticMask})
		}
		return generation.Offering{ID: generation.OfferingID(id), Revision: "v1", ProviderID: "vendor",
			ModelID: model, ModelName: model, Capability: generation.ImageToImage, Domain: generation.DomainImage,
			Enabled: true, Default: flagged, EstimatedCredits: credits, Parameters: parameters}
	}
	return []generation.Offering{
		image("vendor/plain/image-to-image", "plain-model", false, true, 3),
		image("vendor/masked/image-to-image", "masked-model", true, false, 9),
	}
}

func maskQuoteService(store chat.ProductionPlanStore, offerings []generation.Offering, schema catalog.ChatApprovalBudgetSchema) *chat.Service {
	service := &chat.Service{}
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget:    schema,
		Offerings: func() []generation.Offering { return offerings },
		Store:     store,
		// The purpose recommends the model that cannot bind the mask only.
		Image2D: catalog.ChatImage2DUsageSchema{
			DefaultProfile: "icon",
			Profiles: []catalog.ChatImage2DUsageProfile{{
				ID: "icon", Label: "图标",
				RecommendedOfferings: map[string][]string{"image-to-image": {"vendor/plain/image-to-image"}},
			}},
		},
	})
	return service
}

// #1104 review: a plan step that makes a new picture (text-to-image, no tool
// named) is no edit of the masked picture. No text-to-image Offering binds a
// mask, so quoting it with the mask test refused the whole plan on a canvas
// turn; it is quoted on the Catalog default, as before.
func TestAPlanTextToImageStepIsQuotedOnAMaskTurn1104(t *testing.T) {
	textToImage := generation.Offering{ID: "vendor/plain/text-to-image", Revision: "v1", ProviderID: "vendor",
		ModelID: "plain-model", ModelName: "plain-model", Capability: generation.TextToImage, Domain: generation.DomainImage,
		Enabled: true, Default: true, EstimatedCredits: 4, Parameters: []generation.Parameter{
			{Name: "prompt", Type: "string", Semantic: generation.SemanticPrompt},
		}}
	offerings := append(maskQuoteOfferings(), textToImage)
	store := &recordingProductionPlans{}
	service := maskQuoteService(store, offerings, shippedBudgetSchema(t))
	command := planCommand(`{"title":"重绘并出新图","steps":[{"capability":"image-to-image","purpose":"重画选区"},
		{"capability":"text-to-image","purpose":"新概念图"}],"budgets":[{"unit":"legacy.credits","amount":30}]}`)
	command.Options = chat.TurnOptions{CreativeDomain: string(generation.DomainImage),
		SelectionMask: &chat.SelectionMask{MaskAssetID: "mask"}}
	result, err := service.ProposeProductionPlan(context.Background(), command)
	if err != nil || result.Error != "" || len(store.plans) != 1 {
		t.Fatalf("proposal = %+v err=%v stored=%d", result, err, len(store.plans))
	}
	steps := store.plans[0].Steps
	if len(steps) != 2 || steps[0].Estimate != budget.Legacy(9) || steps[1].Estimate != budget.Legacy(4) {
		t.Fatalf("the plan quoted %+v, want the masked image-to-image (9) and the text-to-image default (4)", steps)
	}
}

func TestAPlanQuoteFollowsTheExecutionToAMaskCapableDefault1104(t *testing.T) {
	const plainID, maskedID = "vendor/plain/image-to-image", "vendor/masked/image-to-image"
	for _, test := range []struct {
		name   string
		mask   *chat.SelectionMask
		want   string
		credit int
	}{
		{name: "a frozen mask moves the quote to the Offering that binds it", mask: &chat.SelectionMask{MaskAssetID: "mask"}, want: maskedID, credit: 9},
		{name: "no mask keeps the Catalog default", want: plainID, credit: 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			offerings := maskQuoteOfferings()
			store := &recordingProductionPlans{}
			service := maskQuoteService(store, offerings, shippedBudgetSchema(t))
			command := planCommand(`{"title":"局部重绘","steps":[{"capability":"image-to-image","purpose":"重画选区"}],
				"budgets":[{"unit":"legacy.credits","amount":20}]}`)
			command.Options = chat.TurnOptions{CreativeDomain: string(generation.DomainImage), SelectionMask: test.mask}
			result, err := service.ProposeProductionPlan(context.Background(), command)
			if err != nil || result.Error != "" || len(store.plans) != 1 {
				t.Fatalf("proposal = %+v err=%v stored=%d", result, err, len(store.plans))
			}
			// A default pins nothing, so the quote's price tells the Offering.
			step := store.plans[0].Steps[0]
			if step.Estimate != budget.Legacy(test.credit) {
				t.Fatalf("the plan quoted %+v, want the price of %s (%d)", step.Estimate, test.want, test.credit)
			}
			// The execution of the same step (refine_image binds the frozen mask,
			// and its input test is the same Offering test) resolves the same one.
			executed := chat.ResolveModel(chat.ModelRequest{
				Candidates:   offerings,
				Recommended:  []string{plainID},
				Fits:         chat.OfferingBindsMask,
				SupportsMask: chat.OfferingBindsMask,
			})
			if test.mask == nil {
				executed = chat.ResolveModel(chat.ModelRequest{Candidates: offerings, Recommended: []string{plainID}})
			}
			if string(executed.Offering.ID) != test.want {
				t.Fatalf("the execution runs %s, want %s", executed.Offering.ID, test.want)
			}
		})
	}
}

// #1115 (#1104 review): a plan step that names no tool may be run by a tool that
// does not bind the frozen mask (create_three_view, create_concept_sketch), so a
// lock or a named model that cannot bind the mask does not refuse the proposal:
// the step is quoted at that model, as before the mask test existed. When
// refine_image runs the step, the execution refuses it with the reason (#244).
func TestAPlanStepWithoutAToolIsQuotedOnALockThatCannotBindTheMask1115(t *testing.T) {
	const plainID = "vendor/plain/image-to-image"
	for _, test := range []struct {
		name      string
		locked    string
		arguments string
	}{
		{name: "the person's lock", locked: plainID,
			arguments: `{"title":"局部重绘","steps":[{"capability":"image-to-image","purpose":"重画选区"}],"budgets":[{"unit":"legacy.credits","amount":20}]}`},
		{name: "the model the step names", locked: "",
			arguments: `{"title":"局部重绘","steps":[{"capability":"image-to-image","model":"plain-model","purpose":"重画选区"}],"budgets":[{"unit":"legacy.credits","amount":20}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &recordingProductionPlans{}
			service := maskQuoteService(store, maskQuoteOfferings(), shippedBudgetSchema(t))
			command := planCommand(test.arguments)
			command.Options = chat.TurnOptions{CreativeDomain: string(generation.DomainImage),
				ExplicitModelImage: test.locked, SelectionMask: &chat.SelectionMask{MaskAssetID: "mask"}}
			result, err := service.ProposeProductionPlan(context.Background(), command)
			if err != nil || result.Error != "" || len(store.plans) != 1 {
				t.Fatalf("proposal = %+v err=%v stored=%d, want the plan quoted on the plain model", result, err, len(store.plans))
			}
			step := store.plans[0].Steps[0]
			if step.Estimate != budget.Legacy(3) || step.OfferingID != plainID {
				t.Fatalf("the plan quoted %+v, want the locked plain model's 3 credits", step)
			}
		})
	}
}

// #1115: with no Offering that binds the mask at all, a step that names no tool
// is quoted on the Catalog default instead of refusing the plan.
func TestAPlanStepWithoutAToolIsQuotedWhenNoOfferingBindsTheMask1115(t *testing.T) {
	offerings := maskQuoteOfferings()[:1]
	store := &recordingProductionPlans{}
	service := maskQuoteService(store, offerings, shippedBudgetSchema(t))
	command := planCommand(`{"title":"局部重绘","steps":[{"capability":"image-to-image","purpose":"重画选区"}],"budgets":[{"unit":"legacy.credits","amount":20}]}`)
	command.Options = chat.TurnOptions{CreativeDomain: string(generation.DomainImage),
		SelectionMask: &chat.SelectionMask{MaskAssetID: "mask"}}
	result, err := service.ProposeProductionPlan(context.Background(), command)
	if err != nil || result.Error != "" || len(store.plans) != 1 || store.plans[0].Steps[0].Estimate != budget.Legacy(3) {
		t.Fatalf("proposal = %+v err=%v stored=%+v, want the plain default's 3 credits", result, err, store.plans)
	}
}
