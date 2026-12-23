package catalog_test

import (
	"strings"
	"testing"
)

// #832: every card that waits for the person's answer ends the reply, so the
// Agent-facing text that comes with the card is conditional, not an order to
// write a closing sentence: no repeating what was written, no options listed
// again, one or two sentences on what the round's other calls returned, and a
// sentence asking for the choice only when nothing was written at all. Telling
// the model to add nothing after text it had written was wrong: the card shares
// a round with other calls, or the turn woke after a wait, exactly where the
// model has results to report.
func TestCardInstructionsAreConditionalOnTextAlreadyWritten_832(t *testing.T) {
	app := loadApplication856(t)
	const conditional = "do not repeat what you already wrote and do not list the card's options again; if other calls of this round returned results or failed, say so in a sentence or two; only if you wrote nothing at all"
	const oldWording = "End your reply with one short sentence"
	const stopAndAddNothing = "stop there and add nothing"
	checked := 0
	for _, tool := range app.Chat.Tools {
		if tool.Processing == nil || tool.Processing.Choice == nil {
			continue
		}
		choice := tool.Processing.Choice
		containsAll856(t, tool.Name+" choice.content", choice.Content, conditional, "never by offering_id", "Do not call this tool again")
		containsNone856(t, tool.Name+" choice.content", choice.Content, oldWording, stopAndAddNothing)
		checked++
		if choice.SourceProviderContent == "" {
			continue
		}
		containsAll856(t, tool.Name+" source_provider_content", choice.SourceProviderContent, conditional, "telling the person why")
		containsNone856(t, tool.Name+" source_provider_content", choice.SourceProviderContent, oldWording, stopAndAddNothing)
	}
	if checked == 0 {
		t.Fatal("no tool declares a processing choice card")
	}
}

// #810: the line the server writes at the end of a reply that generated
// something is declared in the Schema (zh and en), and a Schema that declares
// it incompletely is invalid: the note without its basis texts would leave a
// reply with a hole in the sentence.
func TestModelUsedNoteIsDeclaredAndValidated_810(t *testing.T) {
	t.Parallel()
	app := loadApplication856(t)
	messages := app.Chat.Presentation.Messages
	containsAll856(t, "model_used_note", messages.ModelUsedNote, "{models}")
	containsAll856(t, "model_used_item", messages.ModelUsedItem, "{model}", "{basis}")
	containsAll856(t, "model_used_basis_profile", messages.ModelUsedBasisProfile, "{profile}")
	containsAll856(t, "model_used_basis_inferred", messages.ModelUsedBasisInferred, "{profile}")
	english := app.Localization.Bundles["en"].Fields
	containsAll856(t, "English model_used_note", english["chat.presentation.messages.model_used_note"], "{models}")
	containsAll856(t, "English model_used_item", english["chat.presentation.messages.model_used_item"], "{model}", "{basis}")
	containsAll856(t, "English model_used_basis_profile", english["chat.presentation.messages.model_used_basis_profile"], "{profile}")
	for name, change := range map[string]func(messages map[string]any){
		"no basis text":       func(messages map[string]any) { delete(messages, "model_used_basis_default") },
		"no models":           func(messages map[string]any) { messages["model_used_note"] = "本次使用的模型。" },
		"an unknown field":    func(messages map[string]any) { messages["model_used_item"] = "{model}（{basis}，{reason}）" },
		"a profile-less text": func(messages map[string]any) { messages["model_used_basis_profile"] = "按用途推荐" },
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadMutatedCatalog(t, func(document map[string]any) {
				chat := document["application"].(map[string]any)["chat"].(map[string]any)
				change(chat["presentation"].(map[string]any)["messages"].(map[string]any))
			})
			if err == nil || !strings.Contains(err.Error(), "model_used") {
				t.Fatalf("error = %v, want one about model_used", err)
			}
		})
	}
}
