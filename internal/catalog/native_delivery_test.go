package catalog

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func TestNativeDeliveryFreezesAllFormatsAndCostsBeforeConsent(t *testing.T) {
	t.Parallel()
	c := enabledNativeTripoCatalog(t)
	for _, tc := range []struct {
		name         string
		formats      []string
		extra, total int
	}{
		// The rig also exports its GLB, the model slot (#305): one more advanced
		// conversion of 10 credits.
		{"rigging", []string{"GLTF", "FBX"}, 20, 45},
		{"texture", []string{"FBX", "OBJ", "STL", "USDZ", "3MF"}, 50, 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := schema.OfferingID("tripo/processing/" + tc.name)
			o, _ := c.Get(id)
			input := map[string]any{"source_task": "source", "prompt": "silver"}
			if tc.name == "rigging" {
				delete(input, "prompt")
			}
			for _, consent := range []any{nil, false} {
				if consent == nil {
					delete(input, "authorize_extra_credits")
				} else {
					input["authorize_extra_credits"] = consent
				}
				encoded, _ := json.Marshal(input)
				if _, _, err := c.Normalize(o.Capability, id, encoded); err == nil {
					t.Fatal("accepted complete paid delivery without consent")
				}
			}
			input["authorize_extra_credits"] = true
			for _, formats := range [][]string{nil, {}, {"FBX"}, {"FBX", "FBX"}} {
				input["output_formats"] = formats
				encoded, _ := json.Marshal(input)
				frozen, normalized, err := c.Normalize(o.Capability, id, encoded)
				if err != nil {
					t.Fatal(err)
				}
				var values struct {
					Formats []string `json:"output_formats"`
				}
				if err := json.Unmarshal(normalized, &values); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(values.Formats, tc.formats) {
					t.Fatalf("formats=%v", values.Formats)
				}
				// Priced natively in Tripo credits since #626: every export is an
				// advanced conversion (fixed PNG) and the frozen quote carries them all.
				if frozen.Cost != nil || frozen.NativePricing == nil {
					t.Fatal("the delivery is no longer priced natively")
				}
				quote, err := frozen.EvaluateNativeQuote(normalized)
				if err != nil || quote.Unit != "tripo.credit" || quote.ExtraAmount != strconv.Itoa(tc.extra) || quote.TotalAmount != strconv.Itoa(tc.total) {
					t.Fatalf("quote=%+v err=%v", quote, err)
				}
				upper, err := frozen.UpperNativeQuote()
				if err != nil || upper.TotalAmount != strconv.Itoa(tc.total) {
					t.Fatalf("upper=%+v err=%v", upper, err)
				}
				authorized, err := AuthorizeExtraCredits(frozen, normalized)
				if err != nil || !schema.SameNativeQuote(authorized.NativeQuote, quote) {
					t.Fatalf("authorized=%+v err=%v", authorized.NativeQuote, err)
				}
				extra, err := quote.HasExtra()
				if err != nil || !extra {
					t.Fatalf("extra=%v err=%v", extra, err)
				}
				policy := approvalpolicy.New("manual", []string{"manual", "budget", "auto"}, nil, nil)
				if !approvalpolicy.RequiresHumanForExtraSpend(policy, "manual", extra) ||
					approvalpolicy.RequiresHumanForExtraSpend(policy, "budget", extra) ||
					approvalpolicy.RequiresHumanForExtraSpend(policy, "auto", extra) {
					t.Fatal("extra-cost approval boundary changed")
				}
			}
			var wire struct {
				Native struct {
					Source     string           `json:"source_alias"`
					Max        int64            `json:"max_source_bytes"`
					Parameters map[string]any   `json:"parameters"`
					Bindings   []map[string]any `json:"bindings"`
					Formats    []struct {
						Format, Role, Variant string
						Media                 string `json:"media_type"`
					} `json:"formats"`
				} `json:"native_conversion"`
			}
			if err := json.Unmarshal(o.ProviderOptions, &wire); err != nil {
				t.Fatal(err)
			}
			native := wire.Native
			// The export is lossless PNG with the declared options; its texture size
			// is the one public parameter the purpose bounds (#292), and the GLB of a
			// rig is moved to the bottom center by a fixed public parameter that only
			// its GLB export reads (#305).
			bindings := []map[string]any{{"parameter": "export_texture_size", "wire": "texture_size"}}
			if tc.name == "rigging" {
				bindings = append(bindings, map[string]any{"parameter": "export_pivot_bottom_center", "wire": "pivot_to_center_bottom", "formats": []any{"GLTF"}})
			}
			if native.Source != "model" || native.Max != 150000000 || len(native.Formats) != len(tc.formats) ||
				!reflect.DeepEqual(native.Parameters, map[string]any{"texture_format": "PNG", "with_animation": tc.name == "rigging", "bake": true, "fbx_preset": "blender"}) ||
				!reflect.DeepEqual(native.Bindings, bindings) {
				t.Fatalf("conversion contract=%+v", native)
			}
			for i, format := range native.Formats {
				var output schema.AssetRequirement
				for _, candidate := range o.Outputs {
					if candidate.Role == format.Role && candidate.Variant == format.Variant {
						output = candidate
					}
				}
				if format.Format != tc.formats[i] || output.Role == "" || len(output.MediaTypes) != 1 || format.Media != output.MediaTypes[0] || output.Minimum == nil || *output.Minimum != 1 || output.Delivery != schema.AssetDeliveryRequired || output.MaxBytes != 1<<30 {
					t.Fatalf("format/output mismatch: %+v %+v", format, output)
				}
				if format.Format == "FBX" && (output.DeliveryProfile != "binary-fbx-v1" || format.Media != "model/fbx" || output.Variant != "fbx") {
					t.Fatal("FBX contract widened")
				}
				if format.Format == "GLTF" && (format.Role != "model" || format.Variant != "glb" || format.Media != "model/gltf-binary" || output.TextureSizeParameter != "export_texture_size") {
					t.Fatalf("the GLB export is not the sized model slot: %+v %+v", format, output)
				}
				if tc.name == "rigging" && output.Fidelity != "skeleton" {
					t.Fatal("the exports must prove the skeleton")
				}
			}
		})
	}
}

