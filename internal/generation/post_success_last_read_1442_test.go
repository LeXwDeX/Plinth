package generation_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// A format that its provider finished during the last wait before the deadline
// is read once and delivered instead of closing as incomplete (#1442).
func TestPostSuccessWorkFinishedInTheLastWaitIsDelivered1442(t *testing.T) {
	t.Parallel()
	adapter := newPostSuccessAdapter()
	adapter.childRunningRounds = 1 << 20
	adapter.pollAfter = 5 * time.Minute
	h := newHistoricalPostSuccessHarness(t, adapter, filepath.Join(t.TempDir(), "ps-last-read.db"))
	task := submitPostSuccess(t, h, `{"prompt":"a lantern","output_formats":["GLTF"],"authorize_extra_credits":true}`)
	deadline := generation.PostSuccessDeadline(task)
	h.clock.Advance(deadline.Add(-time.Minute).Sub(h.clock.Now()))
	if waiting := idleReconcile(t, h.module, task.ID); !waiting.NextActionAt.Equal(deadline) {
		t.Fatalf("next_action_at = %s, want the deadline %s", waiting.NextActionAt, deadline)
	}
	adapter.mu.Lock()
	adapter.childRunningRounds = 0
	adapter.mu.Unlock()
	h.clock.Advance(time.Minute + time.Millisecond)
	final := idleReconcile(t, h.module, task.ID)
	if state := convertedSlot(t, final, "GLTF"); state.State != generation.ResourceReady || !final.NextActionAt.IsZero() || final.State != generation.TaskSucceeded {
		t.Fatalf("at the deadline slot = %#v, next %s, task %s; want delivered", state, final.NextActionAt, final.State)
	}
	if _, _, sends, calls := adapter.snapshot(); sends != 1 || calls != 2 {
		t.Fatalf("paid conversions = %d, observes = %d; want 1 and 2", sends, calls)
	}
}

// The last read pays for nothing: a format that was never started stays so.
func TestPostSuccessLastReadStartsNoConversion1442(t *testing.T) {
	t.Parallel()
	adapter := newPostSuccessAdapter()
	h := newHistoricalPostSuccessHarness(t, adapter, filepath.Join(t.TempDir(), "ps-last-read-paid.db"))
	task := submitPostSuccess(t, h, `{"prompt":"a lantern","output_formats":["GLTF"],"authorize_extra_credits":true}`)
	h.clock.Advance(generation.PostSuccessDeadline(task).Add(time.Second).Sub(h.clock.Now()))
	final := idleReconcile(t, h.module, task.ID)
	if state := convertedSlot(t, final, "GLTF"); state.State != generation.ResourceIncomplete || !final.NextActionAt.IsZero() || final.State != generation.TaskSucceeded {
		t.Fatalf("slot = %#v, next %s, task %s; want finalized", state, final.NextActionAt, final.State)
	}
	if _, _, sends, calls := adapter.snapshot(); sends != 0 || calls != 1 {
		t.Fatalf("paid conversions = %d, observes = %d; want 0 and 1", sends, calls)
	}
}
