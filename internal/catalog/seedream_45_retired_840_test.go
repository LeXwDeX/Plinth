package catalog_test

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #840: Seedream 4.5 was taken down upstream on 2026-11-24. Its two Offerings
// stay in the Catalog for history and frozen references but are retired in
// favour of Seedream 5.5, the way GPT Image 2.5 was retired for 2.6 (#224).

var seedream45Offerings = map[generation.Capability]generation.OfferingID{
	generation.TextToImage:  "jimeng/seedream-4-5/text-to-image",
	generation.ImageToImage: "jimeng/seedream-4-5/image-to-image",
}

func TestSeedream45IsRetiredForSeedream55(t *testing.T) {
	taskCatalog := meshy329Catalog(t)
	for capability, id := range seedream45Offerings {
		offering, found := taskCatalog.Get(id)
		if !found {
			t.Fatalf("%s must stay in the Catalog for history and frozen references", id)
		}
		if offering.Enabled || offering.Recommended {
			t.Fatalf("%s is still enabled=%t recommended=%t", id, offering.Enabled, offering.Recommended)
		}
		for _, listed := range taskCatalog.List(capability) {
			if listed.ID == id {
				t.Fatalf("%s is still listed for %s", id, capability)
			}
		}
	}
	var entry *struct{ successor, successorName string }
	for _, retired := range taskCatalog.RetiredModelSuccessors() {
		if retired.ProviderID == "jimeng" && retired.ModelID == "doubao-seedream-4-5-251128" {
			entry = &struct{ successor, successorName string }{retired.SuccessorModelID, retired.SuccessorModelName}
		}
	}
	if entry == nil || entry.successor != "doubao-seedream-5-5-261028" || entry.successorName != "Seedream 5.5 (高质量)" {
		t.Fatalf("Seedream 4.5 retirement = %+v", entry)
	}
	for _, legacy := range taskCatalog.Application().ProviderDiscovery.LegacyModels {
		if legacy.ModelID == "doubao-seedream-4-5-251128" {
			t.Fatalf("legacy_models still lists the retired model: %+v", legacy)
		}
	}
}

func TestSeedream45OfferingIsRefusedNamingSeedream55(t *testing.T) {
	taskCatalog := meshy329Catalog(t)
	for capability, id := range seedream45Offerings {
		input := `{"prompt":"a fox"}`
		if capability == generation.ImageToImage {
			input = `{"prompt":"a fox","reference_assets":["asset-1"]}`
		}
		_, _, err := taskCatalog.Normalize(capability, id, json.RawMessage(input))
		var domainErr *schema.Error
		if !errors.As(err, &domainErr) || domainErr.Code != schema.ErrInvalidInput {
			t.Fatalf("%s: err = %v, want invalid_input", id, err)
		}
		reason := schema.UserFacingDetail(err)
		if !strings.Contains(reason, "Seedream 4.5") || !strings.Contains(reason, "Seedream 5.5") {
			t.Fatalf("%s: reason %q does not name Seedream 4.5 and Seedream 5.5", id, reason)
		}
	}
}

// The texture purpose recommends lossless output; 4.5 always returned JPEG and
// is gone, 5.5 delivers PNG at the square size its own Schema declares.
func TestTextureProfileUsesSeedream55AndNot45(t *testing.T) {
	taskCatalog := meshy329Catalog(t)
	usage := taskCatalog.Application().Chat.Image2DUsage
	for _, profile := range usage.Profiles {
		if profile.ID != "texture_asset" {
			continue
		}
		for shape, offerings := range profile.RecommendedOfferings {
			var ids []string
			for _, id := range offerings {
				ids = append(ids, id)
				if strings.Contains(id, "seedream-4-5") {
					t.Fatalf("texture_asset %s still recommends %s", shape, id)
				}
			}
			if want := "jimeng/seedream-5-5/" + shape; len(ids) == 0 || ids[len(ids)-1] != want {
				t.Fatalf("texture_asset %s = %v, want Seedream 5.5 last (%s)", shape, ids, want)
			}
		}
		for id := range profile.ParameterOverrides {
			if strings.Contains(id, "seedream-4-5") {
				t.Fatalf("texture_asset still overrides %s", id)
			}
		}
		if strings.Contains(profile.Reason, "4.5") || strings.Contains(profile.Reason, "JPEG") {
			t.Fatalf("texture_asset reason still talks about 4.5/JPEG: %q", profile.Reason)
		}
		return
	}
	t.Fatal("texture_asset profile missing")
}

// #844: a pick or lock may name the retired model by an Offering id, so the
// successor list carries them (disabled Offerings included), sorted.
func TestRetiredModelSuccessorsListTheRetiredOfferingIDs(t *testing.T) {
	for _, retired := range meshy329Catalog(t).RetiredModelSuccessors() {
		if retired.ModelID != "doubao-seedream-4-5-251128" {
			continue
		}
		want := []string{"jimeng/seedream-4-5/image-to-image", "jimeng/seedream-4-5/text-to-image"}
		if !slices.Equal(retired.OfferingIDs, want) {
			t.Fatalf("Offering ids = %v, want %v", retired.OfferingIDs, want)
		}
		// Each retired Offering maps to the successor's Offering of the same
		// capability, so a lock on one step shape stays on that shape.
		successors := map[string]string{
			"jimeng/seedream-4-5/image-to-image": "jimeng/seedream-5-5/image-to-image",
			"jimeng/seedream-4-5/text-to-image":  "jimeng/seedream-5-5/text-to-image",
		}
		if !maps.Equal(retired.SuccessorOfferingIDs, successors) {
			t.Fatalf("successor Offering ids = %v, want %v", retired.SuccessorOfferingIDs, successors)
		}
		return
	}
	t.Fatal("Seedream 4.5 is not a retired model")
}
