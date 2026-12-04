package hyper3d_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/hyper3d"
)

const riggingOffering = generation.OfferingID("hyper3d/rigging/rodin-task")

// riggingRequest is a Start request for the shipped Rodin Rigging Offering from
// a delivered Rodin Gen-2.5 task.
func riggingRequest(t *testing.T, input string) generation.StartRequest {
	t.Helper()
	return generation.StartRequest{
		OwnerID: "owner", TaskID: "rig", AttemptID: "attempt", SubmissionKey: "once", Offering: nativeCandidate(t, riggingOffering),
		Input: json.RawMessage(input),
		TaskDependencies: map[string]generation.TaskDependency{"source_task": {
			TaskID: "source", ProviderID: "hyper3d", Capability: generation.TextTo3D, OfferingID: "hyper3d/rodin-gen-2.5/text-to-3d",
			UpstreamJob: generation.UpstreamJob{ProviderID: "hyper3d", RemoteID: "private-rodin-uuid"},
		}},
	}
}

func TestRiggingCatalogOfferingIsAValidRodinOffering(t *testing.T) {
	if err := hyper3d.ValidateOffering(nativeCandidate(t, riggingOffering)); err != nil {
		t.Fatal(err)
	}
}

// The wire of the shipped Offering: POST /rigging with asset_id (the source's
// private uuid), the GLB format, the chosen template and skinning method, and no
// file. The auto template stays off the wire (the page: omitting it is auto);
// the skinning method is always sent, because the page defines no default for
// it and Plinth's "shell" must not silently become whatever the upstream picks.
func TestRiggingStartSendsAssetIDAndTheChosenOptions(t *testing.T) {
	for name, tc := range map[string]struct {
		input string
		want  map[string][]string
	}{
		"defaults": {
			`{"source_task":"source","bone_template":"auto","skinning_method":"shell"}`,
			map[string][]string{"asset_id": {"private-rodin-uuid"}, "geometry_file_format": {"glb"}, "skinning_method": {"shell"}},
		},
		"chosen": {
			`{"source_task":"source","bone_template":"quadruped","skinning_method":"core"}`,
			map[string][]string{"asset_id": {"private-rodin-uuid"}, "geometry_file_format": {"glb"}, "bone_template": {"quadruped"}, "skinning_method": {"core"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/api/v2/rigging" || r.Method != http.MethodPost {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(r.MultipartForm.Value, tc.want) || len(r.MultipartForm.File) != 0 {
					t.Errorf("fields = %#v files = %d", r.MultipartForm.Value, len(r.MultipartForm.File))
				}
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"message":"Submitted.","uuid":"rig-task","jobs":{"uuids":["j1"],"subscription_key":"rig-subscription"},"consumed":0.5}`)
			}))
			defer server.Close()
			port := adapter(t, server.URL+"/api/v2", server.Client(), imageInputs{})
			got, err := port.Start(context.Background(), riggingRequest(t, tc.input))
			if err != nil || got.Job == nil || got.Job.RemoteID != "rig-task" || got.Phase != generation.UpstreamAccepted || calls != 1 {
				t.Fatalf("Start = %#v, %v (calls %d)", got, err, calls)
			}
			var state struct {
				TaskUUID       string          `json:"task_uuid"`
				ConsumedCredit json.RawMessage `json:"consumed_credit"`
			}
			if json.Unmarshal(got.Opaque, &state) != nil || state.TaskUUID != "rig-task" || string(state.ConsumedCredit) != "0.5" {
				t.Errorf("checkpoint = %s", got.Opaque)
			}
		})
	}
}

// Anything but a delivered, same-provider Rodin generation never reaches the
// upstream: a Texture result, a Bang result, a Rigging result, an uploaded
// file, another provider's task, a second source or a stray input.
func TestRiggingStartRefusesEverythingButARodinSource(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = io.WriteString(w, `{"uuid":"x","jobs":{"subscription_key":"k"}}`)
	}))
	defer server.Close()
	port := adapter(t, server.URL+"/api/v2", server.Client(), imageInputs{})
	mutate := func(edit func(*generation.StartRequest)) generation.StartRequest {
		request := riggingRequest(t, `{"source_task":"source"}`)
		edit(&request)
		return request
	}
	dependency := func(request *generation.StartRequest, edit func(*generation.TaskDependency)) {
		value := request.TaskDependencies["source_task"]
		edit(&value)
		request.TaskDependencies["source_task"] = value
	}
	for name, request := range map[string]generation.StartRequest{
		"texture result": mutate(func(r *generation.StartRequest) {
			dependency(r, func(d *generation.TaskDependency) {
				d.Capability, d.OfferingID = generation.Retexture, "hyper3d/texture/local-model"
			})
		}),
		"bang result": mutate(func(r *generation.StartRequest) {
			dependency(r, func(d *generation.TaskDependency) {
				d.Capability, d.OfferingID = generation.Capability("mesh-segmentation"), "hyper3d/bang/rodin-task"
			})
		}),
		"rigging result": mutate(func(r *generation.StartRequest) {
			dependency(r, func(d *generation.TaskDependency) { d.Capability, d.OfferingID = generation.Rigging, riggingOffering })
		}),
		"other provider": mutate(func(r *generation.StartRequest) {
			dependency(r, func(d *generation.TaskDependency) {
				d.ProviderID, d.UpstreamJob.ProviderID = "tripo", "tripo"
			})
		}),
		"no source": mutate(func(r *generation.StartRequest) { r.TaskDependencies = nil }),
		"another id": mutate(func(r *generation.StartRequest) {
			dependency(r, func(d *generation.TaskDependency) { d.TaskID = "other" })
		}),
		"blank upstream id": mutate(func(r *generation.StartRequest) {
			dependency(r, func(d *generation.TaskDependency) { d.UpstreamJob.RemoteID = " " })
		}),
		"extra dependency": mutate(func(r *generation.StartRequest) {
			r.TaskDependencies["extra"] = r.TaskDependencies["source_task"]
		}),
		"uploaded file": mutate(func(r *generation.StartRequest) {
			r.InputAssets = map[string][]generation.InputAsset{"source_task": {{ID: "m", OwnerID: "owner", OriginalFilename: "m.glb", MediaType: "model/gltf-binary"}}}
		}),
	} {
		t.Run(name, func(t *testing.T) {
			if result, err := port.Start(context.Background(), request); err == nil || result.Job != nil {
				t.Fatalf("accepted: %#v", result)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("a refused source reached the upstream %d times", calls)
	}
}

// The official page returns a business failure as HTTP 201 with an error field.
func TestRiggingBusinessErrorIsNotASubmission(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"error":"ASSET_NOT_AVAILABLE","message":"not available"}`)
	}))
	defer server.Close()
	port := adapter(t, server.URL+"/api/v2", server.Client(), imageInputs{})
	got, err := port.Start(context.Background(), riggingRequest(t, `{"source_task":"source"}`))
	if err == nil || got.Job != nil {
		t.Fatalf("Start = %#v, %v", got, err)
	}
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.UpstreamCode != "ASSET_NOT_AVAILABLE" || provider.Failure.Retryable {
		t.Fatalf("error = %v", err)
	}
}

