package meshyopenapiv2

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #835: the v2 one-call Text to 3D and the unified /tasks/{id} route, from the
// v2 OpenAPI read on 2026-12-04. No real v2 sample exists for either, so every
// answer below is constructed from that page.

func oneCall(extra map[string]any) map[string]any {
	body := map[string]any{"prompt": "a robot", "should_texture": true, "texture_model": "meshy-7"}
	for key, value := range extra {
		body[key] = value
	}
	return body
}

func readTask(t *testing.T, f *testkit.Fixture, id string) (int, http.Header, map[string]any) {
	t.Helper()
	return f.Do("GET", Prefix+"/tasks/"+id, key, nil)
}

func finishOnTasks(t *testing.T, f *testkit.Fixture, id string) ([]string, map[string]any) {
	t.Helper()
	var seen []string
	for i := 0; i < 8; i++ {
		_, _, body := readTask(t, f, id)
		state := body["status"].(string)
		seen = append(seen, state)
		if state == core.StatusSucceeded || state == core.StatusFailed || state == core.StatusCanceled {
			return seen, body
		}
	}
	t.Fatalf("task %s never finished: %v", id, seen)
	return nil, nil
}

func TestOneCallTextureTaskIsOneTaskOnTheUnifiedRoute(t *testing.T) {
	f := newFixture(t)
	request := oneCall(map[string]any{"enable_pbr": true, "target_formats": []string{"glb", "obj"}})
	status, header, created := f.Do("POST", Prefix+"/text-to-3d", key, request)
	if status != http.StatusAccepted || created["type"] != "text-to-3d" || created["status"] != core.StatusPending {
		t.Fatalf("create = %d %v", status, created)
	}
	id := created["id"].(string)
	if created["result"] != id || created["output"] != nil || created["input"].(map[string]any)["texture_model"] != "meshy-7" {
		t.Fatalf("create body = %v", created)
	}
	if got := header.Get("Location"); !strings.HasSuffix(got, "/text-to-3d/"+id) || header.Get("Retry-After") == "" {
		t.Fatalf("create headers = %v", header)
	}
	// 20 for the mesh and 10 for the 2k texture: the one task is priced whole.
	if created["consumed_credits"].(float64) != 30 {
		t.Fatalf("consumed_credits = %v", created["consumed_credits"])
	}
	statuses, done := finishOnTasks(t, f, id)
	if strings.Join(statuses, ",") != "PENDING,IN_PROGRESS,SUCCEEDED" {
		t.Fatalf("flow = %v", statuses)
	}
	for _, key := range []string{"id", "type", "status", "progress", "created_at", "started_at", "finished_at", "expires_at", "preceding_tasks", "consumed_credits", "task_error", "input", "output"} {
		if _, has := done[key]; !has {
			t.Errorf("the task object lacks %s: %v", key, done)
		}
	}
	if _, flat := done["model_urls"]; flat || done["expires_at"] != nil || done["task_error"] != nil || done["type"] != "text-to-3d" {
		t.Fatalf("a v2 object keeps its results under output and has no expires_at: %v", done)
	}
	glb := testkit.Field(t, done, "output", "model_urls", "glb").(string)
	if status, contentType, data := f.Download(glb); status != http.StatusOK || contentType != "model/gltf-binary" || len(data) == 0 {
		t.Fatalf("glb = %d %q %d bytes", status, contentType, len(data))
	}
	formats := testkit.Field(t, done, "output", "model_urls").(map[string]any)
	if _, has := formats["mtl"]; !has || formats["fbx"] != nil {
		t.Fatalf("a textured one-call OBJ carries its MTL and only the asked formats: %v", formats)
	}
	maps := testkit.Field(t, done, "output", "texture_urls").([]any)[0].(map[string]any)
	for _, name := range []string{"base_color", "metallic", "roughness", "normal", "metallic_roughness", "emission"} {
		if _, has := maps[name]; !has {
			t.Errorf("a texture item carries all six maps (null when absent), lacks %s: %v", name, maps)
		}
	}
	if maps["base_color"] == nil || maps["emission"] != nil {
		t.Fatalf("texture maps = %v", maps)
	}
}

