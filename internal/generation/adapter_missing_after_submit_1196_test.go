package generation_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// adapterMissingHarness is a harness whose adapters a test can take away, as a
// restart with a connection removed or a Provider turned off does.
func adapterMissingHarness(t *testing.T, adapter generation.ProviderPort, configure func(*generation.Dependencies)) (*harness, *switchableRegistry) {
	t.Helper()
	registry := &switchableRegistry{}
	h := newConfiguredHarness(t, adapter, nil, func(dependencies *generation.Dependencies) {
		if configure != nil {
			configure(dependencies)
		}
		registry.ProviderRegistry = dependencies.Providers
		dependencies.Providers = registry
	})
	return h, registry
}

// adapterMissingExit is the *.adapter_missing event a Task ended with, or "".
func adapterMissingExit(t *testing.T, h *harness, id generation.TaskID) string {
	t.Helper()
	events, err := h.repository.Events(context.Background(), "owner-a", id, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if strings.HasSuffix(event.Type, ".adapter_missing") {
			return event.Type
		}
	}
	return ""
}

// #1196: an adapter found missing before the submission charged nothing; one
// found missing while the accepted job is observed or its result downloaded may
// leave a charge behind, and the reason says so. Only the reason differs: both
// failures stay internal, not retryable and not ambiguous.
func TestAdapterMissingReasonFollowsTheSubmission1196(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for steps := 0; steps <= 6; steps++ {
		h, registry := adapterMissingHarness(t, mock.New(), nil)
		id := submitMeshyPrompt(t, h, "adapter goes away")
		for range steps {
			h.reconcile(t)
		}
		before, err := h.module.Get(context.Background(), "owner-a", id)
		if err != nil {
			t.Fatal(err)
		}
		if before.State.Terminal() {
			break
		}
		registry.gone.Store(true)
		task := h.runUntilTerminal(t, "owner-a", id)
		exit := adapterMissingExit(t, h, id)
		if exit == "" {
			continue // the Task finished without reading the adapter again
		}
		want, phase := generation.FailureReasonAdapterUnavailableAfterSubmit, string(before.State)+" "+exit
		if before.State == generation.TaskQueued {
			want = generation.FailureReasonAdapterUnavailable
		}
		seen[phase] = true
		failure := task.Failure
		if task.State != generation.TaskFailed || failure == nil || failure.Reason != want {
			t.Fatalf("%s: state=%s failure=%#v, want reason %s", phase, task.State, failure, want)
		}
		if failure.Class != generation.FailureInternal || failure.Retryable || failure.Ambiguous ||
			failure.SafeDetail != "adapter_unregistered" {
			t.Fatalf("%s: the classification changed: %#v", phase, failure)
		}
	}
	for _, phase := range []string{
		string(generation.TaskQueued) + " attempt.adapter_missing",
		string(generation.TaskRunning) + " attempt.adapter_missing",
		string(generation.TaskMaterializing) + " materialization.adapter_missing",
	} {
		if !seen[phase] {
			t.Errorf("no step count reached %q (seen %v)", phase, seen)
		}
	}
}

// vanishingAdapterPort takes the adapters away as soon as the upstream was read
// once more, so a refetch Task finds none when it downloads.
type vanishingAdapterPort struct {
	generation.ProviderPort
	armed    atomic.Bool
	registry *switchableRegistry
}

func (p *vanishingAdapterPort) Observe(ctx context.Context, request generation.ObserveRequest) (generation.Observation, error) {
	observation, err := p.ProviderPort.Observe(ctx, request)
	if p.armed.Load() {
		p.registry.gone.Store(true)
	}
	return observation, err
}

// #1196: a refetch submits nothing and costs nothing, so its missing adapter
// never reads as a possible charge, not even in the download stage.
func TestAdapterMissingInARefetchDownloadNamesNoCharge1196(t *testing.T) {
	t.Parallel()
	port := &vanishingAdapterPort{ProviderPort: mock.New()}
	var store *switchableStore
	h, registry := adapterMissingHarness(t, port, func(dependencies *generation.Dependencies) {
		store = &switchableStore{AssetStore: dependencies.Assets}
		dependencies.Assets = store
	})
	port.registry = registry
	source := failAfterUpstream(t, h, store)
	result, err := h.module.RefetchUpstreamResult(context.Background(), "owner-a", source.ID, generation.RefetchByOwner)
	if err != nil || result.TaskID == "" {
		t.Fatalf("refetch = %#v, %v", result, err)
	}
	port.armed.Store(true)
	refetch := h.runUntilTerminal(t, "owner-a", result.TaskID)
	if exit := adapterMissingExit(t, h, result.TaskID); exit != "materialization.adapter_missing" {
		t.Fatalf("exit = %q, failure=%#v", exit, refetch.Failure)
	}
	if refetch.Failure == nil || refetch.Failure.Reason != generation.FailureReasonAdapterUnavailable {
		t.Fatalf("refetch failure = %#v", refetch.Failure)
	}
}
