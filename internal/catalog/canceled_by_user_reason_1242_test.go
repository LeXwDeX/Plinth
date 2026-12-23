package catalog_test

import (
	"strings"
	"testing"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// #1242: a Task the person stopped reads a Schema sentence of its own in both
// languages, not the upstream refusal text, and the sentence names no
// placeholder.
func TestCanceledByUserReasonIsInTheSchemaInBothLanguages1242(t *testing.T) {
	application := applicationOf(t, defaultCatalogDocument(t))
	messages := application["content"].(map[string]any)["messages"].(map[string]any)
	english := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["messages"].(map[string]any)
	key := schemacontract.FailureReasonCanceledByUser
	zh, _ := messages[key].(string)
	en, _ := english[key].(string)
	if strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" || zh == en {
		t.Fatalf("%s must have its own text in both languages: zh=%q en=%q", key, zh, en)
	}
	if rejected, _ := messages["failure.rejected"].(string); zh == rejected {
		t.Fatalf("%s reads as the upstream refusal: %q", key, zh)
	}
	for _, text := range []string{zh, en} {
		if strings.ContainsAny(text, "{}") {
			t.Errorf("%s must be a plain sentence, got %q", key, text)
		}
	}
}

func TestCanceledByUserReasonKeepsNoPlaceholder1242(t *testing.T) {
	t.Parallel()
	document := defaultCatalogDocument(t)
	application := applicationOf(t, document)
	application["content"].(map[string]any)["messages"].(map[string]any)[schemacontract.FailureReasonCanceledByUser] =
		"你停止了 {detail}。"
	if _, err := loadDocument(t, document); err == nil || !strings.Contains(err.Error(), schemacontract.FailureReasonCanceledByUser) {
		t.Fatalf("err = %v, want a rejection naming the reason message", err)
	}
}
