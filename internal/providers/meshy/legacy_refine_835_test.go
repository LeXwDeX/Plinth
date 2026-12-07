package meshy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// provider_options of the default Catalog's Meshy 7.1 Text to 3D Offering as it
// was frozen before #835 (origin/main at 2026-12-07): the two-stage declaration
// and the top-level result paths of the original task object.
const legacyTwoStageOptions = `{"endpoint":"text-to-3d","api_version":"v2","refine_after_preview":{"set":{"mode":"refine"},"source_parameter":"preview_task_id","rate_limit_retries":5},"model_parameter":"ai_model","result_assets":[{"path":"model_urls","role":"model","mode":"map"},{"path":"thumbnail_url","role":"thumbnail","mode":"scalar","variant":"primary"},{"path":"alpha_thumbnail_url","role":"thumbnail","mode":"scalar","variant":"alpha"},{"path":"texture_urls","role":"texture","mode":"array-map","variant":"texture."}]}`

// legacyFake drives the shared Meshy fake the way the retired two-stage flow
// did: the deprecated mode route is still accepted, so a preview and its refine
// are seeded with direct requests, and the fake's poll-driven state machine
// (PENDING, IN_PROGRESS, SUCCEEDED on polls 1, 2, 3) is advanced by reading the
// refine before the adapter does.
type legacyFake struct {
	t        *testing.T
	upstream *recordingUpstream
}

func (f legacyFake) do(method, path string, body any) map[string]any {
	f.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, f.upstream.server.URL+"/meshy"+path, reader)
	if err != nil {
		f.t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer test")
	request.Header.Set("Content-Type", "application/json")
	response, err := f.upstream.server.Client().Do(request)
	if err != nil {
		f.t.Fatal(err)
	}
	defer response.Body.Close()
	var decoded map[string]any
	_ = json.NewDecoder(response.Body).Decode(&decoded)
	if response.StatusCode >= 300 {
		f.t.Fatalf("%s %s = %d %v", method, path, response.StatusCode, decoded)
	}
	return decoded
}

// twoStage seeds a succeeded preview and its refine, then reads the refine
// polls times, so the adapter's first read finds it one state further.
func (f legacyFake) twoStage(polls int) (previewID, refineID string) {
	f.t.Helper()
	preview := f.do(http.MethodPost, "/openapi/v2/text-to-3d", map[string]any{"mode": "preview", "prompt": "castle"})
	previewID, _ = preview["result"].(string)
	for i := 0; i < 5; i++ {
		if f.do(http.MethodGet, "/openapi/v2/text-to-3d/"+previewID, nil)["status"] == "SUCCEEDED" {
			break
		}
	}
	refine := f.do(http.MethodPost, "/openapi/v2/text-to-3d", map[string]any{"mode": "refine", "preview_task_id": previewID})
	refineID, _ = refine["result"].(string)
	if previewID == "" || refineID == "" || previewID == refineID {
		f.t.Fatalf("seeded preview %q and refine %q", previewID, refineID)
	}
	for i := 0; i < polls; i++ {
		f.do(http.MethodGet, "/openapi/v2/text-to-3d/"+refineID, nil)
	}
	return previewID, refineID
}

