package meshy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	meshyopenapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
	"github.com/LeXwDeX/Plinth/internal/testutil/wirefixture"
)

func expectedBytes(t *testing.T) []byte {
	t.Helper()
	_, data, err := wirefixture.SyntheticMedia("glb-triangle")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// replayUpstream is the shared Meshy fake behind a TLS listener (the replay
// fixture records HTTPS exchanges); it only records the create bodies.
type replayUpstream struct {
	server  *httptest.Server
	mu      sync.Mutex
	creates []map[string]any
}

func newReplayUpstream(t *testing.T) *replayUpstream {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, meshyopenapiv1.Version(), meshyopenapiv2.Version())
	if err != nil {
		t.Fatal(err)
	}
	upstream := &replayUpstream{}
	upstream.server = httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodPost && request.URL.Path == "/meshy/openapi/v2/text-to-3d" {
			raw, _ := io.ReadAll(request.Body)
			request.Body = io.NopCloser(bytes.NewReader(raw))
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Error(err)
			}
			upstream.mu.Lock()
			upstream.creates = append(upstream.creates, body)
			upstream.mu.Unlock()
		}
		fake.ServeHTTP(writer, request)
	}))
	t.Cleanup(upstream.server.Close)
	return upstream
}

func (u *replayUpstream) createCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.creates)
}

// glbClaim is the GLB model claim: the fake's task offers every requested format.
func glbClaim(t *testing.T, claims []generation.ArtifactClaim) generation.ArtifactClaim {
	t.Helper()
	for _, claim := range claims {
		if claim.Role == "model" && claim.Variant == "glb" {
			return claim
		}
	}
	t.Fatalf("no GLB model claim in %+v", claims)
	return generation.ArtifactClaim{}
}

func replayPolicy(host, assetHost string) wirefixture.Policy {
	keys := []string{
		"result", "id", "status", "progress", "model_urls", "glb", "thumbnail_url",
		"alpha_thumbnail_url", "texture_urls", "prompt", "mode", "ai_model", "preview_task_id",
		"target_formats", "target_polycount", "geometry_resolution", "texture_resolution",
		"enable_pbr", "should_remesh", "topology", "pose_mode", "task_error", "type",
		"texture_model", "output", "tasks",
		// the shared fake's v2 task object and its URL prefix
		"meshy", "consumed_credits", "created_at", "expires_at", "finished_at", "input", "name",
		"preceding_tasks", "started_at", "seed",
		"obj", "fbx", "stl", "usdz", "3mf", "mtl", "base_color", "metallic", "normal", "roughness", "emission", "metallic_roughness", "occlusion", "orm", "height",
	}
	allowed := []string{
		"castle", "preview", "meshy-7.5", "glb", "obj", "fbx", "stl", "usdz", "3mf",
		"4k", "8k", "triangle", "refine", "v2", "application/json", "openapi", "text-to-3d",
		"SUCCEEDED", "PENDING", "IN_PROGRESS", "tasks", "meshy-7", "2k", "meshy",
	}
	policy := wirefixture.Policy{
		MaxBodyBytes: 8 << 20,
		Keys:         map[string]bool{},
		Allowed:      map[string]bool{},
		Aliases:      map[string]string{host: "example.test"},
		PublicHosts:  map[string]bool{assetHost: true},
		Projection: map[string]string{
			"result": "id", "id": "id", "preview_task_id": "id", "model_urls": "url",
			"thumbnail_url": "url", "alpha_thumbnail_url": "url", "texture_urls": "url",
			"created_at": "timestamp", "started_at": "timestamp", "finished_at": "timestamp", "expires_at": "timestamp",
			"consumed_credits": "number", "preceding_tasks": "number", "seed": "number",
		},
	}
	for _, key := range keys {
		policy.Keys[key] = true
	}
	for _, value := range allowed {
		policy.Allowed[value] = true
	}
	for _, value := range []string{"0", "1", "100", "300000"} {
		policy.Allowed[value] = true
	}
	return policy
}

