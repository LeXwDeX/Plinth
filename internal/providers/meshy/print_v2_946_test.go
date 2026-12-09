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

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	meshycore "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	meshyopenapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
)

// #946: Analyze Printability, Repair Printability and Multi-Color Print create on
// /openapi/v2/print/{analyze,repair,multi-color} and read the unified task object
// on /openapi/v2/tasks/{id}; the analysis is output.printability (no _version),
// the repair report is output.print_repair_report beside the task's top-level
// intended_print, and the 3MF is output.model_urls.3mf. Tasks created before the
// move keep their frozen Offering snapshot and are read on the v1 route.

type print946Case struct {
	offering string
	endpoint string
	input    string
	// wire is the default v2 body (source excluded).
	wire map[string]any
	// roles are the artifact roles the observation must carry.
	roles []string
}

func print946Cases() []print946Case {
	return []print946Case{
		{
			offering: "meshy/processing/analyze-printability", endpoint: "print/analyze",
			input: `{"source_task":"task-local","printer_type":"sla","intended_print_height_mm":90}`,
			wire:  map[string]any{"printer_type": "sla", "intended_print_height_mm": float64(90)}, roles: []string{"report"},
		},
		{
			offering: "meshy/processing/repair-printability", endpoint: "print/repair",
			input: `{"source_task":"task-local","printer_type":"full_color","intended_print_longest_side_mm":120}`,
			wire:  map[string]any{"printer_type": "full_color", "intended_print_longest_side_mm": float64(120)}, roles: []string{"model", "report"},
		},
		{
			offering: "meshy/processing/multi-color-print", endpoint: "print/multi-color",
			input: `{"source_task":"task-local"}`,
			wire:  map[string]any{"style": "realistic", "max_colors": float64(16), "max_depth": float64(6), "printer_brand": "bambu"}, roles: []string{"print-archive"},
		},
	}
}

func start946(t *testing.T, upstream *processing944, tc print946Case, source string) (*meshy.Adapter, generation.ObserveRequest) {
	t.Helper()
	taskCatalog, offering := upgradeOffering(t, generation.OfferingID(tc.offering), upstream.server)
	// The repair Offering is disabled, so the Catalog does not normalize for it:
	// its input goes in as the Offering's own parameters.
	input := json.RawMessage(tc.input)
	if offering.Enabled {
		input = normalizedOfferingInput(t, taskCatalog, offering, tc.input)
	}
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
	})
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-946", AttemptID: "attempt-946", SubmissionKey: "submission-946", OwnerID: "owner", Offering: offering, Input: input,
		TaskDependencies: map[string]generation.TaskDependency{"source_task": {
			TaskID: "task-local", Capability: generation.TextTo3D, ProviderID: "meshy",
			UpstreamJob: generation.UpstreamJob{ProviderID: "meshy", RemoteID: source},
		}},
	})
	if err != nil || started.Job == nil {
		t.Fatalf("the fake refused the create: %+v, %v", started, err)
	}
	return adapter, generation.ObserveRequest{TaskID: "task-946", AttemptID: "attempt-946", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque}
}

