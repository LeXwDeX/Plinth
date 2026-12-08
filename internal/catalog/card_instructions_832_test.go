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
	messages := app.Chat.Presentation.Messages
	containsAll856(t, "model_choice_card", messages.ModelChoiceCard,
		"不重复已写的话、不把卡上的选项再列一遍", "本轮其他调用有结果或失败时用一两句说明", "一个字都没写过才用一句话", "不要再用 ask_choice 问同一件事")
	english := app.Localization.Bundles["en"].Fields["chat.presentation.messages.model_choice_card"]
	containsAll856(t, "English model_choice_card", english,
		"do not repeat what you already wrote and do not list the card's options again; if other calls of this round returned results or failed, say so in a sentence or two; only if you wrote nothing at all",
		"do not open ask_choice for the same question")
	containsNone856(t, "model_choice_card", messages.ModelChoiceCard, "停笔、不再补")
	containsNone856(t, "English model_choice_card", english, stopAndAddNothing)
}

// The model card says by itself why it asks, in the Schema's words with the
// two placeholders the card fills (#832); the Schema is invalid without it.
func TestModelChoiceCardQuestionIsDeclaredAndValidated_832(t *testing.T) {
	app := loadApplication856(t)
	question := app.Chat.Presentation.Messages.ModelChoiceCardQuestion
	english := app.Localization.Bundles["en"].Fields["chat.presentation.messages.model_choice_card_question"]
	containsAll856(t, "model_choice_card_question", question, "{workspace}", "{recommended}")
	containsAll856(t, "English model_choice_card_question", english, "{workspace}", "{recommended}")
	for name, change := range map[string]func(messages map[string]any){
		"no question": func(messages map[string]any) { delete(messages, "model_choice_card_question") },
		"an unknown placeholder": func(messages map[string]any) {
			messages["model_choice_card_question"] = "推荐 {recommended}，档位 {profile}。"
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadMutatedCatalog(t, func(document map[string]any) {
				chat := document["application"].(map[string]any)["chat"].(map[string]any)
				change(chat["presentation"].(map[string]any)["messages"].(map[string]any))
			})
			if err == nil || !strings.Contains(err.Error(), "model_choice_card_question") {
				t.Fatalf("error = %v, want one about model_choice_card_question", err)
			}
		})
	}
}
