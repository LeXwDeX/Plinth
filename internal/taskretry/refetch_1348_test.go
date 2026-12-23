package taskretry

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func failedRefetch(id, source string, retry generation.RetryVerdict) generation.Task {
	task := failed(id, "owner-a")
	task.RetryOutlook = &generation.RetryOutlook{SourceTaskID: generation.TaskID(source), Retry: retry}
	return task
}

// The kernel's judgment of a failed refetch decides; a refused one freezes,
// asks and submits nothing.
func TestRetryOfARefetchObeysTheOutlook1348(t *testing.T) {
	for _, retry := range []generation.RetryVerdict{generation.RetryPlanStep, generation.RetryDelivered, ""} {
		kernel, grants := newKernel(failedRefetch("r1", "t1", retry)), newGrants(true)
		if result, err := service(t, kernel, grants, nil).Retry(context.Background(), human("owner-a"), "r1"); !errors.Is(err, ErrNotRetryable) {
			t.Fatalf("%q: result = %+v err=%v", retry, result, err)
		}
		if len(kernel.prepares) != 0 || grants.prepares != 0 || len(kernel.submits) != 0 {
			t.Fatalf("%q: a refused retry did work", retry)
		}
	}
}

// The refetches of one failure and the failure itself share one retry, whose
// input is the one the source was approved with.
func TestRetryOfARefetchRunsTheSourcesRetry1348(t *testing.T) {
	kernel := newKernel(failed("t1", "owner-a"), failedRefetch("r1", "t1", generation.RetryAllowed),
		failedRefetch("r2", "t1", generation.RetryAllowed))
	kernel.prepared["source-input"] = generation.PreparedInput{ID: "source-input", OwnerID: "owner-a", SceneID: "scene-1", ManifestID: "manifest-1", ManifestHash: "hash-1"}
	svc := service(t, kernel, newGrants(true), map[string]string{"t1": "source-input"})
	first, err := svc.Retry(context.Background(), human("owner-a"), "r1")
	if err != nil || first.TaskID == "" || first.Replayed || kernel.submits[0].IdempotencyKey != IdempotencyKey("t1") ||
		kernel.prepares[0].SceneID != "scene-1" {
		t.Fatalf("first = %+v err=%v submits=%+v prepares=%+v", first, err, kernel.submits, kernel.prepares)
	}
	for _, id := range []string{"r1", "r2", "t1"} {
		if again, err := svc.Retry(context.Background(), human("owner-a"), id); err != nil || again.TaskID != first.TaskID || !again.Replayed {
			t.Fatalf("%s = %+v err=%v", id, again, err)
		}
	}
	if len(kernel.submits) != 1 {
		t.Fatalf("submits = %d", len(kernel.submits))
	}
}

// A refetch retried by an earlier release holds its own key: that request goes
// on (or its task is the answer) instead of a second paid one.
func TestRetryOfARefetchKeepsAnEarlierReleasesRequest1348(t *testing.T) {
	kernel, grants := newKernel(failed("r1", "owner-a")), newGrants(false)
	svc := service(t, kernel, grants, nil)
	earlier, err := svc.Retry(context.Background(), human("owner-a"), "r1")
	if err != nil || earlier.Waiting == nil {
		t.Fatalf("earlier = %+v err=%v", earlier, err)
	}
	kernel.tasks["r1"] = failedRefetch("r1", "t1", generation.RetryAllowed)
	again, err := svc.Retry(context.Background(), human("owner-a"), "r1")
	if err != nil || again.Waiting == nil || *again.Waiting != *earlier.Waiting || grants.prepares != 1 {
		t.Fatalf("again = %+v err=%v prepares=%d", again, err, grants.prepares)
	}
}

// The source and its other refetches share the request an earlier release made
// under one refetch's key; one the person declined there blocks only itself.
func TestRetryOfTheSourceKeepsAnEarlierReleasesRequest1348(t *testing.T) {
	for _, declined := range []bool{false, true} {
		kernel, grants := newKernel(failed("r1", "owner-a"), failed("t1", "owner-a")), newGrants(false)
		kernel.refetches = map[generation.TaskID]generation.TaskID{"r1": "t1", "r2": "t1", "other": "t2"}
		svc := service(t, kernel, grants, nil)
		earlier, err := svc.Retry(context.Background(), human("owner-a"), "r1")
		if err != nil || earlier.Waiting == nil {
			t.Fatalf("earlier = %+v err=%v", earlier, err)
		}
		kernel.tasks["r2"] = failedRefetch("r2", "t1", generation.RetryAllowed)
		if declined {
			key := IdempotencyKey("r1")
			grant := grants.byKey[key]
			grant.Status = executiongrant.Denied
			grants.byKey[key] = grant
		}
		for _, id := range []string{"t1", "r2"} {
			again, err := svc.Retry(context.Background(), human("owner-a"), id)
			if err != nil || again.Waiting == nil || (*again.Waiting == *earlier.Waiting) == declined {
				t.Fatalf("declined=%v %s = %+v err=%v", declined, id, again, err)
			}
		}
	}
}
