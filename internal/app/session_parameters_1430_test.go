package app

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

const (
	meshy7Image1430    = "meshy/meshy-7/image-to-3d"
	meshy71Text1430    = "meshy/meshy-7.1/text-to-3d"
	meshy71Image1430   = "meshy/meshy-7.1/image-to-3d"
	meshy71Views1430   = "meshy/meshy-7.1-multiview/image-to-3d"
	meshy75Text1430    = "meshy/meshy-7.5/text-to-3d"
	meshy75Image1430   = "meshy/meshy-7.5/image-to-3d"
	meshy75Views1430   = "meshy/meshy-7.5-multiview/image-to-3d"
	parameterScope1430 = "owner\x00session"
)

type params1430 = map[string]json.RawMessage

func raw1430(value string) json.RawMessage { return json.RawMessage(value) }

func parameterStore1430(t *testing.T) (*agentparams.Store, *sqlite.Repository, *catalog.Catalog) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	repository, err := sqlite.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	store := agentparams.NewPersistentParameterStore(repository, nil)
	configureParameterStore(store, product.Application().Chat.SessionParameters, product)
	return store, repository, product
}

func save1430(t *testing.T, store *agentparams.Store, offering string, values params1430) {
	t.Helper()
	if err := store.SetUserOffering(parameterScope1430, offering, values); err != nil {
		t.Fatal(err)
	}
}

// #1430: a value the person saved for Meshy 7.1 is what a Meshy 7.5 call
// starts from, is quoted by, and is shown as; nothing is written.
func TestMeshy71ValuesReachMeshy75_1430(t *testing.T) {
	t.Parallel()
	store, repository, product := parameterStore1430(t)
	save1430(t, store, meshy71Image1430, params1430{"should_texture": raw1430("false")})
	save1430(t, store, meshy71Text1430, params1430{"pose_mode": raw1430(`"t-pose"`)})
	save1430(t, store, meshy71Views1430, params1430{"should_texture": raw1430("false")})
	before, _ := repository.LoadAgentState("owner", "session")

	for id, want := range map[string]params1430{
		meshy75Image1430: {"should_texture": raw1430("false")},
		meshy75Text1430:  {"pose_mode": raw1430(`"t-pose"`)},
		meshy75Views1430: {"should_texture": raw1430("false")},
	} {
		offering, _ := product.Get(generation.OfferingID(id))
		values := store.OfferingOverridesExcept(parameterScope1430, id, userPinRetired(offering))
		panel := store.GetOffering(parameterScope1430, id)
		if len(values) != len(want) || len(panel) != len(want) {
			t.Fatalf("%s call starts from %v, panel shows %v", id, values, panel)
		}
		for name, value := range want {
			state := store.OfferingStates(parameterScope1430, id)[name]
			if string(values[name]) != string(value) || string(panel[name]) != string(value) ||
				string(state.Value) != string(value) || state.Source != "user" {
				t.Errorf("%s %s = %s, panel %s, state %+v", id, name, values[name], panel[name], state)
			}
		}
	}
	offering, _ := product.Get(meshy75Image1430)
	encoded, _ := json.Marshal(store.OfferingOverrides(parameterScope1430, meshy75Image1430))
	quote, err := offering.DefaultNativeQuote(encoded)
	plain, plainErr := offering.DefaultNativeQuote(raw1430(`{}`))
	if err != nil || plainErr != nil || len(quote.Components) >= len(plain.Components) {
		t.Errorf("texture is still charged: %+v (%v), default %+v (%v)", quote, err, plain, plainErr)
	}
	if groups := sessionParameterGroups(store, product.Get)("owner", "session"); len(groups) != 3 {
		t.Errorf("the Agent is told of %+v", groups)
	}
	if after, _ := repository.LoadAgentState("owner", "session"); len(after) != len(before) {
		t.Errorf("reading stored rows: %v", after)
	}
}

