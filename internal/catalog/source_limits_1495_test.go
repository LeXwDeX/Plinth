package catalog_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1495: the documented Tripo source ceilings are declared, and only where documented.
func TestTripoStepsDeclareTheirDocumentedSourceLimits1495(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(product.Application())
	if err != nil {
		t.Fatal(err)
	}
	for id, triangles := range map[schema.OfferingID]int64{
		"tripo/processing/texture": 0, "tripo/processing/rig-check": 0, "tripo/geometry/segment": 0, "tripo/geometry/decimate-triangle": 0,
		"tripo/geometry/decimate-quad": 0, "tripo/processing/rigging": 100_000, "tripo/processing/rigging-v3": 100_000,
	} {
		offering, _ := product.Get(id)
		limit := offering.SourceModelLimit
		if limit == nil || limit.MaxBytes != 150_000_000 || limit.MaxTriangles != triangles || (limit.TriangleAlternative != "") != (triangles > 0) || (limit.QuadParameter == "quad") != (triangles > 0) {
			t.Errorf("%s limit = %+v", id, limit)
		}
	}
	for _, id := range []schema.OfferingID{"tripo/geometry/complete", "tripo/processing/animation"} {
		if offering, ok := product.Get(id); !ok || offering.SourceModelLimit != nil {
			t.Errorf("%s declares a limit its page does not name: %+v", id, offering.SourceModelLimit)
		}
	}
	// The number the way on names is the other service's own declaration.
	meshy, _ := product.Get("meshy/processing/rigging")
	tripo, _ := product.Get("tripo/processing/rigging-v3")
	alternative := tripo.SourceModelLimit.TriangleAlternative
	if want := fmt.Sprintf("%d 万", meshy.SourceModelLimit.MaxTriangles/10_000); !strings.Contains(alternative, want) {
		t.Errorf("%q lacks Meshy's %s", alternative, want)
	}
	if want := fmt.Sprintf("%d 万", tripo.SourceModelLimit.MaxTriangles/10_000); !strings.Contains(alternative, want) {
		t.Errorf("%q lacks its own %s", alternative, want)
	}
	if english := texts.Text("en", alternative); !strings.Contains(english, "380,000") || !strings.Contains(english, "100,000") {
		t.Errorf("english = %q", english)
	}
}

// Where the face count is chosen, the person is told what a very large model cannot do.
func TestHighFaceLimitsSayWhatTripoCannotProcess1495(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(product.Application())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []schema.OfferingID{"tripo/tripo-h3.5/text-to-3d", "tripo/tripo-h3.5/image-to-3d", "tripo/tripo-h3.5-multiview/image-to-3d"} {
		offering, _ := product.Get(id)
		for _, parameter := range offering.Parameters {
			if parameter.Name != "face_limit" {
				continue
			}
			if !strings.Contains(parameter.Description, "约 400 万面以上时，模型文件可能超过 150 MB，不能再用 Tripo") ||
				!strings.Contains(texts.Text("en", parameter.Description), "may exceed 150 MB") {
				t.Errorf("%s: %q", id, parameter.Description)
			}
			if parameter.Maximum == nil || *parameter.Maximum != 5_000_000 {
				t.Errorf("%s: the reminder became a limit", id)
			}
		}
	}
}

// A Catalog written before #1495 declares neither the fields nor the texts and loads as it did.
func TestACatalogWithoutTheSourceSizeLimitStillLoads1495(t *testing.T) {
	t.Parallel()
	product, err := loadMutatedCatalog(t, func(document map[string]any) {
		application := document["application"].(map[string]any)
		messages := application["runtime"].(map[string]any)["generation_messages"].(map[string]any)
		delete(messages, "input_source_model_too_large")
		delete(messages, "input_source_face_limit_alternative")
		for _, raw := range application["localization"].(map[string]any)["bundles"].(map[string]any) {
			translated := raw.(map[string]any)["fields"].(map[string]any)
			delete(translated, "runtime.generation_messages.input_source_model_too_large")
			delete(translated, "runtime.generation_messages.input_source_face_limit_alternative")
		}
		for _, raw := range document["offerings"].([]any) {
			offering := raw.(map[string]any)
			if limit, ok := offering["source_model_limit"].(map[string]any); ok && limit["max_bytes"] != nil {
				delete(offering, "source_model_limit")
			}
		}
		catalogtest.DropUnusedOfferingTexts(document)
	})
	if err != nil {
		t.Fatal(err)
	}
	if offering, _ := product.Get("tripo/processing/rigging-v3"); offering.SourceModelLimit != nil {
		t.Fatalf("limit = %+v", offering.SourceModelLimit)
	}
	meshy, _ := product.Get("meshy/processing/rigging")
	refusal := meshy.ExecutionMessages.InputRefusal(schema.InputRefusalFaceLimit, schema.InputRefusalValues{Faces: 400_000, FaceLimit: 380_000, Alternative: "x"})
	if !strings.Contains(refusal.Detail, "400000") || strings.Contains(refusal.Detail, "{") {
		t.Fatalf("old text = %q", refusal.Detail)
	}
	if size := meshy.ExecutionMessages.InputRefusal(schema.InputRefusalModelTooLarge, schema.InputRefusalValues{Size: "200 MB", Limit: "150 MB"}); !strings.Contains(size.Detail, "200 MB") {
		t.Fatalf("old size text = %q", size.Detail)
	}
}

func TestCatalogRejectsInvalidSourceSizeLimits1495(t *testing.T) {
	t.Parallel()
	limit := func(document map[string]any, id string) map[string]any {
		return catalogOffering(t, document, id)["source_model_limit"].(map[string]any)
	}
	for name, change := range map[string]func(map[string]any){
		"negative size": func(d map[string]any) { limit(d, "tripo/processing/texture")["max_bytes"] = json.Number("-1") },
		"nothing declared": func(d map[string]any) {
			catalogOffering(t, d, "tripo/processing/texture")["source_model_limit"] = map[string]any{}
		},
		"basis without triangles": func(d map[string]any) { limit(d, "tripo/processing/texture")["count_basis"] = "triangles" },
		"alternative without triangles": func(d map[string]any) {
			limit(d, "tripo/processing/texture")["triangle_alternative"] = "换一个服务。"
		},
		"quad parameter without triangles": func(d map[string]any) { limit(d, "tripo/processing/texture")["quad_parameter"] = "quad" },
		"alternative with a placeholder": func(d map[string]any) {
			limit(d, "tripo/processing/rigging")["triangle_alternative"] = "最多 {limit}。"
		},
		"alternative without its text": func(d map[string]any) {
			delete(d["application"].(map[string]any)["runtime"].(map[string]any)["generation_messages"].(map[string]any), "input_source_face_limit_alternative")
		},
		"size text without its limit": func(d map[string]any) {
			d["application"].(map[string]any)["runtime"].(map[string]any)["generation_messages"].(map[string]any)["input_source_model_too_large"] = "太大：{size}"
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadMutatedCatalog(t, change); err == nil {
				t.Fatal("invalid declaration accepted")
			}
		})
	}
}
