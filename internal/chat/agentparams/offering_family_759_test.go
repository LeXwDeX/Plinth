package agentparams_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
)

// #759: one panel edit is the person's value for every shape of the model, so
// the selected Offering and its family members are one write. It lands in one
// PatchOfferingState or not at all: when a member cannot take it (here the
// per-session key bound), no Offering keeps a new value, the selected one
// included.
func TestUserOfferingsWriteIsAllOrNothing(t *testing.T) {
	for _, durable := range []bool{true, false} {
		t.Run(fmt.Sprintf("durable=%v", durable), func(t *testing.T) {
			var store *agentparams.Store
			var load func() map[string]json.RawMessage
			scope := agentparams.ScopeKey("owner", "session")
			if durable {
				repo, err := sqlitetest.Open(filepath.Join(t.TempDir(), "params.db"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { repo.Close() })
				store = agentparams.NewPersistentParameterStore(repo, nil)
				load = func() map[string]json.RawMessage {
					raw, err := repo.LoadAgentState("owner", "session")
					if err != nil {
						t.Fatal(err)
					}
					return raw
				}
			} else {
				store = agentparams.NewPersistentParameterStore(nil, nil)
				load = func() map[string]json.RawMessage { return nil }
			}
			// All but two of the session's rows are taken, so two of three
			// family members fit.
			filler := map[string]json.RawMessage{}
			for i := 0; i < agentparams.MaxKeysPerScope-2; i++ {
				filler[fmt.Sprintf("p%d", i)] = json.RawMessage(`true`)
			}
			if err := store.SetUserOffering(scope, "other/filler", filler); err != nil {
				t.Fatal(err)
			}
			before := load()
			off := map[string]json.RawMessage{"texture": json.RawMessage(`false`)}
			err := store.SetUserOfferings(scope, map[string]map[string]json.RawMessage{
				"tripo/a/text-to-3d": off, "tripo/a/image-to-3d": off, "tripo/a-multiview/image-to-3d": off,
			})
			if err == nil {
				t.Fatal("a write past the key bound succeeded")
			}
			for _, id := range []string{"tripo/a/text-to-3d", "tripo/a/image-to-3d", "tripo/a-multiview/image-to-3d"} {
				if got, ok := store.OfferingOverrides(scope, id)["texture"]; ok {
					t.Fatalf("%s kept %s from a failed family write", id, got)
				}
			}
			if after := load(); len(after) != len(before) {
				t.Fatalf("a failed family write persisted %d rows", len(after)-len(before))
			}
			// Within the bound the same write lands for every member.
			if err := store.SetUserOfferings(scope, map[string]map[string]json.RawMessage{
				"tripo/a/text-to-3d": off, "tripo/a/image-to-3d": off,
			}); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"tripo/a/text-to-3d", "tripo/a/image-to-3d"} {
				if state := store.OfferingStates(scope, id)["texture"]; state.Source != "user" || string(state.Value) != "false" {
					t.Fatalf("%s texture = %+v", id, state)
				}
			}
		})
	}
}
