// This test hand-builds its upstream instead of the Meshy fake (an exception to
// the fake/testkit rule in AGENTS.md). It covers only frozen pre-#835
// checkpoints of the retired two-stage flow, which no new task can reach: the
// fake still accepts the deprecated mode route, but its poll-driven state
// machine fixes IN_PROGRESS at 50 and serves the same model bytes for preview
// and refine, so it cannot pin the refine progress mapping (40 -> 70) or tell a
// delivered refine from a delivered preview, and seeding it would need the
// preview and refine creates this test asserts are never sent.
package meshy_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
)

// A Text to 3D snapshot frozen before #835 (refine_after_preview) names the
// untextured preview in its job; its result is the checkpointed refine. The
// one-call Adapter must read that refine or fail closed, never deliver the
// preview, never send the preview-only create, and resolve dependencies to it.
func TestLegacyTwoStageSnapshotNeverDeliversThePreview835(t *testing.T) {
	var posts atomic.Int32
	var upstream *httptest.Server
	upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			posts.Add(1)
			http.Error(w, "unexpected", http.StatusTeapot)
			return
		}
		switch r.URL.Path {
		case "/openapi/v2/text-to-3d/refine-7":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "refine-7", "status": "SUCCEEDED", "progress": 100,
				"model_urls": map[string]string{"glb": upstream.URL + "/refined.glb"},
			})
		case "/openapi/v2/text-to-3d/refine-8":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "refine-8", "status": "IN_PROGRESS", "progress": 40})
		case "/openapi/v2/text-to-3d/refine-9":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "refine-9", "status": "PENDING", "progress": 0})
		case "/openapi/v2/text-to-3d/preview-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "preview-1", "status": "SUCCEEDED", "progress": 100,
				"model_urls": map[string]string{"glb": upstream.URL + "/preview.glb"},
			})
		case "/refined.glb", "/preview.glb":
			w.Header().Set("Content-Type", "model/gltf-binary")
			_, _ = w.Write([]byte(r.URL.Path))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	parsed, _ := url.Parse(upstream.URL)
	adapter := newMeshyAdapter(t, meshy.Config{BaseURL: upstream.URL, APIKey: "meshy-key", HTTPClient: upstream.Client(), AllowHTTPAssets: true})
	offering := generation.Offering{
		ProviderID: "meshy", ModelID: "meshy-test", Capability: generation.TextTo3D, PollInterval: 3 * time.Second,
		AssetHosts:      []string{parsed.Hostname()},
		ProviderOptions: json.RawMessage(`{"endpoint":"text-to-3d","api_version":"v2","model_parameter":"ai_model","refine_after_preview":{"set":{"mode":"refine"},"source_parameter":"preview_task_id"},"result_assets":[{"path":"model_urls","role":"model","mode":"map"}]}`),
	}
	job := generation.UpstreamJob{ProviderID: "meshy", RemoteID: "preview-1"}
	ctx := context.Background()

	recorded := generation.ObserveRequest{TaskID: "t", AttemptID: "a", Offering: offering, Job: job, Opaque: json.RawMessage(`{"refine_task_id":"refine-7"}`)}
	observed, err := adapter.Observe(ctx, recorded)
	if err != nil {
		t.Fatal(err)
	}
	if observed.Phase != generation.UpstreamCompleted || len(observed.Artifacts) != 1 ||
		observed.Job == nil || observed.Job.RemoteID != "preview-1" || string(observed.Opaque) != string(recorded.Opaque) {
		t.Fatalf("recorded refine observation = %#v", observed)
	}
	body, _, err := adapter.OpenAsset(ctx, generation.OpenAssetRequest{Offering: offering, Claim: observed.Artifacts[0]})
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(body)
	_ = body.Close()
	if string(content) != "/refined.glb" {
		t.Fatalf("delivered %q, want the refine's model", content)
	}

	// A refine still under way keeps the attempt's second-half scale: running,
	// 50..100, never back to accepted (the kernel would drop it as stale).
	for remote, want := range map[string]int{"refine-8": 70, "refine-9": 50} {
		request := recorded
		request.Opaque = json.RawMessage(`{"refine_task_id":"` + remote + `"}`)
		observed, err := adapter.Observe(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		if observed.Phase != generation.UpstreamRunning || observed.Progress != want {
			t.Fatalf("%s in progress = %#v, want running at %d", remote, observed, want)
		}
	}
	if err := meshy.ValidateOffering(offering); err == nil || !strings.Contains(err.Error(), "refine_after_preview") {
		t.Fatalf("a live Offering may declare the retired refine_after_preview: %v", err)
	}

	for name, opaque := range map[string]string{
		"preview stage":   ``,
		"pending refine":  `{"stage":"text-to-3d.refine"}`,
		"refusals only":   `{"rate_limit_refusals":2}`,
		"broken snapshot": `{`,
	} {
		t.Run(name, func(t *testing.T) {
			request := recorded
			request.Opaque = json.RawMessage(opaque)
			observed, err := adapter.Observe(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			if observed.Phase != generation.UpstreamFailed || observed.Failure == nil || observed.Failure.Retryable || len(observed.Artifacts) != 0 {
				t.Fatalf("observation without a refine = %#v", observed)
			}
			// A pending refine POST may have been charged: ambiguous, as before #835.
			if pending := name == "pending refine"; pending != observed.Failure.Ambiguous ||
				pending != (observed.Failure.Class == generation.FailureSubmissionUnknown) {
				t.Fatalf("%s failure = %#v", name, observed.Failure)
			}
		})
	}

	if _, err := adapter.DecodeWebhook(ctx, generation.WebhookDecodeRequest{Offering: offering, Payload: json.RawMessage(`{"id":"preview-1","status":"SUCCEEDED"}`)}); !errors.Is(err, generation.ErrWebhookNotApplicable) {
		t.Fatalf("webhook err = %v", err)
	}

	resolved, err := adapter.ResolveDependencyJob(generation.DependencyJobRequest{Offering: offering, Job: job, Opaque: recorded.Opaque})
	if err != nil || resolved.RemoteID != "refine-7" {
		t.Fatalf("dependency = %#v, %v", resolved, err)
	}
	if _, err := adapter.ResolveDependencyJob(generation.DependencyJobRequest{Offering: offering, Job: job}); err == nil {
		t.Fatal("a source without its refine resolved")
	}
	single := offering
	single.ProviderOptions = json.RawMessage(`{"endpoint":"text-to-3d","api_version":"v2","refine_after_preview":false,"result_assets":[{"path":"model_urls","role":"model","mode":"map"}]}`)
	if resolved, err := adapter.ResolveDependencyJob(generation.DependencyJobRequest{Offering: single, Job: job}); err != nil || resolved.RemoteID != "preview-1" {
		t.Fatalf("single-stage dependency = %#v, %v", resolved, err)
	}

	if _, err := adapter.Start(ctx, generation.StartRequest{TaskID: "t", AttemptID: "a", SubmissionKey: "a", Offering: offering, Input: json.RawMessage(`{"prompt":"castle","mode":"preview"}`)}); err == nil {
		t.Fatal("a frozen two-stage snapshot was submitted")
	}
	if posts.Load() != 0 {
		t.Fatalf("sent %d non-GET requests", posts.Load())
	}
}
