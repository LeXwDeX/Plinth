package processing

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1449: a step that costs zero credits has a price; the panel reads a missing
// one as unknown. A native price names no credits.
func TestPriceNamesZeroCredits(t *testing.T) {
	t.Parallel()
	for want, price := range map[string]*Price{
		`{"estimated_credits":0}`: {},
		`{"native_quote":{"version":1,"unit":"meshy.credit","unit_label":"Meshy credits","base_amount":"5","extra_amount":"0","total_amount":"5"}}`: {
			NativeQuote: &schema.NativeQuote{Version: 1, Unit: "meshy.credit", UnitLabel: "Meshy credits", BaseAmount: "5", ExtraAmount: "0", TotalAmount: "5"}},
	} {
		if got, err := json.Marshal(price); err != nil || string(got) != want {
			t.Fatalf("price = %s %v, want %s", got, err, want)
		}
	}
}
