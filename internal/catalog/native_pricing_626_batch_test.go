package catalog_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #626 (2026-12-02 batch): the Meshy fixed-price steps and the Tripo geometry
// steps are priced in their supplier's own credits instead of a legacy credit
// estimate. Sources, read 2026-12-02: https://docs.meshy.ai/en/api/pricing and
// https://developers.tripo3d.ai/en/pricing (dollar prices, 1 credit = $0.01 as
// the repository has always counted them).

const nativeBatch626Revision = "2026-12-02.626.1"

// migrated944Revision is the revision of the five processing Offerings moved to
// the v2 task routes (#944): their price stays the 626 flat one, only the wire
// changed.
const migrated944Revision = "2026-12-09.944.1"

// migrated946Revision is the revision of the Multi-Color Print Offering moved to
// the v2 task routes (#946): its price stays the 626 flat one, only the wire
// changed. (Analyze Printability and Repair Printability moved with it.)
const migrated946Revision = "2026-12-09.946.1"

// migrated1017Revision is the revision of the Remesh, Convert and Retexture
// Offerings after #1017 narrowed their saved-model source to GLB and glTF (and
// gave Remesh its source rules).
const migrated1017Revision = "2026-12-09.1017.1"

// migrated945Revision is the revision of the Rigging, Animation and Text to
// Motion Offerings after they moved to the v2 task routes (#945); the Rigging
// Offering's earlier revision came with its GLB-only source (#1049). Their prices
// stay the 626 flat ones.
const migrated945Revision = "2026-12-09.945.1"

// riggingGLBRevision is the revision of the Rigging Offering: its source model is
// GLB only (#1049) and it creates on the v2 route (#945).
const riggingGLBRevision = migrated945Revision

// migrated947Revision is the revision of the Meshy picture Offerings moved
// to the v2 task routes (#947): their price stays the 626 flat one, only the
// wire changed.
const migrated947Revision = "2026-12-09.947.1"

// posed1194Revision is the revision of the two text-to-image ones since a pose
// locks and omits their aspect ratio (#1194); the price is unchanged.
const posed1194Revision = "2026-12-22.1194.1"

// revisionOf626 is the revision a 626 Offering carries now.
func revisionOf626(id generation.OfferingID) string {
	switch id {
	case "meshy/processing/remesh":
		// The source rules and the GLB/glTF source narrowing moved it again (#1017).
		return migrated1017Revision
	case "meshy/processing/rigging", "meshy/processing/animation", "meshy/prime/text-to-motion":
		return migrated945Revision
	case "meshy/processing/uv-unwrap", "meshy/processing/resize":
		return migrated944Revision
	case "meshy/nano-banana-pro/text-to-image", "meshy/nano-banana-2/text-to-image":
		return posed1194Revision
	case "meshy/nano-banana-pro/image-to-image", "meshy/nano-banana-2/image-to-image":
		return migrated947Revision
	case "meshy/processing/multi-color-print":
		return migrated946Revision
	}
	return nativeBatch626Revision
}

// Meshy: one flat price per run, no extras, so no consent. Meshy Convert (1)
// stays on its legacy estimate: it is the paid automatic completion route of
// model delivery, whose per-run and per-task bound is counted in legacy credits
// and cannot bound a native quote (see TestMeshyConvertStaysTheLegacyBoundedAutoRoute).
var meshyFixed626 = map[generation.OfferingID]string{
	"meshy/nano-banana-pro/text-to-image":  "9",
	"meshy/nano-banana-2/text-to-image":    "6",
	"meshy/nano-banana-pro/image-to-image": "9",
	"meshy/nano-banana-2/image-to-image":   "6",
	"meshy/processing/remesh":              "5",
	"meshy/processing/rigging":             "5",
	"meshy/processing/animation":           "3",
	"meshy/processing/uv-unwrap":           "5",
	"meshy/processing/resize":              "1",
	"meshy/processing/multi-color-print":   "10",
	"meshy/prime/text-to-motion":           "10",
}

// Tripo geometry: the operation's base price plus one advanced export (10) for
// each frozen output format; the authorization limit is the one the legacy cost
// policy carried.
var tripoGeometry626 = []struct {
	id      generation.OfferingID
	source  string
	base    int
	formats int
	limit   int
}{
	{"tripo/geometry/decimate-triangle", `"source_task":"owned"`, 35, 6, 60},
	{"tripo/geometry/segment", `"source_task":"owned"`, 40, 5, 50},
	{"tripo/geometry/complete", `"source_task":"owned"`, 50, 5, 50},
	{"tripo/geometry/quick-cap", `"source_task":"owned"`, 30, 5, 50},
	{"tripo/geometry/smartsegment-image", `"image":"owned"`, 85, 5, 50},
	{"tripo/geometry/smartsegment-model", `"source_asset":"owned"`, 55, 5, 50},
}

