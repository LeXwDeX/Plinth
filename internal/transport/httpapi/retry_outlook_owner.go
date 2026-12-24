package httpapi

import (
	"github.com/LeXwDeX/Plinth/internal/access"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/modeldelivery"
)

// hideOwnerRetryFacts leaves a reader who is not the owner (an administrator)
// only the verdict of the retry outlook (#1363): what was charged and the plan
// and Tasks behind it are the owner's, like credits_charged. Reading one task
// by its ID is the only route that answers a task response to such a reader.
// The outlook is replaced, not changed: it belongs to the Task.
func hideOwnerRetryFacts(response *taskResponse, task generation.Task, reader access.Principal) {
	if string(task.OwnerID) == reader.ID() || response.Failure == nil || response.Failure.RetryOutlook == nil {
		return
	}
	outlook := response.Failure.RetryOutlook
	response.Failure.RetryOutlook = &generation.RetryOutlook{
		Refetchable: outlook.Refetchable, Retry: outlook.Retry, ChargesAgain: outlook.ChargesAgain, Conversion: outlook.Conversion,
	}
}

// hideOwnerCoverageFacts does the same for the format coverage of a task: the
// state of every format stays readable, while the plans, the Tasks behind them
// and what they were charged are the owner's (#1363).
func hideOwnerCoverageFacts(coverage *modeldelivery.Coverage, reader access.Principal) {
	if string(coverage.OwnerID) == reader.ID() {
		return
	}
	coverage.CompletionCharge = ""
	for index := range coverage.Formats {
		coverage.Formats[index].LastRun = nil
	}
	for index := range coverage.Steps {
		step := &coverage.Steps[index]
		step.PlanID, step.PlanVersion, step.ResultTaskID = "", 0, ""
		step.ChargedCredits, step.ChargedAmount = 0, nil
		step.CanceledRun = nil
		if step.Refetch != nil {
			refetch := *step.Refetch
			refetch.TaskID = ""
			step.Refetch = &refetch
		}
	}
}