// The download list of a Rigging task has no documented file names (a register
// gap, #838), so the model is chosen by what the list holds: one GLB is the
// model; with several, the one whose name says rig; otherwise the Attempt fails
// saying why. A list with no GLB waits and then fails with the same bound as the
// other declared files.
func TestRiggingSelectsTheModelFromAnUndocumentedList(t *testing.T) {
	step := nativeCandidate(t, riggingOffering)
	step.AssetHosts = []string{"127.0.0.1"}
	for name, tc := range map[string]struct {
		list    []string
		want    string
		failure string
	}{
		"the only GLB":              {[]string{"model.glb", "preview.webp", "notes.txt"}, "model.glb", ""},
		"a GLB with another name":   {[]string{"Armature_final.glb"}, "Armature_final.glb", ""},
		"the rig among several":     {[]string{"base_basic_pbr.glb", "model_rigged.glb", "other.glb"}, "model_rigged.glb", ""},
		"upper-case rig":            {[]string{"a.glb", "RIG.glb"}, "RIG.glb", ""},
		"camel-case rig":            {[]string{"model.glb", "modelRigged.glb"}, "modelRigged.glb", ""},
		"rig inside a word":         {[]string{"original.glb", "model_rigged.glb"}, "model_rigged.glb", ""},
		"only rig inside words":     {[]string{"original.glb", "bright.glb"}, "", "多个"},
		"words that start with rig": {[]string{"model.glb", "right_hand.glb", "rigid.glb"}, "", "多个"},
		"upper-case rigged":         {[]string{"MODEL.glb", "MODEL_RIGGED.glb"}, "MODEL_RIGGED.glb", ""},
		"several indistinct":        {[]string{"a.glb", "b.glb"}, "", "多个"},
		"several rigs":              {[]string{"rig_a.glb", "rig_b.glb"}, "", "多个"},
	} {
		t.Run(name, func(t *testing.T) {
			list := make([]map[string]string, 0, len(tc.list))
			for _, file := range tc.list {
				list = append(list, map[string]string{"name": file, "path": "/u/" + file})
			}
			result := observeWithList(t, step, list)
			if tc.failure != "" {
				if result.Phase != generation.UpstreamFailed || result.Failure == nil || result.Failure.Class != generation.FailureProtocol ||
					result.Failure.Retryable || !strings.Contains(result.Failure.SafeDetail, tc.failure) || len(result.Artifacts) != 0 {
					t.Fatalf("result = %#v", result)
				}
				return
			}
			if result.Phase != generation.UpstreamCompleted || len(result.Artifacts) != 1 {
				t.Fatalf("result = %#v", result)
			}
			model := result.Artifacts[0]
			if model.Role != "model" || model.Variant != "glb" || model.MediaType != "model/gltf-binary" || !strings.HasSuffix(model.Locator, "/"+tc.want) {
				t.Fatalf("model claim = %#v", model)
			}
		})
	}
}

