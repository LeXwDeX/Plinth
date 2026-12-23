package budget_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1081: a whole list of steps is estimated per unit. Units are never added, a
// free step is not a zero amount, and what has no usable quote is counted.
func TestEstimateStepsKeepsUnitsApartAndCountsWhatHasNoQuote1081(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	legacy := schema.Offering{ID: "custom/legacy", CreditsMetered: true, EstimatedCredits: 7}
	unknown := schema.Offering{ID: "custom/unknown", CreditsMetered: true}
	lookup := func(id string) (schema.Offering, bool) {
		switch id {
		case string(legacy.ID):
			return legacy, true
		case string(unknown.ID):
			return unknown, true
		}
		return product.Get(schema.OfferingID(id))
	}
	got := budget.EstimateSteps([]string{
		"meshy/meshy-7.1/text-to-3d", "meshy/meshy-7.1/text-to-3d", "meshy/processing/convert",
		"tripo/geometry/segment", "local/generated-glb/to-gltf", "custom/legacy",
		// Unpriced: the relay's flat number, a metered Offering that quotes
		// nothing, a step without an Offering and one that is gone.
		"openai/gpt-image-2/text-to-image", "custom/unknown", "", "gone",
	}, lookup)
	text, _ := product.Get("meshy/meshy-7.1/text-to-3d")
	segment, _ := product.Get("tripo/geometry/segment")
	want := map[string]int64{
		"meshy.credit":    2*budget.EstimateOffering(text).Micros + 1_000_000,
		"tripo.credit":    budget.EstimateOffering(segment).Micros,
		budget.LegacyUnit: 7_000_000,
	}
	if got.Unpriced != 4 || len(got.Totals) != len(want) {
		t.Fatalf("estimate = %+v, want 3 units and 4 unpriced steps", got)
	}
	for _, total := range got.Totals {
		if int64(total.Micros) != want[total.Unit] {
			t.Fatalf("total %+v, want %d", total, want[total.Unit])
		}
	}
}
