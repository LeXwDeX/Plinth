package meshy_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	meshycore "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	meshyopenapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
)

// #943: the Image to 3D and Multi Image to 3D Offerings create on /openapi/v2/*
// and read the unified task object on /openapi/v2/tasks/{id} (Meshy stops v1 on
// 2027-03-15). The default request body stays what it was before the move
// except for the changes the v2 pages require; every difference is listed here.

// image943 is a picture inside the v2 pages' pixel bounds.
func image943(t *testing.T) []byte { return testImagePNG(t, 32, 32) }

type image943Case struct {
	offering string
	input    string
	endpoint string
	// wire is the body of the default request: the v1 request of the same
	// Offering, with texture_model added and model_type gone (#943).
	wire map[string]any
	// formats are the model slots the Offering must claim.
	formats []string
}

func image943Cases() []image943Case {
	return []image943Case{
		{
			offering: "meshy/meshy-7.1/image-to-3d", input: `{"reference_assets":["asset-1"]}`, endpoint: "image-to-3d",
			wire: map[string]any{
				"ai_model": "meshy-7.1", "texture_model": "meshy-7", "geometry_resolution": "4k", "topology": "triangle",
				"target_polycount": float64(300000), "should_remesh": false, "should_texture": true, "enable_pbr": true,
				"texture_resolution": "8k", "image_enhancement": true, "target_formats": []any{"glb", "obj", "fbx", "stl", "usdz", "3mf"},
			},
			formats: []string{"glb"},
		},
		{
			offering: "meshy/meshy-t2.5/image-to-3d", input: `{"reference_assets":["asset-1"]}`, endpoint: "image-to-3d",
			wire: map[string]any{
				"ai_model": "meshy-t2.5", "texture_model": "meshy-7", "target_polycount": float64(15000), "should_texture": true,
				"enable_pbr": true, "texture_resolution": "8k", "target_formats": []any{"glb", "obj", "fbx", "stl", "usdz", "3mf"},
			},
			formats: []string{"glb"},
		},
		{
			offering: "meshy/meshy-7.1-multiview/image-to-3d", input: `{"reference_assets":["asset-1","asset-2"]}`, endpoint: "multi-image-to-3d",
			wire: map[string]any{
				"ai_model": "meshy-7.1", "texture_model": "meshy-7", "geometry_resolution": "2k", "topology": "triangle",
				"should_remesh": false, "should_texture": true, "enable_pbr": true, "texture_resolution": "8k", "image_enhancement": true,
				"target_formats": []any{"glb", "obj", "fbx", "stl", "usdz", "3mf"},
			},
			formats: []string{"glb"},
		},
	}
}

func start943(t *testing.T, upstream *recordingUpstream, tc image943Case) (*meshy.Adapter, generation.ObserveRequest) {
	t.Helper()
	taskCatalog, offering := upgradeOffering(t, generation.OfferingID(tc.offering), upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, tc.input)
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
		InputAssets: memoryInputAssets{content: image943(t)},
	})
	assets := []generation.InputAsset{}
	for _, id := range []string{"asset-1", "asset-2"} {
		if strings.Contains(tc.input, id) {
			assets = append(assets, generation.InputAsset{ID: generation.AssetID(id), OwnerID: "owner", MediaType: "image/png", Size: int64(len(image943(t)))})
		}
	}
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-943", AttemptID: "attempt-943", SubmissionKey: "submission-943", OwnerID: "owner", Offering: offering, Input: input,
		InputAssets: map[string][]generation.InputAsset{"reference_assets": assets},
	})
	if err != nil || started.Job == nil {
		t.Fatalf("the fake refused the create: %+v, %v", started, err)
	}
	return adapter, generation.ObserveRequest{TaskID: "task-943", AttemptID: "attempt-943", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque}
}

func TestImageTo3DOfferingsCreateAndReadOnV2943(t *testing.T) {
	for _, tc := range image943Cases() {
		t.Run(tc.offering, func(t *testing.T) {
			upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
			// The recorder keeps text-to-3d bodies only; the paths below come from its request log.
			adapter, request := start943(t, upstream, tc)
			done := observeUntilDone(t, adapter, request)
			if done.Phase != generation.UpstreamCompleted {
				t.Fatalf("observation = %+v", done)
			}
			roles := map[string][]string{}
			for _, claim := range done.Artifacts {
				roles[claim.Role] = append(roles[claim.Role], claim.Variant)
			}
			for _, format := range tc.formats {
				if !slices.Contains(roles["model"], format) {
					t.Errorf("no %s model claim: %v", format, roles)
				}
			}
			if len(roles["thumbnail"]) == 0 {
				t.Errorf("no thumbnail claim: %v", roles)
			}
			var creates, reads int
			for _, line := range upstream.requestLog() {
				switch {
				case line == "POST /meshy/openapi/v2/"+tc.endpoint:
					creates++
				case strings.HasPrefix(line, "GET /meshy/openapi/v2/tasks/"):
					reads++
				case strings.Contains(line, "/openapi/v1/"):
					t.Errorf("a v1 route was called: %s", line)
				}
			}
			if creates != 1 || reads == 0 {
				t.Fatalf("creates = %d, reads = %d; log = %v", creates, reads, upstream.requestLog())
			}
		})
	}
}

