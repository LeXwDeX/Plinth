package sqlite

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// #808: "agree once, then it goes on". Every approval mode finishes a
// three-view or four-view group after its front view: the auto and approve
// modes by their own policy (the later views only count toward the approval
// window), the strict mode because a person approved the front view.

// startFirstView starts the group's front view the way a turn of the mode
// does: by the policy (auto, approve) or, in the strict mode, after the person
// approved the card.
func (f *continuationFixture) startFirstView(t *testing.T, mode string) string {
	t.Helper()
	if mode != "manual" {
		return f.startFrontByPolicy(t)
	}
	return f.startFrontApprovedByPerson(t)
}

// startFrontApprovedByPerson is the strict mode's front view: the Agent's
// grant waits on its card, the person approves it, the view is submitted.
func (f *continuationFixture) startFrontApprovedByPerson(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	if _, _, err := f.runtime.PrepareStep(ctx, "owner-a", f.run.ID, "front"); err != nil {
		t.Fatal(err)
	}
	_, grant, err := f.runtime.RequestAgentGrantWithBudget(ctx, "owner-a", f.run.ID, "front", "turn-a")
	if err != nil || grant.Status != executiongrant.Pending || !grant.BudgetEligible {
		t.Fatalf("strict front grant = %+v err=%v, want a pending eligible grant", grant, err)
	}
	f.approveByPerson(t, grant.RequestID)
	_, accepted, err := f.runtime.SubmitStep(ctx, "owner-a", f.run.ID, "front")
	if err != nil || accepted.TaskID == "" {
		t.Fatalf("front submit = %+v err=%v", accepted, err)
	}
	return string(accepted.TaskID)
}

