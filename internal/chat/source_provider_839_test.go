package chat_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #839: a rigging step is quoted at the provider that made the model, the
// same rule the processing tools run it by.
func sourceProviderOfferings() []generation.Offering {
	native := func(unit, label, amount string) *schema.NativePricing {
		return &schema.NativePricing{Version: 1, Unit: unit, UnitLabel: label, BaseAmount: amount}
	}
	return []generation.Offering{
		{ID: "meshy-3d", Revision: "v1", Capability: "text-to-3d", Enabled: true, Default: true, ProviderID: "meshy", Domain: generation.DomainModel3D,
			CreditsMetered: true, NativePricing: native("meshy.credit", "Meshy credits", "15")},
		{ID: "tripo-3d", Revision: "v1", Capability: "text-to-3d", Enabled: true, ProviderID: "tripo", Domain: generation.DomainModel3D,
			CreditsMetered: true, NativePricing: native("tripo.credit", "Tripo credits", "30")},
		// Hyper3D (#866): a third 3D provider, so a candidate group can span two
		// providers whose units differ.
		{ID: "hyper3d-3d", Revision: "v1", Capability: "text-to-3d", Enabled: true, ProviderID: "hyper3d", Domain: generation.DomainModel3D,
			CreditsMetered: true, NativePricing: native("hyper3d.credit", "Hyper3D credits", "1.5")},
		{ID: "hyper3d-rig", Revision: "v1", Capability: "rigging", Enabled: true, ProviderID: "hyper3d", Domain: generation.DomainProcessing,
			CreditsMetered: true, NativePricing: native("hyper3d.credit", "Hyper3D credits", "0.5")},
		{ID: "meshy-rig", Revision: "v1", Capability: "rigging", Enabled: true, Default: true, ProviderID: "meshy", Domain: generation.DomainProcessing,
			CreditsMetered: true, NativePricing: native("meshy.credit", "Meshy credits", "5")},
		{ID: "tripo-rig", Revision: "v1", Capability: "rigging", Enabled: true, ProviderID: "tripo", Domain: generation.DomainProcessing,
			CreditsMetered: true, NativePricing: native("tripo.credit", "Tripo credits", "25")},
		{ID: "meshy-remesh", Revision: "v1", Capability: "remesh", Enabled: true, Default: true, ProviderID: "meshy", Domain: generation.DomainProcessing,
			CreditsMetered: true, NativePricing: native("meshy.credit", "Meshy credits", "5")},
		// The platform's own conversion: a provider that makes no 3D model,
		// so its result has no source provider.
		{ID: "local-convert", Revision: "v1", Capability: "format-conversion", Enabled: true, Default: true, ProviderID: "local", Domain: generation.DomainProcessing},
		// A processing step that makes a picture, not a model.
		{ID: "matting-cutout", Revision: "v1", Capability: "background-removal", Enabled: true, Default: true, ProviderID: "matting", Domain: generation.DomainProcessing,
			Outputs: []generation.AssetRequirement{{Role: "image"}}},
	}
}

func sourceProviderService(t *testing.T, store chat.ProductionPlanStore, declared ...generation.Capability) *chat.Service {
	t.Helper()
	repository := newMemoryChatRepository()
	repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a"}
	service := newChatService(t, repository)
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget: shippedBudgetSchema(t), Offerings: sourceProviderOfferings, Store: store, SourceProviderFirst: declared,
	})
	return service
}

const sourceProviderBudgets = `"budgets":[{"unit":"meshy.credit","amount":100},{"unit":"tripo.credit","amount":100}]`

func TestProductionPlanQuotesRiggingAtTheProviderOfTheModel(t *testing.T) {
	for name, testCase := range map[string]struct {
		steps    string
		declared []generation.Capability
		want     budget.Amount
	}{
		"a Tripo model is rigged and quoted by Tripo": {
			`{"capability":"text-to-3d","purpose":"主体","model":"tripo-3d"},{"capability":"rigging","purpose":"绑骨"}`,
			[]generation.Capability{"rigging"}, budget.Amount{Unit: "tripo.credit", UnitLabel: "Tripo credits", Micros: 25000000},
		},
		"a Meshy model keeps the Meshy quote": {
			`{"capability":"text-to-3d","purpose":"主体","model":"meshy-3d"},{"capability":"rigging","purpose":"绑骨"}`,
			[]generation.Capability{"rigging"}, budget.Amount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Micros: 5000000},
		},
		"a Meshy remesh of a Tripo model is rigged and quoted by Meshy, as the tools run it": {
			`{"capability":"text-to-3d","purpose":"主体","model":"tripo-3d"},{"capability":"remesh","purpose":"减面"},{"capability":"rigging","purpose":"绑骨"}`,
			[]generation.Capability{"rigging"}, budget.Amount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Micros: 5000000},
		},
		"a platform-converted Tripo model has no source provider and keeps the default": {
			`{"capability":"text-to-3d","purpose":"主体","model":"tripo-3d"},{"capability":"format-conversion","purpose":"转换"},{"capability":"rigging","purpose":"绑骨"}`,
			[]generation.Capability{"rigging"}, budget.Amount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Micros: 5000000},
		},
		"a step that makes no model (background removal) keeps the model's provider": {
			`{"capability":"text-to-3d","purpose":"主体","model":"tripo-3d"},{"capability":"background-removal","purpose":"抠图"},{"capability":"rigging","purpose":"绑骨"}`,
			[]generation.Capability{"rigging"}, budget.Amount{Unit: "tripo.credit", UnitLabel: "Tripo credits", Micros: 25000000},
		},
		"a rigging step alone has no model to follow": {
			`{"capability":"rigging","purpose":"绑骨"}`,
			[]generation.Capability{"rigging"}, budget.Amount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Micros: 5000000},
		},
		"a Catalog that declares nothing keeps the default": {
			`{"capability":"text-to-3d","purpose":"主体","model":"tripo-3d"},{"capability":"rigging","purpose":"绑骨"}`,
			nil, budget.Amount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Micros: 5000000},
		},
	} {
		t.Run(name, func(t *testing.T) {
			store := &recordingProductionPlans{}
			service := sourceProviderService(t, store, testCase.declared...)
			result, err := service.ProposeProductionPlan(context.Background(),
				planCommand(`{"title":"绑骨","steps":[`+testCase.steps+`],`+sourceProviderBudgets+`}`))
			if err != nil || result.Error != "" || len(store.plans) != 1 {
				t.Fatalf("proposal = %+v err=%v", result, err)
			}
			steps := store.plans[0].Steps
			if got := steps[len(steps)-1].Estimate; got != testCase.want {
				t.Fatalf("rigging quote = %+v, want %+v", got, testCase.want)
			}
		})
	}
}

