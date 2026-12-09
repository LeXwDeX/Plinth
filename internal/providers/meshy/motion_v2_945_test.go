package meshy_test

import (
	"context"
	"encoding/json"
	"errors"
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

// #945: Rigging, Animation and Text to Motion create on /openapi/v2/<endpoint> and
// read the unified task object on /openapi/v2/tasks/{id} (Meshy stops v1 on
// 2027-03-15). The v2 skeleton_template defaults to mixamo where v1 defaulted to
// meshyrig, so the Offering sends its chosen template every time: the
// Schema default stays meshyrig and no request leaves it to the upstream. The
// answers come from the shared fake, which follows the OpenAPI v2 document read
// 2026-12-09 and was not checked against the real service.

// motion945Case is one Offering's default request and what comes back.
type motion945Case struct {
	offering, endpoint, taskType string
	input                        string
	// source names the capability of the dependency source_task, "" for none.
	source generation.Capability
	// wire is the whole create body with the source field left out.
	wire map[string]any
	// variants are artifact variants the observation must carry.
	variants []string
}

func motion945Cases() []motion945Case {
	return []motion945Case{
		{
			offering: "meshy/processing/rigging", endpoint: "rigging", taskType: "rig", input: `{"source_task":"task-local"}`,
			source: generation.TextTo3D,
			// A default Rigging names the template: v2's default is mixamo, the Schema's is meshyrig.
			wire: map[string]any{"skeleton_template": "meshyrig"},
			variants: []string{
				"rigged_character_glb_url", "rigged_character_fbx_url",
				"basic_animations.walking_glb_url", "basic_animations.running_fbx_url",
			},
		},
		{
			offering: "meshy/processing/animation", endpoint: "animations", taskType: "animate", input: `{"source_task":"task-local","action_id":0}`,
			source:   generation.Rigging,
			wire:     map[string]any{"action_id": float64(0)},
			variants: []string{"animation_glb_url", "animation_fbx_url"},
		},
		{
			offering: "meshy/prime/text-to-motion", endpoint: "text-to-motion", taskType: "text-to-motion", input: `{"prompt":"a person waves"}`,
			wire:     map[string]any{"prompt": "a person waves", "mode": "prime", "duration": float64(3)},
			variants: []string{"fbx"},
		},
	}
}

// start945 starts an Offering on the fake and answers the adapter with the observe
// request; source is the remote id of the task source_task names.
func start945(t *testing.T, upstream *processing944, tc motion945Case, source string) (*meshy.Adapter, generation.ObserveRequest) {
	t.Helper()
	taskCatalog, offering := upgradeOffering(t, generation.OfferingID(tc.offering), upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, tc.input)
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
	})
	dependencies := map[string]generation.TaskDependency{}
	if tc.source != "" {
		dependencies["source_task"] = generation.TaskDependency{
			TaskID: "task-local", Capability: tc.source, ProviderID: "meshy",
			UpstreamJob: generation.UpstreamJob{ProviderID: "meshy", RemoteID: source},
		}
	}
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-945", AttemptID: "attempt-945", SubmissionKey: "submission-945", OwnerID: "owner", Offering: offering, Input: input,
		TaskDependencies: dependencies,
	})
	if err != nil || started.Job == nil {
		t.Fatalf("%s: the fake refused the create: %+v, %v", tc.offering, started, err)
	}
	return adapter, generation.ObserveRequest{TaskID: "task-945", AttemptID: "attempt-945", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque}
}

// rigOn945 runs the default Rigging on the fake and answers its remote id: the
// source an Animation names.
func rigOn945(t *testing.T, upstream *processing944) string {
	t.Helper()
	tc := motion945Cases()[0]
	adapter, request := start945(t, upstream, tc, upstream.source(t))
	if done := observeUntilDone(t, adapter, request); done.Phase != generation.UpstreamCompleted {
		t.Fatalf("the rig did not complete: %+v", done)
	}
	return request.Job.RemoteID
}

