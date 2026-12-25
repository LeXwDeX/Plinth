package chat_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func canceledTexts1444(t *testing.T) (catalog.ChatUserCanceledSchema, *catalog.TextLocalizer) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(product.Application())
	if err != nil {
		t.Fatal(err)
	}
	return product.Application().Chat.Agent.UserCanceledTexts(), texts
}

// #1444: the next turn after "stop and cancel" reads from the work ledger that
// the person stopped the step and what it cost, not that it was refused.
func TestWorkLedgerNamesThePersonsCancellation1444(t *testing.T) {
	texts, _ := canceledTexts1444(t)
	now := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	stopped, provider := workTask("task-1", now, "a hero", "a hero"), workTask("task-2", now.Add(time.Minute), "a hat", "a hat")
	for _, task := range []*generation.Task{&stopped, &provider} {
		task.State, task.Assets, task.Failure = generation.TaskCanceled, nil, &generation.Failure{Class: generation.FailureRejected}
	}
	stopped.Failure.Reason, stopped.Failure.UserCancellation = generation.FailureReasonCanceledByUserMayCharge, generation.UserCanceledCharged
	fixture := newLedgerFixture(t, func(config *chat.ServiceConfig) { config.UserCanceled = texts },
		[]generation.Task{stopped, provider}, nil)
	ledger, err := fixture.service.WorkLedger(context.Background(), "owner-a", fixture.session.ID)
	if err != nil || len(ledger.Steps) != 2 {
		t.Fatalf("ledger = %+v, %v", ledger, err)
	}
	byTask := map[string]chat.WorkStep{}
	for _, step := range ledger.Steps {
		byTask[step.TaskID] = step
	}
	if step := byTask["task-1"]; step.Cancellation != texts.Charged || step.FailureClass != "" {
		t.Errorf("the person's = %+v", step)
	}
	if step := byTask["task-2"]; step.Cancellation != "" || step.FailureClass != "rejected" {
		t.Errorf("the provider's = %+v", step)
	}
	summary := fixture.service.WorkLedgerSummary(context.Background(), "owner-a", fixture.session.ID, "")
	if strings.Count(summary, texts.Charged) != 1 {
		t.Errorf("summary = %s", summary)
	}
	read, err := fixture.service.ReadProductionStep(context.Background(), workStepArgument(t, fixture.session.ID, "task-1"))
	if err != nil || !strings.Contains(read.AgentContent, texts.Charged) || strings.Contains(read.AgentContent, "rejected") {
		t.Errorf("get_production_step = %s, %v", read.AgentContent, err)
	}
}

// A background Task the person canceled after the last reply is told to the
// next turn, in the session's language.
func TestBackgroundPromptNamesThePersonsCancellation1444(t *testing.T) {
	ctx := context.Background()
	service := newChatService(t, newMemoryChatRepository())
	executor := newWaitingExecutor()
	facts := newBackgroundFacts()
	texts, localizer := canceledTexts1444(t)
	facts.texts = localizer
	schema := backgroundSchema(t)
	o := backgroundOrchestrator(t, service, schema, executor, facts, nil)
	command, taskID := waitingTurn(t, service, o, "canceled")
	facts.mu.Lock()
	facts.queued[taskID] = true
	facts.mu.Unlock()
	if err := o.ContinueTurnInBackground(ctx, "owner-a", command.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := o.Process(ctx, command); err != nil {
		t.Fatal(err)
	}
	executor.set(taskID, generation.TaskCanceled)
	facts.mu.Lock()
	facts.finished[taskID] = time.Now()
	facts.failures[taskID] = &generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUser, UserCancellation: generation.UserCanceledUncharged}
	facts.mu.Unlock()
	agent := &backgroundContextAgent{}
	next := backgroundOrchestrator(t, service, schema, executor, facts, agent)
	second, err := service.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: command.SessionID, Content: "next"})
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: command.SessionID, AssistantMessageID: second.ID}); err != nil {
		t.Fatal(err)
	}
	if system := agent.lastSystem(); !strings.Contains(system, string(generation.TaskCanceled)+": "+texts.Uncharged) {
		t.Fatalf("the Agent was not told who canceled:\n%s", system)
	}
}

