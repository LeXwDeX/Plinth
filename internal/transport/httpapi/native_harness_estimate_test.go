package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func nativeDeliveryHTTPTestCatalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "catalog", "default_catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	discovery := doc["application"].(map[string]any)["provider_discovery"].(map[string]any)
	for _, item := range doc["offerings"].([]any) {
		o := item.(map[string]any)
		if o["id"] != "tripo/processing/rigging" && o["id"] != "tripo/processing/texture" {
			continue
		}
		o["enabled"] = true
		registered := false
		for _, model := range discovery["legacy_models"].([]any) {
			if model.(map[string]any)["model_id"] == o["model_id"] {
				registered = true
			}
		}
		if !registered {
			discovery["legacy_models"] = append(discovery["legacy_models"].([]any), map[string]any{"model_id": o["model_id"], "provider_key": "tripo"})
		}
	}
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	c, err := catalog.Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHarnessPublicEstimateIncludesMissingFixedNativeFormatsWithoutChangingSelection(t *testing.T) {
	t.Parallel()
	defaultCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		operation, id string
		credits       int
		// native is the total of the native quote (#626) in unit; the legacy
		// estimate is then left out of the view.
		native, unit string
	}{
		// 25 for the rig and 10 for each of the two fixed exports (GLB and FBX, #305).
		{"rigging", "tripo/processing/rigging", 0, "45", "tripo.credit"},
		{"rigging", "tripo/processing/rigging-v3", 0, "45", "tripo.credit"},
		{"retexture", "tripo/processing/texture", 0, "80", "tripo.credit"},
		// Meshy rigging is priced natively at 5 since the 2026-12-02 #626 batch;
		// Meshy retexture since #1025: 10 base plus 5 for the default 8K texture.
		{"rigging", "meshy/processing/rigging", 0, "5", "meshy.credit"},
		{"retexture", "meshy/processing/retexture", 0, "15", "meshy.credit"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			c := defaultCatalog
			o, _ := c.Get(schema.OfferingID(tc.id))
			_, handler, cookie, session := grantTestBrowserWithCatalog(t, nil, []string{"user"}, c)
			before := harnessWorkSet(t, handler, cookie, session)
			selected := harness.Selection{OperationID: tc.operation, OfferingID: tc.id, OfferingRevision: o.Revision, EnabledOperations: []string{tc.operation}, FixedParameters: map[string]json.RawMessage{}, Sources: []harness.Source{}, FillableParameters: []string{}}
			body, _ := json.Marshal(map[string]any{"expected_revision": 0, "selection": selected})
			put := grantTestRequest(t, handler, cookie, http.MethodPut, harnessPath(session), string(body), "")
			if put.Code != http.StatusOK {
				t.Fatalf("PUT=%d %s", put.Code, put.Body.String())
			}
			response := grantTestRequest(t, handler, cookie, http.MethodGet, harnessPath(session), "", "")
			if response.Code != http.StatusOK {
				t.Fatalf("GET=%d %s", response.Code, response.Body.String())
			}
			var view struct {
				Credits   *int                `json:"estimated_credits"`
				PriceMode string              `json:"price_mode"`
				Native    *schema.NativeQuote `json:"native_quote"`
				Selection harness.Selection   `json:"selection"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
				t.Fatal(err)
			}
			if tc.native != "" {
				if view.PriceMode != "native" || view.Credits != nil || view.Native == nil || view.Native.Unit != tc.unit || view.Native.TotalAmount != tc.native {
					t.Fatalf("public native estimate want=%s: %s", tc.native, response.Body.String())
				}
			} else if view.Credits == nil || *view.Credits != tc.credits || view.Native != nil {
				t.Fatalf("public estimate want=%d: %s", tc.credits, response.Body.String())
			}
			if len(view.Selection.FixedParameters) != 0 {
				t.Fatalf("estimate mutated selection: %+v", view.Selection)
			}
			if after := harnessWorkSet(t, handler, cookie, session); after != before {
				t.Fatal("estimate created work")
			}
		})
	}
}

func TestNativePublicDiscoveryListsEnabledTripoProcessingAndKeepsPrivateProtocolServerSide(t *testing.T) {
	t.Parallel()
	for _, enabled := range []bool{false, true} {
		var c *catalog.Catalog
		if enabled {
			c = nativeDeliveryHTTPTestCatalog(t)
		}
		_, handler, _, _ := newHTTPHarnessWithCatalogOverride(t, []string{"admin"}, nil, nil, nil, nil, c)
		for _, path := range []string{"/api/v1/schema", "/api/v1/offerings", "/api/providers?capability=rigging&projection=extended", "/api/providers?capability=retexture&projection=extended", "/api/providers?capability=animation&projection=extended"} {
			payload := fetchSurface(t, handler, path)
			assertNoCostSentinels(t, path, payload)
			for _, private := range []string{`"provider_options"`, `"native_conversion"`, `"source_alias"`, `"response_aliases"`, `models/convert`, `animations/rig`} {
				if bytes.Contains(payload, []byte(private)) {
					t.Fatalf("%s leaked private declaration %s", path, private)
				}
			}
		}
		for _, tc := range []struct {
			capability, model string
			upper             string
		}{{"rigging", "tripo-rigging", "45"}, {"rigging", "tripo-rigging-v3", "45"}, {"retexture", "tripo-texture", "80"}, {"animation", "tripo-animation", "10"}} {
			// All four are priced natively in Tripo credits since #626: the public
			// Offering carries the upper native quote (every fixed export included,
			// a flat 10 for the Retarget) and no legacy maximum.
			// #186 route B (2026-10-20): all four are enabled in the default Schema.
			wantEnabled := true
			for _, projection := range []string{"", "&projection=extended"} {
				var discovered struct {
					Providers []struct {
						ID string `json:"id"`
					} `json:"providers"`
				}
				if err := json.Unmarshal(fetchSurface(t, handler, "/api/providers?capability="+tc.capability+projection), &discovered); err != nil {
					t.Fatal(err)
				}
				found := false
				for _, provider := range discovered.Providers {
					if provider.ID == tc.model {
						found = true
					}
				}
				if found != wantEnabled {
					t.Fatalf("model %s projection=%q advertised=%v enabled=%v", tc.model, projection, found, wantEnabled)
				}
			}
			found := false
			var offerings struct {
				Offerings []struct {
					Model     string              `json:"model_id"`
					Maximum   *int                `json:"maximum_estimated_credits"`
					PriceMode string              `json:"price_mode"`
					Upper     *schema.NativeQuote `json:"upper_native_quote"`
				} `json:"offerings"`
			}
			if err := json.Unmarshal(fetchSurface(t, handler, "/api/v1/offerings?capability="+tc.capability), &offerings); err != nil {
				t.Fatal(err)
			}
			for _, offering := range offerings.Offerings {
				if offering.Model == tc.model {
					found = true
					if offering.Maximum != nil || offering.PriceMode != "native" || offering.Upper == nil || offering.Upper.Unit != "tripo.credit" || offering.Upper.TotalAmount != tc.upper {
						t.Fatalf("price of %s: maximum=%v mode=%q upper=%+v", tc.model, offering.Maximum, offering.PriceMode, offering.Upper)
					}
				}
			}
			if found != wantEnabled {
				t.Fatalf("model %s publicly listed=%v enabled=%v", tc.model, found, wantEnabled)
			}
		}
	}
}
