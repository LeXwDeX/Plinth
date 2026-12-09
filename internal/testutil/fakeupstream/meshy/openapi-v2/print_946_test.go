package meshyopenapiv2

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

// #946: the v2 Analyze Printability, Repair Printability and Multi-Color Print
// creates, from the OpenAPI v2 document and the three pages read on 2026-12-09
// (PrintAnalyzeRequest, PrintRepairRequest, PrintMultiColorRequest and their
// task outputs). No real v2 request of any of them exists, so every answer below
// is constructed from the document and every refusal text is ours.

const printModel = "https://assets.meshy.ai/source.glb"

func printBody(extra map[string]any) map[string]any {
	body := map[string]any{"model_url": printModel}
	for field, value := range extra {
		if value == nil {
			delete(body, field)
		} else {
			body[field] = value
		}
	}
	return body
}

// Every print create answers the task object alone and the task is read on the
// unified route; the output keys follow the page's output schema of each type.
func TestPrintCreatesAreTaskObjectsReadOnTheUnifiedRoute(t *testing.T) {
	for _, tc := range []struct {
		route, typ string
		body       map[string]any
		credits    float64
		outputs    []string
		absent     []string
	}{
		{"/print/analyze", "print-analyze", printBody(map[string]any{"printer_type": "sla"}), 0, []string{"printability"}, []string{"model_urls", "thumbnail_url"}},
		{"/print/repair", "print-repair", printBody(nil), 10, []string{"model_urls", "thumbnail_url", "print_repair_report"}, nil},
		{"/print/multi-color", "print-multi-color", printBody(map[string]any{"max_colors": 16, "style": "realistic", "max_depth": 6, "printer_brand": "bambu"}), 10,
			[]string{"model_urls"}, []string{"thumbnail_url", "texture_urls"}},
	} {
		t.Run(tc.typ, func(t *testing.T) {
			f := processingFixture(t)
			status, header, created := f.Do("POST", Prefix+tc.route, key, tc.body)
			if status != http.StatusAccepted || created["type"] != tc.typ || created["status"] != core.StatusPending {
				t.Fatalf("create = %d %v", status, created)
			}
			id := created["id"].(string)
			if _, alias := created["result"]; alias || created["output"] != nil || created["input"] == nil {
				t.Fatalf("the v2 create answers the task object alone, echoing the request: %v", created)
			}
			if got := header.Get("Location"); !strings.HasSuffix(got, "/tasks/"+id) || header.Get("Retry-After") == "" {
				t.Fatalf("create headers = %v", header)
			}
			if created["consumed_credits"].(float64) != tc.credits {
				t.Fatalf("consumed_credits = %v, want %v", created["consumed_credits"], tc.credits)
			}
			statuses, done := finishOnTasks(t, f, id)
			if strings.Join(statuses, ",") != "PENDING,IN_PROGRESS,SUCCEEDED" || done["type"] != tc.typ {
				t.Fatalf("flow = %v %v", statuses, done)
			}
			// A v2 object keeps its results under output: no top-level printability
			// or model_urls, and the analysis has no _version key.
			for _, flat := range []string{"printability", "model_urls", "print_repair_report"} {
				if _, has := done[flat]; has {
					t.Fatalf("a v2 object keeps %s under output: %v", flat, done)
				}
			}
			output := done["output"].(map[string]any)
			for _, name := range tc.outputs {
				if _, has := output[name]; !has {
					t.Errorf("output lacks %s: %v", name, output)
				}
			}
			for _, name := range tc.absent {
				if _, has := output[name]; has {
					t.Errorf("output carries %s: %v", name, output)
				}
			}
			if status, _, _ := f.Do("GET", Prefix+tc.route+"/"+id, key, nil); status != http.StatusNotFound {
				t.Fatalf("GET %s/{id} = %d", tc.route, status)
			}
			if status, _, _ := f.Do("DELETE", Prefix+"/tasks/"+id, key, nil); status != http.StatusOK {
				t.Fatalf("delete = %d", status)
			}
		})
	}
}

