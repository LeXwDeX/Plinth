package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1467 through the whole stack: the fake's processed GLB is over the export
// limit (lowered here; the real one is 150 MB), so the paid step succeeds with
// the GLB, requests no conversion and says which formats are missing.
func TestProcessedGLBOverTheExportLimitIsDelivered1467(t *testing.T) {
	document := strings.ReplaceAll(string(catalog.DefaultDocument()), `"max_source_bytes": 150000000`, `"max_source_bytes": 100`)
	file := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(file, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		id         string
		capability generation.Capability
		input      map[string]any
		original   bool
		missing    []string
	}{
		{"tripo/processing/rigging-v3", generation.Rigging, nil, true, []string{"fbx"}},
		{"tripo/processing/texture", generation.Retexture, map[string]any{"prompt": "brass"}, false, []string{"fbx", "obj", "stl", "usdz", "3mf"}},
		{"tripo/geometry/segment", "mesh-segmentation", nil, false, []string{"fbx", "obj", "stl", "usdz", "3mf"}},
		{"tripo/geometry/decimate-triangle", generation.Remesh, map[string]any{"face_limit": 1000}, true, []string{"fbx", "obj", "stl", "usdz", "3mf"}},
	} {
		t.Run(step.id, func(t *testing.T) {
			stack := newProcessingStackOf(t, 0, file)
			source := submitStep(t, stack.harness, generation.TextTo3D, "tripo/tripo-v3.1-full/text-to-3d",
				`{"prompt":"a brass robot","authorize_extra_credits":true,"output_formats":["GLTF"]}`, "source", map[string]string{"output_formats": "only the GLB is processed"})
			if task := stack.harness.runUntilTerminal(t, "owner-acme", source.TaskID); task.State != generation.TaskSucceeded {
				t.Fatalf("source: %s %+v", task.State, task.Failure)
			}
			before := len(stack.bodies())
			input := map[string]any{"source_task": source.TaskID, "authorize_extra_credits": true}
			for name, value := range step.input {
				input[name] = value
			}
			raw, _ := json.Marshal(input)
			accepted := submitStep(t, stack.harness, step.capability, generation.OfferingID(step.id), string(raw), "step", nil)
			task := stack.harness.runUntilTerminal(t, "owner-acme", accepted.TaskID)
			if task.State != generation.TaskSucceeded || task.Failure != nil {
				t.Fatalf("state %s, failure %+v", task.State, task.Failure)
			}
			if after := len(stack.bodies()); after != before {
				t.Fatalf("%d paid conversions were requested", after-before)
			}
			model, original := assetOf(task, "model", "glb"), assetOf(task, "original_model", "glb")
			if model.ID == "" || !model.Required || model.Size <= 100 || (original.ID != "") != step.original || step.original && original.SHA256 != model.SHA256 {
				t.Fatalf("assets = %+v", task.Assets)
			}
			if got := strings.Join(generation.OversizeFormats(task), ","); got != strings.Join(step.missing, ",") || len(task.Notices) != 1 || task.Notices[0].LimitBytes != 100 {
				t.Fatalf("notices = %+v", task.Notices)
			}
			// The processed GLB is read once to record it and once to store it.
			counts, paths := stack.downloads.files()
			for _, path := range paths {
				if counts[path] > 2 {
					t.Errorf("%s was fetched %d times", path, counts[path])
				}
			}
		})
	}
}
