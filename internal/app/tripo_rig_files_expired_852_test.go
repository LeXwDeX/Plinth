package app

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #852: a rig whose upstream task lost its files (the fake's constructed
// files-expired scenario, register entry tripo-v3/files-expired) ends with the
// Schema's result_expired text, like a generation does (#836). The rig reads its
// task through the native processing path, which used to answer the generic
// protocol error for it.
func TestTripoRigWithExpiredFilesEndsWithTheSchemaReason(t *testing.T) {
	stack := newProcessingStack(t, 0)
	stack.rigScenario.Store("files-expired")
	task := riggedUnderAPurpose(t, stack, map[string]string{"purpose": "game_character", "target_platform": "mobile"}, "rig-852-files-expired", false)
	messages := task.Offering.ExecutionMessages
	if task.State != generation.TaskFailed || task.Failure == nil || messages.ResultExpired == "" ||
		task.Failure.SafeDetail != messages.ResultExpired || task.Failure.Retryable {
		t.Fatalf("state = %s, failure = %#v, want the Schema's result_expired text %q", task.State, task.Failure, messages.ResultExpired)
	}
}
