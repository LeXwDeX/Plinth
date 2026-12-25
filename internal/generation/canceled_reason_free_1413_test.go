package generation

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1413: a started local step names no provider charge.
func TestFreeCanceledTaskNamesNoCharge1413(t *testing.T) {
	stopped := Aggregate{Task: Task{Offering: Offering{Cost: &schema.CostDeclaration{}}}, CurrentAttempt: &Attempt{State: AttemptRunning, Ordinal: 1}}
	if got := (&Module{}).canceledReason(context.Background(), stopped); got != FailureReasonCanceledByUser {
		t.Fatalf("free: %q", got)
	}
	stopped.Task.Offering.Cost = nil
	if got := (&Module{}).canceledReason(context.Background(), stopped); got != FailureReasonCanceledByUserMayCharge {
		t.Fatalf("undeclared cost: %q", got)
	}
}
