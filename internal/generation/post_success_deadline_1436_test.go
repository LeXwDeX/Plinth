package generation_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// A Provider may ask for a wait of minutes after success (#1436). A wait that
// crosses the deadline must end at the deadline, or the pending slots would
// stay open past the time that the Offering declares.
func TestPostSuccessLongWaitStopsAtTheDeadline1436(t *testing.T) {
	t.Parallel()
	adapter := newPostSuccessAdapter()
	adapter.childRunningRounds = 1 << 20
	adapter.pollAfter = 5 * time.Minute
	h := newHistoricalPostSuccessHarness(t, adapter, filepath.Join(t.TempDir(), "ps-long-wait.db"))
	task := submitPostSuccess(t, h, `{"prompt":"a lantern","output_formats":["GLTF"],"authorize_extra_credits":true}`)
	deadline := generation.PostSuccessDeadline(task)
	h.clock.Advance(deadline.Add(-time.Minute).Sub(h.clock.Now()))
	waiting := idleReconcile(t, h.module, task.ID)
	if _, _, _, calls := adapter.snapshot(); calls != 1 {
		t.Fatalf("post-success observes = %d, want 1", calls)
	}
	if !waiting.NextActionAt.Equal(deadline) {
		t.Fatalf("next_action_at = %s, want the deadline %s", waiting.NextActionAt, deadline)
	}
	h.clock.Advance(time.Minute + time.Millisecond)
	final := idleReconcile(t, h.module, task.ID)
	if state := convertedSlot(t, final, "GLTF"); state.State != generation.ResourceIncomplete || !final.NextActionAt.IsZero() {
		t.Fatalf("at the deadline slot = %#v, next %s; want finalized", state, final.NextActionAt)
	}
}