func (f *continuationFixture) approveByPerson(t *testing.T, requestID string) {
	t.Helper()
	if _, err := f.repo.DecideExecutionGrant(context.Background(), "owner-a", requestID, "owner-a", executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
}

func (f *continuationFixture) grantOf(t *testing.T, key string) executiongrant.Grant {
	t.Helper()
	grant, err := f.repo.GetExecutionGrant(context.Background(), "owner-a", f.step(t, key).GrantRequestID)
	if err != nil {
		t.Fatalf("%s grant: %v", key, err)
	}
	return grant
}

func TestEveryModeFinishesTheGroupAfterTheFrontView808(t *testing.T) {
	for _, mode := range []string{"auto", "budget", "manual"} {
		for _, includeRight := range []bool{false, true} {
			name := mode + "/three views"
			wantViews, optional := []string{"left", "back"}, []string(nil)
			if includeRight {
				optional = []string{"right"}
				name, wantViews = mode+"/four views", []string{"left", "back", "right"}
			}
			t.Run(name, func(t *testing.T) {
				f := newContinuationFixtureWithMode(t, false, mode)
				ctx := context.Background()
				if ok, err := f.views.CanContinue(ctx, "owner-a", "session-a", f.run.ID); err != nil || !ok {
					t.Fatalf("CanContinue = %v %v, want true in every mode", ok, err)
				}
				order, last := f.continueAll(t, optional, f.startFirstView(t, mode))
				if strings.Join(order, ",") != strings.Join(wantViews, ",") {
					t.Fatalf("submitted views after the front = %v, want %v", order, wantViews)
				}
				if last.Paused || len(last.Completed) != len(wantViews)+1 || !last.Group.Complete {
					t.Fatalf("final result = %+v", last)
				}
				if last.Group.RequestedViews != len(wantViews)+1 {
					t.Fatalf("requested views = %d, want %d", last.Group.RequestedViews, len(wantViews)+1)
				}
				if f.gateway.submits != len(wantViews)+1 {
					t.Fatalf("submissions = %d", f.gateway.submits)
				}
				// No later view asked a person: each was decided by the mode's
				// own policy, under that mode's actor.
				for _, key := range wantViews {
					grant := f.grantOf(t, key)
					if grant.Status == executiongrant.Pending || !grant.ApprovedByPolicy() ||
						grant.DecidedBy != executiongrant.PolicyActorPrefix+mode {
						t.Fatalf("%s grant = %+v, want approved by policy:%s", key, grant, mode)
					}
				}
				if !includeRight {
					if right := f.step(t, "right"); right.TaskID != "" || right.Phase != skillrun.Planned {
						t.Fatalf("a three-view request started the optional right view: %+v", right)
					}
				}
			})
		}
	}
}

// #808: the 100-step window only counts the later views. When it falls on the
// front view the front view asks once and one approval carries the group;
// when it falls inside the group the views are counted but never stopped.
func TestTheApprovalWindowOnlyCountsTheLaterViews808(t *testing.T) {
	for _, mode := range []string{"auto", "budget"} {
		for _, includeRight := range []bool{false, true} {
			for _, at := range []string{"front view", "middle of the group"} {
				t.Run(mode+"/"+strconv.FormatBool(includeRight)+"/"+at, func(t *testing.T) {
					f := newContinuationFixtureWithMode(t, false, mode)
					ctx := context.Background()
					offset := 100 // the front view is the 101st step: the window falls on it
					if at == "middle of the group" {
						offset = 98 // front 99th, left 100th (asks nothing), back would be due
					}
					f.runtime.Grants.Policy = f.runtime.Grants.Policy.WithCheckpoints(map[string]int{"auto": 100, "budget": 100})
					f.runtime.Grants.SessionPaidSteps = func(ctx context.Context, owner, session string) (int, error) {
						n, err := f.repo.SessionApprovedGrants(ctx, owner, session)
						return n + offset, err
					}
					var front string
					if at == "front view" {
						if _, _, err := f.runtime.PrepareStep(ctx, "owner-a", f.run.ID, "front"); err != nil {
							t.Fatal(err)
						}
						_, grant, err := f.runtime.RequestAgentGrantWithBudget(ctx, "owner-a", f.run.ID, "front", "turn-a")
						if err != nil || grant.Status != executiongrant.Pending {
							t.Fatalf("front view on the window point = %+v err=%v, want one approval card", grant, err)
						}
						f.approveByPerson(t, grant.RequestID)
						_, accepted, err := f.runtime.SubmitStep(ctx, "owner-a", f.run.ID, "front")
						if err != nil {
							t.Fatal(err)
						}
						front = string(accepted.TaskID)
					} else {
						front = f.startFrontByPolicy(t)
					}
					want, optional := 2, []string(nil)
					if includeRight {
						want, optional = 3, []string{"right"}
					}
					order, last := f.continueAll(t, optional, front)
					if len(order) != want || last.Paused || !last.Group.Complete {
						t.Fatalf("views after the front = %v, last = %+v", order, last)
					}
					for _, key := range order {
						if grant := f.grantOf(t, key); grant.Status == executiongrant.Pending || !grant.ApprovedByPolicy() {
							t.Fatalf("%s grant = %+v, want approved by the policy without a card", key, grant)
						}
					}
					// Every view still counts toward the next window.
					if n, _ := f.runtime.Grants.SessionPaidSteps(ctx, "owner-a", "session-a"); n != offset+want+1 {
						t.Fatalf("counted steps = %d, want %d", n, offset+want+1)
					}
				})
			}
		}
	}
}

// #808: in the strict mode a front view the policy approved (the group started
// in another mode) is no consent: after a switch to strict the next view does
// not run, it waits for the person.
func TestStrictModeNeedsThePersonsApprovalOfTheFrontView808(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	ctx := context.Background()
	modes := &switchModes{mode: "auto"}
	f.runtime.Grants.Modes = modes
	front := f.startFrontByPolicy(t)
	modes.mode = "manual"
	f.finish(t, front, "asset-front")
	submits := f.gateway.submits
	result, err := f.views.Continue(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a")
	if err != nil || !result.Paused || result.Reason != threeview.ReasonBudgetNotCovered || result.TaskID != "" ||
		f.gateway.submits != submits {
		t.Fatalf("strict continuation after a policy-approved front = %+v err=%v", result, err)
	}
	if left := f.step(t, "left"); left.TaskID != "" || left.Phase != skillrun.Planned {
		t.Fatalf("the left view started without consent: %+v", left)
	}
}

// #808: the consent is the group's own. A new group the Agent starts in the
// same strict session asks for its front view again, and a person's click on a
// 2D view of the card is the consent for that view.
func TestStrictConsentBelongsToOneGroupAndAPersonsClickIsConsent808(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "manual")
	ctx := context.Background()
	front := f.startFrontApprovedByPerson(t)
	f.finish(t, front, "asset-front")
	// A second group of the session: its front view asks, whatever the first
	// group's approval.
	recipe := f.step(t, "front")
	second, err := f.runtime.Create(ctx, skillrun.CreateCommand{OwnerID: "owner-a", SessionID: "session-a",
		RecipeID: "image-three-view", ExpectedRevision: "r1", SelectedOfferingID: "offering-i2i",
		SourceAssetID: "source-a", IdempotencyKey: "cont-create-808-second"})
	if err != nil || recipe.Spec.Key != "front" {
		t.Fatal(err)
	}
	if _, _, err := f.runtime.PrepareStep(ctx, "owner-a", second.ID, "front"); err != nil {
		t.Fatal(err)
	}
	_, grant, err := f.runtime.RequestAgentGrantWithBudget(ctx, "owner-a", second.ID, "front", "turn-b")
	if err != nil || grant.Status != executiongrant.Pending {
		t.Fatalf("the second group's front grant = %+v err=%v, want a card", grant, err)
	}
	// The person clicks the left view of the first group on its card: the click
	// is the consent, no second card.
	principal := executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}
	group, err := f.views.Advance(ctx, principal, "session-a", f.run.ID, "left", threeview.Start, 0)
	if err != nil {
		t.Fatal(err)
	}
	left := slotOf(group, "left")
	if left.Status == threeview.AwaitingApproval || left.TaskID == "" {
		t.Fatalf("the person's own click on a 2D view = %+v, want it running without a card", left)
	}
	if got := f.grantOf(t, "left"); got.Status == executiongrant.Pending {
		t.Fatalf("left grant = %+v", got)
	}
}

