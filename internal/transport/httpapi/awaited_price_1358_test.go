package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1358: what a retry or reroll that waits says about its price, and the price a
// continue of a plan sends back.
func TestAwaitedPriceWire1358(t *testing.T) {
	quote := &schema.NativeQuote{Version: 1, Unit: "meshy.credit", UnitLabel: "Meshy credits", BaseAmount: "40", ExtraAmount: "0", TotalAmount: "40"}
	for want, got := range map[string]map[string]any{
		`{"estimated_credits":9,"price_changed":true}`: awaitedPriceWire(map[string]any{}, generation.StepPrice{Credits: 9}, true),
		`{"native_quote":{"version":1,"unit":"meshy.credit","unit_label":"Meshy credits","base_amount":"40","extra_amount":"0","total_amount":"40"}}`: awaitedPriceWire(map[string]any{}, generation.StepPrice{Quote: quote}, false),
		`{}`: awaitedPriceWire(map[string]any{}, generation.StepPrice{}, false),
	} {
		if encoded, err := json.Marshal(got); err != nil || string(encoded) != want {
			t.Errorf("wire = %s, %v; want %s", encoded, err, want)
		}
	}
	// The step's own JSON, as a plan read shows it, is what the client returns.
	shown, err := json.Marshal(processing.Step{NativeQuote: quote})
	if err != nil {
		t.Fatal(err)
	}
	var price processing.Price
	if err := json.Unmarshal(shown, &price); err != nil || !schema.SameNativeQuote(price.NativeQuote, quote) || price.EstimatedCredits != 0 {
		t.Fatalf("price = %+v, %v", price, err)
	}
}
