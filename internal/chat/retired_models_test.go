package chat_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

var meshyRetired = []catalog.RetiredModelSuccessor{{
	ProviderID: "meshy", ModelID: "meshy-7", ModelName: "Meshy 7",
	SuccessorModelID: "meshy-7.5", SuccessorModelName: "Meshy 7.5",
}}

// gptImageRetired is the 2D entry of the shipped Schema (#224), the one a 2D
// lock can name.
var gptImageRetired = catalog.RetiredModelSuccessor{
	ProviderID: "openai", ModelID: "gpt-image-2.5-sunburst", ModelName: "GPT Image 2.5 Sunburst (OpenAI)",
	SuccessorModelID: "gpt-image-2.6-sunburst", SuccessorModelName: "GPT Image 2.6 Sunburst (OpenAI)",
}

// #329 follow-up C: a turn that names a retired model (an old tab, an API
// client) is moved to the successor on the server, for the domain in view and
// for the other domains, and the turn records the switch so its generation
// step can say so. The session then remembers the successor.
func TestStartTurnMovesRetiredModelsToTheirSuccessor(t *testing.T) {
	repository := newMemoryChatRepository()
	service := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
		config.RetiredModels = meshyRetired
	})
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "Retired")
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "hello",
		Options: chat.TurnOptions{CreativeDomain: "model-3d", AIModel: "meshy-7",
			DomainModels: map[string]string{"model-3d": "meshy-7", "image": "image-model"}}})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.GetTurn(ctx, "owner-a", session.ID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if turn.Options.AIModel != "meshy-7.5" || turn.Options.DomainModels["model-3d"] != "meshy-7.5" || turn.Options.DomainModels["image"] != "image-model" {
		t.Fatalf("stored models = %q %v", turn.Options.AIModel, turn.Options.DomainModels)
	}
	want := []chat.RetiredModelSwitch{{Domain: "model-3d", From: "meshy-7", FromName: "Meshy 7", To: "meshy-7.5", ToName: "Meshy 7.5"}}
	if !reflect.DeepEqual(turn.Options.RetiredModels, want) {
		t.Fatalf("recorded switches = %+v", turn.Options.RetiredModels)
	}
	models, retired, err := service.SessionModels(ctx, "owner-a", session.ID)
	if err != nil || models["model-3d"] != "meshy-7.5" || models["image"] != "image-model" || len(retired) != 1 || retired["model-3d"] != "meshy-7" {
		t.Fatalf("session models = %v, retired %v, %v", models, retired, err)
	}
}

// A turn stored before the model was retired keeps its frozen options, but
// the session's remembered pick is read as the successor.
func TestSessionModelsReadRetiredPicksAsTheirSuccessor(t *testing.T) {
	repository := newMemoryChatRepository()
	service := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
		config.RetiredModels = meshyRetired
	})
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "Old")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 7, 26, 9, 0, 0, 0, time.UTC)
	repository.turns["old"] = chat.Turn{OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: "old",
		Options:   chat.TurnOptions{CreativeDomain: "image", AIModel: "image-model", DomainModels: map[string]string{"model-3d": "meshy-7"}},
		CreatedAt: at, UpdatedAt: at}
	models, retired, err := service.SessionModels(ctx, "owner-a", session.ID)
	if err != nil || models["model-3d"] != "meshy-7.5" || models["image"] != "image-model" || len(retired) != 1 || retired["model-3d"] != "meshy-7" {
		t.Fatalf("session models = %v, retired %v, %v", models, retired, err)
	}
	if repository.turns["old"].Options.DomainModels["model-3d"] != "meshy-7" {
		t.Fatal("the frozen turn was rewritten")
	}
}

