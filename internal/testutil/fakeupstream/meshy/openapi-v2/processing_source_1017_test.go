package meshyopenapiv2

import (
	"net/http"
	"testing"
)

// #1017: the fake refuses a processing source by the text of the OpenAPI v2
// request schemas (read 2026-12-09) and nothing wider.
//
//	RemeshRequest.input_task_id   a task made with Meshy T3 Preview, or a Retexture
//	                              task that kept its quads: 400 input_task_unsupported
//	UVUnwrapRequest.input_task_id a Meshy T3 Preview quad mesh: 400 input_task_unsupported
//	RetextureRequest.input_task_id for a Meshy T3 Preview quad mesh, meshy-n1: 400
//	                              input_task_unsupported
//
// Convert and Resize name no source refusal. Before #1017 the fake took the
// topology of the nearest request that named one anywhere in the chain, so a
// Retexture of a triangle Remesh (topology left out) of a quad one was refused,
// which the page does not say.
func TestProcessingSourceRefusalsFollowTheOfficialText(t *testing.T) {
	f := processingFixture(t)
	picture := pictureURI(t, 64)
	finished := func(route string, body map[string]any) string {
		id := create2(t, f, route, body)
		finishOnTasks(t, f, id)
		return id
	}
	standard := source944(t, f)
	generated := func(extra map[string]any) string {
		return finished("/image-to-3d", catalogImageBody(t, extra))
	}
	retextured := func(source string) string {
		return finished("/retexture", retextureBody(map[string]any{"model_url": nil, "input_task_id": source}))
	}
	quadRemesh := finished("/remesh", map[string]any{"input_task_id": standard, "topology": "quad"})
	// UV Unwrap takes at most 40,000 faces and a quad counts 2, so its cases use a small one.
	smallQuadRemesh := finished("/remesh", map[string]any{"input_task_id": standard, "topology": "quad", "target_polycount": 10000})
	// A Remesh that leaves topology out is a triangle mesh, whatever it was made from.
	triangleRemesh := finished("/remesh", map[string]any{"input_task_id": quadRemesh})
	remeshedQuadGeneration := generated(map[string]any{"should_remesh": true, "topology": "quad", "target_polycount": 20000})
	// The two-step Text to 3D makes text-to-3d-preview and text-to-3d-refine tasks;
	// the refine has the preview's mesh.
	remeshedQuadPreview := finished("/text-to-3d", map[string]any{"mode": "preview", "prompt": "p", "should_remesh": true, "topology": "quad", "target_polycount": 20000})
	remeshedQuadRefine := finished("/text-to-3d", map[string]any{"mode": "refine", "preview_task_id": remeshedQuadPreview})
	// "A standard model ignores it without a remesh": topology quad does nothing.
	unremeshedQuadGeneration := generated(map[string]any{"should_remesh": false, "topology": "quad"})
	t3Quad := generated(map[string]any{"ai_model": "meshy-t3-preview", "topology": "quad", "target_polycount": 10000})
	t3Triangle := generated(map[string]any{"ai_model": "meshy-t3-preview", "topology": "triangle", "target_polycount": 10000})
	n1 := func(source string) map[string]any {
		return retextureBody(map[string]any{"model_url": nil, "input_task_id": source, "texture_model": "meshy-n1", "texture_prompt": nil, "texture_image_url": picture, "texture_resolution": "2k", "enable_pbr": false})
	}

	for _, tc := range []struct {
		name, route string
		body        map[string]any
		code        string // "" is accepted
	}{
		// Remesh: any task made with T3 Preview, and a Retexture that kept its quads.
		{"remesh of a T3 Preview quad task", "/remesh", map[string]any{"input_task_id": t3Quad}, "input_task_unsupported"},
		{"remesh of a T3 Preview triangle task", "/remesh", map[string]any{"input_task_id": t3Triangle}, "input_task_unsupported"},
		{"remesh of a retexture of a quad remesh", "/remesh", map[string]any{"input_task_id": retextured(quadRemesh)}, "input_task_unsupported"},
		{"remesh of a retexture of a remeshed quad generation", "/remesh", map[string]any{"input_task_id": retextured(remeshedQuadGeneration)}, "input_task_unsupported"},
		{"remesh of a retexture of a remeshed quad text preview", "/remesh", map[string]any{"input_task_id": retextured(remeshedQuadPreview)}, "input_task_unsupported"},
		{"remesh of a retexture of the refine of a remeshed quad text preview", "/remesh", map[string]any{"input_task_id": retextured(remeshedQuadRefine)}, "input_task_unsupported"},
		{"remesh of a retexture of a retexture of a quad remesh", "/remesh", map[string]any{"input_task_id": retextured(retextured(quadRemesh))}, "input_task_unsupported"},
		{"remesh of a quad remesh itself", "/remesh", map[string]any{"input_task_id": quadRemesh}, ""},
		{"remesh of a remeshed quad generation itself", "/remesh", map[string]any{"input_task_id": remeshedQuadGeneration}, ""},
		{"remesh of a retexture of a triangle remesh made from a quad one", "/remesh", map[string]any{"input_task_id": retextured(triangleRemesh)}, ""},
		{"remesh of a retexture of an unremeshed quad request", "/remesh", map[string]any{"input_task_id": retextured(unremeshedQuadGeneration)}, ""},
		{"remesh of a retexture of a model_url file", "/remesh", map[string]any{"input_task_id": finished("/retexture", retextureBody(nil))}, ""},
		{"remesh of a retexture of a T3 Preview triangle task is not a T3 task", "/remesh", map[string]any{"input_task_id": retextured(t3Triangle)}, ""},
		// UV Unwrap: only the T3 Preview quad mesh.
		{"unwrap of a T3 Preview quad task", "/uv-unwrap", map[string]any{"input_task_id": t3Quad}, "input_task_unsupported"},
		{"unwrap of a T3 Preview triangle task", "/uv-unwrap", map[string]any{"input_task_id": t3Triangle}, ""},
		{"unwrap of a quad remesh", "/uv-unwrap", map[string]any{"input_task_id": smallQuadRemesh}, ""},
		{"unwrap of a retexture of a quad remesh", "/uv-unwrap", map[string]any{"input_task_id": retextured(smallQuadRemesh)}, ""},
		// Retexture: meshy-n1 and the T3 Preview quad mesh.
		{"meshy-n1 retexture of a T3 Preview quad task", "/retexture", n1(t3Quad), "input_task_unsupported"},
		{"meshy-n1 retexture of a T3 Preview triangle task", "/retexture", n1(t3Triangle), ""},
		{"meshy-7 retexture of a T3 Preview quad task", "/retexture", retextureBody(map[string]any{"model_url": nil, "input_task_id": t3Quad}), ""},
		{"meshy-n1 retexture of a quad remesh", "/retexture", n1(quadRemesh), ""},
		// Convert and Resize name no source refusal.
		{"convert of a T3 Preview quad task", "/convert", map[string]any{"input_task_id": t3Quad, "target_formats": []string{"fbx"}}, ""},
		{"convert of a retexture of a quad remesh", "/convert", map[string]any{"input_task_id": retextured(quadRemesh), "target_formats": []string{"obj"}}, ""},
		{"resize of a T3 Preview quad task", "/resize", map[string]any{"input_task_id": t3Quad, "resize_height": 1.8}, ""},
		{"resize of a retexture of a quad remesh", "/resize", map[string]any{"input_task_id": retextured(quadRemesh), "resize_height": 1.8}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+tc.route, key, tc.body)
			if tc.code == "" {
				if status != http.StatusAccepted {
					t.Fatalf("status %d body %v, want accepted", status, response)
				}
				return
			}
			if status != http.StatusBadRequest || response["code"] != tc.code || response["type"] != "invalid_input" {
				t.Fatalf("status %d body %v, want 400 %s", status, response, tc.code)
			}
		})
	}
}
