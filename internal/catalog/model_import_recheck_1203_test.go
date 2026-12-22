package catalog

import (
	"encoding/json"
	"strings"
	"testing"
)

// #1203: how often the page reads a known-unavailable model import again is
// declared by the Schema (runtime.input_assets.model_import
// .availability_recheck_milliseconds; it was a constant in the page) and
// reaches the page through the public projection.
func TestModelImportRecheckIsDeclaredValidatedAndProjected(t *testing.T) {
	t.Parallel()
	load := func(change func(declaration map[string]any)) (*Catalog, error) {
		var loaded *Catalog
		err := mutateDefaultCatalogLoad(t, func(document map[string]any) {
			change(importDeclaration(document))
		}, &loaded)
		return loaded, err
	}
	projected := func(product *Catalog) any {
		public, err := json.Marshal(product.Application().Public())
		if err != nil {
			t.Fatal(err)
		}
		var document struct {
			Runtime struct {
				InputAssets struct {
					ModelImport map[string]any `json:"model_import"`
				} `json:"input_assets"`
			} `json:"runtime"`
		}
		if err := json.Unmarshal(public, &document); err != nil {
			t.Fatal(err)
		}
		return document.Runtime.InputAssets.ModelImport["availability_recheck_milliseconds"]
	}

	product, err := load(func(map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	if got := projected(product); got != float64(30_000) {
		t.Fatalf("default public interval = %v, want 30000", got)
	}

	for _, value := range []int{5_000, 60_000, 3_600_000} {
		product, err := load(func(declaration map[string]any) { declaration["availability_recheck_milliseconds"] = value })
		if err != nil {
			t.Fatalf("%d refused: %v", value, err)
		}
		if got := projected(product); got != float64(value) {
			t.Fatalf("public interval = %v, want %d", got, value)
		}
	}
	for name, change := range map[string]func(map[string]any){
		"missing":      func(f map[string]any) { delete(f, "availability_recheck_milliseconds") },
		"negative":     func(f map[string]any) { f["availability_recheck_milliseconds"] = -1 },
		"zero":         func(f map[string]any) { f["availability_recheck_milliseconds"] = 0 },
		"too small":    func(f map[string]any) { f["availability_recheck_milliseconds"] = 4_999 },
		"over an hour": func(f map[string]any) { f["availability_recheck_milliseconds"] = 3_600_001 },
	} {
		if _, err := load(change); err == nil || !strings.Contains(err.Error(), "availability_recheck_milliseconds") {
			t.Fatalf("%s: load error = %v, want it to name availability_recheck_milliseconds", name, err)
		}
	}
}
