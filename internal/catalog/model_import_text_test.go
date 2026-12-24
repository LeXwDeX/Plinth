package catalog_test

import (
	"strings"
	"testing"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// Every refusal reason and every import notice has a Schema text in both
// languages. The wording lives only in the Schema (#1029): Go names a reason by
// its stable code and key and keeps no sentence of its own.
func TestImportReasonAndNoticeTextsAreInTheSchemaInBothLanguages(t *testing.T) {
	application := applicationOf(t, defaultCatalogDocument(t))
	messages := application["content"].(map[string]any)["messages"].(map[string]any)
	english := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["messages"].(map[string]any)
	for _, code := range schemacontract.ImportReasons() {
		key := schemacontract.ImportReasonKey(code)
		zh, _ := messages[key].(string)
		en, _ := english[key].(string)
		if strings.TrimSpace(zh) == "" || strings.TrimSpace(en) == "" {
			t.Errorf("reason %s has no text in both languages", key)
			continue
		}
		if schemacontract.ImportReasonHasDetail(code) != strings.Contains(zh, "{detail}") || strings.Contains(en, "{detail}") != strings.Contains(zh, "{detail}") {
			t.Errorf("%s: {detail} must appear in both languages exactly when the reason takes an argument", key)
		}
	}
	if zh, _ := messages["failure.reason.import_draco"].(string); !strings.Contains(zh, "Draco") {
		t.Errorf("the Draco reason must name Draco: %q", zh)
	}
	for _, code := range schemacontract.ImportNotices() {
		key := "task.notice." + code
		if zh, _ := messages[key].(string); strings.TrimSpace(zh) == "" {
			t.Errorf("notice %s has no text", key)
		}
		if en, _ := english[key].(string); strings.TrimSpace(en) == "" {
			t.Errorf("notice %s has no English text", key)
		}
	}
	// "已忽略骨骼与动画" is the contract of the motion notice.
	if zh := messages["task.notice.import_ignored_motion"].(string); !strings.Contains(zh, "已忽略骨骼与动画") {
		t.Errorf("the motion notice must say what was ignored: %q", zh)
	}
}

func TestImportReasonCopyKeepsItsPlaceholder(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(messages, english map[string]any){
		"a detail reason loses {detail}": func(messages, _ map[string]any) {
			messages["failure.reason.import_format_mismatch"] = "无法导入：文件头不符。"
		},
		"an English detail reason loses {detail}": func(_, english map[string]any) {
			english["failure.reason.import_required_extension"] = "Cannot import."
		},
		"a plain reason gains a placeholder": func(messages, _ map[string]any) {
			messages["failure.reason.import_draco"] = "无法导入 {detail}。"
		},
	} {
		t.Run(name, func(t *testing.T) {
			document := defaultCatalogDocument(t)
			application := applicationOf(t, document)
			edit(
				application["content"].(map[string]any)["messages"].(map[string]any),
				application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["messages"].(map[string]any),
			)
			if _, err := loadDocument(t, document); err == nil || !strings.Contains(err.Error(), "failure.reason.import_") {
				t.Fatalf("err = %v, want a rejection naming the reason message", err)
			}
		})
	}
}