// A repair rigging step is pinned at the provider of the model the plan makes,
// not at the Catalog default: a contingency pinned to Meshy would otherwise
// pin the plan's rigging to Meshy while the tools run Tripo's (#839).
func TestProductionPlanContingencyFollowsTheProviderOfTheModel(t *testing.T) {
	store := &recordingProductionPlans{}
	service := sourceProviderService(t, store, "rigging")
	result, err := service.ProposeProductionPlan(context.Background(), planCommand(`{"title":"绑骨",`+
		`"steps":[{"capability":"text-to-3d","purpose":"主体","model":"tripo-3d"},{"capability":"rigging","purpose":"绑骨"}],`+
		`"correction_capabilities":["rigging"],`+
		`"contingencies":[{"id":"retry","trigger":["task_failed"],"step":{"capability":"rigging","purpose":"重新绑骨"}}],`+
		sourceProviderBudgets+`}`))
	if err != nil || result.Error != "" || len(store.plans) != 1 {
		t.Fatalf("proposal = %+v err=%v", result, err)
	}
	contingencies := store.plans[0].Contingencies
	if len(contingencies) != 1 || contingencies[0].Step.OfferingID != "tripo-rig" {
		t.Fatalf("contingencies = %+v, want the Tripo rigging", contingencies)
	}
}

func TestAssetListRouteStepFollowsThePreviousStepsProvider(t *testing.T) {
	service := sourceProviderService(t, &recordingProductionPlans{}, "rigging")
	previous := []assetlist.RouteStep{{Capability: "text-to-3d", OfferingID: "tripo-3d", Available: true}}
	step, err := service.ResolveAssetListStepAfter(context.Background(), "owner-a", "session-a", "rigging", previous)
	if err != nil || !step.Available || step.OfferingID != "tripo-rig" {
		t.Fatalf("a Tripo route rigs with %+v, %v", step, err)
	}
	step, err = service.ResolveAssetListStepAfter(context.Background(), "owner-a", "session-a", "rigging",
		[]assetlist.RouteStep{{Capability: "text-to-3d", OfferingID: "meshy-3d", Available: true}})
	if err != nil || step.OfferingID != "meshy-rig" {
		t.Fatalf("a Meshy route rigs with %+v, %v", step, err)
	}
	step, err = service.ResolveAssetListStepAfter(context.Background(), "owner-a", "session-a", "rigging",
		[]assetlist.RouteStep{{Capability: "text-to-3d", OfferingID: "tripo-3d", Available: true},
			{Capability: "format-conversion", OfferingID: "local-convert", Available: true}})
	if err != nil || step.OfferingID != "meshy-rig" {
		t.Fatalf("a route through a platform step rigs with %+v, %v", step, err)
	}
	step, err = service.ResolveAssetListStep(context.Background(), "owner-a", "session-a", "rigging")
	if err != nil || step.OfferingID != "meshy-rig" {
		t.Fatalf("a step without a previous one = %+v, %v", step, err)
	}
}

// A repair of the rigging step runs on the model that step rigs, so a later
// platform conversion (which leaves no source provider) does not pin the
// repair, and with it the plan's rigging, to the Catalog default (#839).
func TestProductionPlanContingencyFollowsItsOwnStepNotALaterConversion(t *testing.T) {
	store := &recordingProductionPlans{}
	service := sourceProviderService(t, store, "rigging")
	result, err := service.ProposeProductionPlan(context.Background(), planCommand(`{"title":"绑骨",`+
		`"steps":[{"capability":"text-to-3d","purpose":"主体","model":"tripo-3d"},{"capability":"rigging","purpose":"绑骨"},{"capability":"format-conversion","purpose":"转换"}],`+
		`"correction_capabilities":["rigging"],`+
		`"contingencies":[{"id":"retry","trigger":["task_failed"],"step":{"capability":"rigging","purpose":"重新绑骨"}}],`+
		sourceProviderBudgets+`}`))
	if err != nil || result.Error != "" || len(store.plans) != 1 {
		t.Fatalf("proposal = %+v err=%v", result, err)
	}
	contingencies := store.plans[0].Contingencies
	if len(contingencies) != 1 || contingencies[0].Step.OfferingID != "tripo-rig" {
		t.Fatalf("contingencies = %+v, want the Tripo rigging", contingencies)
	}
	if !store.plans[0].Allows("rigging", "tripo-rig") {
		t.Fatalf("the plan does not allow the Tripo rigging its steps quote")
	}
}
