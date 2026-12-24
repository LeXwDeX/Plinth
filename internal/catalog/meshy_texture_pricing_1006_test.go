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

// The one-call text-to-3D Offerings have no should_texture switch: they are
// always textured, and the fake prices the mesh plus the texture.
var meshy1006TextOfferings = []struct {
	id      schema.OfferingID
	aiModel string
}{
	{"meshy/meshy-7.5/text-to-3d", "meshy-7.5"},
	{"meshy/meshy-t2.5/text-to-3d", "meshy-t2.5"},
}

// #1006: every Meshy 3D generation Offering that has a should_texture switch
// prices a texture-resolution surcharge only while should_texture is true: the
// official Pricing page (https://docs.meshy.ai/en/api/pricing) prices a mesh
// only task at the mesh price whatever texture_resolution the request carries.
// The multi-image Offering's texture_8k used to depend on texture_resolution
// alone (its forced_when masked this on the normalized path only).
var meshy1006TextureOfferings = []struct {
	id       schema.OfferingID
	endpoint string // the fake's task type
	aiModel  string
}{
	{"meshy/meshy-7.5/image-to-3d", "image-to-3d", "meshy-7.5"},
	{"meshy/meshy-t2.5/image-to-3d", "image-to-3d", "meshy-t2.5"},
	{"meshy/meshy-7.5-multiview/image-to-3d", "multi-image-to-3d", "meshy-7.5"},
}

func meshy1006Offering(t *testing.T, id schema.OfferingID) schema.Offering {
	t.Helper()
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := taskCatalog.Get(id)
	if !ok || offering.NativePricing == nil {
		t.Fatalf("%s is not natively priced", id)
	}
	return offering
}

// meshy1006Options lists a parameter's declared option values, or a single ""
// when the Offering does not declare the parameter.
func meshy1006Options(offering schema.Offering, name string) []string {
	for _, parameter := range offering.Parameters {
		if parameter.Name == name {
			var values []string
			for _, option := range parameter.Options {
				values = append(values, option.Value)
			}
			return values
		}
	}
	return []string{""}
}

func meshy1006ComponentIDs(quote *schema.NativeQuote) string {
	var ids []string
	for _, component := range quote.Components {
		ids = append(ids, component.ID)
	}
	return strings.Join(ids, ",")
}

// A raw (not forced_when-normalized) request with texture off and an 8k
// texture_resolution carries no texture surcharge; the same request with
// texture on keeps the 8k one.
func TestMeshyTextureOffQuoteHasNoTextureSurcharge1006(t *testing.T) {
	for _, tc := range meshy1006TextureOfferings {
		offering := meshy1006Offering(t, tc.id)
		geometry := `"geometry_resolution":"standard",`
		off, err := offering.EvaluateNativeQuote(json.RawMessage(`{` + geometry + `"should_texture":false,"texture_resolution":"8k"}`))
		if err != nil {
			t.Fatalf("%s: %v", tc.id, err)
		}
		if strings.Contains(meshy1006ComponentIDs(off), "texture") || off.ExtraAmount != "0" {
			t.Fatalf("%s: texture off still quotes %s (extra %s)", tc.id, meshy1006ComponentIDs(off), off.ExtraAmount)
		}
		on, err := offering.EvaluateNativeQuote(json.RawMessage(`{` + geometry + `"should_texture":true,"texture_resolution":"8k"}`))
		if err != nil {
			t.Fatalf("%s: %v", tc.id, err)
		}
		if meshy1006ComponentIDs(on) != "texture,texture_8k" {
			t.Fatalf("%s: texture on 8k quotes %s", tc.id, meshy1006ComponentIDs(on))
		}
	}
}

// A declaration guard: on an Offering that declares should_texture, no
// component priced by texture_resolution may apply without should_texture true.
func TestMeshyTextureResolutionComponentsRequireTextureOn1006(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	var offerings []schema.Offering
	for _, capability := range []schema.Capability{schema.TextTo3D, schema.ImageTo3D} {
		offerings = append(offerings, taskCatalog.List(capability)...)
	}
	for _, offering := range offerings {
		if offering.ProviderID != "meshy" || offering.NativePricing == nil {
			continue
		}
		declares := false
		for _, parameter := range offering.Parameters {
			declares = declares || parameter.Name == "should_texture"
		}
		if !declares {
			continue
		}
		for _, component := range offering.NativePricing.Components {
			conditions := component.WhenAll
			if component.When != nil {
				conditions = []schema.ParameterCondition{*component.When}
			}
			byResolution, textureOn := false, false
			for _, condition := range conditions {
				byResolution = byResolution || condition.Parameter == "texture_resolution"
				textureOn = textureOn || (condition.Parameter == "should_texture" && condition.Operator == "equals" && string(condition.Value) == "true")
			}
			if byResolution {
				checked++
				if !textureOn {
					t.Errorf("%s: component %s is priced by texture_resolution without should_texture == true", offering.ID, component.ID)
				}
			}
		}
	}
	// Each of the three should_texture Offerings declares a texture_8k component.
	if checked < len(meshy1006TextureOfferings) {
		t.Fatalf("only %d texture-resolution components checked", checked)
	}
}

