package hyper3dapiv2

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// finishedGeneration submits and finishes one Rodin generation, the only valid
// asset_id source of a Rigging request.
func finishedGeneration(t *testing.T, f *testkit.Fixture) submitted {
	t.Helper()
	generation := submit(t, f, "/rodin", textForm())
	poll(t, f, generation)
	return generation
}

func riggingStatus(f *testkit.Fixture, fields map[string]string, files ...string) (int, map[string]any) {
	status, _, body := f.Do("POST", Prefix+"/rigging", key, form(fields, files...))
	return status, body
}

func balance(t *testing.T, f *testkit.Fixture) float64 {
	t.Helper()
	status, _, body := f.Do("GET", Prefix+"/check_balance", key, nil)
	if status != http.StatusOK {
		t.Fatalf("check_balance = %d %v", status, body)
	}
	return testkit.Field(t, body, "balance").(float64)
}

func usageRecords(t *testing.T, f *testkit.Fixture) []any {
	t.Helper()
	status, _, body := f.Do("GET", Prefix+"/check_balance?usage_page=1", key, nil)
	if status != http.StatusOK {
		t.Fatalf("check_balance usage = %d %v", status, body)
	}
	records, _ := body["usage"].([]any)
	return records
}

// A Rodin task id is accepted, the receipt reserves 0.5 and the task runs to a
// download list with one GLB the file route serves (#838).
func TestRiggingFromARodinTaskDelivers(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	source := finishedGeneration(t, f)
	rig := submit(t, f, "/rigging", form(map[string]string{"asset_id": source.uuid, "geometry_file_format": "glb", "bone_template": "human", "skinning_method": "shell"}))
	_, _, receipt := f.Do("POST", Prefix+"/status", key, map[string]any{"subscription_key": rig.key})
	if receipt == nil {
		t.Fatal("status of a rigging task answered nothing")
	}
	if list := download(t, f, rig); len(list) != 0 {
		t.Fatalf("download before the jobs ended = %v", list)
	}
	poll(t, f, rig)
	list := download(t, f, rig)
	if len(list) != 1 {
		t.Fatalf("list = %v", list)
	}
	entry := list[0].(map[string]any)
	if entry["name"] != riggingModelName {
		t.Fatalf("name = %v", entry["name"])
	}
	status, contentType, data := f.Download(entry["url"].(string))
	if status != http.StatusOK || contentType != "model/gltf-binary" || len(data) == 0 {
		t.Fatalf("model = %d %q %d bytes", status, contentType, len(data))
	}
	if err := testkit.DeliveryErr(t, data, "model", "glb", "model/gltf-binary"); err != nil {
		t.Fatalf("GLB rejected by the delivery check: %v", err)
	}
	// The model carries a skin: the Offering's fidelity skeleton is checked on
	// the delivered bytes.
	skinned, err := fakeupstream.ModelFile("glb:skeleton")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, skinned.Data) {
		t.Errorf("the rigged model is not the skinned fixture: %d bytes against %d", len(data), len(skinned.Data))
	}
}

// The receipt of a Rigging submission carries consumed 0.5 and the page's
// message (docsRoot+"rigging").
func TestRiggingReceiptReservesHalfACredit(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	source := finishedGeneration(t, f)
	status, body := riggingStatus(f, map[string]string{"asset_id": source.uuid})
	if status != http.StatusCreated || body["error"] != nil {
		t.Fatalf("rigging = %d %v", status, body)
	}
	if got := testkit.Field(t, body, "consumed").(float64); got != 0.5 {
		t.Errorf("consumed = %v, want 0.5", got)
	}
	if body["message"] != "Submitted." {
		t.Errorf("message = %v", body["message"])
	}
}

