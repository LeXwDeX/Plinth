package processing

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// priced1434 prices the fixture's Offering at 10 and extra more for "8k", and
// says what the given input costs then.
func priced1434(t *testing.T, service *Service, extra, input string) Price {
	t.Helper()
	products := service.catalog.(memoryCatalog)
	offering := products["retexture"]
	nativePrice("10")(&offering)
	offering.NativePricing.ConsentParameter, offering.NativePricing.MaxAuthorizedExtraAmount = "max_extra_credits", "10"
	offering.NativePricing.Components = []schema.NativePriceComponent{{ID: "texture-8k", Label: "8K", Amount: extra,
		When: &schema.ParameterCondition{Parameter: "resolution", Operator: "equals", Value: json.RawMessage(`"8k"`)}}}
	products["retexture"] = offering
	credits, quote, err := processingPrice(offering, json.RawMessage(input))
	if err != nil {
		t.Fatal(err)
	}
	return Price{credits, quote}
}

// #1434: a failed step is shown at the price of its own parameters today, and a
// retry at that price runs with one click. One that names another price, or none
// after a change, waits once at today's.
func TestARetryRunsAtThePriceShownWithItsExtras1434(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		today string
		seen  func(shown, before, plain *Price) *Price
		waits bool
	}{
		"unchanged, as shown":            {"5", func(shown, _, _ *Price) *Price { return shown }, false},
		"unchanged, no price named":      {"5", func(_, _, _ *Price) *Price { return nil }, false},
		"changed, as shown":              {"7", func(shown, _, _ *Price) *Price { return shown }, false},
		"changed, no price named":        {"7", func(_, _, _ *Price) *Price { return nil }, true},
		"changed after the page read it": {"7", func(_, before, _ *Price) *Price { return before }, true},
		"the Offering's default price":   {"5", func(_, _, plain *Price) *Price { return plain }, true},
	} {
		t.Run(name, func(t *testing.T) {
			service, _, failed := failedOldPlan(t, true)
			const input = `{"resolution":"8k","max_extra_credits":"10"}`
			before, plain := priced1434(t, service, "5", input), priced1434(t, service, "5", `{"resolution":"4k","max_extra_credits":"0"}`)
			store := service.store.(*memoryStore)
			stored := store.plans[failed.ID]
			stored.Steps[0].Input = json.RawMessage(input)
			stored.Steps[0].EstimatedCredits, stored.Steps[0].NativeQuote = before.EstimatedCredits, before.NativeQuote
			store.plans[failed.ID] = stored
			priced1434(t, service, tc.today, input)

			shown, err := service.Get(ctx, "owner", failed.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"5": "15", "7": "17"}[tc.today]
			if quote := shown.Steps[0].NativeQuote; quote == nil || quote.TotalAmount != want {
				t.Fatalf("shown at %+v, want %s", quote, want)
			}
			if kept := store.plans[failed.ID].Steps[0].NativeQuote.TotalAmount; kept != "15" {
				t.Fatalf("reading the plan stored the price %s", kept)
			}
			price := stepPrice(shown.Steps[0])
			retried, err := service.Retry(ctx, RetryCommand{OwnerID: "owner", PlanID: failed.ID, ExpectedPlanVersion: failed.Version,
				ExpectedOfferingRevision: "v1", ExpectedPrice: tc.seen(&price, &before, &plain)})
			if err != nil {
				t.Fatal(err)
			}
			if waits := retried.State == Paused && retried.Failure == ReasonOfferingChanged; waits != tc.waits || !tc.waits && retried.State != Pending {
				t.Fatalf("retried = %s %s, want waits %v", retried.State, retried.Failure, tc.waits)
			}
			if got := retried.Steps[0].NativeQuote.TotalAmount; got != want {
				t.Fatalf("priced at %s, want %s", got, want)
			}
		})
	}
}

// A continue is shown at the price it would be frozen at, not only a step that
// already stopped for its price: one click at that price runs it (#1434).
func TestAContinueRunsAtThePriceShown1434(t *testing.T) {
	service, _, plan := pricePauses["not approved, the service is unavailable"](t)
	setOffering(service, nativePrice("9"))
	shown, err := service.Get(context.Background(), plan.OwnerID, plan.ID)
	if err != nil || shown.Failure != plan.Failure || shown.Steps[0].NativeQuote.TotalAmount != "9" {
		t.Fatalf("shown = %+v, %v", shown, err)
	}
	continued, err := service.Resume(context.Background(), ResumeCommand{OwnerID: plan.OwnerID, PlanID: plan.ID, ExpectedPlanVersion: shown.Version,
		ExpectedOfferingRevision: string(service.catalog.(memoryCatalog)["step"].Revision), ExpectedPrice: priceShown(shown)})
	if err != nil || continued.State != Pending || continued.Steps[0].NativeQuote.TotalAmount != "9" {
		t.Fatalf("continued = %+v, %v", continued, err)
	}
}

// A step billed in credits is priced with the values its submission gets, so an
// extra that a fixed default always adds is in the price on its button (#1434).
func TestAStepInCreditsIsPricedWithItsDefaults1434(t *testing.T) {
	offering := generation.Offering{CreditsMetered: true, EstimatedCredits: 40,
		Cost:       &schema.CostDeclaration{ExtraCredits: 50, ExtraWhen: []schema.ParameterCondition{{Parameter: "complete", Operator: "truthy"}}},
		Parameters: []schema.Parameter{{Name: "complete", Type: "boolean", Fixed: true, Default: json.RawMessage(`true`)}}}
	if credits, _, err := processingPrice(offering, json.RawMessage(`{}`)); err != nil || credits != 90 || credits != offering.QuotedCredits() {
		t.Fatalf("priced at %d, quoted at %d, %v", credits, offering.QuotedCredits(), err)
	}
}
