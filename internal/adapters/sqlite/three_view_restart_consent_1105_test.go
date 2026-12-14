package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// #1105: the strict mode's consent is the person's approval of the front view,
// and the restart of a rejected front view empties the step (its grant too)
// before the redraw requests a new one. A redraw that stops between the two (a
// read, the freeze or the prediction fails, or the process ends) is replayed on
// the earlier attempt's grant, read by its own identity, so the group does not
// lose the approval and fall back to the card's 「继续生成」.

// afterRestartStore fails the first read of the run that follows a restart.
type afterRestartStore struct {
	skillrun.Store
	restarted bool
	failed    bool
	err       error
}

func (s *afterRestartStore) RestartSkillStep(ctx context.Context, command skillrun.RestartCommand) (skillrun.Run, error) {
	run, err := s.Store.RestartSkillStep(ctx, command)
	if err == nil {
		s.restarted = true
	}
	return run, err
}

func (s *afterRestartStore) GetSkillRun(ctx context.Context, owner generation.OwnerID, id string) (skillrun.Run, error) {
	if s.restarted && !s.failed {
		s.failed = true
		return skillrun.Run{}, s.err
	}
	return s.Store.GetSkillRun(ctx, owner, id)
}

// failingFreeze makes the freeze of the next input fail.
type failingFreeze struct {
	skillrun.GenerationGateway
	err error
}

func (g *failingFreeze) PrepareInput(ctx context.Context, cmd generation.PrepareInputCommand) (generation.PreparedInput, error) {
	if g.err != nil {
		return generation.PreparedInput{}, g.err
	}
	return g.GenerationGateway.PrepareInput(ctx, cmd)
}

// rejectFront finishes the front view with a picture the check rejects.
func (f *continuationFixture) rejectFront(t *testing.T, front string) {
	t.Helper()
	f.finish(t, front, "asset-front-1105")
	f.assets.bad["asset-front-1105"] = continuationPicture(t, 64, 64, 0, 0, 40) // touches the frame: rejected
}

// replayFront is the replay of the stopped redraw: it must submit the front view
// again on the person's consent and then go on to the left view without a card.
func (f *continuationFixture) replayFront(t *testing.T, front string) {
	t.Helper()
	ctx := context.Background()
	submits := f.gateway.submits
	result, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", false, 50)
	if err != nil || result.Paused || result.View != "front" || result.TaskID == "" || f.gateway.submits != submits+1 {
		t.Fatalf("replay paused=%v reason=%q view=%q task=%q err=%v submits %d->%d, want the front view submitted on the person's consent",
			result.Paused, result.Reason, result.View, result.TaskID, err, submits, f.gateway.submits)
	}
	if got := f.step(t, "front"); got.Attempt != 1 {
		t.Fatalf("front = %+v, want attempt 1", got)
	}
	f.finish(t, result.TaskID, "asset-front-1105-2")
	next, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, result.TaskID, "turn-a", false, 50)
	if err != nil || next.Paused || next.View != "left" || next.TaskID == "" {
		t.Fatalf("left after the replay paused=%v reason=%q view=%q task=%q err=%v, want it to go on without asking again",
			next.Paused, next.Reason, next.View, next.TaskID, err)
	}
	if grant := f.grantOf(t, "left"); grant.Status == executiongrant.Pending {
		t.Fatalf("the left view asked a person again: %+v", grant)
	}
}

func TestStrictConsentSurvivesAReadFailingAfterTheFrontRestart1105(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "manual")
	front := f.startFrontApprovedByPerson(t)
	f.rejectFront(t, front)
	busy := errors.New("database is locked")
	store := &afterRestartStore{Store: f.repo, err: busy}
	runs, err := skillrun.NewService(store, testRecipeResolver{f.recipe})
	if err != nil {
		t.Fatal(err)
	}
	f.runtime.Runs = runs
	_, err = f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", false, 50)
	if !errors.Is(err, busy) {
		t.Fatalf("continuation err = %v, want the read's own error", err)
	}
	// The restart was persisted and emptied the step: no grant names the person's approval.
	if got := f.step(t, "front"); got.Attempt != 1 || got.Phase != skillrun.Planned || got.GrantRequestID != "" {
		t.Fatalf("front = %+v, want a restarted step without a grant", got)
	}
	f.replayFront(t, front)
}

