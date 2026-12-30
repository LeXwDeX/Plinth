package catalog_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1471: Meshy offers one Google picture model, Nano Banana 3. The four
// Offerings of Nano Banana Pro and Nano Banana 2 are gone from the Catalog and
// their retirement entries name them, so what was saved under an Offering id
// moves on as well.
var (
	meshyNano3  = map[string]string{"text-to-image": "meshy/nano-banana-3/text-to-image", "image-to-image": "meshy/nano-banana-3/image-to-image"}
	removed1471 = map[string]string{"nano-banana-pro": "Nano Banana Pro (高质量)", "nano-banana-2": "Nano Banana 2 (新版)"}
)

func TestMeshyOffersOnlyNanoBanana3For4Credits1471(t *testing.T) {
	product := meshy329Catalog(t)
	for _, capability := range []generation.Capability{generation.TextToImage, generation.ImageToImage} {
		var listed []string
		for _, offering := range product.List(capability) {
			if offering.ProviderID == "meshy" {
				listed = append(listed, string(offering.ID))
			}
		}
		if want := []string{meshyNano3[string(capability)]}; !slices.Equal(listed, want) {
			t.Fatalf("Meshy %s = %v, want %v", capability, listed, want)
		}
		offering, _ := product.Get(generation.OfferingID(meshyNano3[string(capability)]))
		quote, err := offering.DefaultNativeQuote(json.RawMessage(`{"prompt":"a fox","reference_assets":["a"]}`))
		if err != nil || quote.TotalAmount != "4" || quote.Unit != "meshy.credit" {
			t.Errorf("%s quote = %+v %v, want 4 meshy.credit", offering.ID, quote, err)
		}
		if !offering.Default || offering.ModelName != "Nano Banana 3 (Meshy)" {
			t.Errorf("%s default = %v, name = %q", offering.ID, offering.Default, offering.ModelName)
		}
		// Nothing the removed models offered is missing.
		names := map[string]bool{}
		for _, parameter := range offering.Parameters {
			names[parameter.Name] = true
			if parameter.Name == "reference_assets" && parameter.MaxItems != 5 {
				t.Errorf("%s takes %v reference pictures, want 5", offering.ID, parameter.MaxItems)
			}
		}
		want := []string{"prompt", "aspect_ratio", "generate_multi_view", "remove_background", "pose_mode"}
		if capability == generation.ImageToImage {
			want[4] = "reference_assets"
		}
		for _, name := range want {
			if !names[name] {
				t.Errorf("%s has no %s", offering.ID, name)
			}
		}
	}
}

// No text or setting outside the retirement register still names a removed model.
func TestNothingPointsAtTheRemovedMeshyPictureModels1471(t *testing.T) {
	document := defaultCatalogDocument(t)
	application := applicationOf(t, document)
	delete(application["runtime"].(map[string]any)["frontend"].(map[string]any), "retired_generation_models")
	delete(application, "provider_deprecations")
	fields := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["fields"].(map[string]any)
	maps.DeleteFunc(fields, func(path string, _ any) bool {
		return strings.HasPrefix(path, "runtime.frontend.retired_generation_models[")
	})
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{`"nano-banana-pro`, `"nano-banana-2`, "/nano-banana-pro", "/nano-banana-2", "Nano Banana Pro", "Nano Banana 2"} {
		if at := bytes.Index(encoded, []byte(needle)); at >= 0 {
			t.Errorf("the Catalog still says %q: %s", needle, encoded[max(0, at-80):min(len(encoded), at+80)])
		}
	}
	for _, profile := range meshy329Catalog(t).Application().Chat.Image2DUsage.Profiles {
		for shape, ids := range profile.RecommendedOfferings {
			if unique := slices.Compact(slices.Sorted(slices.Values(ids))); len(unique) != len(ids) {
				t.Errorf("%s recommends a model twice for %s: %v", profile.ID, shape, ids)
			}
			if !slices.Contains(ids, meshyNano3[shape]) {
				t.Errorf("%s does not recommend %s: %v", profile.ID, meshyNano3[shape], ids)
			}
		}
	}
}

func TestRemovedMeshyPictureOfferingsMoveToNanoBanana3_1471(t *testing.T) {
	product := meshy329Catalog(t)
	found := 0
	for _, entry := range product.RetiredModelSuccessors() {
		name, removed := removed1471[entry.ModelID]
		if !removed {
			continue
		}
		found++
		want := map[string]string{}
		for shape, successor := range meshyNano3 {
			want["meshy/"+entry.ModelID+"/"+shape] = successor
		}
		if entry.ModelName != name || entry.SuccessorModelID != "nano-banana-3" || entry.SuccessorModelName != "Nano Banana 3 (Meshy)" ||
			!maps.Equal(entry.SuccessorOfferingIDs, want) || !slices.Equal(entry.OfferingIDs, slices.Sorted(maps.Keys(want))) {
			t.Errorf("retired %s = %+v", entry.ModelID, entry)
		}
		for oldID, newID := range want {
			if _, exists := product.Get(generation.OfferingID(oldID)); exists {
				t.Errorf("%s is still in the Catalog", oldID)
			}
			if successor, ok := product.SuccessorOffering(generation.OfferingID(oldID)); !ok || string(successor) != newID {
				t.Errorf("successor of %s = %q %v, want %s", oldID, successor, ok, newID)
			}
			// A direct request, or the retry of an old task, is refused naming
			// both models; nothing runs in its place.
			_, _, err := product.Normalize(generation.Capability(strings.TrimPrefix(oldID, "meshy/"+entry.ModelID+"/")),
				generation.OfferingID(oldID), json.RawMessage(`{"prompt":"a fox"}`))
			var refusal *schema.Error
			if !errors.As(err, &refusal) || refusal.Code != schema.ErrInvalidInput || !refusal.UserFacing ||
				!strings.Contains(refusal.Detail, name) || !strings.Contains(refusal.Detail, "Nano Banana 3 (Meshy)") {
				t.Errorf("request for %s = %v, want a refusal naming both models", oldID, err)
			}
		}
	}
	if found != len(removed1471) {
		t.Fatalf("retired Meshy picture models = %d", found)
	}
	// The register handed out is the caller's own copy.
	entries := product.Application().Runtime.Frontend.RetiredGenerationModels
	for _, entry := range entries {
		clear(entry.OfferingIDs)
	}
	if _, ok := product.SuccessorOffering("meshy/nano-banana-pro/text-to-image"); !ok {
		t.Fatal("a caller changed the Catalog's own register")
	}
}
