package generation

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// Only a declaration of no cost silences the warning: every other Offering of
// the default Catalog, metered or not, keeps it.
func TestOnlyDeclaredFreeOfferingsNameNoCharge1196(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	free := map[OfferingID]bool{}
	for _, offering := range product.List("") {
		if declaredFree(offering) {
			free[offering.ID] = true
		}
	}
	want := []OfferingID{
		"local/static-glb/to-gltf", "local/generated-glb/to-gltf", "local/static-gltf/to-glb",
		"local/model-parts/split", "local/model-parts/merge", "local/model/import", "local/existing-assets/recover",
		"matting/default/background-removal",
	}
	for _, id := range want {
		if !free[id] {
			t.Errorf("%s is not read as free", id)
		}
	}
	if len(free) != len(want) {
		t.Errorf("free Offerings = %v, want %v", free, want)
	}
}
