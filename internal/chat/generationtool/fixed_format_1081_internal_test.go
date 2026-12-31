package generationtool

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1081: whether a converter fixes its target format does not depend on how it
// is priced. The legacy declaration names the parameter in cost; a natively
// priced converter has none, and its fixed target must still refuse another
// format instead of silently replacing it.
func TestFixedFormatConflictReadsANativelyPricedConverter1081(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	native, ok := product.Get("tripo/format-conversion/uploaded-glb-to-stl")
	if !ok || native.NativePricing == nil || native.Cost != nil {
		t.Fatalf("fixture is no natively priced converter: %+v", native)
	}
	legacy, _ := product.Get("local/generated-glb/to-gltf")
	open, _ := product.Get("tripo/tripo-v3.1/format-conversion")
	retexture, _ := product.Get("meshy/processing/retexture")
	for _, tc := range []struct {
		name      string
		offering  generation.Offering
		parameter string
		format    bool
		requested any
		fixed     string
		conflict  bool
	}{
		{"native, another format", native, "format", true, "fbx", "stl", true},
		{"native, its own format without case", native, "format", true, "STL", "stl", false},
		{"native, a fixed parameter that is not the format argument", native, "format", false, "fbx", "", false},
		{"native, a fixed switch of a tool without formats", retexture, "enable_pbr", false, true, "", false},
		{"native, not fixed", open, "format", true, "fbx", "", false},
		{"legacy, another format", legacy, "format", true, "fbx", "gltf", true},
		{"legacy, its own format", legacy, "format", true, "gltf", "gltf", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if fixed, conflict := fixedFormatConflict(tc.offering, tc.parameter, tc.format, tc.requested); fixed != tc.fixed || conflict != tc.conflict {
				t.Fatalf("fixedFormatConflict = %q %v, want %q %v", fixed, conflict, tc.fixed, tc.conflict)
			}
		})
	}
}