// lockedSession creates an owner-a session whose explicit 3D and 2D locks are
// the given ones (empty: no lock), written the way the person's pick writes
// them.
func lockedSession(t *testing.T, service *chat.Service, lock3D, lockImage string) chat.Session {
	t.Helper()
	ctx := context.Background()
	session, err := service.CreateSession(ctx, "owner-a", "Owner", "Locked")
	if err != nil {
		t.Fatal(err)
	}
	if lock3D != "" {
		if _, err := service.SetExplicitModel3D(ctx, "owner-a", session.ID, lock3D); err != nil {
			t.Fatal(err)
		}
	}
	if lockImage != "" {
		if _, err := service.SetExplicitModelImage(ctx, "owner-a", session.ID, lockImage); err != nil {
			t.Fatal(err)
		}
	}
	return session
}

// startedTurn starts a turn of owner-a with the options and reads it back as
// stored, the frozen copy the orchestrator and the tools run on.
func startedTurn(t *testing.T, service *chat.Service, sessionID string, options chat.TurnOptions) chat.Turn {
	t.Helper()
	ctx := context.Background()
	assistant, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: sessionID, Content: "hello", Options: options})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.GetTurn(ctx, "owner-a", sessionID, assistant.ID)
	if err != nil {
		t.Fatal(err)
	}
	return turn
}

// requireLocksStored checks the session's own lock rows, which a turn does not
// rewrite.
func requireLocksStored(t *testing.T, service *chat.Service, sessionID, want3D, wantImage string) {
	t.Helper()
	ctx := context.Background()
	if got, err := service.SessionExplicitModel3D(ctx, "owner-a", sessionID); err != nil || got != want3D {
		t.Fatalf("stored 3D lock = %q, %v, want %q", got, err, want3D)
	}
	if got, err := service.SessionExplicitModelImage(ctx, "owner-a", sessionID); err != nil || got != wantImage {
		t.Fatalf("stored 2D lock = %q, %v, want %q", got, err, wantImage)
	}
}

// #380 S1: the session's explicit 3D and 2D locks follow a retired model to
// its successor when a turn starts. The stored turn carries the moved lock, so
// every tool of the domain (ExplicitModelFor, what the executor reads) sees a
// lock that names an available Offering instead of refusing it, and the lock
// stays a lock. The session's own rows are the person's click and stay as
// they are, as the picks' restore does not write them either.
func TestStartTurnMovesExplicitModelLocksOfRetiredModels(t *testing.T) {
	cases := []struct {
		name              string
		domain            string
		lock3D, lockImage string
		want3D, wantImage string
	}{
		{"a 3D lock on a retired model", "model-3d", "meshy-7", "", "meshy-7.5", ""},
		{"a 2D lock on a retired model", "image", "", "gpt-image-2.5-sunburst", "", "gpt-image-2.6-sunburst"},
		{"both locks while the other domain is in view", "image", "meshy-7", "gpt-image-2.5-sunburst", "meshy-7.5", "gpt-image-2.6-sunburst"},
		{"locks on models that are not retired", "model-3d", "meshy-7.5", "gpt-image-2.6-sunburst", "meshy-7.5", "gpt-image-2.6-sunburst"},
		{"one retired and one current lock", "model-3d", "meshy-7", "gpt-image-2.6-sunburst", "meshy-7.5", "gpt-image-2.6-sunburst"},
		{"no locks", "model-3d", "", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
				config.RetiredModels = append(slices.Clone(meshyRetired), gptImageRetired)
			})
			session := lockedSession(t, service, tc.lock3D, tc.lockImage)
			turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: tc.domain})
			if turn.Options.ExplicitModel3D != tc.want3D || turn.Options.ExplicitModelImage != tc.wantImage {
				t.Fatalf("frozen locks = %q %q, want %q %q", turn.Options.ExplicitModel3D, turn.Options.ExplicitModelImage, tc.want3D, tc.wantImage)
			}
			if turn.Options.ExplicitModelFor("model-3d") != tc.want3D || turn.Options.ExplicitModelFor("image") != tc.wantImage {
				t.Fatalf("locks by domain = %q %q", turn.Options.ExplicitModelFor("model-3d"), turn.Options.ExplicitModelFor("image"))
			}
			if len(turn.Options.RetiredModels) != 0 {
				t.Fatalf("a lock switch was recorded: %+v", turn.Options.RetiredModels)
			}
			requireLocksStored(t, service, session.ID, tc.lock3D, tc.lockImage)
		})
	}
}