// The analysis is the real v1 sample's verdict with an intended_print that follows
// the printer and the size of the request; the 3MF of a multi-color print is a
// downloadable model_urls.3mf.
func TestPrintOutputsFollowTheRequest(t *testing.T) {
	f := processingFixture(t)
	for name, tc := range map[string]struct {
		body            map[string]any
		printer         string
		wall            float64
		height, longest any // nil means null
		dimensions      bool
	}{
		"default: FDM and 150 mm tall":        {printBody(nil), "fdm", 1, 150.0, nil, true},
		"SLA, 90 mm tall":                     {printBody(map[string]any{"printer_type": "sla", "intended_print_height_mm": 90}), "sla", 0.8, 90.0, nil, true},
		"full color, 200 mm longest":          {printBody(map[string]any{"printer_type": "full_color", "intended_print_longest_side_mm": 200}), "full_color", 2, nil, 200.0, true},
		"an OBJ is sized by its longest side": {printBody(map[string]any{"model_url": "https://assets.meshy.ai/source.obj"}), "fdm", 1, nil, 150.0, false},
		"null sizes are not sent":             {printBody(map[string]any{"intended_print_height_mm": nil, "intended_print_longest_side_mm": nil}), "fdm", 1, 150.0, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, created := f.Do("POST", Prefix+"/print/analyze", key, tc.body)
			if status != http.StatusAccepted {
				t.Fatalf("create = %d %v", status, created)
			}
			_, done := finishOnTasks(t, f, created["id"].(string))
			report := done["output"].(map[string]any)["printability"].(map[string]any)
			if _, has := report["_version"]; has {
				t.Fatalf("the v2 analysis has no _version: %v", report)
			}
			for _, key := range []string{"status", "issue_count", "error_count", "warning_count", "metrics", "intended_print", "thin_walls", "evaluated_at"} {
				if _, has := report[key]; !has {
					t.Errorf("the analysis lacks %s: %v", key, report)
				}
			}
			intended := report["intended_print"].(map[string]any)
			if intended["printer_type"] != tc.printer || intended["wall_thickness_mm"] != tc.wall || intended["height_mm"] != tc.height {
				t.Fatalf("intended_print = %v", intended)
			}
			if tc.longest != nil && intended["longest_side_mm"] != tc.longest {
				t.Fatalf("longest_side_mm = %v, want %v", intended["longest_side_mm"], tc.longest)
			}
			if tc.longest == nil && tc.dimensions && intended["longest_side_mm"] == nil {
				t.Fatalf("a measured GLB has a longest side: %v", intended)
			}
			if has := intended["dimensions_mm"] != nil; has != tc.dimensions {
				t.Fatalf("dimensions_mm = %v", intended["dimensions_mm"])
			}
		})
	}

	status, _, created := f.Do("POST", Prefix+"/print/multi-color", key, printBody(nil))
	if status != http.StatusAccepted {
		t.Fatalf("create = %d %v", status, created)
	}
	_, done := finishOnTasks(t, f, created["id"].(string))
	urls := done["output"].(map[string]any)["model_urls"].(map[string]any)
	archive, _ := urls["3mf"].(string)
	if len(urls) != 1 || archive == "" {
		t.Fatalf("model_urls = %v, want one 3mf", urls)
	}
	if status, contentType, data := f.Download(archive); status != http.StatusOK || contentType != "model/3mf" || len(data) == 0 {
		t.Fatalf("3mf = %d %q %d bytes", status, contentType, len(data))
	}
}

// Repair answers intended_print on the task object, from the create response on
// and in every status; the model is measured once it has finished.
func TestPrintRepairCarriesIntendedPrintOnTheTaskObject(t *testing.T) {
	f := processingFixture(t)
	status, _, created := f.Do("POST", Prefix+"/print/repair", key, printBody(map[string]any{"printer_type": "sla", "intended_print_height_mm": 80}))
	if status != http.StatusAccepted {
		t.Fatalf("create = %d %v", status, created)
	}
	early, _ := created["intended_print"].(map[string]any)
	if early == nil || early["printer_type"] != "sla" || early["height_mm"] != 80.0 || early["longest_side_mm"] != nil || early["dimensions_mm"] != nil {
		t.Fatalf("the create response has intended_print, not yet measured: %v", created)
	}
	_, done := finishOnTasks(t, f, created["id"].(string))
	late := done["intended_print"].(map[string]any)
	if late["longest_side_mm"] == nil || late["dimensions_mm"] == nil || late["wall_thickness_mm"] != 0.8 {
		t.Fatalf("intended_print once measured = %v", late)
	}
	if _, inOutput := done["output"].(map[string]any)["intended_print"]; inOutput {
		t.Fatalf("intended_print is on the task object, not in output: %v", done["output"])
	}
	report := done["output"].(map[string]any)["print_repair_report"].(map[string]any)
	if report["route"] != "topology" {
		t.Fatalf("print_repair_report = %v", report)
	}
}

