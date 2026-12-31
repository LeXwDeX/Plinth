package generation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

type recipe1421 skillrun.Recipe

func (r recipe1421) ResolveRecipe(context.Context, string, generation.OfferingID, string) (skillrun.Recipe, bool, error) {
	return skillrun.Recipe(r), true, nil
}

// viewWorld1421 is a three-view group with one view on the real kernel, whose
// first attempt was charged and then failed while its picture was stored.
type viewWorld1421 struct {
	*harness
	store   *switchableStore
	runtime *skillrun.Runtime
	views   *threeview.Service
	run     skillrun.Run
	failed  generation.TaskID
}

const viewSession1421 = "generation-test-session:owner-a"

var viewPerson1421 = executiongrant.Principal{OwnerID: "owner-a", ActorID: "owner-a", Source: executiongrant.HumanBrowser}

func newViewWorld1421(t *testing.T) *viewWorld1421 {
	t.Helper()
	ctx := context.Background()
	h, store, _ := newCompletionHarness(t)
	h.ensureSession(t, ctx, h.repository, h.clock, "owner-a", viewSession1421)
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, found := product.Get("meshy/nano-banana-3/image-to-image")
	if !found {
		t.Fatal("no Meshy image-to-image Offering")
	}
	runs, err := skillrun.NewService(h.repository, recipe1421{ID: "three-view", Revision: "r1", Steps: []skillrun.StepSpec{{
		Key: "front", Label: "Front", Capability: offering.Capability, OfferingID: offering.ID, OfferingRevision: offering.Revision,
		PromptTemplate: "front view", PromptParameter: "prompt", SourceParameter: "reference_assets", OutputRole: "image"}}})
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := skillrun.NewRuntime(runs, h.module, &executiongrant.Service{Grants: h.repository, Prepared: h.repository})
	if err != nil {
		t.Fatal(err)
	}
	views, err := threeview.New(threeview.Config{Runtime: runtime, Sessions: h.repository,
		Schema: catalog.ChatThreeViewSchema{RecipeID: "three-view", ModelSourceStepKey: "front", MaximumListed: 1}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runs.Create(ctx, skillrun.CreateCommand{OwnerID: "owner-a", SessionID: viewSession1421, RecipeID: "three-view",
		ExpectedRevision: "r1", SelectedOfferingID: offering.ID, SourceAssetID: generation.AssetID(h.uploadPicture(t)), IdempotencyKey: "views-1421"})
	if err != nil {
		t.Fatal(err)
	}
	world := &viewWorld1421{harness: h, store: store, runtime: runtime, views: views, run: run}
	store.setFailing(true)
	if err := world.act(threeview.Start, 0); err != nil {
		t.Fatal(err)
	}
	world.approve(t)
	if err := world.act(threeview.Start, 0); err != nil {
		t.Fatal(err)
	}
	world.failed = generation.TaskID(world.slot(t).TaskID)
	task := runToTerminal(t, h, "owner-a", world.failed, 60)
	store.setFailing(false)
	if slot := world.slot(t); task.State != generation.TaskFailed || slot.Status != threeview.Failed || !slot.Retryable {
		t.Fatalf("failed view = %+v, task %s %+v", slot, task.State, task.Failure)
	}
	return world
}

func (w *viewWorld1421) act(action threeview.Action, attempt int) error {
	_, err := w.views.Advance(context.Background(), viewPerson1421, viewSession1421, w.run.ID, "front", action, attempt)
	return err
}

func (w *viewWorld1421) slot(t *testing.T) threeview.Slot {
	t.Helper()
	groups, err := w.views.List(context.Background(), "owner-a", viewSession1421)
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups = %+v, %v", groups, err)
	}
	return groups[0].Slots[0]
}

func (w *viewWorld1421) approve(t *testing.T) {
	t.Helper()
	slot := w.slot(t)
	if _, err := w.runtime.Grants.Decide(context.Background(), viewPerson1421, slot.RequestID, executiongrant.Approve); err != nil {
		t.Fatalf("approve %+v: %v", slot, err)
	}
}

// end finishes a running refetch the way it is named.
func (w *viewWorld1421) end(t *testing.T, refetch generation.TaskID, how string) {
	t.Helper()
	if how == "canceled" {
		if _, err := w.module.Cancel(context.Background(), "owner-a", refetch); err != nil {
			t.Fatal(err)
		}
		return
	}
	w.store.setFailing(how == "failed")
	runToTerminal(t, w.harness, "owner-a", refetch, 60)
	w.store.setFailing(false)
	if how == "deleted" {
		tombstoneTask(t, w.harness, refetch)
	}
}

// replace puts a picture in place of the view, as the card does with the fetched one.
func (w *viewWorld1421) replace(t *testing.T) {
	t.Helper()
	group, err := w.views.Replace(context.Background(), viewPerson1421, viewSession1421, w.run.ID, "front", w.uploadPicture(t))
	if err != nil || !group.Complete || !group.Slots[0].Replaced || group.Slots[0].Refetch != "" {
		t.Errorf("replaced = %+v, %v", group, err)
	}
}

// A failed view is not paid for again while its picture is fetched for free, nor
// once that delivered; any other end gives the retry back.
func TestViewRetryWaitsForTheRefetch1421(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"failed", "canceled", "deleted", "delivered"} {
		t.Run(end, func(t *testing.T) {
			w := newViewWorld1421(t)
			paid := meteredTasks(t, w.harness)
			running := startRefetch1356(t, w.harness, w.failed)
			if slot := w.slot(t); slot.Retryable || slot.Startable || slot.Refetch != threeview.RefetchRunning || slot.RefetchTaskID != string(running) {
				t.Errorf("while the refetch runs = %+v", slot)
			}
			if err := w.act(threeview.Retry, 0); !errors.Is(err, threeview.ErrConflict) || !errors.Is(err, skillrun.ErrRefetching) {
				t.Errorf("retry while the refetch runs = %v", err)
			}
			w.end(t, running, end)
			if end == "delivered" {
				if slot := w.slot(t); slot.Status != threeview.Failed || slot.Retryable || slot.Startable ||
					slot.Refetch != threeview.RefetchDelivered || slot.RefetchTaskID != string(running) || slot.RefetchedAssetID == "" {
					t.Errorf("after the delivery = %+v", slot)
				}
				if err := w.act(threeview.Retry, 0); !errors.Is(err, threeview.ErrConflict) || !errors.Is(err, skillrun.ErrRefetched) {
					t.Errorf("retry after the delivery = %v", err)
				}
				w.replace(t)
				if after := meteredTasks(t, w.harness); after != paid {
					t.Errorf("%d paid tasks, want %d", after, paid)
				}
				return
			}
			if slot := w.slot(t); !slot.Retryable {
				t.Fatalf("the retry did not come back: %+v", slot)
			}
			if err := w.act(threeview.Retry, 0); err != nil {
				t.Fatal(err)
			}
			w.approve(t)
			if err := w.act(threeview.Start, 1); err != nil {
				t.Fatal(err)
			}
			if after := meteredTasks(t, w.harness); after != paid+1 {
				t.Fatalf("%d paid tasks, want %d", after, paid+1)
			}
		})
	}
}

