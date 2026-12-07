package chat_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #866: a candidate group that spans providers hands the next step to
// whichever model the person keeps, so a step that follows its source's
// provider is quoted once per provider of the group. The first provider's
// quote is the step; the others are optional alternatives, so a plan that runs
// one of them is complete, and every unit the person may spend in is covered
// by the approved budget.

const crossProviderBudgets = `"budgets":[{"unit":"meshy.credit","amount":100},{"unit":"tripo.credit","amount":100},{"unit":"hyper3d.credit","amount":100}]`

var (
	tripoRigQuote  = budget.Amount{Unit: "tripo.credit", UnitLabel: "Tripo credits", Micros: 25000000}
	hyperRigQuote  = budget.Amount{Unit: "hyper3d.credit", UnitLabel: "Hyper3D credits", Micros: 500000}
	meshyRigQuote  = budget.Amount{Unit: "meshy.credit", UnitLabel: "Meshy credits", Micros: 5000000}
	candidateGroup = `{"capability":"text-to-3d","purpose":"候选","candidates":{"source":"provider","models":["tripo-3d","hyper3d-3d"]}}`
)

// candidateService is the #839 service with the shipped plan candidates (#242).
func candidateService(t *testing.T, store chat.ProductionPlanStore) *chat.Service {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	repository := newMemoryChatRepository()
	repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a"}
	service := newChatService(t, repository)
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget: shippedBudgetSchema(t), Offerings: sourceProviderOfferings, Store: store,
		SourceProviderFirst: []generation.Capability{"rigging"}, Candidates: product.Application().Chat.Candidates,
	})
	return service
}

func proposeCrossProvider(t *testing.T, steps string, extra string) budget.Plan {
	t.Helper()
	store := &recordingProductionPlans{}
	service := candidateService(t, store)
	result, err := service.ProposeProductionPlan(context.Background(),
		planCommand(`{"title":"候选后绑骨","steps":[`+steps+`],`+extra+crossProviderBudgets+`}`))
	if err != nil || result.Error != "" || len(store.plans) != 1 {
		t.Fatalf("proposal = %+v err=%v", result, err)
	}
	return store.plans[0]
}

func TestProductionPlanQuotesTheFollowingRiggingForEveryProviderOfACandidateGroup(t *testing.T) {
	plan := proposeCrossProvider(t, candidateGroup+`,{"capability":"rigging","purpose":"绑骨"}`, "")
	// Two candidates, the first provider's rigging, and the other provider's
	// rigging as an optional alternative.
	if len(plan.Steps) != 4 {
		t.Fatalf("steps = %+v", plan.Steps)
	}
	main, alternative := plan.Steps[2], plan.Steps[3]
	if main.Capability != "rigging" || main.Estimate != tripoRigQuote || main.Optional || main.OfferingID != "" {
		t.Fatalf("first provider's rigging = %+v, want the required Tripo quote, unpinned", main)
	}
	if alternative.Capability != "rigging" || alternative.Estimate != hyperRigQuote || !alternative.Optional ||
		alternative.OfferingID != "" || alternative.CandidateGroup != 0 {
		t.Fatalf("other provider's rigging = %+v, want an optional unpinned Hyper3D quote", alternative)
	}
	// Both providers' rigging units are in the worst case the budget covers.
	totals := plan.EstimatedTotals()
	found := map[string]int64{}
	for _, total := range totals {
		found[total.Unit] = total.Micros
	}
	if found["tripo.credit"] != 30000000+25000000 || found["hyper3d.credit"] != 1500000+500000 {
		t.Fatalf("totals = %+v", totals)
	}
	// Whichever provider's model is kept, its rigging may run under the plan.
	if !plan.Allows("rigging", "tripo-rig") || !plan.Allows("rigging", "hyper3d-rig") {
		t.Fatalf("the plan does not allow both providers' rigging")
	}
	// The alternative never blocks completion: one rigging Task completes it.
	statuses := budget.PlanStepStatuses(budget.StepStatusInput{Plan: plan, PlanState: budget.StateActive,
		Tasks: []budget.StepTask{
			{TaskID: "a", Capability: "text-to-3d", OfferingID: "tripo-3d", Succeeded: true, Finished: true},
			{TaskID: "b", Capability: "text-to-3d", OfferingID: "hyper3d-3d", Succeeded: true, Finished: true},
			{TaskID: "c", Capability: "rigging", OfferingID: "hyper3d-rig", Succeeded: true, Finished: true},
		}})
	if !budget.RequiredStepsDone(statuses) {
		t.Fatalf("a plan whose model was rigged by one provider is not complete: %+v", statuses)
	}
}

