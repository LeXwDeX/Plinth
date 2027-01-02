package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1405: a spelling a copied tool note is found by must have text on both sides
// of its one {tools}, or it would remove ordinary words of a reply.
func TestToolCallNoteEchoesNeedTextAroundTheToolNames_1405(t *testing.T) {
	t.Parallel()
	validate := func(change func(*catalog.ApplicationSchema)) error {
		loaded, err := catalog.LoadDefault()
		if err != nil {
			t.Fatal(err)
		}
		app := loaded.Application()
		change(&app)
		return catalog.ValidateApplicationSchema(app)
	}
	for _, echo := range []string{"", "no names", "{tools}", "calls: {tools}", "{tools}]", "[{tools}, {tools}]"} {
		if err := validate(func(app *catalog.ApplicationSchema) {
			app.Chat.Context.ToolCallNoteEchoes = []string{echo}
		}); err == nil || !strings.Contains(err.Error(), "tool_call_note_echoes") {
			t.Errorf("echo %q: err = %v", echo, err)
		}
	}
	if err := validate(func(app *catalog.ApplicationSchema) {
		context := &app.Chat.Context
		context.ToolCallNoteEchoes, context.ToolCallClaimNote, context.WordlessReply = nil, "", ""
		app.Chat.Presentation.Messages.ToolCallNotStarted = ""
		for _, bundle := range app.Localization.Bundles {
			delete(bundle.Fields, "chat.presentation.messages.tool_call_not_started")
		}
	}); err != nil {
		t.Errorf("a Catalog without the new texts is refused: %v", err)
	}
}
