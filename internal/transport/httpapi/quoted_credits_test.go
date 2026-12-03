package httpapi_test

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #324: the five export formats of Tripo segmentation are fixed, so the price the client is
// given is the one the step always costs (base + every fixed export), not the base alone.
// The low and the high end are equal, so no client can draw a "40–90" range from it.
// Both are priced in Tripo credits since #626 (2026-12-02 batch): the default and
// the upper native quote are that single total, and no legacy estimate is given.
func TestOfferingProjectionQuotesTheFixedExportsOfTripoSegmentation(t *testing.T) {
	t.Parallel()
	_, handler, _, _ := newHTTPHarnessWithCatalogOverride(t, []string{"admin"}, nil, nil, nil, nil, nil)
	var listed struct {
		Offerings []struct {
			ID        string              `json:"id"`
			Estimated int                 `json:"estimated_credits"`
			Maximum   int                 `json:"maximum_estimated_credits"`
			PriceMode string              `json:"price_mode"`
			Default   *schema.NativeQuote `json:"default_native_quote"`
			Upper     *schema.NativeQuote `json:"upper_native_quote"`
		} `json:"offerings"`
	}
	if err := json.Unmarshal(fetchSurface(t, handler, "/api/v1/offerings?capability=mesh-segmentation"), &listed); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"tripo/geometry/segment": "90", "tripo/geometry/smartsegment-model": "105"}
	seen := 0
	for _, offering := range listed.Offerings {
		credits, ok := want[offering.ID]
		if !ok {
			continue
		}
		seen++
		if offering.PriceMode != "native" || offering.Estimated != 0 || offering.Maximum != 0 ||
			offering.Default == nil || offering.Upper == nil || offering.Default.Unit != "tripo.credit" ||
			offering.Default.TotalAmount != credits || offering.Upper.TotalAmount != credits {
			t.Errorf("%s price=%s estimated=%d maximum=%d default=%+v upper=%+v; want a single native %s",
				offering.ID, offering.PriceMode, offering.Estimated, offering.Maximum, offering.Default, offering.Upper, credits)
		}
	}
	if seen != len(want) {
		t.Fatalf("listed %d of %d Tripo segmentation offerings: %+v", seen, len(want), listed.Offerings)
	}
}
