package tripo_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// The retention fields of the Tripo task object (#836). The official task
// lifecycle page (read 2026-12-04): files_expire_at is the deadline in ISO 8601
// UTC and the one to rely on; once it has passed files_expired is true and the
// output field is omitted, while the task still answers 200 with its status.

func observeRetention(t *testing.T, data map[string]any) generation.Observation {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		data["task_id"], data["status"], data["progress"] = "tripo-42", "success", 100
		writeEnvelope(w, data)
	}))
	defer upstream.Close()
	adapter := newAdapter(t, upstream)
	observed, err := adapter.Observe(context.Background(), generation.ObserveRequest{
		TaskID: "task", AttemptID: "attempt", Offering: tripoOffering(generation.TextTo3D),
		Job: generation.UpstreamJob{ProviderID: "tripo", RemoteID: "tripo-42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return observed
}

func TestFilesExpireAtIsKeptOnEveryClaim(t *testing.T) {
	observed := observeRetention(t, map[string]any{
		"files_expired": false, "files_expire_at": "2026-12-12T00:00:00Z",
		"output": map[string]any{
			"pbr_model_url":      "https://tripo3d.ai/m.glb",
			"rendered_image_url": "https://tripo3d.ai/r.webp",
		},
	})
	if observed.Phase != generation.UpstreamCompleted || observed.ResultExpired || len(observed.Artifacts) < 2 {
		t.Fatalf("observation = %#v", observed)
	}
	want := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	for _, claim := range observed.Artifacts {
		if claim.ExpiresAt == nil || !claim.ExpiresAt.Equal(want) {
			t.Fatalf("claim %s expires at %v, want the upstream's files_expire_at %s", claim.ID, claim.ExpiresAt, want)
		}
	}
}

func TestFilesExpiredIsReportedWithoutClaims(t *testing.T) {
	observed := observeRetention(t, map[string]any{
		"files_expired": true, "files_expire_at": "2026-12-01T00:00:00Z",
	})
	if observed.Phase != generation.UpstreamCompleted || !observed.ResultExpired {
		t.Fatalf("an expired task must be a completed job whose result is gone: %#v", observed)
	}
	if len(observed.Artifacts) != 0 || observed.Failure != nil {
		t.Fatalf("artifacts %v, failure %v: the kernel decides the terminal reason", observed.Artifacts, observed.Failure)
	}
}

// An unreadable deadline is dropped, not guessed: the Plinth window stays in force.
func TestUnreadableFilesExpireAtIsIgnored(t *testing.T) {
	observed := observeRetention(t, map[string]any{
		"files_expire_at": "next tuesday",
		"output":          map[string]any{"pbr_model_url": "https://tripo3d.ai/m.glb"},
	})
	if observed.ResultExpired || len(observed.Artifacts) == 0 {
		t.Fatalf("observation = %#v", observed)
	}
	for _, claim := range observed.Artifacts {
		if claim.ExpiresAt != nil {
			t.Fatalf("claim %s got a deadline from an unreadable value: %v", claim.ID, claim.ExpiresAt)
		}
	}
}

// A task object without the fields (an older response) behaves as before.
func TestTaskWithoutRetentionFieldsIsUnchanged(t *testing.T) {
	observed := observeRetention(t, map[string]any{
		"output": map[string]any{"pbr_model_url": "https://tripo3d.ai/m.glb"},
	})
	if observed.Phase != generation.UpstreamCompleted || observed.ResultExpired || len(observed.Artifacts) == 0 {
		t.Fatalf("observation = %#v", observed)
	}
	for _, claim := range observed.Artifacts {
		if claim.ExpiresAt != nil {
			t.Fatalf("claim %s has a deadline nobody reported: %v", claim.ID, claim.ExpiresAt)
		}
	}
}

// A deadline of another JSON type is dropped like an unreadable one; it must
// not fail decoding of the whole task object.
func TestNonStringFilesExpireAtIsIgnored(t *testing.T) {
	observed := observeRetention(t, map[string]any{
		"files_expire_at": 1765497600,
		"output":          map[string]any{"pbr_model_url": "https://tripo3d.ai/m.glb"},
	})
	if observed.ResultExpired || len(observed.Artifacts) == 0 {
		t.Fatalf("observation = %#v", observed)
	}
	for _, claim := range observed.Artifacts {
		if claim.ExpiresAt != nil {
			t.Fatalf("claim %s got a deadline from a non-string value: %v", claim.ID, claim.ExpiresAt)
		}
	}
}

// An Offering that converts its result before completing reports an expired
// base as it is, and starts no conversion of files that are gone.
func TestExpiredBaseStartsNoConversion(t *testing.T) {
	var converts atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tasks/base":
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{
				"task_id": "base", "status": "success", "progress": 100,
				"files_expired": true, "files_expire_at": "2026-12-01T00:00:00Z",
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/models/convert":
			converts.Add(1)
			writeJSON(w, map[string]any{"code": 0, "data": map[string]any{"task_id": "child"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := c.Get("tripo/tripo-v3.1-full/text-to-3d")
	if !ok {
		t.Fatal("missing full-format offering")
	}
	observed, err := newAdapter(t, upstream).Observe(context.Background(), generation.ObserveRequest{
		AttemptID: "attempt", Offering: offering, Input: fullTextFrozenInput(t, c),
		Job: generation.UpstreamJob{ProviderID: "tripo", RemoteID: "base"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if observed.Phase != generation.UpstreamCompleted || !observed.ResultExpired || len(observed.Artifacts) != 0 {
		t.Fatalf("observation = %#v", observed)
	}
	if n := converts.Load(); n != 0 {
		t.Fatalf("%d conversions started for an expired base", n)
	}
}
