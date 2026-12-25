package sqlite

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// #808: an approved production plan never takes the series away from the
// approve mode. A plan that names the views pays for them; a plan that does not
// cover them (3D steps only, used up) leaves them to the mode's own rules, so
// no view is left on a card nobody can reach.

// approvePlan approves a production plan for the session with the given steps
// and limit.
func (f *continuationFixture) approvePlan(t *testing.T, steps []budget.PlanStep, limit int) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	production, err := f.repo.CreateProductionBudget(ctx, budget.ProductionBudget{
		ID: "pb-808", OwnerID: "owner-a", SessionID: "session-a",
		Plan:   budget.Plan{Title: "plan", Steps: steps},
		Limits: []budget.Amount{budget.Legacy(limit)}, State: budget.StatePending, CreatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.DecideProductionBudget(ctx, "owner-a", production.ID, "owner-a", true, now); err != nil {
		t.Fatal(err)
	}
}

func imageSteps(count int) []budget.PlanStep {
	steps := make([]budget.PlanStep, count)
	for i := range steps {
		steps[i] = budget.PlanStep{Capability: "image-to-image", OfferingID: "offering-i2i", Estimate: budget.Legacy(4)}
	}
	return steps
}

// toolRun is the run the Agent tool made next to the fixture's own.
func (f *continuationFixture) toolRun(t *testing.T) skillrun.Run {
	t.Helper()
	ctx := context.Background()
	runs, err := f.runtime.List(ctx, "owner-a", "session-a", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range runs {
		if run.ID != f.run.ID {
			return run
		}
	}
	t.Fatal("the tool made no run")
	return skillrun.Run{}
}

// noGrantLeftPending fails when a view of the run waits on a card.
func (f *continuationFixture) noGrantLeftPending(t *testing.T, run skillrun.Run) {
	t.Helper()
	for _, step := range run.Steps {
		if step.GrantRequestID == "" {
			continue
		}
		grant, err := f.repo.GetExecutionGrant(context.Background(), "owner-a", step.GrantRequestID)
		if err != nil || grant.Status == executiongrant.Pending {
			t.Fatalf("%s grant = %+v err=%v, want none left pending", step.Spec.Key, grant, err)
		}
	}
}

func TestApproveModeFinishesTheGroupWhateverThePlanSays808(t *testing.T) {
	cases := []struct {
		name         string
		steps        []budget.PlanStep
		limit        int
		wantPictures int
		wantActor    string // decided by on the later views
	}{
		// The plan only pays for 3D: the 2D views are off the plan and the mode
		// carries them, all four of a four-view request.
		{"plan with 3D steps only", []budget.PlanStep{{Capability: "image-to-3d", OfferingID: "offering-3d",
			Estimate: budget.Legacy(4)}}, 100, 4, executiongrant.PolicyActorPrefix + "budget"},
		// The plan reserves the three required views: it pays for them and the
		// right view it does not reserve is left alone, the group reports complete.
		{"plan covering the three required views", imageSteps(3), 100, 3, executiongrant.BudgetActorPrefix + "pb-808"},
		// The plan is smaller than one view: it is used up at once and the mode
		// carries the views (the plan's coverage still keeps the right view out).
		{"plan used up", imageSteps(3), 1, 3, executiongrant.PolicyActorPrefix + "budget"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newContinuationFixtureWithMode(t, false, "budget")
			f.approvePlan(t, c.steps, c.limit)
			executor, command := f.toolFor(t, `{"subject_type":"humanoid","include_right":true}`)
			submits, final := f.runTool(t, executor, command)
			if submits != c.wantPictures || len(final.Pictures) != c.wantPictures ||
				!strings.Contains(final.AgentContent, "completed") || strings.Contains(final.AgentContent, "paused") {
				t.Fatalf("submissions = %d, final = %+v", submits, final)
			}
			run := f.toolRun(t)
			f.noGrantLeftPending(t, run)
			front := run.Steps[0]
			if grant, err := f.repo.GetExecutionGrant(context.Background(), "owner-a", front.GrantRequestID); err != nil ||
				grant.Status == executiongrant.Pending {
				t.Fatalf("front grant = %+v err=%v: the front view must not wait on a card the plan does not need", grant, err)
			}
			for _, step := range run.Steps[1:c.wantPictures] {
				grant, err := f.repo.GetExecutionGrant(context.Background(), "owner-a", step.GrantRequestID)
				if err != nil || grant.DecidedBy != c.wantActor {
					t.Fatalf("%s grant = %+v err=%v, want decided by %s", step.Spec.Key, grant, err, c.wantActor)
				}
			}
			if c.wantPictures == 3 {
				if right := run.Steps[3]; right.TaskID != "" {
					t.Fatalf("the plan does not reserve the right view but it started: %+v", right)
				}
			}
		})
	}
}

// The plan keeps its old guarantee for a request that does not ask for the
// right view and for the views it covers: the right view stays unmade (#663).
func TestApproveModeWithAPlanCoveringThreeViewsLeavesTheRightViewAlone808(t *testing.T) {
	f := newContinuationFixtureWithMode(t, true, "budget")
	order, last := f.continueAll(t, []string{"right"}, f.startFront(t))
	if len(order) != 2 || last.Paused || len(last.Completed) != 3 {
		t.Fatalf("budget series = %v, last %+v", order, last)
	}
	if right := f.step(t, "right"); right.TaskID != "" {
		t.Fatalf("the plan does not reserve the right view but it started: %+v", right)
	}
}

// #808: the strict mode's consent is one person's approval of the group, so the
// redraws it carries stop at max_attempts_per_view even when the turn's
// checkpoint would allow more, and the person gets one step to go on.
func TestStrictConsentRedrawsStopAtTheAttemptLimit808(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "manual")
	ctx := context.Background()
	front := f.startFrontApprovedByPerson(t)
	f.finish(t, front, "asset-front")
	result, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", nil, 50)
	if err != nil || result.TaskID == "" {
		t.Fatalf("left submit: %+v %v", result, err)
	}
	left := result.TaskID
	f.finish(t, left, "asset-left")
	f.assets.bad["asset-left"] = continuationPicture(t, 64, 64, 28, 20, 8)
	result, err = f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, left, "turn-a", nil, 50)
	if err != nil || !result.Retried || result.Attempt != 1 || result.TaskID == "" {
		t.Fatalf("first redraw: %+v err=%v", result, err)
	}
	if grant := f.grantOf(t, "left"); grant.Status == executiongrant.Pending {
		t.Fatalf("the redraw asked a person again: %+v", grant)
	}
	retry := result.TaskID
	f.finish(t, retry, "asset-left-2")
	f.assets.bad["asset-left-2"] = continuationPicture(t, 64, 64, 28, 20, 8)
	result, err = f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, retry, "turn-a", nil, 50)
	if err != nil || !result.Paused || result.Reason != threeview.ReasonConsistencyExhausted || result.TaskID != "" {
		t.Fatalf("second redraw: %+v err=%v, want it stopped at max_attempts_per_view", result, err)
	}
	if f.gateway.submits != 3 {
		t.Fatalf("submissions = %d, want the front and two attempts of the left view", f.gateway.submits)
	}
	// One step goes on: the person's own retry on the card is the consent.
	principal := executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}
	group, err := f.views.Advance(ctx, principal, "session-a", f.run.ID, "left", threeview.Retry, 1)
	if err != nil {
		t.Fatal(err)
	}
	if slot := slotOf(group, "left"); slot.Status == threeview.AwaitingApproval || slot.TaskID == "" {
		t.Fatalf("the person's retry = %+v, want it running without a card", slot)
	}
}

