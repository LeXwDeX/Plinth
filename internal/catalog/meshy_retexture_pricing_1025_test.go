package catalog_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/schema"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

const meshyRetexture1025 schema.OfferingID = "meshy/processing/retexture"

// #1025: the official Pricing page (https://docs.meshy.ai/en/api/pricing, read
// 2026-12-09) prices Retexture at 10 credits for a 2K or 4K texture and 15 for
// 8K. Plinth's default texture resolution is 8K, so the Offering is natively
// priced: base 10, an 8K surcharge of 5, and the extra part needs the person's
// consent like every other Meshy price with a surcharge.
func TestMeshyRetextureQuotesTheOfficialTexturePrice1025(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := taskCatalog.Get(meshyRetexture1025)
	if !ok || offering.NativePricing == nil {
		t.Fatalf("%s is not natively priced", meshyRetexture1025)
	}
	pricing := offering.NativePricing
	if offering.EstimatedCredits != 0 || pricing.Unit != "meshy.credit" || pricing.BaseAmount != "10" ||
		pricing.ConsentParameter != "authorize_extra_credits" || pricing.MaxAuthorizedExtraAmount != "5" || len(pricing.Components) != 1 {
		t.Fatalf("pricing = %+v (legacy estimate %d)", pricing, offering.EstimatedCredits)
	}
	// The consent flag is a hidden, server-set boolean, like the other Meshy ones.
	consent := false
	for _, parameter := range offering.Parameters {
		if parameter.Name == pricing.ConsentParameter {
			consent = parameter.Type == "boolean" && parameter.Presentation != nil && parameter.Presentation.Surface == "hidden"
		}
	}
	if !consent {
		t.Fatalf("%s declares no hidden boolean %s", meshyRetexture1025, pricing.ConsentParameter)
	}

	for _, tc := range []struct {
		resolution, total, extra, components string
	}{
		{"2k", "10", "0", ""},
		{"4k", "10", "0", ""},
		{"8k", "15", "5", "texture_8k"},
		{"", "15", "5", "texture_8k"}, // the Schema default is 8k
	} {
		input := map[string]any{"source_task": "task-1", "prompt": "wood", pricing.ConsentParameter: true}
		if tc.resolution != "" {
			input["texture_resolution"] = tc.resolution
		}
		raw, _ := json.Marshal(input)
		normalizedOffering, normalized, err := taskCatalog.Normalize(offering.Capability, offering.ID, raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		quote, err := normalizedOffering.EvaluateNativeQuote(normalized)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if quote.Unit != "meshy.credit" || quote.BaseAmount != "10" || quote.TotalAmount != tc.total || quote.ExtraAmount != tc.extra ||
			meshy1006ComponentIDs(quote) != tc.components {
			t.Errorf("resolution %q: quote = %+v (%s), want total %s extra %s", tc.resolution, quote, meshy1006ComponentIDs(quote), tc.total, tc.extra)
		}
	}
}

// Only the 8K surcharge needs consent: a 2K or 4K retexture is the base price
// and is accepted without it; an 8K one is refused before anything is sent.
func TestMeshyRetextureAsksConsentOnlyForTheEightKSurcharge1025(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for resolution, wantRefused := range map[string]bool{"2k": false, "4k": false, "8k": true, "": true} {
		input := map[string]any{"source_task": "task-1", "prompt": "wood"}
		if resolution != "" {
			input["texture_resolution"] = resolution
		}
		raw, _ := json.Marshal(input)
		_, _, err := taskCatalog.Normalize("retexture", meshyRetexture1025, raw)
		if (err != nil) != wantRefused {
			t.Errorf("resolution %q without consent: err = %v, refused want %v", resolution, err, wantRefused)
		}
	}
}

// The submitted quote equals the fake's consumed_credits for every texture
// resolution the Offering declares, so the price the person approved is the one
// the (fake) upstream charges.
func TestMeshyRetextureQuoteMatchesFakeConsumedCredits1025(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering := meshy1006Offering(t, meshyRetexture1025)
	options := meshy1006Options(offering, "texture_resolution")
	if len(options) != 3 {
		t.Fatalf("texture_resolution options = %v", options)
	}
	for _, resolution := range append(options, "") {
		input := map[string]any{"source_task": "task-1", "prompt": "wood", offering.NativePricing.ConsentParameter: true}
		if resolution != "" {
			input["texture_resolution"] = resolution
		}
		raw, _ := json.Marshal(input)
		normalizedOffering, normalized, err := taskCatalog.Normalize(offering.Capability, offering.ID, raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		quote, err := normalizedOffering.EvaluateNativeQuote(normalized)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		// The fake prices what is submitted: the normalized values.
		var submitted map[string]any
		if err := json.Unmarshal(normalized, &submitted); err != nil {
			t.Fatal(err)
		}
		request := map[string]any{"texture_resolution": submitted["texture_resolution"]}
		want, ok := core.Credits("retexture", request)
		if !ok || quote.TotalAmount != fmt.Sprint(want) {
			t.Errorf("%s: quote %s (%s), fake consumed_credits %d", raw, quote.TotalAmount, meshy1006ComponentIDs(quote), want)
		}
	}
}

// The 8K surcharge is the only component and depends on texture_resolution
// alone: Retexture has no should_texture-style switch to gate it (#1006 rule).
func TestMeshyRetextureDeclaresNoSwitchToGateTheSurcharge1025(t *testing.T) {
	offering := meshy1006Offering(t, meshyRetexture1025)
	for _, parameter := range offering.Parameters {
		if parameter.Name == "should_texture" {
			t.Fatal("retexture declares should_texture: its 8K component must then require it (#1006)")
		}
	}
	component := offering.NativePricing.Components[0]
	if component.ID != "texture_8k" || component.Amount != "5" || component.When == nil ||
		component.When.Parameter != "texture_resolution" || component.When.Operator != "equals" || !strings.Contains(string(component.When.Value), "8k") {
		t.Fatalf("component = %+v", component)
	}
}