func replayStore(t *testing.T) *wirefixture.PrivateStore {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := wirefixture.NewPrivateStore(t.TempDir(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestMeshyAdapterOfflineReplay(t *testing.T) {
	upstream := newReplayUpstream(t)
	host := strings.TrimPrefix(upstream.server.URL, "https://")
	policy := replayPolicy(host, "assets.meshy.ai")
	store := replayStore(t)
	recorder, err := wirefixture.NewDeferredRecorderWithEvidence(wirefixture.Metadata{
		Scenario: "meshy-replay", Connection: "meshy", APIVersion: "v2",
		RequestedModel: "meshy-7.5", ReportedModel: "meshy-7.5", ServerBuild: "offline",
		CapturedAt: time.Now().UTC(), AppRevision: "replay", CatalogRevision: "replay",
		Environment: "test", Provenance: wirefixture.ProvenanceCaptured,
	}, wirefixture.DeferredLimits{MaxBytes: 8 << 20, MaxExchanges: 16}, store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = recorder.Release() })
	// direct reads go around the recorder: they only move the fake's task to its end.
	direct := &http.Client{Transport: upstream.server.Client().Transport}
	client := &http.Client{Transport: recorder.Wrap("meshy", upstream.server.Client().Transport)}
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: client, AllowHTTPAssets: true,
	})
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("meshy/meshy-7.5/text-to-3d")
	if !ok {
		t.Fatal("missing Meshy offering")
	}
	offering.AssetHosts = []string{strings.Split(host, ":")[0]}
	input := normalizedInput(t, offering, `{"prompt":"castle","target_formats":["glb","obj","fbx","stl","usdz","3mf"]}`)
	start, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", SubmissionKey: "submission",
		Offering: offering, Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	if start.Job == nil || start.Job.RemoteID == "" {
		t.Fatalf("start job = %+v", start.Job)
	}
	// The fake's task is PENDING, IN_PROGRESS, then SUCCEEDED on its polls 1, 2, 3:
	// two reads outside the recorder leave the adapter's one read the success.
	for range 2 {
		request, err := http.NewRequest(http.MethodGet, upstream.server.URL+"/meshy/openapi/v2/tasks/"+start.Job.RemoteID, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer test")
		response, err := direct.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
	}
	completed, err := adapter.Observe(context.Background(), generation.ObserveRequest{
		TaskID: "task", AttemptID: "attempt", Offering: offering, Job: *start.Job, Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	if completed.Phase != generation.UpstreamCompleted || len(completed.Artifacts) == 0 {
		t.Fatalf("observe = %+v", completed)
	}
	claim := glbClaim(t, completed.Artifacts)
	if !strings.HasPrefix(claim.Locator, "https://"+host+"/") {
		t.Fatalf("claim = %+v", claim)
	}
	asset, metadata, err := adapter.OpenAsset(context.Background(), generation.OpenAssetRequest{
		Offering: offering, Claim: claim,
	})
	if err != nil {
		t.Fatal(err)
	}
	downloaded, err := io.ReadAll(asset)
	if err != nil {
		t.Fatal(err)
	}
	if err := asset.Close(); err != nil {
		t.Fatal(err)
	}
	if metadata.MediaType != "model/gltf-binary" || len(downloaded) == 0 {
		t.Fatalf("asset = %+v", metadata)
	}
	if err := recorder.Finalize(policy); err != nil {
		t.Fatal(err)
	}
	exchanges := recorder.Exchanges()
	if len(exchanges) != 3 {
		t.Fatalf("exchanges = %d", len(exchanges))
	}
	if len(recorder.MediaEvidence()) != 1 {
		t.Fatalf("media evidence = %d", len(recorder.MediaEvidence()))
	}
	publicExchanges, err := wirefixture.SubstituteMediaWithExtensions(exchanges,
		map[string]string{"model/gltf-binary": "glb-triangle"}, map[string]string{".glb": "glb-triangle"})
	if err != nil {
		t.Fatal(err)
	}
	// The projection numbers every URL of the task in order; the GLB one is read
	// from the projected task, and it is also the one the recorder downloaded.
	var projectedTask struct {
		Output struct {
			ModelURLs map[string]string `json:"model_urls"`
		} `json:"output"`
	}
	if err := json.Unmarshal(exchanges[1].Response.Body.JSON, &projectedTask); err != nil {
		t.Fatal(err)
	}
	projectedGLB := projectedTask.Output.ModelURLs["glb"]
	if !strings.Contains(string(exchanges[0].Response.Body.JSON), `"id-1"`) ||
		!strings.HasPrefix(projectedGLB, "https://example.test/fixture-") || exchanges[2].Request.Path != strings.TrimPrefix(projectedGLB, "https://example.test") {
		t.Fatalf("projected exchanges = %+v", exchanges)
	}
	replayPolicy := policy
	replayPolicy.Projection = nil
	replayPolicy.Aliases = nil
	replayPolicy.Allowed = maps.Clone(policy.Allowed)
	replayPolicy.Allowed["id-1"] = true
	replayPolicy.Allowed["1700000000000"] = true // the projected timestamp
	for index := 1; index <= 16; index++ {
		for _, extension := range []string{"glb", "obj", "fbx", "stl", "usdz", "3mf", "mtl", "png"} {
			name := fmt.Sprintf("fixture-%d.%s", index, extension)
			replayPolicy.Allowed[name] = true
			replayPolicy.Allowed["https://example.test/"+name] = true
		}
	}
	root, candidateDir := t.TempDir(), t.TempDir()
	if err := os.Chmod(candidateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := wirefixture.WriteCandidate(root, candidateDir+"/candidate.json", publicExchanges, replayPolicy); err != nil {
		t.Fatal(err)
	}
	replay, err := wirefixture.NewReplayWithMedia(publicExchanges, replayPolicy, wirefixture.SyntheticMediaResolver{})
	if err != nil {
		t.Fatal(err)
	}
	replayOffering := offering
	replayOffering.AssetHosts = []string{"example.test"}
	replayAdapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: "https://example.test/meshy", APIKey: "test",
		HTTPClient: &http.Client{Transport: replay}, AllowHTTPAssets: true,
	})
	replayedStart, err := replayAdapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task", AttemptID: "attempt", SubmissionKey: "submission",
		Offering: replayOffering, Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	if replayedStart.Job == nil || replayedStart.Job.RemoteID != "id-1" {
		t.Fatalf("replayed start job = %+v", replayedStart.Job)
	}
	replayedCompleted, err := replayAdapter.Observe(context.Background(), generation.ObserveRequest{
		TaskID: "task", AttemptID: "attempt", Offering: replayOffering, Job: *replayedStart.Job, Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	if replayedCompleted.Phase != generation.UpstreamCompleted || len(replayedCompleted.Artifacts) == 0 {
		t.Fatalf("replayed observe = %+v", replayedCompleted)
	}
	replayedClaim := glbClaim(t, replayedCompleted.Artifacts)
	replayedClaim.Locator = projectedGLB
	replayedClaim.MediaType = "model/gltf-binary"
	replayedAsset, replayedMetadata, err := replayAdapter.OpenAsset(context.Background(), generation.OpenAssetRequest{
		Offering: replayOffering, Claim: replayedClaim,
	})
	if err != nil {
		t.Fatal(err)
	}
	replayedBytes, err := io.ReadAll(replayedAsset)
	if err != nil {
		t.Fatal(err)
	}
	if err := replayedAsset.Close(); err != nil {
		t.Fatal(err)
	}
	expected, _, err := wirefixture.SyntheticMedia("glb-triangle")
	if err != nil {
		t.Fatal(err)
	}
	if replayedMetadata.MediaType != expected.MediaType || !bytes.Equal(replayedBytes, expectedBytes(t)) {
		t.Fatalf("replayed asset = %+v", replayedMetadata)
	}
	if err := replay.AssertConsumed(); err != nil {
		t.Fatal(err)
	}
	if upstream.createCount() != 1 {
		t.Fatal("offline replay contacted the fake upstream")
	}
}
