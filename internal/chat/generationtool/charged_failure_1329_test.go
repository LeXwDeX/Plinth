package generationtool_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1329: under automatic approval the Agent's repeat of a step whose job failed
// and reports a charge waits on its card, with the wording of a charge that is
// possible. The same failure without the report, which is also how one stored
// before the field existed reads, is not held; a later paid step answers it.
func TestRechargeGuardHoldsTheRepeatOfAFailureThatReportsACharge(t *testing.T) {
	t.Parallel()
	past := time.Now().Add(-time.Hour)
	later := generation.Task{ID: "task_later", OwnerID: "owner-a", SessionID: "session-a", Capability: "text-to-3d",
		State: generation.TaskRunning, CreatedAt: past.Add(time.Minute), Offering: generation.Offering{ID: "tripo/fake", CreditsMetered: true}}
	for name, test := range map[string]struct {
		failure  string
		answered bool
		held     bool
	}{
		"transient, charged": {`{"class":"upstream_unavailable","retryable":false,"detail":"x","upstream_code":"1001","charged":true}`, false, true},
		"refused, charged":   {`{"class":"rejected","retryable":false,"detail":"x","charged":true}`, false, true},
		"stored before":      {`{"class":"upstream_unavailable","retryable":false,"detail":"x","upstream_code":"1001"}`, false, false},
		"answered":           {`{"class":"upstream_unavailable","retryable":false,"detail":"x","charged":true}`, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			failed := unstoredTask("task_old", "text-to-3d", past)
			failed.Failure = nil
			if err := json.Unmarshal([]byte(test.failure), &failed.Failure); err != nil {
				t.Fatal(err)
			}
			tasks := &sessionTasks{tasks: []generation.Task{failed}}
			if test.answered {
				tasks.tasks = append(tasks.tasks, later)
			}
			content, gateway, recharge := runRechargeCase(t, "auto", "create_model_3d", "text-to-3d", tasks)
			if held := recharge == "task_old" && gateway.submitCount == 0; held != test.held {
				t.Fatalf("held = %v, want %v: recharge=%q submits=%d", held, test.held, recharge, gateway.submitCount)
			}
			if test.held && (!strings.Contains(content, "可能已经执行并扣费") || !strings.Contains(content, "自报已扣费")) {
				t.Fatalf("the Agent is not told why the step waits: %q", content)
			}
		})
	}
}

// What the Agent reads about the failed Task says the provider reports a charge
// and leaves the retry to the person, in both languages; a Catalog without the
// text keeps the ambiguous one.
func TestChargedFailureReportLeavesTheRetryToThePerson(t *testing.T) {
	t.Parallel()
	application, texts := localeFixture(t)
	failure := &generation.Failure{Class: generation.FailureUpstreamUnavailable, UpstreamCode: "1001", Charged: true}
	task := generation.Task{State: generation.TaskFailed, Offering: generation.Offering{CreditsMetered: true}, Failure: failure}
	report, reason := generationtool.TaskFailureReport(application.Chat, task)
	if report.Action != generation.ActionAskUser || !report.UserDecisionRequired || report.Retryable || !strings.Contains(reason, "报告这一次扣了积分") {
		t.Fatalf("report = %+v reason = %q", report, reason)
	}
	if english := texts.Text("en", reason); english == reason || !strings.Contains(english, "reports credits consumed") {
		t.Fatalf("english = %q", english)
	}
	application.Chat.Presentation.Messages.GenerationFailedCharged = ""
	if _, reason = generationtool.TaskFailureReport(application.Chat, task); reason != application.Chat.Presentation.Messages.GenerationFailedAmbiguous {
		t.Fatalf("fallback = %q", reason)
	}
}