// The credits are reserved at submission, charged when the jobs are Done and
// released when the task fails.
func TestRiggingReservesChargesAndReleasesCredits(t *testing.T) {
	t.Run("charged when done", func(t *testing.T) {
		f := newFixture(t, fakeupstream.Config{})
		source := finishedGeneration(t, f)
		before := balance(t, f)
		rig := submit(t, f, "/rigging", form(map[string]string{"asset_id": source.uuid}))
		if got := balance(t, f); got != before-0.5 {
			t.Errorf("balance after submit = %v, want %v (reserved)", got, before-0.5)
		}
		for _, record := range usageRecords(t, f) {
			if record.(map[string]any)["task_uuid"] == rig.uuid {
				t.Fatal("a reserved task already has a usage record")
			}
		}
		poll(t, f, rig)
		if got := balance(t, f); got != before-0.5 {
			t.Errorf("balance after done = %v, want %v (charged)", got, before-0.5)
		}
		found := false
		for _, record := range usageRecords(t, f) {
			entry := record.(map[string]any)
			if entry["task_uuid"] == rig.uuid {
				found = true
				if entry["amount"] != 0.5 || entry["item"] != "api_rigging_rodin" {
					t.Errorf("usage record = %v", entry)
				}
			}
		}
		if !found {
			t.Error("a finished rigging task has no usage record")
		}
	})
	t.Run("released when failed", func(t *testing.T) {
		f := newFixture(t, fakeupstream.Config{})
		source := finishedGeneration(t, f)
		before := balance(t, f)
		status, _, body := f.Do("POST", Prefix+"/rigging", key, form(map[string]string{"asset_id": source.uuid}), "X-Fake-Scenario", "task-failed")
		if status != http.StatusCreated || body["error"] != nil {
			t.Fatalf("rigging = %d %v", status, body)
		}
		rig := submitted{uuid: body["uuid"].(string), key: testkit.Field(t, body, "jobs", "subscription_key").(string)}
		if got := balance(t, f); got != before-0.5 {
			t.Errorf("balance after submit = %v, want %v (reserved)", got, before-0.5)
		}
		if flow := poll(t, f, rig); flow[len(flow)-1] != statusFailed {
			t.Fatalf("flow = %v", flow)
		}
		if got := balance(t, f); got != before {
			t.Errorf("balance after failure = %v, want %v (released)", got, before)
		}
		for _, record := range usageRecords(t, f) {
			if record.(map[string]any)["task_uuid"] == rig.uuid {
				t.Error("a failed task left a usage record")
			}
		}
	})
}

// asset_id must be a finished Rodin task: an unknown id is NO_SUCH_TASK; an
// unfinished task, a Texture result, a Bang result, a Rigging result and the uuid
// of an uploaded-model task are ASSET_NOT_AVAILABLE, and HTTP stays 201.
func TestRiggingSourceMustBeAFinishedRodinTask(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, body := riggingStatus(f, map[string]string{"asset_id": "00000000-0000-4000-8000-000000000001"})
	if status != http.StatusCreated || body["error"] != "NO_SUCH_TASK" {
		t.Fatalf("unknown asset = %d %v", status, body)
	}
	unfinished := submit(t, f, "/rodin", textForm())
	if status, body := riggingStatus(f, map[string]string{"asset_id": unfinished.uuid}); status != http.StatusCreated || body["error"] != "ASSET_NOT_AVAILABLE" {
		t.Fatalf("unfinished source = %d %v", status, body)
	}
	source := finishedGeneration(t, f)
	texture := submit(t, f, "/rodin_texture_only", form(map[string]string{"material": "PBR"}, "model", "image"))
	poll(t, f, texture)
	bang := submit(t, f, "/bang", form(map[string]string{"asset_id": source.uuid, "material": "PBR"}))
	poll(t, f, bang)
	rigged := submit(t, f, "/rigging", form(map[string]string{"asset_id": source.uuid}))
	poll(t, f, rigged)
	uploaded := submit(t, f, "/rigging", form(nil, "model"))
	poll(t, f, uploaded)
	for name, id := range map[string]string{"texture": texture.uuid, "bang": bang.uuid, "rigging": rigged.uuid, "uploaded-model rigging": uploaded.uuid} {
		status, body := riggingStatus(f, map[string]string{"asset_id": id})
		if status != http.StatusCreated || body["error"] != "ASSET_NOT_AVAILABLE" {
			t.Errorf("%s source = %d %v, want ASSET_NOT_AVAILABLE", name, status, body)
		}
		if body["uuid"] != nil {
			t.Errorf("%s source was accepted: %v", name, body)
		}
	}
}

