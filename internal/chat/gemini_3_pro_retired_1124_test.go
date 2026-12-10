package chat_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #1124: Gemini 3 Pro Image was taken down and its Offerings removed from the
// Catalog (the #933 case). A session that locked it, or picked it, by the
// model_id or the "provider/model" pair that the picker and the tools use runs
// its next turn on Nano Banana 3, the turn records the switch for the
// generation step's note, and the person's own lock row stays untouched.
func TestStartTurnMovesAGemini3ProImageLockAndPickToNanoBanana3(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const successor = "gemini-nano-banana-3"
	for _, retired := range []string{"gemini-3-pro-image", "gemini/gemini-3-pro-image"} {
		t.Run(retired, func(t *testing.T) {
			service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
				config.RetiredModels = product.RetiredModelSuccessors()
			})
			session := lockedSession(t, service, "", retired)
			turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "image", AIModel: retired,
				DomainModels: map[string]string{"image": retired}})
			if turn.Options.ExplicitModelImage != successor || turn.Options.AIModel != successor || turn.Options.DomainModels["image"] != successor {
				t.Fatalf("frozen lock %q, pick %q, picks %v", turn.Options.ExplicitModelImage, turn.Options.AIModel, turn.Options.DomainModels)
			}
			want := []chat.RetiredModelSwitch{{Domain: "image", From: "gemini-3-pro-image", FromName: "Gemini 3 Pro (高质量)",
				To: successor, ToName: "Nano Banana 3 (最新)"}}
			if !reflect.DeepEqual(turn.Options.RetiredModels, want) {
				t.Fatalf("recorded switches = %+v", turn.Options.RetiredModels)
			}
			requireLocksStored(t, service, session.ID, "", retired)

			// A turn stored before the model went away keeps its pick as it was;
			// the session read reports the retired model by its model_id.
			repository := newMemoryChatRepository()
			before := newChatServiceWith(t, repository, func(*chat.ServiceConfig) {})
			old, err := before.CreateSession(context.Background(), "owner-a", "Owner", "Old")
			if err != nil {
				t.Fatal(err)
			}
			if stored := startedTurn(t, before, old.ID, chat.TurnOptions{CreativeDomain: "image", AIModel: retired}); stored.Options.AIModel != retired {
				t.Fatalf("the old turn stored %q", stored.Options.AIModel)
			}
			after := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
				config.RetiredModels = product.RetiredModelSuccessors()
			})
			models, retiredModels, err := after.SessionModels(context.Background(), "owner-a", old.ID)
			if err != nil || models["image"] != successor || retiredModels["image"] != "gemini-3-pro-image" {
				t.Fatalf("session models %v, retired %v, %v", models, retiredModels, err)
			}
		})
	}
	// Nano Banana 3 itself is current: nothing moves.
	service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
		config.RetiredModels = product.RetiredModelSuccessors()
	})
	session := lockedSession(t, service, "", successor)
	turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "image", AIModel: successor})
	if turn.Options.ExplicitModelImage != successor || turn.Options.AIModel != successor || len(turn.Options.RetiredModels) != 0 {
		t.Fatalf("a current model changed: lock %q pick %q %+v", turn.Options.ExplicitModelImage, turn.Options.AIModel, turn.Options.RetiredModels)
	}
}
