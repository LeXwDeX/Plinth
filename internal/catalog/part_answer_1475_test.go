package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// The texts of #1475, #1476 and #1473 ship in two languages with what they fill
// in; all are optional, and one that lost a placeholder is refused.
func TestShippedPartTexts_1475(t *testing.T) {
	app := shippedApplication(t)
	english := app.Localization.Bundles["en"]
	processing := app.Chat.Processing
	for key, test := range map[string]struct {
		text    string
		holders []string
	}{
		"chat.processing.part_confirmation":          {processing.PartConfirmation, []string{"{parts}", "{source}"}},
		"chat.processing.part_declined":              {processing.PartDeclined, []string{"{source}"}},
		"chat.processing.split_source_panel":         {processing.SplitSourcePanel, []string{"{parts}", "{source}", "asset_id"}},
		"chat.processing.first_part_only":            {processing.FirstPartOnly, []string{"{part}", "{source}"}},
		"chat.processing.merge_whole":                {processing.MergeWhole, []string{"{parts}", "{source}"}},
		"mcp_public.messages.source_part_required":   {app.MCPPublic.Messages.SourcePartRequired, []string{"{parts}", "source_asset_id"}},
		"mcp_public.messages.source_first_part_note": {app.MCPPublic.Messages.SourceFirstPartNote, []string{"{part}", "{parts}", "source_asset_id"}},
	} {
		for _, holder := range test.holders {
			if !strings.Contains(test.text, holder) || !strings.Contains(english.Fields[key], holder) {
				t.Errorf("%s lacks %s: %q / %q", key, holder, test.text, english.Fields[key])
			}
		}
	}
	for _, key := range []string{"error.model_parts_rigged", "error.model_parts_not_triangles", "error.model_parts_no_geometry"} {
		if app.Content.Messages[key] == "" || english.Messages[key] == "" {
			t.Errorf("no text for %s", key)
		}
	}
	for name, change := range map[string]func(*catalog.ApplicationSchema){
		"part_confirmation":      func(app *catalog.ApplicationSchema) { app.Chat.Processing.PartConfirmation = "{parts}" },
		"part_declined":          func(app *catalog.ApplicationSchema) { app.Chat.Processing.PartDeclined = "x" },
		"split_source_panel":     func(app *catalog.ApplicationSchema) { app.Chat.Processing.SplitSourcePanel = "{parts}" },
		"first_part_only":        func(app *catalog.ApplicationSchema) { app.Chat.Processing.FirstPartOnly = "{source}" },
		"merge_whole":            func(app *catalog.ApplicationSchema) { app.Chat.Processing.MergeWhole = "{source}" },
		"source_part_required":   func(app *catalog.ApplicationSchema) { app.MCPPublic.Messages.SourcePartRequired = "x" },
		"source_first_part_note": func(app *catalog.ApplicationSchema) { app.MCPPublic.Messages.SourceFirstPartNote = "x" },
		// #1479: a search for an empty word never ends.
		"model_step_words":      func(app *catalog.ApplicationSchema) { app.Chat.Processing.ModelStepWords = []string{"减面", ""} },
		"part_answer.all_words": func(app *catalog.ApplicationSchema) { app.Chat.Processing.PartAnswer.AllWords = []string{" "} },
		"seller_aliases.gemini": func(app *catalog.ApplicationSchema) {
			app.Chat.Processing.SellerAliases = map[string][]string{"gemini": {""}}
		},
	} {
		broken := app
		public := *app.MCPPublic
		broken.MCPPublic = &public
		change(&broken)
		if err := catalog.ValidateApplicationSchema(broken); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A Catalog written before these fields still loads.
	old := app
	old.Chat.Processing.PartConfirmation, old.Chat.Processing.PartDeclined, old.Chat.Processing.SplitSourcePanel, old.Chat.Processing.FirstPartOnly = "", "", "", ""
	old.Chat.Processing.PartAnswer, old.Chat.Processing.SellerAliases = catalog.ChatPartAnswerWords{}, nil
	old.MCPPublic.Messages.SourcePartRequired, old.MCPPublic.Messages.SourceFirstPartNote = "", ""
	old.Localization = nil
	if err := catalog.ValidateApplicationSchema(old); err != nil {
		t.Errorf("an older Catalog: %v", err)
	}
}
