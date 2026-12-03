package agentparams_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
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
			rows, _ := store.Limits()
			for i := 0; i < rows-2; i++ {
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

func familyStores(t *testing.T) map[string]struct {
	store *agentparams.Store
	load  func() map[string]json.RawMessage
} {
	t.Helper()
	repo, err := sqlitetest.Open(filepath.Join(t.TempDir(), "params.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	memory := agentparams.NewPersistentParameterStore(nil, nil)
	return map[string]struct {
		store *agentparams.Store
		load  func() map[string]json.RawMessage
	}{
		"durable": {agentparams.NewPersistentParameterStore(repo, nil), func() map[string]json.RawMessage {
			raw, err := repo.LoadAgentState("owner", "session")
			if err != nil {
				t.Fatal(err)
			}
			return raw
		}},
		"memory": {memory, nil},
	}
}

// #759 review: the selected Offering is always saved; its family members are
// best effort. When the family does not fit the session's bound, the selected
// Offering alone is written (atomically) and the family is reported skipped,
// with no member half written. Only when the selected Offering itself does not
// fit is the write refused.
func TestUserOfferingFamilyKeepsTheSelectedOfferingWhenTheFamilyDoesNotFit(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			store.SetLimits(4, 0)
			if err := store.SetUserOffering(scope, "other/filler", map[string]json.RawMessage{"a": json.RawMessage(`1`), "b": json.RawMessage(`2`)}); err != nil {
				t.Fatal(err)
			}
			off := map[string]json.RawMessage{"texture": json.RawMessage(`false`)}
			skipped, err := store.SetUserOfferingFamily(scope, "m/text", off, map[string]map[string]json.RawMessage{"m/image": off, "m/views": off})
			if err != nil || !skipped {
				t.Fatalf("skipped=%v err=%v, want the family skipped and the selected Offering saved", skipped, err)
			}
			if state := store.OfferingStates(scope, "m/text")["texture"]; state.Source != "user" || string(state.Value) != "false" {
				t.Fatalf("selected Offering texture = %+v", state)
			}
			for _, id := range []string{"m/image", "m/views"} {
				if _, held := store.OfferingStates(scope, id)["texture"]; held {
					t.Fatalf("%s was half written", id)
				}
			}
			if fixture.load != nil {
				if rows := len(fixture.load()); rows != 3 {
					t.Fatalf("persisted rows = %d, want the 2 fillers and the selected value", rows)
				}
			}
			// Within the bound the family is written with the selected Offering.
			store.SetLimits(16, 0)
			if skipped, err := store.SetUserOfferingFamily(scope, "m/text", off, map[string]map[string]json.RawMessage{"m/image": off}); err != nil || skipped {
				t.Fatalf("skipped=%v err=%v within the bound", skipped, err)
			}
			if state := store.OfferingStates(scope, "m/image")["texture"]; state.Source != "user" {
				t.Fatalf("m/image texture = %+v within the bound", state)
			}
			// The selected Offering itself past the bound is refused.
			store.SetLimits(5, 0)
			if _, err := store.SetUserOfferingFamily(scope, "m/text", map[string]json.RawMessage{"x": json.RawMessage(`1`), "y": json.RawMessage(`2`)}, nil); err == nil {
				t.Fatal("a selected Offering past the bound was saved")
			}
			if _, held := store.OfferingStates(scope, "m/text")["x"]; held {
				t.Fatal("a refused write left x")
			}
		})
	}
}

