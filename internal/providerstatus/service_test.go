package providerstatus_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providerstatus"
)

var policy = catalog.ProviderStatusSchema{WindowSeconds: 600, MinimumSamples: 5, FailureRatePercent: 30, CacheSeconds: 5, ReadTimeoutSeconds: 5,
	UserFailureClasses: []generation.FailureClass{generation.FailureContentRejected}}

type source struct {
	calls  atomic.Int32
	since  atomic.Value
	asked  []generation.FailureClass
	counts map[string]providerstatus.Counts
	err    error
	gate   chan struct{}
}

func (s *source) ProviderTaskCounts(_ context.Context, since time.Time, userFailures []generation.FailureClass) (map[string]providerstatus.Counts, error) {
	s.calls.Add(1)
	s.asked = userFailures
	s.since.Store(since)
	if s.gate != nil {
		<-s.gate
	}
	return s.counts, s.err
}

type offerings struct {
	list     []generation.Offering
	runnable map[generation.OfferingID]bool
}

func (o offerings) OfferingsShared(generation.Capability) []generation.Offering { return o.list }
func (o offerings) OfferingRunnable(offering generation.Offering) bool {
	return o.runnable[offering.ID]
}

func offering(id, provider, name, short string, order int) generation.Offering {
	return generation.Offering{ID: generation.OfferingID(id), ProviderID: provider, ProviderName: name, ProviderShortLabel: short, ProviderOrder: order}
}