// The session row keeps the retired name, so every later turn moves the lock
// again and runs on the successor.
func TestStartTurnMovesARetiredLockOnEveryTurn(t *testing.T) {
	service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
		config.RetiredModels = meshyRetired
	})
	session := lockedSession(t, service, "meshy-7", "")
	for turnNumber := 1; turnNumber <= 2; turnNumber++ {
		turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "model-3d"})
		if turn.Options.ExplicitModel3D != "meshy-7.5" {
			t.Fatalf("turn %d froze the lock %q", turnNumber, turn.Options.ExplicitModel3D)
		}
	}
	requireLocksStored(t, service, session.ID, "meshy-7", "")
}

// A lock moves together with the picks of its turn, whether the turn names
// other domains' picks or not, and only the picks are recorded as switches.
func TestStartTurnMovesRetiredLocksTogetherWithPicks(t *testing.T) {
	service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
		config.RetiredModels = append(slices.Clone(meshyRetired), gptImageRetired)
	})
	session := lockedSession(t, service, "meshy-7", "gpt-image-2.5-sunburst")
	turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "model-3d", AIModel: "meshy-7",
		DomainModels: map[string]string{"model-3d": "meshy-7", "image": "gpt-image-2.5-sunburst"}})
	if turn.Options.AIModel != "meshy-7.5" || turn.Options.DomainModels["image"] != "gpt-image-2.6-sunburst" {
		t.Fatalf("picks = %q %v", turn.Options.AIModel, turn.Options.DomainModels)
	}
	if turn.Options.ExplicitModel3D != "meshy-7.5" || turn.Options.ExplicitModelImage != "gpt-image-2.6-sunburst" {
		t.Fatalf("locks = %q %q", turn.Options.ExplicitModel3D, turn.Options.ExplicitModelImage)
	}
	want := []chat.RetiredModelSwitch{
		{Domain: "model-3d", From: "meshy-7", FromName: "Meshy 7", To: "meshy-7.5", ToName: "Meshy 7.5"},
		{Domain: "image", From: "gpt-image-2.5-sunburst", FromName: "GPT Image 2.5 Sunburst (OpenAI)",
			To: "gpt-image-2.6-sunburst", ToName: "GPT Image 2.6 Sunburst (OpenAI)"},
	}
	if !reflect.DeepEqual(turn.Options.RetiredModels, want) {
		t.Fatalf("recorded switches = %+v", turn.Options.RetiredModels)
	}
}

// A model retired without a successor is not in ServiceConfig.RetiredModels
// (catalog.RetiredModelSuccessors lists only entries whose successor is
// offered), so its picks are left as they are and so are the locks naming it:
// the lock keeps the person's choice and the disabled Offering is refused
// later, as before. Nothing retired at all is the same.
func TestStartTurnLeavesLocksOnModelsWithoutASuccessorAsItLeavesPicks(t *testing.T) {
	for name, retired := range map[string][]catalog.RetiredModelSuccessor{
		"another model is retired": meshyRetired,
		"nothing is retired":       nil,
	} {
		t.Run(name, func(t *testing.T) {
			service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
				config.RetiredModels = retired
			})
			session := lockedSession(t, service, "legacy-3d", "legacy-image")
			turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "model-3d", AIModel: "legacy-3d",
				DomainModels: map[string]string{"image": "legacy-image"}})
			if turn.Options.AIModel != "legacy-3d" || turn.Options.DomainModels["image"] != "legacy-image" {
				t.Fatalf("picks = %q %v", turn.Options.AIModel, turn.Options.DomainModels)
			}
			if turn.Options.ExplicitModel3D != "legacy-3d" || turn.Options.ExplicitModelImage != "legacy-image" {
				t.Fatalf("locks = %q %q", turn.Options.ExplicitModel3D, turn.Options.ExplicitModelImage)
			}
			if len(turn.Options.RetiredModels) != 0 {
				t.Fatalf("recorded switches = %+v", turn.Options.RetiredModels)
			}
		})
	}
}

