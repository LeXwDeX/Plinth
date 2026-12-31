package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// stopAfterGrant stops the turn right after its nth grant is stored.
type stopAfterGrant struct {
	*Repository
	left int
	stop func()
}

func (s *stopAfterGrant) count() {
	if s.left--; s.left == 0 {
		s.stop()
	}
}

func (s *stopAfterGrant) PreparePending(ctx context.Context, identity executiongrant.Identity, source, turn string) (executiongrant.Grant, error) {
	defer s.count()
	return s.Repository.PreparePending(ctx, identity, source, turn)
}

func (s *stopAfterGrant) PreparePendingWithBudget(ctx context.Context, identity executiongrant.Identity, source, turn string, eligible bool) (executiongrant.Grant, error) {
	defer s.count()
	return s.Repository.PreparePendingWithBudget(ctx, identity, source, turn, eligible)
}

// A Stop between the grant of the front view (first or redrawn) and its record
// on the step left a grant no step named: the sweep never saw it, and the person
// could not start the view again for good, because that grant is the Agent's
// (#1469). A Stop stores its intent, which makes the policy refuse the grant,
// and then ends the turn's context.
func TestStopBetweenGrantAndStepLeavesTheViewUsable(t *testing.T) {
	for name, nth := range map[string]int{"first attempt": 1, "redraw": 2} {
		for _, how := range []string{"intent", "intent and context"} {
			t.Run(name+"/"+how, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				f := newContinuationFixtureWithMode(t, false, "auto")
				f.runtime.Grants.Grants = &stopAfterGrant{Repository: f.repo, left: nth, stop: func() {
					if _, err := f.repo.db.Exec(`UPDATE go_chat_turns SET stop_requested=1 WHERE assistant_message_id='turn-a'`); err != nil {
						t.Error(err)
					}
					if how != "intent" {
						cancel()
					}
				}}
				executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
				observe := func(chat.ToolObservation) error { return nil }
				result, err := executor.Execute(ctx, command, observe)
				if nth == 2 {
					if err != nil || result.TaskID == "" {
						t.Fatalf("front: %+v %v", result, err)
					}
					command.BoundTaskID = result.TaskID
					f.rejectFront(t, result.TaskID)
					_, _ = executor.Execute(ctx, command, observe)
				}
				step := f.toolRun(t).Steps[0]
				if step.Attempt != nth-1 || step.GrantRequestID == "" || step.Phase != skillrun.GrantPending {
					t.Fatalf("step = %+v, want its new grant recorded", step)
				}
				if f.gateway.submits != nth-1 {
					t.Fatalf("submits = %d, want none after the stop", f.gateway.submits)
				}

				// The sweep closes a card nobody can answer.
				background := context.Background()
				grants, err := f.repo.ListUnansweredSkillGrants(background, "", 10, endedTurnStatesForTest, time.Time{})
				if err != nil {
					t.Fatal(err)
				}
				for _, grant := range grants {
					if _, err := f.repo.CancelUnansweredSkillGrant(background, grant, endedTurnStatesForTest); err != nil {
						t.Fatal(err)
					}
				}

				run := f.toolRun(t)
				groups, err := f.views.List(background, string(run.OwnerID), run.SessionID)
				if err != nil {
					t.Fatal(err)
				}
				front := threeview.Slot{}
				for _, group := range groups {
					if group.RunID == run.ID {
						front = slotOf(group, "front")
					}
				}
				action := threeview.Start
				if front.Retryable {
					action = threeview.Retry
				}
				group, err := f.views.Advance(background, perspectivePerson, run.SessionID, run.ID, "front", action, step.Attempt)
				if err != nil || slotOf(group, "front").TaskID == "" || f.gateway.submits != nth {
					t.Fatalf("%s by the person = %+v err=%v submits=%d, want one new Task",
						action, slotOf(group, "front"), err, f.gateway.submits)
				}
			})
		}
	}
}

// stopAfterApproval stops the turn right after the policy approved a grant; with
// fail set the approval fails once instead, as a database error does.
type stopAfterApproval struct {
	*Repository
	fail bool
	stop func()
}

func (s *stopAfterApproval) ApproveExecutionGrantByPolicy(ctx context.Context, owner, request, actor string) (executiongrant.Grant, error) {
	stop := s.stop
	s.stop = func() {}
	if s.fail {
		s.fail = false
		stop()
		return executiongrant.Grant{}, errors.New("database is unavailable")
	}
	defer stop()
	return s.Repository.ApproveExecutionGrantByPolicy(ctx, owner, request, actor)
}

// #1478: a Stop between the approval and the submission of the front view, or
// after a policy that failed with the grant already stored, left a view that read
// "starting" for good or could never be started again. After the sweep the person
// starts it with one click, and one Task is made.
func TestStopBeforeTheSubmissionLeavesTheViewRetryable1478(t *testing.T) {
	for name, fail := range map[string]bool{"approved": false, "the policy failed": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newContinuationFixtureWithMode(t, false, "auto")
			f.runtime.Grants.Grants = &stopAfterApproval{Repository: f.repo, fail: fail, stop: func() {
				if _, err := f.repo.db.Exec(`UPDATE go_chat_turns SET stop_requested=1 WHERE assistant_message_id='turn-a'`); err != nil {
					t.Error(err)
				}
			}}
			executor, command := f.toolFor(t, `{"subject_type":"humanoid"}`)
			_, _ = executor.Execute(ctx, command, func(chat.ToolObservation) error { return nil })
			run := f.toolRun(t)
			if f.gateway.submits != 0 || run.Steps[0].TaskID != "" {
				t.Fatalf("submits = %d, step = %+v; want none after the stop", f.gateway.submits, run.Steps[0])
			}
			grants, err := f.repo.ListUnansweredSkillGrants(ctx, "", 10, endedTurnStatesForTest, time.Time{})
			if err != nil || len(grants) != 1 {
				t.Fatalf("the sweep reads %d grants, %v; want the front view's", len(grants), err)
			}
			if done, err := f.repo.CancelUnansweredSkillGrant(ctx, grants[0], endedTurnStatesForTest); err != nil || !done {
				t.Fatalf("cancelled = %v, %v", done, err)
			}
			groups, err := f.views.List(ctx, string(run.OwnerID), run.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			for _, group := range groups {
				if group.RunID != run.ID {
					continue
				}
				if front := slotOf(group, "front"); front.Status != threeview.Denied || !front.Retryable {
					t.Fatalf("front = %+v, want it retryable", front)
				}
			}
			group, err := f.views.Advance(ctx, perspectivePerson, run.SessionID, run.ID, "front", threeview.Retry, 0)
			if err != nil || slotOf(group, "front").TaskID == "" || f.gateway.submits != 1 {
				t.Fatalf("retry = %+v, %v, submits = %d; want one Task", slotOf(group, "front"), err, f.gateway.submits)
			}
		})
	}
}
