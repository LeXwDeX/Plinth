package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

type agentParamsStateProjection struct {
	Params          map[string]json.RawMessage            `json:"params"`
	ParameterStates map[string]agentparams.ParameterState `json:"parameter_states"`
}

func agentParamsStateCall(t *testing.T, server *Server, method, offeringID, body string) agentParamsStateProjection {
	t.Helper()
	target := "/api/v1/agent/params?scope=session&offering_id=" + url.QueryEscape(offeringID)
	response := httptest.NewRecorder()
	if method == http.MethodPut {
		server.agentParamsPut(response, httptest.NewRequest(method, target, strings.NewReader(body)), "owner")
	} else {
		server.agentParamsGet(response, httptest.NewRequest(method, target, nil), "owner")
	}
	var result agentParamsStateProjection
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil {
		t.Fatalf("%s %s %s: %d %s", method, offeringID, body, response.Code, response.Body.String())
	}
	return result
}

const (
	family759Text      = "tripo/tripo-v3.1-full/text-to-3d"
	family759Image     = "tripo/tripo-v3.1-full/image-to-3d"
	family759Multiview = "tripo/tripo-v3.1-multiview/image-to-3d"
	family759OtherFam  = "tripo/tripo-p2/image-to-3d"
)

// #759: the person turned texture off in the settings panel while it showed
// Tripo v3.1 text-to-3d, then attached a picture and the Agent ran Tripo v3.1
// image-to-3d: the frozen input carried texture on, because the person's value
// was kept under the text-to-3d Offering only. A panel value is the person's
// choice for the model: it holds for every step shape the Catalog declares in
// the same model_family (same Provider and domain) that declares the same
// parameter for the person, and the Agent's own value for that shape does not
// override it.
func TestPanelValueHoldsForEveryShapeOfTheSameModelFamily(t *testing.T) {
	t.Parallel()
	server, _ := newAgentParamsQuoteServer(t)
	scope := agentparams.ScopeKey("owner", "session")
	agentParamsStateCall(t, server, http.MethodPut, family759Text, `{"params":{"texture":false}}`)
	// The Agent later writes its own value for the shape it runs.
	if err := server.agentParams.SetAgentOffering(scope, family759Image, map[string]json.RawMessage{"texture": json.RawMessage(`true`)}, nil); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{family759Image, family759Multiview} {
		got := agentParamsStateCall(t, server, http.MethodGet, id, "")
		state := got.ParameterStates["texture"]
		if state.Source != "user" || string(state.Value) != "false" || string(got.Params["texture"]) != "false" {
			t.Fatalf("%s: texture state %+v, param %s; want the person's false", id, state, got.Params["texture"])
		}
		// What a generation call for this shape starts from (internal/app offeringParameterValues).
		if start := server.agentParams.OfferingOverridesExcept(scope, id, nil); string(start["texture"]) != "false" {
			t.Fatalf("%s: a new input starts with texture %s, want the person's false", id, start["texture"])
		}
	}
}

// A family member only takes the parameters it declares for the person:
// text-to-3d's negative prompt does not reach image-to-3d or multiview.
func TestPanelValueSkipsParametersAShapeDoesNotDeclare(t *testing.T) {
	t.Parallel()
	server, _ := newAgentParamsQuoteServer(t)
	agentParamsStateCall(t, server, http.MethodPut, family759Text, `{"params":{"texture":false,"negative_prompt":"blurry"}}`)
	if got := agentParamsStateCall(t, server, http.MethodGet, family759Text, ""); string(got.Params["negative_prompt"]) != `"blurry"` {
		t.Fatalf("the selected Offering lost its negative prompt: %s", got.Params["negative_prompt"])
	}
	for _, id := range []string{family759Image, family759Multiview} {
		got := agentParamsStateCall(t, server, http.MethodGet, id, "")
		if _, leaked := got.Params["negative_prompt"]; leaked {
			t.Fatalf("%s: negative_prompt is not declared by this shape yet shows %s", id, got.Params["negative_prompt"])
		}
		if _, leaked := got.ParameterStates["negative_prompt"]; leaked {
			t.Fatalf("%s: negative_prompt state %+v", id, got.ParameterStates["negative_prompt"])
		}
	}
}

// Another model family of the same Provider and domain (Tripo P2) keeps its
// own values.
func TestPanelValueLeavesAnotherModelFamilyAlone(t *testing.T) {
	t.Parallel()
	server, _ := newAgentParamsQuoteServer(t)
	agentParamsStateCall(t, server, http.MethodPut, family759Text, `{"params":{"texture":false}}`)
	got := agentParamsStateCall(t, server, http.MethodGet, family759OtherFam, "")
	if got.ParameterStates["texture"].Source == "user" || string(got.Params["texture"]) == "false" {
		t.Fatalf("%s is another model family, yet holds the person's texture: %+v %s", family759OtherFam, got.ParameterStates["texture"], got.Params["texture"])
	}
}

