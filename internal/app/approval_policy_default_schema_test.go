package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #150: the approval policy the shipped Product Schema declares. In budget
// ("approve") mode only the listed capabilities need a person (#702: strict
// asks for every step); Remesh,
// Rigging and Animation are approved by policy, so the Agent must never tell
// a person to switch a mode to "get a confirmation" for them.
func TestDefaultSchemaApprovalPolicyAutoApprovesRemeshRiggingAnimation(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	policy := approvalPolicyFromSchema(product.Application())
	if policy.DefaultMode != approvalpolicy.ModeAuto {
		t.Fatalf("default approval mode = %q, want auto (#406)", policy.DefaultMode)
	}
	for _, capability := range []string{"remesh", "rigging", "animation"} {
		if !slices.Contains(policy.KnownCapabilities, capability) {
			t.Fatalf("capability %q is not declared by the Schema", capability)
		}
		for _, mode := range []string{approvalpolicy.ModeAuto, approvalpolicy.ModeBudget} {
			if approvalpolicy.RequiresHuman(policy, mode, capability) {
				t.Errorf("%s needs a person in %s mode", capability, mode)
			}
		}
	}
	for _, capability := range []string{"text-to-3d", "image-to-3d", "image-to-splat", "retexture"} {
		if !approvalpolicy.RequiresHuman(policy, approvalpolicy.ModeManual, capability) {
			t.Errorf("%s is auto-approved in manual mode", capability)
		}
		if approvalpolicy.RequiresHuman(policy, approvalpolicy.ModeAuto, capability) {
			t.Errorf("%s needs a person in auto mode", capability)
		}
	}
}

// Tripo Rigging and decimation declare fixed additional export formats with extra
// credits, so the budget ("approve") mode still asks a person for those steps
// even though the capability itself is approved by policy. The Agent text states
// that exception. Strict asks for every step anyway (#702).
func TestDefaultSchemaTripoRiggingExtraCreditsNeedAPersonInBudgetMode(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	policy := approvalPolicyFromSchema(product.Application())
	// The default input carries fixed additional exports: Normalize refuses it until the extra spend is
	// consented to, which is the extra-credit exception the Agent text names.
	// Since #626 the step is priced natively, so the refusal is the Offering's
	// extra-credit consent message (a native price has no cost_policy messages).
	rigging, _ := product.Get("tripo/processing/rigging")
	consent := rigging.ExecutionMessages.ExtraCreditsConsentRequired
	_, _, err = product.Normalize("rigging", "tripo/processing/rigging", json.RawMessage(`{"source_task":"task-1"}`))
	if rigging.NativePricing == nil || consent == "" || err == nil || !strings.Contains(err.Error(), consent) {
		t.Fatalf("tripo/processing/rigging does not declare fixed extra credits: %v", err)
	}
	const extra = 1
	if approvalpolicy.RequiresHuman(policy, approvalpolicy.ModeBudget, "rigging") {
		t.Fatal("rigging itself needs a person")
	}
	// #799: the budget mode cards only the capability list, extra credits included.
	if approvalpolicy.RequiresHumanForExtraCredits(policy, approvalpolicy.ModeBudget, extra) {
		t.Fatal("budget mode asks a person for Tripo rigging extra credits")
	}
	if !approvalpolicy.RequiresHumanForExtraCredits(policy, approvalpolicy.ModeManual, extra) {
		t.Fatal("strict mode approves Tripo rigging extra credits without a person")
	}
	if !approvalpolicy.RequiresHuman(policy, approvalpolicy.ModeManual, "rigging") {
		t.Fatal("strict mode approves rigging without a person")
	}
	if approvalpolicy.RequiresHumanForExtraCredits(policy, approvalpolicy.ModeAuto, extra) {
		t.Fatal("auto mode asks a person for extra credits")
	}
}
