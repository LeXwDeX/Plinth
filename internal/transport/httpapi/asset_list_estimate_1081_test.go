package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1081: the list the person confirms states what all its steps cost per unit,
// from the current Catalog, and how many steps have no usable quote. A service
// that is gone (#1471: Nano Banana Pro) or disabled quotes nothing, whatever price it still declares.
func TestAssetListReadStatesTheEstimatePerUnit1081(t *testing.T) {
	t.Parallel()
	harness := newAssetListHTTPHarness(t)
	next := 0
	offerings := []string{"meshy/meshy-7.5/text-to-3d", "tripo/tripo-v3.1-full/text-to-3d", "meshy/nano-banana-pro/text-to-image", "tripo/tripo-v3.1/text-to-3d"}
	harness.seed = assetListSeedServiceWith(t, harness.repository, func() time.Time { return time.Now().UTC() },
		func(string) string { next++; return offerings[(next-1)%len(offerings)] })
	list := harness.propose(t, "owner-a", harness.projectID, harness.sessionID, "Pack", []assetlist.ItemInput{
		{Kind: "character", Name: "Hero"}, {Kind: "character", Name: "Rival"}, {Kind: "character", Name: "Guard"}, {Kind: "character", Name: "Scout"},
	})
	read := grantTestRequest(t, harness.handler, harness.cookie, http.MethodGet,
		assetListRoute(assetListItemRoute, harness.projectID, list.ID), "", "")
	if read.Code != http.StatusOK {
		t.Fatalf("read = %d %s", read.Code, read.Body.String())
	}
	var wire struct {
		PriceTotals []schema.NativeAmount `json:"price_totals"`
		Unpriced    int                   `json:"unpriced_step_count"`
	}
	if err := json.Unmarshal(read.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	if disabled, found := product.Get("tripo/tripo-v3.1/text-to-3d"); !found || disabled.Enabled {
		t.Fatalf("fixture is no disabled Offering: found=%v %+v", found, disabled.Enabled)
	}
	want := map[string]string{}
	for _, id := range offerings[:2] {
		offering, _ := product.Get(schema.OfferingID(id))
		amount := budget.EstimateOffering(offering)
		want[amount.Unit] = amount.Decimal()
	}
	if len(want) != 2 || len(wire.PriceTotals) != 2 || wire.Unpriced != 2 {
		t.Fatalf("estimate = %+v, want two units and two unpriced steps", wire)
	}
	for _, total := range wire.PriceTotals {
		if want[total.Unit] == "" || total.Amount != want[total.Unit] {
			t.Fatalf("total = %+v, want %v", total, want)
		}
	}
}
