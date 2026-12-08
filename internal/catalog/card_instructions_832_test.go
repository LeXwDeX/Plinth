package catalog_test

import "testing"

// #832: every card that waits for the person's answer ends the reply, so the
// Agent-facing text that comes with the card is a condition, not an order to
// write a closing sentence: text already written stops at the card, a reply
// with no text gets one short sentence. The old unconditional wording made the
// model write a second round after the card.
func TestCardInstructionsAreConditionalOnTextAlreadyWritten_832(t *testing.T) {
	app := loadApplication856(t)
	const conditional = "if you already wrote text in this reply, stop there and add nothing; only if you wrote none"
	const oldWording = "End your reply with one short sentence"
	checked := 0
	for _, tool := range app.Chat.Tools {
		if tool.Processing == nil || tool.Processing.Choice == nil {
			continue
		}
		choice := tool.Processing.Choice
		containsAll856(t, tool.Name+" choice.content", choice.Content, conditional, "never by offering_id", "Do not call this tool again")
		containsNone856(t, tool.Name+" choice.content", choice.Content, oldWording)
		checked++
		if choice.SourceProviderContent == "" {
			continue
		}
		containsAll856(t, tool.Name+" source_provider_content", choice.SourceProviderContent, conditional, "telling the person why")
		containsNone856(t, tool.Name+" source_provider_content", choice.SourceProviderContent, oldWording)
	}
	if checked == 0 {
		t.Fatal("no tool declares a processing choice card")
	}
	messages := app.Chat.Presentation.Messages
	containsAll856(t, "model_choice_card", messages.ModelChoiceCard,
		"本回复已写过文字就在卡处停笔、不再补", "没写过才用一句话", "不要再用 ask_choice 问同一件事")
	english := app.Localization.Bundles["en"].Fields["chat.presentation.messages.model_choice_card"]
	containsAll856(t, "English model_choice_card", english,
		"if you already wrote text in this reply, stop there and add nothing; only if you wrote none",
		"do not open ask_choice for the same question")
}
