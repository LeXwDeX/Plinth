package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelimport"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// Every refusal reason and every import notice has a Schema text in both
// languages, and the default-language text is exactly the sentence the Go side
// shows in logs and Agent tools: the wording lives in the Schema, so a change
// to either side that is not mirrored fails here.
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
		if want := modelimport.ReasonText(code, "{detail}"); zh != want {
			t.Errorf("%s: the Schema says %q but modelimport says %q", key, zh, want)
		}
		if schemacontract.ImportReasonHasDetail(code) != strings.Contains(zh, "{detail}") || strings.Contains(en, "{detail}") != strings.Contains(zh, "{detail}") {
			t.Errorf("%s: {detail} must appear in both languages exactly when the reason takes an argument", key)
		}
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
