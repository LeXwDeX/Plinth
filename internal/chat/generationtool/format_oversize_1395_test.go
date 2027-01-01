package generationtool_test

import (
	"context"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1395: a format the task did not save for its size is not converted by the
// Agent either: the run would be charged and give a file of the same size.
func oversizeTask1395(id, provider, code string, variants ...string) generation.Task {
	task := modelTask(id, "owner-a", "session-a", provider, generation.TextTo3D, variants...)
	task.Notices = []generation.TaskNotice{{Code: code, LimitBytes: 150000000, Formats: []string{"3mf", "usdz"}}}
	return task
}

func TestConvertModelFormatRefusesASkippedFormat1395(t *testing.T) {
	t.Parallel()
	// #1467: the same holds when the model was too large to export from.
	for _, code := range []string{"formats_oversize", "formats_source_oversize"} {
		t.Run(code, func(t *testing.T) { convertRefusesASkippedFormat1395(t, code) })
	}
}

func convertRefusesASkippedFormat1395(t *testing.T, code string) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	h, _ := convertHarness(t, product)
	h.gateway.tasks["tripo-1"] = oversizeTask1395("tripo-1", "tripo", code, "glb")
	result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"3mf"}`)
	if !result.NoSubmission || h.gateway.submitCount != 0 || len(h.gateway.frozen) != 0 {
		t.Fatalf("submits=%d frozen=%+v result=%+v", h.gateway.submitCount, h.gateway.frozen, result)
	}
	if !strings.Contains(result.Error, "3mf") || !strings.Contains(result.Error, "too large") || strings.Contains(result.Error, "{") {
		t.Fatalf("refusal = %q", result.Error)
	}
	// A card names no service for it, and still does for a format that was saved.
	command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a",
		Options: chat.TurnOptions{Selection: []chat.Attachment{{Kind: chat.AttachmentKindModel, TaskID: "tripo-1"}}}}
	for label, offered := range map[string]bool{"导出 USDZ": false, "导出 FBX": true} {
		services := h.executor.ChoiceStepServices(context.Background(), command, "convert_model_format", "format-conversion", label, "")
		if (len(services.Candidates) > 0) != offered {
			t.Fatalf("%s: services = %+v", label, services)
		}
	}
}

func TestProcessingPlanDoesNotConvertASkippedFormat1395(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		steps   string
		refused bool
	}{
		"named format":    {`{"capability":"format-conversion","offering_id":"meshy/processing/convert","parameters":{"target_formats":["3mf"]}}`, true},
		"default formats": {`{"capability":"format-conversion","offering_id":"meshy/processing/convert","parameters":{}}`, true},
		"saved format":    {`{"capability":"format-conversion","offering_id":"meshy/processing/convert","parameters":{"target_formats":["fbx"]}}`, false},
		"after a remesh": {`{"capability":"remesh","offering_id":"meshy/processing/remesh","parameters":{"target_polycount":20000}},` +
			`{"capability":"format-conversion","offering_id":"meshy/processing/convert","parameters":{"target_formats":["3mf"]}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newAgentPlanHarness(t, "auto", false)
			h.processingHarness.gateway.tasks["model-1"] = oversizeTask1395("model-1", h.meshy, "formats_source_oversize", "glb", "fbx")
			result, err := h.executor.Execute(context.Background(), h.command(`{"source_task_id":"model-1","steps":[`+test.steps+`]}`), nil)
			if err != nil {
				t.Fatal(err)
			}
			if refused := result.Error != "" && result.NoSubmission; refused != test.refused {
				t.Fatalf("result = %+v", result)
			}
			if test.refused && !strings.Contains(result.Error, "too large") {
				t.Fatalf("refusal = %q", result.Error)
			}
		})
	}
}

// The Agent reads why a paid GLB was not saved, not the class text that offers a
// free fetch with the same end.
func TestOversizeFailureText1395(t *testing.T) {
	t.Parallel()
	message := func(key string) string { return "text of " + key }
	failure := &generation.Failure{Class: generation.FailureIntegrity, Reason: generation.FailureReasonModelTooLarge}
	if text := generationtool.OversizeFailureText(failure, message); !strings.Contains(text, "model_too_large") {
		t.Fatalf("text = %q", text)
	}
	if text := generationtool.OversizeFailureText(&generation.Failure{Class: generation.FailureIntegrity}, message); text != "" {
		t.Fatalf("another failure = %q", text)
	}
}