// The moved lock is what the turn is stored with: it survives the repository's
// encoding of the options, and the session's own row is not rewritten.
func TestStartTurnStoresAMovedLockWithTheTurn(t *testing.T) {
	repository, err := sqlitetest.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	service := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
		config.RetiredModels = meshyRetired
	})
	session := lockedSession(t, service, "meshy-7", "")
	turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "model-3d"})
	if turn.Options.ExplicitModel3D != "meshy-7.5" || turn.Options.ExplicitModelImage != "" {
		t.Fatalf("stored locks = %q %q", turn.Options.ExplicitModel3D, turn.Options.ExplicitModelImage)
	}
	requireLocksStored(t, service, session.ID, "meshy-7", "")
}

// #840: with the shipped Schema's retirements (Seedream 4.5 → 5.5 among them),
// a session locked on the taken-down Seedream 4.5 runs its turn on Seedream
// 5.5 and the turn records the switch for the generation step's note; the
// session's own lock row stays the person's click.
func TestStartTurnMovesASeedream45LockAndPickToSeedream55(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
		config.RetiredModels = product.RetiredModelSuccessors()
	})
	session := lockedSession(t, service, "", "doubao-seedream-4-5-251128")
	turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "image",
		DomainModels: map[string]string{"image": "doubao-seedream-4-5-251128"}})
	if turn.Options.ExplicitModelImage != "doubao-seedream-5-5-261028" || turn.Options.DomainModels["image"] != "doubao-seedream-5-5-261028" {
		t.Fatalf("frozen lock %q, picks %v", turn.Options.ExplicitModelImage, turn.Options.DomainModels)
	}
	want := []chat.RetiredModelSwitch{{Domain: "image", From: "doubao-seedream-4-5-251128", FromName: "Seedream 4.5 (高质量)",
		To: "doubao-seedream-5-5-261028", ToName: "Seedream 5.5 (高质量)"}}
	if !reflect.DeepEqual(turn.Options.RetiredModels, want) {
		t.Fatalf("recorded switches = %+v", turn.Options.RetiredModels)
	}
	requireLocksStored(t, service, session.ID, "", "doubao-seedream-4-5-251128")
}

