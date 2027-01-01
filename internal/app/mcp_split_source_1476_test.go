package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1476: a free step of the external MCP on a whole split result still runs and
// says which part it took, also to a retry. A named part and a model that was
// never split get no note.
func TestMCPFreeStepOnASplitModelSaysWhichPart1476(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	application, owner, client := mcpFakeUpstreamClient(t)
	finish := func(started map[string]any) generation.Task {
		t.Helper()
		id := generation.TaskID(started["task_id"].(string))
		for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			task, err := application.generation.Get(context.Background(), owner, id)
			if err != nil {
				t.Fatal(err)
			}
			if task.State.Terminal() {
				if task.State != generation.TaskSucceeded {
					t.Fatalf("%s ended as %s", task.Capability, task.State)
				}
				return task
			}
		}
		t.Fatalf("%s did not end", id)
		return generation.Task{}
	}
	process := func(key, operation string, source generation.Task, file string) map[string]any {
		t.Helper()
		arguments := map[string]any{"operation": operation, "source_task_id": string(source.ID), "asset": "Barrel", "idempotency_key": "split-1476-" + key}
		if file != "" {
			arguments["source_asset_id"] = file
		}
		return client.call("process_model", arguments)
	}
	model := finish(client.call("create_model", map[string]any{"prompt": "a barrel", "asset": "Barrel", "idempotency_key": "split-1476-model"}))
	started := process("split", "model-split", model, "")
	if note, found := started["source_note"]; !found || note != nil {
		t.Errorf("a model that was never split: %v", started)
	}
	split := finish(started)
	var files []string
	for _, asset := range split.Assets {
		if asset.Role == "model" {
			files = append(files, string(asset.ID))
		}
	}
	if len(files) < 2 {
		t.Fatalf("the fake model was split into %d parts", len(files))
	}
	for range 2 { // A retry with the same key says it too.
		converted := process("convert", "format-conversion", split, "")
		note, _ := converted["source_note"].(string)
		if !strings.Contains(note, "部件 #1，") || !strings.Contains(note, "#2 = "+files[1]) {
			t.Errorf("the whole: %q", note)
		}
		finish(converted) // One conversion of a source runs at a time.
	}
	if note := process("part", "format-conversion", split, files[1])["source_note"]; note != nil {
		t.Errorf("a named part: %v", note)
	}
}