// #759 review: restoring the default on one shape clears the person's value on
// the family, nothing else. The Agent's value and reason on another shape stay
// in force, and a shape where the person set nothing gets no tombstone row.
func TestUserOfferingFamilyRestoreDefaultClearsOnlyThePersonsLayer(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			off := map[string]json.RawMessage{"texture": json.RawMessage(`false`)}
			if _, err := store.SetUserOfferingFamily(scope, "m/text", off, map[string]map[string]json.RawMessage{"m/image": off}); err != nil {
				t.Fatal(err)
			}
			if err := store.SetAgentOffering(scope, "m/image", map[string]json.RawMessage{"texture": json.RawMessage(`true`)}, map[string]string{"texture": "needs textures"}); err != nil {
				t.Fatal(err)
			}
			var before int
			if fixture.load != nil {
				before = len(fixture.load())
			}
			clear := map[string]json.RawMessage{"texture": json.RawMessage(`null`)}
			if _, err := store.SetUserOfferingFamily(scope, "m/text", clear, map[string]map[string]json.RawMessage{"m/image": clear, "m/views": clear}); err != nil {
				t.Fatal(err)
			}
			if state := store.OfferingStates(scope, "m/text")["texture"]; state.Source != "default" {
				t.Fatalf("selected Offering texture = %+v, want default", state)
			}
			if state := store.OfferingStates(scope, "m/image")["texture"]; state.Source != "agent" || string(state.Value) != "true" || state.Reason != "needs textures" {
				t.Fatalf("the Agent's value on m/image did not survive the restore: %+v", state)
			}
			if start := store.OfferingOverrides(scope, "m/image"); string(start["texture"]) != "true" {
				t.Fatalf("m/image starts with texture %s, want the Agent's true", start["texture"])
			}
			if _, held := store.OfferingStates(scope, "m/views")["texture"]; held {
				t.Fatal("m/views got a tombstone though the person set nothing there")
			}
			if fixture.load != nil {
				// text: pin -> tombstone; image: pin -> tombstone; views: nothing.
				if after := len(fixture.load()); after != before {
					t.Fatalf("rows %d -> %d, want unchanged", before, after)
				}
			}
		})
	}
}

// #813 review: a session already over a lowered byte bound can still restore
// the default. The tombstone replaces a longer value, so it never grows the
// state and is admitted on both the family and the single-Offering path.
func TestUserRestoreDefaultIsAdmittedOverALoweredByteBound(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			long := json.RawMessage(`"` + strings.Repeat("a", 512) + `"`)
			set := map[string]json.RawMessage{"style": long, "prompt": long}
			if _, err := store.SetUserOfferingFamily(scope, "m/text", set, map[string]map[string]json.RawMessage{"m/image": set}); err != nil {
				t.Fatal(err)
			}
			store.SetLimits(0, 256) // the operator lowers the bound below what the session holds
			clear := map[string]json.RawMessage{"style": json.RawMessage(`null`)}
			if _, err := store.SetUserOfferingFamily(scope, "m/text", clear, map[string]map[string]json.RawMessage{"m/image": clear}); err != nil {
				t.Fatalf("family restore-default over the bound: %v", err)
			}
			if err := store.SetUserOffering(scope, "m/image", map[string]json.RawMessage{"prompt": json.RawMessage(`null`)}); err != nil {
				t.Fatalf("restore-default over the bound: %v", err)
			}
			for _, id := range []string{"m/text", "m/image"} {
				if state := store.OfferingStates(scope, id)["style"]; state.Source != "default" {
					t.Fatalf("%s style = %+v, want default", id, state)
				}
			}
			if state := store.OfferingStates(scope, "m/image")["prompt"]; state.Source != "default" {
				t.Fatalf("m/image prompt = %+v, want default", state)
			}
			// A value that grows the state is still refused, by the bound.
			if err := store.SetUserOffering(scope, "m/text", map[string]json.RawMessage{"extra": long}); !errors.Is(err, agentparams.ErrParameterLimit) {
				t.Fatalf("a new value over the bound = %v, want the byte bound", err)
			}
		})
	}
}

// #813 review: a restore-default over an Agent suggestion the person never
// pinned writes a new tombstone but clears the Agent's value and reason with
// it. The state shrinks, so it is admitted over a lowered byte bound.
func TestUserRestoreDefaultOverAnAgentValueIsAdmittedOverALoweredByteBound(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			long := json.RawMessage(`"` + strings.Repeat("a", 512) + `"`)
			if err := store.SetAgentOffering(scope, "m/image", map[string]json.RawMessage{"style": long}, map[string]string{"style": strings.Repeat("r", 128)}); err != nil {
				t.Fatal(err)
			}
			store.SetLimits(0, 256) // the operator lowers the bound below what the session holds
			if err := store.SetUserOffering(scope, "m/image", map[string]json.RawMessage{"style": json.RawMessage(`null`)}); err != nil {
				t.Fatalf("restore-default over an Agent value: %v", err)
			}
			if state := store.OfferingStates(scope, "m/image")["style"]; state.Source != "default" {
				t.Fatalf("style = %+v, want default", state)
			}
		})
	}
}

