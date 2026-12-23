package catalogtest

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// GeminiChatImagesOfferingIDs are the two Offerings of the gateway's OpenAI
// compatible chat/completions Gemini image connection (adapter gemini-images.v1,
// model gemini-3-pro-image). #1124 removed them, the connection and its address
// setting from the default Product Schema (the model was taken down on the
// gateway; Nano Banana 3 is the only Google image model left), but the adapter
// code and the gemini/images-v1 fake stay as the contract fixture of the
// chat/completions image format. Tests of that format declare the connection
// and the Offerings here, out of testdata/gemini_chat_images.json, instead of
// reading them from the shipped Schema.
const (
	GeminiChatImagesTextToImageID  = "gemini/gemini-3-pro-image/text-to-image"
	GeminiChatImagesImageToImageID = "gemini/gemini-3-pro-image/image-to-image"
	// GeminiChatImagesConnectionID is the connection id of the fixture, the one
	// the connection-level error_mapping and the capability checks are read from.
	GeminiChatImagesConnectionID = "gemini-images"
	// GeminiChatImagesBaseURLSetting is the address setting of the fixture
	// connection (environment GEMINI_BASE_URL); the shipped Schema no longer
	// declares it.
	GeminiChatImagesBaseURLSetting = "gemini_base_url"
)

//go:embed testdata/gemini_chat_images.json
var geminiChatImagesFixture []byte

// GeminiChatImagesDocument returns the default Product Schema document (generic
// JSON, numbers as json.Number, for a test to mutate before Load) with the
// chat/completions Gemini image connection, its address setting and the two
// Gemini 3 Pro Image Offerings declared again. The retirement entry of that
// model is dropped from the document: a retired model may have no enabled
// Offering, and in this document it has.
func GeminiChatImagesDocument(tb testing.TB) map[string]any {
	tb.Helper()
	var fixture struct {
		SettingName     string            `json:"setting_name"`
		Setting         map[string]any    `json:"setting"`
		Connection      map[string]any    `json:"connection"`
		Offerings       []any             `json:"offerings"`
		LegacyModel     map[string]any    `json:"legacy_model"`
		OfferingTextsEN map[string]string `json:"offering_texts_en"`
	}
	decode := func(raw []byte, target any) {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(target); err != nil {
			tb.Fatal(err)
		}
	}
	decode(geminiChatImagesFixture, &fixture)
	var document map[string]any
	decode(DefaultCatalogBytes(tb), &document)

	application := document["application"].(map[string]any)
	runtime := application["runtime"].(map[string]any)
	runtime["configuration"].(map[string]any)["settings"].(map[string]any)[fixture.SettingName] = fixture.Setting
	runtime["provider_connections"] = append(runtime["provider_connections"].([]any), fixture.Connection)

	frontend := runtime["frontend"].(map[string]any)
	kept := []any{}
	for _, entry := range frontend["retired_generation_models"].([]any) {
		if entry.(map[string]any)["model_id"] != "gemini-3-pro-image" {
			kept = append(kept, entry)
		}
	}
	frontend["retired_generation_models"] = kept

	discovery := application["provider_discovery"].(map[string]any)
	discovery["legacy_models"] = append(discovery["legacy_models"].([]any), fixture.LegacyModel)

	bundles := application["localization"].(map[string]any)["bundles"].(map[string]any)
	en := bundles["en"].(map[string]any)
	texts := en["offering_texts"].(map[string]any)
	for source, translated := range fixture.OfferingTextsEN {
		texts[source] = translated
	}
	fields := en["fields"].(map[string]any)
	delete(fields, "runtime.frontend.retired_generation_models[model_id=gemini-3-pro-image].model_name")

	document["offerings"] = append(document["offerings"].([]any), fixture.Offerings...)
	return document
}

// GeminiChatImagesCatalogBytes is GeminiChatImagesDocument encoded.
func GeminiChatImagesCatalogBytes(tb testing.TB) []byte {
	tb.Helper()
	encoded, err := json.Marshal(GeminiChatImagesDocument(tb))
	if err != nil {
		tb.Fatal(err)
	}
	return encoded
}

// LoadDefaultWithGeminiChatImages returns the Catalog of
// GeminiChatImagesDocument, shared between callers.
func LoadDefaultWithGeminiChatImages(tb testing.TB) *catalog.Catalog {
	tb.Helper()
	return loadShared(tb, "gemini chat images", func() []byte { return GeminiChatImagesCatalogBytes(tb) })
}
