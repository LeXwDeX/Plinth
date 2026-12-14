package meshyopenapiv2

import (
	"net/http"
	"testing"

	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
)

// #1075: the shared v2 engine answers an input_task_id that names no task of the
// account with 404 input_task_not_found and one that has not succeeded with 400
// input_task_not_ready, the codes of the OpenAPI v2 document (read 2026-12-09:
// the Error code list and the input_task_id text of PrintAnalyzeRequest,
// PrintRepairRequest and PrintMultiColorRequest) on every route that takes a task
// as its source. The statuses were already right; the codes used to be
// task_not_found and parameter_invalid_value.
const unknownTask1075 = "01a18514-059e-73f7-a0ce-0f88a12c9300"

func TestSourceTaskRefusalsCarryTheInputTaskCodes(t *testing.T) {
	f := processingFixture(t)
	// An accepted one-call text-to-3d task that is never polled stays unfinished.
	unfinished := create(t, f, oneCall(nil))
	routes := []struct {
		route string
		body  func(id string) map[string]any
	}{
		{"/retexture", func(id string) map[string]any {
			return retextureBody(map[string]any{"model_url": nil, "input_task_id": id})
		}},
		{"/remesh", func(id string) map[string]any { return map[string]any{"input_task_id": id} }},
		{"/resize", func(id string) map[string]any { return map[string]any{"input_task_id": id, "resize_height": 1.8} }},
		{"/convert", func(id string) map[string]any {
			return map[string]any{"input_task_id": id, "target_formats": []string{"glb"}}
		}},
		{"/uv-unwrap", func(id string) map[string]any { return map[string]any{"input_task_id": id} }},
		{"/print/analyze", func(id string) map[string]any { return map[string]any{"input_task_id": id} }},
		{"/print/repair", func(id string) map[string]any { return map[string]any{"input_task_id": id} }},
		{"/print/multi-color", func(id string) map[string]any { return map[string]any{"input_task_id": id} }},
	}
	for _, tc := range routes {
		t.Run(tc.route, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+tc.route, key, tc.body(unknownTask1075))
			if status != http.StatusNotFound || response["code"] != "input_task_not_found" || response["message"] == "" {
				t.Fatalf("an unknown task = %d %v, want 404 input_task_not_found", status, response)
			}
			if _, has := response["doc_url"]; !has {
				t.Fatalf("the v2 error carries doc_url: %v", response)
			}
			status, _, response = f.Do("POST", Prefix+tc.route, key, tc.body(unfinished))
			if status != http.StatusBadRequest || response["code"] != "input_task_not_ready" || response["type"] != "invalid_input" {
				t.Fatalf("a task that has not succeeded = %d %v, want 400 input_task_not_ready", status, response)
			}
			if _, has := response["doc_url"]; !has {
				t.Fatalf("the v2 error carries doc_url: %v", response)
			}
		})
	}
}

// The Image to 3D routes read a text-to-image task: an unknown one is a 404
// input_task_not_found and one still running a 400 input_task_not_ready.
func TestImageSourceTaskRefusalsCarryTheInputTaskCodes(t *testing.T) {
	f := imageFixture(t)
	status, _, source := f.Do("POST", meshyopenapiv1.Prefix+"/text-to-image", key, map[string]any{"ai_model": "nano-banana-pro", "prompt": "a robot"})
	if status != http.StatusAccepted {
		t.Fatalf("source create = %d %v", status, source)
	}
	unfinished := source["result"].(string)
	for _, route := range []string{"/image-to-3d", "/multi-image-to-3d"} {
		status, _, response := f.Do("POST", Prefix+route, key, map[string]any{"input_task_id": unknownTask1075, "should_texture": false})
		if status != http.StatusNotFound || response["code"] != "input_task_not_found" || response["type"] != "not_found" {
			t.Fatalf("%s from an unknown task = %d %v", route, status, response)
		}
		status, _, response = f.Do("POST", Prefix+route, key, map[string]any{"input_task_id": unfinished, "should_texture": false})
		if status != http.StatusBadRequest || response["code"] != "input_task_not_ready" || response["type"] != "invalid_input" {
			t.Fatalf("%s from a task that has not succeeded = %d %v", route, status, response)
		}
	}
}
