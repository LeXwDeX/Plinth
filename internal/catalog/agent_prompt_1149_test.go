package catalog_test

import (
	"encoding/json"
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
// it too), names the preferred model, asks for a transparent background in one
// step (#1150) with the bulk background removal as the fallback, and the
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
			"每个部件一次 refine_image", "参考图用原图", "只画该部件",
			// #1150: the model draws the transparent part itself; the prompt names no
			// background. #1315: each call passes the background and the announced
			// model itself, so nothing stays on for later pictures; 2K by default.
			"background=transparent，", "prompt 不提背景",
			"model=gemini-nano-banana-3", "默认 2K，要 4K 先 set_params",
			"写明张数和模型", "不可用先告诉用户再换",
			"无透明参数（画纯色底）或结果不透明才一次 remove_background 批量去背景",
			// Without handles the tool takes the picture selected on the board.
			"reference_handles 传它们", "20 张一批",
			"image_transparent", "inspect_image",
			"如实写“仍是纯色底”，不称已透明", "只列清单",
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

// #1202: with the default chat model the rule in the ask_choice description
// alone was missed in 4 of 10 samples: three went straight to refine_image and
// submitted 9 to 18 paid tasks. The tool the model reaches for now points at
// the card before anything else, and the parts3d option names its step.
func TestToolsPointAtThePartsCardBeforeTheyRun_1202(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := product.Application()
	descriptions := map[string]string{}
	for _, tool := range app.Chat.Tools {
		descriptions[tool.Name] = tool.Description
	}
	parameters := ""
	for _, tool := range app.Chat.AgentTools {
		descriptions[tool.Name] = tool.Description
		if tool.Name == "ask_choice" {
			encoded, err := json.Marshal(tool.Parameters)
			if err != nil {
				t.Fatal(err)
			}
			parameters = string(encoded)
		}
	}
	if !strings.Contains(parameters, `The parts3d option always carries {\"tool\": \"create_model_3d_from_image\", \"capability\": \"image-to-3d\"}`) {
		t.Error("the step parameter of ask_choice does not name the parts3d step")
	}
	// The server refuses a card whose step names a free tool, and parts2d runs nothing paid.
	for _, want := range []string{"Required on every option that runs a paid generation or processing step",
		"the parts2d option carries no step", "a free tool such as crop_image_regions included",
		"Omit it too for create_three_view, plan_model_processing and analyze_model", "only a clear_operation action brings back",
		// The answer turn's scope goes by the tool's PAID_TASK effect, not by its price.
		"remove_background, convert_model_format and process_model are not such free tools: name them even when the step costs 0 credits"} {
		if !strings.Contains(parameters, want) {
			t.Errorf("the step parameter of ask_choice lacks %q", want)
		}
	}
	refine := descriptions["refine_image"]
	check := strings.Index(refine, "do not call this tool in that reply")
	if check < 0 || check > strings.Index(refine, "The model comes from") {
		t.Error("refine_image does not state the parts check before its other rules")
	}
	for _, want := range []string{"has not said 2D or 3D", "ask_choice with the parts2d and parts3d options",
		"Draw the parts only after they pick 2D, or when they already said 2D, layers or transparent",
		// A 2D-only turn, a scene picture or a multi-panel sheet never gets the card.
		"or when one of those listed cases applies"} {
		if !strings.Contains(refine, want) {
			t.Errorf("refine_image lacks %q", want)
		}
	}
	for _, want := range []string{"open the ask_choice card first and inspect after they pick",
		"in the cases the ask_choice description lists that never ask, inspect right away"} {
		if !strings.Contains(descriptions["inspect_image"], want) {
			t.Errorf("inspect_image lacks %q", want)
		}
	}
	// #753: the board check stands before the other rules of the paid 3D step.
	model := descriptions["create_model_3d_from_image"]
	board := strings.Index(model, "call view_canvas once before this tool")
	if board < 0 || board > strings.Index(model, "Without references") {
		t.Error("create_model_3d_from_image does not state the board check first")
	}
	// A named picture is not replaced by a newer board layer, as view_canvas says.
	// A bare "this one" names nothing, the wording of the canvas_layers context line: that is the #753 case.
	// A description of a board picture still needs the look: only view_canvas gives its handle.
	// #1264: a card answered about something else (2D or 3D) names no picture either.
	for _, want := range []string{"the person has not said which picture to use",
		`only "this one" or "it", a description of a picture on the board, or a card choice other than a picture, such as 2D or 3D, does not say`,
		"a handle, a clear description of a picture of the conversation, or the picture just picked on a choice card does",
		"even when the conversation already has a picture"} {
		if !strings.Contains(model, want) {
			t.Errorf("create_model_3d_from_image lacks %q", want)
		}
	}
}

// #753: the board check in create_model_3d_from_image alone came too late. In 4
// of 10 samples the model never looked at a board with a newer picture: it had
// already picked the old conversation picture while writing the brief or
// inspecting it. Both tools it reaches for first now state the check before
// their other rules, under the same condition as the 3D step.
func TestEarlierToolsStateTheBoardCheckFirst_753(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := product.Application()
	descriptions := map[string]string{}
	for _, tool := range app.Chat.Tools {
		descriptions[tool.Name] = tool.Description
	}
	for _, tool := range app.Chat.AgentTools {
		descriptions[tool.Name] = tool.Description
	}
	for _, check := range []struct {
		tool, scope, call, next string
	}{
		// A result the Agent just drew is not a picture to look for on the board.
		{"inspect_image", "for a picture to work from (not a result you just generated)",
			"call view_canvas once in this reply before inspecting", "Pass an image handle"},
		// A request that needs no picture (text to 3D) gets no look at the board.
		{"update_production_brief", "when the request works from an existing picture",
			"call view_canvas once in this reply before writing the brief", "Before 2D or 3D work"},
	} {
		description, found := descriptions[check.tool]
		if !found {
			t.Errorf("the catalog declares no tool %s", check.tool)
			continue
		}
		next := strings.Index(description, check.next)
		if next < 0 {
			t.Errorf("%s lacks %q, the start of its other rules", check.tool, check.next)
			continue
		}
		for _, want := range []string{check.scope,
			"this turn carries no attached or selected picture", "the person has not said which picture to use",
			// #1264: a card answered about something else (2D or 3D) names no picture.
			`only "this one" or "it", a description of a picture on the board, or a card choice other than a picture, such as 2D or 3D, does not say`,
			"a handle, a clear description of a picture of the conversation, or the picture just picked on a choice card does",
			"the context says the board holds layers the conversation does not have", check.call,
			"the picture they mean may be the newer board layer", "Otherwise go on as usual without this check"} {
			if index := strings.Index(description, want); index < 0 || index > next {
				t.Errorf("%s does not state %q before its other rules", check.tool, want)
			}
		}
	}
	// Both first checks of inspect_image stand side by side: the parts card comes first, it is the only call of its reply.
	inspect := descriptions["inspect_image"]
	parts := strings.Index(inspect, "Not before the parts card")
	if parts < 0 || parts > strings.Index(inspect, "Not before the board check either") {
		t.Error("inspect_image does not state the parts card before the board check")
	}
}