// A list without a GLB, or whose only GLB has a locator that cannot be
// delivered, waits and then fails with a reason that names which of the two it
// was.
func TestRiggingWithoutAGLBWaitsThenFailsClearly(t *testing.T) {
	step := nativeCandidate(t, riggingOffering)
	step.AssetHosts = []string{"127.0.0.1"}
	for name, tc := range map[string]struct {
		file    string
		url     func(server string) string
		failure string
	}{
		"no GLB":            {"preview.webp", func(server string) string { return server + "/u/preview.webp" }, "没有 GLB 模型文件"},
		"GLB with bad link": {"model_rigged.glb", func(string) string { return "relative/model_rigged.glb" }, "GLB 模型文件地址无效"},
	} {
		t.Run(name, func(t *testing.T) {
			opaque := json.RawMessage(`{"task_uuid":"task-uuid","subscription_key":"key"}`)
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v2/status":
					_, _ = io.WriteString(w, `{"jobs":[{"status":"Done"}]}`)
				case "/api/v2/download":
					_ = json.NewEncoder(w).Encode(map[string]any{"list": []map[string]string{{"name": tc.file, "url": tc.url(server.URL)}}})
				}
			}))
			defer server.Close()
			port := adapter(t, server.URL+"/api/v2", server.Client(), nil)
			for poll := 1; poll <= 20; poll++ {
				result, err := port.Observe(context.Background(), generation.ObserveRequest{
					TaskID: "task", AttemptID: "attempt", Offering: step,
					Job: generation.UpstreamJob{ProviderID: "hyper3d", RemoteID: "task-uuid"}, Opaque: opaque,
				})
				if err != nil {
					t.Fatal(err)
				}
				if result.Phase == generation.UpstreamFailed {
					if result.Failure == nil || result.Failure.Class != generation.FailureProtocol || result.Failure.Retryable || !strings.Contains(result.Failure.SafeDetail, tc.failure) {
						t.Fatalf("failure = %#v", result.Failure)
					}
					return
				}
				if result.Phase != generation.UpstreamRunning || len(result.Artifacts) != 0 {
					t.Fatalf("poll %d = %#v", poll, result)
				}
				opaque = result.Opaque
			}
			t.Fatal("the list was polled without bound")
		})
	}
}

