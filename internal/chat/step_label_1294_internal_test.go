package chat

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

var identifier1294 = regexp.MustCompile(`[A-Za-z0-9]+_[A-Za-z0-9_]+`)

// #1294: the notice names the failed step as the page does, whatever failed,
// also for the tool names a checkpoint of an earlier version holds.
func TestCardFailureNoticeNamesThePublicStep_1294(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	orchestrator := &Orchestrator{schema: application.Chat, texts: texts, capabilities: application.Capabilities}
	tools := map[string]catalog.ChatToolSchema{}
	for _, tool := range application.Chat.Tools {
		tools[tool.Name] = tool
	}
	unnamed := map[string]string{"": "对话中的一项操作", "en": "an action in this chat"}
	for _, test := range []struct{ tool, arguments, chinese, english string }{
		{"create_model_3d", `{}`, "文生3D", "Text to 3D"},
		{"retexture_model", `{}`, "换贴图", "Retexture"},
		{"process_model", `{"step":"rigging"}`, "绑骨", "Rigging"},
		{"analyze_model", `{"step":"rig-check"}`, "绑骨检查", "Rig check"},
		// The step is not known: never the tool's first capability.
		{"process_model", `{"step":"nonsense"}`, unnamed[""], unnamed["en"]},
		{"process_model", `[`, unnamed[""], unnamed["en"]},
		{"set_params", `{}`, unnamed[""], unnamed["en"]},
		{"mcp__server__tool", `{}`, unnamed[""], unnamed["en"]},
	} {
		step := failedStepName(tools[test.tool], agents.ToolCall{Name: test.tool, Arguments: json.RawMessage(test.arguments)})
		for locale, want := range map[string]string{"": test.chinese, "en": test.english} {
			ctx := catalog.WithLocale(context.Background(), locale)
			frame := texts.Text(locale, application.Chat.Presentation.Messages.CardFailureNotice)
			if got := orchestrator.cardFailureNotice(ctx, []string{step}); got != strings.ReplaceAll(frame, "{step}", want) {
				t.Errorf("%s %s %q: notice = %q, want the step %q", test.tool, test.arguments, locale, got, want)
			}
		}
	}

	// Every capability reads as the page's own localized name.
	for _, capability := range application.Capabilities {
		want := application.Localization.Bundles["en"].Fields["capabilities[id="+string(capability.ID)+"].label_cn"]
		if got := orchestrator.stepLabel(catalog.WithLocale(context.Background(), "en"), string(capability.ID)); want == "" || got != want {
			t.Errorf("%s = %q, want %q", capability.ID, got, want)
		}
	}

	var names []string
	for _, tool := range application.Chat.Tools {
		names = append(names, tool.Name)
	}
	for _, tool := range application.Chat.AgentTools {
		names = append(names, tool.Name)
	}
	for _, locale := range []string{"", "en"} {
		ctx := catalog.WithLocale(context.Background(), locale)
		for _, name := range names {
			if got := orchestrator.cardFailureNotice(ctx, []string{name}); got == "" || strings.Contains(got, name) || identifier1294.MatchString(got) {
				t.Errorf("%s %q: notice = %q", name, locale, got)
			}
		}
		// Two steps without a public name are told once.
		if got := orchestrator.cardFailureNotice(ctx, []string{"set_params", "ask_choice"}); strings.Count(got, unnamed[locale]) != 1 {
			t.Errorf("notice = %q", got)
		}
	}

	// A custom Catalog without the message or the names still shows no identifier.
	bare := &Orchestrator{schema: application.Chat}
	if got := bare.cardFailureNotice(context.Background(), names); got == "" || identifier1294.MatchString(got) {
		t.Errorf("notice without names = %q", got)
	}
}
