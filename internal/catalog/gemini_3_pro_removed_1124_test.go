package catalog_test

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1124: gemini-3-pro-image was taken down on the gateway. Its two Offerings,
// the chat/completions Gemini connection (gemini-images.v1) and that
// connection's address setting (GEMINI_BASE_URL) are removed from the Product
// Schema, the way #933 removed Seedream 4.5, and only the
// retired_generation_models entry stays, so a saved pick or lock that names the
// model by its model_id or "provider/model" pair still moves to Nano Banana 3.
// Nano Banana 3 (native generateContent, #1119) is the only Google image model.

const (
	geminiProTextToImage  = "gemini/gemini-3-pro-image/text-to-image"
	geminiProImageToImage = "gemini/gemini-3-pro-image/image-to-image"
	nanoBanana3TextToImg  = "gemini/gemini-nano-banana-3/text-to-image"
	nanoBanana3ImageToImg = "gemini/gemini-nano-banana-3/image-to-image"
)

var geminiProOfferings = map[generation.Capability]generation.OfferingID{
	generation.TextToImage:  geminiProTextToImage,
	generation.ImageToImage: geminiProImageToImage,
}

func TestGemini3ProImageIsRemovedAndSucceededByNanoBanana3(t *testing.T) {
	product := meshy329Catalog(t)
	for capability, id := range geminiProOfferings {
		if _, found := product.Get(id); found {
			t.Fatalf("%s is still in the Catalog", id)
		}
		for _, listed := range product.List(capability) {
			if listed.ModelID == "gemini-3-pro-image" || listed.AdapterKey == "gemini-images.v1" {
				t.Fatalf("%s is still listed for %s", listed.ID, capability)
			}
		}
	}
	for _, listed := range product.List("") {
		if listed.AdapterKey == "gemini-images.v1" {
			t.Fatalf("%s still uses the removed chat/completions Gemini adapter", listed.ID)
		}
	}
	application := product.Application()
	for _, connection := range application.Runtime.ProviderConnections {
		if connection.ID == "gemini-images" || connection.AdapterKey == "gemini-images.v1" {
			t.Fatalf("connection %q is still declared", connection.ID)
		}
	}
	settings := application.Runtime.Configuration.Settings
	if _, declared := settings["gemini_base_url"]; declared {
		t.Fatal("setting gemini_base_url is still declared")
	}
	// The key and the native address stay: Nano Banana 3 reads both.
	if !settings["gemini_api_key"].Secret || len(settings["gemini_api_key"].Environment) != 1 || settings["gemini_api_key"].Environment[0].Name != "GEMINI_API_KEY" {
		t.Fatalf("gemini_api_key = %+v", settings["gemini_api_key"])
	}
	if native := settings["gemini_native_base_url"]; len(native.Environment) != 1 || native.Environment[0].Name != "GEMINI_NATIVE_BASE_URL" {
		t.Fatalf("gemini_native_base_url = %+v", native)
	}
	for _, legacy := range application.ProviderDiscovery.LegacyModels {
		if legacy.ModelID == "gemini-3-pro-image" {
			t.Fatalf("legacy_models still lists the removed model: %+v", legacy)
		}
	}
	var entry *catalog.RetiredModelSuccessor
	for _, retired := range product.RetiredModelSuccessors() {
		if retired.ProviderID == "gemini" && retired.ModelID == "gemini-3-pro-image" {
			entry = &retired
		}
	}
	if entry == nil || entry.ModelName != "Gemini 3 Pro (高质量)" ||
		entry.SuccessorModelID != "gemini-nano-banana-3" || entry.SuccessorModelName != "Nano Banana 3 (最新)" {
		t.Fatalf("Gemini 3 Pro Image retirement = %+v", entry)
	}
	// A removed model has no Offering ids to move; the model_id and the
	// "provider/model" pair are the forms that still move (see R-933).
	if len(entry.OfferingIDs) != 0 || len(entry.SuccessorOfferingIDs) != 0 {
		t.Fatalf("a removed model lists Offering ids %v -> %v", entry.OfferingIDs, entry.SuccessorOfferingIDs)
	}
}

