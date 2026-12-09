package catalog_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #626 (2026-12-09 batch, after the Meshy v2 migration #835): the last two
// Tripo Offerings that still billed through a legacy credit estimate are priced
// in tripo.credit. Both prices come from real settlements of 2026-11-24 (#577,
// evidence-577-real-round: convert to STL of an uploaded GLB 5.0, image to splat
// 30.0 from the first poll on); the pricing page of https://developers.tripo3d.ai/en/pricing
// (read 2026-12-09) lists Format Convert (Basic) at $0.05 and no Splat price, while
// the Image-to-Splat endpoint page (read 2026-12-09) states a fixed 30 credits per
// generation.

const finalBatch626Revision = "2026-12-09.626.1"

var finalFlat626 = map[generation.OfferingID]string{
	"tripo/format-conversion/uploaded-glb-to-stl": "5",
	"tripo/image-to-splat":                        "30",
}

func TestTripoUploadedStlAndSplatAreNativeFlatPrices626(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for id, base := range finalFlat626 {
		o, ok := c.Get(id)
		if !ok || !o.Enabled {
			t.Fatalf("%s missing or disabled", id)
		}
		p := o.NativePricing
		if p == nil || p.Version != 1 || p.Unit != "tripo.credit" || p.UnitLabel != "Tripo credits" || p.BaseAmount != base ||
			len(p.Components) != 0 || p.Selection != nil || p.ConsentParameter != "" || p.MaxAuthorizedExtraAmount != "" {
			t.Fatalf("%s native price = %+v, want flat tripo.credit %s", id, p, base)
		}
		if o.EstimatedCredits != 0 || o.EstimatedCreditsUnitParameter != "" || o.Cost != nil || o.CostPolicy != nil || !o.CreditsMetered {
			t.Fatalf("%s still carries a legacy price: estimated=%d cost=%+v policy=%+v metered=%v", id, o.EstimatedCredits, o.Cost, o.CostPolicy, o.CreditsMetered)
		}
		if o.Revision != finalBatch626Revision {
			t.Fatalf("%s revision = %s, want %s", id, o.Revision, finalBatch626Revision)
		}
		quote, err := o.DefaultNativeQuote(nil)
		if err != nil || quote == nil || quote.Unit != "tripo.credit" || quote.BaseAmount != base || quote.ExtraAmount != "0" ||
			quote.TotalAmount != base || len(quote.Components) != 0 {
			t.Fatalf("%s default quote = %+v %v", id, quote, err)
		}
		upper, err := o.UpperNativeQuote()
		if err != nil || upper == nil || upper.TotalAmount != base {
			t.Fatalf("%s upper quote = %+v %v", id, upper, err)
		}
		requireLegacyDiscovery626(t, c, o)
	}
}

// A flat price needs no consent: the submission is accepted without
// authorize_extra_credits, so the approval card shows the one price and the user
// continues in one step (#700).
func TestTripoUploadedStlAndSplatNeedNoExtraCreditConsent626(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for id, input := range map[generation.OfferingID]string{
		"tripo/format-conversion/uploaded-glb-to-stl": `{"source_asset":"owned-upload"}`,
		"tripo/image-to-splat":                        `{"image":"owned-image"}`,
	} {
		o, _ := c.Get(id)
		if _, _, err := c.Normalize(o.Capability, o.ID, json.RawMessage(input)); err != nil {
			t.Fatalf("%s %s needs no consent: %v", id, input, err)
		}
	}
}

// Every enabled Meshy or Tripo Offering that bills is priced in its supplier's
// unit; the one exception is Meshy Convert, the paid automatic completion route of
// model delivery, whose per-run and per-task bound is counted in legacy credits
// (TestMeshyConvertStaysTheLegacyBoundedAutoRoute).
func TestEveryEnabledMeshyAndTripoOfferingIsNativelyPriced626(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	legacyKept := map[generation.OfferingID]bool{"meshy/processing/convert": true}
	seen := 0
	for _, o := range c.List("") {
		if !o.Enabled || (o.ProviderID != "meshy" && o.ProviderID != "tripo") {
			continue
		}
		seen++
		unit := o.ProviderID + ".credit"
		if legacyKept[o.ID] {
			if o.NativePricing != nil || o.EstimatedCredits <= 0 {
				t.Fatalf("%s must keep its legacy estimate: native=%+v estimated=%d", o.ID, o.NativePricing, o.EstimatedCredits)
			}
			continue
		}
		if o.NativePricing == nil || o.NativePricing.Unit != unit {
			t.Fatalf("%s is enabled but not priced in %s: %+v", o.ID, unit, o.NativePricing)
		}
		if o.EstimatedCredits != 0 || o.Cost != nil || o.CostPolicy != nil || o.EstimatedCreditsUnitParameter != "" {
			t.Fatalf("%s mixes a legacy price with its native one", o.ID)
		}
		if !strings.HasPrefix(string(o.ID), o.ProviderID+"/") {
			t.Fatalf("unexpected Offering id %s", o.ID)
		}
	}
	if seen < 30 {
		t.Fatalf("only %d enabled Meshy/Tripo Offerings inspected", seen)
	}
}
