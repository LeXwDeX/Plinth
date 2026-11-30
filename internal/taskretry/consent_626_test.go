package taskretry

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// pricedKernel is the fake kernel plus what the #626 consent reads from the
// real one: the current Offering of an id, and the submission-time consent
// check PrepareInput runs (check sees the input the retry prepares).
type pricedKernel struct {
	*fakeKernel
	offerings map[generation.OfferingID]generation.Offering
	check     func(generation.PrepareInputCommand) error
	checked   []json.RawMessage
}

func (k *pricedKernel) Offering(id generation.OfferingID) (generation.Offering, bool) {
	offering, ok := k.offerings[id]
	return offering, ok
}

func (k *pricedKernel) PrepareInput(ctx context.Context, cmd generation.PrepareInputCommand) (generation.PreparedInput, error) {
	k.checked = append(k.checked, cmd.Input)
	if err := k.check(cmd); err != nil {
		return generation.PreparedInput{}, err
	}
	return k.fakeKernel.PrepareInput(ctx, cmd)
}

// The consent a retry sets never lifts the extra-credit limit: a failed task
// whose extras exceed the Offering's bound is refused before any grant or task.
func TestRetryConsentCannotExceedTheExtraCreditLimit(t *testing.T) {
	high := schema.ParameterCondition{Parameter: "quality", Operator: "equals", Value: json.RawMessage(`"high"`)}
	for name, offering := range map[string]generation.Offering{
		"legacy": {ID: "legacy-priced", Capability: generation.TextTo3D, CreditsMetered: true,
			Cost: &schema.CostDeclaration{BaseCredits: 10, ExtraCredits: 30, ExtraWhen: []schema.ParameterCondition{high},
				ConsentParameter: "authorize_extra_credits"},
			CostPolicy: &schema.CostPolicy{MaxAuthorizedExtraCredits: 20}},
		"native": {ID: "native-priced", Capability: generation.TextTo3D, CreditsMetered: true,
			NativePricing: &schema.NativePricing{Version: 1, Unit: "meshy.credit", UnitLabel: "Meshy credits", BaseAmount: "20",
				Components:       []schema.NativePriceComponent{{ID: "quality", Label: "高质量", Amount: "10", When: &high}},
				ConsentParameter: "authorize_extra_credits", MaxAuthorizedExtraAmount: "5"}},
	} {
		t.Run(name, func(t *testing.T) {
			task := failed("t1", "owner-a")
			task.Capability, task.Offering = generation.TextTo3D, generation.Offering{ID: offering.ID}
			task.Input = json.RawMessage(`{"prompt":"a fox","quality":"high"}`)
			kernel := &pricedKernel{fakeKernel: newKernel(task),
				offerings: map[generation.OfferingID]generation.Offering{offering.ID: offering},
				check: func(cmd generation.PrepareInputCommand) error {
					_, err := catalog.AuthorizeExtraCredits(offering, cmd.Input)
					return err
				}}
			grants := newGrants(true)
			svc, err := New(Config{Kernel: kernel, Grants: grants, Origins: fakeOrigins{grants: grants},
				OperationID: func(id generation.PreparedInputID) string { return "task:" + string(id) }})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Retry(context.Background(), human("owner-a"), "t1"); err == nil {
				t.Fatal("an over-limit retry was accepted")
			}
			var input map[string]any
			if len(kernel.checked) != 1 || json.Unmarshal(kernel.checked[0], &input) != nil || input["authorize_extra_credits"] != true {
				t.Fatalf("the refused input must carry the consent: %s", kernel.checked)
			}
			if len(kernel.prepares) != 0 || grants.prepares != 0 || len(kernel.submits) != 0 {
				t.Fatalf("prepares=%d grants=%d submits=%d", len(kernel.prepares), grants.prepares, len(kernel.submits))
			}
		})
	}
}