// The submitted quote (Normalize, forced_when, consent) equals the fake's
// consumed_credits for every should_texture, texture_resolution and
// geometry_resolution combination the Offering declares.
func TestMeshyNativeQuoteMatchesFakeConsumedCredits1006(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range meshy1006TextureOfferings {
		offering := meshy1006Offering(t, tc.id)
		options := func(name string) []string { return meshy1006Options(offering, name) }
		compared := 0
		for _, textured := range []bool{true, false} {
			for _, texture := range options("texture_resolution") {
				for _, geometry := range options("geometry_resolution") {
					input := map[string]any{"reference_assets": []string{"asset-1"}, "should_texture": textured}
					if offering.NativePricing.ConsentParameter != "" {
						input[offering.NativePricing.ConsentParameter] = true
					}
					if len(options("topology")) > 1 {
						input["topology"] = "triangle"
					}
					if texture != "" {
						input["texture_resolution"] = texture
					}
					if geometry != "" {
						input["geometry_resolution"] = geometry
					}
					raw, _ := json.Marshal(input)
					normalizedOffering, normalized, err := taskCatalog.Normalize(offering.Capability, offering.ID, raw)
					if err != nil {
						t.Fatalf("%s %s: %v", tc.id, raw, err)
					}
					quote, err := normalizedOffering.EvaluateNativeQuote(normalized)
					if err != nil {
						t.Fatalf("%s %s: %v", tc.id, raw, err)
					}
					// The fake prices what is submitted: the normalized values.
					var submitted map[string]any
					if err := json.Unmarshal(normalized, &submitted); err != nil {
						t.Fatalf("%s %s: %v", tc.id, raw, err)
					}
					request := map[string]any{"ai_model": tc.aiModel}
					for _, name := range []string{"should_texture", "texture_resolution", "geometry_resolution"} {
						if value, present := submitted[name]; present {
							request[name] = value
						}
					}
					want, ok := core.Credits(tc.endpoint, request)
					if !ok || quote.TotalAmount != fmt.Sprint(want) {
						t.Errorf("%s %s: quote %s (%s), fake consumed_credits %d", tc.id, raw, quote.TotalAmount, meshy1006ComponentIDs(quote), want)
					}
					compared++
				}
			}
		}
		if compared < 4 {
			t.Fatalf("%s: only %d combinations compared", tc.id, compared)
		}
	}
}

func TestMeshyTextQuoteMatchesFakeConsumedCredits1006(t *testing.T) {
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range meshy1006TextOfferings {
		offering := meshy1006Offering(t, tc.id)
		options := func(name string) []string { return meshy1006Options(offering, name) }
		compared := 0
		for _, texture := range options("texture_resolution") {
			for _, geometry := range options("geometry_resolution") {
				input := map[string]any{"prompt": "crate"}
				if offering.NativePricing.ConsentParameter != "" {
					input[offering.NativePricing.ConsentParameter] = true
				}
				request := map[string]any{"ai_model": tc.aiModel}
				for name, value := range map[string]string{"texture_resolution": texture, "geometry_resolution": geometry} {
					if value != "" {
						input[name], request[name] = value, value
					}
				}
				raw, _ := json.Marshal(input)
				normalizedOffering, normalized, err := taskCatalog.Normalize(offering.Capability, offering.ID, raw)
				if err != nil {
					t.Fatalf("%s %s: %v", tc.id, raw, err)
				}
				quote, err := normalizedOffering.EvaluateNativeQuote(normalized)
				if err != nil {
					t.Fatalf("%s %s: %v", tc.id, raw, err)
				}
				want, ok := core.Credits("text-to-3d", request)
				if !ok || quote.TotalAmount != fmt.Sprint(want) {
					t.Errorf("%s %s: quote %s (%s), fake consumed_credits %d", tc.id, raw, quote.TotalAmount, meshy1006ComponentIDs(quote), want)
				}
				compared++
			}
		}
		if compared < 1 {
			t.Fatalf("%s: nothing compared", tc.id)
		}
	}
}