// Restoring the default on one shape restores it for the whole family, the
// Agent's value on a member included (a cleared pin never resurrects it).
func TestPanelRestoreDefaultClearsTheFamily(t *testing.T) {
	t.Parallel()
	server, _ := newAgentParamsQuoteServer(t)
	scope := agentparams.ScopeKey("owner", "session")
	agentParamsStateCall(t, server, http.MethodPut, family759Text, `{"params":{"texture":false}}`)
	if err := server.agentParams.SetAgentOffering(scope, family759Image, map[string]json.RawMessage{"texture": json.RawMessage(`false`)}, nil); err != nil {
		t.Fatal(err)
	}
	agentParamsStateCall(t, server, http.MethodPut, family759Text, `{"params":{"texture":null}}`)
	for _, id := range []string{family759Text, family759Image, family759Multiview} {
		got := agentParamsStateCall(t, server, http.MethodGet, id, "")
		if state := got.ParameterStates["texture"]; state.Source != "default" || string(got.Params["texture"]) != "" {
			t.Fatalf("%s: texture %+v / %s after the person restored the default", id, state, got.Params["texture"])
		}
		if _, held := server.agentParams.OfferingOverridesExcept(scope, id, nil)["texture"]; held && string(server.agentParams.OfferingOverridesExcept(scope, id, nil)["texture"]) != "null" {
			t.Fatalf("%s: a new input still starts with texture %s", id, server.agentParams.OfferingOverridesExcept(scope, id, nil)["texture"])
		}
	}
}

// The selected Offering and its family members are one write: when a member
// cannot take it (the per-session key bound), the PUT fails and no Offering,
// the selected one included, keeps a new value.
func TestPanelFamilyWriteFailsWhole(t *testing.T) {
	t.Parallel()
	server, _ := newAgentParamsQuoteServer(t)
	scope := agentparams.ScopeKey("owner", "session")
	filler := map[string]json.RawMessage{}
	// All but two of the session's rows are taken: the selected Offering
	// fits, its two family members do not both fit.
	for i := 0; i < agentparams.MaxKeysPerScope-2; i++ {
		filler["p"+strconv.Itoa(i)] = json.RawMessage(`true`)
	}
	if err := server.agentParams.SetUserOffering(scope, "other/filler", filler); err != nil {
		t.Fatal(err)
	}
	target := "/api/v1/agent/params?scope=session&offering_id=" + url.QueryEscape(family759Text)
	response := httptest.NewRecorder()
	server.agentParamsPut(response, httptest.NewRequest(http.MethodPut, target, strings.NewReader(`{"params":{"texture":false}}`)), "owner")
	if response.Code < 400 {
		t.Fatalf("a family write past the key bound answered %d %s", response.Code, response.Body.String())
	}
	for _, id := range []string{family759Text, family759Image, family759Multiview} {
		if state := agentParamsStateCall(t, server, http.MethodGet, id, "").ParameterStates["texture"]; state.Source == "user" {
			t.Fatalf("%s kept %+v from a failed family write", id, state)
		}
	}
}

// The input pictures of a step are not the person's preference and never
// become a panel value, so they cannot reach a family member. Result details'
// "generate again" writes back the task's public input, which withholds
// reference_assets; a direct PUT of reference_assets is refused before any
// write (asset parameters are not adjustable). reference_views is a setting
// of the multiview shape alone: no other member of its family declares it,
// so it stays on that shape.
func TestPanelFamilyWriteNeverCarriesInputPictures(t *testing.T) {
	t.Parallel()
	server, taskCatalog := newAgentParamsQuoteServer(t)
	scope := agentparams.ScopeKey("owner", "session")
	image, ok := taskCatalog.Get(generation.OfferingID(family759Image))
	if !ok {
		t.Fatalf("%s is not in the default catalog", family759Image)
	}
	view := publicTaskInput(generation.Task{Offering: image, Input: json.RawMessage(`{"reference_assets":["asset-1"],"texture":false}`)})
	if view == nil || string(view.Parameters["texture"]) != "false" {
		t.Fatalf("the public input lost its settings: %+v", view)
	}
	if _, leaked := view.Parameters["reference_assets"]; leaked {
		t.Fatalf("the public input that generate again writes back carries reference_assets: %s", view.Parameters["reference_assets"])
	}
	for _, tc := range []struct{ id, body string }{
		{family759Image, `{"params":{"reference_assets":["asset-1"]}}`},
		{family759Multiview, `{"params":{"reference_assets":["asset-1","asset-2"]}}`},
	} {
		response := httptest.NewRecorder()
		server.agentParamsPut(response, httptest.NewRequest(http.MethodPut,
			"/api/v1/agent/params?scope=session&offering_id="+url.QueryEscape(tc.id), strings.NewReader(tc.body)), "owner")
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s: reference_assets PUT answered %d %s", tc.id, response.Code, response.Body.String())
		}
	}
	if held := server.agentParams.OfferingIDs(scope); len(held) != 0 {
		t.Fatalf("a refused reference_assets write left values for %v", held)
	}
	agentParamsStateCall(t, server, http.MethodPut, family759Multiview, `{"params":{"reference_views":["front","back"]}}`)
	if held := server.agentParams.OfferingIDs(scope); len(held) != 1 || held[0] != family759Multiview {
		t.Fatalf("reference_views reached another shape: %v", held)
	}
}
