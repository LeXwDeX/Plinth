package assetlistrunner_test

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/assetlistrunner"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1343, over the real stores and services: the Agent reports the first item
// failed after a failure that reports a charge, or after a paid job whose
// result was not stored. The runner does not start the
// second item, not even when the person was away at that moment and comes back.
// One resume continues with the second item; the charged one is not made again.
func TestAChargedFailureTheAgentReportsPausesTheListUntilOneResume(t *testing.T) {
	charged := generation.Failure{Class: generation.FailureUpstreamUnavailable, Charged: true}
	for name, test := range map[string]struct {
		failure generation.Failure
		away    bool
	}{
		"present":    {failure: charged},
		"away":       {failure: charged, away: true},
		"not stored": {failure: generation.Failure{Class: generation.FailureIntegrity}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			product, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			application := product.Application()
			schema := *application.AssetList
			execution := *schema.Execution
			execution.Enabled = true
			schema.Execution = &execution
			stack := newRestartStack(t, filepath.Join(t.TempDir(), "charged.db"), application, schema)
			defer stack.repository.Close()
			projectID, listID := seedRestartRun(t, stack, application)
			sessionTasks := map[string][]generation.Task{}
			source := func(_ context.Context, _, sessionID string, _ generation.TaskID) ([]generation.Task, error) {
				return sessionTasks[sessionID], nil
			}
			stack.chat.SetAssetLists(chat.AssetListPolicy{Service: stack.lists, Schema: schema, Tasks: source})
			runner := assetlistrunner.New(assetlistrunner.Config{
				Runs: stack.repository.AssetListRunRepository(), Lists: stack.lists, Chat: stack.chat, Tasks: source,
				Scheduler: stack.scheduler, Schema: schema, Clock: time.Now, Logger: slog.New(slog.DiscardHandler),
			})
			advance := func() {
				t.Helper()
				if err := runner.Advance(ctx); err != nil {
					t.Fatal(err)
				}
			}
			items := func() []assetlist.Item {
				t.Helper()
				stored, err := stack.repository.AssetListRunRepository().ItemsByList(ctx, testOwner, listID)
				if err != nil || len(stored) != 2 {
					t.Fatalf("items = %+v, %v", stored, err)
				}
				return stored
			}

			advance()
			first := items()[0]
			sessionTasks[first.SessionID] = []generation.Task{{
				ID: "task-charged", State: generation.TaskFailed, SessionID: first.SessionID, CreatedAt: time.Now(),
				Offering: generation.Offering{CreditsMetered: true},
				Failure:  &test.failure,
			}}
			if test.away {
				if _, err := stack.repository.AssetListRunRepository().UpdateRunStatus(ctx, testOwner, listID,
					assetlist.RunRunning, assetlist.RunPaused, assetlist.PausePresence, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			result, err := stack.chat.SubmitAssetListItem(ctx, chat.ToolCommand{
				OwnerID: testOwner, SessionID: first.SessionID, AssistantMessageID: first.LastTurnMessageID,
				Call:    agents.ToolCall{ID: "call-a", Name: "submit_asset_list_item", Arguments: []byte(`{"status":"failed","reason":"gave up"}`)},
				Options: chat.TurnOptions{AssetListItemID: first.ID, ProjectID: projectID},
			})
			if err != nil || result.Error != "" {
				t.Fatalf("report = %+v, %v", result, err)
			}
			if err := stack.repository.UpdateTurnState(ctx, first.LastTurnMessageID, "done", "", time.Now()); err != nil {
				t.Fatal(err)
			}
			advance()
			advance()
			run, err := stack.lists.RunByList(ctx, testOwner, projectID, listID)
			if err != nil || run.Status != assetlist.RunPaused || run.PauseReason != assetlist.PauseFailure {
				t.Fatalf("run = %+v, %v; want paused by the failure", run, err)
			}
			if stored := items(); stored[0].State != assetlist.StateFailed || stored[1].State != assetlist.StateTodo {
				t.Fatalf("items = %s, %s; want failed and still todo", stored[0].State, stored[1].State)
			}

			if _, err := stack.lists.ControlRun(ctx, testOwner, projectID, listID, assetlist.RunActionResume,
				run.UpdatedAt.Format(time.RFC3339Nano), ""); err != nil {
				t.Fatal(err)
			}
			advance()
			advance()
			stored := items()
			if stored[0].State != assetlist.StateFailed || stored[0].LastTurnMessageID != first.LastTurnMessageID {
				t.Fatalf("charged item = %+v; want it left failed without another turn", stored[0])
			}
			if stored[1].State != assetlist.StateWorking || len(stack.scheduler.calls) != 2 {
				t.Fatalf("second item = %s with %d turns in all; want it started once", stored[1].State, len(stack.scheduler.calls))
			}
		})
	}
}

// presenceFunc is a presence port that acts while the runner asks it.
type presenceFunc func() (bool, error)

func (active presenceFunc) Active(context.Context, string, string, time.Time) (bool, error) {
	return active()
}

// #1343: the Agent's report turns a presence or step-cap pause into the failure
// pause after the runner read the old reason and before it writes its resume.
// That resume must not win, or the list pays for the next item.
func TestAnAutomaticResumeDoesNotOverrideAFailurePauseWrittenMeanwhile(t *testing.T) {
	for _, reason := range []string{assetlist.PausePresence, assetlist.PauseStepCap} {
		t.Run(reason, func(t *testing.T) {
			fixture := newFixture(t, 1, 3)
			fixture.seedRun(assetlist.RunPaused, newItem("aitem_1", "角色"))
			run := fixture.runs.run(testOwner, testList)
			run.PauseReason = reason
			fixture.buildRunner(func(config *assetlistrunner.Config) {
				config.Presence = presenceFunc(func() (bool, error) {
					run.PauseReason, run.UpdatedAt = assetlist.PauseFailure, fixture.now.Add(time.Millisecond)
					return true, nil
				})
			})
			fixture.advance(t)
			if run.Status != assetlist.RunPaused || run.PauseReason != assetlist.PauseFailure || fixture.runs.claims != 0 {
				t.Fatalf("run = %s/%s with %d claims; want the failure pause kept", run.Status, run.PauseReason, fixture.runs.claims)
			}
		})
	}
}