func TestStrictConsentSurvivesAFreezeFailingAfterTheFrontRestart1105(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "manual")
	front := f.startFrontApprovedByPerson(t)
	f.rejectFront(t, front)
	frozen := &failingFreeze{GenerationGateway: f.runtime.Generation, err: errors.New("freeze unavailable")}
	f.runtime.Generation = frozen
	_, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", false, 50)
	if !errors.Is(err, frozen.err) {
		t.Fatalf("continuation err = %v, want the freeze's own error", err)
	}
	if got := f.step(t, "front"); got.Attempt != 1 || got.Phase != skillrun.Planned || got.GrantRequestID != "" {
		t.Fatalf("front = %+v, want a restarted step without a grant", got)
	}
	frozen.err = nil
	f.replayFront(t, front)
}

// Only the person's approval is re-verified: a front view the auto policy
// approved is no consent, so a replay after a switch to the strict mode still
// submits nothing and leaves the view for the person.
func TestStrictReplayAfterTheFrontRestartTakesNoPolicyApprovalAsConsent1105(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "auto")
	modes := &switchModes{mode: "auto"}
	f.runtime.Grants.Modes = modes
	front := f.startFrontByPolicy(t)
	f.rejectFront(t, front)
	busy := errors.New("database is locked")
	runs, err := skillrun.NewService(&afterRestartStore{Store: f.repo, err: busy}, testRecipeResolver{f.recipe})
	if err != nil {
		t.Fatal(err)
	}
	f.runtime.Runs = runs
	if _, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", false, 50); !errors.Is(err, busy) {
		t.Fatalf("continuation err = %v, want the read's own error", err)
	}
	modes.mode = "manual"
	submits := f.gateway.submits
	result, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", false, 50)
	if err != nil || !result.Paused || result.Reason == "" || result.TaskID != "" || f.gateway.submits != submits {
		t.Fatalf("replay paused=%v reason=%q task=%q err=%v submits %d->%d, want it held without a submission",
			result.Paused, result.Reason, result.TaskID, err, submits, f.gateway.submits)
	}
	if got := f.step(t, "front"); got.TaskID != "" || got.GrantRequestID != "" {
		t.Fatalf("front = %+v, want nothing started without a person's consent", got)
	}
}

// The nearest earlier grant is read by its identity and judged as any grant is:
// one that is no approval (here denied) is no consent.
func TestStrictReplayAfterTheFrontRestartTakesADeniedApprovalAsNoConsent1105(t *testing.T) {
	ctx := context.Background()
	f := newContinuationFixtureWithMode(t, false, "manual")
	front := f.startFrontApprovedByPerson(t)
	f.rejectFront(t, front)
	busy := errors.New("database is locked")
	runs, err := skillrun.NewService(&afterRestartStore{Store: f.repo, err: busy}, testRecipeResolver{f.recipe})
	if err != nil {
		t.Fatal(err)
	}
	f.runtime.Runs = runs
	if _, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", false, 50); !errors.Is(err, busy) {
		t.Fatalf("continuation err = %v, want the read's own error", err)
	}
	operation, _, planStep := skillrun.StepIdentityAt(f.run.ID, "front", 0)
	earlier, found, err := f.repo.GetExecutionGrantByOperation(ctx, "owner-a", "session-a", operation, planStep)
	if err != nil || !found || earlier.Status != executiongrant.Bound {
		t.Fatalf("attempt 0 grant = %+v found=%v err=%v, want the person's bound approval", earlier, found, err)
	}
	if _, found, err := f.repo.GetExecutionGrantByOperation(ctx, "owner-a", "session-a", "no-such-operation", planStep); err != nil || found {
		t.Fatalf("unknown operation found=%v err=%v, want not found", found, err)
	}
	if _, err := f.repo.db.Exec(`UPDATE execution_grants SET status='denied', task_id=NULL WHERE request_id=?`,
		earlier.RequestID); err != nil {
		t.Fatal(err)
	}
	submits := f.gateway.submits
	result, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", false, 50)
	if err != nil || !result.Paused || result.TaskID != "" || f.gateway.submits != submits {
		t.Fatalf("replay paused=%v reason=%q task=%q err=%v submits %d->%d, want it held without a submission",
			result.Paused, result.Reason, result.TaskID, err, submits, f.gateway.submits)
	}
}
