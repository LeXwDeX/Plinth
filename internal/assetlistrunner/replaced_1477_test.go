package assetlistrunner_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// replacedStack is one running two-item list over the real stores, and a draft
// ready to replace it.
func replacedStack(t *testing.T) (stack *restartStack, projectID, listID, draftID string) {
	t.Helper()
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
	stack = newRestartStack(t, filepath.Join(t.TempDir(), "replaced.db"), application, schema)
	t.Cleanup(func() { _ = stack.repository.Close() })
	projectID, listID = seedRestartRun(t, stack, application)
	old, err := stack.lists.Get(ctx, testOwner, projectID, listID)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := stack.lists.Propose(ctx, assetlist.ProposeInput{
		Owner: testOwner, ProjectID: projectID, SessionID: old.SourceSessionID,
		RequestKey: "replacement", Title: "Replacement",
		Items: []assetlist.ItemInput{{
			Kind: "prop", Name: "Crate", Description: "a crate", RouteID: "text-to-3d",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return stack, projectID, listID, draft.ID
}

func replaceList(t *testing.T, stack *restartStack, projectID, draftID string) {
	t.Helper()
	if _, err := stack.lists.Decide(context.Background(), assetlist.DecideInput{
		Owner: testOwner, ProjectID: projectID, ListID: draftID, Decision: assetlist.DecisionReplace,
	}); err != nil {
		t.Fatal(err)
	}
}

// #1477: replacing a list ends its run, whatever is left to do in it, and the
// new list starts by itself.
func TestReplacingAListEndsItsRunAndStartsTheNewOne1477(t *testing.T) {
	for _, scenario := range []struct {
		name string
		// prepare moves the old list's first item before the replacement.
		prepare func(t *testing.T, stack *restartStack, projectID, listID string)
		want    string
	}{
		{"todo", func(*testing.T, *restartStack, string, string) {}, assetlist.StateTodo},
		{"review", func(t *testing.T, stack *restartStack, _, listID string) { reviewFirstItem(t, stack, listID) }, assetlist.StateReview},
		{"returned", func(t *testing.T, stack *restartStack, projectID, listID string) {
			itemID := reviewFirstItem(t, stack, listID)
			returnItem(t, stack, projectID, listID, itemID)
		}, assetlist.StateReturned},
		{"paused", func(t *testing.T, stack *restartStack, _, listID string) {
			if _, err := stack.repository.AssetListRunRepository().UpdateRunStatus(context.Background(), testOwner, listID,
				assetlist.RunRunning, assetlist.RunPaused, assetlist.PausePresence, time.Now()); err != nil {
				t.Fatal(err)
			}
		}, assetlist.StateTodo},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := context.Background()
			stack, projectID, listID, draftID := replacedStack(t)
			scenario.prepare(t, stack, projectID, listID)
			replaceList(t, stack, projectID, draftID)

			for id, want := range map[string]string{listID: assetlist.RunStopped, draftID: assetlist.RunRunning} {
				if run, err := stack.lists.RunByList(ctx, testOwner, projectID, id); err != nil || run.Status != want {
					t.Fatalf("run of %s = %+v, %v; want %s", id, run, err, want)
				}
			}
			for range 2 {
				if err := stack.runner.Advance(ctx); err != nil {
					t.Fatal(err)
				}
			}
			old, err := stack.lists.Get(ctx, testOwner, projectID, listID)
			if err != nil || old.Items[0].State != scenario.want || old.Items[1].State != assetlist.StateTodo {
				t.Fatalf("old items = %+v, %v; want them left alone", old.Items, err)
			}
			current, err := stack.lists.Get(ctx, testOwner, projectID, draftID)
			if err != nil || current.Items[0].State != assetlist.StateWorking || len(stack.scheduler.calls) != 1 {
				t.Fatalf("new item = %+v, schedules = %d, %v; want the new list's one turn",
					current.Items, len(stack.scheduler.calls), err)
			}
		})
	}
}

// #1477: returning an item of a replaced list whose run had completed does not
// set the old list to work again.
func TestReturningAnItemOfAReplacedListDoesNotReopenItsRun1477(t *testing.T) {
	ctx := context.Background()
	stack, projectID, listID, draftID := replacedStack(t)
	itemID := reviewFirstItem(t, stack, listID)
	if _, err := stack.repository.AssetListRunRepository().UpdateRunStatus(ctx, testOwner, listID,
		assetlist.RunRunning, assetlist.RunCompleted, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	replaceList(t, stack, projectID, draftID)
	returnItem(t, stack, projectID, listID, itemID)
	if run, err := stack.lists.RunByList(ctx, testOwner, projectID, listID); err != nil || run.Status != assetlist.RunCompleted {
		t.Fatalf("old run = %+v, %v; want still completed", run, err)
	}
}

// #1477: a run an earlier version left running after its list was replaced ends
// at the next tick, present or not, and nothing is claimed.
func TestAReplacedListsLeftoverRunEndsAtTheNextTick1477(t *testing.T) {
	fixture := newFixture(t, 1, 3)
	fixture.seedRun(assetlist.RunRunning, newItem("item_1", "Hero"))
	fixture.lists.status = assetlist.StatusSuperseded
	fixture.presence.states[testOwner+"|"+testProject] = false
	fixture.advance(t)
	if run := fixture.runs.runs[0]; run.Status != assetlist.RunStopped || fixture.runs.claims != 0 {
		t.Fatalf("run = %+v, claims = %d; want stopped without a claim", run, fixture.runs.claims)
	}
}

func reviewFirstItem(t *testing.T, stack *restartStack, listID string) string {
	t.Helper()
	ctx := context.Background()
	runs := stack.repository.AssetListRunRepository()
	item, found, err := runs.ClaimItem(ctx, testOwner, listID, time.Now())
	if err != nil || !found {
		t.Fatalf("claim = %v, %v", found, err)
	}
	if _, err := runs.FinishItem(ctx, assetlist.FinishItemInput{
		OwnerID: testOwner, ListID: listID, ItemID: item.ID, State: assetlist.StateReview, At: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	return item.ID
}

func returnItem(t *testing.T, stack *restartStack, projectID, listID, itemID string) {
	t.Helper()
	ctx := context.Background()
	list, err := stack.lists.Get(ctx, testOwner, projectID, listID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stack.repository.AssetListRepository().DecideItems(ctx, assetlist.DecisionBatch{
		OwnerID: testOwner, ProjectID: projectID, ListID: listID, ReviewerID: testOwner,
		ExpectedVersion: list.Version, At: time.Now(),
		Items: []assetlist.ItemDecision{{
			ReviewID: "review_1", ItemID: itemID, Verdict: assetlist.ReviewVerdictReturned, Reason: "wrong colour",
		}},
	}); err != nil {
		t.Fatal(err)
	}
}
