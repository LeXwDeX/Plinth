package chat_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #1471: a session that locked or picked Meshy's Nano Banana Pro or Nano
// Banana 2, by any of the names the tools take, runs its next turn on Nano
// Banana 3. The Offerings are gone from the Catalog; the retirement entries
// still know their ids, so a lock on one step shape stays on that shape.
func TestStartTurnMovesTheRemovedNanoBananaModels1471(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const successor = "nano-banana-3"
	names := map[string]string{"nano-banana-pro": "Nano Banana Pro (高质量)", "nano-banana-2": "Nano Banana 2 (新版)"}
	for model, name := range names {
		for lock, want := range map[string]string{
			model: successor, "meshy/" + model: successor,
			"meshy/" + model + "/text-to-image":  "meshy/nano-banana-3/text-to-image",
			"meshy/" + model + "/image-to-image": "meshy/nano-banana-3/image-to-image",
		} {
			repository := newMemoryChatRepository()
			service := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
				config.RetiredModels = product.RetiredModelSuccessors()
			})
			session := lockedSession(t, service, "", lock)
			turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "image", AIModel: model,
				DomainModels: map[string]string{"image": model}})
			if turn.Options.ExplicitModelImage != want || turn.Options.AIModel != successor || turn.Options.DomainModels["image"] != successor {
				t.Errorf("%s: lock %q, pick %q, picks %v", lock, turn.Options.ExplicitModelImage, turn.Options.AIModel, turn.Options.DomainModels)
			}
			if switches := turn.Options.RetiredModels; len(switches) != 1 || switches[0].FromName != name || switches[0].ToName != "Nano Banana 3 (Meshy)" {
				t.Errorf("%s: recorded switches = %+v", lock, switches)
			}
			requireLocksStored(t, service, session.ID, "", lock)
			models, retired, err := service.SessionModels(context.Background(), "owner-a", session.ID)
			if err != nil || models["image"] != successor || retired["image"] != model {
				t.Errorf("%s: session models %v, retired %v, %v", lock, models, retired, err)
			}
		}
	}
}
