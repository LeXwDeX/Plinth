package app

import (
	"context"
	"io"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #838: a Rodin Gen-2.5 model is rigged by Rodin. The whole stack runs against
// the Hyper3D fake (real Catalog, the kernel resolving the source Task, the
// Hyper3D adapter, the asset store's delivery checks): the public Task of the
// rigging step is owned by generation from preparation to delivery.
func TestRodinRiggingOfARodinTaskIsDeliveredThroughGeneration(t *testing.T) {
	t.Parallel()
	harness, _, _ := fakeStackHarness(t, func(origin string) map[string]string {
		return map[string]string{
			"hyper3d_base_url": origin + "/hyper3d/api/v2",
			"hyper3d_api_key":  fakeUpstreamKeyPrefix + "test-key",
		}
	})
	source := submitStep(t, harness, generation.TextTo3D, "hyper3d/rodin-gen-2.5/text-to-3d",
		`{"prompt":"a small dragon standing","authorize_extra_credits":true}`, "rodin-rigging-source", nil)
	sourceTask := harness.runUntilTerminal(t, "owner-acme", source.TaskID)
	if sourceTask.State != generation.TaskSucceeded {
		t.Fatalf("source state = %s, failure = %#v", sourceTask.State, sourceTask.Failure)
	}

	rig := submitStep(t, harness, generation.Rigging, "hyper3d/rigging/rodin-task",
		`{"source_task":"`+string(sourceTask.ID)+`","bone_template":"dragon"}`, "rodin-rigging",
		map[string]string{"bone_template": "the model is a dragon"})
	task := harness.runUntilTerminal(t, "owner-acme", rig.TaskID)
	if task.State != generation.TaskSucceeded || task.Capability != generation.Rigging || task.Offering.ID != "hyper3d/rigging/rodin-task" {
		t.Fatalf("rigging state = %s capability = %s offering = %s failure = %#v", task.State, task.Capability, task.Offering.ID, task.Failure)
	}
	var model generation.Asset
	for _, asset := range task.Assets {
		if asset.Role == "model" {
			model = asset
		}
	}
	if model.ID == "" || model.Variant != "glb" || !model.Required || model.MediaType != "model/gltf-binary" {
		t.Fatalf("the rigging delivered no required GLB: %+v", task.Assets)
	}
	content, err := harness.module.OpenAsset(context.Background(), "owner-acme", task.ID, model.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(content.Body)
	_ = content.Body.Close()
	if len(data) < 20 || string(data[:4]) != "glTF" {
		t.Fatalf("the delivered model is not a GLB: %d bytes", len(data))
	}
}