// #808: the card reads the server's projection: how many views the group is
// asked for, and whether the server is carrying it on (a view in flight, the
// turn that started the group still running, the mode letting it go on).
func TestGroupProjectionSaysHowManyViewsAndWhetherItContinues808(t *testing.T) {
	ended := false
	setTurn := func(f *continuationFixture, t *testing.T) {
		views, err := threeview.New(threeview.Config{Runtime: f.runtime, Sessions: ownsSessions{f.repo},
			Schema: f.schema, Assets: f.assets, Review: f.review,
			TurnEnded: func(_ context.Context, owner, session, turn string) (bool, error) {
				if owner != "owner-a" || session != "session-a" || turn != "turn-a" {
					t.Errorf("turn lookup = %s %s %s", owner, session, turn)
				}
				return ended, nil
			}})
		if err != nil {
			t.Fatal(err)
		}
		f.views = views
	}
	t.Run("auto and approve", func(t *testing.T) {
		for _, mode := range []string{"auto", "budget"} {
			ended = false
			f := newContinuationFixtureWithMode(t, false, mode)
			setTurn(f, t)
			front := f.startFrontByPolicy(t)
			group := f.group(t)
			if !group.Continuing || group.RequestedViews != 3 {
				t.Fatalf("%s: running group = continuing %v, views %d", mode, group.Continuing, group.RequestedViews)
			}
			ended = true
			if f.group(t).Continuing {
				t.Fatalf("%s: a group whose turn ended still reads as continuing", mode)
			}
			ended = false
			f.finish(t, front, "asset-front")
			// Nothing in flight between two views: not continuing until the next starts.
			if f.group(t).Continuing {
				t.Fatalf("%s: a group with no view in flight reads as continuing", mode)
			}
		}
	})
	t.Run("strict only after the front view's approval", func(t *testing.T) {
		ended = false
		f := newContinuationFixtureWithMode(t, false, "manual")
		setTurn(f, t)
		ctx := context.Background()
		if _, _, err := f.runtime.PrepareStep(ctx, "owner-a", f.run.ID, "front"); err != nil {
			t.Fatal(err)
		}
		_, grant, err := f.runtime.RequestAgentGrantWithBudget(ctx, "owner-a", f.run.ID, "front", "turn-a")
		if err != nil || grant.Status != executiongrant.Pending {
			t.Fatalf("front grant = %+v err=%v", grant, err)
		}
		if group := f.group(t); group.Continuing {
			t.Fatalf("a front view still waiting for its card reads as continuing: %+v", group)
		}
		f.approveByPerson(t, grant.RequestID)
		if _, _, err := f.runtime.SubmitStep(ctx, "owner-a", f.run.ID, "front"); err != nil {
			t.Fatal(err)
		}
		if group := f.group(t); !group.Continuing || group.RequestedViews != 3 {
			t.Fatalf("the approved front view is running: continuing %v, views %d", group.Continuing, group.RequestedViews)
		}
	})
	t.Run("a group a person started is not carried on", func(t *testing.T) {
		ended = false
		f := newContinuationFixtureWithMode(t, false, "auto")
		setTurn(f, t)
		principal := executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}
		group, err := f.views.Advance(context.Background(), principal, "session-a", f.run.ID, "front", threeview.Start, 0)
		if err != nil || group.Continuing {
			t.Fatalf("a view started on the card reads as continuing: %+v err=%v", group, err)
		}
	})
}

