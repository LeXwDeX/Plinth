package meshy_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	meshycore "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	meshyopenapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
)

// #944: Retexture, Remesh, Resize, Convert and UV Unwrap create on
// /openapi/v2/<endpoint> and read the unified task object on
// /openapi/v2/tasks/{id} (Meshy stops v1 on 2027-03-15). Each request is the one
// the Offering sent on v1, with the changes the v2 pages require; they are
// listed per case below. Tasks created before the move keep their frozen
// Offering snapshot and are read on the v1 route.

// processing944 is a Meshy fake that records the create bodies of every POST.
type processing944 struct {
	mu       sync.Mutex
	server   *httptest.Server
	bodies   map[string][]map[string]any
	requests []string
}

func newProcessing944(t *testing.T) *processing944 {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, meshyopenapiv1.Version(), meshyopenapiv2.Version())
	if err != nil {
		t.Fatal(err)
	}
	upstream := &processing944{bodies: map[string][]map[string]any{}}
	upstream.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstream.mu.Lock()
		upstream.requests = append(upstream.requests, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			upstream.bodies[r.URL.Path] = append(upstream.bodies[r.URL.Path], body)
		}
		upstream.mu.Unlock()
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(upstream.server.Close)
	return upstream
}

func (u *processing944) posts(path string) []map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]map[string]any(nil), u.bodies[path]...)
}

func (u *processing944) log() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.requests...)
}

// source creates a succeeded one-call Text to 3D task on the fake and answers its ID.
func (u *processing944) source(t *testing.T) string {
	t.Helper()
	return u.finished(t, "/text-to-3d", map[string]any{"prompt": "a robot", "should_texture": true, "texture_model": "meshy-7"})
}