// What the person said about the successor itself comes first, and so does a
// restored default; the Agent's own value for it does not outrank the person.
func TestOwnMeshy75ValuesComeFirst_1430(t *testing.T) {
	t.Parallel()
	store, _, _ := parameterStore1430(t)
	save1430(t, store, meshy71Image1430, params1430{
		"should_texture": raw1430("false"), "pose_mode": raw1430(`"t-pose"`), "target_formats": raw1430(`["glb"]`)})
	save1430(t, store, meshy75Image1430, params1430{"should_texture": raw1430("true"), "pose_mode": raw1430("null")})
	states := store.OfferingStates(parameterScope1430, meshy75Image1430)
	if string(states["should_texture"].Value) != "true" || states["pose_mode"].Source != "default" {
		t.Errorf("states = %+v", states)
	}

	store, _, _ = parameterStore1430(t)
	save1430(t, store, meshy71Image1430, params1430{"should_texture": raw1430("false")})
	if err := store.SetAgentOffering(parameterScope1430, meshy75Image1430, params1430{"should_texture": raw1430("true")}, nil); err != nil {
		t.Fatal(err)
	}
	if state := store.OfferingStates(parameterScope1430, meshy75Image1430)["should_texture"]; string(state.Value) != "false" || state.Source != "user" {
		t.Errorf("the Agent's value outranked the person's: %+v", state)
	}
}

// Only what the successor lets the person set to that value is carried; the
// Agent's values and undeclared or invalid ones are not, and of two retired
// models with one successor the later one speaks, its restored default too.
func TestOnlyValidValuesAreCarried_1430(t *testing.T) {
	t.Parallel()
	store, _, _ := parameterStore1430(t)
	save1430(t, store, meshy71Image1430, params1430{
		"should_texture": raw1430(`"no"`), "pose_mode": raw1430(`"handstand"`), "gone": raw1430("1"),
		"ai_model": raw1430(`"meshy-7.1"`)})
	if err := store.SetAgentOffering(parameterScope1430, meshy71Image1430, params1430{"should_remesh": raw1430("true")}, nil); err != nil {
		t.Fatal(err)
	}
	if states := store.OfferingStates(parameterScope1430, meshy75Image1430); len(states) != 0 {
		t.Errorf("carried %+v", states)
	}

	store, _, _ = parameterStore1430(t)
	save1430(t, store, meshy7Image1430, params1430{"pose_mode": raw1430(`"a-pose"`), "should_texture": raw1430("false")})
	save1430(t, store, meshy71Image1430, params1430{"pose_mode": raw1430(`"t-pose"`), "should_texture": raw1430("null")})
	states := store.OfferingStates(parameterScope1430, meshy75Image1430)
	if string(states["pose_mode"].Value) != `"t-pose"` || states["should_texture"].Source != "default" {
		t.Errorf("states = %+v", states)
	}
}

// Restoring a default on one shape restores it on its model family, where only
// a carried value applied (#759).
func TestRestoringADefaultClearsTheCarriedFamilyValue_1430(t *testing.T) {
	t.Parallel()
	store, _, _ := parameterStore1430(t)
	for _, id := range []string{meshy71Image1430, meshy71Views1430} {
		save1430(t, store, id, params1430{"should_texture": raw1430("false")})
	}
	restore := params1430{"should_texture": raw1430("null")}
	if _, err := store.SetUserOfferingFamily(parameterScope1430, meshy75Image1430, restore,
		map[string]map[string]json.RawMessage{meshy75Views1430: restore}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{meshy75Image1430, meshy75Views1430} {
		if state := store.OfferingStates(parameterScope1430, id)["should_texture"]; state.Source != "default" {
			t.Errorf("%s still reads %+v", id, state)
		}
	}
}

// A store without the declaration reads as before.
func TestNoDeclarationCarriesNothing_1430(t *testing.T) {
	t.Parallel()
	_, repository, _ := parameterStore1430(t)
	store := agentparams.NewPersistentParameterStore(repository, nil)
	store.CarryUserValues(nil, nil)
	save1430(t, store, meshy71Image1430, params1430{"should_texture": raw1430("false")})
	if values := store.OfferingOverrides(parameterScope1430, meshy75Image1430); len(values) != 0 {
		t.Errorf("carried %v", values)
	}
}
