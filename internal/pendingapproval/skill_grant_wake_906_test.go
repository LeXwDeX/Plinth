package pendingapproval_test

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/pendingapproval"
)

// wakes records the sessions whose waiting turn the sweep woke.
type wakes struct {
	mu       sync.Mutex
	sessions []string
}

func (w *wakes) resume(owner, session string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sessions = append(w.sessions, owner+"/"+session)
	return true
}

func (w *wakes) taken() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.sessions...)
}

// #906: a three-view card denied as expired while its turn still waits for it
// wakes that turn at once, so it reads the denial now and not after its own
// consent wait ran out (up to consent_wait_timeout_seconds later), which kept a
// click on the card at 409 in between. A card nobody can answer (its turn is
// over) has no turn to wake, and an unexpired card is left alone.
func TestSweepWakesTheTurnWaitingOnAnExpiredThreeViewCard(t *testing.T) {
	recorded := &wakes{}
	w := openWorldWithConfig(t, filepath.Join(t.TempDir(), "a.db"), time.Hour, nil, func(config *pendingapproval.Config) {
		config.ResumeConsentWait = recorded.resume
	})
	kit := newThreeViewKit(t, w)
	kit.ask("call-waiting")
	sweepTwice(t, w)
	if got := recorded.taken(); len(got) != 0 {
		t.Fatalf("a card that has not expired woke a turn: %v", got)
	}

	w.grants.Clock = func() time.Time { return time.Now().Add(2 * time.Hour) }
	sweepTwice(t, w)
	if got := kit.grantOf("call-waiting"); got.Status != executiongrant.Denied || !got.ExpiredUndecided() {
		t.Fatalf("expired card = %+v, want denied as expired", got)
	}
	if got := recorded.taken(); len(got) != 1 || got[0] != "owner-a/session-a" {
		t.Fatalf("woken sessions = %v, want the card's session once", got)
	}
}

func TestSweepDoesNotWakeATurnForACardItsTurnCannotAnswer(t *testing.T) {
	recorded := &wakes{}
	w := openWorldWithConfig(t, filepath.Join(t.TempDir(), "a.db"), time.Hour, nil, func(config *pendingapproval.Config) {
		config.ResumeConsentWait = recorded.resume
	})
	kit := newThreeViewKit(t, w)
	turnID, _, _ := kit.ask("call-stopped")
	kit.stop(turnID)
	sweepTwice(t, w)
	if got := kit.grantOf("call-stopped"); got.Status != executiongrant.Denied || !got.CancelledByStop() {
		t.Fatalf("stopped card = %+v, want denied as stopped", got)
	}
	if got := recorded.taken(); len(got) != 0 {
		t.Fatalf("a stopped card woke a turn: %v", got)
	}
}