// finished creates a task on the fake's v2 route and waits until it succeeds.
func (u *processing944) finished(t *testing.T, route string, fields map[string]any) string {
	t.Helper()
	body, _ := json.Marshal(fields)
	request, _ := http.NewRequest(http.MethodPost, u.server.URL+"/meshy/openapi/v2"+route, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer test")
	response, err := u.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(response.Body).Decode(&created)
	_ = response.Body.Close()
	if created.ID == "" {
		t.Fatalf("%s create = %d", route, response.StatusCode)
	}
	for range 10 {
		poll, _ := http.NewRequest(http.MethodGet, u.server.URL+"/meshy/openapi/v2/tasks/"+created.ID, nil)
		poll.Header.Set("Authorization", "Bearer test")
		answer, err := u.server.Client().Do(poll)
		if err != nil {
			t.Fatal(err)
		}
		var state struct {
			Status string `json:"status"`
		}
		_ = json.NewDecoder(answer.Body).Decode(&state)
		_ = answer.Body.Close()
		if state.Status == "SUCCEEDED" {
			return created.ID
		}
	}
	t.Fatalf("the %s task never succeeded", route)
	return ""
}

type processing944Case struct {
	offering string
	endpoint string
	input    string
	// wire is the default v2 body (source excluded); absent lists the v1 keys
	// the body must no longer carry.
	wire   map[string]any
	absent []string
	// roles are the artifact roles the observation must carry.
	roles []string
}

func processing944Cases() []processing944Case {
	formats := []any{"glb", "obj", "fbx", "stl", "usdz", "3mf"}
	return []processing944Case{
		{
			offering: "meshy/processing/retexture", endpoint: "retexture", input: `{"source_task":"task-local","prompt":"rusty metal"}`,
			// v1 sent ai_model meshy-7, text_style_prompt and image_style_url; v2 names them
			// texture_model, texture_prompt and texture_image_url.
			wire:   map[string]any{"texture_model": "meshy-7", "texture_prompt": "rusty metal", "enable_pbr": true, "texture_resolution": "8k", "target_formats": formats},
			absent: []string{"ai_model", "text_style_prompt", "image_style_url", "enable_original_uv", "hd_texture", "negative_prompt"},
			roles:  []string{"model", "texture", "thumbnail"},
		},
		{
			offering: "meshy/processing/remesh", endpoint: "remesh", input: `{"source_task":"task-local"}`,
			wire:   map[string]any{"topology": "quad", "target_polycount": float64(300000), "target_formats": []any{"glb", "fbx", "obj", "usdz", "stl", "3mf"}},
			absent: []string{"ai_model", "resize_height", "resize_longest_side", "origin_at", "auto_size", "convert_format_only"},
			roles:  []string{"model", "thumbnail"},
		},
		{
			offering: "meshy/processing/convert", endpoint: "convert", input: `{"source_task":"task-local"}`,
			wire:  map[string]any{"target_formats": []any{"glb", "fbx", "obj", "usdz", "stl", "3mf"}},
			roles: []string{"model"},
		},
		{
			offering: "meshy/processing/resize", endpoint: "resize", input: `{"source_task":"task-local","resize_height":1.8,"origin_at":"bottom"}`,
			wire:  map[string]any{"resize_height": 1.8, "origin_at": "bottom"},
			roles: []string{"model"},
		},
		{
			offering: "meshy/processing/uv-unwrap", endpoint: "uv-unwrap", input: `{"source_task":"task-local"}`,
			wire:  map[string]any{},
			roles: []string{"model", "thumbnail"},
		},
	}
}

func start944(t *testing.T, upstream *processing944, tc processing944Case, source string) (*meshy.Adapter, generation.ObserveRequest) {
	t.Helper()
	taskCatalog, offering := upgradeOffering(t, generation.OfferingID(tc.offering), upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, tc.input)
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
	})
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-944", AttemptID: "attempt-944", SubmissionKey: "submission-944", OwnerID: "owner", Offering: offering, Input: input,
		TaskDependencies: map[string]generation.TaskDependency{"source_task": {
			TaskID: "task-local", Capability: generation.TextTo3D, ProviderID: "meshy",
			UpstreamJob: generation.UpstreamJob{ProviderID: "meshy", RemoteID: source},
		}},
	})
	if err != nil || started.Job == nil {
		t.Fatalf("the fake refused the create: %+v, %v", started, err)
	}
	return adapter, generation.ObserveRequest{TaskID: "task-944", AttemptID: "attempt-944", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque}
}

func TestProcessingOfferingsCreateAndReadOnV2944(t *testing.T) {
	for _, tc := range processing944Cases() {
		t.Run(tc.endpoint, func(t *testing.T) {
			upstream := newProcessing944(t)
			source := upstream.source(t)
			adapter, request := start944(t, upstream, tc, source)
			done := observeUntilDone(t, adapter, request)
			if done.Phase != generation.UpstreamCompleted {
				t.Fatalf("observation = %+v", done)
			}
			roles := map[string]bool{}
			for _, claim := range done.Artifacts {
				roles[claim.Role] = true
			}
			for _, role := range tc.roles {
				if !roles[role] {
					t.Errorf("no %s artifact: %v", role, roles)
				}
			}
			var creates, reads int
			for _, line := range upstream.log() {
				switch {
				case line == "POST /meshy/openapi/v2/"+tc.endpoint:
					creates++
				case strings.HasPrefix(line, "GET /meshy/openapi/v2/tasks/"+request.Job.RemoteID):
					reads++
				case strings.Contains(line, "/openapi/v1/"):
					t.Errorf("a v1 route was called: %s", line)
				}
			}
			if creates != 1 || reads == 0 {
				t.Fatalf("creates = %d, reads = %d; log = %v", creates, reads, upstream.log())
			}
			// The body: the source by task, the Offering's own fields, nothing of v1.
			bodies := upstream.posts("/meshy/openapi/v2/" + tc.endpoint)
			if len(bodies) != 1 {
				t.Fatalf("create bodies = %v", bodies)
			}
			body := bodies[0]
			if body["input_task_id"] != source {
				t.Errorf("input_task_id = %v, want %s", body["input_task_id"], source)
			}
			for field, want := range tc.wire {
				if !jsonEqual(body[field], want) {
					t.Errorf("%s = %#v, want %#v (body %v)", field, body[field], want, body)
				}
			}
			assertAbsent(t, tc.endpoint, body, tc.absent...)
			assertAbsent(t, tc.endpoint, body, "source_task", "source_asset", "source_url", "model_url")
			// Nothing else goes out: the body is the source and the listed fields.
			if len(body) != len(tc.wire)+1 {
				t.Errorf("body has %d fields, want %d: %v", len(body), len(tc.wire)+1, body)
			}
		})
	}
}