// An item reported failed after the person canceled its Task keeps that as its
// reason; a later failure is a failure.
func TestSubmitAssetListItemNamesThePersonsCancellation1444(t *testing.T) {
	at := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	stopped := generation.Task{ID: "task-stopped", State: generation.TaskCanceled, CreatedAt: at,
		Failure: &generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUser}}
	failed := generation.Task{ID: "task-failed", State: generation.TaskFailed, CreatedAt: at.Add(time.Minute),
		Failure: &generation.Failure{Class: generation.FailureRateLimited}}
	for name, tc := range map[string]struct {
		tasks  []generation.Task
		reason string
	}{
		"canceled last": {[]generation.Task{stopped}, "canceled_by_user"},
		"failed later":  {[]generation.Task{failed, stopped}, string(generation.CategoryUpstreamCapacity)},
	} {
		runs := workingSubmitRuns()
		service := newAssetListSubmitService(t, runs, func(context.Context, string, string, generation.TaskID) ([]generation.Task, error) {
			return tc.tasks, nil
		})
		if _, err := service.SubmitAssetListItem(context.Background(), itemSubmitCommand(`{"status":"failed","reason":"stopped"}`)); err != nil ||
			runs.finish.State != assetlist.StateFailed || runs.finish.StateReason != tc.reason {
			t.Errorf("%s = %+v, %v", name, runs.finish, err)
		}
	}
}

// The Agent's own failed report after the person canceled pauses the list as
// theirs, so the next item is not paid for; a stop they already continued after,
// and a pause that waits for them anyway, change nothing.
func TestSubmitAssetListItemPausesAfterThePersonCanceled1444(t *testing.T) {
	at := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	finished := at.Add(time.Minute)
	stopped := generation.Task{ID: "task-stopped", State: generation.TaskCanceled, CreatedAt: at, FinishedAt: &finished,
		Failure: &generation.Failure{Class: generation.FailureRejected, Reason: generation.FailureReasonCanceledByUser}}
	provider := stopped
	provider.Failure = &generation.Failure{Class: generation.FailureRejected}
	for name, tc := range map[string]struct {
		task           generation.Task
		status, reason string
		changed        time.Time
		answered       bool
		want           string
	}{
		"person":            {stopped, assetlist.RunRunning, "", at, false, assetlist.RunPaused + "/" + assetlist.PauseUser},
		"provider":          {provider, assetlist.RunRunning, "", at, false, assetlist.RunRunning + "/"},
		"approved since":    {stopped, assetlist.RunRunning, "", at, true, assetlist.RunRunning + "/"},
		"continued since":   {stopped, assetlist.RunRunning, "", finished.Add(time.Minute), false, assetlist.RunRunning + "/"},
		"presence pause":    {stopped, assetlist.RunPaused, assetlist.PausePresence, at, false, assetlist.RunPaused + "/" + assetlist.PauseUser},
		"already a failure": {stopped, assetlist.RunPaused, assetlist.PauseFailure, at, false, assetlist.RunPaused + "/" + assetlist.PauseFailure},
	} {
		runs := workingSubmitRuns()
		runs.run.Status, runs.run.PauseReason, runs.run.UpdatedAt = tc.status, tc.reason, tc.changed
		service := newAssetListSubmitService(t, runs, func(context.Context, string, string, generation.TaskID) ([]generation.Task, error) {
			return []generation.Task{tc.task}, nil
		}, func(policy *chat.AssetListPolicy) {
			policy.TurnCanceled = func(_ context.Context, owner, session, turn string) (bool, error) {
				if owner != "owner-a" || session != "session-item" || turn != "turn-a" {
					t.Errorf("asked for %s/%s/%s", owner, session, turn)
				}
				return !tc.answered, nil
			}
		})
		result, err := service.SubmitAssetListItem(context.Background(), itemSubmitCommand(`{"status":"failed","reason":"stopped"}`))
		if got := runs.run.Status + "/" + runs.run.PauseReason; err != nil || result.Error != "" || runs.finish.State != assetlist.StateFailed || got != tc.want {
			t.Errorf("%s = %s, %+v, %v", name, got, result, err)
		}
	}
}
