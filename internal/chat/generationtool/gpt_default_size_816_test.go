package generationtool

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #816: the enabled GPT Image Offerings default their output size to the
// highest 1:1 size the Schema's own image_size bounds allow, which is also what
// a canvas turn picks for a square canvas (#653): one source for both, so the
// default cannot drift from the bounds. A retired "auto" maps to the same size.
func TestGPTImageDefaultSizeIsTheHighestSquareSchemaSize816(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []generation.OfferingID{
		"openai/gpt-image-2/text-to-image",
		"openai/gpt-image-2/image-to-image",
	} {
		offering, ok := product.Get(id)
		if !ok || !offering.Enabled {
			t.Fatalf("%s is not an enabled Offering", id)
		}
		var size *generation.Parameter
		for index := range offering.Parameters {
			if offering.Parameters[index].Name == "size" {
				size = &offering.Parameters[index]
			}
		}
		if size == nil || size.ImageSize == nil {
			t.Fatalf("%s has no bounded size parameter", id)
		}
		highest, ok := largestOfRatio(*size.ImageSize, 1)
		if !ok {
			t.Fatalf("%s: no 1:1 size within the bounds", id)
		}
		// The default is also a preset, so the panel lists it and no stored
		// value of it reads as stale (src/lib/workspace/generation-params.ts).
		offered := false
		for _, option := range size.Options {
			offered = offered || option.Value == highest.Value
		}
		if !offered {
			t.Fatalf("%s: the highest 1:1 size %s is not among the size options", id, highest.Value)
		}
		var declared, legacy string
		if err := json.Unmarshal(size.Default, &declared); err != nil || declared != highest.Value {
			t.Fatalf("%s: default size = %s, want the highest 1:1 size %s", id, size.Default, highest.Value)
		}
		if err := json.Unmarshal(size.LegacyValues["auto"], &legacy); err != nil || legacy != highest.Value {
			t.Fatalf("%s: legacy auto = %s, want %s", id, size.LegacyValues["auto"], highest.Value)
		}
	}
}
