package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #839: the Schema declares which steps the model's own provider runs, the
// texts of the explanation card, and how long Tripo and Hyper3D keep the job.
func TestDefaultSchemaDeclaresSourceProviderFirst(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := product.Application()
	english := app.Localization.Bundles["en"].Fields
	for _, name := range []string{"process_model", "plan_model_processing"} {
		tool := processingTool(t, &app, name)
		processing := tool.Processing
		if len(processing.SourceProviderFirst) != 2 || processing.SourceProviderFirst[0] != "rigging" || processing.SourceProviderFirst[1] != "animation" {
			t.Errorf("%s source_provider_first = %v", name, processing.SourceProviderFirst)
		}
		path := "chat.tools[name=" + name + "].processing.choice.source_provider_question"
		if !strings.Contains(processing.Choice.SourceProviderContent, "{step}") || processing.Choice.SourceProviderQuestion == "" || english[path] == "" {
			t.Errorf("%s explanation card texts are incomplete (en %q)", name, english[path])
		}
	}
	// A step with one provider only (the Tripo rig check) or another tool's step needs no declaration.
	if processingTool(t, &app, "retexture_model").Processing.SourceProviderFirst != nil {
		t.Error("retexture_model must keep choosing among its services")
	}
}

func TestTripoAndHyper3DSourceTasksDeclareTheSevenDayRetention(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, capability := range product.Application().Capabilities {
		for _, offering := range product.List(capability.ID) {
			if offering.ProviderID != "tripo" && offering.ProviderID != "hyper3d" {
				continue
			}
			for _, parameter := range offering.Parameters {
				if parameter.Type != "task" || parameter.TaskSourceKind == "assets" {
					continue
				}
				checked++
				if parameter.UpstreamJobMaxAgeSeconds != 604800 {
					t.Errorf("%s %s declares upstream_job_max_age_seconds %d, want 604800", offering.ID, parameter.Name, parameter.UpstreamJobMaxAgeSeconds)
				}
			}
		}
	}
	if checked < 10 {
		t.Fatalf("checked only %d source task parameters", checked)
	}
}

func TestSourceProviderFirstIsValidated(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(tool map[string]any){
		"a step the tool does not have": func(tool map[string]any) {
			tool["processing"].(map[string]any)["source_provider_first"] = []any{"rigging", "retexture"}
		},
		"a step twice": func(tool map[string]any) {
			tool["processing"].(map[string]any)["source_provider_first"] = []any{"rigging", "rigging"}
		},
		"no card text": func(tool map[string]any) {
			delete(tool["processing"].(map[string]any)["choice"].(map[string]any), "source_provider_question")
		},
		"a placeholder in the card text": func(tool map[string]any) {
			tool["processing"].(map[string]any)["choice"].(map[string]any)["source_provider_question"] = "来源 {provider}"
		},
		"an agent text without the step": func(tool map[string]any) {
			tool["processing"].(map[string]any)["choice"].(map[string]any)["source_provider_content"] = "Nothing was submitted."
		},
		"no choice": func(tool map[string]any) { delete(tool["processing"].(map[string]any), "choice") },
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadMutatedCatalog(t, func(document map[string]any) {
				tools := document["application"].(map[string]any)["chat"].(map[string]any)["tools"].([]any)
				for _, raw := range tools {
					if tool := raw.(map[string]any); tool["name"] == "process_model" {
						change(tool)
					}
				}
			})
			if err == nil || !strings.Contains(err.Error(), "source_provider_first") {
				t.Fatalf("error = %v, want one about source_provider_first", err)
			}
		})
	}
}
