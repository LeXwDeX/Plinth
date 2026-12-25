package chat_test

import (
	"context"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// racingSelfCheckStore is a branch's store whose Agent writes to the session's
// own record while SessionView reads: during runs once, before (early) or after
// the task's records are read.
type racingSelfCheckStore struct {
	*memorySelfCheckStore
	early  bool
	during func()
}

func (store *racingSelfCheckStore) InheritedSelfCheckTasks(context.Context, string, string) ([]string, error) {
	return []string{"task-a"}, nil
}

func (store *racingSelfCheckStore) ParentSession(context.Context, string, string) (string, error) {
	return "", nil
}

func (store *racingSelfCheckStore) SelfChecksByTask(ctx context.Context, owner, task string, limit int) ([]chat.SelfCheckRecord, error) {
	during := store.during
	store.during = nil
	if during != nil && store.early {
		during()
	}
	records, err := store.memorySelfCheckStore.SelfChecksByTask(ctx, owner, task, limit)
	if during != nil && !store.early {
		during()
	}
	return records, err
}

// TestSelfCheckViewDuringAWrite1400: a conclusion or a correction the branch
// writes while its self-checks are read neither lists the branch's evidence
// twice nor keeps a conclusion the correction voided.
func TestSelfCheckViewDuringAWrite1400(t *testing.T) {
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	conclude := func(record *chat.SelfCheckRecord) {
		record.Conclusion = &chat.SelfCheckConclusion{Status: "passed", Summary: "own", At: time.Now().UTC()}
	}
	correct := func(record *chat.SelfCheckRecord) {
		record.Conclusion = nil
		record.CorrectionsUsed++
		record.CorrectionTimes = append(record.CorrectionTimes, time.Now().UTC())
	}
	for _, test := range []struct {
		name      string
		early     bool
		write     func(*chat.SelfCheckRecord)
		concluded bool
	}{
		{"conclusion before the task read", true, conclude, true},
		{"conclusion after the task read", false, conclude, true},
		{"correction after the task read", false, correct, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			memory := newMemorySelfCheckStore()
			own := chat.SelfCheckRecord{TaskID: "task-a", CreatedAt: past, UpdatedAt: past,
				Checks: []chat.SelfCheckCheck{{Round: 1, Kind: chat.SelfCheckKindInspect, Tool: "inspect_model", OK: true, At: past}}}
			memory.records[selfCheckKey("owner-a", "branch", "task-a")] = own
			parent := own
			parent.Conclusion = &chat.SelfCheckConclusion{Status: "passed", Summary: "parent", At: past}
			memory.records[selfCheckKey("owner-a", "parent", "task-a")] = parent
			store := &racingSelfCheckStore{memorySelfCheckStore: memory, early: test.early, during: func() {
				written := own
				test.write(&written)
				memory.records[selfCheckKey("owner-a", "branch", "task-a")] = written
			}}
			views, err := chat.NewSelfCheckService(store, testSelfCheckSchema(t)).SessionView(ctx, "owner-a", "branch")
			if err != nil || len(views) != 1 {
				t.Fatalf("views = %+v err=%v", views, err)
			}
			record := views[0].Record
			if len(record.Checks) != 1 {
				t.Fatalf("checks = %+v; want the branch's one check once", record.Checks)
			}
			if concluded := record.Conclusion != nil; concluded != test.concluded ||
				concluded && record.Conclusion.Summary != "own" {
				t.Fatalf("conclusion = %+v; want the branch's own state", record.Conclusion)
			}
		})
	}
}

// TestSelfCheckViewUndatedCorrection1400: a correction counted before the times
// were kept (#873) still voids the older conclusion a branch inherits, and one
// the ancestor concluded after does not.
func TestSelfCheckViewUndatedCorrection1400(t *testing.T) {
	ctx := context.Background()
	past := time.Now().UTC().Add(-time.Hour)
	for _, test := range []struct {
		name      string
		concluded time.Time
		passed    bool
	}{
		{"conclusion before the correction", past.Add(-time.Minute), false},
		{"conclusion after the correction", past.Add(time.Minute), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			memory := newMemorySelfCheckStore()
			memory.records[selfCheckKey("owner-a", "branch", "task-a")] = chat.SelfCheckRecord{TaskID: "task-a",
				CorrectionsUsed: 1, CreatedAt: past, UpdatedAt: past}
			memory.records[selfCheckKey("owner-a", "parent", "task-a")] = chat.SelfCheckRecord{TaskID: "task-a",
				CorrectionsUsed: 1, CreatedAt: past, UpdatedAt: past.Add(2 * time.Minute),
				Conclusion: &chat.SelfCheckConclusion{Status: "passed", Summary: "parent", At: test.concluded}}
			store := &racingSelfCheckStore{memorySelfCheckStore: memory}
			views, err := chat.NewSelfCheckService(store, testSelfCheckSchema(t)).SessionView(ctx, "owner-a", "branch")
			if err != nil || len(views) != 1 {
				t.Fatalf("views = %+v err=%v", views, err)
			}
			if passed := views[0].Record.Conclusion != nil; passed != test.passed {
				t.Fatalf("conclusion = %+v; want passed %v", views[0].Record.Conclusion, test.passed)
			}
		})
	}
}

// TestSelfCheckViewUndatedThenDatedCorrection1400: an undated correction is
// earlier than the dated one after it, so a conclusion the ancestor wrote after
// the dated one stays when the branch only looks at the model again.
func TestSelfCheckViewUndatedThenDatedCorrection1400(t *testing.T) {
	past := time.Now().UTC().Add(-time.Hour)
	looked := past.Add(2 * time.Minute)
	for _, test := range []struct {
		name      string
		concluded time.Time
		passed    bool
	}{
		{"conclusion before the dated correction", past.Add(-time.Minute), false},
		{"conclusion after the dated correction", past.Add(time.Minute), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			memory := newMemorySelfCheckStore()
			memory.records[selfCheckKey("owner-a", "branch", "task-a")] = chat.SelfCheckRecord{TaskID: "task-a",
				CorrectionsUsed: 2, CorrectionTimes: []time.Time{past}, CreatedAt: past.Add(-time.Hour), UpdatedAt: looked,
				Checks: []chat.SelfCheckCheck{{Round: 1, Kind: chat.SelfCheckKindInspect, Tool: "inspect_model", OK: true, At: looked}}}
			memory.records[selfCheckKey("owner-a", "parent", "task-a")] = chat.SelfCheckRecord{TaskID: "task-a",
				CreatedAt: past, UpdatedAt: test.concluded,
				Conclusion: &chat.SelfCheckConclusion{Status: "passed", Summary: "parent", At: test.concluded}}
			store := &racingSelfCheckStore{memorySelfCheckStore: memory}
			views, err := chat.NewSelfCheckService(store, testSelfCheckSchema(t)).SessionView(context.Background(), "owner-a", "branch")
			if err != nil || len(views) != 1 {
				t.Fatalf("views = %+v err=%v", views, err)
			}
			if passed := views[0].Record.Conclusion != nil; passed != test.passed {
				t.Fatalf("conclusion = %+v; want passed %v", views[0].Record.Conclusion, test.passed)
			}
		})
	}
}