func TestPrintOfferingsCreateAndReadOnV2946(t *testing.T) {
	for _, tc := range print946Cases() {
		t.Run(tc.endpoint, func(t *testing.T) {
			upstream := newProcessing944(t)
			source := upstream.source(t)
			adapter, request := start946(t, upstream, tc, source)
			done := observeUntilDone(t, adapter, request)
			if done.Phase != generation.UpstreamCompleted {
				t.Fatalf("observation = %+v", done)
			}
			roles := map[string]bool{}
			for _, claim := range done.Artifacts {
				roles[claim.Role] = true
			}
			if len(roles) != len(tc.roles) {
				t.Errorf("roles = %v, want %v", roles, tc.roles)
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
			assertAbsent(t, tc.endpoint, body, "source_task", "source_asset", "source_url", "model_url")
			// Nothing else goes out: the body is the source and the listed fields.
			if len(body) != len(tc.wire)+1 {
				t.Errorf("body has %d fields, want %d: %v", len(body), len(tc.wire)+1, body)
			}
		})
	}
}

// The normalized report of the v2 analysis carries the printer and the size the
// request named (wall 0.8 mm for SLA, a 90 mm print), read from
// output.printability; the repair's intended_print comes from the task object
// and its details from output.print_repair_report.
func TestPrintReportsAreReadFromTheV2TaskObject946(t *testing.T) {
	for _, tc := range print946Cases()[:2] {
		t.Run(tc.endpoint, func(t *testing.T) {
			upstream := newProcessing944(t)
			adapter, request := start946(t, upstream, tc, upstream.source(t))
			done := observeUntilDone(t, adapter, request)
			var report struct {
				Kind     string `json:"kind"`
				Analysis *struct {
					Status        string `json:"status"`
					IntendedPrint struct {
						PrinterType string   `json:"printer_type"`
						HeightMM    *float64 `json:"height_mm"`
						Wall        float64  `json:"wall_thickness_mm"`
						Dimensions  []float64
					} `json:"intended_print"`
					Metrics *struct {
						Holes *int64 `json:"holes"`
					} `json:"metrics"`
				} `json:"analysis"`
				Repair *struct {
					DetailsStatus string `json:"details_status"`
					Route         string `json:"route"`
					IntendedPrint *struct {
						PrinterType   string   `json:"printer_type"`
						LongestSideMM *float64 `json:"longest_side_mm"`
					} `json:"intended_print"`
				} `json:"repair"`
			}
			var found bool
			for _, claim := range done.Artifacts {
				if claim.Role == "report" {
					found = true
					if err := json.Unmarshal(claim.Inline, &report); err != nil {
						t.Fatal(err)
					}
				}
			}
			if !found {
				t.Fatalf("no report artifact: %+v", done.Artifacts)
			}
			switch tc.endpoint {
			case "print/analyze":
				a := report.Analysis
				if report.Kind != "analysis" || a == nil || a.Status == "" || a.Metrics == nil || a.Metrics.Holes == nil {
					t.Fatalf("analysis = %s", report.Kind)
				}
				if a.IntendedPrint.PrinterType != "sla" || a.IntendedPrint.Wall != 0.8 || a.IntendedPrint.HeightMM == nil || *a.IntendedPrint.HeightMM != 90 {
					t.Fatalf("intended_print = %+v", a.IntendedPrint)
				}
			case "print/repair":
				r := report.Repair
				if report.Kind != "repair" || r == nil || r.DetailsStatus != "reported" || r.Route != "topology" {
					t.Fatalf("repair = %+v", r)
				}
				if r.IntendedPrint == nil || r.IntendedPrint.PrinterType != "full_color" || r.IntendedPrint.LongestSideMM == nil || *r.IntendedPrint.LongestSideMM != 120 {
					t.Fatalf("the repair's intended_print comes from the task object: %+v", r.IntendedPrint)
				}
			}
		})
	}
}

// A saved GLB goes in as the official data URI, and the v2 task object echoes it
// shortened, so a model of any size does not overflow the report budget.
func TestPrintAnalyzeOfASavedModelStaysWithinTheReportBudget946(t *testing.T) {
	upstream := newProcessing944(t)
	taskCatalog, offering := upgradeOffering(t, "meshy/processing/analyze-printability", upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, `{"source_asset":"asset-model"}`)
	model := modelinputtest.Triangle(modelinputtest.Options{Textured: true})
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
		InputAssets: memoryInputAssets{content: model},
	})
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-946", AttemptID: "attempt-946", SubmissionKey: "submission-946", OwnerID: "owner-a", Offering: offering, Input: input,
		InputAssets: map[string][]generation.InputAsset{"source_asset": {ownedModel(model, "model")}},
	})
	if err != nil || started.Job == nil {
		t.Fatalf("start = %+v, %v", started, err)
	}
	bodies := upstream.posts("/meshy/openapi/v2/print/analyze")
	if len(bodies) != 1 || !strings.HasPrefix(bodies[0]["model_url"].(string), "data:model/gltf-binary;base64,") {
		t.Fatalf("the saved model goes in as the official data URI: %.80v", bodies)
	}
	done := observeUntilDone(t, adapter, generation.ObserveRequest{
		TaskID: "task-946", AttemptID: "attempt-946", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque,
	})
	if done.Phase != generation.UpstreamCompleted || len(done.Artifacts) != 1 || done.Artifacts[0].Role != "report" {
		t.Fatalf("observation = %+v", done)
	}
}

// Tasks created before the move keep their frozen Offering snapshot: the
// snapshot still names the v1 route, so the in-flight task is read there, never
// resubmitted, and its v1 body (the analysis at the top level with _version v1)
// still yields the report.
func TestFrozenV1PrintTasksAreStillReadOnTheV1Route946(t *testing.T) {
	v1Bodies := map[string]map[string]any{
		"print/analyze":     {"model_url": "https://assets.meshy.ai/source.glb", "printer_type": "fdm"},
		"print/multi-color": {"model_url": "https://assets.meshy.ai/source.glb", "max_colors": 4, "style": "realistic"},
	}
	for _, tc := range print946Cases() {
		if tc.endpoint == "print/repair" {
			continue // the v1 fake never served it
		}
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
			if assets, ok := options["result_assets"].([]any); ok {
				for _, entry := range assets {
					asset := entry.(map[string]any)
					asset["path"] = strings.TrimPrefix(asset["path"].(string), "output.")
				}
			}
			frozen := offering
			frozen.ProviderOptions, _ = json.Marshal(options)
			adapter := newMeshyAdapter(t, meshy.Config{
				BaseURL: upstream.server.URL + "/meshy", APIKey: "test", HTTPClient: upstream.server.Client(), AllowHTTPAssets: true,
			})
			done := observeUntilDone(t, adapter, generation.ObserveRequest{
				TaskID: "task-946-old", AttemptID: "attempt-946-old", Offering: frozen,
				Job: generation.UpstreamJob{ProviderID: "meshy", RemoteID: created.Result}, Input: json.RawMessage(`{}`),
			})
			if done.Phase != generation.UpstreamCompleted || len(done.Artifacts) != 1 {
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
// completes the task (the report comes out of output.printability), a v1 body (no
// output) is dropped with a reason.
func TestPrintWebhookDeliveryFollowsTheV2Form946(t *testing.T) {
	for _, tc := range print946Cases() {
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
				adapter, request := start946(t, upstream, tc, source)
				observeUntilDone(t, adapter, request)
				payload := receiver.finalDelivery(t, request.Job.RemoteID)
				observed, err := adapter.DecodeWebhook(context.Background(), generation.WebhookDecodeRequest{
					TaskID: request.TaskID, AttemptID: request.AttemptID, Offering: request.Offering, Job: request.Job, Payload: payload,
				})
				if version == "v2" {
					if err != nil || observed.Phase != generation.UpstreamCompleted || len(observed.Artifacts) != len(tc.roles) {
						t.Fatalf("decode = %+v, %v; want a completed observation with %d artifacts", observed, err, len(tc.roles))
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
