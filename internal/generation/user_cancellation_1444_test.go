package generation_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1444: only a Task the person stopped is one, and a Task canceled before the
// judgment was stored never claims that nothing was charged.
func TestUserCanceledReadsOnlyThePersonsStop1444(t *testing.T) {
	t.Parallel()
	stopped := func(reason string, offering generation.Offering) generation.Task {
		return generation.Task{State: generation.TaskCanceled, Offering: offering,
			Failure: &generation.Failure{Class: generation.FailureRejected, Reason: reason}}
	}
	paid := generation.Offering{CreditsMetered: true}
	free := generation.Offering{Cost: &schema.CostDeclaration{}}
	failed := stopped(generation.FailureReasonCanceledByUser, paid)
	failed.State = generation.TaskFailed
	for name, tc := range map[string]struct {
		task   generation.Task
		charge generation.UserCancellation
		want   bool
	}{
		"provider canceled":     {stopped("", paid), "", false},
		"no failure":            {generation.Task{State: generation.TaskCanceled}, "", false},
		"not canceled":          {failed, "", false},
		"older paid Task":       {stopped(generation.FailureReasonCanceledByUser, paid), generation.UserCanceledMayBeCharged, true},
		"older free Task":       {stopped(generation.FailureReasonCanceledByUser, free), generation.UserCanceledUncharged, true},
		"older Task may charge": {stopped(generation.FailureReasonCanceledByUserMayCharge, paid), generation.UserCanceledMayBeCharged, true},
	} {
		if charge, got := generation.UserCanceled(tc.task); charge != tc.charge || got != tc.want {
			t.Errorf("%s = %q, %t", name, charge, got)
		}
	}
}