func TestPrintRequestRules(t *testing.T) {
	f := processingFixture(t)
	for name, tc := range map[string]struct {
		route string
		body  map[string]any
		code  string // "" means accepted
	}{
		"analyze: a model URL":                             {"/print/analyze", printBody(nil), ""},
		"analyze: a GLB data URI of the official form":     {"/print/analyze", printBody(map[string]any{"model_url": "data:model/gltf-binary;base64,Z2xURg=="}), ""},
		"analyze: a glTF data URI":                         {"/print/analyze", printBody(map[string]any{"model_url": "data:model/gltf+json;base64,e30="}), ""},
		"analyze: any other data URI":                      {"/print/analyze", printBody(map[string]any{"model_url": "data:application/octet-stream;base64,Z2xURg=="}), "parameter_invalid_value"},
		"analyze: an STL URL":                              {"/print/analyze", printBody(map[string]any{"model_url": "https://assets.meshy.ai/part.stl"}), ""},
		"analyze: a ZIP URL":                               {"/print/analyze", printBody(map[string]any{"model_url": "https://assets.meshy.ai/part.zip"}), "parameter_invalid_value"},
		"analyze: no source":                               {"/print/analyze", printBody(map[string]any{"model_url": nil}), "parameter_missing"},
		"analyze: both sources":                            {"/print/analyze", printBody(map[string]any{"input_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300"}), "parameters_conflict"},
		"analyze: printer_type sla":                        {"/print/analyze", printBody(map[string]any{"printer_type": "sla"}), ""},
		"analyze: an unknown printer":                      {"/print/analyze", printBody(map[string]any{"printer_type": "resin"}), "parameter_invalid_value"},
		"analyze: height and longest side":                 {"/print/analyze", printBody(map[string]any{"intended_print_height_mm": 100, "intended_print_longest_side_mm": 120}), "parameters_conflict"},
		"analyze: a size given as text":                    {"/print/analyze", printBody(map[string]any{"intended_print_height_mm": 100, "intended_print_longest_side_mm": ""}), "parameter_invalid_type"},
		"analyze: height 0":                                {"/print/analyze", printBody(map[string]any{"intended_print_height_mm": 0}), "parameter_out_of_range"},
		"analyze: longest side 1001":                       {"/print/analyze", printBody(map[string]any{"intended_print_longest_side_mm": 1001}), "parameter_out_of_range"},
		"analyze: height 1000":                             {"/print/analyze", printBody(map[string]any{"intended_print_height_mm": 1000}), ""},
		"analyze: a height needs a GLB":                    {"/print/analyze", printBody(map[string]any{"model_url": "https://assets.meshy.ai/part.obj", "intended_print_height_mm": 100}), "parameter_invalid_value"},
		"analyze: a longest side takes any format":         {"/print/analyze", printBody(map[string]any{"model_url": "https://assets.meshy.ai/part.obj", "intended_print_longest_side_mm": 100}), ""},
		"analyze: a field the page does not define":        {"/print/analyze", printBody(map[string]any{"thumbnail_resolution": 512}), "parameter_unknown"},
		"analyze: a v1 field":                              {"/print/analyze", printBody(map[string]any{"printer_brand": "bambu"}), "parameter_unknown"},
		"repair: thumbnail_resolution 1024":                {"/print/repair", printBody(map[string]any{"thumbnail_resolution": 1024}), ""},
		"repair: thumbnail_resolution 256":                 {"/print/repair", printBody(map[string]any{"thumbnail_resolution": 256}), "parameter_invalid_value"},
		"repair: an unknown printer":                       {"/print/repair", printBody(map[string]any{"printer_type": "resin"}), "parameter_invalid_value"},
		"repair: height and longest side":                  {"/print/repair", printBody(map[string]any{"intended_print_height_mm": 100, "intended_print_longest_side_mm": 120}), "parameters_conflict"},
		"repair: no source":                                {"/print/repair", printBody(map[string]any{"model_url": nil}), "parameter_missing"},
		"multi-color: the Catalog default body":            {"/print/multi-color", printBody(map[string]any{"max_colors": 16, "style": "realistic", "max_depth": 6, "printer_brand": "bambu"}), ""},
		"multi-color: only a source":                       {"/print/multi-color", printBody(nil), ""},
		"multi-color: an FBX URL":                          {"/print/multi-color", printBody(map[string]any{"model_url": "https://assets.meshy.ai/part.fbx"}), ""},
		"multi-color: an STL URL":                          {"/print/multi-color", printBody(map[string]any{"model_url": "https://assets.meshy.ai/part.stl"}), "parameter_invalid_value"},
		"multi-color: max_colors 17":                       {"/print/multi-color", printBody(map[string]any{"max_colors": 17}), "parameter_out_of_range"},
		"multi-color: max_colors 0":                        {"/print/multi-color", printBody(map[string]any{"max_colors": 0}), "parameter_out_of_range"},
		"multi-color: max_colors -1":                       {"/print/multi-color", printBody(map[string]any{"max_colors": -1}), "parameter_out_of_range"},
		"multi-color: max_depth 0 is omitting it":          {"/print/multi-color", printBody(map[string]any{"max_depth": 0}), ""},
		"multi-color: max_depth 7":                         {"/print/multi-color", printBody(map[string]any{"max_depth": 7}), "parameter_out_of_range"},
		"multi-color: max_depth 2":                         {"/print/multi-color", printBody(map[string]any{"max_depth": 2}), "parameter_out_of_range"},
		"multi-color: style cartoon":                       {"/print/multi-color", printBody(map[string]any{"style": "cartoon"}), ""},
		"multi-color: an unknown style":                    {"/print/multi-color", printBody(map[string]any{"style": "flat"}), "parameter_invalid_value"},
		"multi-color: printer_brand prusa":                 {"/print/multi-color", printBody(map[string]any{"printer_brand": "prusa"}), ""},
		"multi-color: an unknown brand":                    {"/print/multi-color", printBody(map[string]any{"printer_brand": "stratasys"}), "parameter_invalid_value"},
		"multi-color: a printer type is not a field":       {"/print/multi-color", printBody(map[string]any{"printer_type": "fdm"}), "parameter_unknown"},
		"multi-color: no source":                           {"/print/multi-color", printBody(map[string]any{"model_url": nil}), "parameter_missing"},
		"multi-color: a GLB data URI of the official form": {"/print/multi-color", printBody(map[string]any{"model_url": "data:model/gltf-binary;base64,Z2xURg=="}), ""},
		"multi-color: a glTF data URI is not a GLB":        {"/print/multi-color", printBody(map[string]any{"model_url": "data:model/gltf+json;base64,e30="}), "parameter_invalid_value"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+tc.route, key, tc.body)
			if tc.code == "" {
				if status != http.StatusAccepted {
					t.Fatalf("a valid request got %d %v", status, response)
				}
				return
			}
			if status != http.StatusBadRequest || response["code"] != tc.code || response["type"] != "invalid_input" || response["message"] == "" {
				t.Fatalf("status %d body %v, want code %s", status, response, tc.code)
			}
			if _, has := response["doc_url"]; !has {
				t.Fatalf("the v2 error carries doc_url: %v", response)
			}
		})
	}
}