// Exactly one of asset_id and model; custom needs exactly one of hierarchy and
// skeleton_description; the other values follow the page's domains.
func TestRiggingRequestRules(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	source := finishedGeneration(t, f)
	asset := func(extra map[string]string) map[string]string {
		fields := map[string]string{"asset_id": source.uuid}
		for name, value := range extra {
			fields[name] = value
		}
		return fields
	}
	valid := `[{"name":"root","parent":-1},{"name":"spine","parent":0}]`
	for name, tc := range map[string]struct {
		fields map[string]string
		files  []string
		reject bool
	}{
		"asset only":                 {asset(nil), nil, false},
		"model only":                 {nil, []string{"model"}, false},
		"both":                       {asset(nil), []string{"model"}, true},
		"neither":                    {map[string]string{"geometry_file_format": "glb"}, nil, true},
		"image with asset":           {asset(nil), []string{"image"}, false},
		"preset template":            {asset(map[string]string{"bone_template": "dragon"}), nil, false},
		"auto template":              {asset(map[string]string{"bone_template": "auto"}), nil, false},
		"template is case sensitive": {asset(map[string]string{"bone_template": "Human"}), nil, true},
		"unknown template":           {asset(map[string]string{"bone_template": "fish"}), nil, true},
		"preset with description":    {asset(map[string]string{"bone_template": "human", "skeleton_description": "two legs"}), nil, true},
		"preset with hierarchy":      {asset(map[string]string{"bone_template": "human", "hierarchy": valid}), nil, true},
		"custom with neither":        {asset(map[string]string{"bone_template": "custom"}), nil, true},
		"custom with both":           {asset(map[string]string{"bone_template": "custom", "hierarchy": valid, "skeleton_description": "x"}), nil, true},
		"custom with description":    {asset(map[string]string{"bone_template": "custom", "skeleton_description": "a snake"}), nil, false},
		"custom with hierarchy":      {asset(map[string]string{"bone_template": "custom", "hierarchy": valid}), nil, false},
		"custom with a cycle":        {asset(map[string]string{"bone_template": "custom", "hierarchy": `[{"name":"a","parent":1},{"name":"b","parent":0}]`}), nil, true},
		"custom with a blank name":   {asset(map[string]string{"bone_template": "custom", "hierarchy": `[{"name":" ","parent":-1}]`}), nil, true},
		"fbx output":                 {asset(map[string]string{"geometry_file_format": "fbx"}), nil, false},
		"obj output":                 {asset(map[string]string{"geometry_file_format": "obj"}), nil, true},
		"core skinning":              {asset(map[string]string{"skinning_method": "core"}), nil, false},
		"unknown skinning":           {asset(map[string]string{"skinning_method": "magic"}), nil, true},
		"ue5 on fbx":                 {asset(map[string]string{"export_skeleton_type": "UE5", "geometry_file_format": "fbx"}), nil, false},
		"ue5 on glb":                 {asset(map[string]string{"export_skeleton_type": "ue5", "geometry_file_format": "glb"}), nil, true},
		"ue5 with an upload":         {map[string]string{"export_skeleton_type": "ue5", "geometry_file_format": "fbx"}, []string{"model"}, true},
		"unknown skeleton":           {asset(map[string]string{"export_skeleton_type": "godot"}), nil, true},
		"preset with files":          {asset(map[string]string{"animation_preset": "walk"}), []string{"animation_files"}, true},
		"in place with files":        {asset(map[string]string{"in_place": "true"}), []string{"animation_files"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			status, body := riggingStatus(f, tc.fields, tc.files...)
			if status != http.StatusCreated {
				t.Fatalf("status = %d %v", status, body)
			}
			if tc.reject {
				if body["error"] == nil || body["uuid"] != nil {
					t.Fatalf("accepted: %v", body)
				}
				if message, _ := body["message"].(string); strings.TrimSpace(message) == "" {
					t.Errorf("a rejection carries a message: %v", body)
				}
				return
			}
			if body["error"] != nil || body["uuid"] == nil {
				t.Fatalf("rejected: %v", body)
			}
		})
	}
}

// The route is a constructed endpoint with no sample, and its note names the
// source and the gap.
func TestRiggingEndpointIsConstructed(t *testing.T) {
	var found bool
	for _, endpoint := range endpoints {
		if endpoint.Path != "/rigging" {
			continue
		}
		found = true
		if endpoint.Evidence != fakeupstream.EvidenceConstructed || endpoint.Sample != "" || endpoint.DocURL != docsRoot+"rigging" || endpoint.CheckedAt != "2026-12-04" {
			t.Errorf("endpoint = %+v", endpoint)
		}
		for _, want := range []string{"gap", riggingModelName, "HTTP 201", "0.5 credits"} {
			if !strings.Contains(endpoint.Note, want) {
				t.Errorf("note lacks %q", want)
			}
		}
	}
	if !found {
		t.Fatal("POST /rigging is not a fake endpoint")
	}
}
