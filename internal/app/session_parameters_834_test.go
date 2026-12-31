package app

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
)

// #834: Tripo P2 no longer offers texture_version v2.5-20250123 (the official
// API answers HTTP 400, code 2015 since 2026-12-01). A session that stored it
// earlier keeps reading: the store does not judge values on read, and the
// Agent's parameter block shows the stored value as written next to the
// session's other values, so nothing is silently replaced. The next
// generation call is then refused by the Schema with the parameter named
// (tripo_upstream_a_834_test.go in the catalog package), which is the one
// step the person or the Agent has to take.
func TestSessionReadsAStoredRetiredTextureVersion_834(t *testing.T) {
	t.Parallel()
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const p2 = "tripo/tripo-p2/text-to-3d"
	store := agentparams.NewStore()
	scope := agentparams.ScopeKey("owner", "session")
	if err := store.SetAgentOffering(scope, p2, map[string]json.RawMessage{
		"texture_version": json.RawMessage(`"v2.5-20250123"`),
		"face_limit":      json.RawMessage(`2000`),
	}, map[string]string{"texture_version": "旧会话的选择", "face_limit": "游戏预算"}); err != nil {
		t.Fatal(err)
	}
	groups := sessionParameterGroups(store, loaded.Get)("owner", "session")
	if len(groups) != 1 {
		t.Fatalf("a retired value made the session read fail or vanish: %+v", groups)
	}
	values := map[string]string{}
	for _, parameter := range groups[0].Parameters {
		values[parameter.Label] = parameter.Value
	}
	if values["纹理模型版本"] != "v2.5-20250123" {
		t.Errorf("the stored texture version was replaced or dropped: %+v", groups[0].Parameters)
	}
	if values["面数上限"] != "2000" {
		t.Errorf("the session's other values were lost with it: %+v", groups[0].Parameters)
	}
	offering, _ := loaded.Get(p2)
	if got := store.OfferingOverrides(scope, p2)["texture_version"]; string(got) != `"v2.5-20250123"` {
		t.Errorf("the stored value was rewritten: %s (offering %s)", got, offering.ID)
	}
}
