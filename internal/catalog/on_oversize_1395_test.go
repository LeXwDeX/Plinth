package catalog_test

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1395: only the Meshy 7.5 generations and Meshy Retexture skip an oversized
// format; their GLB may weigh 2 GiB and is never skipped.
func TestOversizeSkipIsDeclaredForMeshy75AndRetexture1395(t *testing.T) {
	product := meshy329Catalog(t)
	want := map[generation.OfferingID][]string{
		"meshy/meshy-7.5/text-to-3d":            {"3mf", "fbx", "obj", "stl", "usdz"},
		"meshy/meshy-7.5/image-to-3d":           {"3mf", "fbx", "obj", "stl", "usdz"},
		"meshy/meshy-7.5-multiview/image-to-3d": {"3mf", "fbx", "obj", "stl", "usdz"},
		"meshy/processing/retexture":            {"fbx", "obj", "usdz"},
	}
	for _, offering := range product.List("") {
		var skipped []string
		for _, output := range offering.Outputs {
			if output.OnOversize != "" {
				skipped = append(skipped, output.Variant)
			}
			if _, declares := want[offering.ID]; declares && output.Role == "model" {
				limit := int64(1 << 30)
				if output.Variant == "glb" {
					limit = 2 << 30
				}
				if output.MaxBytes != limit {
					t.Errorf("%s %s max_bytes = %d, want %d", offering.ID, output.Variant, output.MaxBytes, limit)
				}
			}
		}
		slices.Sort(skipped)
		if !slices.Equal(skipped, want[offering.ID]) {
			t.Errorf("%s skips %v, want %v", offering.ID, skipped, want[offering.ID])
		}
		delete(want, offering.ID)
	}
	if len(want) != 0 {
		t.Fatalf("not listed: %v", want)
	}
}

func TestOversizeSkipDeclarationIsChecked1395(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(glb, format map[string]any){
		"unknown policy":        func(_, format map[string]any) { format["on_oversize"] = "ignore" },
		"no limit":              func(_, format map[string]any) { delete(format, "max_bytes") },
		"slot already optional": func(_, format map[string]any) { format["delivery"], format["minimum"] = "background", 0 },
		"nothing left required": func(glb, _ map[string]any) { glb["on_oversize"] = "skip" },
	} {
		t.Run(name, func(t *testing.T) {
			var document map[string]any
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.UseNumber()
			if err := decoder.Decode(&document); err != nil {
				t.Fatal(err)
			}
			for _, item := range document["offerings"].([]any) {
				offering := item.(map[string]any)
				if offering["id"] == "meshy/meshy-7.5/text-to-3d" {
					outputs := offering["outputs"].([]any)
					change(outputs[0].(map[string]any), outputs[1].(map[string]any))
				}
			}
			edited, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := catalog.Load(bytes.NewReader(edited)); err == nil || !strings.Contains(err.Error(), "on_oversize") {
				t.Fatalf("load error = %v", err)
			}
		})
	}
}

// The new key is absent from an Offering that does not declare it, so a frozen
// one keeps its bytes and its hash.
func TestUndeclaredOversizeKeepsTheFrozenJSON1395(t *testing.T) {
	encoded, err := json.Marshal(schema.AssetRequirement{Role: "model", Variant: "3mf"})
	if err != nil || strings.Contains(string(encoded), "oversize") {
		t.Fatalf("encoded = %s, %v", encoded, err)
	}
}