// Analyze Printability takes a task with a Meshy model behind it; Convert, Resize
// and Multi-Color Print tasks answer 404 "Printability not available" and an
// unknown task is a 404 too (OpenAPI v2 PrintAnalyzeRequest.input_task_id).
func TestPrintAnalyzeSourceTasks(t *testing.T) {
	f := processingFixture(t)
	source := source944(t, f)
	if status, _, response := f.Do("POST", Prefix+"/print/analyze", key, map[string]any{"input_task_id": source}); status != http.StatusAccepted {
		t.Fatalf("a text-to-3d source = %d %v", status, response)
	}
	// A repaired model is analysable, and so is a remesh of a generation and either
	// stage of a two-step Text to 3D task (text-to-3d-preview, text-to-3d-refine).
	preview := create(t, f, map[string]any{"mode": "preview", "prompt": "p"})
	finishOnTasks(t, f, preview)
	if status, _, response := f.Do("POST", Prefix+"/print/analyze", key, map[string]any{"input_task_id": preview}); status != http.StatusAccepted {
		t.Fatalf("a text-to-3d-preview source = %d %v", status, response)
	}
	for _, step := range []struct {
		route string
		body  map[string]any
	}{
		{"/print/repair", map[string]any{"input_task_id": source}},
		{"/remesh", map[string]any{"input_task_id": source}},
		{"/text-to-3d", map[string]any{"mode": "refine", "preview_task_id": preview}},
	} {
		status, _, created := f.Do("POST", Prefix+step.route, key, step.body)
		if status != http.StatusAccepted {
			t.Fatalf("%s = %d %v", step.route, status, created)
		}
		id := created["id"].(string)
		finishOnTasks(t, f, id)
		if status, _, response := f.Do("POST", Prefix+"/print/analyze", key, map[string]any{"input_task_id": id}); status != http.StatusAccepted {
			t.Fatalf("an analysis of %s = %d %v", step.route, status, response)
		}
	}
	for _, step := range []struct {
		route string
		body  map[string]any
	}{
		{"/convert", map[string]any{"input_task_id": source, "target_formats": []string{"glb"}}},
		{"/resize", map[string]any{"input_task_id": source, "resize_height": 1.8}},
		{"/print/multi-color", map[string]any{"input_task_id": source}},
	} {
		status, _, created := f.Do("POST", Prefix+step.route, key, step.body)
		if status != http.StatusAccepted {
			t.Fatalf("%s = %d %v", step.route, status, created)
		}
		id := created["id"].(string)
		finishOnTasks(t, f, id)
		status, _, response := f.Do("POST", Prefix+"/print/analyze", key, map[string]any{"input_task_id": id})
		if status != http.StatusNotFound || response["code"] != "task_not_found" {
			t.Fatalf("an analysis of %s = %d %v, want 404", step.route, status, response)
		}
	}
	if status, _, response := f.Do("POST", Prefix+"/print/analyze", key, map[string]any{"input_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300"}); status != http.StatusNotFound {
		t.Fatalf("an unknown task = %d %v", status, response)
	}
}

