package meshy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	meshycore "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	meshyopenapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
)

// #947: the four Meshy picture Offerings (nano-banana-pro and nano-banana-2,
// text-to-image and image-to-image) create on /openapi/v2/{text,image}-to-image and
// read the unified task object on /openapi/v2/tasks/{id}, results in
// output.image_urls (Meshy stops v1 on 2027-03-15). The v2 pages replace
// remove_background with background, whose default is transparent: the Offerings
// keep the removal switch (a Plinth parameter used across the product), and its
// value is mapped to the v2 field by the Schema (wire_name, wire_values).

type picture947Case struct {
	offering string
	input    string
	endpoint string
	model    string
	edit     bool
}

func picture947Cases() []picture947Case {
	return []picture947Case{
		{"meshy/nano-banana-pro/text-to-image", `{"prompt":"a small robot"}`, "text-to-image", "nano-banana-pro", false},
		{"meshy/nano-banana-2/text-to-image", `{"prompt":"a small robot"}`, "text-to-image", "nano-banana-2", false},
		{"meshy/nano-banana-pro/image-to-image", `{"prompt":"make it grey","reference_assets":["asset-1"]}`, "image-to-image", "nano-banana-pro", true},
		{"meshy/nano-banana-2/image-to-image", `{"prompt":"make it grey","reference_assets":["asset-1"]}`, "image-to-image", "nano-banana-2", true},
	}
}

func picture947Adapter(t *testing.T, server *httptest.Server) *meshy.Adapter {
	t.Helper()
	return newMeshyAdapter(t, meshy.Config{
		BaseURL: server.URL + "/meshy", APIKey: "test", HTTPClient: server.Client(), AllowHTTPAssets: true,
		InputAssets: memoryInputAssets{content: image943(t)},
	})
}

func start947(t *testing.T, server *httptest.Server, tc picture947Case, rawInput string) (*meshy.Adapter, generation.ObserveRequest, error) {
	t.Helper()
	taskCatalog, offering := upgradeOffering(t, generation.OfferingID(tc.offering), server)
	if rawInput == "" {
		rawInput = tc.input
	}
	input := normalizedOfferingInput(t, taskCatalog, offering, rawInput)
	adapter := picture947Adapter(t, server)
	assets := map[string][]generation.InputAsset{}
	if tc.edit {
		assets["reference_assets"] = []generation.InputAsset{{ID: "asset-1", OwnerID: "owner", MediaType: "image/png", Size: int64(len(image943(t)))}}
	}
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-947", AttemptID: "attempt-947", SubmissionKey: "submission-947", OwnerID: "owner",
		Offering: offering, Input: input, InputAssets: assets,
	})
	if err != nil || started.Job == nil {
		return nil, generation.ObserveRequest{}, err
	}
	return adapter, generation.ObserveRequest{TaskID: "task-947", AttemptID: "attempt-947", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque}, nil
}