// A Text to 3D snapshot frozen before #835 (refine_after_preview) names the
// untextured preview in its job; its result is the checkpointed refine. The
// one-call Adapter must read that refine or fail closed, never deliver the
// preview, never send the preview-only create, and resolve dependencies to it.
func TestLegacyTwoStageSnapshotNeverDeliversThePreview835(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	fake := legacyFake{t: t, upstream: upstream}
	adapter := upstream.adapter(t)
	offering := textTo3DOffering(t, upstream.server)
	offering.ProviderOptions = json.RawMessage(legacyTwoStageOptions)
	ctx := context.Background()
	observe := func(job generation.UpstreamJob, opaque string) generation.Observation {
		t.Helper()
		observed, err := adapter.Observe(ctx, generation.ObserveRequest{
			TaskID: "t", AttemptID: "a", Offering: offering, Job: job, Opaque: json.RawMessage(opaque),
		})
		if err != nil {
			t.Fatal(err)
		}
		return observed
	}

	// All the tasks are seeded first, so that what follows the seeding is only
	// what the adapter itself sent.
	previewID, refineID := fake.twoStage(2)
	_, queuedRefine := fake.twoStage(0)
	_, runningRefine := fake.twoStage(1)
	job := generation.UpstreamJob{ProviderID: "meshy", RemoteID: previewID}
	checkpoint := `{"refine_task_id":"` + refineID + `"}`
	baseline := len(upstream.requestLog())

	// A finished refine is delivered under the preview's job identity, with the
	// checkpoint unchanged; the delivered file is the refine's, not the preview's.
	observed := observe(job, checkpoint)
	if observed.Phase != generation.UpstreamCompleted || len(observed.Artifacts) == 0 ||
		observed.Job == nil || observed.Job.RemoteID != previewID || string(observed.Opaque) != checkpoint {
		t.Fatalf("recorded refine observation = %#v", observed)
	}
	for _, claim := range observed.Artifacts {
		if strings.Contains(claim.Locator, previewID) || !strings.Contains(claim.Locator, refineID) {
			t.Fatalf("claim %q delivers the preview %s instead of the refine %s", claim.Locator, previewID, refineID)
		}
	}
	model := observed.Artifacts[0]
	body, _, err := adapter.OpenAsset(ctx, generation.OpenAssetRequest{Offering: offering, Claim: model})
	if err != nil {
		t.Fatal(err)
	}
	if content, _ := io.ReadAll(body); len(content) == 0 {
		t.Fatal("the refine's model is empty")
	}
	_ = body.Close()

	// A refine still under way keeps the attempt's second-half scale: running,
	// 50..100, never back to accepted (the kernel would drop it as stale). The
	// fake reports 50 while IN_PROGRESS, which is 75 on that scale.
	for _, c := range []struct {
		name   string
		refine string
		want   int
	}{{"queued", queuedRefine, 50}, {"running", runningRefine, 75}} {
		running := observe(job, `{"refine_task_id":"`+c.refine+`"}`)
		if running.Phase != generation.UpstreamRunning || running.Progress != c.want {
			t.Fatalf("%s refine = %#v, want running at %d", c.name, running, c.want)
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
			failed := observe(job, opaque)
			if failed.Phase != generation.UpstreamFailed || failed.Failure == nil || failed.Failure.Retryable || len(failed.Artifacts) != 0 {
				t.Fatalf("observation without a refine = %#v", failed)
			}
			// A pending refine POST may have been charged: ambiguous, as before #835.
			if pending := name == "pending refine"; pending != failed.Failure.Ambiguous ||
				pending != (failed.Failure.Class == generation.FailureSubmissionUnknown) {
				t.Fatalf("%s failure = %#v", name, failed.Failure)
			}
		})
	}

	if _, err := adapter.DecodeWebhook(ctx, generation.WebhookDecodeRequest{Offering: offering, Payload: json.RawMessage(`{"id":"` + previewID + `","status":"SUCCEEDED"}`)}); !errors.Is(err, generation.ErrWebhookNotApplicable) {
		t.Fatalf("webhook err = %v", err)
	}

	resolved, err := adapter.ResolveDependencyJob(generation.DependencyJobRequest{Offering: offering, Job: job, Opaque: json.RawMessage(checkpoint)})
	if err != nil || resolved.RemoteID != refineID {
		t.Fatalf("dependency = %#v, %v", resolved, err)
	}
	if _, err := adapter.ResolveDependencyJob(generation.DependencyJobRequest{Offering: offering, Job: job}); err == nil {
		t.Fatal("a source without its refine resolved")
	}
	single := offering
	single.ProviderOptions = json.RawMessage(`{"endpoint":"text-to-3d","api_version":"v2","refine_after_preview":false,"result_assets":[{"path":"model_urls","role":"model","mode":"map"}]}`)
	if resolved, err := adapter.ResolveDependencyJob(generation.DependencyJobRequest{Offering: single, Job: job}); err != nil || resolved.RemoteID != previewID {
		t.Fatalf("single-stage dependency = %#v, %v", resolved, err)
	}

	// Start refuses the frozen declaration before any paid create.
	created := upstream.posts
	if _, err := adapter.Start(ctx, generation.StartRequest{TaskID: "t", AttemptID: "a", SubmissionKey: "a", Offering: offering, Input: json.RawMessage(`{"prompt":"castle","mode":"preview"}`)}); err == nil {
		t.Fatal("a frozen two-stage snapshot was submitted")
	}
	if upstream.posts != created {
		t.Fatalf("Start sent %d create requests for a frozen two-stage snapshot", upstream.posts-created)
	}
	// Past the seeding, the adapter itself only ever read.
	for _, line := range upstream.requestLog()[baseline:] {
		if !strings.HasPrefix(line, "GET ") {
			t.Fatalf("the adapter sent %q for a frozen two-stage snapshot", line)
		}
	}
}