// #818 review: a value shorter than `null` (a count of 1) grows by a few bytes
// when its tombstone replaces it. It is the person's own row, so restoring the
// default is still admitted over a lowered byte bound on both paths.
func TestUserRestoreDefaultOfAShortValueIsAdmittedOverALoweredByteBound(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			set := map[string]json.RawMessage{"count": json.RawMessage(`1`), "prompt": json.RawMessage(`"` + strings.Repeat("a", 512) + `"`)}
			if _, err := store.SetUserOfferingFamily(scope, "m/text", set, map[string]map[string]json.RawMessage{"m/image": set}); err != nil {
				t.Fatal(err)
			}
			store.SetLimits(0, 256)
			clear := map[string]json.RawMessage{"count": json.RawMessage(`null`)}
			if _, err := store.SetUserOfferingFamily(scope, "m/text", clear, map[string]map[string]json.RawMessage{"m/image": clear}); err != nil {
				t.Fatalf("restore-default of a short value over the bound: %v", err)
			}
			for _, id := range []string{"m/text", "m/image"} {
				if state := store.OfferingStates(scope, id)["count"]; state.Source != "default" {
					t.Fatalf("%s count = %+v, want default", id, state)
				}
			}
		})
	}
}

// #818 review: a restore-default over an Agent suggestion replaces the Agent's
// value and reason rows with one tombstone, so it adds no row and is admitted
// at a lowered row bound too.
func TestUserRestoreDefaultOverAnAgentValueIsAdmittedAtALoweredRowBound(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			if err := store.SetAgentOffering(scope, "m/image", map[string]json.RawMessage{"style": json.RawMessage(`"oil"`)}, map[string]string{"style": "warm"}); err != nil {
				t.Fatal(err)
			}
			store.SetLimits(2, 0) // the session holds exactly the Agent's value and reason
			if err := store.SetUserOffering(scope, "m/image", map[string]json.RawMessage{"style": json.RawMessage(`null`)}); err != nil {
				t.Fatalf("restore-default at the row bound: %v", err)
			}
			if state := store.OfferingStates(scope, "m/image")["style"]; state.Source != "default" {
				t.Fatalf("style = %+v, want default", state)
			}
		})
	}
}

// #818 review: an Agent value shorter than `null` (a count of 1, no reason)
// grows by a few bytes when the tombstone replaces it. It replaces a value row
// of this name, so the restore is admitted over a lowered byte bound.
func TestUserRestoreDefaultOverAShortAgentValueIsAdmittedOverALoweredByteBound(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			if err := store.SetAgentOffering(scope, "m/image", map[string]json.RawMessage{"count": json.RawMessage(`1`)}, nil); err != nil {
				t.Fatal(err)
			}
			if err := store.SetUserOffering(scope, "m/image", map[string]json.RawMessage{"prompt": json.RawMessage(`"` + strings.Repeat("a", 512) + `"`)}); err != nil {
				t.Fatal(err)
			}
			store.SetLimits(0, 256)
			if err := store.SetUserOffering(scope, "m/image", map[string]json.RawMessage{"count": json.RawMessage(`null`)}); err != nil {
				t.Fatalf("restore-default over a short Agent value: %v", err)
			}
			if state := store.OfferingStates(scope, "m/image")["count"]; state.Source != "default" {
				t.Fatalf("count = %+v, want default", state)
			}
		})
	}
}

