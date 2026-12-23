package catalog

import (
	"encoding/json"
	"strings"
	"testing"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// #1029: the four import shape limits are Product Schema values of the import
// Offering. The default Schema declares exactly the numbers the converters used
// to hard-code, so the verdicts on every file are unchanged.
func TestDefaultImportLimitsEqualTheFormerHardcodedValues(t *testing.T) {
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("local/model/import")
	if !ok {
		t.Fatal("no import Offering")
	}
	var options schemacontract.ModelConversionOptions
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	if options.MaxTextLineBytes != 64<<10 || options.MaxFaceVertices != 1<<14 || options.MaxPLYHeaderItems != 64 || options.MaxSkinSets != 8 || options.MaxFBXMemoryPages != 24576 {
		t.Fatalf("default import limits = %+v", options)
	}
	if err := options.ValidateImportLimits(); err != nil {
		t.Fatal(err)
	}
}

func TestImportLimitsAreValidatedAtLoad(t *testing.T) {
	t.Parallel()
	declare := func(t *testing.T, document map[string]any) map[string]any {
		return importOfferingDocument(t, document)["provider_options"].(map[string]any)
	}
	cases := []struct {
		name   string
		change func(t *testing.T, document map[string]any)
	}{
		{"a text line limit below the floor", func(t *testing.T, d map[string]any) { declare(t, d)["max_text_line_bytes"] = 100 }},
		{"a text line limit above the ceiling", func(t *testing.T, d map[string]any) { declare(t, d)["max_text_line_bytes"] = 1 << 30 }},
		// The ceiling is 1 MiB, not 16 MiB: a hostile line costs about twelve
		// times its length in field slices.
		{"a 16 MiB text line limit", func(t *testing.T, d map[string]any) { declare(t, d)["max_text_line_bytes"] = 16 << 20 }},
		{"a text line limit one byte over 1 MiB", func(t *testing.T, d map[string]any) { declare(t, d)["max_text_line_bytes"] = 1<<20 + 1 }},
		{"a polygon limit that refuses quads", func(t *testing.T, d map[string]any) { declare(t, d)["max_face_vertices"] = 3 }},
		{"a header item limit that refuses a PLY with normals, colors and UV", func(t *testing.T, d map[string]any) { declare(t, d)["max_ply_header_items"] = 15 }},
		{"no text line limit", func(t *testing.T, d map[string]any) { delete(declare(t, d), "max_text_line_bytes") }},
		{"a polygon limit below a triangle", func(t *testing.T, d map[string]any) { declare(t, d)["max_face_vertices"] = 2 }},
		{"a polygon limit above the ceiling", func(t *testing.T, d map[string]any) { declare(t, d)["max_face_vertices"] = 1 << 30 }},
		{"no polygon limit", func(t *testing.T, d map[string]any) { delete(declare(t, d), "max_face_vertices") }},
		{"a header item limit below the floor", func(t *testing.T, d map[string]any) { declare(t, d)["max_ply_header_items"] = 1 }},
		{"a header item limit above the ceiling", func(t *testing.T, d map[string]any) { declare(t, d)["max_ply_header_items"] = 100000 }},
		{"no header item limit", func(t *testing.T, d map[string]any) { delete(declare(t, d), "max_ply_header_items") }},
		{"no skin set limit", func(t *testing.T, d map[string]any) { declare(t, d)["max_skin_sets"] = 0 }},
		{"a skin set limit above the ceiling", func(t *testing.T, d map[string]any) { declare(t, d)["max_skin_sets"] = 1000 }},
		{"a limit that is not a number", func(t *testing.T, d map[string]any) { declare(t, d)["max_skin_sets"] = "8" }},
		{"no FBX memory ceiling", func(t *testing.T, d map[string]any) { delete(declare(t, d), "max_fbx_memory_pages") }},
		{"an FBX memory ceiling below the floor", func(t *testing.T, d map[string]any) { declare(t, d)["max_fbx_memory_pages"] = 2047 }},
		// The module itself can grow to 32768 pages only; a larger value would never apply.
		{"an FBX memory ceiling above the module's own maximum", func(t *testing.T, d map[string]any) { declare(t, d)["max_fbx_memory_pages"] = 32769 }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var broken *Catalog
			err := mutateDefaultCatalogLoad(t, func(document map[string]any) { test.change(t, document) }, &broken)
			if err == nil || !strings.Contains(err.Error(), "local model conversion") {
				t.Fatalf("load error = %v, want a local model conversion rejection", err)
			}
		})
	}
}