// A Rigging Offering that asks for more than the first batch (an upload, a
// custom skeleton, an engine skeleton, animation) or that declares the wrong
// source is refused when it is loaded.
func TestRiggingOfferingDeclarationIsValidated(t *testing.T) {
	edit := func(change func(*generation.Offering)) generation.Offering {
		step := nativeCandidate(t, riggingOffering)
		step.Parameters = append([]generation.Parameter(nil), step.Parameters...)
		step.Outputs = append([]generation.AssetRequirement(nil), step.Outputs...)
		change(&step)
		return step
	}
	options := func(raw string) func(*generation.Offering) {
		return func(o *generation.Offering) { o.ProviderOptions = json.RawMessage(raw) }
	}
	for name, step := range map[string]generation.Offering{
		"wrong capability": edit(func(o *generation.Offering) { o.Capability = generation.Retexture }),
		"upload parameter": edit(func(o *generation.Offering) {
			o.Parameters = append(o.Parameters, generation.Parameter{Name: "model", Type: "asset", MaxBytes: 1 << 20, MediaTypes: []string{"model/gltf-binary"}})
		}),
		"custom skeleton": edit(func(o *generation.Offering) {
			o.Parameters = append(o.Parameters, generation.Parameter{Name: "hierarchy", Type: "text"})
		}),
		"engine skeleton": edit(func(o *generation.Offering) {
			o.Parameters = append(o.Parameters, generation.Parameter{Name: "export_skeleton_type", Type: "select"})
		}),
		"animation": edit(func(o *generation.Offering) {
			o.Parameters = append(o.Parameters, generation.Parameter{Name: "animation_preset", Type: "text"})
		}),
		"custom template option": edit(func(o *generation.Offering) {
			for i := range o.Parameters {
				if o.Parameters[i].Name == "bone_template" {
					o.Parameters[i].Options = append([]generation.ParameterOption(nil), o.Parameters[i].Options...)
					o.Parameters[i].Options = append(o.Parameters[i].Options, generation.ParameterOption{Value: "custom", Label: "custom"})
				}
			}
		}),
		"unknown skinning option": edit(func(o *generation.Offering) {
			for i := range o.Parameters {
				if o.Parameters[i].Name == "skinning_method" {
					o.Parameters[i].Options = append([]generation.ParameterOption(nil), o.Parameters[i].Options...)
					o.Parameters[i].Options = append(o.Parameters[i].Options, generation.ParameterOption{Value: "magic", Label: "magic"})
				}
			}
		}),
		"source not a task": edit(func(o *generation.Offering) {
			for i := range o.Parameters {
				if o.Parameters[i].Name == "source_task" {
					o.Parameters[i].Type = "text"
				}
			}
		}),
		"source from any provider": edit(func(o *generation.Offering) {
			for i := range o.Parameters {
				if o.Parameters[i].Name == "source_task" {
					o.Parameters[i].SameProvider = false
				}
			}
		}),
		"source of another capability": edit(func(o *generation.Offering) {
			for i := range o.Parameters {
				if o.Parameters[i].Name == "source_task" {
					o.Parameters[i].TaskCapabilities = []generation.Capability{generation.Retexture}
				}
			}
		}),
		"source optional": edit(func(o *generation.Offering) {
			for i := range o.Parameters {
				if o.Parameters[i].Name == "source_task" {
					o.Parameters[i].Required = false
				}
			}
		}),
		"fbx template":    edit(options(`{"endpoint":"rigging","observe_endpoint":"status","download_endpoint":"download","request_template":{"geometry_file_format":"fbx"},"download_files":[{"name_suffix":".glb"}]}`)),
		"template field":  edit(options(`{"endpoint":"rigging","observe_endpoint":"status","download_endpoint":"download","request_template":{"geometry_file_format":"glb","bone_template":"human"},"download_files":[{"name_suffix":".glb"}]}`)),
		"no model output": edit(func(o *generation.Offering) { o.Outputs = nil }),
		"unsafe endpoint": edit(options(`{"endpoint":"rigging/../x","observe_endpoint":"status","download_endpoint":"download","request_template":{"geometry_file_format":"glb"},"download_files":[{"name_suffix":".glb"}]}`)),
	} {
		t.Run(name, func(t *testing.T) {
			if err := hyper3d.ValidateOffering(step); err == nil {
				t.Fatal("invalid Rigging declaration accepted")
			}
		})
	}
}