// #844: the tools match a model by three forms (the model_id the picker sends,
// the Offering id and the "provider/model" pair), so a lock or a pick that
// names a retired model in either of the other two forms moves to the
// successor too. Before, only the bare model_id was indexed and the turn kept
// the retired name, which the disabled Offering then refused. The lock row
// stays the person's own click.
func TestStartTurnMovesRetiredModelsNamedByOfferingIDOrProviderModel(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const successor = "doubao-seedream-5-5-261028"
	// A lock on an Offering id applies to that capability only
	// (ApplicableModelLock), so it moves to the successor's Offering of the
	// same capability rather than to the bare model_id, which would lock every
	// capability of the successor. Picks move to the model_id.
	for _, c := range []struct{ retired, lock string }{
		{"doubao-seedream-4-5-251128", successor},
		{"jimeng/doubao-seedream-4-5-251128", successor},
		// #933: the Seedream 4.5 Offerings are gone from the Catalog, so the
		// Offering-id form of the retired model has nothing to map from; the
		// Offering-id form is exercised with GPT Image 2.5, which still has
		// Offerings (TestStartTurnMovesARetiredModelNamedByItsOfferingID).
	} {
		retired := c.retired
		t.Run(retired, func(t *testing.T) {
			service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
				config.RetiredModels = product.RetiredModelSuccessors()
			})
			session := lockedSession(t, service, "", retired)
			turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "image", AIModel: retired,
				DomainModels: map[string]string{"image": retired}})
			if turn.Options.ExplicitModelImage != c.lock || turn.Options.AIModel != successor || turn.Options.DomainModels["image"] != successor {
				t.Fatalf("frozen lock %q, pick %q, picks %v", turn.Options.ExplicitModelImage, turn.Options.AIModel, turn.Options.DomainModels)
			}
			// A turn stored before #844 kept a pick named by "provider/model" or
			// an Offering id as it was. The session read reports its retired
			// model by the model_id the workspace looks up in
			// retired_generation_models, whatever form the turn named it in.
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
			if err != nil || models["image"] != successor || retiredModels["image"] != "doubao-seedream-4-5-251128" {
				t.Fatalf("session models %v, retired %v, %v", models, retiredModels, err)
			}
			want := []chat.RetiredModelSwitch{{Domain: "image", From: "doubao-seedream-4-5-251128", FromName: "Seedream 4.5 (高质量)",
				To: successor, ToName: "Seedream 5.5 (高质量)"}}
			if !reflect.DeepEqual(turn.Options.RetiredModels, want) {
				t.Fatalf("recorded switches = %+v", turn.Options.RetiredModels)
			}
			requireLocksStored(t, service, session.ID, "", retired)
		})
	}
	// A current model named by its Offering id or pair is left alone.
	service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
		config.RetiredModels = product.RetiredModelSuccessors()
	})
	session := lockedSession(t, service, "", "jimeng/seedream-5-5/image-to-image")
	turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "image", AIModel: "jimeng/doubao-seedream-5-5-261028"})
	if turn.Options.ExplicitModelImage != "jimeng/seedream-5-5/image-to-image" || turn.Options.AIModel != "jimeng/doubao-seedream-5-5-261028" || len(turn.Options.RetiredModels) != 0 {
		t.Fatalf("a current model changed: lock %q pick %q %+v", turn.Options.ExplicitModelImage, turn.Options.AIModel, turn.Options.RetiredModels)
	}
}

// #844, #933: a lock or a pick that names a retired model by one of its
// Offering ids moves too, the lock to the successor's Offering of the same
// capability and the pick to the successor's model_id, and the session read
// reports an old turn named that way by the retired model_id. Seedream 4.5 has
// no Offerings left (#933), so GPT Image 2.5 of the shipped Catalog carries it.
func TestStartTurnMovesARetiredModelNamedByItsOfferingID(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const successor = "gpt-image-2.6-sunburst"
	for retired, lock := range map[string]string{
		"openai/gpt-image-2.5-sunburst/text-to-image":  "openai/gpt-image-2/text-to-image",
		"openai/gpt-image-2.5-sunburst/image-to-image": "openai/gpt-image-2/image-to-image",
	} {
		t.Run(retired, func(t *testing.T) {
			service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
				config.RetiredModels = product.RetiredModelSuccessors()
			})
			session := lockedSession(t, service, "", retired)
			turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "image", AIModel: retired,
				DomainModels: map[string]string{"image": retired}})
			if turn.Options.ExplicitModelImage != lock || turn.Options.AIModel != successor || turn.Options.DomainModels["image"] != successor {
				t.Fatalf("frozen lock %q, pick %q, picks %v", turn.Options.ExplicitModelImage, turn.Options.AIModel, turn.Options.DomainModels)
			}
			want := []chat.RetiredModelSwitch{{Domain: "image", From: "gpt-image-2.5-sunburst", FromName: "GPT Image 2.5 Sunburst (OpenAI)",
				To: successor, ToName: "GPT Image 2.6 Sunburst (OpenAI)"}}
			if !reflect.DeepEqual(turn.Options.RetiredModels, want) {
				t.Fatalf("recorded switches = %+v", turn.Options.RetiredModels)
			}
			requireLocksStored(t, service, session.ID, "", retired)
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
			if err != nil || models["image"] != successor || retiredModels["image"] != "gpt-image-2.5-sunburst" {
				t.Fatalf("session models %v, retired %v, %v", models, retiredModels, err)
			}
		})
	}
}

