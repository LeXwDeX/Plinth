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
	t.Parallel()
	stack := newProcessingStack(t, 0)
	stack.scenarioOn("animations/rig", "files-expired")
	task := riggedUnderAPurpose(t, stack, map[string]string{"purpose": "game_character", "target_platform": "mobile"}, "rig-852-files-expired", false)
	messages := task.Offering.ExecutionMessages
	if task.State != generation.TaskFailed || task.Failure == nil || messages.ResultExpired == "" ||
		task.Failure.SafeDetail != messages.ResultExpired || task.Failure.Retryable {
		t.Fatalf("state = %s, failure = %#v, want the Schema's result_expired text %q", task.State, task.Failure, messages.ResultExpired)
	}
}

// #861: the two processing paths the rig test above does not reach. Neither can
// meet the fake's files-expired scenario (its first finished read is a normal
// one, and a Rig Check or a Retarget completes at it), so the task is created
// under files-gone: the first finished read already says files_expired true.

// finishedSourceModel is the finished (not expired) text-to-3D task the steps
// work on; only the step created on it meets the expiry.
func finishedSourceModel(t *testing.T, stack processingStack, key string) generation.Task {
	t.Helper()
	accepted := submitStep(t, stack.harness, generation.TextTo3D, "tripo/tripo-v3.1-full/text-to-3d",
		`{"prompt":"a game character in an A pose","authorize_extra_credits":true,"output_formats":["GLTF"]}`,
		key+"-source", map[string]string{"output_formats": "only the GLB feeds the step"})
	source := stack.harness.runUntilTerminal(t, "owner-acme", accepted.TaskID)
	if source.State != generation.TaskSucceeded {
		t.Fatalf("source state = %s, failure = %#v", source.State, source.Failure)
	}
	return source
}

// wantSchemaExpiredReason holds a Task to the Schema's result_expired text.
func wantSchemaExpiredReason(t *testing.T, task generation.Task) {
	t.Helper()
	messages := task.Offering.ExecutionMessages
	if task.State != generation.TaskFailed || task.Failure == nil || messages.ResultExpired == "" ||
		task.Failure.SafeDetail != messages.ResultExpired || task.Failure.Retryable {
		t.Fatalf("state = %s, failure = %#v, want the Schema's result_expired text %q", task.State, task.Failure, messages.ResultExpired)
	}
	if len(task.Assets) != 0 {
		t.Fatalf("an expired result left assets: %#v", task.Assets)
	}
}

// A Rig Check whose upstream task lost its report ends with the Schema's
// result_expired text, not with the protocol error the report check answers for
// a missing output.
func TestTripoRigCheckWithExpiredFilesEndsWithTheSchemaReason(t *testing.T) {
	t.Parallel()
	stack := newProcessingStack(t, 0)
	source := finishedSourceModel(t, stack, "rig-check-861-files-gone")
	stack.scenarioOn("animations/rig-check", "files-gone")
	accepted := submitStep(t, stack.harness, generation.RigCheck, "tripo/processing/rig-check",
		`{"source_task":"`+string(source.ID)+`"}`, "rig-check-861-files-gone", nil)
	wantSchemaExpiredReason(t, stack.harness.runUntilTerminal(t, "owner-acme", accepted.TaskID))
}

// A processing step without private exports (the Retarget of a finished rig)
// reads its task through the same native path and ends the same way.
func TestTripoRetargetWithExpiredFilesEndsWithTheSchemaReason(t *testing.T) {
	t.Parallel()
	stack := newProcessingStack(t, 0)
	rig := riggedUnderAPurpose(t, stack, nil, "retarget-861-files-gone-rig", false)
	if rig.State != generation.TaskSucceeded {
		t.Fatalf("rig state = %s, failure = %#v", rig.State, rig.Failure)
	}
	stack.scenarioOn("animations/retarget", "files-gone")
	accepted := submitStep(t, stack.harness, generation.Animation, "tripo/processing/animation",
		`{"source_task":"`+string(rig.ID)+`","animation_action":"preset:walk"}`, "retarget-861-files-gone", nil)
	wantSchemaExpiredReason(t, stack.harness.runUntilTerminal(t, "owner-acme", accepted.TaskID))
}