// The default body, key by key. Before #943 the v1 body carried the same keys
// except texture_model (new, fixed to meshy-7, the v2 pages require it for a
// textured task) and, on Meshy T2.5, model_type (v2 removed it).
func TestImageTo3DDefaultRequestBodyOnV2943(t *testing.T) {
	for _, tc := range image943Cases() {
		t.Run(tc.offering, func(t *testing.T) {
			recorder := newPostRecorder(t)
			taskCatalog, offering := upgradeOffering(t, generation.OfferingID(tc.offering), recorder.server)
			input := normalizedOfferingInput(t, taskCatalog, offering, tc.input)
			adapter := newMeshyAdapter(t, meshy.Config{
				BaseURL: recorder.server.URL + "/meshy", APIKey: "test", HTTPClient: recorder.server.Client(), AllowHTTPAssets: true,
				InputAssets: memoryInputAssets{content: image943(t)},
			})
			assets := []generation.InputAsset{{ID: "asset-1", OwnerID: "owner", MediaType: "image/png"}}
			if tc.endpoint == "multi-image-to-3d" {
				assets = append(assets, generation.InputAsset{ID: "asset-2", OwnerID: "owner", MediaType: "image/png"})
			}
			if _, err := adapter.Start(context.Background(), generation.StartRequest{
				Offering: offering, Input: input, OwnerID: "owner", InputAssets: map[string][]generation.InputAsset{"reference_assets": assets},
			}); err != nil {
				t.Fatalf("the fake refused the default request: %v", err)
			}
			body := recorder.bodies("/meshy/openapi/v2/" + tc.endpoint)[0]
			for key, want := range tc.wire {
				got, sent := body[key]
				if !sent || !jsonEqual(got, want) {
					t.Errorf("%s = %#v, want %#v", key, got, want)
				}
			}
			for key := range body {
				if _, expected := tc.wire[key]; expected {
					continue
				}
				switch key {
				case "image_url", "image_urls":
				default:
					t.Errorf("unexpected body key %s = %#v", key, body[key])
				}
			}
			assertAbsent(t, tc.offering, body, "model_type", "mode", "auto_polycount", "reference_assets")
		})
	}
}

func jsonEqual(a, b any) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return bytes.Equal(left, right)
}

// Tasks created before the move keep their frozen Offering snapshot: the
// snapshot still names the v1 route, so the in-flight task is read there, never
// resubmitted. The task below is created straight on the fake's v1 route.
func TestFrozenV1ImageTaskIsStillReadOnTheV1Route943(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	image := image943(t)
	payload, _ := json.Marshal(map[string]any{
		"ai_model": "meshy-7.1", "should_texture": false,
		"image_url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(image),
	})
	create, _ := http.NewRequest(http.MethodPost, upstream.server.URL+"/meshy/openapi/v1/image-to-3d", bytes.NewReader(payload))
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

	_, offering := upgradeOffering(t, "meshy/meshy-7.1/image-to-3d", upstream.server)
	var options map[string]any
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	options["api_version"] = "v1"
	delete(options, "task_endpoint")
	delete(options, "task_type")
	assets := options["result_assets"].([]any)
	for _, entry := range assets {
		asset := entry.(map[string]any)
		asset["path"] = strings.TrimPrefix(asset["path"].(string), "output.")
	}
	frozen := offering
	frozen.ProviderOptions, _ = json.Marshal(options)
	adapter := upstream.adapter(t)
	done := observeUntilDone(t, adapter, generation.ObserveRequest{
		TaskID: "task-943-old", AttemptID: "attempt-943-old", Offering: frozen,
		Job: generation.UpstreamJob{ProviderID: "meshy", RemoteID: created.Result}, Input: json.RawMessage(`{"should_texture":false}`),
	})
	if done.Phase != generation.UpstreamCompleted || len(done.Artifacts) == 0 {
		t.Fatalf("the in-flight v1 task did not complete: %+v", done)
	}
	var read bool
	for _, line := range upstream.requestLog() {
		if line == "GET /meshy/openapi/v1/image-to-3d/"+created.Result {
			read = true
		}
		if strings.HasPrefix(line, "POST ") && line != "POST /meshy/openapi/v1/image-to-3d" {
			t.Errorf("the snapshot's task was resubmitted: %s", line)
		}
	}
	if !read {
		t.Fatalf("the frozen task was not read on its v1 route: %v", upstream.requestLog())
	}
}

// The webhook guard of #942 applies to the moved Offerings: a v2 delivery
// completes the task, a v1 body (no output) is dropped with a reason.
func TestImageTo3DWebhookDeliveryFollowsTheV2Form943(t *testing.T) {
	for _, version := range []string{"v2", "v1"} {
		t.Run("webhook "+version, func(t *testing.T) {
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
			upstream := &recordingUpstream{server: server}
			adapter, request := start943(t, upstream, image943Cases()[0])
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
