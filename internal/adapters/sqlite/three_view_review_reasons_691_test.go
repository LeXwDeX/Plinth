package sqlite

import (
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// #691: the automatic check's findings are stored with its decision, so the
// card can say why a view was refused without reading the picture again. The
// store keeps the measurements (check, actual, expected, partner), never the
// worded text; the projection words them with the Schema's reasons.
func TestARejectedViewKeepsItsFindingsAndTheCardReadsThemWithoutThePicture(t *testing.T) {
	f := newContinuationFixture(t, true)
	f.useShippedChecks(t)
	backTask := f.reachBack(t, lookPNG(t, lookFront(lookSkin, lookCoatBlue)), lookPNG(t, lookSide(lookSkin, lookCoatBlue)))
	drifted := f.complete(t, backTask, "asset-back", lookPNG(t, lookMirror(lookFront(lookHair, lookCoatRed))))
	requireViewRedraw(t, drifted, "back", "主色分布")

	// The redraw is a new attempt: the refused attempt's findings leave with its review.
	if back := f.step(t, "back"); back.Review != skillrun.Unreviewed || len(back.ReviewFindings) != 0 {
		t.Fatalf("the restarted view kept the refused attempt's review: %+v", back)
	}
	storedFindings := func() string {
		t.Helper()
		var stored string
		if err := f.repo.db.QueryRow(`SELECT review_findings_json FROM skill_run_steps WHERE run_id=? AND step_key='back'`,
			f.run.ID).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		return stored
	}
	if stored := storedFindings(); stored != "" {
		t.Fatalf("the restart left findings behind: %q", stored)
	}

	again := f.complete(t, drifted.TaskID, "asset-back-2", lookPNG(t, lookMirror(lookFront(lookHair, lookCoatRed))))
	if !again.Paused || again.Reason != threeview.ReasonConsistencyExhausted || !strings.Contains(again.FailedReasons, "主色分布") {
		t.Fatalf("exhausted redraws: %+v", again)
	}
	back := f.step(t, "back")
	if back.Review != skillrun.Rejected || len(back.ReviewFindings) == 0 {
		t.Fatalf("the rejected view has no findings: %+v", back)
	}
	found := false
	for _, finding := range back.ReviewFindings {
		if finding.Check == "palette_distance" && finding.Actual != "" && finding.Expected != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the colour drift is not among the findings: %+v", back.ReviewFindings)
	}
	if stored := storedFindings(); !strings.Contains(stored, `"check":"palette_distance"`) || strings.Contains(stored, "主色分布") {
		t.Fatalf("the store must keep the measurements, not the words: %q", stored)
	}
	for _, key := range []string{"front", "left"} {
		if step := f.step(t, key); step.Review != skillrun.Accepted || len(step.ReviewFindings) != 0 {
			t.Fatalf("an accepted view carries findings: %+v", step)
		}
	}

	// Every view's picture (front, left and both back attempts) now serves bytes that are not a
	// picture: a reason worded by measuring them again could not be made, so it comes from the store.
	for asset := range f.assets.bad {
		f.assets.bad[asset] = []byte("not a picture")
	}
	group := f.group(t)
	slot := slotOf(group, "back")
	if slot.Status != threeview.Rejected || !slot.Retryable || !strings.Contains(slot.ReviewReasons, "主色分布") {
		t.Fatalf("the card does not say why the view was refused: %+v", slot)
	}
	if strings.Contains(slot.ReviewReasons, "{actual}") || strings.Contains(slot.ReviewReasons, "{expected}") {
		t.Fatalf("the reason was not worded: %q", slot.ReviewReasons)
	}
	for _, key := range []string{"front", "left", "right"} {
		if other := slotOf(group, key); other.ReviewReasons != "" {
			t.Fatalf("%s is not rejected but has reasons: %+v", key, other)
		}
	}
	encoded, err := json.Marshal(slot)
	if err != nil || !strings.Contains(string(encoded), `"review_reasons":"`) {
		t.Fatalf("the public slot does not carry review_reasons: %s %v", encoded, err)
	}
}

// A view rejected before #691 has no stored findings: the card shows no reason
// and does not read the picture to make one up. The pictures stay readable, so
// a projection that measured them again would word the colour drift and fail.
func TestARejectedViewWithoutStoredFindingsShowsNoReason(t *testing.T) {
	f := newContinuationFixture(t, true)
	f.useShippedChecks(t)
	backTask := f.reachBack(t, lookPNG(t, lookFront(lookSkin, lookCoatBlue)), lookPNG(t, lookSide(lookSkin, lookCoatBlue)))
	drifted := f.complete(t, backTask, "asset-back", lookPNG(t, lookMirror(lookFront(lookHair, lookCoatRed))))
	again := f.complete(t, drifted.TaskID, "asset-back-2", lookPNG(t, lookMirror(lookFront(lookHair, lookCoatRed))))
	if !again.Paused || again.Reason != threeview.ReasonConsistencyExhausted {
		t.Fatalf("exhausted redraws: %+v", again)
	}
	if _, err := f.repo.db.Exec(`UPDATE skill_run_steps SET review_findings_json='' WHERE run_id=? AND step_key='back'`, f.run.ID); err != nil {
		t.Fatal(err)
	}
	slot := slotOf(f.group(t), "back")
	if slot.Status != threeview.Rejected || !slot.Retryable || slot.ReviewReasons != "" {
		t.Fatalf("an old rejected view = %+v", slot)
	}
}

// A findings column that cannot be read does not take the whole run down: the
// step has no findings, the card shows no reason, and the server log names the
// run and the step without the stored text.
func TestUnreadableStoredFindingsLeaveTheRunReadable(t *testing.T) {
	f := newContinuationFixture(t, true)
	f.useShippedChecks(t)
	backTask := f.reachBack(t, lookPNG(t, lookFront(lookSkin, lookCoatBlue)), lookPNG(t, lookSide(lookSkin, lookCoatBlue)))
	drifted := f.complete(t, backTask, "asset-back", lookPNG(t, lookMirror(lookFront(lookHair, lookCoatRed))))
	if again := f.complete(t, drifted.TaskID, "asset-back-2", lookPNG(t, lookMirror(lookFront(lookHair, lookCoatRed)))); !again.Paused {
		t.Fatalf("exhausted redraws: %+v", again)
	}
	const broken = `[{"check":"palette_distance","actual":"secret-marker`
	if _, err := f.repo.db.Exec(`UPDATE skill_run_steps SET review_findings_json=? WHERE run_id=? AND step_key='back'`,
		broken, f.run.ID); err != nil {
		t.Fatal(err)
	}
	var logged syncLog
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	back := f.step(t, "back")
	if back.Review != skillrun.Rejected || len(back.ReviewFindings) != 0 {
		t.Fatalf("unreadable findings = %+v", back)
	}
	if slot := slotOf(f.group(t), "back"); slot.Status != threeview.Rejected || !slot.Retryable || slot.ReviewReasons != "" {
		t.Fatalf("the card of unreadable findings = %+v", slot)
	}
	line := ""
	for _, candidate := range strings.Split(logged.String(), "\n") {
		if strings.Contains(candidate, "run_id="+f.run.ID) && strings.Contains(candidate, "step_key=back") {
			line = candidate
		}
	}
	if line == "" || strings.Contains(logged.String(), "secret-marker") {
		t.Fatalf("the log must name the run and step without the stored text:\n%s", logged.String())
	}
}

// syncLog collects log lines written from any goroutine.
type syncLog struct {
	mu     sync.Mutex
	buffer strings.Builder
}

func (l *syncLog) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buffer.Write(data)
}

func (l *syncLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buffer.String()
}