// The declared inline model media type names the model data URI only; the
// Retexture style picture keeps its own image type, and the v2 fake takes it.
func TestRetextureStylePictureKeepsItsImageMediaType944(t *testing.T) {
	upstream := newProcessing944(t)
	source := upstream.source(t)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	picture := encoded.Bytes()
	taskCatalog, offering := upgradeOffering(t, "meshy/processing/retexture", upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, `{"source_task":"task-local","style_asset":"asset-style"}`)
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
		InputAssets: memoryInputAssets{content: picture},
	})
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-944-style", AttemptID: "attempt-944-style", SubmissionKey: "submission-944-style", OwnerID: "owner",
		Offering: offering, Input: input,
		TaskDependencies: map[string]generation.TaskDependency{"source_task": {
			TaskID: "task-local", Capability: generation.TextTo3D, ProviderID: "meshy",
			UpstreamJob: generation.UpstreamJob{ProviderID: "meshy", RemoteID: source},
		}},
		InputAssets: map[string][]generation.InputAsset{"style_asset": {{
			ID: "asset-style", OwnerID: "owner", MediaType: "image/png",
		}}},
	})
	if err != nil || started.Job == nil {
		t.Fatalf("the fake refused the create: %+v, %v", started, err)
	}
	bodies := upstream.posts("/meshy/openapi/v2/retexture")
	want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(picture)
	if len(bodies) != 1 || bodies[0]["texture_image_url"] != want {
		t.Fatalf("texture_image_url = %.60v", bodies)
	}
}

