package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1343: get_task gives the Agent the cause of a charged failure too, in the
// turn's locale, so a later turn does not fall back to the bare charge notice.
func TestAgentTaskViewNamesTheCauseOfAChargedFailure(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	task := generation.Task{
		ID: "task_1", OwnerID: "owner_a", SessionID: "session_1", State: generation.TaskFailed,
		Offering: generation.Offering{CreditsMetered: true},
		Failure:  &generation.Failure{Class: generation.FailureInsufficientBalance, UpstreamStatus: 403, Charged: true},
	}
	for name, test := range map[string]struct {
		texts  *catalog.TextLocalizer
		locale string
		want   []string
	}{
		"default":      {texts, "", []string{"报告这一次扣了积分", "余额不足", "请联系管理员"}},
		"english":      {texts, "en", []string{"reports credits consumed", "balance is insufficient", "contact an administrator"}},
		"no localizer": {nil, "", []string{"报告这一次扣了积分", "余额不足", "请联系管理员"}},
	} {
		raw, err := newAgentTaskReader(fakeAgentTaskReader{task: task}, application.Chat, application.Content.Messages, test.texts)(
			catalog.WithLocale(context.Background(), test.locale), "owner_a", "task_1")
		if err != nil {
			t.Fatal(err)
		}
		var view agentTaskView
		if err := json.Unmarshal(raw, &view); err != nil {
			t.Fatal(err)
		}
		for _, needle := range test.want {
			if !strings.Contains(view.Failure.Reason, needle) {
				t.Errorf("%s: reason does not say %q: %q", name, needle, view.Failure.Reason)
			}
		}
		if view.Failure.Retryable || !view.Failure.UserDecisionRequired {
			t.Errorf("%s: failure = %+v", name, view.Failure)
		}
	}
}