// A value inside the range is accepted, so the limits really are adjustable by
// editing the Schema; the other directions declare none.
func TestImportLimitsAreAdjustableAndImportOnly(t *testing.T) {
	t.Parallel()
	var loaded *Catalog
	if err := mutateDefaultCatalogLoad(t, func(document map[string]any) {
		options := importOfferingDocument(t, document)["provider_options"].(map[string]any)
		options["max_text_line_bytes"], options["max_face_vertices"] = 1<<20, 4096
		options["max_ply_header_items"], options["max_skin_sets"] = 128, 16
		options["max_fbx_memory_pages"] = 4096
	}, &loaded); err != nil {
		t.Fatalf("limits inside their range were refused: %v", err)
	}
	offering, _ := loaded.Get("local/model/import")
	var options schemacontract.ModelConversionOptions
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	if options.MaxTextLineBytes != 1<<20 || options.MaxFaceVertices != 4096 || options.MaxPLYHeaderItems != 128 || options.MaxSkinSets != 16 || options.MaxFBXMemoryPages != 4096 {
		t.Fatalf("the declared limits were not frozen into the Offering: %+v", options)
	}
	var broken *Catalog
	err := mutateDefaultCatalogLoad(t, func(document map[string]any) {
		for _, raw := range document["offerings"].([]any) {
			if offering := raw.(map[string]any); offering["id"] == "local/static-gltf/to-glb" {
				offering["provider_options"].(map[string]any)["max_skin_sets"] = 8
			}
		}
	}, &broken)
	if err == nil || !strings.Contains(err.Error(), "max_skin_sets") {
		t.Fatalf("an import limit on a container conversion loaded: %v", err)
	}
	err = mutateDefaultCatalogLoad(t, func(document map[string]any) {
		for _, raw := range document["offerings"].([]any) {
			if offering := raw.(map[string]any); offering["id"] == "local/static-gltf/to-glb" {
				offering["provider_options"].(map[string]any)["max_fbx_memory_pages"] = 4096
			}
		}
	}, &broken)
	if err == nil || !strings.Contains(err.Error(), "max_fbx_memory_pages") {
		t.Fatalf("the FBX memory ceiling on a container conversion loaded: %v", err)
	}
}

// The bounds of each range are accepted, written as numbers here so that
// moving a bound in schema.importLimitRanges fails this test.
func TestImportLimitRangeBoundsLoad(t *testing.T) {
	t.Parallel()
	for name, limits := range map[string][5]int{
		"floors":   {1 << 10, 4, 16, 1, 2048},
		"ceilings": {1 << 20, 1 << 20, 4096, 64, 32768},
	} {
		t.Run(name, func(t *testing.T) {
			var loaded *Catalog
			if err := mutateDefaultCatalogLoad(t, func(document map[string]any) {
				options := importOfferingDocument(t, document)["provider_options"].(map[string]any)
				options["max_text_line_bytes"], options["max_face_vertices"] = limits[0], limits[1]
				options["max_ply_header_items"], options["max_skin_sets"] = limits[2], limits[3]
				options["max_fbx_memory_pages"] = limits[4]
			}, &loaded); err != nil {
				t.Fatalf("limits %v were refused: %v", limits, err)
			}
		})
	}
}
