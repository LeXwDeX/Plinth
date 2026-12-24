package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelimport"
)

// #949: the default Schema's model_import declaration and the import Offering
// are validated at load. Each case breaks one rule of the declaration and the
// load must name it; the unbroken Schema loads (checked first, so a case cannot
// pass by failing for another reason).

func importDeclaration(document map[string]any) map[string]any {
	return document["application"].(map[string]any)["runtime"].(map[string]any)["input_assets"].(map[string]any)["model_import"].(map[string]any)
}

func importOfferingDocument(t *testing.T, document map[string]any) map[string]any {
	t.Helper()
	for _, raw := range document["offerings"].([]any) {
		if offering := raw.(map[string]any); offering["id"] == "local/model/import" {
			return offering
		}
	}
	t.Fatal("default Schema has no local/model/import Offering")
	return nil
}

func importParameter(t *testing.T, document map[string]any) map[string]any {
	t.Helper()
	for _, raw := range importOfferingDocument(t, document)["parameters"].([]any) {
		if parameter := raw.(map[string]any); parameter["name"] == "import_source" {
			return parameter
		}
	}
	t.Fatal("import Offering has no import_source parameter")
	return nil
}

// The default Schema declares every format the Go registry can convert, with
// the registry's own extension and media type, and the Offering accepts each of
// them: a converter nobody declared would be dead code, and a declared format
// without a converter is refused at load (the cases below).
func TestDefaultSchemaDeclaresEveryRegisteredImportFormat(t *testing.T) {
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	profile := product.Application().Runtime.InputAssets.ModelImport
	offering, ok := product.Get("local/model/import")
	if !ok || profile == nil {
		t.Fatal("default Schema has no model import")
	}
	var extensions, mediaTypes []string
	for _, parameter := range offering.Parameters {
		if parameter.ImportSource != nil {
			extensions, mediaTypes = parameter.Extensions, parameter.MediaTypes
		}
	}
	if len(extensions) == 0 {
		t.Fatal("no import-source parameter")
	}
	for _, format := range modelimport.Formats() {
		declared := false
		for _, entry := range profile.Formats {
			declared = declared || (entry.ID == format.ID && entry.Extension == format.Extension && entry.MediaType == format.MediaType)
		}
		if !declared || !slices.Contains(extensions, format.Extension) || !slices.Contains(mediaTypes, format.MediaType) {
			t.Errorf("format %s is registered but not fully declared in the default Schema", format.ID)
		}
	}
	if len(profile.Formats) != len(modelimport.Formats()) {
		t.Errorf("the Schema declares %d formats, the registry converts %d", len(profile.Formats), len(modelimport.Formats()))
	}
}

func TestModelImportDeclarationIsValidatedAtLoad(t *testing.T) {
	t.Parallel()
	var loaded *Catalog
	if err := mutateDefaultCatalogLoad(t, func(map[string]any) {}, &loaded); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(t *testing.T, document map[string]any)
		want   string
	}{
		{"asset type is not the reserved identity", func(_ *testing.T, d map[string]any) { importDeclaration(d)["asset_type"] = "model" }, "asset_type"},
		{"asset type already belongs to a type rule", func(_ *testing.T, d map[string]any) { importDeclaration(d)["asset_type"] = "image" }, "asset_type"},
		{"no formats", func(_ *testing.T, d map[string]any) { importDeclaration(d)["formats"] = []any{} }, "formats"},
		{"a format nobody can convert", func(_ *testing.T, d map[string]any) {
			importDeclaration(d)["formats"] = []any{map[string]any{"id": "usdz", "extension": ".usdz", "media_type": "model/vnd.usdz+zip"}}
		}, "usdz"},
		{"a format with the wrong extension", func(_ *testing.T, d map[string]any) {
			importDeclaration(d)["formats"].([]any)[0].(map[string]any)["extension"] = ".gltf"
		}, "extension"},
		{"a non positive ceiling", func(_ *testing.T, d map[string]any) { importDeclaration(d)["max_bytes"] = 0 }, "max_bytes"},
		{"the purpose parameter is not an identifier", func(_ *testing.T, d map[string]any) { importDeclaration(d)["purpose_parameter"] = "Not A Name" }, "purpose"},
		{"the import parameter outgrows the declared ceiling", func(t *testing.T, d map[string]any) {
			importParameter(t, d)["max_bytes"] = 104857601
		}, "max_bytes"},
		{"the import parameter is optional", func(t *testing.T, d map[string]any) { importParameter(t, d)["required"] = false }, "import_source"},
		{"the import parameter takes an undeclared extension", func(t *testing.T, d map[string]any) {
			importParameter(t, d)["extensions"] = []any{".glb", ".usdz"}
		}, ".usdz"},
		{"the import parameter takes an undeclared media type", func(t *testing.T, d map[string]any) {
			importParameter(t, d)["media_types"] = []any{"model/gltf-binary", "image/png"}
		}, "image/png"},
		{"the import parameter is named like a source", func(t *testing.T, d map[string]any) {
			importParameter(t, d)["name"] = "source_asset"
		}, "source_asset"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var broken *Catalog
			err := mutateDefaultCatalogLoad(t, func(document map[string]any) { test.change(t, document) }, &broken)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("load error = %v, want it to mention %q", err, test.want)
			}
		})
	}
}

// The import Offering is a local, free, closed-contract step: an import
// parameter outside a model-import Offering and a model-import Offering without
// one are both refused.
func TestImportSourceParameterBelongsToTheImportOfferingOnly(t *testing.T) {
	t.Parallel()
	var broken *Catalog
	err := mutateDefaultCatalogLoad(t, func(document map[string]any) {
		importOfferingDocument(t, document)["capability"] = "format-conversion"
	}, &broken)
	if err == nil {
		t.Fatal("an import-source parameter on a non model-import Offering loaded")
	}
	err = mutateDefaultCatalogLoad(t, func(document map[string]any) {
		offering := importOfferingDocument(t, document)
		offering["parameters"] = slices.DeleteFunc(offering["parameters"].([]any), func(raw any) bool { return raw.(map[string]any)["name"] == "import_source" })
	}, &broken)
	if err == nil {
		t.Fatal("a model-import Offering without an import-source parameter loaded")
	}
}

// model-import is a declared capability, in neither approval list, and the
// Offering is not a format conversion (#949).
func TestDefaultSchemaDeclaresTheImportOfferingOutsideConversionsAndApprovalLists(t *testing.T) {
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	declared := false
	for _, capability := range application.Capabilities {
		declared = declared || capability.ID == "model-import"
	}
	if !declared {
		t.Fatal("model-import is not an application capability")
	}
	for _, capability := range application.Chat.ApprovalPolicy.ManualApprovalCapabilities {
		if capability == "model-import" {
			t.Fatal("model-import is a manual approval capability")
		}
	}
	for _, conversion := range application.ModelDelivery.Conversions {
		if conversion.OfferingID == "local/model/import" {
			t.Fatal("the import Offering is declared as a format conversion")
		}
	}
	offering, ok := product.Get("local/model/import")
	if !ok || !offering.Enabled || offering.Capability != "model-import" {
		t.Fatalf("import Offering = %+v", offering)
	}
	if application.Runtime.InputAssets.ModelImport == nil || application.Runtime.InputAssets.UploadMaxBytes >= application.Runtime.InputAssets.ModelImport.MaxBytes {
		t.Fatal("the import ceiling must be its own, above the picture upload ceiling")
	}
}
