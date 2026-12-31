package generation_test

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// Upstream result expiry (#836). Tripo keeps a finished task's files for 7 days
// and reports files_expire_at on the task object and, once it has passed,
// files_expired (task lifecycle page, read 2026-12-04). The Adapter hands the
// deadline to the kernel on each claim (ExpiresAt) and the lost result as
// Observation.ResultExpired; these tests drive the kernel with a port that says
// so, over the Meshy Offering the refetch tests use (its Plinth window is 72h).

// retentionPort overlays the retention facts an Adapter would report on the
// completed observations of the mock provider.
type retentionPort struct {
	generation.ProviderPort
	mu sync.Mutex
	// expiresAt, when set, is put on every claim of a completed observation.
	expiresAt *time.Time
	// expired makes every completed observation answer "the files are gone":
	// no claims, ResultExpired set.
	expired bool
	// failDownloads makes every download fail with a plain transport error, and
	// expireOnFailedDownload makes the upstream report the files expired from
	// the first failed download on (the claim refresh that follows sees it).
	failDownloads          bool
	expireOnFailedDownload bool
	observes               int
}

func (p *retentionPort) set(apply func(*retentionPort)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	apply(p)
}

func (p *retentionPort) overlay(obs generation.Observation) generation.Observation {
	p.mu.Lock()
	defer p.mu.Unlock()
	if obs.Phase != generation.UpstreamCompleted {
		return obs
	}
	if p.expired {
		obs.Artifacts, obs.ResultExpired = nil, true
		return obs
	}
	if p.expiresAt != nil {
		claims := append([]generation.ArtifactClaim(nil), obs.Artifacts...)
		for index := range claims {
			deadline := *p.expiresAt
			claims[index].ExpiresAt = &deadline
		}
		obs.Artifacts = claims
	}
	return obs
}

func (p *retentionPort) Start(ctx context.Context, request generation.StartRequest) (generation.Observation, error) {
	obs, err := p.ProviderPort.Start(ctx, request)
	return p.overlay(obs), err
}

func (p *retentionPort) Observe(ctx context.Context, request generation.ObserveRequest) (generation.Observation, error) {
	p.mu.Lock()
	p.observes++
	p.mu.Unlock()
	obs, err := p.ProviderPort.Observe(ctx, request)
	return p.overlay(obs), err
}

func (p *retentionPort) OpenAsset(ctx context.Context, request generation.OpenAssetRequest) (io.ReadCloser, generation.AssetMetadata, error) {
	p.mu.Lock()
	fail := p.failDownloads
	if fail && p.expireOnFailedDownload {
		p.expired = true
	}
	p.mu.Unlock()
	if fail {
		return nil, generation.AssetMetadata{}, errors.New("connection reset by peer")
	}
	return p.ProviderPort.OpenAsset(ctx, request)
}

func (p *retentionPort) observeCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.observes
}

func newRetentionHarness(t *testing.T) (*harness, *switchableStore, *retentionPort) {
	t.Helper()
	port := &retentionPort{ProviderPort: mock.New()}
	var store *switchableStore
	h := newConfiguredHarness(t, port, nil, func(deps *generation.Dependencies) {
		store = &switchableStore{AssetStore: deps.Assets}
		deps.Assets = store
	})
	return h, store, port
}