func TestMeshy626FixedPricesAreNative(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for id, base := range meshyFixed626 {
		o, ok := c.Get(id)
		if !ok || !o.Enabled {
			t.Fatalf("%s missing or disabled", id)
		}
		p := o.NativePricing
		if p == nil || p.Version != 1 || p.Unit != "meshy.credit" || p.UnitLabel != "Meshy credits" || p.BaseAmount != base ||
			len(p.Components) != 0 || p.Selection != nil || p.ConsentParameter != "" || p.MaxAuthorizedExtraAmount != "" {
			t.Fatalf("%s native price = %+v, want flat meshy.credit %s", id, p, base)
		}
		if o.EstimatedCredits != 0 || o.EstimatedCreditsUnitParameter != "" || o.Cost != nil || o.CostPolicy != nil || !o.CreditsMetered {
			t.Fatalf("%s still carries a legacy price: estimated=%d cost=%+v policy=%+v metered=%v", id, o.EstimatedCredits, o.Cost, o.CostPolicy, o.CreditsMetered)
		}
		if o.Revision != revisionOf626(id) {
			t.Fatalf("%s revision = %s, want %s", id, o.Revision, revisionOf626(id))
		}
		quote, err := o.DefaultNativeQuote(nil)
		if err != nil || quote == nil || quote.Unit != "meshy.credit" || quote.BaseAmount != base || quote.ExtraAmount != "0" ||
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

// The automatic completion's paid route is priced and bounded in the supplier's
// own unit (#1081): Convert costs 1 meshy.credit (official Pricing, #626), and the
// per-run and per-task ceilings keep the 30 the legacy ones had, so pricing it
// natively neither turns the route off nor loosens its bound.
func TestMeshyConvertIsANativelyBoundedAutoRoute1081(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	o, ok := c.Get("meshy/processing/convert")
	if !ok || o.NativePricing == nil || o.NativePricing.Unit != "meshy.credit" || o.NativePricing.BaseAmount != "1" ||
		o.EstimatedCredits != 0 || !o.CreditsMetered || o.Revision != "2026-12-23.1081.1" {
		t.Fatalf("convert price = native %+v legacy %d revision %s", o.NativePricing, o.EstimatedCredits, o.Revision)
	}
	requireLegacyDiscovery626(t, c, o)
	delivery := c.Application().ModelDelivery
	if limit, declared := delivery.AutoCompletion.NativeLimit("meshy.credit"); !declared || limit != 30_000_000 {
		t.Fatalf("per-task ceiling = %d %v, want 30 meshy.credit", limit, declared)
	}
	if delivery.AutoCompletion.MaxCreditsPerTask != 30 || delivery.AutoCompletion.MaxPaidRunsPerTask != 1 {
		t.Fatalf("auto completion ceilings = %+v", delivery.AutoCompletion)
	}
	for _, conversion := range delivery.Conversions {
		if conversion.OfferingID == "meshy/processing/convert" {
			if limit, declared := conversion.NativeRunLimit("meshy.credit"); conversion.Auto != catalog.ConversionAutoPaid ||
				conversion.MaxCredits != 0 || !declared || limit != 30_000_000 {
				t.Fatalf("convert route = %+v", conversion)
			}
			return
		}
	}
	t.Fatal("meshy convert is no model delivery route")
}

func TestTripoGeometry626PricesEachExportNatively(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range tripoGeometry626 {
		t.Run(string(tc.id), func(t *testing.T) {
			o, ok := c.Get(tc.id)
			if !ok || !o.Enabled {
				t.Fatalf("%s missing or disabled", tc.id)
			}
			p := o.NativePricing
			if p == nil || p.Version != 1 || p.Unit != "tripo.credit" || p.UnitLabel != "Tripo credits" || p.BaseAmount != strconv.Itoa(tc.base) ||
				len(p.Components) != 0 || p.Selection == nil || p.ConsentParameter != "authorize_extra_credits" ||
				p.MaxAuthorizedExtraAmount != strconv.Itoa(tc.limit) {
				t.Fatalf("native price = %+v", p)
			}
			s := p.Selection
			if s.ID != "format_conversions" || s.Amount != "10" || s.Parameter != "output_formats" || s.MaxItems != tc.formats || s.Upgrade != nil {
				t.Fatalf("selection = %+v", s)
			}
			if o.EstimatedCredits != 0 || o.EstimatedCreditsUnitParameter != "" || o.Cost != nil || o.CostPolicy != nil || !o.CreditsMetered {
				t.Fatalf("legacy price left: estimated=%d cost=%+v policy=%+v metered=%v", o.EstimatedCredits, o.Cost, o.CostPolicy, o.CreditsMetered)
			}
			if o.Revision != nativeBatch626Revision {
				t.Fatalf("revision = %s, want %s", o.Revision, nativeBatch626Revision)
			}
			var options []string
			for _, parameter := range o.Parameters {
				if parameter.Name == "output_formats" {
					for _, option := range parameter.Options {
						options = append(options, option.Value)
					}
				}
			}
			if len(options) != tc.formats {
				t.Fatalf("output_formats options = %v", options)
			}
			// The Offering fixes all formats (min_items == max_items), so a shorter list
			// is refused rather than priced lower.
			if n := tc.formats - 1; n > 0 {
				encoded, _ := json.Marshal(map[string]any{"output_formats": options[:n]})
				if quote, err := o.EvaluateNativeQuote(encoded); err == nil {
					t.Fatalf("priced %d of %d fixed formats: %+v", n, tc.formats, quote)
				}
			}
			// N chosen exports cost base + 10N, never above the authorized limit: the
			// selection prices each chosen format, checked on a copy whose list may be
			// shorter.
			open := o
			open.Parameters = append([]generation.Parameter(nil), o.Parameters...)
			for i := range open.Parameters {
				if open.Parameters[i].Name == "output_formats" {
					open.Parameters[i].MinItems = 1
				}
			}
			for n := 1; n <= tc.formats; n++ {
				encoded, _ := json.Marshal(map[string]any{"output_formats": options[:n]})
				quote, err := open.EvaluateNativeQuote(encoded)
				if err != nil || quote.Unit != "tripo.credit" || quote.BaseAmount != strconv.Itoa(tc.base) ||
					quote.ExtraAmount != strconv.Itoa(10*n) || quote.TotalAmount != strconv.Itoa(tc.base+10*n) {
					t.Fatalf("%d formats: quote = %+v %v", n, quote, err)
				}
				if 10*n > tc.limit {
					t.Fatalf("%d formats exceed the limit %d", n, tc.limit)
				}
			}
			full := tc.base + 10*tc.formats
			upper, err := o.UpperNativeQuote()
			if err != nil || upper.TotalAmount != strconv.Itoa(full) {
				t.Fatalf("upper quote = %+v %v", upper, err)
			}
			// The exports are fixed, so a step always freezes all of them and needs the consent.
			for _, bad := range []string{`{` + tc.source + `}`, `{` + tc.source + `,"authorize_extra_credits":false}`} {
				if _, _, err := c.Normalize(o.Capability, o.ID, json.RawMessage(bad)); err == nil {
					t.Fatalf("accepted the exports without consent: %s", bad)
				}
			}
			frozen, normalized, err := c.Normalize(o.Capability, o.ID, json.RawMessage(`{`+tc.source+`,"authorize_extra_credits":true}`))
			if err != nil {
				t.Fatal(err)
			}
			quote, err := frozen.EvaluateNativeQuote(normalized)
			if err != nil || quote.TotalAmount != strconv.Itoa(full) || quote.ExtraAmount != strconv.Itoa(10*tc.formats) {
				t.Fatalf("frozen quote = %+v %v (input %s)", quote, err, normalized)
			}
			authorized, err := catalog.AuthorizeExtraCredits(frozen, normalized)
			if err != nil || authorized.NativeQuote == nil || authorized.NativeQuote.TotalAmount != quote.TotalAmount || authorized.EstimatedExtra != 0 {
				t.Fatalf("authorized = %+v %v", authorized, err)
			}
			requireLegacyDiscovery626(t, c, o)
		})
	}
}

// A natively priced Offering stays in the compatible discovery only when its
// model is marked native there.
func requireLegacyDiscovery626(t *testing.T, c *catalog.Catalog, o generation.Offering) {
	t.Helper()
	for _, legacy := range c.Application().ProviderDiscovery.LegacyModels {
		if legacy.ModelID == o.ModelID {
			if !legacy.NativePricing {
				t.Fatalf("%s: legacy model %s is not marked native", o.ID, o.ModelID)
			}
			return
		}
	}
	t.Fatalf("%s: legacy model %s is not listed", o.ID, strings.TrimSpace(o.ModelID))
}