// #808: a series that cannot go on keeps the rejected picture and its reasons
// instead of restarting the view for nothing; the person can still replace it
// or retry it on the card.
func TestARejectedViewIsKeptWhenTheSeriesCannotGoOn808(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	ctx := context.Background()
	modes := &switchModes{mode: "auto"}
	f.runtime.Grants.Modes = modes
	front := f.startFrontByPolicy(t)
	f.finish(t, front, "asset-front")
	result, err := f.views.Continue(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a")
	if err != nil || result.TaskID == "" {
		t.Fatalf("left submit: %+v %v", result, err)
	}
	left := result.TaskID
	f.finish(t, left, "asset-left")
	f.assets.bad["asset-left"] = continuationPicture(t, 64, 64, 28, 20, 8)
	// The person moved the session to the strict mode: a front view the policy
	// approved is no consent, so the redraw is not the server's to start.
	modes.mode = "manual"
	result, err = f.views.Continue(ctx, "owner-a", "session-a", f.run.ID, left, "turn-a")
	if err != nil || !result.Paused || result.Reason != threeview.ReasonBudgetNotCovered || result.TaskID != "" {
		t.Fatalf("continuation after the switch = %+v err=%v", result, err)
	}
	if step := f.step(t, "left"); step.Attempt != 0 || step.Review != skillrun.Rejected || string(step.TaskID) != left {
		t.Fatalf("the rejected left view was restarted: %+v", step)
	}
	if result.FailedReasons == "" {
		t.Fatalf("the rejection reasons were lost: %+v", result)
	}
}
