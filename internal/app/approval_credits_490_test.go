package app

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #799: the shipped Catalog cards only the modeling 3D steps in the budget
// ("approve") mode, whatever a step costs. The processing capabilities (remesh,
// rigging, animation, segmentation, model-split and the rest) and 2D are
// approved automatically with no credit threshold: the person should not have
// to work out how many credits a step is worth a card. The strict mode still
// asks for every step and auto never asks. This walks every enabled Offering of
// the default Catalog, so a new capability cannot drift into a card (or out of
// one) without this test saying so.
func TestShippedSchemaCardsOnlyModelingSteps(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	policy := approvalPolicyFromSchema(product.Application())
	modeling := map[string]bool{"text-to-3d": true, "image-to-3d": true, "image-to-splat": true, "retexture": true}
	listed := map[string]bool{}
	for _, capability := range policy.ManualApprovalCapabilities {
		listed[capability] = true
	}
	if len(listed) != len(modeling) || len(policy.ManualApprovalCapabilities) != len(modeling) {
		t.Fatalf("manual approval capabilities = %v, want exactly %v", policy.ManualApprovalCapabilities, modeling)
	}
	for capability := range modeling {
		if !listed[capability] {
			t.Fatalf("manual approval capabilities = %v, missing %s", policy.ManualApprovalCapabilities, capability)
		}
	}
	offerings := product.List("")
	if len(offerings) == 0 {
		t.Fatal("default Catalog has no enabled Offering")
	}
	carded := map[string]bool{}
	for _, offering := range offerings {
		capability := string(offering.Capability)
		for _, credits := range []int{0, 5, 50, 5000, 1000000} {
			if got := approvalpolicy.RequiresHumanForCredits(policy, approvalpolicy.ModeBudget, capability, credits); got != modeling[capability] {
				t.Errorf("budget mode, %s at %d credits: carded = %v, want %v", capability, credits, got, modeling[capability])
			}
			if approvalpolicy.RequiresHumanForCredits(policy, approvalpolicy.ModeAuto, capability, credits) {
				t.Errorf("auto mode carded %s at %d credits", capability, credits)
			}
			if !approvalpolicy.RequiresHumanForCredits(policy, approvalpolicy.ModeManual, capability, credits) {
				t.Errorf("strict mode did not card %s at %d credits", capability, credits)
			}
		}
		if modeling[capability] {
			carded[capability] = true
		}
	}
	if len(carded) == 0 {
		t.Fatal("no enabled Offering of a modeling capability: the test checked nothing that is carded")
	}
	// A capability the Schema does not know is still never auto-approved.
	if !approvalpolicy.RequiresHumanForCredits(policy, approvalpolicy.ModeBudget, "text-to-video", 1) {
		t.Error("budget mode auto-approved a capability the Schema does not know")
	}
}

// #702: the checkpoint windows declared by approval_policy.generation_checkpoint
// reach the assembled policy: auto and budget ask once every 100 approved steps.
func TestShippedSchemaCheckpointWindows(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	policy := approvalPolicyFromSchema(product.Application())
	for _, mode := range []string{approvalpolicy.ModeAuto, approvalpolicy.ModeBudget} {
		if !policy.CheckpointDue(mode, 100) || policy.CheckpointDue(mode, 101) || policy.CheckpointDue(mode, 0) {
			t.Errorf("%s window is not 100: %v", mode, policy.Checkpoints)
		}
	}
	if policy.CheckpointDue(approvalpolicy.ModeManual, 100) {
		t.Error("strict mode has a checkpoint window")
	}
}

// #808: approval_policy.series_continuation reaches the assembled policy: the
// auto and approve modes go on with every view of a 2D series, the strict mode
// after a person approved the first one, and a 3D step never continues a series.
func TestShippedSchemaSeriesContinuation(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	policy := approvalPolicyFromSchema(product.Application())
	want := map[string]string{
		approvalpolicy.ModeAuto:   approvalpolicy.SeriesEveryView,
		approvalpolicy.ModeBudget: approvalpolicy.SeriesEveryView,
		approvalpolicy.ModeManual: approvalpolicy.SeriesAfterFirstApproval,
	}
	for mode, series := range want {
		if got := policy.SeriesContinuation(mode, "image-to-image"); got != series {
			t.Errorf("%s image-to-image series = %q, want %q (policy %v)", mode, got, series, policy.Series)
		}
		if got := policy.SeriesContinuation(mode, "image-to-3d"); mode != approvalpolicy.ModeAuto && got != "" {
			t.Errorf("%s image-to-3d series = %q, want none", mode, got)
		}
	}
}