func TestMotionOfferingsCreateAndReadOnV2945(t *testing.T) {
	for _, tc := range motion945Cases() {
		t.Run(tc.endpoint, func(t *testing.T) {
			upstream := newProcessing944(t)
			var source string
			switch tc.source {
			case generation.TextTo3D:
				source = upstream.source(t)
			case generation.Rigging:
				source = rigOn945(t, upstream)
			}
			adapter, request := start945(t, upstream, tc, source)
			done := observeUntilDone(t, adapter, request)
			if done.Phase != generation.UpstreamCompleted {
				t.Fatalf("observation = %+v", done)
			}
			variants := map[string]bool{}
			for _, claim := range done.Artifacts {
				variants[claim.Variant] = true
			}
			for _, variant := range tc.variants {
				if !variants[variant] {
					t.Errorf("no %q artifact: %v", variant, variants)
				}
			}
			// The v2 output has no empty file: a file that was not made is null and gives no artifact.
			for variant := range variants {
				if strings.HasPrefix(variant, "processed_") {
					t.Errorf("an artifact for a file that was not asked for: %s", variant)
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
			if creates == 0 || reads == 0 {
				t.Fatalf("creates = %d, reads = %d; log = %v", creates, reads, upstream.log())
			}
			bodies := upstream.posts("/meshy/openapi/v2/" + tc.endpoint)
			body := bodies[len(bodies)-1]
			sourceField := map[string]string{"rigging": "input_task_id", "animations": "rig_task_id"}[tc.endpoint]
			want := len(tc.wire)
			if sourceField != "" {
				if body[sourceField] != source {
					t.Errorf("%s = %v, want %s", sourceField, body[sourceField], source)
				}
				want++
			}
			for field, value := range tc.wire {
				if !jsonEqual(body[field], value) {
					t.Errorf("%s = %#v, want %#v (body %v)", field, body[field], value, body)
				}
			}
			assertAbsent(t, tc.endpoint, body, "source_task", "source_asset", "source_url", "model_url", "texture_image_url", "include_fingers", "height_meters")
			if len(body) != want {
				t.Errorf("body has %d fields, want %d: %v", len(body), want, body)
			}
		})
	}
}

// The acceptance of #945: a Rigging that names no template and one that names
// meshyrig both send skeleton_template, so the skeleton stays the one the
// Offering chose before the move; a chosen template, fingers and height go out as
// before and texture_image_url, deprecated by Meshy, is never sent.
func TestRiggingAlwaysSendsTheSkeletonTemplate945(t *testing.T) {
	for name, tc := range map[string]struct {
		input string
		want  map[string]any
	}{
		"no template":              {`{"source_task":"task-local"}`, map[string]any{"skeleton_template": "meshyrig"}},
		"the old default by name":  {`{"source_task":"task-local","skeleton_template":"meshyrig"}`, map[string]any{"skeleton_template": "meshyrig"}},
		"fingers off, no template": {`{"source_task":"task-local","include_fingers":false}`, map[string]any{"skeleton_template": "meshyrig"}},
		"the v2 default by name":   {`{"source_task":"task-local","skeleton_template":"mixamo"}`, map[string]any{"skeleton_template": "mixamo"}},
		"an engine template":       {`{"source_task":"task-local","skeleton_template":"ue5_mannequin"}`, map[string]any{"skeleton_template": "ue5_mannequin"}},
		"height and fingers": {`{"source_task":"task-local","height_meters":1.7,"include_fingers":true}`,
			map[string]any{"skeleton_template": "meshyrig", "height_meters": 1.7, "include_fingers": true}},
	} {
		t.Run(name, func(t *testing.T) {
			upstream := newProcessing944(t)
			source := upstream.source(t)
			rig := motion945Cases()[0]
			rig.input = tc.input
			start945(t, upstream, rig, source)
			bodies := upstream.posts("/meshy/openapi/v2/rigging")
			if len(bodies) != 1 {
				t.Fatalf("create bodies = %v", bodies)
			}
			body := bodies[0]
			if body["input_task_id"] != source || len(body) != len(tc.want)+1 {
				t.Fatalf("body = %v, want input_task_id and %v", body, tc.want)
			}
			for field, want := range tc.want {
				if !jsonEqual(body[field], want) {
					t.Errorf("%s = %#v, want %#v", field, body[field], want)
				}
			}
		})
	}
}

// Tasks created before the move keep their frozen Offering snapshot: it still names
// the v1 route, so an in-flight task is read there and never resubmitted.
func TestFrozenV1MotionTasksAreStillReadOnTheV1Route945(t *testing.T) {
	for _, tc := range motion945Cases() {
		t.Run(tc.endpoint, func(t *testing.T) {
			upstream := newProcessing944(t)
			source := upstream.source(t)
			v1Bodies := map[string]map[string]any{
				"rigging":        {"input_task_id": source},
				"text-to-motion": {"prompt": "a person waves", "duration": 3, "mode": "prime"},
			}
			if tc.endpoint == "animations" {
				rig := post945(t, upstream, "/meshy/openapi/v1/rigging", map[string]any{"input_task_id": source})
				readV1Until945(t, upstream, "rigging", rig)
				v1Bodies["animations"] = map[string]any{"rig_task_id": rig, "action_id": 0}
			}
			created := post945(t, upstream, "/meshy/openapi/v1/"+tc.endpoint, v1Bodies[tc.endpoint])

			_, offering := upgradeOffering(t, generation.OfferingID(tc.offering), upstream.server)
			var options map[string]any
			if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
				t.Fatal(err)
			}
			options["api_version"] = "v1"
			delete(options, "task_endpoint")
			delete(options, "task_type")
			for _, entry := range options["result_assets"].([]any) {
				asset := entry.(map[string]any)
				path := asset["path"].(string)
				asset["path"] = "result" + strings.TrimPrefix(path, "output")
			}
			frozen := offering
			frozen.ProviderOptions, _ = json.Marshal(options)
			adapter := newMeshyAdapter(t, meshy.Config{
				BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
			})
			done := observeUntilDone(t, adapter, generation.ObserveRequest{
				TaskID: "task-945-old", AttemptID: "attempt-945-old", Offering: frozen,
				Job: generation.UpstreamJob{ProviderID: "meshy", RemoteID: created}, Input: json.RawMessage(`{}`),
			})
			if done.Phase != generation.UpstreamCompleted || len(done.Artifacts) == 0 {
				t.Fatalf("the in-flight v1 task did not complete: %+v", done)
			}
			var read bool
			for _, line := range upstream.log() {
				if strings.HasPrefix(line, "GET /meshy/openapi/v1/"+tc.endpoint+"/"+created) {
					read = true
				}
				if strings.HasPrefix(line, "POST ") && !strings.Contains(line, "/meshy/openapi/v1/") && !strings.HasSuffix(line, "/text-to-3d") {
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
func TestMotionWebhookDeliveryFollowsTheV2Form945(t *testing.T) {
	for _, tc := range motion945Cases() {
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
				var source string
				switch tc.source {
				case generation.TextTo3D:
					source = upstream.source(t)
				case generation.Rigging:
					source = rigOn945(t, upstream)
				}
				adapter, request := start945(t, upstream, tc, source)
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

// A rig the upstream cannot make (no humanoid) fails the task on v2 with the
// upstream's own code, which the adapter carries into the failure.
func TestRiggingNonHumanoidFailsWithTheUpstreamCode945(t *testing.T) {
	upstream := newProcessing944(t)
	rig := motion945Cases()[0]
	taskCatalog, offering := upgradeOffering(t, generation.OfferingID(rig.offering), upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, rig.input)
	source := upstream.source(t)
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: &http.Client{Transport: scenarioTransport945{base: upstream.server.Client().Transport, scenario: "rig-non-humanoid"}}, AllowHTTPAssets: true,
	})
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-945-nh", AttemptID: "attempt-945-nh", SubmissionKey: "submission-945-nh", OwnerID: "owner", Offering: offering, Input: input,
		TaskDependencies: map[string]generation.TaskDependency{"source_task": {
			TaskID: "task-local", Capability: generation.TextTo3D, ProviderID: "meshy",
			UpstreamJob: generation.UpstreamJob{ProviderID: "meshy", RemoteID: source},
		}},
	})
	if err != nil || started.Job == nil {
		t.Fatalf("the create failed: %+v, %v", started, err)
	}
	done := observeUntilDone(t, adapter, generation.ObserveRequest{
		TaskID: "task-945-nh", AttemptID: "attempt-945-nh", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque,
	})
	if done.Phase != generation.UpstreamFailed || done.Failure == nil || done.Failure.UpstreamCode != "model_not_riggable" {
		t.Fatalf("observation = %+v", done)
	}
}

// The v2 Rigging answers a source task Meshy no longer keeps with 400
// input_task_not_found, not v1's 404: it is still a definite source_expired
// failure (#325), not a generic invalid input.
func TestRiggingOfAnExpiredSourceFailsAsSourceExpired945(t *testing.T) {
	upstream := newProcessing944(t)
	rig := motion945Cases()[0]
	taskCatalog, offering := upgradeOffering(t, generation.OfferingID(rig.offering), upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, rig.input)
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
	})
	_, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-945-gone", AttemptID: "attempt-945-gone", SubmissionKey: "submission-945-gone", OwnerID: "owner", Offering: offering, Input: input,
		TaskDependencies: map[string]generation.TaskDependency{"source_task": {
			TaskID: "task-local", Capability: generation.TextTo3D, ProviderID: "meshy",
			UpstreamJob: generation.UpstreamJob{ProviderID: "meshy", RemoteID: "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"},
		}},
	})
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil {
		t.Fatalf("err = %v; want a ProviderError", err)
	}
	failure := provider.Failure
	if failure.Class != generation.FailureSourceExpired || failure.Retryable || failure.UpstreamStatus != http.StatusBadRequest || failure.UpstreamCode != "input_task_not_found" {
		t.Fatalf("failure = %+v; want a non-retryable source_expired from the 400 input_task_not_found", failure)
	}
	if !strings.Contains(failure.SafeDetail, "400 input_task_not_found") {
		t.Fatalf("safe detail = %q; want the upstream status and code it was judged by", failure.SafeDetail)
	}
}

// The v2 Rigging answers a source task without a preview image (a Convert task)
// with 404 input_task_unsupported: the source still exists, so it is the
// upstream refusal, not a source_expired failure, even though the create named
// an upstream task (#945).
func TestA404InputTaskUnsupportedIsNotASourceExpiry945(t *testing.T) {
	upstream := newProcessing944(t)
	rig := motion945Cases()[0]
	taskCatalog, offering := upgradeOffering(t, generation.OfferingID(rig.offering), upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, rig.input)
	converted := upstream.finished(t, "/convert", map[string]any{"input_task_id": upstream.source(t), "target_formats": []string{"fbx"}})
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
	})
	_, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-945-convert", AttemptID: "attempt-945-convert", SubmissionKey: "submission-945-convert", OwnerID: "owner", Offering: offering, Input: input,
		TaskDependencies: map[string]generation.TaskDependency{"source_task": {
			TaskID: "task-local", Capability: generation.TextTo3D, ProviderID: "meshy",
			UpstreamJob: generation.UpstreamJob{ProviderID: "meshy", RemoteID: converted},
		}},
	})
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil {
		t.Fatalf("err = %v; want a ProviderError", err)
	}
	failure := provider.Failure
	if failure.Class == generation.FailureSourceExpired || failure.UpstreamStatus != http.StatusNotFound || failure.UpstreamCode != "input_task_unsupported" {
		t.Fatalf("failure = %+v; want the upstream 404 input_task_unsupported refusal, not source_expired", failure)
	}
}

