package taskreroll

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
// check PrepareInput runs (check sees the input the reroll prepares).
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

func pricedService(t *testing.T, kernel *pricedKernel, grants *fakeGrants, offering generation.OfferingID, input string) *Service {
	t.Helper()
	kernel.prepared = map[generation.PreparedInputID]generation.PreparedInput{
		"frozen-t1": {ID: "frozen-t1", OwnerID: "owner-a", SessionID: "session-1", Capability: generation.TextTo3D,
			OfferingID: offering, OfferingRevision: "rev-1", NormalizedInput: json.RawMessage(input), InputHash: "hash"},
	}
	svc, err := New(Config{
		Kernel: kernel, Grants: grants,
		Origins:     fakeOrigins{grants: grants, prepared: map[string]string{"t1": "frozen-t1"}},
		Schema:      rerollSchema,
		OperationID: func(id generation.PreparedInputID) string { return "task:" + string(id) },
		Seed:        func(min, max int) int { return max },
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func pricedTask(offering generation.OfferingID) generation.Task {
	return generation.Task{ID: "t1", OwnerID: "owner-a", SessionID: "session-1", Capability: generation.TextTo3D,
		Offering: generation.Offering{ID: offering}, State: generation.TaskSucceeded}
}

// #626: a Meshy 7.1 task frozen before its Offering quoted extras has no
// consent in its input. Its reroll prepares the input with the consent (the
// real Catalog check accepts it), and the grant still follows the session's
// approval mode: in manual mode the reroll waits on the card, nothing is submitted.
func TestRerollOfAHistoricalMeshyTaskConsentsAndStillWaitsForTheCard(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const id = generation.OfferingID("meshy/meshy-7.1/text-to-3d")
	offering, ok := product.Get(id)
	if !ok || offering.ExtraConsentParameter() != "authorize_extra_credits" {
		t.Fatalf("Meshy 7.1 text-to-3d consent = %q", offering.ExtraConsentParameter())
	}
	const historical = `{"prompt":"a fox"}`
	if _, _, err := product.Normalize(generation.TextTo3D, id, json.RawMessage(historical)); err == nil {
		t.Fatal("the historical input without consent must be refused on its own")
	}
	kernel := &pricedKernel{fakeKernel: newKernel(pricedTask(id)),
		offerings: map[generation.OfferingID]generation.Offering{id: offering},
		check: func(cmd generation.PrepareInputCommand) error {
			_, _, err := product.Normalize(cmd.Capability, cmd.OfferingID, cmd.Input)
			return err
		}}
	grants := newGrants(false)
	svc := pricedService(t, kernel, grants, id, historical)

	result, err := svc.Reroll(context.Background(), human("owner-a"), "t1", "client-1")
	if err != nil || result.Waiting == nil || result.TaskID != "" {
		t.Fatalf("reroll = %+v err=%v, want waiting for the card", result, err)
	}
	var input map[string]any
	if len(kernel.prepares) != 1 || json.Unmarshal(kernel.prepares[0].Input, &input) != nil ||
		input["authorize_extra_credits"] != true || input["prompt"] != "a fox" {
		t.Fatalf("prepared input = %+v", kernel.prepares)
	}
	if grants.prepares != 1 || len(kernel.submits) != 0 {
		t.Fatalf("grants=%d submits=%d, want one pending grant and nothing submitted", grants.prepares, len(kernel.submits))
	}
}

// The consent a reroll sets never lifts the extra-credit limit: an input whose
// extras exceed the Offering's bound is refused before any grant or task.
func TestRerollConsentCannotExceedTheExtraCreditLimit(t *testing.T) {
	for name, offering := range overLimitOfferings() {
		t.Run(name, func(t *testing.T) {
			kernel := &pricedKernel{fakeKernel: newKernel(pricedTask(offering.ID)),
				offerings: map[generation.OfferingID]generation.Offering{offering.ID: offering},
				check: func(cmd generation.PrepareInputCommand) error {
					_, err := catalog.AuthorizeExtraCredits(offering, cmd.Input)
					return err
				}}
			grants := newGrants(true)
			svc := pricedService(t, kernel, grants, offering.ID, `{"prompt":"a fox","quality":"high"}`)
			if _, err := svc.Reroll(context.Background(), human("owner-a"), "t1", "client-1"); err == nil {
				t.Fatal("an over-limit reroll was accepted")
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

// overLimitOfferings quote more extra than they may authorise when quality is
// high: a legacy cost above cost_policy, and a native price whose consent
// bound is below its components.
func overLimitOfferings() map[string]generation.Offering {
	high := schema.ParameterCondition{Parameter: "quality", Operator: "equals", Value: json.RawMessage(`"high"`)}
	return map[string]generation.Offering{
		"legacy": {ID: "legacy-priced", Capability: generation.TextTo3D, CreditsMetered: true,
			Cost: &schema.CostDeclaration{BaseCredits: 10, ExtraCredits: 30, ExtraWhen: []schema.ParameterCondition{high},
				ConsentParameter: "authorize_extra_credits"},
			CostPolicy: &schema.CostPolicy{MaxAuthorizedExtraCredits: 20}},
		"native": {ID: "native-priced", Capability: generation.TextTo3D, CreditsMetered: true,
			NativePricing: &schema.NativePricing{Version: 1, Unit: "meshy.credit", UnitLabel: "Meshy credits", BaseAmount: "20",
				Components:       []schema.NativePriceComponent{{ID: "quality", Label: "高质量", Amount: "10", When: &high}},
				ConsentParameter: "authorize_extra_credits", MaxAuthorizedExtraAmount: "5"}},
	}
}
