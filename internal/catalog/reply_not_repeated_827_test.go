package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #827: the Agent wrote its findings, opened a choice card, and wrote the
// findings again after the card's receipt. The shipped prompt tells it that
// what came before a tool call has been read, and ask_choice's own description
// says the card ends the reply and its options are not listed as text.
func TestShippedPromptsKeepAReplyFromBeingWrittenTwice_827(t *testing.T) {
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	chat := loaded.Application().Chat
	prompt := chat.Agent.SystemPrompt
	for _, want := range []string{"用户已看到", "不重写", "就到卡为止，卡前没写字才补一句"} {
		if strings.Count(prompt, want) != 1 {
			t.Fatalf("the system prompt has %q %d times, want once", want, strings.Count(prompt, want))
		}
	}
	for _, tool := range chat.AgentTools {
		if tool.Name != "ask_choice" {
			continue
		}
		for _, want := range []string{"the last thing in your reply", "do not write it again", "never list the card's options as text", "Only when you wrote nothing before the card"} {
			if !strings.Contains(tool.Description, want) {
				t.Fatalf("ask_choice description lacks %q", want)
			}
		}
		return
	}
	t.Fatal("the shipped Catalog declares no ask_choice tool")
}