// Tasks created before the move keep their frozen Offering snapshot: the
// snapshot still names the v1 route, so the in-flight task is read there, never
// resubmitted. Each v1 task below is created straight on the fake's v1 route.
func TestFrozenV1ProcessingTasksAreStillReadOnTheV1Route944(t *testing.T) {
	v1Bodies := map[string]map[string]any{
		"retexture": {"ai_model": "meshy-7", "model_url": "https://assets.meshy.ai/source.glb", "text_style_prompt": "rusty"},
		"remesh":    {"model_url": "https://assets.meshy.ai/source.glb", "topology": "quad", "target_polycount": 20000},
		"convert":   {"model_url": "https://assets.meshy.ai/source.glb", "target_formats": []string{"glb"}},
		"resize":    {"model_url": "https://assets.meshy.ai/source.glb", "resize_height": 1.8},
		"uv-unwrap": {"model_url": "https://assets.meshy.ai/source.glb"},
	}
	for _, tc := range processing944Cases() {
		t.Run(tc.endpoint, func(t *testing.T) {
			upstream := newProcessing944(t)
			payload, _ := json.Marshal(v1Bodies[tc.endpoint])
			create, _ := http.NewRequest(http.MethodPost, upstream.server.URL+"/meshy/openapi/v1/"+tc.endpoint, bytes.NewReader(payload))
			create.Header.Set("Content-Type", "application/json")
			create.Header.Set("Authorization", "Bearer test")
			response, err := upstream.server.Client().Do(create)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(response.Body)
			response.Body.Close()
			var created struct {
				Result string `json:"result"`
			}
			if err := json.Unmarshal(raw, &created); err != nil || created.Result == "" {
				t.Fatalf("v1 create = %d %s", response.StatusCode, raw)
			}

			_, offering := upgradeOffering(t, generation.OfferingID(tc.offering), upstream.server)
			var options map[string]any
			if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
				t.Fatal(err)
			}
			options["api_version"] = "v1"
			delete(options, "task_endpoint")
			delete(options, "task_type")
			if tc.endpoint == "retexture" {
				options["model_parameter"] = "ai_model"
			}
			for _, entry := range options["result_assets"].([]any) {
				asset := entry.(map[string]any)
				asset["path"] = strings.TrimPrefix(asset["path"].(string), "output.")
			}
			frozen := offering
			frozen.ProviderOptions, _ = json.Marshal(options)
			adapter := newMeshyAdapter(t, meshy.Config{
				BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
			})
			done := observeUntilDone(t, adapter, generation.ObserveRequest{
				TaskID: "task-944-old", AttemptID: "attempt-944-old", Offering: frozen,
				Job: generation.UpstreamJob{ProviderID: "meshy", RemoteID: created.Result}, Input: json.RawMessage(`{}`),
			})
			if done.Phase != generation.UpstreamCompleted || len(done.Artifacts) == 0 {
				t.Fatalf("the in-flight v1 task did not complete: %+v", done)
			}
			var read bool
			for _, line := range upstream.log() {
				if line == "GET /meshy/openapi/v1/"+tc.endpoint+"/"+created.Result {
					read = true
				}
				if strings.HasPrefix(line, "POST ") && line != "POST /meshy/openapi/v1/"+tc.endpoint {
					t.Errorf("the snapshot's task was resubmitted: %s", line)
				}
			}
			if !read {
				t.Fatalf("the frozen task was not read on its v1 route: %v", upstream.log())
			}
		})
	}
}

// The webhook guard of #942 applies to the moved Offerings: a v2 delivery
// completes the task, a v1 body (no output) is dropped with a reason.
func TestProcessingWebhookDeliveryFollowsTheV2Form944(t *testing.T) {
	for _, tc := range processing944Cases() {
		for _, version := range []string{"v2", "v1"} {
			t.Run(tc.endpoint+" webhook "+version, func(t *testing.T) {
				fake, err := fakeupstream.New(fakeupstream.Config{}, meshyopenapiv1.Version(), meshyopenapiv2.Version())
				if err != nil {
					t.Fatal(err)
				}
				server := httptest.NewServer(http.HandlerFunc(fake.ServeHTTP))
				t.Cleanup(server.Close)
				receiver, receiverURL := newWebhookReceiver(t)
				if _, err := meshycore.SharedStore(fake.Env()).RegisterWebhook(meshycore.Webhook{URL: receiverURL, Secret: "whsec", UserID: "user-1", Version: version}); err != nil {
					t.Fatal(err)
				}
				upstream := &processing944{server: server, bodies: map[string][]map[string]any{}}
				source := upstream.source(t)
				adapter, request := start944(t, upstream, tc, source)
				observeUntilDone(t, adapter, request)
				payload := receiver.finalDelivery(t, request.Job.RemoteID)
				observed, err := adapter.DecodeWebhook(context.Background(), generation.WebhookDecodeRequest{
					TaskID: request.TaskID, AttemptID: request.AttemptID, Offering: request.Offering, Job: request.Job, Payload: payload,
				})
				if version == "v2" {
					if err != nil || observed.Phase != generation.UpstreamCompleted || len(observed.Artifacts) == 0 {
						t.Fatalf("decode = %+v, %v; want a completed observation with artifacts", observed, err)
					}
					return
				}
				if reason := droppedFor(t, err); !strings.Contains(reason, "载荷版本 v1") || len(observed.Artifacts) != 0 {
					t.Fatalf("reason %q, observation %+v", reason, observed)
				}
			})
		}
	}
}