// #1391: a session locked on Meshy 7.1 in any form, or a pick of it, runs on
// Meshy 7.5 in the same step shape, and the turn records the switch for the
// generation step's note. A lock on Meshy 7 goes to 7.5 as well, not to the
// also retired 7.1.
func TestStartTurnMovesMeshy71LocksAndPicks1391(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ retired, lock, pick, from, fromName, toName string }{
		{"meshy-7.1", "meshy-7.5", "meshy-7.5", "meshy-7.1", "Meshy 7.1", "Meshy 7.5"},
		{"meshy/meshy-7.1/text-to-3d", "meshy/meshy-7.5/text-to-3d", "meshy-7.5", "meshy-7.1", "Meshy 7.1", "Meshy 7.5"},
		{"meshy/meshy-7.1/image-to-3d", "meshy/meshy-7.5/image-to-3d", "meshy-7.5", "meshy-7.1", "Meshy 7.1", "Meshy 7.5"},
		{"meshy-7.1-multiview", "meshy-7.5-multiview", "meshy-7.5-multiview", "meshy-7.1-multiview", "Meshy 7.1 多视图", "Meshy 7.5 多视图"},
		{"meshy/meshy-7.1-multiview/image-to-3d", "meshy/meshy-7.5-multiview/image-to-3d", "meshy-7.5-multiview", "meshy-7.1-multiview", "Meshy 7.1 多视图", "Meshy 7.5 多视图"},
		{"meshy-7", "meshy-7.5", "meshy-7.5", "meshy-7", "Meshy 7", "Meshy 7.5"},
	} {
		t.Run(c.retired, func(t *testing.T) {
			service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
				config.RetiredModels = product.RetiredModelSuccessors()
			})
			session := lockedSession(t, service, c.retired, "")
			turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "model-3d", AIModel: c.retired})
			if turn.Options.ExplicitModel3D != c.lock || turn.Options.AIModel != c.pick {
				t.Fatalf("frozen lock %q, pick %q", turn.Options.ExplicitModel3D, turn.Options.AIModel)
			}
			want := []chat.RetiredModelSwitch{{Domain: "model-3d", From: c.from, FromName: c.fromName, To: c.pick, ToName: c.toName}}
			if !reflect.DeepEqual(turn.Options.RetiredModels, want) {
				t.Fatalf("recorded switches = %+v", turn.Options.RetiredModels)
			}
			requireLocksStored(t, service, session.ID, c.retired, "")
		})
	}
}

// #1391: a structured multiview request may name Meshy 7.1 multiview (an old
// message sent again, a tab opened before the upgrade). The turn runs Meshy 7.5
// multiview instead of being refused, and the caller's request stays as it was.
func TestStartTurnMovesARetiredMultiviewRequest1391(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for named, want := range map[string]string{
		"meshy-7.1-multiview":                   "meshy-7.5-multiview",
		"meshy/meshy-7.1-multiview/image-to-3d": "meshy/meshy-7.5-multiview/image-to-3d",
		"tripo-v3.1-multiview":                  "tripo-v3.1-multiview",
	} {
		t.Run(named, func(t *testing.T) {
			service := newChatServiceWith(t, newMemoryChatRepository(), func(config *chat.ServiceConfig) {
				config.RetiredModels = product.RetiredModelSuccessors()
			})
			service.SetMultiviewModelValid(func(model string) bool { return model == want })
			session := lockedSession(t, service, "", "")
			request := &chat.MultiviewRequest{Model: named, Views: []chat.MultiviewView{{View: "front", AssetID: "asset-front"}}}
			turn := startedTurn(t, service, session.ID, chat.TurnOptions{CreativeDomain: "model-3d", Multiview: request})
			if turn.Options.Multiview == nil || turn.Options.Multiview.Model != want {
				t.Fatalf("turn request = %+v, want model %q", turn.Options.Multiview, want)
			}
			if request.Model != named {
				t.Fatalf("the caller's request was changed to %q", request.Model)
			}
			// The switch is the request's own: the 3D domain's pick did not move.
			if switched, moved := turn.Options.RetiredModelFor(chat.ModelShapeMultiviewTo3D); moved != (named != want) ||
				moved && (switched.From != "meshy-7.1-multiview" || switched.To != "meshy-7.5-multiview") {
				t.Fatalf("recorded switch = %+v, %v", switched, moved)
			}
			if _, moved := turn.Options.RetiredModelFor("model-3d"); moved {
				t.Fatalf("the 3D pick reads as moved: %+v", turn.Options.RetiredModels)
			}
		})
	}
}

