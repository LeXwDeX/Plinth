package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/local"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

type agentParamsQuoteProjection struct {
	Params      map[string]json.RawMessage `json:"params"`
	NativeQuote *schema.NativeQuote        `json:"native_quote"`
}

func newAgentParamsQuoteServer(t *testing.T) (*Server, *catalog.Catalog) {
	t.Helper()
	repository, err := OpenMigratedTestRepository(filepath.Join(t.TempDir(), "quote.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repository.Close() })
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	assets, err := local.New(filepath.Join(t.TempDir(), "assets"))
	if err != nil {
		t.Fatal(err)
	}
	module, err := generation.New(generation.Dependencies{Conversions: generation.NoConversions, Repository: repository, Catalog: taskCatalog, Assets: assets, Providers: providers.NewRegistry()})
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{generation: module, agentParams: agentparams.NewPersistentParameterStore(repository, nil), ownsAgentSession: func(_ context.Context, owner, scope string) bool { return owner == "owner" && scope == "session" }}
	// The store runs with the Schema's per-session bounds, as the application assembles it (#759).
	bounds := taskCatalog.Application().Chat.SessionParameters
	server.agentParams.SetLimits(bounds.StoreMaxRows, bounds.StoreMaxBytes)
	return server, taskCatalog
}

func agentParamsQuoteCall(t *testing.T, server *Server, method, offeringID, body string) agentParamsQuoteProjection {
	t.Helper()
	target := "/api/v1/agent/params?scope=session&offering_id=" + url.QueryEscape(offeringID)
	response := httptest.NewRecorder()
	if method == http.MethodPut {
		server.agentParamsPut(response, httptest.NewRequest(method, target, strings.NewReader(body)), "owner")
	} else {
		server.agentParamsGet(response, httptest.NewRequest(method, target, nil), "owner")
	}
	var result agentParamsQuoteProjection
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil {
		t.Fatalf("%s %s %s: %d %s", method, offeringID, body, response.Code, response.Body.String())
	}
	return result
}

func quoteComponentIDs(quote *schema.NativeQuote) []string {
	ids := []string{}
	for _, component := range quote.Components {
		ids = append(ids, component.ID)
	}
	return ids
}

// #722: the settings panel estimate follows the saved parameters. The params
// projection carries the quote of what the request would carry (declared
// defaults under the saved values, then forced_when), the same evaluation the
// harness status and the frozen input use, so turning texture off drops every
// texture component instead of repeating the Offering's default estimate.
func TestAgentParamsProjectionQuotesTheSavedTextureSwitch(t *testing.T) {
	t.Parallel()
	_, taskCatalog := newAgentParamsQuoteServer(t)
	for _, tc := range []struct {
		offering, capability string
		off                  string
		// total is the texture-off quote where a real run fixed it (#704 E4/E5: Tripo H3 v3.1 text 60).
		// tripo/tripo-v3.1/* stay disabled in the default Catalog and are not projected.
		total string
	}{
		{"tripo/tripo-v3.1-full/text-to-3d", "text-to-3d", `{"texture":false}`, "60"},
		{"tripo/tripo-v3.1-full/image-to-3d", "image-to-3d", `{"texture":false}`, ""},
		{"tripo/tripo-v3.1-multiview/image-to-3d", "image-to-3d", `{"texture":false}`, ""},
		{"tripo/tripo-p2/text-to-3d", "text-to-3d", `{"texture":false}`, ""},
		{"tripo/tripo-p2/image-to-3d", "image-to-3d", `{"texture":false}`, ""},
		{"tripo/tripo-p2-multiview/image-to-3d", "image-to-3d", `{"texture":false}`, ""},
		// Meshy multiview: forced_when turns the advised 8K texture_resolution into 2K without texture.
		{"meshy/meshy-7.1-multiview/image-to-3d", "image-to-3d", `{"should_texture":false}`, ""},
	} {
		t.Run(tc.offering, func(t *testing.T) {
			// Each Offering starts from a fresh session: since #759 a panel
			// value is kept for every shape of the same model_family, so an
			// earlier row would already have turned this shape's texture off.
			server, _ := newAgentParamsQuoteServer(t)
			offering, ok := taskCatalog.Get(schema.OfferingID(tc.offering))
			if !ok {
				t.Fatalf("offering %s is not in the default catalog", tc.offering)
			}
			defaults, err := offering.DefaultNativeQuote(nil)
			if err != nil || defaults == nil {
				t.Fatalf("default quote = %+v, %v", defaults, err)
			}
			opened := agentParamsQuoteCall(t, server, http.MethodGet, tc.offering, "")
			if opened.NativeQuote == nil || opened.NativeQuote.TotalAmount != defaults.TotalAmount {
				t.Fatalf("nothing saved: native_quote = %+v, want the default %s", opened.NativeQuote, defaults.TotalAmount)
			}
			saved := agentParamsQuoteCall(t, server, http.MethodPut, tc.offering, `{"params":`+tc.off+`}`)
			reread := agentParamsQuoteCall(t, server, http.MethodGet, tc.offering, "")
			for name, got := range map[string]*schema.NativeQuote{"put": saved.NativeQuote, "get": reread.NativeQuote} {
				if got == nil {
					t.Fatalf("%s: no native_quote for the saved texture switch", name)
				}
				for _, id := range quoteComponentIDs(got) {
					if strings.Contains(id, "texture") {
						t.Fatalf("%s: texture off still quotes %s: %+v", name, id, got)
					}
				}
				low, _ := schema.ParseNativeAmount(got.TotalAmount)
				high, _ := schema.ParseNativeAmount(defaults.TotalAmount)
				if low >= high {
					t.Fatalf("%s: texture-off estimate %s is not below the default %s", name, got.TotalAmount, defaults.TotalAmount)
				}
				if tc.total != "" && got.TotalAmount != tc.total {
					t.Fatalf("%s: texture-off estimate %s, want %s", name, got.TotalAmount, tc.total)
				}
			}
			if tc.capability != "text-to-3d" {
				return
			}
			// The estimate equals what the submitted request is quoted: Normalize then EvaluateNativeQuote.
			var input map[string]any
			_ = json.Unmarshal([]byte(tc.off), &input)
			// The request also carries the consent to the declared format conversions.
			input["prompt"], input["authorize_extra_credits"] = "a compass", true
			encoded, _ := json.Marshal(input)
			normalizedOffering, normalized, err := taskCatalog.Normalize(schema.TextTo3D, offering.ID, encoded)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := normalizedOffering.EvaluateNativeQuote(normalized)
			if err != nil || actual == nil || actual.TotalAmount != saved.NativeQuote.TotalAmount ||
				strings.Join(quoteComponentIDs(actual), ",") != strings.Join(quoteComponentIDs(saved.NativeQuote), ",") {
				t.Fatalf("panel estimate %+v, submitted quote %+v (%v)", saved.NativeQuote, actual, err)
			}
		})
	}
}

// A residue the switch hides (texture_quality) or a value forced_when rewrites
// (generate_parts forces texture off) is priced as the request carries it, not
// as it was last saved.
func TestAgentParamsProjectionQuotesEffectiveValuesNotHiddenResidue(t *testing.T) {
	t.Parallel()
	server, _ := newAgentParamsQuoteServer(t)
	const id = "tripo/tripo-v3.1-full/text-to-3d"
	// texture_quality is advised: only the Agent sets it, with a reason; the person then turns texture off.
	if err := server.agentParams.SetAgentOffering(agentparams.ScopeKey("owner", "session"), id,
		map[string]json.RawMessage{"texture_quality": json.RawMessage(`"detailed"`)}, map[string]string{"texture_quality": "a lighter texture"}); err != nil {
		t.Fatal(err)
	}
	agent := agentParamsQuoteCall(t, server, http.MethodGet, id, "")
	if agent.NativeQuote == nil || !strings.Contains(strings.Join(quoteComponentIDs(agent.NativeQuote), ","), "detailed_texture") {
		t.Fatalf("the Agent's texture_quality is not priced: %+v", agent.NativeQuote)
	}
	residue := agentParamsQuoteCall(t, server, http.MethodPut, id, `{"params":{"texture":false}}`)
	if string(residue.Params["texture_quality"]) != `"detailed"` {
		t.Fatalf("the hidden residue is gone from the projection, the test no longer covers it: %s", residue.Params["texture_quality"])
	}
	if residue.NativeQuote == nil || residue.NativeQuote.TotalAmount != "60" {
		t.Fatalf("hidden texture_quality residue priced: %+v", residue.NativeQuote)
	}
	forced := agentParamsQuoteCall(t, server, http.MethodPut, id, `{"params":{"texture":null,"generate_parts":true}}`)
	if forced.NativeQuote == nil {
		t.Fatal("no native_quote with generate_parts")
	}
	for _, component := range quoteComponentIDs(forced.NativeQuote) {
		if strings.Contains(component, "texture") {
			t.Fatalf("generate_parts forces texture off, yet %s is quoted: %+v", component, forced.NativeQuote)
		}
	}
}

// Offerings priced in platform credits (Meshy convert, which the model delivery
// auto-completion bounds in legacy credits; Meshy retexture, single image and
// rigging were the examples until #1025 and #626 priced them natively) carry no
// native quote; the projection stays as before and does not fail.
func TestAgentParamsProjectionHasNoNativeQuoteWithoutNativePricing(t *testing.T) {
	t.Parallel()
	server, _ := newAgentParamsQuoteServer(t)
	for _, id := range []string{"meshy/processing/convert", "openai/gpt-image-2/text-to-image"} {
		saved := agentParamsQuoteCall(t, server, http.MethodGet, id, "")
		if saved.NativeQuote != nil {
			t.Fatalf("%s: native_quote = %+v without native pricing", id, saved.NativeQuote)
		}
	}
	// A saved value on such an Offering still projects without a native quote
	// (the PUT path the retexture case covered before #1025).
	saved := agentParamsQuoteCall(t, server, http.MethodPut, "openai/gpt-image-2/text-to-image", `{"params":{"background":"opaque"}}`)
	if saved.NativeQuote != nil || string(saved.Params["background"]) != `"opaque"` {
		t.Fatalf("gpt-image-2: %+v", saved)
	}
}

// #1025: Meshy retexture is priced natively; the panel quotes the saved texture
// resolution as the submitted quote will: 15 at the default 8K, 10 at 2K or 4K.
func TestAgentParamsProjectionQuotesMeshyRetextureNatively1025(t *testing.T) {
	t.Parallel()
	server, _ := newAgentParamsQuoteServer(t)
	saved := agentParamsQuoteCall(t, server, http.MethodGet, "meshy/processing/retexture", "")
	if saved.NativeQuote == nil || saved.NativeQuote.Unit != "meshy.credit" || saved.NativeQuote.TotalAmount != "15" ||
		strings.Join(quoteComponentIDs(saved.NativeQuote), ",") != "texture_8k" {
		t.Fatalf("default meshy retexture quote = %+v", saved.NativeQuote)
	}
	for _, resolution := range []string{"2k", "4k"} {
		saved = agentParamsQuoteCall(t, server, http.MethodPut, "meshy/processing/retexture", `{"params":{"texture_resolution":"`+resolution+`"}}`)
		if saved.NativeQuote == nil || saved.NativeQuote.TotalAmount != "10" || len(saved.NativeQuote.Components) != 0 ||
			string(saved.Params["texture_resolution"]) != `"`+resolution+`"` {
			t.Fatalf("meshy retexture at %s: %+v", resolution, saved)
		}
	}
}

// #626: Meshy single image is priced natively; the params projection quotes
// the saved parameters (texture off drops the texture and 8K extras).
func TestAgentParamsProjectionQuotesMeshy71ImageNatively(t *testing.T) {
	t.Parallel()
	server, _ := newAgentParamsQuoteServer(t)
	saved := agentParamsQuoteCall(t, server, http.MethodGet, "meshy/meshy-7.1/image-to-3d", "")
	if saved.NativeQuote == nil || saved.NativeQuote.Unit != "meshy.credit" || saved.NativeQuote.TotalAmount != "40" ||
		strings.Join(quoteComponentIDs(saved.NativeQuote), ",") != "texture,texture_8k,ultra_geometry" {
		t.Fatalf("default meshy single image quote = %+v", saved.NativeQuote)
	}
	saved = agentParamsQuoteCall(t, server, http.MethodPut, "meshy/meshy-7.1/image-to-3d", `{"params":{"should_texture":false}}`)
	if saved.NativeQuote == nil || saved.NativeQuote.TotalAmount != "25" ||
		strings.Join(quoteComponentIDs(saved.NativeQuote), ",") != "ultra_geometry" || string(saved.Params["should_texture"]) != "false" {
		t.Fatalf("texture off meshy single image: %+v", saved)
	}
}

// The panel shows the component labels in the UI locale, like the approval
// card's quote, so an English page does not list Chinese charge names.
func TestAgentParamsProjectionQuoteFollowsTheRequestLocale(t *testing.T) {
	t.Parallel()
	server, taskCatalog := newAgentParamsQuoteServer(t)
	texts, err := catalog.NewTextLocalizer(taskCatalog.Application())
	if err != nil {
		t.Fatal(err)
	}
	server.texts = texts
	const id = "tripo/tripo-v3.1-full/text-to-3d"
	request := httptest.NewRequest(http.MethodGet, "/api/v1/agent/params?scope=session&offering_id="+url.QueryEscape(id), nil)
	request = request.WithContext(catalog.WithLocale(request.Context(), "en"))
	response := httptest.NewRecorder()
	server.agentParamsGet(response, request, "owner")
	var result agentParamsQuoteProjection
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.NativeQuote == nil || len(result.NativeQuote.Components) == 0 {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
	for _, component := range result.NativeQuote.Components {
		if serverChineseText.MatchString(component.Label) {
			t.Fatalf("component %s keeps its Chinese label %q on an English request", component.ID, component.Label)
		}
	}
}
