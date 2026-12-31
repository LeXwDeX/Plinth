package generation_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/providers/localmodel"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// #1196: a local conversion declares a cost of zero, so its adapter missing at
// the download never reads as a possible charge.
func TestAdapterMissingInAFreeLocalStepNamesNoCharge1196(t *testing.T) {
	t.Parallel()
	h, registry := adapterMissingHarness(t, mock.New(), func(deps *generation.Dependencies) {
		adapter, err := localmodel.New(localmodel.Config{Inputs: deps.Inputs, Assets: deps.Assets})
		if err != nil {
			t.Fatal(err)
		}
		if err := deps.Providers.(*providers.Registry).Register("local.model", adapter); err != nil {
			t.Fatal(err)
		}
	})
	ctx := context.Background()
	session := "generation-test-session:owner-a"
	h.submitFixtureState.ensureSession(t, ctx, h.repository, h.clock, "owner-a", session)
	prepared := prepareSourceAsset(t, h, "owner-a", session, "local/static-glb/to-gltf", uploadTriangleGLB(t, h, "owner-a"))
	accepted, err := h.module.SubmitPrepared(ctx, authorizePrepared(t, ctx, h.repository, prepared, "free-local"))
	if err != nil {
		t.Fatal(err)
	}
	h.reconcile(t)
	registry.gone.Store(true)
	task := h.runUntilTerminal(t, "owner-a", accepted.TaskID)
	if exit := adapterMissingExit(t, h, accepted.TaskID); exit != "materialization.adapter_missing" {
		t.Fatalf("exit = %q, failure=%#v", exit, task.Failure)
	}
	if task.Failure == nil || task.Failure.Reason != generation.FailureReasonAdapterUnavailable {
		t.Fatalf("failure = %#v", task.Failure)
	}
}
