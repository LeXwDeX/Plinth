package executiongrant

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// shippedPolicy is the approval policy the shipped Product Schema declares, built
// the way app.approvalPolicyFromSchema builds it (capability list, credit
// threshold and checkpoint windows).
func shippedPolicy(t *testing.T, product *catalog.Catalog) approvalpolicy.Policy {
	t.Helper()
	application := product.Application()
	declared := application.Chat.ApprovalPolicy
	var manual, known []string
	for _, capability := range declared.ManualApprovalCapabilities {
		manual = append(manual, string(capability))
	}
	for _, capability := range application.Capabilities {
		known = append(known, string(capability.ID))
	}
	if declared.ManualCreditsThreshold != 0 {
		t.Fatalf("shipped manual_credits_threshold = %d, want 0 (#799: no credit threshold)", declared.ManualCreditsThreshold)
	}
	return approvalpolicy.New(declared.DefaultMode, declared.Modes, manual, known).
		WithCreditsThreshold(declared.ManualCreditsThreshold).
		WithCheckpoints(declared.GenerationCheckpoint)
}

// #626 (2026-12-02 batch), accepted on purpose by the maintainer: in the
// "approve" (budget) mode a Tripo geometry step the person starts in the
// browser (the processing panel or a plan the person built, not a grant the
// Agent started) is approved by the policy. Before #626 its legacy estimate
// (base plus exports, 80-105 credits) reached manual_credits_threshold (20) and
// carded it; priced natively its EstimatedCredits is 0, so the threshold no
// longer applies, and the extra-spend rule covers only the Agent's grants. The
// person's own click is the consent and the panel shows the extra-credit
// checkbox (#700; the first batch's Tripo rigging, 45, was already approved
// this way). The same frozen step started by the Agent still waits on a card
// for its extra spend, and smartsegment-image stays carded by its listed
// image-to-3d capability.
//
// #799 supersedes the Agent half of this: the shipped threshold is 0 and the
// extra-spend rule applies to the strict mode only, so in the approve mode the
// Agent's step of the same frozen input is approved too, and so is a step with a
// legacy estimate of any size. Only the listed modeling capabilities card.
func TestBudgetBrowserTripoGeometryStepIsApprovedByPolicy(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	policy := shippedPolicy(t, product)
	for _, tc := range []struct {
		id     generation.OfferingID
		source string
		listed bool
	}{
		{"tripo/geometry/decimate-triangle", `"source_task":"owned"`, false},
		{"tripo/geometry/segment", `"source_task":"owned"`, false},
		{"tripo/geometry/complete", `"source_task":"owned"`, false},
		{"tripo/geometry/quick-cap", `"source_task":"owned"`, false},
		{"tripo/geometry/smartsegment-model", `"source_asset":"owned"`, false},
		{"tripo/geometry/smartsegment-image", `"image":"owned"`, true},
	} {
		t.Run(string(tc.id), func(t *testing.T) {
			offering, ok := product.Get(tc.id)
			if !ok {
				t.Fatalf("%s missing", tc.id)
			}
			frozen, normalized, err := product.Normalize(offering.Capability, offering.ID,
				json.RawMessage(`{`+tc.source+`,"authorize_extra_credits":true}`))
			if err != nil {
				t.Fatal(err)
			}
			quote, err := frozen.EvaluateNativeQuote(normalized)
			if err != nil {
				t.Fatal(err)
			}
			if extra, err := quote.HasExtra(); err != nil || !extra {
				t.Fatalf("the fixed exports must be an extra part: %+v %v", quote, err)
			}
			decide := func(source string, credits int) (Grant, *fakeGrantStore, error) {
				store := policyFixture(string(offering.Capability))
				store.grant.Source = source
				store.snapshot.CreditsMetered = true
				store.snapshot.EstimatedCredits = credits
				if credits == 0 {
					store.snapshot.NativeQuote = quote
				}
				service := Service{Grants: store, Prepared: store, Policy: policy}
				got, err := service.ApproveByPolicy(context.Background(), "owner-a", "request-a", approvalpolicy.ModeBudget)
				return got, store, err
			}

			got, store, err := decide(HumanBrowser, 0)
			if tc.listed {
				if !errors.Is(err, ErrHumanRequired) || store.approved != 0 {
					t.Fatalf("a listed capability lost its card: %+v %v", got, err)
				}
				return
			}
			if err != nil || got.Status != Approved || got.DecidedBy != PolicyActorPrefix+approvalpolicy.ModeBudget {
				t.Fatalf("browser step at %s %s: %+v %v, want approved by policy", quote.TotalAmount, quote.Unit, got, err)
			}
			// #799: the Agent's own step of the same frozen input is approved too.
			if got, _, err := decide(AgentPending, 0); err != nil || got.Status != Approved {
				t.Fatalf("agent step of a processing capability was carded in the approve mode: %+v %v", got, err)
			}
			// #799: no credit threshold, so even a large legacy estimate does not card.
			if got, _, err := decide(HumanBrowser, 80); err != nil || got.Status != Approved {
				t.Fatalf("a legacy-priced processing step was carded by credits: %+v %v", got, err)
			}
		})
	}
}