// The English name of the retired model reaches the English UI through the
// field translation, like Seedream 4.5's.
func TestGemini3ProImageRetirementIsTranslated(t *testing.T) {
	raw, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Application struct {
			Localization struct {
				Bundles map[string]struct {
					Fields map[string]string `json:"fields"`
				} `json:"bundles"`
			} `json:"localization"`
		} `json:"application"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	const key = "runtime.frontend.retired_generation_models[model_id=gemini-3-pro-image].model_name"
	if got := document.Application.Localization.Bundles["en"].Fields[key]; got != "Gemini 3 Pro (High quality)" {
		t.Fatalf("English retired model name = %q", got)
	}
	const connection = "runtime.provider_connections[id=gemini-native].display_name"
	if got := document.Application.Localization.Bundles["en"].Fields[connection]; got != "Gemini" {
		t.Fatalf("English connection name = %q", got)
	}
}

// The connection name is spliced into the failure text a person reads, so it is
// the name of the vendor, not of the wire format.
func TestGeminiNativeConnectionIsNamedForPeople(t *testing.T) {
	for _, connection := range meshy329Catalog(t).Application().Runtime.ProviderConnections {
		if connection.ID == "gemini-native" {
			if connection.DisplayName != "Gemini" {
				t.Fatalf("display_name = %q", connection.DisplayName)
			}
			return
		}
	}
	t.Fatal("connection gemini-native missing")
}

// A direct request for a removed Offering is the plain unknown-Offering answer:
// nothing runs and no other model is chosen in its place, so a retry or a
// "one more" on an old Pro task never becomes a Nano Banana 3 task silently.
func TestGemini3ProImageOfferingIsUnknown(t *testing.T) {
	product := meshy329Catalog(t)
	for capability, id := range geminiProOfferings {
		input := `{"prompt":"a fox"}`
		if capability == generation.ImageToImage {
			input = `{"prompt":"a fox","reference_assets":["asset-1"]}`
		}
		_, _, err := product.Normalize(capability, id, json.RawMessage(input))
		var domainErr *schema.Error
		if !errors.As(err, &domainErr) || domainErr.Code != schema.ErrUnknownOffering {
			t.Fatalf("%s: err = %v, want unknown_offering", id, err)
		}
	}
}

// Nano Banana 3 takes over what the Pro Offerings carried: the Google
// recommendation, the provider order, and the first place in the two purposes
// that want the 4K tier, with the same frames.
func TestNanoBanana3TakesOverTheGoogleRecommendation(t *testing.T) {
	product := meshy329Catalog(t)
	for _, id := range []generation.OfferingID{nanoBanana3TextToImg, nanoBanana3ImageToImg} {
		offering, found := product.Get(id)
		if !found || !offering.Enabled || !offering.Recommended {
			t.Fatalf("%s = %+v (found %t), want enabled and recommended", id, offering, found)
		}
		// The default 2D model stays Meshy Nano Banana Pro.
		if offering.Default {
			t.Fatalf("%s is a default Offering", id)
		}
		if offering.ModelName != "Nano Banana 3 (最新)" {
			t.Fatalf("%s model_name = %q", id, offering.ModelName)
		}
	}
	textToImage, _ := product.Get(nanoBanana3TextToImg)
	if textToImage.ProviderOrder != 3 {
		t.Fatalf("provider_order = %d, want 3 (the Google slot between OpenAI 2 and Jimeng 4)", textToImage.ProviderOrder)
	}
	if pro, _ := product.Get("meshy/nano-banana-pro/text-to-image"); !pro.Default {
		t.Fatal("Meshy Nano Banana Pro is no longer the default 2D model")
	}

	usage := product.Application().Chat.Image2DUsage
	frames := map[string]string{"concept_art": "16:9", "illustration": "3:4"}
	seen := 0
	for _, profile := range usage.Profiles {
		ratio, wanted := frames[profile.ID]
		if !wanted {
			continue
		}
		seen++
		for shape, id := range map[string]string{"text-to-image": nanoBanana3TextToImg, "image-to-image": nanoBanana3ImageToImg} {
			recommended := profile.RecommendedOfferings[shape]
			if len(recommended) != 2 || recommended[0] != id || recommended[1] != "meshy/nano-banana-pro/"+shape {
				t.Fatalf("%s %s = %v, want Nano Banana 3 then Meshy Nano Banana Pro", profile.ID, shape, recommended)
			}
			override := profile.ParameterOverrides[id]
			if string(override["aspect_ratio"]) != `"`+ratio+`"` || string(override["image_size"]) != `"4K"` {
				t.Fatalf("%s override of %s = %v", profile.ID, id, override)
			}
		}
		for id := range profile.ParameterOverrides {
			if strings.Contains(id, "gemini-3-pro-image") {
				t.Fatalf("%s still overrides %s", profile.ID, id)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("purposes seen = %d", seen)
	}
	for id := range usage.OutputResolutions {
		if strings.Contains(id, "gemini-3-pro-image") {
			t.Fatalf("output_resolutions still declares %s", id)
		}
	}
}

// The tier table of output_resolutions is a lower bound of what the artboard's
// official per-tier table delivers over the ten ratios the Offering offers
// (the lowest area of each tier), so the two Schema tables cannot drift apart.
func TestNanoBanana3OutputResolutionsAreTheLowestAreaOfTheArtboardTiers(t *testing.T) {
	product := meshy329Catalog(t)
	application := product.Application()
	tiers := application.Canvas.Frontend.Artboard.RatioPixelTiers["image_size"]
	for _, id := range []string{nanoBanana3TextToImg, nanoBanana3ImageToImg} {
		resolution, declared := application.Chat.Image2DUsage.OutputResolutions[id]
		if !declared || resolution.Parameter != "image_size" {
			t.Fatalf("%s output_resolutions = %+v (declared %t)", id, resolution, declared)
		}
		for tier, pixels := range resolution.Pixels {
			lowest := int64(0)
			for ratio, size := range tiers[tier] {
				area := int64(size.Width) * int64(size.Height)
				if lowest == 0 || area < lowest {
					lowest = area
				}
				if ratio == "" {
					t.Fatal("empty ratio")
				}
			}
			if pixels != lowest {
				t.Fatalf("%s tier %s declares %d pixels, the lowest area of the artboard table is %d", id, tier, pixels, lowest)
			}
		}
		if len(resolution.Pixels) != 3 {
			t.Fatalf("%s tiers = %v", id, resolution.Pixels)
		}
	}
}

// #1137: a canvas saved at the retired Gemini 3 Pro's native pixels (5504x3072
// for 16:9 at 4K, 27 sizes in all) is still read as its ratio. The Schema keeps
// that table under a key that is no Offering parameter, so it only takes part
// in reading canvas pixels as a ratio and never in choosing an output size;
// Nano Banana 3's image_size stays the official table of three tiers and ten
// ratios, and no pixel size is claimed by two different ratios.
func TestRetiredGemini3ProPixelsOnlyIdentifyOldCanvases(t *testing.T) {
	product := meshy329Catalog(t)
	tables := product.Application().Canvas.Frontend.Artboard.RatioPixelTiers
	const retired = "retired_gemini_3_pro_image_size"
	// Every declared Offering, disabled ones included (List skips them), since
	// enabling one later must not turn the retired table into a size table.
	raw, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Offerings []struct {
			ID         string `json:"id"`
			Parameters []struct {
				Name string `json:"name"`
			} `json:"parameters"`
		} `json:"offerings"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Offerings) < len(product.List("")) {
		t.Fatalf("declared Offerings = %d, fewer than the %d enabled ones", len(document.Offerings), len(product.List("")))
	}
	scanned := 0
	for _, declared := range document.Offerings {
		scanned += len(declared.Parameters)
		for _, parameter := range declared.Parameters {
			if parameter.Name == retired {
				t.Fatalf("%s has a parameter named %s, so the retired table would choose output sizes", declared.ID, retired)
			}
		}
	}
	if scanned == 0 {
		t.Fatal("no Offering parameters read from default_catalog.json")
	}
	for _, name := range []string{"image_size", retired} {
		if len(tables[name]) != 3 {
			t.Fatalf("%s tiers = %d, want 1K, 2K and 4K", name, len(tables[name]))
		}
		for tier, ratios := range tables[name] {
			if len(ratios) != 10 {
				t.Fatalf("%s.%s ratios = %d, want 10", name, tier, len(ratios))
			}
		}
	}
	if len(tables) != 2 {
		t.Fatalf("ratio_pixel_tiers keys = %d, want image_size and %s", len(tables), retired)
	}
	if got := tables["image_size"]["4K"]["16:9"]; got.Width != 5440 || got.Height != 3060 {
		t.Fatalf("image_size 4K 16:9 = %+v, want the official Nano Banana 3 5440x3060", got)
	}
	if got := tables[retired]["4K"]["16:9"]; got.Width != 5504 || got.Height != 3072 {
		t.Fatalf("%s 4K 16:9 = %+v, want the retired Pro's 5504x3072", retired, got)
	}
	// Reading a size as a ratio must be unambiguous: one pixel size is one
	// ratio in every table (the 1:1 squares are shared and agree).
	owner := map[catalog.CanvasPixelSize]string{}
	for name, table := range tables {
		for _, ratios := range table {
			for ratio, size := range ratios {
				if previous, taken := owner[size]; taken && previous != ratio {
					t.Fatalf("%s: %dx%d is %s here and %s in another table", name, size.Width, size.Height, ratio, previous)
				}
				owner[size] = ratio
			}
		}
	}
	for ratio, size := range product.Application().Canvas.Frontend.Artboard.RatioPixels {
		if previous, taken := owner[size]; taken && previous != ratio {
			t.Fatalf("ratio_pixels: %dx%d is %s here and %s in a tier table", size.Width, size.Height, ratio, previous)
		}
	}
}

