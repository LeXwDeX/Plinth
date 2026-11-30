package generationtool

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #758: a vendor failure of a credit-metered Offering that the system does not
// resend (a Tripo task that ended failed with error_code 1001; whether it was
// charged is not proven) is relayed as the vendor's, not the input's, and the
// Agent asks the person instead of resubmitting a paid step on its own. A
// retryable failure (the upstream did not take the job) and a free Offering
// keep the platform's classification, and a failure of the input is never
// called the vendor's.
func TestVendorFailureOfAMeteredOfferingIsThePersonsDecision(t *testing.T) {
	var chat catalog.ChatSchema
	chat.Presentation.Messages.GenerationFailed = "generic"
	chat.Presentation.Messages.GenerationFailedVendorMetered = "vendor failed"
	failed := func(metered bool, failure generation.Failure) generation.Task {
		return generation.Task{ID: "task_1", State: generation.TaskFailed,
			Offering: generation.Offering{CreditsMetered: metered}, Failure: &failure}
	}
	tripo := generation.Failure{Class: generation.FailureUpstreamUnavailable, UpstreamCode: "1001"}
	for name, test := range map[string]struct {
		task   generation.Task
		action generation.FailureAction
		decide bool
		reason string
	}{
		"metered tripo 1001":         {failed(true, tripo), generation.ActionAskUser, true, "vendor failed"},
		"metered, retryable 5xx":     {failed(true, generation.Failure{Class: generation.FailureUpstreamUnavailable, Retryable: true}), generation.ActionRetryLater, false, ""},
		"free 2D vendor failure":     {failed(false, tripo), generation.ActionRetryLater, false, ""},
		"metered invalid input":      {failed(true, generation.Failure{Class: generation.FailureInvalidInput}), generation.ActionFixInput, false, ""},
		"metered insufficient money": {failed(true, generation.Failure{Class: generation.FailureInsufficientBalance}), generation.ActionAskUser, false, ""},
	} {
		report, reason := TaskFailureReport(chat, test.task)
		if report.Action != test.action || report.UserDecisionRequired != test.decide || reason != test.reason {
			t.Errorf("%s: report = %+v reason = %q", name, report, reason)
		}
		if test.decide && report.Retryable {
			t.Errorf("%s: a paid step the person decides on is offered for retry", name)
		}
	}
	if got := FailureMessage(chat, true, &tripo); got != "vendor failed" {
		t.Fatalf("metered vendor message = %q", got)
	}
	if got := FailureMessage(chat, true, &generation.Failure{Class: generation.FailureInvalidInput}); got != "generic" {
		t.Fatalf("invalid input message = %q", got)
	}
}