func newService(t *testing.T, tasks *source, catalogued offerings, clock func() time.Time) *providerstatus.Service {
	t.Helper()
	service, err := providerstatus.New(tasks, catalogued, providerstatus.Config{Policy: policy, Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestStateAndFailureRateFollowThePolicy(t *testing.T) {
	for _, tc := range []struct {
		name     string
		counts   providerstatus.Counts
		runnable bool
		state    string
		rate     any
	}{
		{"nothing finished", providerstatus.Counts{Queued: 3, Running: 2}, true, providerstatus.StateNormal, nil},
		{"below the smallest sample", providerstatus.Counts{Failed: 4}, true, providerstatus.StateNormal, 1.0},
		{"at the smallest sample", providerstatus.Counts{Failed: 5}, true, providerstatus.StateAbnormal, 1.0},
		{"below the threshold", providerstatus.Counts{Succeeded: 71, Failed: 29}, true, providerstatus.StateNormal, 0.29},
		{"at the threshold", providerstatus.Counts{Succeeded: 7, Failed: 3}, true, providerstatus.StateAbnormal, 0.3},
		{"only successes", providerstatus.Counts{Succeeded: 9}, true, providerstatus.StateNormal, 0.0},
		// #1289: the person's own failures stay in the rate and out of the state.
		{"only the person's own failures", providerstatus.Counts{Failed: 9, UserFailed: 9}, true, providerstatus.StateNormal, 1.0},
		{"below the smallest sample without the person's own", providerstatus.Counts{Failed: 9, UserFailed: 5}, true, providerstatus.StateNormal, 1.0},
		{"at the threshold without the person's own", providerstatus.Counts{Succeeded: 7, Failed: 13, UserFailed: 10}, true, providerstatus.StateAbnormal, 0.65},
		{"no runnable Offering", providerstatus.Counts{Running: 1, Failed: 9}, false, providerstatus.StateUnavailable, 1.0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := newService(t, &source{counts: map[string]providerstatus.Counts{"p": tc.counts}},
				offerings{list: []generation.Offering{offering("o", "p", "P", "", 1)}, runnable: map[generation.OfferingID]bool{"o": tc.runnable}}, nil)
			snapshot, err := service.Snapshot(context.Background())
			if err != nil || len(snapshot.Providers) != 1 {
				t.Fatalf("snapshot = %+v, %v", snapshot, err)
			}
			row := snapshot.Providers[0]
			if row.State != tc.state || row.Queued != tc.counts.Queued || row.Running != tc.counts.Running {
				t.Fatalf("row = %+v", row)
			}
			if (row.FailureRate == nil) != (tc.rate == nil) || (row.FailureRate != nil && *row.FailureRate != tc.rate) {
				t.Fatalf("failure rate = %v, want %v", row.FailureRate, tc.rate)
			}
		})
	}
}

// One row per Catalog provider, in the declared order, with or without Tasks;
// Tasks of a provider the Catalog no longer offers add no row.
func TestRowsAreTheCatalogProviders(t *testing.T) {
	service := newService(t, &source{counts: map[string]providerstatus.Counts{"gone": {Running: 1}, "b": {Queued: 1}}}, offerings{
		list: []generation.Offering{
			offering("l1", "local", "Conversion", "Platform", 8), offering("l2", "local", "Platform tools", "Platform", 0),
			offering("b1", "b", "Beta", "B", 0), offering("b2", "b", "Beta", "B", 2),
			offering("z", "z", "Zeta", "Z", 0), offering("a", "a", "Alpha", "A", 1),
		},
		runnable: map[generation.OfferingID]bool{"b2": true, "l2": true, "a": true},
	}, nil)
	snapshot, err := service.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got [][3]string
	for _, row := range snapshot.Providers {
		got = append(got, [3]string{row.ID, row.Name, row.State})
	}
	want := [][3]string{{"a", "Alpha", "normal"}, {"b", "Beta", "normal"}, {"local", "Platform", "normal"}, {"z", "Zeta", "unavailable"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	if snapshot.WindowSeconds != policy.WindowSeconds {
		t.Fatalf("window = %d", snapshot.WindowSeconds)
	}
}

func TestSnapshotIsKeptForItsTTLAndReadOnceAtATime(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	var clock atomic.Value
	clock.Store(now)
	tasks := &source{gate: make(chan struct{})}
	service := newService(t, tasks, offerings{}, func() time.Time { return clock.Load().(time.Time) })
	var group sync.WaitGroup
	for range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			if _, err := service.Snapshot(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	// A caller that leaves does not wait for, or end, the shared read.
	left, cancel := context.WithCancel(context.Background())
	cancel()
	for tasks.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	if _, err := service.Snapshot(left); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled caller got %v", err)
	}
	close(tasks.gate)
	group.Wait()
	if got := tasks.since.Load().(time.Time); !got.Equal(now.Add(-10 * time.Minute)) {
		t.Fatalf("window starts at %v", got)
	}
	clock.Store(now.Add(5*time.Second - time.Nanosecond))
	_, _ = service.Snapshot(context.Background())
	if calls := tasks.calls.Load(); calls != 1 {
		t.Fatalf("reads within the TTL = %d", calls)
	}
	clock.Store(now.Add(5 * time.Second))
	_, _ = service.Snapshot(context.Background())
	if calls := tasks.calls.Load(); calls != 2 {
		t.Fatalf("reads after the TTL = %d", calls)
	}
}

func TestAFailedReadIsReportedAndNotKept(t *testing.T) {
	tasks := &source{err: errors.New("database is down")}
	service := newService(t, tasks, offerings{}, nil)
	if _, err := service.Snapshot(context.Background()); !errors.Is(err, tasks.err) {
		t.Fatalf("err = %v", err)
	}
	tasks.err = nil
	if _, err := service.Snapshot(context.Background()); err != nil {
		t.Fatalf("the failure was kept: %v", err)
	}
}

// #1289: Tasks that name no provider add no row and do not fail the read; the
// log says how many there are, once per change, with numbers only.
func TestTasksWithoutAProviderAreLoggedNotListed(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	var logs bytes.Buffer
	tasks := &source{counts: map[string]providerstatus.Counts{"": {Failed: 2}, "p": {Queued: 1}}}
	service, err := providerstatus.New(tasks, offerings{list: []generation.Offering{offering("o", "p", "P", "", 1)}},
		providerstatus.Config{Policy: policy, Clock: func() time.Time { return now }, Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	if err != nil {
		t.Fatal(err)
	}
	read := func(wantLines int) {
		t.Helper()
		now = now.Add(time.Minute)
		snapshot, err := service.Snapshot(context.Background())
		if err != nil || len(snapshot.Providers) != 1 || snapshot.Providers[0].ID != "p" || snapshot.Providers[0].Queued != 1 {
			t.Fatalf("snapshot = %+v, %v", snapshot, err)
		}
		if lines := strings.Count(logs.String(), "\n"); lines != wantLines {
			t.Fatalf("%d log lines, want %d:\n%s", lines, wantLines, logs.String())
		}
	}
	read(1)
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "failed=2") {
		t.Fatalf("log = %s", logs.String())
	}
	read(1)
	tasks.counts = map[string]providerstatus.Counts{"p": {Queued: 1}}
	read(1)
	tasks.counts = map[string]providerstatus.Counts{"": {Running: 1}, "p": {Queued: 1}}
	read(2)
	if !slices.Equal(tasks.asked, policy.UserFailureClasses) {
		t.Fatalf("the source was asked for %v", tasks.asked)
	}
}
