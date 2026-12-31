package app

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #836: Tripo keeps a finished task's files for 7 days. The whole stack runs
// against the fake's constructed files-expired scenario (register entry
// tripo-v3/files-expired): the first finished read hands out URLs that no longer
// download, every later read says files_expired true with no output. The Task
// must end with the Schema's expired text at the first claim refresh, spend no
// further materialization passes, and not offer a free refetch that cannot work.
func TestTripoFilesExpiredEndsTheTaskWithTheSchemaReason(t *testing.T) {
	t.Parallel()
	harness, _, _, _ := fakeStackHarnessWithInputs(t, func(origin string) map[string]string {
		return map[string]string{
			"tripo_base_url": origin + "/tripo/v3",
			"tripo_api_key":  fakeUpstreamKeyPrefix + "files-expired",
		}
	})
	accepted := submitStep(t, harness, generation.TextTo3D, "tripo/tripo-p2/text-to-3d",
		`{"prompt":"a robot","authorize_extra_credits":true}`, "files-expired-836", nil)
	task := harness.runUntilTerminal(t, "owner-acme", accepted.TaskID)
	messages := task.Offering.ExecutionMessages
	if task.State != generation.TaskFailed || task.Failure == nil || messages.ResultExpired == "" ||
		task.Failure.SafeDetail != messages.ResultExpired || task.Failure.Retryable {
		t.Fatalf("state = %s, failure = %#v, want the Schema's result_expired text %q", task.State, task.Failure, messages.ResultExpired)
	}
	if task.MaterializeFailures >= 3 {
		t.Fatalf("materialize failures = %d: passes went on after the upstream said expired", task.MaterializeFailures)
	}
	view, err := harness.module.RefetchEligibility(context.Background(), "owner-acme", task.ID)
	if err != nil || view.Eligible || view.Reason != generation.RefetchExpired {
		t.Fatalf("refetch eligibility = %#v, %v: an expired result is not offered again", view, err)
	}
	if _, err := harness.module.RefetchUpstreamResult(context.Background(), "owner-acme", task.ID, generation.RefetchByOwner); !generation.IsCode(err, generation.ErrConflict) {
		t.Fatalf("refetch of an expired result = %v, want a conflict", err)
	}
}
