package app

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/providers"
)

// #1480: Alibaba Cloud Model Studio needs both its key and its address (which
// holds the customer's workspace ID, so there is no default). With either
// missing the connection is not registered; the start and the other Providers
// go on.
func TestBailianImagesNeedTheirKeyAndAddress(t *testing.T) {
	t.Parallel()
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	const address, key = "https://workspace.example/compatible-mode/v1", "bailian-secret-key"
	for name, test := range map[string]struct {
		settings   map[string]string
		registered bool
		warned     bool
	}{
		"neither":      {map[string]string{}, false, false},
		"address only": {map[string]string{"dashscope_base_url": address}, false, false},
		"key only":     {map[string]string{"dashscope_api_key": key}, false, true},
		"both":         {map[string]string{"dashscope_api_key": key, "dashscope_base_url": address}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			registry := providers.NewRegistry()
			test.settings["openai_api_key"] = "openai-key"
			if err := registerProviders(Config{ProviderMode: "live", RuntimeSettings: test.settings}, c, registry, geminiStubInputs{}, nil, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(registry.Keys(), "bailian-images.v1"); got != test.registered {
				t.Errorf("registered = %v, want %v (%v)", got, test.registered, registry.Keys())
			}
			if !slices.Contains(registry.Keys(), "openai-images.v1") {
				t.Errorf("the OpenAI connection is gone: %v", registry.Keys())
			}
			if got := strings.Contains(logs.String(), "missing_settings=DASHSCOPE_BASE_URL"); got != test.warned {
				t.Errorf("startup warning = %v, want %v: %s", got, test.warned, logs.String())
			}
			if strings.Contains(logs.String(), key) {
				t.Errorf("startup log leaks the key: %s", logs.String())
			}
		})
	}
}
