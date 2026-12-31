package app

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #851: with quad on and no parts, the H series (v3.1) delivers an FBX only,
// as the official pages say and the fake now does (#837, register entry
// tripo-v3/h-quad-fbx, constructed). The whole stack runs the shipped v3.1
// Offerings against the fake from submission to delivery: the Task ends with a
// readable result, never with an opaque failure, and the Agent's parameter
// text names the consequence.

// hQuadModel is the model file a finished quad task delivered.
func hQuadModel(t *testing.T, task generation.Task) generation.Asset {
	t.Helper()
	for _, asset := range task.Assets {
		if asset.Role == "model" && asset.StorageKey != "" {
			return asset
		}
	}
	t.Fatalf("the quad task delivered no model file: state %s, assets %+v", task.State, task.Assets)
	return generation.Asset{}
}

func TestTripoV31QuadOutputIsDeliveredFromSubmissionToDelivery(t *testing.T) {
	t.Parallel()
	harness, _, _, _ := fakeStackHarnessWithInputs(t, func(origin string) map[string]string {
		return map[string]string{
			"tripo_base_url": origin + "/tripo/v3",
			"tripo_api_key":  fakeUpstreamKeyPrefix + "quad-851",
		}
	})
	// The full-format Offering is the enabled v3.1 text Offering. Its primary
	// model is the converted GLTF (a GLB), and the conversion's source is the
	// quad task, whose own model is an FBX: this is the path the issue asked to
	// run (the single-format v3.1 Offerings are disabled, so they cannot be
	// submitted).
	accepted := submitStep(t, harness, generation.TextTo3D, "tripo/tripo-v3.1-full/text-to-3d",
		`{"prompt":"a knight","quad":true,"authorize_extra_credits":true}`, "h-quad-851",
		map[string]string{"quad": "用户明确要四边面"})
	task := harness.runUntilTerminal(t, "owner-acme", accepted.TaskID)
	if task.State != generation.TaskSucceeded {
		t.Fatalf("state = %s, failure = %#v: the quad task must be delivered, or fail with a readable reason", task.State, task.Failure)
	}
	model, converted := hQuadModel(t, task), generation.Asset{}
	for _, asset := range task.Assets {
		if asset.Role == "converted_model" && asset.Variant == "converted.gltf" && asset.StorageKey != "" {
			converted = asset
		}
	}
	if model.MediaType != "model/gltf-binary" || !strings.HasSuffix(model.StorageKey, ".glb") {
		t.Fatalf("primary model = %+v, want the converted GLB", model)
	}
	if converted.ID == "" || converted.MediaType != "model/gltf-binary" {
		t.Fatalf("converted.gltf = %+v: the conversion from the FBX source did not deliver", converted)
	}
}

func TestTripoV31QuadParameterNamesTheFBXOnlyConsequence(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{
		"tripo/tripo-v3.1/text-to-3d", "tripo/tripo-v3.1-full/text-to-3d",
		"tripo/tripo-v3.1/image-to-3d", "tripo/tripo-v3.1-full/image-to-3d", "tripo/tripo-v3.1-multiview/image-to-3d",
	} {
		offering, ok := product.Get(generation.OfferingID(id))
		if !ok {
			t.Fatalf("%s is not in the shipped Catalog", id)
		}
		found := false
		for _, parameter := range offering.Parameters {
			if parameter.Name != "quad" {
				continue
			}
			found = true
			if parameter.AdjustmentPolicy != "advised" {
				t.Fatalf("%s quad policy = %q", id, parameter.AdjustmentPolicy)
			}
			for what, text := range map[string]string{"description": parameter.Description, "adjustment_reason": parameter.AdjustmentReason} {
				if !strings.Contains(text, "FBX") || !strings.Contains(text, "预览") {
					t.Errorf("%s quad %s = %q: it must say the output is an FBX that cannot be previewed", id, what, text)
				}
			}
		}
		if !found {
			t.Fatalf("%s has no quad parameter", id)
		}
	}
}
