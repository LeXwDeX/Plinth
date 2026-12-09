package catalog

import (
	"github.com/LeXwDeX/Plinth/internal/schema"
	"testing"
)

func TestLocalModelConnectionHasNoNetworkSettings(t *testing.T) {
	for _, name := range []string{"valid", "valid without import", "base", "key", "auth", "timeout", "http", "conditional", "error mapping", "status mapping", "capability", "import only"} {
		t.Run(name, func(t *testing.T) {
			c := ProviderConnectionSchema{ID: "local", Protocol: "local-model", AdapterKey: "local.model", Capabilities: []schema.Capability{schema.FormatConversion, schema.ModelImport}}
			switch name {
			case "base":
				c.BaseURLSetting = "base"
			case "key":
				c.APIKeySetting = "key"
			case "auth":
				c.AuthHeader = "Authorization"
			case "timeout":
				c.RequestTimeoutSeconds = 1
			case "http":
				c.AllowHTTPAssets = true
			case "conditional":
				c.ConditionalCapabilities = []ProviderConditionalCapabilitySchema{{Capabilities: []schema.Capability{schema.FormatConversion}, AllOfSettings: []string{"key"}}}
			case "error mapping":
				c.ErrorMapping = &schema.ErrorMapping{}
			case "status mapping":
				c.StatusMapping = &schema.StatusMapping{}
			case "capability":
				c.Capabilities = []schema.Capability{schema.TextTo3D}
			case "valid without import":
				// A Schema from before #949 keeps loading.
				c.Capabilities = []schema.Capability{schema.FormatConversion}
			case "import only":
				c.Capabilities = []schema.Capability{schema.ModelImport}
			}
			err := validateProviderConnections(RuntimeSchema{ProviderConnections: []ProviderConnectionSchema{c}})
			if (err == nil) != (name == "valid" || name == "valid without import") {
				t.Fatalf("unexpected local connection result: %v", err)
			}
		})
	}
}
