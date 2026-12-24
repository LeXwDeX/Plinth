package chat_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// TransitionRun records the pause of a report whose failure may have been
// charged (#1343).
func (runs *submitRuns) TransitionRun(_ context.Context, _, _, from, to, pauseReason string, expectedUpdatedAt, at time.Time) (assetlist.Run, error) {
	if runs.pauseErr != nil {
		return assetlist.Run{}, runs.pauseErr
	}
	if runs.run.Status != from || !runs.run.UpdatedAt.Equal(expectedUpdatedAt) {
		return assetlist.Run{}, assetlist.ErrConflict
	}
	if runs.finish.ItemID != "" {
		return assetlist.Run{}, errors.New("the run is paused only after the item released its slot")
	}
	runs.run.Status, runs.run.PauseReason, runs.run.UpdatedAt = to, pauseReason, at
	return runs.run, nil
}

// #1343: the Agent's own failed report follows the runner's rule: when a
// paid Task of the item has an unknown outcome or reports a charge and nothing
// answered it since, the list pauses, before the item leaves working, until the
// person continues it. Any other failure keeps the run as it is.
func TestSubmitAssetListItemFailedPausesTheRunAfterAPossibleCharge(t *testing.T) {
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	task := func(minute int, metered bool, state generation.TaskState, failure *generation.Failure) generation.Task {
		created := at.Add(time.Duration(minute) * time.Minute)
		return generation.Task{ID: generation.TaskID("task-" + created.Format("1504")), State: state, CreatedAt: created,
			Offering: generation.Offering{ID: "tripo/text-to-3d", CreditsMetered: metered}, Failure: failure}
	}
	charged := &generation.Failure{Class: generation.FailureUpstreamUnavailable, Charged: true}
	unstored := &generation.Failure{Class: generation.FailureIntegrity}
	refused := &generation.Failure{Class: generation.FailureInsufficientBalance}
	otherFree := task(2, false, generation.TaskSucceeded, nil)
	otherFree.Offering.ID = "local/convert"
	// A check of a metered provider at a declared price of zero.
	check := func(minute int, state generation.TaskState, failure *generation.Failure) generation.Task {
		result := task(minute, true, state, failure)
		result.Offering.ID = "tripo/processing/rig-check"
		result.NativeQuote = &schema.NativeQuote{TotalAmount: "0"} // the list carries no price declaration
		return result
	}
	completed := task(1, true, generation.TaskSucceeded, nil)
	completed.DeliveryCompleted = true
	for name, test := range map[string]struct {
		tasks  []generation.Task
		status string
		reason string
		paused bool
	}{
		"charged":            {tasks: []generation.Task{task(1, true, generation.TaskFailed, charged)}, paused: true},
		"ambiguous":          {tasks: []generation.Task{task(1, true, generation.TaskFailed, &generation.Failure{Class: generation.FailureTimedOut, Ambiguous: true})}, paused: true},
		"timeout, not said":  {tasks: []generation.Task{task(1, true, generation.TaskFailed, &generation.Failure{Class: generation.FailureTimedOut, ChargeUnconfirmed: true})}, paused: true},
		"unknown submission": {tasks: []generation.Task{task(1, false, generation.TaskFailed, &generation.Failure{Class: generation.FailureSubmissionUnknown})}, paused: true},
		// The upstream finished a paid job and the platform lost its result.
		"paid, not stored": {tasks: []generation.Task{task(1, true, generation.TaskFailed, unstored)}, paused: true},
		"free, not stored": {tasks: []generation.Task{task(1, false, generation.TaskFailed, unstored)}},
		// The free refetch of that result answers it; a failed one, one of two
		// lost results, or another free step does not.
		"paid, refetched":      {tasks: []generation.Task{task(2, false, generation.TaskSucceeded, nil), task(1, true, generation.TaskFailed, unstored)}},
		"paid, refetch failed": {tasks: []generation.Task{task(2, false, generation.TaskFailed, unstored), task(1, true, generation.TaskFailed, unstored)}, paused: true},
		"one of two refetched": {tasks: []generation.Task{task(3, false, generation.TaskSucceeded, nil), task(2, true, generation.TaskFailed, unstored), task(1, true, generation.TaskFailed, unstored)}, paused: true},
		"both refetched":       {tasks: []generation.Task{task(4, false, generation.TaskSucceeded, nil), task(3, true, generation.TaskFailed, unstored), task(2, false, generation.TaskSucceeded, nil), task(1, true, generation.TaskFailed, unstored)}},
		// Its source reads as succeeded once the refetched files completed it.
		"refetch of an earlier one": {tasks: []generation.Task{task(3, true, generation.TaskFailed, unstored), task(2, false, generation.TaskSucceeded, nil), task(1, true, generation.TaskSucceeded, nil)}, paused: true},
		"other free step after":     {tasks: []generation.Task{otherFree, task(1, true, generation.TaskFailed, unstored)}, paused: true},
		"charged, free after it":    {tasks: []generation.Task{task(2, false, generation.TaskSucceeded, nil), task(1, true, generation.TaskFailed, charged)}, paused: true},
		// The refetch gave the first of two lost results back, not the second.
		"refetch of the other one": {tasks: []generation.Task{task(3, false, generation.TaskSucceeded, nil), task(2, true, generation.TaskFailed, unstored), completed}, paused: true},
		"zero-price check after":   {tasks: []generation.Task{check(2, generation.TaskSucceeded, nil), task(1, true, generation.TaskFailed, charged)}, paused: true},
		// #1347: a later unmetered picture answers one that was not metered either,
		// and hides no charge of a paid step before it.
		"unmetered, made again": {tasks: []generation.Task{task(2, false, generation.TaskSucceeded, nil), task(1, false, generation.TaskFailed, &generation.Failure{Class: generation.FailureSubmissionUnknown})}},
		"charged, unmetered made again": {tasks: []generation.Task{task(3, false, generation.TaskSucceeded, nil),
			task(2, false, generation.TaskFailed, &generation.Failure{Class: generation.FailureSubmissionUnknown}), task(1, true, generation.TaskFailed, charged)}, paused: true},
		"zero price, not stored": {tasks: []generation.Task{check(1, generation.TaskFailed, unstored)}},
		// A free step after it does not answer the charge; a paid one does.
		"free step after":    {tasks: []generation.Task{task(2, false, generation.TaskFailed, &generation.Failure{Class: generation.FailureInvalidInput}), task(1, true, generation.TaskFailed, charged)}, paused: true},
		"paid success after": {tasks: []generation.Task{task(2, true, generation.TaskSucceeded, nil), task(1, true, generation.TaskFailed, charged)}},
		// #1360: neither does a paid step that failed uncharged, whatever ran since.
		"paid refusal after": {tasks: []generation.Task{task(2, true, generation.TaskFailed, refused), task(1, true, generation.TaskFailed, charged)}, paused: true},
		"paid refusal, free success after": {tasks: []generation.Task{task(3, false, generation.TaskSucceeded, nil), task(2, true, generation.TaskFailed, refused),
			task(1, true, generation.TaskFailed, charged)}, paused: true},
		"paid refusal, paid success after": {tasks: []generation.Task{task(3, true, generation.TaskSucceeded, nil),
			task(2, true, generation.TaskFailed, refused), task(1, true, generation.TaskFailed, charged)}},
		"refetched, paid refusal after": {tasks: []generation.Task{task(3, true, generation.TaskFailed, refused),
			task(2, false, generation.TaskSucceeded, nil), task(1, true, generation.TaskFailed, unstored)}},
		"not charged": {tasks: []generation.Task{task(1, true, generation.TaskFailed, &generation.Failure{Class: generation.FailureUpstreamUnavailable})}},
		"refused":     {tasks: []generation.Task{task(1, true, generation.TaskFailed, refused)}},
		"no task":     {},
		// These pauses end by themselves, so the failure takes them over.
		"while presence is paused": {tasks: []generation.Task{task(1, true, generation.TaskFailed, charged)},
			status: assetlist.RunPaused, reason: assetlist.PausePresence, paused: true},
		"while the person paused": {tasks: []generation.Task{task(1, true, generation.TaskFailed, charged)},
			status: assetlist.RunPaused, reason: assetlist.PauseUser, paused: true},
		"while the step cap is paused": {tasks: []generation.Task{task(1, true, generation.TaskFailed, charged)},
			status: assetlist.RunPaused, reason: assetlist.PauseStepCap, paused: true},
	} {
		t.Run(name, func(t *testing.T) {
			runs := workingSubmitRuns()
			if test.status != "" {
				runs.run.Status, runs.run.PauseReason = test.status, test.reason
			}
			service := newAssetListSubmitService(t, runs,
				func(context.Context, string, string, generation.TaskID) ([]generation.Task, error) {
					return test.tasks, nil
				})
			result, err := service.SubmitAssetListItem(context.Background(), itemSubmitCommand(`{"status":"failed","reason":"gave up"}`))
			if err != nil || result.Error != "" || runs.finish.State != assetlist.StateFailed {
				t.Fatalf("result = %+v finish = %+v err = %v", result, runs.finish, err)
			}
			paused := runs.run.Status == assetlist.RunPaused && runs.run.PauseReason == assetlist.PauseFailure
			if paused != test.paused {
				t.Fatalf("run = %s/%s; want paused by the failure: %v", runs.run.Status, runs.run.PauseReason, test.paused)
			}
		})
	}

	// A pause that cannot be stored refuses the report: the item stays working
	// and the runner judges the turn instead of paying for the next item.
	runs := workingSubmitRuns()
	runs.pauseErr = errors.New("disk full")
	service := newAssetListSubmitService(t, runs, func(context.Context, string, string, generation.TaskID) ([]generation.Task, error) {
		return []generation.Task{task(1, true, generation.TaskFailed, charged)}, nil
	})
	result, err := service.SubmitAssetListItem(context.Background(), itemSubmitCommand(`{"status":"failed","reason":"gave up"}`))
	if err != nil || result.Error == "" || runs.finish.ItemID != "" {
		t.Fatalf("unstored pause: result = %+v finish = %+v err = %v", result, runs.finish, err)
	}
}
