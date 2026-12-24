package chat

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1378: without a parameter the card shows the price it always showed, for
// every shipped service.
func TestAStepWithoutParametersKeepsItsDefaultPrice_1378(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, offering := range product.List("") {
		if !offering.Enabled {
			continue
		}
		native, credits, err := QuoteStepInput(offering, nil)
		if amount, want := StepAmount(native, credits), budget.EstimateOffering(offering); err != nil || amount == nil || *amount != want {
			t.Errorf("%s: %+v (%v), want %+v", offering.ID, amount, err, want)
		}
	}
}
