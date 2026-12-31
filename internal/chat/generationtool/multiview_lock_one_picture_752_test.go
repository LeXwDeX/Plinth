package generationtool_test

import (
	"strings"
	"testing"
)

// #752: the session locked Meshy 7.5 multiview and the person sends one
// picture. create_model_3d_from_image leaves that Offering out of the Agent's
// model list, but the person's lock still runs it; create_model_3d_from_views
// now takes one front picture on it (its min_items is 1). Either way the
// person is not stuck: the step runs on the locked model with the one picture.
func TestOnePictureUnderAMeshyMultiviewLockRuns(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"create_model_3d_from_image", "create_model_3d_from_views"} {
		t.Run(tool, func(t *testing.T) {
			run := runMultiviewIn(t, multiviewScenario{
				locked:   "meshy-7.5-multiview",
				also:     []string{meshyImageTo3D, meshyMultiviewImageTo3D},
				pictures: []string{"front-url"},
				toolName: tool,
			}, nil, `{"prompt":"a chair","reference_handles":["@img1"]}`, nil)
			if run.err != nil || run.result.NoSubmission || run.gateway.submitted.OfferingID != meshyMultiviewImageTo3D {
				t.Fatalf("one picture under the lock: %+v %v (submitted %q)", run.result, run.err, run.gateway.submitted.OfferingID)
			}
			wantReferenceOrder(t, run, []string{"front-url"})
			if choice, _ := run.content["model_choice"].(map[string]any); choice["source"] != "user" {
				t.Fatalf("model_choice = %v, want the person's lock", run.content["model_choice"])
			}
			if note, _ := run.content["reference_note"].(string); !strings.Contains(note, "正面") {
				t.Fatalf("reference_note = %q, want the front view named", note)
			}
		})
	}
}