// Repair Printability takes a task with a GLB model: a Multi-Color Print task (a
// 3MF only) and an analysis of a file other than a GLB or an OBJ answer 400; an
// analysis of a task or of a GLB or OBJ file works (OpenAPI v2
// PrintRepairRequest.input_task_id).
func TestPrintRepairSourceTasks(t *testing.T) {
	f := processingFixture(t)
	source := source944(t, f)
	for _, step := range []struct {
		route  string
		body   map[string]any
		reject bool
	}{
		{"/print/analyze", map[string]any{"input_task_id": source}, false},
		{"/print/analyze", map[string]any{"model_url": "https://example.com/a.obj"}, false},
		{"/print/analyze", map[string]any{"model_url": "data:model/gltf-binary;base64,Z2xURg=="}, false},
		{"/print/analyze", map[string]any{"model_url": "https://example.com/a.stl"}, true},
		{"/print/analyze", map[string]any{"model_url": "data:model/gltf+json;base64,e30="}, true},
		{"/print/multi-color", map[string]any{"input_task_id": source}, true},
	} {
		status, _, created := f.Do("POST", Prefix+step.route, key, step.body)
		if status != http.StatusAccepted {
			t.Fatalf("%s %v = %d %v", step.route, step.body, status, created)
		}
		id := created["id"].(string)
		finishOnTasks(t, f, id)
		status, _, response := f.Do("POST", Prefix+"/print/repair", key, map[string]any{"input_task_id": id})
		if step.reject {
			if status != http.StatusBadRequest || response["code"] != "input_task_unsupported" {
				t.Errorf("a repair of %s %v = %d %v, want 400 input_task_unsupported", step.route, step.body, status, response)
			}
		} else if status != http.StatusAccepted {
			t.Errorf("a repair of %s %v = %d %v, want 202", step.route, step.body, status, response)
		}
	}
}

// The three routes serve no per-type read: the task is read on /tasks/{id} only.
func TestPrintRoutesAreCreateOnly(t *testing.T) {
	f := processingFixture(t)
	for _, route := range []string{"/print/analyze", "/print/repair", "/print/multi-color"} {
		if status, _, _ := f.Do("GET", Prefix+route+"/01a18514-059e-73f7-a0ce-0f88a12c9300", key, nil); status != http.StatusNotFound {
			t.Errorf("GET %s/{id} = %d", route, status)
		}
	}
}

// A model sent as a data URI comes back in input shortened to
// data:...;base64,[omitted ~N], not as the whole file (TaskBase.input).
func TestTaskInputShortensDataURIs(t *testing.T) {
	f := processingFixture(t)
	model := "data:model/gltf-binary;base64," + strings.Repeat("QUJD", 4096)
	status, _, created := f.Do("POST", Prefix+"/print/analyze", key, map[string]any{"model_url": model})
	if status != http.StatusAccepted {
		t.Fatalf("create = %d %v", status, created)
	}
	want := "data:model/gltf-binary;base64,[omitted ~12288]"
	if got := created["input"].(map[string]any)["model_url"]; got != want {
		t.Fatalf("the create echoes %v", got)
	}
	_, done := finishOnTasks(t, f, created["id"].(string))
	if got := done["input"].(map[string]any)["model_url"]; got != want {
		t.Fatalf("the poll echoes %v", got)
	}
}
