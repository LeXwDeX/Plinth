package generationtool_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1360: under automatic approval the Agent's repeat of a paid step the provider
// timed out without a word about its charge waits on its card, with the wording
// of a charge that is possible, in both languages. A timeout that reports no
// charge, one stored before the field existed and an upload that timed out
// before any job are not held.
func TestRechargeGuardHoldsTheRepeatOfATimeoutThatDoesNotSayItWasFree1360(t *testing.T) {
	t.Parallel()
	application, texts := localeFixture(t)
	for name, test := range map[string]struct {
		failure string
		held    bool
	}{
		"not said":      {`{"class":"timed_out","retryable":false,"detail":"x","charge_unconfirmed":true}`, true},
		"free":          {`{"class":"timed_out","retryable":true,"detail":"x","not_charged":true}`, false},
		"stored before": {`{"class":"timed_out","retryable":true,"detail":"x"}`, false},
		"preparation":   {`{"class":"timed_out","retryable":false,"detail":"x"}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			failed := unstoredTask("task_old", "text-to-3d", time.Now().Add(-time.Hour))
			failed.Failure = nil
			if err := json.Unmarshal([]byte(test.failure), &failed.Failure); err != nil {
				t.Fatal(err)
			}
			content, gateway, recharge := runRechargeCase(t, "auto", "create_model_3d", "text-to-3d", &sessionTasks{tasks: []generation.Task{failed}})
			if held := recharge == "task_old" && gateway.submitCount == 0; held != test.held {
				t.Fatalf("held = %v, want %v: recharge=%q submits=%d", held, test.held, recharge, gateway.submitCount)
			}
			if !test.held {
				return
			}
			if !strings.Contains(content, "可能已经执行并扣费") || !strings.Contains(content, "没有说明是否扣费") || strings.Contains(content, "在上游已完成并扣费") {
				t.Fatalf("the Agent is not told why the step waits: %q", content)
			}
			report, reason := generationtool.TaskFailureReport(application.Chat, failed)
			if report.Retryable || !report.UserDecisionRequired || report.Action != generation.ActionAskUser || !strings.Contains(reason, "是否已经扣费没有核实") {
				t.Fatalf("report = %+v reason = %q", report, reason)
			}
		})
	}
	english := texts.Text("en", application.Chat.Agent.ConsentRechargeUnconfirmedContent)
	if !strings.Contains(english, "timed out at the provider without saying whether it was charged") {
		t.Fatalf("english = %q", english)
	}
}
