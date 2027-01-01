package generationtool_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1343: a paid main model whose conversion is refused reports a charge. The
// Agent reads the charge notice, the same cause the task card shows and its next
// step, in the turn's locale, and never that the step "was not run".
func TestChargedFailureTellsTheAgentTheCauseAndTheNextStep(t *testing.T) {
	t.Parallel()
	application, texts := localeFixture(t)
	tool := application.Chat.Tools[0]
	read := func(t *testing.T, locale string, failure generation.Failure) string {
		t.Helper()
		gateway := failingTaskGateway(tool, failure)
		gateway.tasks[0].Offering = generation.Offering{AdapterKey: "tripo.v3", CreditsMetered: true}
		executor, err := generationtool.New(generationtool.Config{
			Gateway: gateway, References: &fakeReferences{}, Chat: application.Chat,
			TaskStates: application.TaskStates, Texts: texts, ProviderNames: map[string]string{"tripo.v3": "Tripo"},
		})
		if err != nil {
			t.Fatal(err)
		}
		result, _ := executor.Execute(context.Background(), chat.ToolCommand{
			OwnerID: "owner-a", SessionID: "session-a", Tool: tool,
			Call:    agents.ToolCall{ID: "call-a", Name: tool.Name, Arguments: []byte(`{"prompt":"paint"}`)},
			Options: chat.TurnOptions{AIModel: "configured-model", Locale: locale},
		}, func(chat.ToolObservation) error { return nil })
		var content map[string]any
		if err := json.Unmarshal([]byte(result.AgentContent), &content); err != nil {
			t.Fatalf("agent content %q: %v", result.AgentContent, err)
		}
		text, _ := content[tool.ResultFields.Error].(string)
		return text
	}
	notRun := map[string][]string{"": {"没有执行"}, "en": {"was not run", "did not run"}}
	for name, test := range map[string]struct {
		failure generation.Failure
		want    map[string][]string
	}{
		// Tripo answers an empty account with 403, whose own reason ("no
		// permission") is not the cause.
		"balance": {generation.Failure{Class: generation.FailureInsufficientBalance, UpstreamStatus: 403, Charged: true},
			map[string][]string{"": {"余额不足", "请联系管理员"}, "en": {"balance is insufficient", "contact an administrator"}}},
		"key quota": {generation.Failure{Class: generation.FailureCredentialQuota, UpstreamStatus: 402, Charged: true},
			map[string][]string{"": {"额度已用完", "请联系管理员"}, "en": {"used up its quota", "contact an administrator"}}},
		"plan": {generation.Failure{Class: generation.FailurePlanUpgradeRequired, UpstreamStatus: 402, Charged: true},
			map[string][]string{"": {"当前的套餐", "其他可用的模型"}, "en": {"current plan", "If another model is available"}}},
		"review": {generation.Failure{Class: generation.FailureContentRejected, UpstreamExcerpt: "safety_violations=[sexual]", Charged: true},
			map[string][]string{"": {"内容安全审核", "更换图片或修改描述"}, "en": {"content-safety", "Change the image"}}},
	} {
		for _, locale := range []string{"", "en"} {
			t.Run(name+"/"+locale, func(t *testing.T) {
				got := read(t, locale, test.failure)
				charged := texts.Text(locale, application.Chat.Presentation.Messages.GenerationFailedCharged)
				if !strings.HasPrefix(got, charged) {
					t.Fatalf("the charge notice does not come first: %q", got)
				}
				cause := strings.TrimPrefix(got, charged)
				for _, needle := range test.want[locale] {
					if strings.Count(cause, needle) != 1 {
						t.Errorf("cause does not say %q once: %q", needle, cause)
					}
				}
				for _, needle := range append(notRun[locale], "无权限", "lack permission", "{") {
					if strings.Contains(got, needle) {
						t.Errorf("text says %q: %q", needle, got)
					}
				}
			})
		}
	}

	// Without a reported charge nothing changes, and a Catalog without the new
	// text keeps the plain charge notice.
	if got := read(t, "", generation.Failure{Class: generation.FailurePlanUpgradeRequired, UpstreamStatus: 402}); got != application.Chat.Presentation.Messages.GenerationFailedByClass["plan_upgrade_required"] {
		t.Errorf("uncharged text = %q", got)
	}
	application.Chat.Presentation.Messages.GenerationFailedChargedReason = ""
	if got := read(t, "", generation.Failure{Class: generation.FailurePlanUpgradeRequired, UpstreamStatus: 402, Charged: true}); got != application.Chat.Presentation.Messages.GenerationFailedCharged {
		t.Errorf("text without the new key = %q", got)
	}
}