// A retry accepted before the refetch started is stopped before it is submitted.
func TestApprovedViewRetryWaitsForTheRefetch1421(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"failed", "deleted", "delivered"} {
		t.Run(end, func(t *testing.T) {
			w := newViewWorld1421(t)
			paid := meteredTasks(t, w.harness)
			if err := w.act(threeview.Retry, 0); err != nil {
				t.Fatal(err)
			}
			running := startRefetch1356(t, w.harness, w.failed)
			w.approve(t)
			submit := func() error {
				_, _, err := w.runtime.SubmitStep(context.Background(), "owner-a", w.run.ID, "front")
				return err
			}
			if err := submit(); !errors.Is(err, skillrun.ErrRefetching) {
				t.Errorf("submit while the refetch runs = %v", err)
			}
			if slot := w.slot(t); slot.Retryable || slot.Startable || slot.Refetch != threeview.RefetchRunning || slot.RefetchTaskID != string(running) {
				t.Errorf("while the refetch runs = %+v", slot)
			}
			w.end(t, running, end)
			if end == "delivered" {
				if err := submit(); !errors.Is(err, skillrun.ErrRefetched) {
					t.Errorf("submit after the delivery = %v", err)
				}
				w.replace(t)
				if after := meteredTasks(t, w.harness); after != paid {
					t.Errorf("%d paid tasks, want %d", after, paid)
				}
				return
			}
			if slot := w.slot(t); !slot.Startable {
				t.Fatalf("the start did not come back: %+v", slot)
			}
			if err := w.act(threeview.Start, 1); err != nil {
				t.Fatal(err)
			}
			if after := meteredTasks(t, w.harness); after != paid+1 {
				t.Fatalf("%d paid tasks, want %d", after, paid+1)
			}
		})
	}
}

