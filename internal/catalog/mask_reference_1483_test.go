package catalog

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

const qwenEdit = "bailian/qwen-image-3.5/image-to-image"

// #1483: the mask is one of the 10 reference pictures, consistent editing is on,
// and a transparent background is refused; without a mask nothing changes.
func TestQwenMaskedEditInput(t *testing.T) {
	c, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, _ := c.Get(qwenEdit)
	normalize := func(references int, more string) (map[string]any, error) {
		ids := make([]string, references)
		for index := range ids {
			ids[index] = fmt.Sprintf("asset-%d", index)
		}
		list, _ := json.Marshal(ids)
		_, raw, err := c.Normalize(offering.Capability, offering.ID, []byte(fmt.Sprintf(`{"prompt":"x","reference_assets":%s%s}`, list, more)))
		var values map[string]any
		_ = json.Unmarshal(raw, &values)
		return values, err
	}
	for _, test := range []struct {
		references int
		more, want string
	}{
		{9, `,"mask":"m"`, ""},
		{10, `,"mask":"m"`, "最多再带 9 张参考图"},
		{10, ``, ""},
		{1, `,"mask":"m","background":"transparent"`, "局部重绘不能同时选透明背景"},
		{1, `,"mask":"m","background":"transparent","consistent_edit":true`, "局部重绘不能同时选透明背景"},
		{1, `,"background":"transparent"`, ""},
	} {
		if _, err := normalize(test.references, test.more); (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%d references%s: %v, want %q", test.references, test.more, err, test.want)
		}
	}
	for more, want := range map[string]bool{`,"mask":"m"`: true, `,"mask":"m","consistent_edit":false`: true, ``: false} {
		if values, err := normalize(1, more); err != nil || values["consistent_edit"] != want || values["background"] != "auto" {
			t.Errorf("%q: %v, %v", more, values, err)
		}
	}
	if edit := schema.MaskEditOf(offering.ProviderOptions); !edit.MaskComposite || !edit.MaskEnlarge {
		t.Errorf("public declaration = %+v", edit)
	}
}

func TestLoadChecksTheMaskReference(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change func(offering, options, declared map[string]any)
		want   string
	}{
		"no composition":   {func(_, options, _ map[string]any) { delete(options, "mask_composite") }, "mask_composite"},
		"multipart":        {func(_, options, _ map[string]any) { options["request_encoding"] = "multipart" }, "JSON"},
		"no prompt wrap":   {func(_, options, _ map[string]any) { delete(options, "prompt_wraps") }, "prompt_wraps"},
		"a small picture":  {func(_, _, declared map[string]any) { declared["picture_max_bytes"] = 100 }, "picture_max_bytes"},
		"no items":         {func(_, _, declared map[string]any) { declared["numbering_template"] = "x" }, "{items}"},
		"no position":      {func(_, _, declared map[string]any) { declared["numbering_item_template"] = "{number}" }, "{position}"},
		"no size declared": {func(offering, _, _ map[string]any) { withoutImageSize(offering) }, "image_size"},
	} {
		t.Run(name, func(t *testing.T) {
			err := mutateDefaultCatalog(t, func(document map[string]any) {
				for _, raw := range document["offerings"].([]any) {
					if offering := raw.(map[string]any); offering["id"] == qwenEdit {
						options := offering["provider_options"].(map[string]any)
						test.change(offering, options, options["mask_reference"].(map[string]any))
					}
				}
			})
			if err == nil || !strings.Contains(err.Error(), "mask_reference") || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want a refusal about %s", err, test.want)
			}
		})
	}
}

func withoutImageSize(offering map[string]any) {
	for _, raw := range offering["parameters"].([]any) {
		delete(raw.(map[string]any), "image_size")
	}
}

// A Catalog written before #1483 has neither the declaration nor the refusal
// text, and may translate a Chinese prompt_wraps; it still loads.
func TestLoadTakesACatalogWithoutTheMaskReference(t *testing.T) {
	t.Parallel()
	const key = "input_masked_picture_shape"
	err := mutateDefaultCatalog(t, func(document map[string]any) {
		application := document["application"].(map[string]any)
		delete(application["runtime"].(map[string]any)["generation_messages"].(map[string]any), key)
		english := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)
		delete(english["fields"].(map[string]any), "runtime.generation_messages."+key)
		for _, raw := range document["offerings"].([]any) {
			offering := raw.(map[string]any)
			if offering["id"] != qwenEdit {
				continue
			}
			options := offering["provider_options"].(map[string]any)
			delete(options, "mask_reference")
			wrap := options["prompt_wraps"].([]any)[0].(map[string]any)["template"].(string)
			englishOfferingTexts(document)[wrap] = "Picture 1 is the original, picture 2 its mask: {prompt}"
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}