// The budget has to cover the provider the person may pick, not only the first.
func TestProductionPlanBudgetMustCoverEveryProviderOfACandidateGroup(t *testing.T) {
	store := &recordingProductionPlans{}
	service := candidateService(t, store)
	result, err := service.ProposeProductionPlan(context.Background(), planCommand(
		`{"title":"候选后绑骨","steps":[`+candidateGroup+`,{"capability":"rigging","purpose":"绑骨"}],`+
			`"budgets":[{"unit":"tripo.credit","amount":100},{"unit":"hyper3d.credit","amount":1.5}]}`))
	if err != nil || result.Error == "" || len(store.plans) != 0 {
		t.Fatalf("a Hyper3D budget that leaves out its rigging was accepted: %+v err=%v", result, err)
	}
}

func TestProductionPlanQuotesNoAlternativeWhenTheCandidatesShareAProvider(t *testing.T) {
	plan := proposeCrossProvider(t,
		`{"capability":"text-to-3d","purpose":"候选","model":"tripo-3d","candidates":{"source":"seed","count":2}},`+
			`{"capability":"rigging","purpose":"绑骨"}`, "")
	if len(plan.Steps) != 3 || plan.Steps[2].Estimate != tripoRigQuote || plan.Steps[2].Optional {
		t.Fatalf("steps = %+v", plan.Steps)
	}
}

// A step that does not follow its source's provider is quoted once, and a
// provider-changing step (Meshy remesh) joins the groups' providers into one.
func TestProductionPlanJoinsTheProvidersOfACandidateGroupAtAProviderChangingStep(t *testing.T) {
	plan := proposeCrossProvider(t,
		candidateGroup+`,{"capability":"remesh","purpose":"减面"},{"capability":"rigging","purpose":"绑骨"}`, "")
	if len(plan.Steps) != 4 {
		t.Fatalf("steps = %+v", plan.Steps)
	}
	if remesh, rigging := plan.Steps[2], plan.Steps[3]; remesh.Capability != "remesh" || remesh.Optional ||
		rigging.Capability != "rigging" || rigging.Estimate != meshyRigQuote || rigging.Optional {
		t.Fatalf("steps after the candidates = %+v", plan.Steps[2:])
	}
}

// The person's own model choice is one quote: every provider resolves to it.
func TestProductionPlanQuotesAnExplicitlyNamedRiggingOnceForEveryProvider(t *testing.T) {
	plan := proposeCrossProvider(t, candidateGroup+`,{"capability":"rigging","purpose":"绑骨","model":"hyper3d-rig"}`, "")
	if len(plan.Steps) != 3 || plan.Steps[2].Estimate != hyperRigQuote || plan.Steps[2].OfferingID != "hyper3d-rig" {
		t.Fatalf("steps = %+v", plan.Steps)
	}
}

// The shared rule for what passes the source provider by (#866).
func TestFollowSourceProviderLeavesTheProviderAcrossAStepThatMakesNoModel(t *testing.T) {
	offerings := sourceProviderOfferings()
	byID := map[string]int{}
	for index, offering := range offerings {
		byID[string(offering.ID)] = index
	}
	for name, testCase := range map[string]struct{ current, offering, want string }{
		"a model step carries its own provider": {"tripo", "meshy-remesh", "meshy"},
		"a picture step keeps the provider":     {"tripo", "matting-cutout", "tripo"},
		"a platform step leaves none":           {"tripo", "local-convert", ""},
	} {
		if got := chat.FollowSourceProvider(testCase.current, offerings[byID[testCase.offering]], offerings); got != testCase.want {
			t.Errorf("%s: provider = %q, want %q", name, got, testCase.want)
		}
	}
}

