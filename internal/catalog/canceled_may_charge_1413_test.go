package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1413: the text is optional for a custom Catalog, and a declared one carries
// no placeholder.
func TestCanceledMayChargeTextIsOptional1413(t *testing.T) {
	t.Parallel()
	key := schema.FailureReasonCanceledByUserMayCharge
	document := defaultCatalogDocument(t)
	application := applicationOf(t, document)
	messages := application["content"].(map[string]any)["messages"].(map[string]any)
	english := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["messages"].(map[string]any)
	if messages[key] == nil || english[key] == nil {
		t.Fatalf("%s is missing: zh=%v en=%v", key, messages[key], english[key])
	}
	messages[key] = "你停止了 {detail}。"
	if _, err := loadDocument(t, document); err == nil || !strings.Contains(err.Error(), key) {
		t.Fatalf("err = %v, want a rejection naming the message", err)
	}
	delete(messages, key)
	delete(english, key)
	if _, err := loadDocument(t, document); err != nil {
		t.Fatalf("a Catalog without the text does not load: %v", err)
	}
}