// run starts a step and observes it to completion; it returns the Attempt's
// upstream job and the final observation.
func (r *routedRodin) run(offering generation.Offering, frozen json.RawMessage, dependencies map[string]generation.TaskDependency, assets map[string][]generation.InputAsset) (generation.UpstreamJob, generation.Observation) {
	r.t.Helper()
	ctx := context.Background()
	observation, err := r.port.Start(ctx, generation.StartRequest{
		OwnerID: "owner", TaskID: "task", AttemptID: "attempt", SubmissionKey: "once", Offering: offering,
		Input: frozen, TaskDependencies: dependencies, InputAssets: assets,
	})
	if err != nil || observation.Job == nil {
		r.t.Fatalf("%s: start = %+v, %v", offering.ID, observation, err)
	}
	job := *observation.Job
	for polls := 0; observation.Phase != generation.UpstreamCompleted; polls++ {
		if polls > 40 {
			r.t.Fatalf("%s: the fake never completed; last phase %s", offering.ID, observation.Phase)
		}
		observation, err = r.port.Observe(ctx, generation.ObserveRequest{
			TaskID: "task", AttemptID: "attempt", Offering: offering, Input: frozen, Job: job, Opaque: observation.Opaque,
		})
		if err != nil {
			r.t.Fatalf("%s: observe: %v", offering.ID, err)
		}
	}
	return job, observation
}

// A Rodin task delivered through the fake is rigged through the fake: the
// Adapter sends the task's upstream uuid as asset_id, follows the status and the
// download, and the claimed GLB is a valid model whose bytes the Adapter opens.
func TestRiggingOfARodinTaskDeliversThroughTheFake(t *testing.T) {
	f := newRoutedRodin(t)
	source, ok := f.product.Get("hyper3d/rodin-gen-2.5/text-to-3d")
	if !ok {
		t.Fatal("Rodin source Offering missing")
	}
	_, sourceInput, err := f.product.Normalize(source.Capability, source.ID, rodinInputJSON(t, string(source.ID), nil))
	if err != nil {
		t.Fatal(err)
	}
	sourceJob, _ := f.run(source, sourceInput, nil, nil)

	rigging, ok := f.product.Get(riggingOffering)
	if !ok {
		t.Fatal("Rigging Offering missing")
	}
	_, frozen, err := f.product.Normalize(rigging.Capability, rigging.ID, json.RawMessage(`{"source_task":"source","bone_template":"human"}`))
	if err != nil {
		t.Fatalf("the Schema refused a valid Rigging input: %v", err)
	}
	dependencies := map[string]generation.TaskDependency{"source_task": {
		TaskID: "source", ProviderID: "hyper3d", Capability: generation.TextTo3D, OfferingID: source.ID, UpstreamJob: sourceJob,
	}}
	_, final := f.run(rigging, frozen, dependencies, nil)
	if len(final.Artifacts) != 1 {
		t.Fatalf("artifacts = %+v", final.Artifacts)
	}
	claim := final.Artifacts[0]
	if claim.Role != "model" || claim.Variant != "glb" || claim.MediaType != "model/gltf-binary" {
		t.Fatalf("claim = %+v", claim)
	}
	body, _, err := f.port.OpenAsset(context.Background(), generation.OpenAssetRequest{Offering: rigging, Claim: claim})
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(body)
	_ = body.Close()
	if err != nil || len(data) == 0 || string(data[:4]) != "glTF" {
		t.Fatalf("model bytes = %d, %v", len(data), err)
	}
}

// The Schema refuses what the first batch does not offer, before anything is
// submitted or paid: an unknown template, the custom skeleton and its inputs, an
// engine skeleton, animation, an uploaded model and a skinning method outside
// the two the page's examples use.
func TestRiggingSchemaRefusesWhatTheFirstBatchDoesNotOffer(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	rigging, _ := product.Get(riggingOffering)
	for name, input := range map[string]string{
		"no source":         `{}`,
		"unknown template":  `{"source_task":"s","bone_template":"fish"}`,
		"custom template":   `{"source_task":"s","bone_template":"custom"}`,
		"unknown skinning":  `{"source_task":"s","skinning_method":"magic"}`,
		"hierarchy":         `{"source_task":"s","hierarchy":"[]"}`,
		"engine skeleton":   `{"source_task":"s","export_skeleton_type":"ue5"}`,
		"animation":         `{"source_task":"s","animation_preset":["walk"]}`,
		"uploaded model":    `{"source_task":"s","model":"m"}`,
		"geometry override": `{"source_task":"s","geometry_file_format":"fbx"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := product.Normalize(rigging.Capability, rigging.ID, json.RawMessage(input)); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	for name, input := range map[string]string{
		"defaults": `{"source_task":"s"}`,
		"chosen":   `{"source_task":"s","bone_template":"dragon","skinning_method":"core"}`,
	} {
		if _, _, err := product.Normalize(rigging.Capability, rigging.ID, json.RawMessage(input)); err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
}
