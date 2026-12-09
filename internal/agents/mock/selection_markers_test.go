package mock

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// TestSelectionMarkersMatchTheCatalog locks the Schema wording that currentSelection relies on
// (#1038): the marker names the selection block and nothing else, the item lines follow the
// marker's line directly, and the frames cut off before the marker is looked for are the
// Schema's own markers. A Catalog change that breaks any of these fails here instead of
// silently sending the mock Agent to the wrong block.
func TestSelectionMarkersMatchTheCatalog(t *testing.T) {
	var document any
	if err := json.Unmarshal(catalog.DefaultDocument(), &document); err != nil {
		t.Fatal(err)
	}
	var holders []string
	var walk func(path string, node any)
	walk = func(path string, node any) {
		switch value := node.(type) {
		case map[string]any:
			for key, child := range value {
				walk(path+"."+key, child)
			}
		case []any:
			for _, child := range value {
				walk(path+"[]", child)
			}
		case string:
			for range strings.Count(value, selectionMarker) {
				holders = append(holders, path)
			}
		}
	}
	walk("", document)
	if len(holders) != 1 || holders[0] != ".application.chat.context.selection_template" {
		t.Fatalf("%q must appear once, in selection_template; found in %v", selectionMarker, holders)
	}

	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chat := product.Application().Chat
	block := chat.Context.SelectionTemplate
	// {items} closes the marker's line, so each rendered item is a line right below it.
	afterMarker := block[strings.Index(block, selectionMarker):]
	if items := strings.Index(afterMarker, "{items}"); items < 0 || strings.Contains(afterMarker[:items], "\n") {
		t.Fatalf("selection_template must put {items} on the marker's line: %q", block)
	}
	if !strings.HasPrefix(chat.Context.SelectionItemTemplate, "\n- {handle}") {
		t.Fatalf("selection_item_template must render one \"- @handle\" line: %q", chat.Context.SelectionItemTemplate)
	}
	// An item stays one line, details included: a line break inside it would end the list there
	// and drop every item after it.
	for name, template := range map[string]string{
		"selection_item_template":    strings.TrimPrefix(chat.Context.SelectionItemTemplate, "\n"),
		"selection_task_template":    chat.Context.SelectionTaskTemplate,
		"selection_capture_template": chat.Context.SelectionCaptureTemplate,
		"selection_canvas_template":  chat.Context.SelectionCanvasTemplate,
		"canvas_layout_template":     chat.Context.CanvasLayoutTemplate,
		"canvas_layers_template":     chat.Context.CanvasLayersTemplate,
	} {
		if strings.Contains(template, "\n") {
			t.Fatalf("%s must not break the item's line: %q", name, template)
		}
	}
	if chat.Preferences.OpenMarker != preferencesOpenMarker {
		t.Fatalf("preferences open_marker = %q, mock cuts at %q", chat.Preferences.OpenMarker, preferencesOpenMarker)
	}
	if chat.Context.SessionNotesOpenMarker != sessionNotesOpenMarker {
		t.Fatalf("session_notes_open_marker = %q, mock cuts at %q", chat.Context.SessionNotesOpenMarker, sessionNotesOpenMarker)
	}
	// selectionItemPattern and the handle patterns spell the Schema's handle prefixes; a renamed
	// prefix would end the item list at its first line.
	if prefixes := chat.Context.HandlePrefixes; prefixes["image"] != "@img" || prefixes["model"] != "@model" || len(prefixes) != 2 {
		t.Fatalf("handle_prefixes = %v, mock matches @img and @model", prefixes)
	}
}