func TestPictureOfferingsCreateAndReadOnV2947(t *testing.T) {
	for _, tc := range picture947Cases() {
		t.Run(tc.offering, func(t *testing.T) {
			upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
			adapter, request, err := start947(t, upstream.server, tc, "")
			if err != nil {
				t.Fatalf("the fake refused the create: %v", err)
			}
			done := observeUntilDone(t, adapter, request)
			if done.Phase != generation.UpstreamCompleted {
				t.Fatalf("observation = %+v", done)
			}
			if len(done.Artifacts) != 1 || done.Artifacts[0].Role != "image" {
				t.Fatalf("a single picture is one image claim: %+v", done.Artifacts)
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

// A multi-view task delivers one picture per view, all of them image claims.
func TestMultiViewPictureTaskClaimsEveryView947(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	tc := picture947Cases()[0]
	adapter, request, err := start947(t, upstream.server, tc, `{"prompt":"a knight","generate_multi_view":true}`)
	if err != nil {
		t.Fatal(err)
	}
	done := observeUntilDone(t, adapter, request)
	if done.Phase != generation.UpstreamCompleted || len(done.Artifacts) != 3 {
		t.Fatalf("a multi-view task is three image claims: %+v", done)
	}
	for _, claim := range done.Artifacts {
		if claim.Role != "image" {
			t.Errorf("claim = %+v", claim)
		}
	}
}

// The default body, key by key. Before #947 the v1 body carried ai_model,
// aspect_ratio, generate_multi_view false and remove_background false (plus the
// reference pictures of image-to-image); now remove_background is gone and
// background opaque stands for it (v1's false meant the background stays; v2's
// default would remove it). Everything else is unchanged.
func TestPictureDefaultRequestBodyOnV2947(t *testing.T) {
	for _, tc := range picture947Cases() {
		t.Run(tc.offering, func(t *testing.T) {
			recorder := newPostRecorder(t)
			if _, _, err := start947(t, recorder.server, tc, ""); err != nil {
				t.Fatalf("the fake refused the default request: %v", err)
			}
			body := recorder.bodies("/meshy/openapi/v2/" + tc.endpoint)[0]
			want := map[string]any{"ai_model": tc.model, "aspect_ratio": "1:1", "background": "opaque", "generate_multi_view": false}
			for key, value := range want {
				if got, sent := body[key]; !sent || !jsonEqual(got, value) {
					t.Errorf("%s = %#v, want %#v", key, got, value)
				}
			}
			for key := range body {
				switch key {
				case "prompt":
				case "reference_image_urls":
					if !tc.edit {
						t.Errorf("a text request sent %s", key)
					}
				default:
					if _, expected := want[key]; !expected {
						t.Errorf("unexpected body key %s = %#v", key, body[key])
					}
				}
			}
			assertAbsent(t, tc.offering, body, "remove_background", "pose_mode", "reference_assets", "input_task_id")
		})
	}
}

// The removal switch maps to background, and multi-view (always transparent,
// refused with aspect_ratio or an opaque background) sends neither. Every
// Offering declares its own omit_when, so each of the four is checked.
func TestPictureBackgroundAndMultiViewWireOnV2947(t *testing.T) {
	for _, tc := range picture947Cases() {
		for name, extra := range map[string]struct {
			input      string
			background any // nil: not sent
			ratio      any
		}{
			"background kept":     {`"remove_background":false`, "opaque", "1:1"},
			"background removed":  {`"remove_background":true`, "transparent", "1:1"},
			"multi-view":          {`"generate_multi_view":true`, nil, nil},
			"multi-view removal":  {`"generate_multi_view":true,"remove_background":true`, nil, nil},
			"multi-view, ratio":   {`"generate_multi_view":true,"aspect_ratio":"16:9"`, nil, nil},
			"a ratio, no removal": {`"aspect_ratio":"16:9"`, "opaque", "16:9"},
		} {
			t.Run(tc.offering+" "+name, func(t *testing.T) {
				recorder := newPostRecorder(t)
				raw := strings.TrimSuffix(tc.input, "}") + "," + extra.input + "}"
				if _, _, err := start947(t, recorder.server, tc, raw); err != nil {
					t.Fatalf("the fake refused the request: %v", err)
				}
				body := recorder.bodies("/meshy/openapi/v2/" + tc.endpoint)[0]
				if got := body["background"]; got != extra.background {
					t.Errorf("background = %#v, want %#v", got, extra.background)
				}
				if got := body["aspect_ratio"]; got != extra.ratio {
					t.Errorf("aspect_ratio = %#v, want %#v", got, extra.ratio)
				}
				assertAbsent(t, tc.offering, body, "remove_background")
			})
		}
	}
}

// Tasks created before the move keep their frozen Offering snapshot: it still
// names the v1 route, so the in-flight task is read there, never resubmitted. The
// task below is created straight on the fake's v1 route.
func TestFrozenV1PictureTaskIsStillReadOnTheV1Route947(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	payload, _ := json.Marshal(map[string]any{"ai_model": "nano-banana-pro", "prompt": "a small robot", "aspect_ratio": "1:1"})
	create, _ := http.NewRequest(http.MethodPost, upstream.server.URL+"/meshy/openapi/v1/text-to-image", bytes.NewReader(payload))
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
	_, offering := upgradeOffering(t, "meshy/nano-banana-pro/text-to-image", upstream.server)
	adapter := upstream.adapter(t)
	done := observeUntilDone(t, adapter, generation.ObserveRequest{
		TaskID: "task-947-old", AttemptID: "attempt-947-old", Offering: frozenAsV1(t, offering),
		Job: generation.UpstreamJob{ProviderID: "meshy", RemoteID: created.Result}, Input: json.RawMessage(`{"prompt":"a small robot"}`),
	})
	if done.Phase != generation.UpstreamCompleted || len(done.Artifacts) != 1 || done.Artifacts[0].Role != "image" {
		t.Fatalf("the in-flight v1 task did not complete: %+v", done)
	}
	var read bool
	for _, line := range upstream.requestLog() {
		if line == "GET /meshy/openapi/v1/text-to-image/"+created.Result {
			read = true
		}
		if strings.HasPrefix(line, "POST ") && line != "POST /meshy/openapi/v1/text-to-image" {
			t.Errorf("the snapshot's task was resubmitted: %s", line)
		}
	}
	if !read {
		t.Fatalf("the frozen task was not read on its v1 route: %v", upstream.requestLog())
	}
}

// The webhook guard of #942 applies to the moved Offerings: a v2 delivery
// completes the task, a v1 body (no output) is dropped with a reason.
func TestPictureWebhookDeliveryFollowsTheV2Form947(t *testing.T) {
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
			adapter, request, err := start947(t, server, picture947Cases()[0], "")
			if err != nil {
				t.Fatal(err)
			}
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