// The other providers' optional quotes are the server's own: a plan whose
// declared steps expand to max_steps (12 in the shipped Schema) is not
// refused because an alternative quote is added on top (#700).
func TestProductionPlanOtherProviderQuotesDoNotCountTowardMaxSteps(t *testing.T) {
	steps := candidateGroup + `,{"capability":"rigging","purpose":"绑骨"}`
	for range 9 {
		steps += `,{"capability":"remesh","purpose":"减面"}`
	}
	plan := proposeCrossProvider(t, steps, "")
	if len(plan.Steps) != 13 {
		t.Fatalf("steps = %d, want the 12 declared ones plus one alternative", len(plan.Steps))
	}
}

// Another provider that has no service of its own for a step is not quoted at
// the Catalog default (#866): that default may not accept the model that
// provider made (a Meshy animation for a Rodin-rigged model), so the
// alternative is left out with a WARN and the provider drops out of the later
// steps' sources. Two providers without their own rigging therefore add no
// quote at all, which also keeps one default service from being quoted twice.
func TestProductionPlanSkipsAnAlternativeThatFallsBackToTheCatalogDefault(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offerings := func() []generation.Offering {
		list := sourceProviderOfferings()
		for index := range list {
			if list[index].ID == "hyper3d-rig" {
				list[index].Enabled = false
			}
		}
		return append(list, generation.Offering{ID: "acme-3d", Revision: "v1", Capability: "text-to-3d", Enabled: true,
			ProviderID: "acme", Domain: generation.DomainModel3D, CreditsMetered: true,
			NativePricing: sourceProviderOfferings()[1].NativePricing})
	}
	var logs bytes.Buffer
	repository := newMemoryChatRepository()
	repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a"}
	service := newChatService(t, repository)
	store := &recordingProductionPlans{}
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget: shippedBudgetSchema(t), Offerings: offerings, Store: store,
		SourceProviderFirst: []generation.Capability{"rigging"}, Candidates: product.Application().Chat.Candidates,
		Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{})),
	})
	result, err := service.ProposeProductionPlan(context.Background(), planCommand(`{"title":"候选后绑骨","steps":[`+
		`{"capability":"text-to-3d","purpose":"候选","candidates":{"source":"provider","models":["tripo-3d","hyper3d-3d","acme-3d"]}},`+
		`{"capability":"rigging","purpose":"绑骨"}],`+crossProviderBudgets+`}`))
	if err != nil || result.Error != "" || len(store.plans) != 1 {
		t.Fatalf("proposal = %+v err=%v", result, err)
	}
	var rigging []budget.PlanStep
	for _, step := range store.plans[0].Steps {
		if step.Capability == "rigging" {
			rigging = append(rigging, step)
		}
	}
	if len(rigging) != 1 || rigging[0].Estimate != tripoRigQuote || rigging[0].Optional {
		t.Fatalf("rigging steps = %+v, want only Tripo's required quote", rigging)
	}
	for _, provider := range []string{"provider=hyper3d", "provider=acme"} {
		if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), provider) ||
			!strings.Contains(logs.String(), "没有此能力的自家服务") {
			t.Fatalf("the skipped %s alternative was not logged as a WARN: %q", provider, logs.String())
		}
	}
}

