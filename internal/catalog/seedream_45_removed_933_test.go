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

// #840, #933: Seedream 4.5 was taken down upstream on 2026-11-24. #840 retired
// its two Offerings for Seedream 5.5 but kept them in the Catalog; #933 removes
// them, and only the retired_generation_models entry stays, so a saved pick that
// names the model by its model_id or "provider/model" pair still moves to 5.5.

var seedream45Offerings = map[generation.Capability]generation.OfferingID{
	generation.TextToImage:  "jimeng/seedream-4-5/text-to-image",
	generation.ImageToImage: "jimeng/seedream-4-5/image-to-image",
}

func TestSeedream45IsRemovedAndSucceededBySeedream55(t *testing.T) {
	taskCatalog := meshy329Catalog(t)
	for capability, id := range seedream45Offerings {
		if _, found := taskCatalog.Get(id); found {
			t.Fatalf("%s is still in the Catalog", id)
		}
		for _, listed := range taskCatalog.List(capability) {
			if listed.ModelID == "doubao-seedream-4-5-251128" {
				t.Fatalf("%s is still listed for %s", listed.ID, capability)
			}
		}
	}
	var entry *struct{ successor, successorName string }
	for _, retired := range taskCatalog.RetiredModelSuccessors() {
		if retired.ProviderID == "jimeng" && retired.ModelID == "doubao-seedream-4-5-251128" {
			entry = &struct{ successor, successorName string }{retired.SuccessorModelID, retired.SuccessorModelName}
			if retired.ModelName != "Seedream 4.5 (高质量)" {
				t.Fatalf("retired model name = %q", retired.ModelName)
			}
		}
	}
	if entry == nil || entry.successor != "doubao-seedream-5-5-261028" || entry.successorName != "Seedream 5.5 (高质量)" {
		t.Fatalf("Seedream 4.5 retirement = %+v", entry)
	}
	for _, legacy := range taskCatalog.Application().ProviderDiscovery.LegacyModels {
		if legacy.ModelID == "doubao-seedream-4-5-251128" {
			t.Fatalf("legacy_models still lists the removed model: %+v", legacy)
		}
	}
}

// A direct request for a removed Offering is the plain unknown-Offering answer:
// nothing runs and no other model is chosen in its place (the successor-naming
// refusal of #840 needs the disabled Offering, which no longer exists).
func TestSeedream45OfferingIsUnknown(t *testing.T) {
	taskCatalog := meshy329Catalog(t)
	for capability, id := range seedream45Offerings {
		input := `{"prompt":"a fox"}`
		if capability == generation.ImageToImage {
			input = `{"prompt":"a fox","reference_assets":["asset-1"]}`
		}
		_, _, err := taskCatalog.Normalize(capability, id, json.RawMessage(input))
		var domainErr *schema.Error
		if !errors.As(err, &domainErr) || domainErr.Code != schema.ErrUnknownOffering {
			t.Fatalf("%s: err = %v, want unknown_offering", id, err)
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

// #844, #933: the successor list carries a retired model's Offering ids while
// they are in the Catalog (Meshy 7, checked here, and GPT Image 2.5 keep theirs).
// Seedream 4.5 has none left, so a lock written as one of its former Offering
// ids is not moved: only the model_id and the "provider/model" pair still are.
func TestRetiredModelSuccessorOfARemovedModelHasNoOfferingIDs(t *testing.T) {
	var seedream, meshy bool
	for _, retired := range meshy329Catalog(t).RetiredModelSuccessors() {
		switch retired.ModelID {
		case "doubao-seedream-4-5-251128":
			seedream = true
			if len(retired.OfferingIDs) != 0 || len(retired.SuccessorOfferingIDs) != 0 {
				t.Fatalf("a removed model lists Offering ids %v -> %v", retired.OfferingIDs, retired.SuccessorOfferingIDs)
			}
		case "meshy-7":
			// A retired model still in the Catalog lists its (disabled)
			// Offering ids, sorted, each mapped to the successor's Offering of
			// the same capability, so a lock on one step shape stays on it.
			meshy = true
			want := []string{"meshy/meshy-7/image-to-3d", "meshy/meshy-7/text-to-3d"}
			if !slices.Equal(retired.OfferingIDs, want) {
				t.Fatalf("Meshy 7 Offering ids = %v, want %v", retired.OfferingIDs, want)
			}
			successors := map[string]string{
				"meshy/meshy-7/image-to-3d": "meshy/meshy-7.1/image-to-3d",
				"meshy/meshy-7/text-to-3d":  "meshy/meshy-7.1/text-to-3d",
			}
			if !maps.Equal(retired.SuccessorOfferingIDs, successors) {
				t.Fatalf("Meshy 7 successor Offering ids = %v, want %v", retired.SuccessorOfferingIDs, successors)
			}
		}
	}
	if !seedream || !meshy {
		t.Fatalf("retired models missing: Seedream 4.5 %v, Meshy 7 %v", seedream, meshy)
	}
}
