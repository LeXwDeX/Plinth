package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1413: a Task stopped after its submission says in both languages that the
// provider may still charge, in the one detail the cards, the task center, the
// task detail, the conversation and the external MCP show.
func TestCanceledAfterSubmitSaysItMayBeCharged1413(t *testing.T) {
	t.Parallel()
	const reason = "failure.reason.canceled_by_user_may_charge"
	server, application, _ := localizedTestServer(t)
	stopped := generation.Task{ID: "task-1", State: generation.TaskCanceled, Failure: &generation.Failure{
		Class: generation.FailureRejected, SafeDetail: "internal", Reason: reason,
	}}
	for locale, phrase := range map[string]string{"": "供应商可能仍会计费", "en": "may still charge"} {
		detail := server.publicTaskFailure(locale, stopped).Detail
		if !strings.Contains(detail, phrase) {
			t.Errorf("%q detail = %q", locale, detail)
		}
		if view, _ := server.mcpTaskView(locale, stopped); view.Failure == nil || view.Failure.Detail != detail {
			t.Errorf("%q mcp view = %+v", locale, view.Failure)
		}
		// #1444: the advice is the same text the Agent reads, in the client's language.
		if view, _ := server.mcpTaskView(locale, stopped); view.Failure.Category != "canceled_by_user" ||
			!strings.Contains(view.Failure.Advice, map[string]string{"": "供应商可能已扣费", "en": "may have charged"}[locale]) {
			t.Errorf("%q mcp advice = %+v", locale, view.Failure)
		}
		if text := generationtool.PublicTaskFailureText(application.Chat, "", stopped,
			func(key string) string { return server.messageIn(locale, key) },
			func(text string) string { return server.localizedText(locale, text) }); text != detail {
			t.Errorf("%q conversation text = %q, want %q", locale, text, detail)
		}
	}
	// The status block declares every category a result can carry (#1444): a client
	// that validates structured results refuses any other.
	var block struct {
		Properties struct {
			Failure struct {
				Properties struct {
					Category struct{ Enum []string }
				}
			}
		}
	}
	if err := json.Unmarshal(application.MCPPublic.StatusBlock.Schema, &block); err != nil {
		t.Fatal(err)
	}
	if _, attribution := server.mcpTaskView("", stopped); !slices.Contains(block.Properties.Failure.Properties.Category.Enum, attribution.Category) {
		t.Errorf("category %q is not in %v", attribution.Category, block.Properties.Failure.Properties.Category.Enum)
	}
	// A custom Catalog without the new text keeps the plain sentence instead of
	// reading as an upstream refusal.
	plain := application.Content.Messages[generation.FailureReasonCanceledByUser]
	message := func(key string) string {
		if key == reason {
			return ""
		}
		return application.Content.Messages[key]
	}
	if text := generationtool.PublicFailureText(application.Chat, stopped.Failure, message, nil); plain == "" || text != plain {
		t.Errorf("without the text = %q, want %q", text, plain)
	}
}
