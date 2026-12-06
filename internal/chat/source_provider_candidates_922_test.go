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
)

// #922: a repair step of a plan whose candidates span providers is quoted for
// each provider the person may keep, so the repair of whichever model they
// pick is in the plan, its unit is in the approved limit, and the pins of the
// capability list every provider's service instead of the first's alone.
// #923: edge cases of the same alternatives.

const riggingRepair = `"correction_capabilities":["rigging"],` +
	`"contingencies":[{"id":"retry","trigger":["task_failed"],"step":{"capability":"rigging","purpose":"重新绑骨"}}],`

// repairBudgets leaves room for the repairs on top of the steps.
const repairBudgets = `"budgets":[{"unit":"meshy.credit","amount":1000},{"unit":"tripo.credit","amount":1000},{"unit":"hyper3d.credit","amount":1000}]`

func proposeRepairs(t *testing.T, steps, extra string) budget.Plan {
	t.Helper()
	store := &recordingProductionPlans{}
	service := candidateService(t, store)
	result, err := service.ProposeProductionPlan(context.Background(),
		planCommand(`{"title":"候选后绑骨","steps":[`+steps+`],`+extra+repairBudgets+`}`))
	if err != nil || result.Error != "" || len(store.plans) != 1 {
		t.Fatalf("proposal = %+v err=%v", result, err)
	}
	return store.plans[0]
}

// proposeWith runs the candidate service with its own Offerings and returns
// the result, the stored plans and the log.
func proposeWith(t *testing.T, offerings func() []generation.Offering, steps, extra string) (chat.ToolResult, []budget.Plan, string) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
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
	result, err := service.ProposeProductionPlan(context.Background(),
		planCommand(`{"title":"候选后绑骨","steps":[`+steps+`],`+extra+repairBudgets+`}`))
	if err != nil {
		t.Fatal(err)
	}
	return result, store.plans, logs.String()
}

func TestProductionPlanQuotesTheRepairForEveryProviderOfACandidateGroup(t *testing.T) {
	plan := proposeRepairs(t, candidateGroup+`,{"capability":"rigging","purpose":"绑骨"}`, riggingRepair)
	if len(plan.Contingencies) != 2 {
		t.Fatalf("contingencies = %+v, want the Tripo repair and the Hyper3D one", plan.Contingencies)
	}
	first, other := plan.Contingencies[0], plan.Contingencies[1]
	if first.ID != "retry" || first.Step.OfferingID != "tripo-rig" || first.Step.Estimate != tripoRigQuote {
		t.Fatalf("the declared repair = %+v, want the Tripo rigging", first)
	}
	if other.ID != "retry@hyper3d-rig" || other.Step.OfferingID != "hyper3d-rig" || other.Step.Estimate != hyperRigQuote ||
		other.Step.Capability != "rigging" || other.Step.Purpose != first.Step.Purpose ||
		strings.Join(other.Trigger, ",") != "task_failed" {
		t.Fatalf("the other provider's repair = %+v, want the Hyper3D rigging with the same purpose and trigger", other)
	}
	if found, ok := plan.Contingency("retry@hyper3d-rig"); !ok || found.Step.OfferingID != "hyper3d-rig" {
		t.Fatalf("the added repair cannot be found by its id: %+v", found)
	}
	// Whichever provider's model is kept, its rigging and its repair are in
	// the plan; a service of a provider the candidates do not make is not.
	pinned := plan.PinnedOfferings("rigging")
	if len(pinned) != 2 || pinned[0] != "tripo-rig" || pinned[1] != "hyper3d-rig" {
		t.Fatalf("pins = %v, want both providers' rigging", pinned)
	}
	if !plan.Allows("rigging", "tripo-rig") || !plan.Allows("rigging", "hyper3d-rig") || plan.Allows("rigging", "meshy-rig") {
		t.Fatalf("the plan's rigging allowance is wrong: %v", pinned)
	}
	// The worst case holds the Hyper3D repair as well: two candidates, the
	// alternative rigging and its repair.
	found := false
	for _, total := range plan.EstimatedTotals() {
		if total.Unit == "hyper3d.credit" {
			found = true
			if total.Micros != 1500000+500000+500000 {
				t.Fatalf("hyper3d total = %+v", total)
			}
		}
	}
	if !found {
		t.Fatalf("the estimated totals leave out hyper3d.credit: %+v", plan.EstimatedTotals())
	}
}

