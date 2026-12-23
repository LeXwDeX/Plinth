package agenttools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
)

// #1202, #1361: the service gets both corrections in the turn's locale, and the
// declared kind keeps its own wording for the next turn.
func TestMissingStepCorrectionFollowsTheTurnsLocale_1202(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := product.Application()
	texts, err := catalog.NewTextLocalizer(app)
	if err != nil {
		t.Fatal(err)
	}
	var received, receivedModel string
	executor, err := New(Config{
		Params: agentparams.NewStore(), Generate: &fakeGenerate{}, Texts: texts,
		ChoiceKinds: app.Chat.Choice.Kinds,
		AskChoice: func(_ context.Context, _ chat.ToolCommand, kind catalog.ChatChoiceKindSchema, _ chat.AskChoiceArguments) (chat.ToolResult, error) {
			received, receivedModel = kind.Step.MissingStepCorrection, kind.Step.MissingModelCorrection
			return chat.ToolResult{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	english := app.Localization.Bundles["en"].Fields["chat.choice.kinds[id=next_step].step.missing_step_correction"]
	englishModel := app.Localization.Bundles["en"].Fields["chat.choice.kinds[id=next_step].step.missing_model_correction"]
	chinese, chineseModel := "", ""
	for _, kind := range app.Chat.Choice.Kinds {
		if kind.ID == "next_step" {
			chinese, chineseModel = kind.Step.MissingStepCorrection, kind.Step.MissingModelCorrection
		}
	}
	for _, tc := range []struct{ locale, want, wantModel string }{{"en", english, englishModel}, {"zh-CN", chinese, chineseModel}} {
		if _, err := executor.Execute(context.Background(), chat.ToolCommand{OwnerID: testOwner, SessionID: "s1",
			Options: chat.TurnOptions{Locale: tc.locale},
			Call: agents.ToolCall{ID: "call-1", Name: ToolAskChoice,
				Arguments: json.RawMessage(`{"kind":"next_step","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}`)}}, nil); err != nil {
			t.Fatal(err)
		}
		if tc.want == "" || received != tc.want {
			t.Fatalf("%s: correction = %q, want %q", tc.locale, received, tc.want)
		}
		if tc.wantModel == "" || receivedModel != tc.wantModel {
			t.Fatalf("%s: model correction = %q, want %q", tc.locale, receivedModel, tc.wantModel)
		}
	}
}