// #818 review: a restore-default that only adds a new tombstone row over the
// bound is refused, and the whole part with it: the Agent value and reason it
// cleared earlier in the same part stay, in memory and in the durable store.
func TestUserRestoreDefaultThatAddsARowOverTheBoundIsRefusedWhole(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			if err := store.SetAgentOffering(scope, "m/image", map[string]json.RawMessage{"style": json.RawMessage(`"oil"`)}, map[string]string{"style": "warm"}); err != nil {
				t.Fatal(err)
			}
			if err := store.SetUserOffering(scope, "m/image", map[string]json.RawMessage{"prompt": json.RawMessage(`"` + strings.Repeat("a", 512) + `"`)}); err != nil {
				t.Fatal(err)
			}
			var before map[string]json.RawMessage
			if fixture.load != nil {
				before = fixture.load()
			}
			store.SetLimits(0, 256)
			// "style" is cleared first (by name), then "zzz" adds a row over the bound.
			err := store.SetUserOffering(scope, "m/image", map[string]json.RawMessage{"style": json.RawMessage(`null`), "zzz": json.RawMessage(`null`)})
			if !errors.Is(err, agentparams.ErrParameterLimit) {
				t.Fatalf("new tombstone row over the bound = %v, want the byte bound", err)
			}
			if state := store.OfferingStates(scope, "m/image")["style"]; state.Source != "agent" || state.Reason != "warm" {
				t.Fatalf("style = %+v, want the Agent's value with its reason", state)
			}
			if fixture.load != nil {
				if after := fixture.load(); fmt.Sprint(after) != fmt.Sprint(before) {
					t.Fatalf("durable state changed on refusal:\n before %v\n after  %v", before, after)
				}
			}
		})
	}
}

// #818 review: a part that clears one value and sets another is judged with
// the clear first every time, so whether it fits does not depend on map order.
func TestUserPartClearsBeforeItSetsUnderTheByteBound(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			long := json.RawMessage(`"` + strings.Repeat("a", 512) + `"`)
			if err := store.SetUserOffering(scope, "m/image", map[string]json.RawMessage{"style": long}); err != nil {
				t.Fatal(err)
			}
			store.SetLimits(0, 700)
			for i := 0; i < 20; i++ {
				patch := map[string]json.RawMessage{"style": json.RawMessage(`null`), "prompt": long}
				if i%2 == 1 {
					patch = map[string]json.RawMessage{"prompt": json.RawMessage(`null`), "style": long}
				}
				if err := store.SetUserOffering(scope, "m/image", patch); err != nil {
					t.Fatalf("round %d: %v", i, err)
				}
			}
		})
	}
}

// #813 review: the Agent's suggestion came first. The person's family value on
// another shape overrides it there without dropping the Agent's reason, so a
// later family restore-default shows the Agent's value with its reason.
func TestUserOfferingFamilyValueKeepsTheAgentsReasonOnAMember(t *testing.T) {
	for name, fixture := range familyStores(t) {
		t.Run(name, func(t *testing.T) {
			store, scope := fixture.store, agentparams.ScopeKey("owner", "session")
			if err := store.SetAgentOffering(scope, "m/image", map[string]json.RawMessage{"texture": json.RawMessage(`true`)}, map[string]string{"texture": "needs textures"}); err != nil {
				t.Fatal(err)
			}
			off := map[string]json.RawMessage{"texture": json.RawMessage(`false`)}
			if _, err := store.SetUserOfferingFamily(scope, "m/text", off, map[string]map[string]json.RawMessage{"m/image": off}); err != nil {
				t.Fatal(err)
			}
			if state := store.OfferingStates(scope, "m/image")["texture"]; state.Source != "user" || string(state.Value) != "false" {
				t.Fatalf("m/image texture = %+v, want the person's false", state)
			}
			clear := map[string]json.RawMessage{"texture": json.RawMessage(`null`)}
			if _, err := store.SetUserOfferingFamily(scope, "m/text", clear, map[string]map[string]json.RawMessage{"m/image": clear}); err != nil {
				t.Fatal(err)
			}
			if state := store.OfferingStates(scope, "m/image")["texture"]; state.Source != "agent" || string(state.Value) != "true" || state.Reason != "needs textures" {
				t.Fatalf("the Agent's value and reason on m/image did not survive: %+v", state)
			}
		})
	}
}