// Without its tier declaration the first recommendation could not be shown to
// reach the purpose's minimum short edge, and the Schema refuses to load.
func TestNanoBanana3OutputResolutionsAreRequired(t *testing.T) {
	t.Parallel()
	err := loadMutatedImage2D(t, func(chat map[string]any, _ map[string]any) {
		resolutions := chat["image2d_usage"].(map[string]any)["output_resolutions"].(map[string]any)
		delete(resolutions, nanoBanana3TextToImg)
		delete(resolutions, nanoBanana3ImageToImg)
	})
	if err == nil || !strings.Contains(err.Error(), "没有可证明的分辨率") {
		t.Fatalf("a Catalog without Nano Banana 3 tier pixels loaded or failed otherwise: %v", err)
	}
}

// The Gemini deprecation baseline keeps naming the official deprecation of
// gemini-2.5-flash-image, with the model the platform delivers now. It does not
// list gemini-3-pro-image: that is a platform removal, not an official one.
func TestGeminiDeprecationBaselineNamesNanoBanana3(t *testing.T) {
	for _, entry := range meshy329Catalog(t).Application().ProviderDeprecations {
		if entry.ProviderID != "gemini" {
			continue
		}
		if len(entry.Models) != 1 || entry.Models[0].Value != "gemini-2.5-flash-image" ||
			entry.Models[0].Replacement != "gemini-nano-banana-3" || strings.Contains(entry.Models[0].Reason, "gemini-3-pro-image") {
			t.Fatalf("gemini deprecation models = %+v", entry.Models)
		}
		return
	}
	t.Fatal("gemini deprecation entry missing")
}

