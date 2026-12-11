package catalog_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// #1149: a picture plus "split into parts" (any language, e.g. Chinese 拆件) is ambiguous (2D element parts or 3D). The Agent
// asks once, with one next_step card, before it writes a brief or calls any
// tool. The rule lives once, in the ask_choice description: the system prompt
// is at its character ceiling (#407) and tool-specific card rules belong with
// the tool (#873). It keeps the 3D repair path and scene-picture splitting out.
func TestAskChoiceAsksOnceWhenPartsAre2DOr3D_1149(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := product.Application()
	ask := askChoiceDescription(t, app)
	if count := strings.Count(ask, "asks to split it into parts"); count != 1 {
		t.Fatalf("the ask_choice description states the parts rule %d times, want once", count)
	}
	for _, want := range []string{
		"exactly one next_step card and nothing else", "write no production brief and call no other tool",
		"id parts2d, label \"2D element parts\" with no step", "id parts3d, label \"Build parts in 3D\"",
		// The English base carries no Chinese literal (#1165): the labels follow the person's language.
		"in any language, e.g. \"split into parts\", \"take apart\"", "in the person's language",
		"step tool create_model_3d_from_image and capability image-to-3d",
		// The 3D option does not promise parts it does not deliver in one step.
		"splitting that model into parts is a later step",
		// The five cases that never ask.
		"3D model or an @model handle", "repairs of a 3D result go ahead unasked",
		"already says 2D, layers, transparent, 3D, model or print", "several separate objects", "scene-picture splitting",
		// "take apart" on a multi-panel overview or view sheet means cutting panels.
		"multi-panel cutting",
		// A 2D-only scope cannot open a card whose parts3d step it cannot run.
		"this turn offers only one of the two routes",
	} {
		if !strings.Contains(ask, want) {
			t.Errorf("the ask_choice description lacks %q", want)
		}
	}
	// The description is the English base that the en locale serves: no Chinese literal (#1165).
	// CJK punctuation (「」、。), compatibility ideographs and fullwidth forms (（），) count too,
	// the same ranges as the catalog's own Chinese-text check (localization.go).
	if han := regexp.MustCompile(`[\x{3000}-\x{303f}\x{3400}-\x{9fff}\x{f900}-\x{faff}\x{ff00}-\x{ffef}]`).FindString(ask); han != "" {
		t.Errorf("the ask_choice description carries Chinese text %q", han)
	}
	// The rule is not repeated in the system prompt, which stays under its ceiling.
	if prompt := app.Chat.Agent.SystemPrompt; strings.Contains(prompt, "parts2d") || strings.Contains(prompt, "拆件") {
		t.Errorf("the system prompt repeats the parts rule, which lives in the ask_choice description")
	}
}

// #1149: the 2D parts craft brief has no workspace domain (a 3D stage turn gets
// it too), names the preferred model and the bulk background removal, and the
// Offerings it names exist and are enabled.
func TestShipped2DPartsCraftBriefIsDomainFreeAndNamesRealServices_1149(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, prompt := range product.Application().Chat.Agent.CraftPrompts {
		if prompt.ID != "image2d_parts" {
			continue
		}
		found++
		if prompt.WhenDomain != "" {
			t.Errorf("image2d_parts has when_domain %q, want none", prompt.WhenDomain)
		}
		if len(prompt.WhenBriefAny) != 0 {
			t.Errorf("image2d_parts has when_brief_any %v, want none", prompt.WhenBriefAny)
		}
		for _, tool := range []string{"refine_image", "remove_background"} {
			listed := false
			for _, name := range prompt.WhenToolsAny {
				listed = listed || name == tool
			}
			if !listed {
				t.Errorf("image2d_parts is not gated on %s", tool)
			}
		}
		for _, want := range []string{
			// Every auto turn carries the brief, so it says when it applies: not
			// before the route is settled, not for the 3D route or a 3D model.
			"【2D 元素拆件】", "仅用于已定 2D 的拆件",
			"列部件清单", "免费、不出图",
			"每个部件一次 refine_image", "参考图用原图", "gemini-nano-banana-3", "纯色底", "只画该部件",
			"写明出几张图、用哪个模型", "不可用时先告诉用户再换",
			"一次 remove_background 批量去背景", "reference_handles 传各部件图", "超出分批",
			"image_transparent", "inspect_image",
			"如实写“仍是纯色底”", "不说成已透明", "只列清单",
		} {
			if !strings.Contains(prompt.Text, want) {
				t.Errorf("image2d_parts lacks %q", want)
			}
		}
	}
	if found != 1 {
		t.Fatalf("image2d_parts appears %d times, want once", found)
	}
	for _, id := range []string{
		"gemini/gemini-nano-banana-3/image-to-image",
		"matting/default/background-removal",
	} {
		offering, ok := product.Get(schemacontract.OfferingID(id))
		if !ok || !offering.Enabled {
			t.Errorf("the craft brief relies on %s, found=%v enabled=%v", id, ok, offering.Enabled)
		}
	}
}