// #866 (code-review round 3): when the default service a provider falls back
// to is the one an earlier provider already quoted (candidates [Meshy, Hyper3D]
// with no Hyper3D rigging, both resolve to Meshy rigging), it is one quote of
// one service: no alternative and no skipped-alternative WARN.
func TestProductionPlanLogsNoSkipWhenAProviderFallsBackToAServiceAlreadyQuoted(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offerings := func() []generation.Offering {
		list := sourceProviderOfferings()
		for index := range list {
			if list[index].ID == "hyper3d-rig" {
				list[index].Enabled = false
			}
		}
		return list
	}
	var logs bytes.Buffer
	repository := newMemoryChatRepository()
	repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a"}
	service := newChatService(t, repository)
	store := &recordingProductionPlans{}
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget: shippedBudgetSchema(t), Offerings: offerings, Store: store,
		SourceProviderFirst: []generation.Capability{"rigging"}, Candidates: product.Application().Chat.Candidates,
		Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{})),
	})
	result, err := service.ProposeProductionPlan(context.Background(), planCommand(`{"title":"候选后绑骨","steps":[`+
		`{"capability":"text-to-3d","purpose":"候选","candidates":{"source":"provider","models":["meshy-3d","hyper3d-3d"]}},`+
		`{"capability":"rigging","purpose":"绑骨"}],`+crossProviderBudgets+`}`))
	if err != nil || result.Error != "" || len(store.plans) != 1 {
		t.Fatalf("proposal = %+v err=%v", result, err)
	}
	var rigging []budget.PlanStep
	for _, step := range store.plans[0].Steps {
		if step.Capability == "rigging" {
			rigging = append(rigging, step)
		}
	}
	if len(rigging) != 1 || rigging[0].Estimate != meshyRigQuote || rigging[0].Optional {
		t.Fatalf("rigging steps = %+v, want only Meshy's required quote", rigging)
	}
	if strings.Contains(logs.String(), "level=WARN") {
		t.Fatalf("a default service already quoted was logged as a skipped alternative: %q", logs.String())
	}
}

// #866 (code-review round 2): candidates [Tripo, Hyper3D] -> rigging ->
// animation. Hyper3D has a rigging of its own but no animation, and the
// Catalog's default animation (Meshy) is not known to accept a Hyper3D-rigged
// model, so the plan carries no Meshy animation alternative and the budget
// does not have to cover meshy.credit. The formal (Tripo) steps keep their
// quotes and the rigging alternative the providers both have stays.
func TestProductionPlanSkipsAnAnimationAlternativeWithoutTheProvidersOwnService(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offerings := func() []generation.Offering {
		native := func(unit, label, amount string) *schema.NativePricing {
			return &schema.NativePricing{Version: 1, Unit: unit, UnitLabel: label, BaseAmount: amount}
		}
		return append(sourceProviderOfferings(),
			generation.Offering{ID: "meshy-animation", Revision: "v1", Capability: "animation", Enabled: true, Default: true,
				ProviderID: "meshy", Domain: generation.DomainProcessing, CreditsMetered: true,
				NativePricing: native("meshy.credit", "Meshy credits", "3")},
			generation.Offering{ID: "tripo-animation", Revision: "v1", Capability: "animation", Enabled: true,
				ProviderID: "tripo", Domain: generation.DomainProcessing, CreditsMetered: true,
				NativePricing: native("tripo.credit", "Tripo credits", "10")})
	}
	var logs bytes.Buffer
	repository := newMemoryChatRepository()
	repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a"}
	service := newChatService(t, repository)
	store := &recordingProductionPlans{}
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget: shippedBudgetSchema(t), Offerings: offerings, Store: store,
		SourceProviderFirst: []generation.Capability{"rigging", "animation"}, Candidates: product.Application().Chat.Candidates,
		Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{})),
	})
	// No meshy.credit budget: nothing in the plan is quoted in it.
	result, err := service.ProposeProductionPlan(context.Background(), planCommand(`{"title":"候选后绑骨动画","steps":[`+
		candidateGroup+`,{"capability":"rigging","purpose":"绑骨"},{"capability":"animation","purpose":"动画"}],`+
		`"budgets":[{"unit":"tripo.credit","amount":100},{"unit":"hyper3d.credit","amount":100}]}`))
	if err != nil || result.Error != "" || len(store.plans) != 1 {
		t.Fatalf("proposal = %+v err=%v", result, err)
	}
	plan := store.plans[0]
	var rigging, animation []budget.PlanStep
	for _, step := range plan.Steps {
		switch step.Capability {
		case "rigging":
			rigging = append(rigging, step)
		case "animation":
			animation = append(animation, step)
		}
	}
	if len(rigging) != 2 || rigging[0].Estimate != tripoRigQuote || rigging[0].Optional ||
		rigging[1].Estimate != hyperRigQuote || !rigging[1].Optional {
		t.Fatalf("rigging steps = %+v, want Tripo's required quote and Hyper3D's optional one", rigging)
	}
	tripoAnimation := budget.Amount{Unit: "tripo.credit", UnitLabel: "Tripo credits", Micros: 10000000}
	if len(animation) != 1 || animation[0].Estimate != tripoAnimation || animation[0].Optional {
		t.Fatalf("animation steps = %+v, want only Tripo's required quote, no Meshy alternative", animation)
	}
	for _, total := range plan.EstimatedTotals() {
		if total.Unit == "meshy.credit" {
			t.Fatalf("the plan is quoted in meshy.credit: %+v", plan.EstimatedTotals())
		}
	}
	for _, want := range []string{"level=WARN", "provider=hyper3d", "capability=animation", "没有此能力的自家服务"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("the skipped animation alternative was not logged (%s): %q", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "capability=rigging") {
		t.Fatalf("the rigging alternative Hyper3D does have was skipped: %q", logs.String())
	}
}

