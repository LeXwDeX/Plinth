package schemaimages_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
)

// loadWithGeminiChatImages is catalog.LoadDefault plus the test-declared
// chat/completions Gemini image connection and Gemini 3 Pro Image Offerings
// (#1124 removed them from the default Product Schema; the adapter format and
// the gemini/images-v1 fake stay under contract test). The Catalog is shared
// between callers, like LoadDefault's.
func loadWithGeminiChatImages(t testing.TB) (*catalog.Catalog, error) {
	t.Helper()
	return catalogtest.LoadDefaultWithGeminiChatImages(t), nil
}