// #808: one create_three_view call in the strict mode stops at the front view's
// card, and after the person approves it the same call makes the rest.
func TestAgentToolFinishesTheGroupAfterTheStrictApproval808(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "manual")
	executor, command := f.toolFor(t, `{"subject_type":"humanoid","include_right":true}`)
	ctx := context.Background()
	observe := func(chat.ToolObservation) error { return nil }
	first, err := executor.Execute(ctx, command, observe)
	if err != nil || first.AwaitTask || !first.Suspend || f.gateway.submits != 0 {
		t.Fatalf("strict first call: %+v err=%v submissions=%d", first, err, f.gateway.submits)
	}
	// The tool made its own run next to the fixture's.
	runs, err := f.runtime.List(ctx, "owner-a", "session-a", "", 10)
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs = %d err=%v", len(runs), err)
	}
	run := runs[0]
	if run.ID == f.run.ID {
		run = runs[1]
	}
	f.approveByPerson(t, run.Steps[0].GrantRequestID)
	result, err := executor.Execute(ctx, command, observe)
	if err != nil || !result.AwaitTask || result.TaskID == "" {
		t.Fatalf("front after the approval: %+v err=%v", result, err)
	}
	for i := 0; i < 6 && result.AwaitTask; i++ {
		command.BoundTaskID, command.FrozenIdempotencyKey = result.TaskID, ""
		f.finish(t, command.BoundTaskID, "asset-strict-"+strconv.Itoa(i))
		if result, err = executor.Execute(ctx, command, observe); err != nil {
			t.Fatalf("replay %d: %v", i, err)
		}
	}
	if f.gateway.submits != 4 || len(result.Pictures) != 4 || !strings.Contains(result.AgentContent, "completed") {
		t.Fatalf("submissions = %d, final = %+v", f.gateway.submits, result)
	}
	for _, step := range func() []skillrun.Step { r, _ := f.runtime.Get(ctx, "owner-a", run.ID); return r.Steps }()[1:] {
		grant, err := f.repo.GetExecutionGrant(ctx, "owner-a", step.GrantRequestID)
		if err != nil || grant.Status == executiongrant.Pending || grant.DecidedBy != executiongrant.PolicyActorPrefix+"manual" {
			t.Fatalf("%s grant = %+v err=%v", step.Spec.Key, grant, err)
		}
	}
}

