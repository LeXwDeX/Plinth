package processing

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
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

// #1449: a provider that bills in credits but declares no price is not free;
// what the platform does itself, unbilled, keeps its zero.
func TestQuoteLeavesAnUndeclaredPriceUnknown(t *testing.T) {
	t.Parallel()
	offering := func(id generation.OfferingID, metered bool, credits int) generation.Offering {
		return generation.Offering{ID: id, Revision: "r1", Enabled: true, Domain: generation.DomainProcessing, CreditsMetered: metered, EstimatedCredits: credits}
	}
	service := &Service{catalog: memoryCatalog{
		"undeclared": offering("undeclared", true, 0), "local": offering("local", false, 0), "priced": offering("priced", true, 5)}}
	got, err := json.Marshal(service.Quote([]StepRequest{
		{OfferingID: "undeclared", ExpectedOfferingRevision: "r1"}, {OfferingID: "local", ExpectedOfferingRevision: "r1"}, {OfferingID: "priced", ExpectedOfferingRevision: "r1"}}))
	if want := `[null,{"estimated_credits":0},{"estimated_credits":5}]`; err != nil || string(got) != want {
		t.Fatalf("quotes = %s %v, want %s", got, err, want)
	}
}
