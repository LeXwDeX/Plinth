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
