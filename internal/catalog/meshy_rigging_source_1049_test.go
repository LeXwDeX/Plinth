package catalog_test

import (
	"slices"
	"strings"
	"testing"
)

// #1049: the official Rigging page takes a GLB file only ("Only .glb is
// supported", read 2026-12-09), so the Offering's saved-model source is GLB,
// with the way on for other formats in both languages.
func TestMeshyRiggingSourceModelIsGLBOnly(t *testing.T) {
	product := shippedProduct(t)
	offering, found := product.Get("meshy/processing/rigging")
	if !found {
		t.Fatal("meshy/processing/rigging is not in the Catalog")
	}
	for _, parameter := range offering.Parameters {
		if parameter.Name != "source_asset" {
			continue
		}
		if !slices.Equal(parameter.MediaTypes, []string{"model/gltf-binary"}) || !slices.Equal(parameter.Extensions, []string{".glb"}) {
			t.Errorf("source_asset media types %v extensions %v, want GLB only", parameter.MediaTypes, parameter.Extensions)
		}
		if !strings.Contains(parameter.Description, "请先转成 GLB") || product.Application().Localization.Bundles["en"].OfferingTexts[parameter.Description] == "" {
			t.Errorf("source_asset description %q must tell what to do with other formats, in both languages", parameter.Description)
		}
		return
	}
	t.Fatal("meshy/processing/rigging has no source_asset")
}