func submitMeshyText(t *testing.T, h *harness, prompt string) generation.Task {
	t.Helper()
	accepted, err := h.submitApproved(t, context.Background(), generation.SubmitCommand{
		OwnerID: "owner-a", Capability: generation.TextTo3D,
		OfferingID: "meshy/meshy-7.5/text-to-3d", Input: []byte(`{"prompt":"` + prompt + `"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	return h.runUntilTerminal(t, "owner-a", accepted.TaskID)
}

// Not past the deadline: nothing changes for a task whose upstream reported no
// deadline, and one that reported a deadline inside the Plinth window stays
// refetchable until then. Past it the refetch is closed.
func TestUpstreamResultExpiryRefetchWindowFollowsTheUpstreamDeadline(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("no upstream deadline keeps the declared window", func(t *testing.T) {
		h, store, _ := newRetentionHarness(t)
		store.setFailing(true)
		source := submitMeshyText(t, h, "stool")
		store.setFailing(false)
		view, err := h.module.RefetchEligibility(ctx, "owner-a", source.ID)
		if err != nil || !view.Eligible || view.AvailableUntil == nil {
			t.Fatalf("eligibility = %#v, %v", view, err)
		}
		// The window counts from when the job finished, a few clock steps ago.
		if left := view.AvailableUntil.Sub(h.clock.Now()); left > 72*time.Hour || left < 71*time.Hour {
			t.Fatalf("available until %s, %s from now: want the declared 72h window", view.AvailableUntil, left)
		}
		h.clock.Advance(73 * time.Hour)
		if view, _ := h.module.RefetchEligibility(ctx, "owner-a", source.ID); view.Eligible || view.Reason != generation.RefetchExpired {
			t.Fatalf("after the declared window = %#v", view)
		}
	})
	t.Run("a later upstream deadline extends the window", func(t *testing.T) {
		h, store, port := newRetentionHarness(t)
		deadline := h.clock.Now().Add(8 * 24 * time.Hour)
		port.set(func(p *retentionPort) { p.expiresAt = &deadline })
		store.setFailing(true)
		source := submitMeshyText(t, h, "stool")
		store.setFailing(false)
		h.clock.Advance(73 * time.Hour) // past the declared 72h, before the upstream deadline
		view, err := h.module.RefetchEligibility(ctx, "owner-a", source.ID)
		if err != nil || !view.Eligible || view.AvailableUntil == nil || !view.AvailableUntil.Equal(deadline) {
			t.Fatalf("eligibility = %#v, %v: the upstream deadline %s decides", view, err, deadline)
		}
		h.clock.Advance(6 * 24 * time.Hour)
		if view, _ := h.module.RefetchEligibility(ctx, "owner-a", source.ID); view.Eligible || view.Reason != generation.RefetchExpired {
			t.Fatalf("after the upstream deadline = %#v", view)
		}
	})
	t.Run("an earlier upstream deadline shortens it", func(t *testing.T) {
		h, store, port := newRetentionHarness(t)
		deadline := h.clock.Now().Add(24 * time.Hour)
		port.set(func(p *retentionPort) { p.expiresAt = &deadline })
		store.setFailing(true)
		source := submitMeshyText(t, h, "stool")
		store.setFailing(false)
		h.clock.Advance(25 * time.Hour) // inside the declared 72h, past the upstream deadline
		view, err := h.module.RefetchEligibility(ctx, "owner-a", source.ID)
		if err != nil || view.Eligible || view.Reason != generation.RefetchExpired || view.AvailableUntil == nil || !view.AvailableUntil.Equal(deadline) {
			t.Fatalf("eligibility = %#v, %v", view, err)
		}
		if _, err := h.module.RefetchUpstreamResult(ctx, "owner-a", source.ID, generation.RefetchByOwner); !generation.IsCode(err, generation.ErrConflict) {
			t.Fatalf("refetch past the upstream deadline = %v", err)
		}
	})
}

// The upstream says the files are gone while the Plinth window is still open:
// the refetch ends with the Schema's expired text, and the source is closed
// with the reason "expired" instead of offering another read that cannot work.
func TestUpstreamResultExpiryRefetchStopsWhenTheUpstreamReportsTheFilesExpired(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, store, port := newRetentionHarness(t)
	store.setFailing(true)
	source := submitMeshyText(t, h, "stool")
	store.setFailing(false)
	if source.State != generation.TaskFailed {
		t.Fatalf("source = %s", source.State)
	}
	port.set(func(p *retentionPort) { p.expired = true })

	result, err := h.module.RefetchUpstreamResult(ctx, "owner-a", source.ID, generation.RefetchByOwner)
	if err != nil {
		t.Fatal(err)
	}
	failed := h.runUntilTerminal(t, "owner-a", result.TaskID)
	messages := failed.Offering.ExecutionMessages
	if failed.State != generation.TaskFailed || failed.Failure == nil || messages.ResultExpired == "" ||
		failed.Failure.SafeDetail != messages.ResultExpired || failed.Failure.SafeDetail == messages.RefetchResultUnavailable {
		t.Fatalf("refetch = %s %#v, want the Schema's result_expired text %q", failed.State, failed.Failure, messages.ResultExpired)
	}
	if failed.Failure.Retryable || failed.Failure.Ambiguous {
		t.Fatalf("an expired result is final: %#v", failed.Failure)
	}

	view, err := h.module.RefetchEligibility(ctx, "owner-a", source.ID)
	if err != nil || view.Eligible || view.Reason != generation.RefetchExpired || view.FailedRefetches != 1 {
		t.Fatalf("eligibility after the upstream said expired = %#v, %v", view, err)
	}
	observes := port.observeCount()
	if _, err := h.module.RefetchUpstreamResult(ctx, "owner-a", source.ID, generation.RefetchByAgent); !generation.IsCode(err, generation.ErrConflict) {
		t.Fatalf("another refetch = %v, want a conflict", err)
	}
	if port.observeCount() != observes {
		t.Fatal("a closed refetch must not read the upstream again")
	}
}

// The upstream reports the files expired before the deadline it gave: the
// source is closed as expired without a future available_until, and the
// deadline is shown again once it has passed.
func TestUpstreamResultExpiryEarlyExpiryShowsNoFutureDeadline(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, store, port := newRetentionHarness(t)
	deadline := h.clock.Now().Add(8 * 24 * time.Hour)
	port.set(func(p *retentionPort) { p.expiresAt = &deadline })
	store.setFailing(true)
	source := submitMeshyText(t, h, "stool")
	store.setFailing(false)
	if source.State != generation.TaskFailed {
		t.Fatalf("source = %s", source.State)
	}
	port.set(func(p *retentionPort) { p.expired = true })
	result, err := h.module.RefetchUpstreamResult(ctx, "owner-a", source.ID, generation.RefetchByOwner)
	if err != nil {
		t.Fatal(err)
	}
	h.runUntilTerminal(t, "owner-a", result.TaskID)

	view, err := h.module.RefetchEligibility(ctx, "owner-a", source.ID)
	if err != nil || view.Eligible || view.Reason != generation.RefetchExpired || view.AvailableUntil != nil {
		t.Fatalf("eligibility = %#v, %v: expired early, want no future available_until", view, err)
	}
	h.clock.Advance(9 * 24 * time.Hour)
	view, err = h.module.RefetchEligibility(ctx, "owner-a", source.ID)
	if err != nil || view.Eligible || view.Reason != generation.RefetchExpired || view.AvailableUntil == nil || !view.AvailableUntil.Equal(deadline) {
		t.Fatalf("eligibility past the deadline = %#v, %v: want the reported deadline %s", view, err, deadline)
	}
}

// A result that expires before the first download: the completed observation
// itself says the files are gone. The task ends with the expired text at once;
// the three materialization passes are not spent on files that cannot come.
func TestUpstreamResultExpiryCompletedObservationFailsWithoutRetries(t *testing.T) {
	t.Parallel()
	h, _, port := newRetentionHarness(t)
	port.set(func(p *retentionPort) { p.expired = true })
	task := submitMeshyText(t, h, "stool")
	messages := task.Offering.ExecutionMessages
	if task.State != generation.TaskFailed || task.Failure == nil || messages.ResultExpired == "" || task.Failure.SafeDetail != messages.ResultExpired {
		t.Fatalf("task = %s %#v", task.State, task.Failure)
	}
	if task.Failure.Class != generation.FailureIntegrity || task.Failure.Retryable || task.MaterializeFailures != 0 {
		t.Fatalf("failure = %#v, materialize failures %d: the charged result is lost for good", task.Failure, task.MaterializeFailures)
	}
}

// Downloads fail, then the claim refresh learns that the files expired: the
// retry loop stops there. The source is closed as expired for refetch too.
func TestUpstreamResultExpiryMaterializationRetryStopsAtTheRefresh(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, _, port := newRetentionHarness(t)
	port.set(func(p *retentionPort) { p.failDownloads, p.expireOnFailedDownload = true, true })
	accepted, err := h.submitApproved(t, ctx, generation.SubmitCommand{
		OwnerID: "owner-a", Capability: generation.TextTo3D,
		OfferingID: "meshy/meshy-7.5/text-to-3d", Input: []byte(`{"prompt":"stool"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The first pass fails on the download; the claim refresh that follows it
	// finds the files expired.
	task := h.runUntilTerminal(t, "owner-a", accepted.TaskID)
	messages := task.Offering.ExecutionMessages
	if task.State != generation.TaskFailed || task.Failure == nil || task.Failure.SafeDetail != messages.ResultExpired {
		t.Fatalf("task = %s %#v, want the expired text", task.State, task.Failure)
	}
	events, err := h.module.Events(ctx, "owner-a", task.ID, 0, 100)
	if err != nil || countEvents(events, "materialization.claim_refresh_expired") != 1 {
		t.Fatalf("events = %v, %v: the refresh should have found the files expired", eventTypes(events), err)
	}
	if task.MaterializeFailures >= 3 {
		t.Fatalf("materialize failures = %d: retries went on after the upstream said expired", task.MaterializeFailures)
	}
	view, err := h.module.RefetchEligibility(ctx, "owner-a", task.ID)
	if err != nil || view.Eligible || view.Reason != generation.RefetchExpired {
		t.Fatalf("eligibility = %#v, %v", view, err)
	}
}
