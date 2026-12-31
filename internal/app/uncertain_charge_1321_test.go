package app

import (
	"context"
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #1321: the fake accepted (and billed) the creation and dropped the answer. The
// Task ends submission_unknown, which the Schema declares may have been charged,
// so the guard of the Agent and MCP entries sees it; a creation the fake refused
// for the account's balance charged nothing and is not seen.
func TestLostSubmissionAnswerIsARepeatRisk(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		scenario fakeupstream.Scenario
		class    generation.FailureClass
		held     bool
	}{
		{fakeupstream.ScenarioLostResponse, generation.FailureSubmissionUnknown, true},
		{fakeupstream.ScenarioInsufficientBalance, generation.FailureInsufficientBalance, false},
	} {
		t.Run(string(tc.scenario), func(t *testing.T) {
			harness, product, _ := fakeStackHarness(t, func(origin string) map[string]string {
				return map[string]string{
					"hyper3d_base_url": origin + "/hyper3d/api/v2",
					"hyper3d_api_key":  fakeUpstreamKeyPrefix + string(tc.scenario),
				}
			})
			accepted := submitStep(t, harness, generation.TextTo3D, "hyper3d/rodin-gen-2.5/text-to-3d",
				`{"prompt":"a carved oak chair","authorize_extra_credits":true}`, "uncertain-"+string(tc.scenario), nil)
			task := harness.runUntilTerminal(t, "owner-acme", accepted.TaskID)
			if task.State != generation.TaskFailed || task.Failure == nil || task.Failure.Class != tc.class {
				t.Fatalf("state = %s, failure = %#v", task.State, task.Failure)
			}
			held, err := generationtool.UnstoredChargedTasks(context.Background(), harness.module, product.Application().Chat,
				"owner-acme", "acme-session", []generation.Capability{generation.TextTo3D})
			if err != nil || slices.Contains(held, accepted.TaskID) != tc.held {
				t.Fatalf("held = %v err = %v, want held %v", held, err, tc.held)
			}
		})
	}
}
