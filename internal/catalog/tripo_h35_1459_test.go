package catalog_test

// Tripo H3.5 (#1459), constructed from the official pages read 2026-12-29:
// https://developers.tripo3d.ai/en/docs/generation-text-to-model/standard
// https://developers.tripo3d.ai/en/docs/generation-image-to-model/standard
// https://developers.tripo3d.ai/en/docs/generation-multiview-to-model/standard
// https://developers.tripo3d.ai/en/pricing
// No real H3.5 task has been run.

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

var tripoH35Offerings = map[schema.OfferingID]struct {
	input    string
	endpoint string
	h31      schema.OfferingID
	image    bool
}{
	"tripo/tripo-h3.5/text-to-3d":            {`"prompt":"a lantern"`, "generation/text-to-model", "tripo/tripo-v3.1-full/text-to-3d", false},
	"tripo/tripo-h3.5/image-to-3d":           {`"reference_assets":["a"]`, "generation/image-to-model", "tripo/tripo-v3.1-full/image-to-3d", true},
	"tripo/tripo-h3.5-multiview/image-to-3d": {`"reference_assets":["a","b"]`, "generation/multiview-to-model", "tripo/tripo-v3.1-multiview/image-to-3d", true},
}

// H3.5 replaces H3.1 as the recommended Tripo model; H3.1 stays for quads and
// Smart Low-Poly, which H3.5 does not take.
func TestTripoH35IsOfferedBesideH311459(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for id, tc := range tripoH35Offerings {
		h35, ok := c.Get(id)
		if !ok {
			t.Fatalf("%s is missing", id)
		}
		h31, ok := c.Get(tc.h31)
		if !ok {
			t.Fatalf("%s is missing", tc.h31)
		}
		if !h35.Enabled || h35.Default || !h31.Enabled || h31.Recommended ||
			h35.Recommended != (id != "tripo/tripo-h3.5-multiview/image-to-3d") {
			t.Errorf("%s: enabled=%v default=%v recommended=%v, H3.1 enabled=%v", id, h35.Enabled, h35.Default, h35.Recommended, h31.Enabled)
		}
		for offering, want := range map[*schema.Offering]string{&h35: "v3.5-20261108", &h31: "v3.1-20260211"} {
			var options struct {
				Model    string `json:"model"`
				Endpoint string `json:"endpoint"`
			}
			if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
				t.Fatal(err)
			}
			if options.Model != want || options.Endpoint != tc.endpoint {
				t.Errorf("%s: wire identity %+v, want model %s at %s", offering.ID, options, want, tc.endpoint)
			}
		}
		names := map[string]bool{}
		for _, parameter := range h35.Parameters {
			names[parameter.Name] = true
		}
		if names["quad"] || names["smart_low_poly"] {
			t.Errorf("%s offers a parameter H3.5 refuses", id)
		}
		if names["upscale"] != tc.image {
			t.Errorf("%s: upscale offered = %v, want %v", id, names["upscale"], tc.image)
		}
	}
}

func TestTripoH35QuotesTheOfficialPrice1459(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for id, tc := range tripoH35Offerings {
		offering, _ := c.Get(id)
		for extra, want := range map[string]string{
			// Every quote includes the one required conversion (GLTF, 5 credits).
			`"texture":false,"geometry_quality":"standard"`:              "35",
			`"texture":false,"geometry_quality":"detailed"`:              "50",
			`"texture_quality":"standard","geometry_quality":"standard"`: "45",
			`"texture_quality":"detailed","geometry_quality":"standard"`: "55",
			`"texture_quality":"extreme","geometry_quality":"standard"`:  "65",
			`"texture_quality":"extreme","geometry_quality":"detailed"`:  "80",
			`"generate_parts":true`:                                      "80", // 30, detailed geometry 15, parts 30, conversion 5
		} {
			normalizedOffering, normalized, err := c.Normalize(offering.Capability, id, json.RawMessage(`{`+tc.input+`,"output_formats":["GLTF"],"authorize_extra_credits":true,`+extra+`}`))
			if err != nil {
				t.Fatalf("%s %s: %v", id, extra, err)
			}
			quote, err := normalizedOffering.EvaluateNativeQuote(normalized)
			if err != nil {
				t.Fatalf("%s %s: %v", id, extra, err)
			}
			if quote.TotalAmount != want {
				t.Errorf("%s %s: quote = %s, want %s", id, extra, quote.TotalAmount, want)
			}
		}
		quote, err := offering.DefaultNativeQuote(nil)
		if err != nil || quote == nil || quote.TotalAmount != "105" {
			t.Errorf("%s: default quote = %+v, %v; want 75 and six conversions of 5", id, quote, err)
		}
	}
}