func TestOneCallWithoutTextureIsMeshOnly(t *testing.T) {
	f := newFixture(t)
	id := create(t, f, map[string]any{"prompt": "a robot", "should_texture": false})
	_, done := finishOnTasks(t, f, id)
	if textures := testkit.Field(t, done, "output", "texture_urls").([]any); len(textures) != 0 {
		t.Fatalf("a mesh-only task has no texture set: %v", textures)
	}
	if done["consumed_credits"].(float64) != 20 {
		t.Fatalf("consumed_credits = %v", done["consumed_credits"])
	}
}

func TestUnifiedRouteStatesAndErrors(t *testing.T) {
	f := newFixture(t)
	id := create(t, f, oneCall(nil))
	_, _, pending := readTask(t, f, id)
	if pending["status"] != core.StatusPending || pending["started_at"] != nil || pending["finished_at"] != nil ||
		pending["preceding_tasks"].(float64) != 3 || pending["output"] != nil {
		t.Fatalf("PENDING = %v", pending)
	}
	_, _, running := readTask(t, f, id)
	if running["status"] != core.StatusInProgress || running["started_at"] == nil || running["finished_at"] != nil ||
		running["preceding_tasks"].(float64) != 0 {
		t.Fatalf("IN_PROGRESS = %v", running)
	}
	// A running task cannot be deleted (409), a finished one can (empty 200),
	// and then it is gone on both read routes.
	if status, _, body := f.Do("DELETE", Prefix+"/tasks/"+id, key, nil); status != http.StatusConflict || body["code"] != "task_in_progress" {
		t.Fatalf("delete while running = %d %v", status, body)
	}
	finishOnTasks(t, f, id)
	if status, _, _ := f.Do("DELETE", Prefix+"/tasks/"+id, key, nil); status != http.StatusOK {
		t.Fatalf("delete = %d", status)
	}
	status, _, gone := readTask(t, f, id)
	if status != http.StatusNotFound || gone["type"] != "not_found" || gone["code"] != "task_not_found" ||
		gone["message"] != `Task "`+id+`" not found` || gone["doc_url"] != nil {
		t.Fatalf("deleted task = %d %v", status, gone)
	}
	if status, _, _ := f.Do("GET", Prefix+"/text-to-3d/"+id, key, nil); status != http.StatusNotFound {
		t.Fatalf("the legacy route still reads a deleted task: %d", status)
	}
	if status, _, body := f.Do("GET", Prefix+"/tasks/"+id, "", nil); status != http.StatusUnauthorized || body["code"] != "api_key_missing" || body["type"] != "authentication_error" {
		t.Fatalf("no key = %d %v", status, body)
	}
	if status, _, body := f.Do("GET", Prefix+"/tasks/not-an-id", key, nil); status != http.StatusNotFound || body["code"] != "task_not_found" {
		t.Fatalf("malformed id = %d %v", status, body)
	}
}

func TestUnifiedRouteReportsAFailedTaskWithAllFourErrorKeys(t *testing.T) {
	f := newFixture(t)
	id := create(t, f, oneCall(nil), "X-Fake-Task-Error", "service_unavailable")
	statuses, failed := finishOnTasks(t, f, id)
	if strings.Join(statuses, ",") != "PENDING,IN_PROGRESS,FAILED" || failed["output"] != nil || failed["consumed_credits"].(float64) != 0 {
		t.Fatalf("failed task = %v %v", statuses, failed)
	}
	taskError := failed["task_error"].(map[string]any)
	if len(taskError) != 4 || taskError["type"] != "service_unavailable" || taskError["code"] != nil || taskError["doc_url"] != nil || taskError["message"] == "" {
		t.Fatalf("task_error = %v", taskError)
	}
	id = create(t, f, oneCall(nil), "X-Fake-Task-Error", "timeout")
	_, failed = finishOnTasks(t, f, id)
	if taskError = failed["task_error"].(map[string]any); taskError["code"] != "timeout" || taskError["doc_url"] == nil {
		t.Fatalf("a coded error carries its doc_url: %v", taskError)
	}
}

