package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #812: the image pixel refusal fires on a local bound (alpha_flatten.max_pixels,
// the memory the platform spends decoding a picture to lay it on white), not on
// a limit the model's vendor published. The text must say so in both languages,
// keep its facts, and not pin the number on "the current model".
func TestInputImagePixelsRefusalNamesThePlatformLimit812(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts := map[string]struct {
		text       string
		platform   string
		modelOwned []string
	}{
		"zh": {application.Runtime.GenerationMessages.InputImagePixels, "平台", []string{"当前模型最多", "当前模型的上限"}},
		"en": {application.Localization.Bundles["en"].Fields["runtime.generation_messages.input_image_pixels"], "platform", []string{"this model's"}},
	}
	for language, c := range texts {
		for _, placeholder := range []string{"{label}", "{width}", "{height}", "{max_pixels}", "{suggested_width}", "{suggested_height}"} {
			if !strings.Contains(c.text, placeholder) {
				t.Errorf("%s: the pixel refusal lost %s: %q", language, placeholder, c.text)
			}
		}
		if !strings.Contains(strings.ToLower(c.text), c.platform) {
			t.Errorf("%s: the pixel refusal does not name the platform limit: %q", language, c.text)
		}
		for _, owned := range c.modelOwned {
			if strings.Contains(c.text, owned) {
				t.Errorf("%s: the pixel refusal presents a local bound as the model's limit (%q): %q", language, owned, c.text)
			}
		}
	}
}