// #866: the other provider's rigging is only an alternative quote. One that
// cannot be quoted (here a Hyper3D rigging with no price) is skipped with a
// WARN instead of refusing the whole plan, and the formal steps keep their
// quotes; the first provider's own quote still refuses a plan it cannot price.
func TestProductionPlanSkipsAnAlternativeThatCannotBeQuoted(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	propose := func(unpriced generation.OfferingID) (chat.ToolResult, []budget.Plan, string) {
		offerings := func() []generation.Offering {
			list := sourceProviderOfferings()
			for index := range list {
				if list[index].ID == unpriced {
					list[index].NativePricing = nil
				}
			}
			return list
		}
		var logs bytes.Buffer
		repository := newMemoryChatRepository()
		repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a"}
		service := newChatService(t, repository)
		store := &recordingProductionPlans{}
		service.SetProductionPlans(chat.ProductionPlanPolicy{
			Budget: shippedBudgetSchema(t), Offerings: offerings, Store: store,
			SourceProviderFirst: []generation.Capability{"rigging"}, Candidates: product.Application().Chat.Candidates,
			Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{})),
		})
		result, err := service.ProposeProductionPlan(context.Background(), planCommand(
			`{"title":"候选后绑骨","steps":[`+candidateGroup+`,{"capability":"rigging","purpose":"绑骨"}],`+crossProviderBudgets+`}`))
		if err != nil {
			t.Fatal(err)
		}
		return result, store.plans, logs.String()
	}

	result, plans, logs := propose("hyper3d-rig")
	if result.Error != "" || len(plans) != 1 {
		t.Fatalf("an unquotable alternative refused the plan: %+v", result)
	}
	steps := plans[0].Steps
	if len(steps) != 3 || steps[2].Capability != "rigging" || steps[2].Estimate != tripoRigQuote || steps[2].Optional {
		t.Fatalf("steps = %+v, want the two candidates and the unchanged required Tripo rigging", steps)
	}
	if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "provider=hyper3d") ||
		!strings.Contains(logs, "session_id=session-a") || !strings.Contains(logs, "capability=rigging") {
		t.Fatalf("the skipped alternative was not logged as a WARN: %q", logs)
	}

	// The step the plan formally runs is still refused when it cannot be quoted.
	result, plans, _ = propose("tripo-rig")
	if result.Error == "" || len(plans) != 0 {
		t.Fatalf("an unquotable first-provider rigging was accepted: %+v", result)
	}
}

