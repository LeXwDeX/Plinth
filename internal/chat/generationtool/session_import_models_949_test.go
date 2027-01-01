package generationtool_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/modeldelivery"
)

// #949: a SUCCEEDED model-import Task is a model of the session. It is not a
// format conversion (the Offering is outside model_delivery.conversions), so
// list_session_models and the self-check queue keep it, and it carries the same
// next steps as a generated model.
const importOfferingID949 = generation.OfferingID("local/model/import")

func importTask949(id string) generation.Task {
	return generation.Task{
		ID: generation.TaskID(id), OwnerID: "owner-a", SessionID: "session-a",
		Capability: generation.ModelImport, State: generation.TaskSucceeded,
		Offering:  generation.Offering{ID: importOfferingID949, ProviderID: "local-model", ProviderName: "Local", ModelName: "Import"},
		Input:     json.RawMessage(`{"import_source":"upload-1","format":"glb"}`),
		CreatedAt: time.Now().UTC().Add(-time.Minute).Truncate(time.Second),
		Assets: []generation.Asset{
			{ID: generation.AssetID(id + "-glb"), TaskID: generation.TaskID(id), Role: "model", Variant: "glb",
				StorageKey: "key/imported", MediaType: "model/gltf-binary", Size: 2048},
		},
	}
}

func TestAnImportedModelIsAListedModelNotAConversion(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", func(h *processingHarness) []generation.Task {
		return []generation.Task{importTask949("imported-1")}
	})
	rule := modeldelivery.NewSchemaConversionRule(h.app.ModelDelivery)
	if rule.IsConversion(importOfferingID949, json.RawMessage(`{"import_source":"upload-1","format":"glb"}`)) {
		t.Fatal("the import Offering must stay outside model_delivery.conversions")
	}
	h.executor.SetConversionRule(rule.IsConversion)
	raw, err := h.executor.ListSessionModels(context.Background(), "owner-a", "session-a")
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Models []struct {
			TaskID      string `json:"task_id"`
			Capability  string `json:"capability"`
			Formats     []string
			ModelAssets []struct {
				Variant string `json:"variant"`
			} `json:"model_assets"`
			NextSteps []struct {
				Step string `json:"step"`
			} `json:"next_steps"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Models) != 1 || listed.Models[0].TaskID != "imported-1" || listed.Models[0].Capability != "model-import" || len(listed.Models[0].ModelAssets) != 1 {
		t.Fatalf("models = %s", raw)
	}
	if len(listed.Models[0].NextSteps) == 0 {
		t.Fatalf("an imported model offers no next step: %s", raw)
	}
	tasks, err := h.executor.SessionModelTasks(context.Background(), "owner-a", "session-a")
	if err != nil || len(tasks) != 1 || tasks[0].TaskID != "imported-1" {
		t.Fatalf("self-check tasks = %+v %v", tasks, err)
	}
}
