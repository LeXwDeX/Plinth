package generation_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// switchableRegistry lets a test take the adapters away after a Task was
// accepted: a connection the Catalog no longer declares, a Provider that was
// turned off.
type switchableRegistry struct {
	generation.ProviderRegistry
	gone atomic.Bool
}

func (r *switchableRegistry) Provider(offering generation.Offering) (generation.ProviderPort, bool) {
	if r.gone.Load() {
		return nil, false
	}
	return r.ProviderRegistry.Provider(offering)
}

// #1169: a Task whose adapter is not registered used to fail with a hardcoded
// Chinese sentence that named the internal adapter key, and that sentence
// reached an English session's next Agent prompt. The failure now carries the
// Schema reason (the wording is the Catalog's, per language); the adapter key
// goes to the log only. The class stays internal and is not retried.
func TestUnregisteredAdapterFailsWithTheSchemaReasonAndNoAdapterKey1169(t *testing.T) {
	t.Parallel()
	logs := &lockedBuffer{}
	registry := &switchableRegistry{}
	h := newConfiguredHarness(t, mock.New(), nil, func(dependencies *generation.Dependencies) {
		registry.ProviderRegistry = dependencies.Providers
		dependencies.Providers = registry
		dependencies.Logger = slog.New(slog.NewTextHandler(logs, nil))
	})
	ctx := context.Background()
	id := submitMeshyPrompt(t, h, "adapter goes away before the first attempt")
	registry.gone.Store(true)

	task := h.runUntilTerminal(t, "owner-a", id)
	if task.State != generation.TaskFailed || task.Failure == nil {
		t.Fatalf("state=%s failure=%#v", task.State, task.Failure)
	}
	failure := task.Failure
	if failure.Class != generation.FailureInternal || failure.Retryable ||
		failure.Reason != generation.FailureReasonAdapterUnavailable {
		t.Fatalf("failure=%#v", failure)
	}
	aggregate, err := h.repository.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	adapterKey := aggregate.Task.Offering.AdapterKey
	if adapterKey == "" {
		t.Fatal("the Offering has no adapter key to look for")
	}
	if strings.Contains(failure.SafeDetail, adapterKey) || strings.Contains(failure.SafeDetail, "未注册") {
		t.Fatalf("SafeDetail leaks the adapter key or Go-side Chinese: %q", failure.SafeDetail)
	}
	events, err := h.repository.Events(ctx, "owner-a", id, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	for _, event := range events {
		if event.Type == "attempt.adapter_missing" {
			seen = true
		}
		if bytes.Contains(event.Data, []byte(adapterKey)) {
			t.Fatalf("event %s carries the adapter key: %s", event.Type, event.Data)
		}
	}
	if !seen {
		t.Fatalf("no attempt.adapter_missing event among %d events", len(events))
	}
	if !strings.Contains(logs.String(), adapterKey) {
		t.Fatalf("the operator log does not name the adapter key:\n%s", logs.String())
	}

	// The reason is Schema copy in both languages, with no placeholder.
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(taskCatalog.Application())
	if err != nil {
		t.Fatal(err)
	}
	zh := texts.Message("zh-CN", failure.Reason)
	en := texts.Message("en", failure.Reason)
	if zh == "" || en == "" || zh == en || strings.Contains(zh+en, "{") || strings.Contains(zh+en, adapterKey) {
		t.Fatalf("reason copy zh=%q en=%q", zh, en)
	}
}

// #1169: the adapter can also go away after the upstream took the job, while
// the Task is observed or its results are downloaded. Those exits fail the
// same way: a Schema reason (the one that warns of a possible charge, #1196),
// no adapter key in the failure or its events.
func TestUnregisteredAdapterAfterStartFailsWithTheSchemaReason1169(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for steps := 1; steps <= 6; steps++ {
		logs := &lockedBuffer{}
		registry := &switchableRegistry{}
		h := newConfiguredHarness(t, mock.New(), nil, func(dependencies *generation.Dependencies) {
			registry.ProviderRegistry = dependencies.Providers
			dependencies.Providers = registry
			dependencies.Logger = slog.New(slog.NewTextHandler(logs, nil))
		})
		ctx := context.Background()
		id := submitMeshyPrompt(t, h, "adapter goes away after the upstream took the job")
		for range steps {
			h.reconcile(t)
		}
		before, err := h.module.Get(ctx, "owner-a", id)
		if err != nil {
			t.Fatal(err)
		}
		if before.State.Terminal() {
			break
		}
		registry.gone.Store(true)
		task := h.runUntilTerminal(t, "owner-a", id)
		aggregate, err := h.repository.Load(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		adapterKey := aggregate.Task.Offering.AdapterKey
		events, err := h.repository.Events(ctx, "owner-a", id, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		exit := ""
		for _, event := range events {
			if strings.HasSuffix(event.Type, ".adapter_missing") {
				exit = event.Type
			}
			if bytes.Contains(event.Data, []byte(adapterKey)) {
				t.Fatalf("after %d steps: event %s carries the adapter key: %s", steps, event.Type, event.Data)
			}
		}
		if exit == "" {
			continue // the Task finished without reading the adapter again
		}
		seen[exit] = true
		failure := task.Failure
		if task.State != generation.TaskFailed || failure == nil || failure.Class != generation.FailureInternal ||
			failure.Retryable || failure.Reason != generation.FailureReasonAdapterUnavailableAfterSubmit ||
			strings.Contains(failure.SafeDetail, adapterKey) || strings.Contains(failure.SafeDetail, "未注册") {
			t.Fatalf("after %d steps (%s): state=%s failure=%#v", steps, exit, task.State, failure)
		}
		if !strings.Contains(logs.String(), adapterKey) || !strings.Contains(logs.String(), string(id)) {
			t.Fatalf("after %d steps: the operator log does not name the Task and the adapter key:\n%s", steps, logs.String())
		}
	}
	for _, exit := range []string{"attempt.adapter_missing", "materialization.adapter_missing"} {
		if !seen[exit] {
			t.Errorf("no step count reached the %s exit (seen %v)", exit, seen)
		}
	}
}

// #1169: a refetch reads through its source's Offering. When that adapter is
// gone by the time the refetch Task starts, the refetch fails with the Schema
// reason, and the log names the refetch Task that failed, not its source.
func TestUnregisteredAdapterFailsARefetchWithTheSchemaReason1169(t *testing.T) {
	t.Parallel()
	logs := &lockedBuffer{}
	registry := &switchableRegistry{}
	var store *switchableStore
	h := newConfiguredHarness(t, &countingPort{ProviderPort: mock.New()}, nil, func(dependencies *generation.Dependencies) {
		store = &switchableStore{AssetStore: dependencies.Assets}
		dependencies.Assets = store
		registry.ProviderRegistry = dependencies.Providers
		dependencies.Providers = registry
		dependencies.Logger = slog.New(slog.NewTextHandler(logs, nil))
	})
	ctx := context.Background()
	source := failAfterUpstream(t, h, store)
	result, err := h.module.RefetchUpstreamResult(ctx, "owner-a", source.ID, generation.RefetchByOwner)
	if err != nil || result.TaskID == "" {
		t.Fatalf("refetch = %#v, %v", result, err)
	}
	registry.gone.Store(true)
	refetch := h.runUntilTerminal(t, "owner-a", result.TaskID)
	failure := refetch.Failure
	if refetch.State != generation.TaskFailed || failure == nil || failure.Class != generation.FailureInternal ||
		failure.Retryable || failure.Reason != generation.FailureReasonAdapterUnavailable {
		t.Fatalf("refetch state=%s failure=%#v", refetch.State, failure)
	}
	adapterKey := source.Offering.AdapterKey
	if adapterKey == "" || strings.Contains(failure.SafeDetail, adapterKey) || strings.Contains(failure.SafeDetail, "未注册") {
		t.Fatalf("adapter key %q, SafeDetail %q", adapterKey, failure.SafeDetail)
	}
	events, err := h.repository.Events(ctx, "owner-a", result.TaskID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if bytes.Contains(event.Data, []byte(adapterKey)) {
			t.Fatalf("event %s carries the adapter key: %s", event.Type, event.Data)
		}
	}
	var named bool
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "adapter_key="+adapterKey) {
			named = true
			if !strings.Contains(line, "task_id="+string(result.TaskID)) {
				t.Fatalf("the adapter log line does not name the refetch Task %s: %s", result.TaskID, line)
			}
		}
	}
	if !named {
		t.Fatalf("the operator log does not name the adapter key:\n%s", logs.String())
	}
}