// A provider whose alternative was skipped leaves the later steps' sources
// whichever way it was skipped (#866): with Hyper3D's rigging unpriced, its
// animation is not quoted either, although Hyper3D has an animation service,
// the same as when its rigging could not be resolved.
func TestProductionPlanSkippedAlternativeProviderIsNotQuotedAtLaterSteps(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offerings := func() []generation.Offering {
		native := func(unit, label, amount string) *schema.NativePricing {
			return &schema.NativePricing{Version: 1, Unit: unit, UnitLabel: label, BaseAmount: amount}
		}
		list := sourceProviderOfferings()
		for index := range list {
			if list[index].ID == "hyper3d-rig" {
				list[index].NativePricing = nil
			}
		}
		return append(list,
			generation.Offering{ID: "tripo-animation", Revision: "v1", Capability: "animation", Enabled: true, Default: true,
				ProviderID: "tripo", Domain: generation.DomainProcessing, CreditsMetered: true,
				NativePricing: native("tripo.credit", "Tripo credits", "10")},
			generation.Offering{ID: "hyper3d-animation", Revision: "v1", Capability: "animation", Enabled: true,
				ProviderID: "hyper3d", Domain: generation.DomainProcessing, CreditsMetered: true,
				NativePricing: native("hyper3d.credit", "Hyper3D credits", "1")})
	}
	repository := newMemoryChatRepository()
	repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a"}
	service := newChatService(t, repository)
	store := &recordingProductionPlans{}
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget: shippedBudgetSchema(t), Offerings: offerings, Store: store,
		SourceProviderFirst: []generation.Capability{"rigging", "animation"}, Candidates: product.Application().Chat.Candidates,
		Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	})
	result, err := service.ProposeProductionPlan(context.Background(), planCommand(`{"title":"候选后绑骨动画","steps":[`+
		candidateGroup+`,{"capability":"rigging","purpose":"绑骨"},{"capability":"animation","purpose":"动画"}],`+crossProviderBudgets+`}`))
	if err != nil || result.Error != "" || len(store.plans) != 1 {
		t.Fatalf("proposal = %+v err=%v", result, err)
	}
	for _, step := range store.plans[0].Steps {
		if step.Capability == "rigging" && step.Optional || step.Capability == "animation" && step.Optional {
			t.Fatalf("an alternative of the skipped provider is in the plan: %+v", store.plans[0].Steps)
		}
	}
}

// The alternatives are placed after every declared step: the step pairing
// (#410) gives each step the next Task of its capability in plan order, so an
// unpinned alternative between two declared rigging steps would take the
// second rigging Task and leave the declared step not run.
func TestProductionPlanAlternativeDoesNotTakeALaterDeclaredStepsTask(t *testing.T) {
	plan := proposeCrossProvider(t, candidateGroup+`,{"capability":"rigging","purpose":"绑骨"},`+
		`{"capability":"remesh","purpose":"减面"},{"capability":"rigging","purpose":"再绑骨"}`, "")
	if last := plan.Steps[len(plan.Steps)-1]; len(plan.Steps) != 6 || !last.Optional || last.Estimate != hyperRigQuote {
		t.Fatalf("steps = %+v, want the Hyper3D alternative after every declared step", plan.Steps)
	}
	statuses := budget.PlanStepStatuses(budget.StepStatusInput{Plan: plan, PlanState: budget.StateActive,
		Tasks: []budget.StepTask{
			{TaskID: "a", Capability: "text-to-3d", OfferingID: "tripo-3d", Succeeded: true, Finished: true},
			{TaskID: "b", Capability: "text-to-3d", OfferingID: "hyper3d-3d", Succeeded: true, Finished: true},
			{TaskID: "c", Capability: "rigging", OfferingID: "tripo-rig", Succeeded: true, Finished: true},
			{TaskID: "d", Capability: "remesh", OfferingID: "meshy-remesh", Succeeded: true, Finished: true},
			{TaskID: "e", Capability: "rigging", OfferingID: "meshy-rig", Succeeded: true, Finished: true},
		}})
	if !budget.RequiredStepsDone(statuses) {
		t.Fatalf("the alternative took a declared step's Task: %+v", statuses)
	}
}