func TestLegacyOfferingScopesAndAliasesValidateAndClone(t *testing.T) {
	t.Parallel()
	c := enabledNativeTripoCatalog(t)
	for _, tc := range []struct {
		name   string
		mutate func(*ApplicationSchema)
	}{
		{"unknown scope", func(a *ApplicationSchema) {
			for i := range a.Capabilities {
				if a.Capabilities[i].ID == schema.Rigging {
					a.Capabilities[i].LegacyAPI.Fields[0].OfferingIDs = []schema.OfferingID{"unknown"}
				}
			}
		}},
		{"duplicate scope", func(a *ApplicationSchema) {
			for i := range a.Capabilities {
				if a.Capabilities[i].ID == schema.Rigging {
					a.Capabilities[i].LegacyAPI.Fields[0].OfferingIDs = []schema.OfferingID{"meshy/processing/rigging", "meshy/processing/rigging"}
				}
			}
		}},
		{"wrong capability", func(a *ApplicationSchema) {
			for i := range a.Capabilities {
				if a.Capabilities[i].ID == schema.Rigging {
					a.Capabilities[i].LegacyAPI.Fields[0].OfferingIDs = []schema.OfferingID{"tripo/processing/texture"}
				}
			}
		}},
		{"wrong variant", func(a *ApplicationSchema) {
			for i := range a.Capabilities {
				if a.Capabilities[i].ID == schema.Rigging {
					a.Capabilities[i].LegacyAPI.ResultAssets[0].OfferingVariants["tripo/processing/rigging"] = "not-glb"
				}
			}
		}},
		{"alias outside scope", func(a *ApplicationSchema) {
			for i := range a.Capabilities {
				if a.Capabilities[i].ID == schema.Rigging {
					a.Capabilities[i].LegacyAPI.ResultAssets[0].OfferingIDs = []schema.OfferingID{"meshy/processing/rigging"}
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := c.Application()
			tc.mutate(&a)
			if err := validateLegacyOfferingScopes(a, c.byID); err == nil {
				t.Fatal("accepted invalid scope")
			}
		})
	}
	a := c.Application()
	for i := range a.Capabilities {
		if a.Capabilities[i].ID == schema.Rigging {
			legacy := a.Capabilities[i].LegacyAPI
			legacy.Fields[0].OfferingIDs[0] = "unknown"
			legacy.ResultAssets[0].OfferingVariants["tripo/processing/rigging"] = "unknown"
		}
	}
	if err := validateLegacyOfferingScopes(c.Application(), c.byID); err != nil {
		t.Fatalf("scope clone leaked mutation: %v", err)
	}
}

func TestNativeSourceBindingUsesExactProviderOfferingAndCapability(t *testing.T) {
	t.Parallel()
	c := enabledNativeTripoCatalog(t)
	for _, candidate := range nativeTripoCandidates {
		o, _ := c.Get(schema.OfferingID("tripo/processing/" + candidate.name))
		sourceID := schema.OfferingID("tripo/tripo-v3.1-full/text-to-3d")
		capability := schema.TextTo3D
		if candidate.name == "animation" {
			sourceID = "tripo/processing/rigging-v3"
			capability = schema.Rigging
		}
		valid := generation.Task{ID: "source", State: generation.TaskSucceeded, Capability: capability, Offering: generation.Offering{ID: sourceID, ProviderID: o.ProviderID}, Assets: []generation.Asset{{ID: "model", Role: "model", Variant: "glb", StorageKey: "saved"}}}
		binding, err := generation.BindModelSource(o, valid, "", nil)
		if err != nil || binding.Parameter != "source_task" || binding.Value != "source" {
			t.Fatalf("%s source binding: %+v %v", candidate.name, binding, err)
		}
		for _, change := range []string{"provider", "offering", "capability", "state"} {
			source := valid
			switch change {
			case "provider":
				source.Offering.ProviderID = "meshy"
			case "offering":
				source.Offering.ID = "tripo/unknown"
			case "capability":
				source.Capability = schema.FormatConversion
			case "state":
				source.State = generation.TaskFailed
			}
			if _, err := generation.BindModelSource(o, source, "", nil); !generation.IsCode(err, generation.ErrInvalidInput) {
				t.Fatalf("%s %s accepted incompatible source: %v", candidate.name, change, err)
			}
		}
	}
}