// A retry whose approval was not used when the picture came for free leaves the
// view replaceable in one step, and is never submitted.
func TestUnusedViewApprovalIsGivenBackAfterTheDelivery1421(t *testing.T) {
	t.Parallel()
	for _, approved := range []bool{false, true} {
		w := newViewWorld1421(t)
		paid := meteredTasks(t, w.harness)
		if err := w.act(threeview.Retry, 0); err != nil {
			t.Fatal(err)
		}
		request := w.slot(t).RequestID
		if approved {
			w.approve(t)
		}
		w.end(t, startRefetch1356(t, w.harness, w.failed), "delivered")
		if slot := w.slot(t); slot.Status != threeview.Failed || slot.Refetch != threeview.RefetchDelivered || slot.RefetchedAssetID == "" {
			t.Errorf("approved %v: after the delivery = %+v", approved, slot)
		}
		w.replace(t)
		grant, err := w.repository.GetExecutionGrant(context.Background(), "owner-a", request)
		if err != nil || grant.Status != executiongrant.Denied {
			t.Errorf("approved %v: grant = %+v, %v", approved, grant, err)
		}
		if after := meteredTasks(t, w.harness); after != paid {
			t.Errorf("approved %v: %d paid tasks, want %d", approved, after, paid)
		}
	}
}

// failedRefetchRead1421 is a kernel whose refetch state cannot be read.
type failedRefetchRead1421 struct{ *generation.Module }

var errRefetchRead1421 = errors.New("database is locked")

func (failedRefetchRead1421) AttemptRefetch(context.Context, generation.OwnerID, generation.TaskID) (generation.RefetchEligibility, error) {
	return generation.RefetchEligibility{}, errRefetchRead1421
}

func TestNothingIsPaidWhenTheRefetchCannotBeRead1421(t *testing.T) {
	t.Parallel()
	w := newViewWorld1421(t)
	paid := meteredTasks(t, w.harness)
	w.runtime.Generation = failedRefetchRead1421{w.module}
	if err := w.act(threeview.Retry, 0); !errors.Is(err, errRefetchRead1421) {
		t.Errorf("retry = %v", err)
	}
	w.runtime.Generation = w.module
	if err := w.act(threeview.Retry, 0); err != nil {
		t.Fatal(err)
	}
	w.approve(t)
	w.runtime.Generation = failedRefetchRead1421{w.module}
	if _, _, err := w.runtime.SubmitStep(context.Background(), "owner-a", w.run.ID, "front"); !errors.Is(err, errRefetchRead1421) {
		t.Errorf("submit = %v", err)
	}
	if after := meteredTasks(t, w.harness); after != paid {
		t.Errorf("%d paid tasks, want %d", after, paid)
	}
}

// A later attempt is held by the refetch of an earlier one, also when that
// failed Task was deleted, and a retry left before its approval asks for none.
func TestEarlierAttemptsRefetchHoldsTheView1421(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newViewWorld1421(t)
	if _, err := w.runtime.RestartStep(ctx, "owner-a", w.run.ID, "front", 0); err != nil {
		t.Fatal(err)
	}
	running := startRefetch1356(t, w.harness, w.failed)
	tombstoneTask(t, w.harness, w.failed)
	if err := w.act(threeview.Start, 1); !errors.Is(err, skillrun.ErrRefetching) {
		t.Errorf("start while the refetch runs = %v", err)
	}
	if slot := w.slot(t); slot.Startable || slot.RequestID != "" || slot.Refetch != threeview.RefetchRunning {
		t.Errorf("while the refetch runs = %+v", slot)
	}
	w.end(t, running, "delivered")
	if err := w.act(threeview.Start, 1); !errors.Is(err, skillrun.ErrRefetched) {
		t.Errorf("start after the delivery = %v", err)
	}
	w.replace(t)
}
