package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
)

type noPendingOperations struct{}

func (noPendingOperations) ListPendingDetached(context.Context, string, string, int, time.Time) ([]generationtool.Operation, error) {
	return nil, nil
}

func (noPendingOperations) ApprovedStepRunning(context.Context, string, string) (bool, error) {
	return false, nil
}

func (noPendingOperations) RefusedApproval(context.Context, string, string, string) (assetlist.ApprovalRefusal, bool, error) {
	return assetlist.ApprovalRefusal{Expired: true, Undecided: true, At: time.Unix(0, 0)}, true, nil
}

// #1422: a card the sweep has not ended yet expired when its time ran out, not
// when it began to wait.
func TestAssetListRefusedApprovalDatesAnUnsweptExpiry1422(t *testing.T) {
	t.Parallel()
	approvals := assetListPendingApprovals{operations: noPendingOperations{}, grants: &executiongrant.Service{PendingTTL: time.Hour}}
	refusal, found, err := approvals.RefusedApproval(context.Background(), "owner", "session", "turn")
	if err != nil || !found || !refusal.At.Equal(time.Unix(3600, 0)) {
		t.Fatalf("refusal = %+v, %v, %v; want the expiry time", refusal, found, err)
	}
}

type pendingPlanStore struct {
	executiongrant.ProductionBudgetStore
	plans []budget.ProductionBudget
}

func (store pendingPlanStore) PendingProductionBudgets(context.Context, string, string) ([]budget.ProductionBudget, error) {
	return store.plans, nil
}

// #1360: a turn also ends awaiting approval on a production plan, so an undecided
// plan holds the item like a step card; a decided or expired one does not.
func TestAssetListPendingApprovalCountsAProductionPlan1360(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for name, test := range map[string]struct {
		plans   []budget.ProductionBudget
		waiting bool
	}{
		"undecided": {[]budget.ProductionBudget{{State: budget.StatePending, CreatedAt: now}}, true},
		"expired":   {[]budget.ProductionBudget{{State: budget.StatePending, CreatedAt: now.Add(-2 * time.Hour)}}, false},
		"decided":   {nil, false},
	} {
		approvals := assetListPendingApprovals{operations: noPendingOperations{},
			grants: &executiongrant.Service{Budgets: pendingPlanStore{plans: test.plans}, PendingTTL: time.Hour}}
		if waiting, err := approvals.PendingApproval(context.Background(), "owner", "session"); err != nil || waiting != test.waiting {
			t.Errorf("%s: waiting = %v, %v; want %v", name, waiting, err, test.waiting)
		}
	}
}

func TestAssetListKernelGateIsNotInstalledWithoutExecution(t *testing.T) {
	t.Parallel()
	service := &assetlist.Service{}
	if gate := newAssetListKernelSubmissionGate(nil, nil); gate != nil {
		t.Fatal("kernel gate installed without an asset list section")
	}
	if gate := newAssetListKernelSubmissionGate(service, &catalog.AssetListSchema{}); gate != nil {
		t.Fatal("kernel gate installed without an execution section")
	}
	// #494: a declared but switched-off section starts no runner, so there is
	// no run to pause and nothing for the gate to refuse.
	switchedOff := &catalog.AssetListSchema{Execution: &catalog.AssetListExecutionSchema{}}
	if gate := newAssetListKernelSubmissionGate(service, switchedOff); gate != nil {
		t.Fatal("kernel gate installed for a switched-off execution section")
	}
}

func TestAssetListKernelGateAllowsWithoutAnItem(t *testing.T) {
	t.Parallel()
	schema := &catalog.AssetListSchema{
		Execution: &catalog.AssetListExecutionSchema{Enabled: true},
	}
	gate := newAssetListKernelSubmissionGate(&assetlist.Service{}, schema)
	if gate == nil {
		t.Fatal("kernel gate not installed for a declared execution section")
	}
	// The zero service has no run store, so the session is ordinary; the
	// kernel fallback must keep non-item sessions permissive.
	if err := gate(context.Background(), "owner", "ses_plain"); err != nil {
		t.Fatalf("ordinary session refused with %v", err)
	}
}

func TestAssetListSubmissionGateIsNotInstalledWithoutExecution(t *testing.T) {
	t.Parallel()
	service := &assetlist.Service{}
	if gate := newAssetListSubmissionGate(nil, nil); gate != nil {
		t.Fatal("gate installed without an asset list section")
	}
	if gate := newAssetListSubmissionGate(service, &catalog.AssetListSchema{}); gate != nil {
		t.Fatal("gate installed without an execution section")
	}
	// #494: the tool Preflight gate belongs to the automatic loop, which a
	// switched-off section does not run.
	switchedOff := &catalog.AssetListSchema{Execution: &catalog.AssetListExecutionSchema{}}
	if gate := newAssetListSubmissionGate(service, switchedOff); gate != nil {
		t.Fatal("gate installed for a switched-off execution section")
	}
}

func TestAssetListSubmissionGateAllowsWithoutAnItem(t *testing.T) {
	t.Parallel()
	schema := &catalog.AssetListSchema{
		Execution: &catalog.AssetListExecutionSchema{Enabled: true},
	}
	gate := newAssetListSubmissionGate(&assetlist.Service{}, schema)
	if gate == nil {
		t.Fatal("gate not installed for a declared execution section")
	}
	// The zero service has no run store, so the session is ordinary; an
	// unassembled gate must keep the tool path permissive.
	if message := gate(context.Background(), chat.ToolCommand{
		OwnerID: "owner", SessionID: "ses_plain",
	}); message != "" {
		t.Fatalf("ordinary session refused with %q", message)
	}
}

func TestAssetListSubmissionMessageUsesSchemaCopy(t *testing.T) {
	t.Parallel()
	messages := catalog.AssetListMessagesSchema{
		PausePresence: "presence-copy",
		PauseUser:     "user-copy",
		PauseStepCap:  "step-cap-copy",
		PauseFailure:  "failure-copy",
		Stopped:       "stopped-copy",
	}
	for reason, want := range map[string]string{
		assetlist.PausePresence: "presence-copy",
		assetlist.PauseUser:     "user-copy",
		assetlist.PauseStepCap:  "step-cap-copy",
		assetlist.PauseFailure:  "failure-copy",
		assetlist.RunStopped:    "stopped-copy",
		"completed":             "stopped-copy",
	} {
		if got := assetListSubmissionMessage(messages, reason); got != want {
			t.Fatalf("reason %q = %q; want %q", reason, got, want)
		}
	}
	// A historical Catalog with empty copy still refuses with a non-empty
	// fallback; an empty answer would read as allowed.
	for _, reason := range []string{
		assetlist.PausePresence, assetlist.PauseUser, assetlist.PauseStepCap,
		assetlist.PauseFailure, assetlist.RunStopped,
	} {
		if got := assetListSubmissionMessage(catalog.AssetListMessagesSchema{}, reason); strings.TrimSpace(got) == "" {
			t.Fatalf("reason %q has an empty fallback", reason)
		}
	}
}