// #808: the strict consent is the person's approval of the group, not of one
// attempt of its front view. A front view the check rejected is redrawn on that
// consent, and the views after it still go on without a card.
func TestStrictConsentSurvivesARedrawOfTheFrontView808(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "manual")
	ctx := context.Background()
	front := f.startFrontApprovedByPerson(t)
	f.finish(t, front, "asset-front")
	f.assets.bad["asset-front"] = continuationPicture(t, 64, 64, 0, 0, 40) // touches the frame: rejected
	result, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", nil, 50)
	if err != nil || !result.Retried || result.View != "front" || result.TaskID == "" {
		t.Fatalf("front redraw = %+v err=%v", result, err)
	}
	f.finish(t, result.TaskID, "asset-front-2")
	result, err = f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, result.TaskID, "turn-a", nil, 50)
	if err != nil || result.Paused || result.View != "left" || result.TaskID == "" {
		t.Fatalf("left after the front redraw = %+v err=%v, want it to go on on the person's consent", result, err)
	}
	if grant := f.grantOf(t, "left"); grant.Status == executiongrant.Pending {
		t.Fatalf("the left view asked a person again: %+v", grant)
	}
}

// #808: a person's own click that starts the front view on the card is their
// consent too (#702), so the strict mode carries the rest of the group on it
// just as on an approval of the Agent's card.
func TestStrictConsentAcceptsThePersonsClickOnTheFrontView808(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "manual")
	ctx := context.Background()
	principal := executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}
	group, err := f.views.Advance(ctx, principal, "session-a", f.run.ID, "front", threeview.Start, 0)
	if err != nil {
		t.Fatal(err)
	}
	front := slotOf(group, "front")
	if front.TaskID == "" || front.Status == threeview.AwaitingApproval {
		t.Fatalf("the person's click on the front view = %+v, want it running without a card", front)
	}
	f.finish(t, front.TaskID, "asset-front")
	result, err := f.views.Continue(ctx, "owner-a", "session-a", f.run.ID, front.TaskID, "turn-a")
	if err != nil || result.Paused || result.View != "left" || result.TaskID == "" {
		t.Fatalf("left after the person's click on the front = %+v err=%v, want it to go on", result, err)
	}
	if grant := f.grantOf(t, "left"); grant.Status == executiongrant.Pending {
		t.Fatalf("the left view asked a person again: %+v", grant)
	}
}

// #808: only a redraw the strict consent itself carried keeps the consent. A
// front view redrawn by another mode's policy (here auto) is no person's
// approval, so after a switch to strict the next view still waits for one.
func TestStrictModeDoesNotTakeAnotherModesFrontRedrawAsConsent808(t *testing.T) {
	f := newContinuationFixtureWithMode(t, false, "auto")
	ctx := context.Background()
	modes := &switchModes{mode: "auto"}
	f.runtime.Grants.Modes = modes
	front := f.startFrontByPolicy(t)
	f.finish(t, front, "asset-front")
	f.assets.bad["asset-front"] = continuationPicture(t, 64, 64, 0, 0, 40) // touches the frame: rejected
	result, err := f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, front, "turn-a", nil, 50)
	if err != nil || !result.Retried || result.View != "front" || result.TaskID == "" {
		t.Fatalf("front redraw = %+v err=%v", result, err)
	}
	if grant := f.grantOf(t, "front"); grant.DecidedBy != executiongrant.PolicyActorPrefix+"auto" {
		t.Fatalf("the redraw grant = %+v, want approved by policy:auto", grant)
	}
	modes.mode = "manual"
	f.finish(t, result.TaskID, "asset-front-2")
	submits := f.gateway.submits
	result, err = f.views.ContinueWithin(ctx, "owner-a", "session-a", f.run.ID, result.TaskID, "turn-a", nil, 50)
	if err != nil || !result.Paused || result.Reason != threeview.ReasonBudgetNotCovered || result.TaskID != "" ||
		f.gateway.submits != submits {
		t.Fatalf("strict continuation after an auto redraw of the front = %+v err=%v", result, err)
	}
	if left := f.step(t, "left"); left.TaskID != "" || left.Phase != skillrun.Planned {
		t.Fatalf("the left view started without consent: %+v", left)
	}
}
