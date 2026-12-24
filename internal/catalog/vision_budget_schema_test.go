package catalog_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #247: the default Catalog declares the purpose-based vision budget, and the
// loader refuses a broken one instead of letting it reach the orchestrator.
func TestDefaultCatalogDeclaresTheVisionBudget(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	product, err := catalog.Load(bytes.NewReader(source))
	if err != nil {
		t.Fatalf("default catalog: %v", err)
	}
	vision := product.Application().Chat.Context.Vision
	if vision == nil {
		t.Fatal("default catalog must declare context.vision")
	}
	if vision.MaximumImages <= 0 || vision.MaximumTokens <= 0 || vision.MaximumBytes <= 0 ||
		len(vision.Roles) == 0 || !vision.ContactSheet.Enabled || !vision.Crop.Enabled {
		t.Fatalf("vision = %+v", vision)
	}
	// Every model-visible text lives in the Product Schema, including the
	// style-anchor refusal and the unnamed tool picture (#247 review).
	if vision.StyleAnchorDroppedTemplate == "" || vision.UnnamedPictureLabel == "" ||
		vision.Crop.OriginalPictureLabelTemplate == "" {
		t.Fatalf("vision texts = %+v", vision)
	}
	sources := map[string]bool{}
	for _, role := range vision.Roles {
		if role.Detail == "" || role.TokenCost <= 0 || role.MaximumImages <= 0 {
			t.Fatalf("role = %+v", role)
		}
		for _, source := range role.Sources {
			sources[source] = true
		}
	}
	for _, want := range []string{"canvas", "turn", "style", "render", "generated", "history"} {
		if !sources[want] {
			t.Fatalf("role source %q missing: %+v", want, vision.Roles)
		}
	}
	if _, err := os.Stat("default_catalog.json"); err != nil {
		t.Fatal(err)
	}
}

func TestVisionBudgetRejectsBrokenDeclarations(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]struct {
		from, to, want string
	}{
		"duplicate source": {
			`"id": "history", "sources": ["history"]`, `"id": "history", "sources": ["generated"]`,
			"source",
		},
		"unknown source": {
			`"id": "history", "sources": ["history"]`, `"id": "history", "sources": ["nonsense"]`,
			"source",
		},
		"unknown detail": {
			`"detail": "low", "token_cost": 85`, `"detail": "medium", "token_cost": 85`,
			"detail",
		},
		"zero token bound": {
			`"maximum_tokens": 12000`, `"maximum_tokens": 0`,
			"maximum_tokens",
		},
		"zero byte bound": {
			`"maximum_bytes": 16777216`, `"maximum_bytes": 0`,
			"maximum_bytes",
		},
		"too many role places": {
			`"maximum_images": 1, "detail": "high", "token_cost": 1105`, `"maximum_images": 0, "detail": "high", "token_cost": 1105`,
			"maximum_images",
		},
		"broken overflow template": {
			`{handles}。需要看画面时`, `需要看画面时`,
			"overflow_template",
		},
		"broken contact label": {
			`"label_template": "[{handle}]"`, `"label_template": "[tile]"`,
			"label_template",
		},
		"broken crop label": {
			`{handle} 的局部裁剪`, `局部裁剪`,
			"picture_label_template",
		},
		"broken original crop label": {
			`的整图，尺寸 {width}×{height}`, `的整图`,
			"original_picture_label_template",
		},
		"broken style anchor dropped template": {
			`"style_anchor_dropped_template": "风格锁参考图 #{index}"`, `"style_anchor_dropped_template": "风格锁参考图"`,
			"style_anchor_dropped_template",
		},
		"broken skipped template": {
			`没有附上：{handles}。它们`, `没有附上：。它们`,
			"skipped_template",
		},
		"negative minimum edge": {
			`"minimum_edge_pixels": 33`, `"minimum_edge_pixels": -1`,
			"invalid_picture",
		},
		"empty unnamed picture label": {
			`"unnamed_picture_label": "图片"`, `"unnamed_picture_label": ""`,
			"unnamed_picture_label",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(string(source), mutate.from) {
				t.Fatalf("fixture text missing: %s", mutate.from)
			}
			changed := bytes.Replace(source, []byte(mutate.from), []byte(mutate.to), 1)
			_, err := catalog.Load(bytes.NewReader(changed))
			if err == nil || !strings.Contains(err.Error(), mutate.want) {
				t.Fatalf("error = %v; want one naming %q", err, mutate.want)
			}
		})
	}
}

// #1317: vision_derivative.maximum_pixels also bounds inspect_image's region
// view and the contact sheet, where zero would mean no limit, so a Catalog that
// omits it or sets it to zero does not load.
func TestCatalogRequiresAPositiveVisionDerivativePixelLimit(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	const declared = `"maximum_pixels": 100000000,`
	if bytes.Count(source, []byte(declared)) != 1 {
		t.Fatalf("fixture text is not unique: %s", declared)
	}
	for name, to := range map[string]string{"omitted": "", "zero": `"maximum_pixels": 0,`} {
		changed := bytes.Replace(source, []byte(declared), []byte(to), 1)
		if _, err := catalog.Load(bytes.NewReader(changed)); err == nil || !strings.Contains(err.Error(), "vision_derivative") {
			t.Fatalf("%s: error = %v", name, err)
		}
	}
}

// A Catalog without context.vision keeps loading and keeps the legacy keys.
func TestCatalogWithoutVisionBudgetStaysValid(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	start := bytes.Index(source, []byte(`        "vision": {`))
	if start < 0 {
		t.Fatal("vision block missing")
	}
	end := bytes.Index(source[start:], []byte(`        "user_image_label_template"`))
	if end < 0 {
		t.Fatal("vision block end missing")
	}
	changed := append([]byte(nil), source[:start]...)
	changed = append(changed, source[start+end:]...)
	product, err := catalog.Load(bytes.NewReader(changed))
	if err != nil {
		t.Fatalf("legacy catalog: %v", err)
	}
	if product.Application().Chat.Context.Vision != nil {
		t.Fatal("removed vision block still reads as declared")
	}
	if product.Application().Chat.Context.ImageDetail == "" {
		t.Fatal("legacy image_detail must stay declared")
	}
}

// #522: the bounds of a picture worth sending and the notes about a refused one
// are Schema values, and the default Catalog declares them in both languages.
func TestDefaultCatalogDeclaresInvalidPicturePolicy(t *testing.T) {
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := loaded.Application()
	policy := application.Chat.Context.Vision.InvalidPicture
	// 33: an upstream's refusal reads "must be larger than 32" for an edge of 1.
	if policy.MinimumEdgePixels != 33 || policy.MaximumAspectRatio <= 1 || policy.MaximumExcluded <= 0 ||
		!strings.Contains(policy.SkippedTemplate, "{handles}") {
		t.Fatalf("invalid_picture = %+v", policy)
	}
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	for name, note := range map[string]string{
		"invalid_image_note":        application.Chat.Agent.InvalidImageNote,
		"invalid_image_unsure_note": application.Chat.Agent.InvalidImageUnsureNote,
		"images_unsupported_note":   application.Chat.Agent.ImagesUnsupportedNote,
	} {
		if note == "" {
			t.Fatalf("agent.%s is not declared", name)
		}
		if english := texts.Text("en", note); english == note || strings.ContainsAny(english, "，。「」") {
			t.Fatalf("agent.%s has no English text: %q", name, english)
		}
	}
}
