package generation_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #852: a succeeded Task still owes an optional slot when the upstream says the
// files are gone (Observation.ResultExpired, #836). The post-success path used to
// ignore the assertion, so the slot stayed pending until the deadline and every
// poll asked the upstream again. It now records the expiry, closes the pending
// slot as incomplete and stops observing, and never touches the finished Task.
func TestPostSuccessResultExpiredClosesPendingSlotsAtOnce(t *testing.T) {
	t.Parallel()
	adapter := newPostSuccessAdapter()
	h := newHistoricalPostSuccessHarness(t, adapter, filepath.Join(t.TempDir(), "ps-expired.db"))
	task := submitPostSuccess(t, h, `{"prompt":"a lantern","output_formats":["GLTF"],"authorize_extra_credits":true}`)
	if !generation.ResourcesPending(task.Resources) {
		t.Fatalf("fixture must leave a pending resource: %#v", task.Resources)
	}
	adapter.mu.Lock()
	adapter.resultExpired = true
	adapter.mu.Unlock()

	final := drivePostSuccess(t, h, task.ID, 2)
	if final.State != generation.TaskSucceeded || final.Failure != nil {
		t.Fatalf("an expired optional result broke the finished Task: %s %#v", final.State, final.Failure)
	}
	if state := convertedSlot(t, final, "GLTF"); state.State != generation.ResourceIncomplete {
		t.Fatalf("converted.gltf slot = %#v, want incomplete: the files are gone, waiting for the deadline cannot help", state)
	}
	if generation.ResourcesPending(final.Resources) || !final.NextActionAt.IsZero() {
		t.Fatalf("resources = %#v, next action %v: observation must end", final.Resources, final.NextActionAt)
	}
	var expired, incomplete int
	for _, event := range loadPostSuccessEvents(t, h, task.ID) {
		switch event.Type {
		case "materialization.claim_refresh_expired":
			expired++
		case "post_success.incomplete":
			incomplete++
		}
	}
	if expired != 1 || incomplete != 1 {
		t.Fatalf("expired events = %d, incomplete events = %d, want one of each", expired, incomplete)
	}

	// Nothing asks the upstream again.
	_, _, _, calls := adapter.snapshot()
	for range 3 {
		h.reconcile(t)
		h.clock.Advance(61 * time.Second)
	}
	if _, _, _, after := adapter.snapshot(); after != calls {
		t.Fatalf("post-success observes kept going: %d -> %d", calls, after)
	}
}
