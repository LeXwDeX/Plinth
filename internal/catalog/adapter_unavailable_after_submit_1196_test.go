package catalog_test

import (
	"strings"
	"testing"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// #1196: the reason of an adapter that went away after the submission warns of
// a possible charge and points to the administrator, in both languages; the
// reason of one missing before the submission names no charge.
func TestAdapterUnavailableAfterSubmitWarnsOfAPossibleCharge1196(t *testing.T) {
	application := applicationOf(t, defaultCatalogDocument(t))
	messages := application["content"].(map[string]any)["messages"].(map[string]any)
	english := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["messages"].(map[string]any)
	text := func(source map[string]any, key string) string {
		value, _ := source[key].(string)
		return value
	}
	after, before := schemacontract.FailureReasonAdapterUnavailableAfterSubmit, schemacontract.FailureReasonAdapterUnavailable
	if zh := text(messages, after); !strings.Contains(zh, "可能已产生费用") || !strings.Contains(zh, "联系管理员核对") {
		t.Errorf("zh = %q", zh)
	}
	if en := text(english, after); !strings.Contains(en, "may already have been charged") || !strings.Contains(en, "administrator") {
		t.Errorf("en = %q", en)
	}
	if zh, en := text(messages, before), text(english, before); strings.Contains(zh, "费用") || strings.Contains(en, "charge") {
		t.Errorf("the reason before the submission names a charge: zh=%q en=%q", zh, en)
	}
}

func TestAdapterUnavailableAfterSubmitCopyKeepsNoPlaceholder1196(t *testing.T) {
	t.Parallel()
	document := defaultCatalogDocument(t)
	messages := applicationOf(t, document)["content"].(map[string]any)["messages"].(map[string]any)
	messages[schemacontract.FailureReasonAdapterUnavailableAfterSubmit] = "适配器 {detail} 未注册。"
	if _, err := loadDocument(t, document); err == nil || !strings.Contains(err.Error(), schemacontract.FailureReasonAdapterUnavailableAfterSubmit) {
		t.Fatalf("err = %v, want a rejection naming the reason message", err)
	}
}