func TestTripoH35RefusesWhatTheModelDoesNotTake1459(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for id, tc := range tripoH35Offerings {
		offering, _ := c.Get(id)
		for extra, accepted := range map[string]bool{
			`"geometry_quality":"detailed","face_limit":5000000`: true,
			`"geometry_quality":"detailed","face_limit":5001000`: false,
			`"geometry_quality":"standard","face_limit":2000000`: true,
			`"geometry_quality":"standard","face_limit":2001000`: false,
			`"quad":true`:           false,
			`"smart_low_poly":true`: false,
			`"upscale":true`:        tc.image,
		} {
			_, _, err := c.Normalize(offering.Capability, id, json.RawMessage(`{`+tc.input+`,"authorize_extra_credits":true,`+extra+`}`))
			if (err == nil) != accepted {
				t.Errorf("%s %s: error = %v, want accepted = %v", id, extra, err, accepted)
			}
		}
		if _, _, err := c.Normalize(offering.Capability, tc.h31, json.RawMessage(`{`+tc.input+`,"authorize_extra_credits":true,"upscale":true}`)); err == nil {
			t.Errorf("%s accepts upscale, which only H3.5 takes", tc.h31)
		}
	}
}

// The multiview card and the upload panel offer the first Offering, in server
// order, that reads view labels (defaultMultiview in agent-offerings.ts).
// tripo-h3.5-multiview sorts before tripo-p2-multiview by ID, so P2 keeps that
// place by its priority: adding H3.5 changes no default.
func TestTripoH35IsNotTheDefaultMultiviewModel1459(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, offering := range c.List(schema.ImageTo3D) {
		spec, declared := offering.MultiviewSpec(schema.MultiviewDefaults{MinimumViews: 2, RequiredView: "front"})
		if !declared || spec.Mode != schema.MultiviewLabelled {
			continue
		}
		if offering.ID != "tripo/tripo-p2-multiview/image-to-3d" {
			t.Errorf("the first labelled multiview Offering is %s, want Tripo P2 multiview as before #1459", offering.ID)
		}
		return
	}
	t.Fatal("no labelled multiview Offering")
}

// Every Tripo step that takes an H3.1 result takes the H3.5 one of the same
// kind (the official pages name no model version of the source), and the
// purposes that need no Smart Low-Poly recommend H3.5 instead of H3.1.
func TestTripoH35ReplacesH31ExceptForQuadsAndSmartLowPoly1459(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	steps := 0
	for _, id := range []schema.OfferingID{
		"tripo/processing/rig-check", "tripo/processing/texture", "tripo/processing/rigging", "tripo/processing/rigging-v3",
		"tripo/geometry/decimate-triangle", "tripo/geometry/decimate-quad", "tripo/geometry/segment",
	} {
		step, _ := c.Get(id)
		for _, parameter := range step.Parameters {
			if parameter.Name != "source_task" {
				continue
			}
			steps++
			for h35, tc := range tripoH35Offerings {
				if slices.Contains(parameter.TaskOfferings, tc.h31) != slices.Contains(parameter.TaskOfferings, h35) {
					t.Errorf("%s takes only one of %s and %s", id, tc.h31, h35)
				}
			}
		}
	}
	if steps != 7 {
		t.Fatalf("checked %d steps, want 7", steps)
	}
	for _, profile := range c.Application().Chat.Model3DUsage.Profiles {
		for _, ids := range profile.RecommendedOfferings {
			for _, id := range ids {
				if !strings.HasPrefix(string(id), "tripo/tripo-v3.1") {
					continue
				}
				if string(profile.ParameterOverrides[id]["smart_low_poly"]) != "true" {
					t.Errorf("purpose %s recommends %s without Smart Low-Poly", profile.ID, id)
				}
			}
		}
	}
}

// The multiview function prefers H3.5 whatever the purpose is, so each purpose
// that prepares the H3.1 result for real-time use prepares the H3.5 one too.
func TestTripoH35MultiviewFollowsTheRealTimePurposes1459(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"game_character", "game_prop", "web_ar"} {
		checked := false
		for _, profile := range c.Application().Chat.Model3DUsage.Profiles {
			if profile.ID != id {
				continue
			}
			checked = true
			h31, h35 := profile.ParameterOverrides["tripo/tripo-v3.1-multiview/image-to-3d"], profile.ParameterOverrides["tripo/tripo-h3.5-multiview/image-to-3d"]
			for name, value := range h31 {
				// H3.5 has no Smart Low-Poly; the purpose's budget caps its faces.
				if name != "smart_low_poly" && name != "face_limit" && string(h35[name]) != string(value) {
					t.Errorf("purpose %s: H3.5 multiview %s = %s, want %s", id, name, h35[name], value)
				}
			}
		}
		if !checked {
			t.Errorf("no purpose %s", id)
		}
	}
}