// The chat/completions Gemini format keeps its adapter and its gemini/images-v1
// fake as a contract fixture. Its connection and Offerings live in testdata of
// catalogtest, outside the shipped Schema: they load on top of the default one,
// and the removed model cannot also be a retired one while it is enabled.
func TestGeminiChatImagesFixtureIsOutsideTheShippedSchema(t *testing.T) {
	t.Parallel()
	fixture := catalogtest.LoadDefaultWithGeminiChatImages(t)
	for _, id := range []generation.OfferingID{catalogtest.GeminiChatImagesTextToImageID, catalogtest.GeminiChatImagesImageToImageID} {
		offering, found := fixture.Get(id)
		if !found || !offering.Enabled || offering.AdapterKey != "gemini-images.v1" {
			t.Fatalf("fixture Offering %s = %+v (found %t)", id, offering, found)
		}
	}
	declared := false
	for _, connection := range fixture.Application().Runtime.ProviderConnections {
		declared = declared || (connection.ID == catalogtest.GeminiChatImagesConnectionID && connection.AdapterKey == "gemini-images.v1")
	}
	if !declared {
		t.Fatal("fixture connection missing")
	}
	if _, found := meshy329Catalog(t).Get(catalogtest.GeminiChatImagesTextToImageID); found {
		t.Fatal("the fixture leaked into the shipped Catalog")
	}
	if slices.ContainsFunc(fixture.RetiredModelSuccessors(), func(entry catalog.RetiredModelSuccessor) bool { return entry.ModelID == "gemini-3-pro-image" }) {
		t.Fatal("the fixture still retires the model it enables")
	}
}