// #1391: a card answered after the upgrade carries the multiview request of the
// message it was opened on, stored with Meshy 7.1. The answer's turn runs Meshy
// 7.5 multiview, and the stored message keeps the request it was sent with.
func TestCardAnswerMovesACarriedRetiredMultiviewRequest1391(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repository, err := sqlitetest.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	before := newChatServiceWith(t, repository, func(*chat.ServiceConfig) {})
	session := lockedSession(t, before, "", "")
	first, err := before.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "生成 3D",
		Options: chat.TurnOptions{Multiview: &chat.MultiviewRequest{Model: "meshy-7.1-multiview",
			Views: []chat.MultiviewView{{View: "front", AssetID: "asset-front"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	card, err := repository.CreateChoice(ctx, chat.Choice{
		OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: first.ID,
		CallID: "call-card", ToolName: "ask_choice", Capability: "usage_profile", StepIndex: -1, Kind: "usage_profile",
		Options: []chat.ChoiceOption{{ID: "render", Arguments: json.RawMessage(`{"purpose":"render"}`)}},
		State:   chat.ChoicePending,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := before.FinishTurn(ctx, first.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := before.FinishStream(ctx, session.ID, first.ID, false); err != nil {
		t.Fatal(err)
	}

	sequence := 0
	after := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
		config.RetiredModels = product.RetiredModelSuccessors()
		config.NewID = func(kind string) string {
			sequence++
			return fmt.Sprintf("%s-after-%d", kind, sequence)
		}
	})
	after.SetChoices(repository, 20)
	after.SetMultiviewModelValid(func(model string) bool { return model == "meshy-7.5-multiview" })
	if _, err := after.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "用默认",
		ChoiceAnswer: &chat.ChoiceAnswer{ChoiceID: card.ID, OptionID: "render"}}); err != nil {
		t.Fatal(err)
	}
	messages, err := after.ListMessages(ctx, "owner-a", session.ID)
	if err != nil || len(messages) != 4 {
		t.Fatalf("messages = %d, %v", len(messages), err)
	}
	for index, want := range map[int]string{0: "meshy-7.1-multiview", 2: "meshy-7.5-multiview"} {
		if got := messages[index].Multiview; got == nil || got.Model != want {
			t.Errorf("message %d request = %+v, want %q", index, got, want)
		}
	}
}

// #1391: an option of a direction card opened before the upgrade names Meshy
// 7.1 as its model (#1361). The answer's step is pinned to that name, so it reads
// as Meshy 7.5; the stored card and its other options stay as they are.
func TestDirectionCardOptionReadsARetiredModelAsItsSuccessor1391(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repository, err := sqlitetest.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	service := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
		config.RetiredModels = product.RetiredModelSuccessors()
	})
	service.SetChoices(repository, 20)
	session := lockedSession(t, service, "", "")
	first, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "再出一版"})
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]string{
		"meshy-7.1":                  "meshy-7.5",
		"meshy-7.1-multiview":        "meshy-7.5-multiview",
		"meshy/meshy-7.1/text-to-3d": "meshy/meshy-7.5/text-to-3d",
		"tripo-p2":                   "tripo-p2",
		"":                           "",
	}
	options := []chat.ChoiceOption{{ID: "keep", Label: "先不做"}}
	for model := range named {
		options = append(options, chat.ChoiceOption{ID: "run:" + model, Label: model,
			Step: &chat.ChoiceStep{Tool: "create_model_3d", Capability: "text-to-3d", Model: model}})
	}
	card, err := repository.CreateChoice(ctx, chat.Choice{OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: first.ID,
		CallID: "call-card", Capability: "next_step", StepIndex: -1, Kind: "next_step", Options: options, State: chat.ChoicePending})
	if err != nil {
		t.Fatal(err)
	}
	cards, err := service.ListChoices(ctx, "owner-a", session.ID)
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards = %+v, %v", cards, err)
	}
	stored, err := repository.GetChoice(ctx, "owner-a", session.ID, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	for model, want := range named {
		read, _ := cards[0].Option("run:" + model)
		if read.Step == nil || read.Step.Model != want {
			t.Errorf("option %q reads as %+v, want %q", model, read.Step, want)
		}
		if kept, _ := stored.Option("run:" + model); kept.Step == nil || kept.Step.Model != model {
			t.Errorf("stored option %q changed to %+v", model, kept.Step)
		}
	}
	if keep, _ := cards[0].Option("keep"); keep.Step != nil {
		t.Errorf("an option without a step got %+v", keep.Step)
	}
}