// Each provider's unit limit still holds: a budget that covers the Hyper3D
// rigging but not its repair is refused, as one that left out the rigging is.
func TestProductionPlanBudgetMustCoverTheRepairOfEveryProvider(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for amount, accepted := range map[string]bool{"2": false, "2.5": true} {
		repository := newMemoryChatRepository()
		repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a"}
		service := newChatService(t, repository)
		store := &recordingProductionPlans{}
		service.SetProductionPlans(chat.ProductionPlanPolicy{
			Budget: shippedBudgetSchema(t), Offerings: sourceProviderOfferings, Store: store,
			SourceProviderFirst: []generation.Capability{"rigging"}, Candidates: product.Application().Chat.Candidates,
		})
		result, err := service.ProposeProductionPlan(context.Background(), planCommand(`{"title":"候选后绑骨","steps":[`+
			candidateGroup+`,{"capability":"rigging","purpose":"绑骨"}],`+riggingRepair+
			`"budgets":[{"unit":"tripo.credit","amount":100},{"unit":"hyper3d.credit","amount":`+amount+`}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if accepted != (result.Error == "" && len(store.plans) == 1) {
			t.Fatalf("hyper3d.credit %s: want accepted = %v, result = %+v", amount, accepted, result)
		}
	}
}

// The added repairs are the server's, not declared by the Agent: they do not
// count toward max_contingencies (4 in the shipped Schema), the same as the
// alternative steps do not count toward max_steps.
func TestProductionPlanOtherProviderRepairsDoNotCountTowardMaxContingencies(t *testing.T) {
	repairs := ""
	for index := range 4 {
		if index > 0 {
			repairs += ","
		}
		repairs += `{"id":"retry` + string(rune('a'+index)) + `","trigger":["task_failed"],"step":{"capability":"rigging","purpose":"重新绑骨"}}`
	}
	plan := proposeRepairs(t, candidateGroup+`,{"capability":"rigging","purpose":"绑骨"}`,
		`"correction_capabilities":["rigging"],"contingencies":[`+repairs+`],`)
	if len(plan.Contingencies) != 8 {
		t.Fatalf("contingencies = %d, want the 4 declared ones and 4 added", len(plan.Contingencies))
	}
	for index, contingency := range plan.Contingencies {
		if declared := index < 4; declared != !strings.Contains(contingency.ID, "@") {
			t.Fatalf("the added repairs come after the declared ones: %+v", plan.Contingencies)
		}
	}
}

// "@" is the server's mark for another provider's repair: a declared id that
// held one would share its declared id with another declared repair once
// inserted (#665), so the plan refuses it and the Agent proposes again.
func TestProductionPlanRefusesADeclaredRepairIDWithTheServerMark(t *testing.T) {
	store := &recordingProductionPlans{}
	service := candidateService(t, store)
	result, err := service.ProposeProductionPlan(context.Background(),
		planCommand(`{"title":"候选后绑骨","steps":[`+candidateGroup+`,{"capability":"rigging","purpose":"绑骨"}],`+
			`"correction_capabilities":["rigging"],"contingencies":[`+
			`{"id":"fix@a","trigger":["task_failed"],"step":{"capability":"rigging","purpose":"重新绑骨"}},`+
			`{"id":"fix@b","trigger":["task_failed"],"step":{"capability":"rigging","purpose":"再绑骨"}}],`+repairBudgets+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Error, "must not contain @") || len(store.plans) != 0 {
		t.Fatalf("result = %+v, plans = %d, want the plan refused", result, len(store.plans))
	}
}

func TestProductionPlanQuotesOneRepairWhenThereIsOnlyOneProviderOrOneService(t *testing.T) {
	namedRepair := `"correction_capabilities":["rigging"],` +
		`"contingencies":[{"id":"retry","trigger":["task_failed"],"step":{"capability":"rigging","model":"hyper3d-rig","purpose":"重新绑骨"}}],`
	for name, testCase := range map[string]struct{ steps, extra string }{
		"candidates of one provider": {`{"capability":"text-to-3d","purpose":"候选","model":"tripo-3d","candidates":{"source":"seed","count":2}},` +
			`{"capability":"rigging","purpose":"绑骨"}`, riggingRepair},
		// The person's own service is one quote for every provider.
		"a repair that names its service": {candidateGroup + `,{"capability":"rigging","purpose":"绑骨"}`, namedRepair},
		// Remesh joins the providers into Meshy's before the rigging.
		"a provider-changing step before the rigging": {candidateGroup + `,{"capability":"remesh","purpose":"减面"},{"capability":"rigging","purpose":"绑骨"}`, riggingRepair},
	} {
		plan := proposeRepairs(t, testCase.steps, testCase.extra)
		if len(plan.Contingencies) != 1 {
			t.Fatalf("%s: contingencies = %+v, want one", name, plan.Contingencies)
		}
	}
}

// A repair is quoted at the providers the plan's own rigging step was quoted
// for, not the later providers: after a remesh the repair is Meshy's alone.
func TestProductionPlanRepairFollowsTheProvidersOfItsOwnStep(t *testing.T) {
	plan := proposeRepairs(t, candidateGroup+`,{"capability":"rigging","purpose":"绑骨"},{"capability":"remesh","purpose":"减面"}`,
		riggingRepair)
	if len(plan.Contingencies) != 2 || plan.Contingencies[1].Step.OfferingID != "hyper3d-rig" {
		t.Fatalf("contingencies = %+v, want the repairs of both providers the rigging step was quoted for", plan.Contingencies)
	}
}

// A provider whose repair cannot be quoted is left out with a WARN and does not
// refuse the plan, the same as its alternative step.
func TestProductionPlanSkipsARepairAlternativeThatCannotBeQuoted(t *testing.T) {
	for name, change := range map[string]func(*generation.Offering){
		"no price":         func(offering *generation.Offering) { offering.NativePricing = nil },
		"no service of it": func(offering *generation.Offering) { offering.Enabled = false },
	} {
		offerings := func() []generation.Offering {
			list := sourceProviderOfferings()
			for index := range list {
				if list[index].ID == "hyper3d-rig" {
					change(&list[index])
				}
			}
			return list
		}
		result, plans, logs := proposeWith(t, offerings, candidateGroup+`,{"capability":"rigging","purpose":"绑骨"}`, riggingRepair)
		if result.Error != "" || len(plans) != 1 {
			t.Fatalf("%s: an unquotable alternative refused the plan: %+v", name, result)
		}
		if len(plans[0].Contingencies) != 1 || plans[0].Contingencies[0].Step.OfferingID != "tripo-rig" {
			t.Fatalf("%s: contingencies = %+v, want only the Tripo repair", name, plans[0].Contingencies)
		}
		// One WARN for the skipped rigging alternative and one for the
		// skipped repair: the first alone must not satisfy the check.
		if strings.Count(logs, "level=WARN") < 2 || strings.Count(logs, "provider=hyper3d") < 2 {
			t.Fatalf("%s: the skipped repair was not logged: %q", name, logs)
		}
	}
	// The repair of the first provider is still refused when it cannot be quoted.
	offerings := func() []generation.Offering {
		list := sourceProviderOfferings()
		for index := range list {
			if list[index].ID == "tripo-rig" {
				list[index].NativePricing = nil
			}
		}
		return list
	}
	if result, plans, _ := proposeWith(t, offerings, candidateGroup+`,{"capability":"rigging","purpose":"绑骨"}`, riggingRepair); result.Error == "" || len(plans) != 0 {
		t.Fatalf("an unquotable first-provider repair was accepted: %+v", result)
	}
}

// #923: a later source without a provider (a model the platform made) keeps
// the default service, so the default's quote is added as an alternative like
// any other provider's, and it is not logged as a provider with no service of
// its own (#839: no "same provider" to keep).
func TestProductionPlanQuotesTheDefaultServiceForAPlatformMadeSource(t *testing.T) {
	offerings := func() []generation.Offering {
		return append(sourceProviderOfferings(), generation.Offering{ID: "local-3d", Revision: "v1", Capability: "text-to-3d",
			Enabled: true, ProviderID: "", Domain: generation.DomainModel3D, CreditsMetered: true,
			NativePricing: sourceProviderOfferings()[1].NativePricing})
	}
	result, plans, logs := proposeWith(t, offerings,
		`{"capability":"text-to-3d","purpose":"候选","candidates":{"source":"provider","models":["tripo-3d","local-3d"]}},`+
			`{"capability":"rigging","purpose":"绑骨"}`, riggingRepair)
	if result.Error != "" || len(plans) != 1 {
		t.Fatalf("proposal = %+v", result)
	}
	var rigging []budget.PlanStep
	for _, step := range plans[0].Steps {
		if step.Capability == "rigging" {
			rigging = append(rigging, step)
		}
	}
	if len(rigging) != 2 || rigging[0].Estimate != tripoRigQuote || rigging[0].Optional ||
		rigging[1].Estimate != meshyRigQuote || !rigging[1].Optional || rigging[1].OfferingID != "" {
		t.Fatalf("rigging steps = %+v, want Tripo's required quote and the default Meshy one as an optional alternative", rigging)
	}
	if strings.Contains(logs, "level=WARN") {
		t.Fatalf("a source without a provider was logged as one with no service of its own: %q", logs)
	}
	// The repair of the model the platform made runs at the default service too.
	if len(plans[0].Contingencies) != 2 || plans[0].Contingencies[1].Step.OfferingID != "meshy-rig" {
		t.Fatalf("contingencies = %+v, want the Tripo repair and the default Meshy one", plans[0].Contingencies)
	}
}