// Every request below is refused with the v2 error body {type, code, message,
// doc_url} and the code the page documents for it.
func TestOneCallRequestRules(t *testing.T) {
	f := newFixture(t)
	for name, tc := range map[string]struct {
		body map[string]any
		code string // "" means accepted
	}{
		"textured without texture_model":     {map[string]any{"prompt": "p"}, "parameter_missing"},
		"mesh only needs no texture_model":   {map[string]any{"prompt": "p", "should_texture": false}, ""},
		"no prompt":                          {map[string]any{"should_texture": false}, "parameter_missing"},
		"texture_model outside the enum":     {oneCall(map[string]any{"texture_model": "meshy-6"}), "parameter_invalid_value"},
		"v1 parameter ultra_mode":            {oneCall(map[string]any{"ultra_mode": true}), "parameter_unknown"},
		"v1 parameter symmetry_mode":         {oneCall(map[string]any{"symmetry_mode": "auto"}), "parameter_unknown"},
		"preview_task_id is a known field":   {oneCall(map[string]any{"preview_task_id": "x"}), ""},
		"texture_prompt and image together":  {oneCall(map[string]any{"texture_prompt": "oak", "texture_image_url": "https://example.test/a.png"}), "parameters_conflict"},
		"texture_prompt alone":               {oneCall(map[string]any{"texture_prompt": "oak"}), ""},
		"texture_image_url alone":            {oneCall(map[string]any{"texture_image_url": "https://example.test/a.png"}), ""},
		"meshy-7 is not a one-call model":    {oneCall(map[string]any{"ai_model": "meshy-7"}), "parameter_invalid_value"},
		"meshy-7.1 one call":                 {oneCall(map[string]any{"ai_model": "meshy-7.1", "geometry_resolution": "4k"}), ""},
		"meshy-7.5 one call":                 {oneCall(map[string]any{"ai_model": "meshy-7.5", "geometry_resolution": "4k"}), ""},
		"4k geometry needs meshy-7.1":        {oneCall(map[string]any{"ai_model": "meshy-6", "geometry_resolution": "4k"}), "parameters_conflict"},
		"quad with Smart Topology":           {oneCall(map[string]any{"ai_model": "meshy-t2.5", "topology": "quad"}), "parameter_invalid_value"},
		"polycount out of the model range":   {oneCall(map[string]any{"ai_model": "meshy-t2.5", "target_polycount": 30001}), "parameter_out_of_range"},
		"meshy-6-lite texture has no 8k":     {oneCall(map[string]any{"texture_model": "meshy-6-lite", "texture_resolution": "8k"}), "parameters_conflict"},
		"meshy-n1 takes no texture_prompt":   {oneCall(map[string]any{"texture_model": "meshy-n1", "texture_prompt": "oak"}), "parameters_conflict"},
		"meshy-n1 takes no PBR":              {oneCall(map[string]any{"texture_model": "meshy-n1", "enable_pbr": true}), "parameters_conflict"},
		"meshy-n1 on meshy-6 needs an image": {oneCall(map[string]any{"texture_model": "meshy-n1", "ai_model": "meshy-6"}), "parameters_conflict"},
		"thumbnail_resolution 2048":          {oneCall(map[string]any{"thumbnail_resolution": 2048}), "parameter_invalid_value"},
		"prompt over 800":                    {oneCall(map[string]any{"prompt": strings.Repeat("a", 801)}), "parameter_out_of_range"},
		// The two-step flow ignores the one-call fields and keeps its own rules.
		"mode ignores an unknown field":      {map[string]any{"mode": "preview", "prompt": "p", "ultra_mode": true}, ""},
		"mode ignores texture_model":         {map[string]any{"mode": "preview", "prompt": "p", "texture_model": "none"}, ""},
		"refine still needs its preview":     {map[string]any{"mode": "refine"}, ""},
		"refine of a missing preview is 400": {map[string]any{"mode": "refine", "preview_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, body := f.Do("POST", Prefix+"/text-to-3d", key, tc.body)
			if tc.code == "" {
				// Not judged by the one-call rules: accepted, or refused by the
				// two-step rules with the legacy {message} envelope.
				if body["code"] != nil && body["code"] != "" {
					t.Fatalf("a request that names mode or is valid got a coded refusal: %d %v", status, body)
				}
				return
			}
			if status != http.StatusBadRequest || body["code"] != tc.code || body["type"] != "invalid_input" || body["message"] == "" {
				t.Fatalf("status %d body %v, want code %s", status, body, tc.code)
			}
			if _, has := body["doc_url"]; !has {
				t.Fatalf("the v2 error carries doc_url: %v", body)
			}
		})
	}
}