// #844: the asset list asks what a turn of the session would run, so a 3D
// lock written as a retired Offering id moves as startTurn moves it: to the
// successor's Offering of the same capability, and it stays off the other
// capability instead of locking every step shape of the successor.
func TestAssetListStepMovesARetiredOfferingLockToTheSameCapability(t *testing.T) {
	repository := newMemoryChatRepository()
	repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a",
		ExplicitModel3D: "meshy/meshy-7/image-to-3d"}
	service := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
		config.RetiredModels = []catalog.RetiredModelSuccessor{{
			ProviderID: "meshy", ModelID: "meshy-7", ModelName: "Meshy 7",
			SuccessorModelID: "meshy-7.5", SuccessorModelName: "Meshy 7.5",
			OfferingIDs: []string{"meshy/meshy-7/image-to-3d", "meshy/meshy-7/text-to-3d"},
			SuccessorOfferingIDs: map[string]string{
				"meshy/meshy-7/image-to-3d": "meshy/meshy-7.5/image-to-3d",
				"meshy/meshy-7/text-to-3d":  "meshy/meshy-7.5/text-to-3d",
			},
		}}
	})
	offerings := func() []generation.Offering {
		offering := func(id, model, capability string, enabled, isDefault bool, provider string) generation.Offering {
			return generation.Offering{ID: generation.OfferingID(id), Revision: "v1", Capability: generation.Capability(capability),
				Enabled: enabled, Default: isDefault, ProviderID: provider, ModelID: model, Domain: generation.DomainModel3D}
		}
		return []generation.Offering{
			offering("tripo-3d", "tripo-v3", "text-to-3d", true, true, "tripo"),
			offering("tripo-image-3d", "tripo-v3", "image-to-3d", true, true, "tripo"),
			offering("meshy/meshy-7/text-to-3d", "meshy-7", "text-to-3d", false, false, "meshy"),
			offering("meshy/meshy-7/image-to-3d", "meshy-7", "image-to-3d", false, false, "meshy"),
			offering("meshy/meshy-7.5/text-to-3d", "meshy-7.5", "text-to-3d", true, false, "meshy"),
			offering("meshy/meshy-7.5/image-to-3d", "meshy-7.5", "image-to-3d", true, false, "meshy"),
		}
	}
	service.SetProductionPlans(chat.ProductionPlanPolicy{Budget: shippedBudgetSchema(t), Offerings: offerings, Store: &recordingProductionPlans{}})
	ctx := context.Background()
	step, err := service.ResolveAssetListStepAfter(ctx, "owner-a", "session-a", "image-to-3d", nil)
	if err != nil || !step.Available || step.OfferingID != "meshy/meshy-7.5/image-to-3d" {
		t.Fatalf("the locked step shape = %+v, %v", step, err)
	}
	step, err = service.ResolveAssetListStepAfter(ctx, "owner-a", "session-a", "text-to-3d", nil)
	if err != nil || !step.Available || step.OfferingID != "tripo-3d" {
		t.Fatalf("the other step shape = %+v, %v; the lock must not extend to it", step, err)
	}
}
