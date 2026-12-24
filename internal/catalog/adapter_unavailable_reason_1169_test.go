package catalog_test

import (
	"strings"
	"testing"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// #1169: a Task whose adapter is not registered fails with a Schema reason,
// not a Go sentence. Both languages carry it as one plain sentence that names
// no placeholder (and so no adapter key).
func TestAdapterUnavailableReasonIsInTheSchemaInBothLanguages1169(t *testing.T) {
	application := applicationOf(t, defaultCatalogDocument(t))
	messages := application["content"].(map[string]any)["messages"].(map[string]any)
	english := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["messages"].(map[string]any)
	key := schemacontract.FailureReasonAdapterUnavailable
	zh, _ := messages[key].(string)
	en, _ := english[key].(string)
	if strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" || zh == en {
		t.Fatalf("%s must have its own text in both languages: zh=%q en=%q", key, zh, en)
	}
	for _, text := range []string{zh, en} {
		if strings.ContainsAny(text, "{}") {
			t.Errorf("%s must be a plain sentence, got %q", key, text)
		}
	}
}

func TestAdapterUnavailableReasonCopyKeepsNoPlaceholder1169(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(messages, english map[string]any){
		"the Chinese text gains {detail}": func(messages, _ map[string]any) {
			messages[schemacontract.FailureReasonAdapterUnavailable] = "适配器 {detail} 未注册。"
		},
		"the English text gains {detail}": func(_, english map[string]any) {
			english[schemacontract.FailureReasonAdapterUnavailable] = "Adapter {detail} is not registered."
		},
	} {
		t.Run(name, func(t *testing.T) {
			document := defaultCatalogDocument(t)
			application := applicationOf(t, document)
			edit(
				application["content"].(map[string]any)["messages"].(map[string]any),
				application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["messages"].(map[string]any),
			)
			if _, err := loadDocument(t, document); err == nil || !strings.Contains(err.Error(), "failure.reason.adapter_unavailable") {
				t.Fatalf("err = %v, want a rejection naming the reason message", err)
			}
		})
	}
}