// A one-call task is not a preview: a refine of it is refused (400), and a
// v1 task input can name a succeeded one-call task like any other.
func TestOneCallTaskCannotBeRefined(t *testing.T) {
	f := newFixture(t)
	id := create(t, f, oneCall(nil))
	finishOnTasks(t, f, id)
	status, _, body := f.Do("POST", Prefix+"/text-to-3d", key, map[string]any{"mode": "refine", "preview_task_id": id})
	if status != http.StatusBadRequest {
		t.Fatalf("refine of a one-call task = %d %v", status, body)
	}
}

// The legacy two-step tasks are readable on the unified route as well, with the
// type the endpoint set.
func TestTwoStepTasksReadOnTheUnifiedRoute(t *testing.T) {
	f := newFixture(t)
	preview := create(t, f, map[string]any{"mode": "preview", "prompt": "p"})
	_, done := finishOnTasks(t, f, preview)
	if done["type"] != "text-to-3d-preview" || done["consumed_credits"].(float64) != 20 {
		t.Fatalf("preview on tasks = %v", done)
	}
	refine := create(t, f, map[string]any{"mode": "refine", "preview_task_id": preview})
	_, done = finishOnTasks(t, f, refine)
	if done["type"] != "text-to-3d-refine" || done["input"].(map[string]any)["preview_task_id"] != preview {
		t.Fatalf("refine on tasks = %v", done)
	}
}

// The create answer is the whole task object; the header thins it for a client
// that has to read the task id from whichever shape the provider answers. Both
// thin shapes still create the task, so a client that cannot name it has spent
// the create.
func TestCreateAnswerHeaderThinsTheCreateAnswer(t *testing.T) {
	cases := []struct {
		header    string
		wantID    bool
		wantAlias bool
	}{
		{"", true, true},
		{core.CreateAnswerIDOnly, true, false},
		{core.CreateAnswerNoID, false, false},
	}
	for _, c := range cases {
		t.Run("answer="+c.header, func(t *testing.T) {
			f := newFixture(t)
			status, _, created := f.Do("POST", Prefix+"/text-to-3d", key, oneCall(nil), core.CreateAnswerHeader, c.header)
			if status != http.StatusAccepted {
				t.Fatalf("create = %d %v", status, created)
			}
			_, hasID := created["id"]
			_, hasAlias := created["result"]
			if hasID != c.wantID || hasAlias != c.wantAlias {
				t.Fatalf("answer %q: id %v result %v in %v", c.header, hasID, hasAlias, created)
			}
		})
	}
}

// A PENDING task object counts the tasks ahead of it; the header changes that
// answer for a client that must tolerate a missing or malformed count. Only a
// PENDING answer carries it.
func TestPrecedingTasksHeaderChangesThePendingQueueCount(t *testing.T) {
	for _, c := range []struct {
		header string
		want   any
	}{
		{"", float64(3)},
		{"11", float64(11)},
		{"null", nil},
		{"many", "many"},
		{"-4", float64(3)},
	} {
		t.Run("count="+c.header, func(t *testing.T) {
			f := newFixture(t)
			_, _, created := f.Do("POST", Prefix+"/text-to-3d", key, oneCall(nil))
			id := created["id"].(string)
			_, _, pending := f.Do("GET", Prefix+"/tasks/"+id, key, nil, core.PrecedingTasksHeader, c.header)
			if pending["status"] != core.StatusPending || pending["preceding_tasks"] != c.want {
				t.Fatalf("pending = %v, want preceding_tasks %v", pending, c.want)
			}
			_, _, running := f.Do("GET", Prefix+"/tasks/"+id, key, nil, core.PrecedingTasksHeader, "11")
			if running["status"] != core.StatusInProgress || running["preceding_tasks"] != float64(0) {
				t.Fatalf("a running task counts nothing ahead: %v", running)
			}
		})
	}
}