// scenarioTransport945 sets the fake's scenario header on every request.
type scenarioTransport945 struct {
	base     http.RoundTripper
	scenario string
}

func (s scenarioTransport945) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.Header.Set("X-Fake-Scenario", s.scenario)
	if s.base == nil {
		return http.DefaultTransport.RoundTrip(request)
	}
	return s.base.RoundTrip(request)
}

// post945 creates a task straight on the fake and answers its id (v1 answers
// result, v2 id).
func post945(t *testing.T, upstream *processing944, path string, body map[string]any) string {
	t.Helper()
	payload, _ := json.Marshal(body)
	request, _ := http.NewRequest(http.MethodPost, upstream.server.URL+path, strings.NewReader(string(payload)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer test")
	response, err := upstream.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var created struct {
		ID     string `json:"id"`
		Result string `json:"result"`
	}
	_ = json.NewDecoder(response.Body).Decode(&created)
	id := created.Result
	if id == "" {
		id = created.ID
	}
	if id == "" {
		t.Fatalf("POST %s = %d", path, response.StatusCode)
	}
	return id
}

// readV1Until945 polls a v1 task of the fake until it has succeeded.
func readV1Until945(t *testing.T, upstream *processing944, endpoint, id string) {
	t.Helper()
	for range 10 {
		request, _ := http.NewRequest(http.MethodGet, upstream.server.URL+"/meshy/openapi/v1/"+endpoint+"/"+id, nil)
		request.Header.Set("Authorization", "Bearer test")
		response, err := upstream.server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		var state struct {
			Status string `json:"status"`
		}
		_ = json.NewDecoder(response.Body).Decode(&state)
		response.Body.Close()
		if state.Status == "SUCCEEDED" {
			return
		}
	}
	t.Fatalf("the v1 %s task %s never succeeded", endpoint, id)
}
