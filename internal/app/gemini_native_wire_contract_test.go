package app

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	geminigeneratecontentv1beta "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/gemini/generate-content-v1beta"
)

// #1119: Nano Banana 3 rides the native generateContent connection, declared
// in the Catalog only. GEMINI_NATIVE_BASE_URL is the gateway root; the
// Offering's endpoint adds v1beta/models/<model>:generateContent and the key
// goes in x-goog-api-key.
func TestNanoBanana3ThroughApplicationUsesTheNativeConnection(t *testing.T) {
	t.Parallel()
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	fake, err := fakeupstream.New(fakeupstream.Config{}, geminigeneratecontentv1beta.Version())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var paths, keys, authorizations []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		keys = append(keys, r.Header.Get("x-goog-api-key"))
		authorizations = append(authorizations, r.Header.Get("Authorization"))
		mu.Unlock()
		fake.ServeHTTP(w, r)
	}))
	defer server.Close()

	image := opaqueReferencePNG(t)
	registry := providers.NewRegistry()
	settings := map[string]string{"gemini_native_base_url": server.URL + "/gemini/images", "gemini_api_key": "gemini-key"}
	if err := registerProviders(Config{ProviderMode: "live", RuntimeSettings: settings}, c, registry, geminiStubInputs{image}, nil, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(registry.Keys(), "gemini-generate-content.v1beta") || slices.Contains(registry.Keys(), "gemini-images.v1") {
		t.Fatalf("registered = %v; the native address enables only the native connection", registry.Keys())
	}
	for _, capability := range []generation.Capability{generation.TextToImage, generation.ImageToImage} {
		o, _ := c.Get(generation.OfferingID("gemini/gemini-nano-banana-3/" + string(capability)))
		adapter, ok := registry.Provider(o)
		if !ok {
			t.Fatalf("%s: no adapter", o.ID)
		}
		raw := `{"prompt":"fox","aspect_ratio":"16:9","image_size":"1K"}`
		assets := map[string][]generation.InputAsset{}
		if capability == generation.ImageToImage {
			raw = `{"prompt":"fox","aspect_ratio":"16:9","image_size":"1K","reference_assets":["ref"]}`
			assets["reference_assets"] = []generation.InputAsset{{ID: "ref", MediaType: "image/png"}}
		}
		_, normalized, err := c.Normalize(capability, o.ID, []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		obs, err := adapter.Start(context.Background(), generation.StartRequest{Offering: o, Input: normalized, InputAssets: assets, AttemptID: "attempt"})
		if err != nil {
			t.Fatal(err)
		}
		if obs.Phase != generation.UpstreamCompleted || len(obs.Artifacts) != 1 || !bytes.HasPrefix(obs.Artifacts[0].Inline, []byte{0xff, 0xd8}) {
			t.Fatalf("%s observation: %#v", o.ID, obs)
		}
	}
	for index, path := range paths {
		if path != "/gemini/images/v1beta/models/gemini-nano-banana-3:generateContent" || keys[index] != "gemini-key" || authorizations[index] != "" {
			t.Errorf("request %d: path %q, x-goog-api-key %q, Authorization %q", index, path, keys[index], authorizations[index])
		}
	}
	if len(paths) != 2 {
		t.Fatalf("expected one request per capability, got %d", len(paths))
	}
}

// The native Gemini connection reads only its own address and the shared key
// (#1124: the chat/completions Gemini connection and its GEMINI_BASE_URL are no
// longer declared). A key with no native address registers nothing and the
// startup log names the missing variable without the key; a GEMINI_BASE_URL
// left in the environment of an older deployment is not a declared setting, so
// it neither enables the connection nor fails the start.
func TestGeminiConnectionsAreRegisteredByTheirOwnAddresses(t *testing.T) {
	t.Parallel()
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		settings        map[string]string
		wantRegistered  []string
		wantUnavailable []string
		wantMissing     string
	}{
		"key only": {
			map[string]string{"gemini_api_key": "gemini-secret-key"},
			nil, []string{"gemini-generate-content.v1beta", "gemini-images.v1"}, "missing_settings=GEMINI_NATIVE_BASE_URL"},
		"key and a leftover chat address": {
			map[string]string{"gemini_api_key": "gemini-secret-key", "gemini_base_url": "https://gateway.example/v1"},
			nil, []string{"gemini-generate-content.v1beta", "gemini-images.v1"}, "missing_settings=GEMINI_NATIVE_BASE_URL"},
		"key and native address": {
			map[string]string{"gemini_api_key": "gemini-secret-key", "gemini_native_base_url": "https://gateway.example"},
			[]string{"gemini-generate-content.v1beta"}, []string{"gemini-images.v1"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			registry := providers.NewRegistry()
			settings := map[string]string{"openai_api_key": "openai-key"}
			for key, value := range tc.settings {
				settings[key] = value
			}
			if err := registerProviders(Config{ProviderMode: "live", RuntimeSettings: settings}, c, registry, geminiStubInputs{}, nil, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
				t.Fatal(err)
			}
			for _, key := range tc.wantRegistered {
				if !slices.Contains(registry.Keys(), key) {
					t.Errorf("registered = %v, want %s", registry.Keys(), key)
				}
			}
			for _, key := range tc.wantUnavailable {
				if slices.Contains(registry.Keys(), key) {
					t.Errorf("registered = %v, %s must stay unregistered", registry.Keys(), key)
				}
			}
			if tc.wantMissing != "" && !strings.Contains(logs.String(), tc.wantMissing) {
				t.Errorf("startup log lacks %q: %s", tc.wantMissing, logs.String())
			}
			if strings.Contains(logs.String(), "gemini-secret-key") {
				t.Errorf("startup log leaks the key: %s", logs.String())
			}
		})
	}
}
