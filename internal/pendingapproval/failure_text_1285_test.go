package pendingapproval_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/pendingapproval"
)

// failedApproval approves one step in the turn's locale, lets its Task fail and
// returns the message the sweep left in the conversation.
func failedApproval(t *testing.T, locale string, metered bool, failure *generation.Failure) string {
	t.Helper()
	w := openWorldWithConfig(t, filepath.Join(t.TempDir(), "a.db"), time.Hour, nil, func(config *pendingapproval.Config) {
		config.ProviderNames = map[string]string{"meshy.v2": "MeshyAI"}
	})
	w.locale = locale
	w.gateway.offering.CreditsMetered = metered
	w.gateway.offering.AdapterKey = "meshy.v2"
	_, grant := w.pending("call-fail")
	outcome, _, err := w.service.Decide(context.Background(), w.operator, grant.RequestID, executiongrant.Approve)
	if err != nil {
		t.Fatal(err)
	}
	w.gateway.state, w.gateway.failure = generation.TaskFailed, failure
	// The sweep runs with another reader's language: the turn's own one counts.
	if _, err := w.service.Sweep(catalog.WithLocale(context.Background(), "en")); err != nil {
		t.Fatal(err)
	}
	message, ok := w.message(outcome.MessageID)
	if !ok || message.Content == "" || len(message.ImageURLs) != 0 {
		t.Fatalf("message = %+v ok=%v", message, ok)
	}
	return message.Content
}

func application1285(t *testing.T) (catalog.ApplicationSchema, *catalog.TextLocalizer) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	return application, texts
}

// #1285: the message of an approved step that failed is read by the person, so
// it carries the failure's public text, not the one that instructs the Agent.
func TestAFailedApprovalPostsThePublicFailureText(t *testing.T) {
	application, texts := application1285(t)
	charged := application.Chat.PendingApprovals.Messages.FailedMayHaveCharged
	if charged == "" {
		t.Fatal("the default Schema declares no may-have-charged text")
	}
	// A result the upstream still keeps is free to fetch again: the text names
	// that action by its label before the person pays for a new one.
	for _, locale := range []string{"", "en"} {
		if text, action := texts.Text(locale, charged), texts.Message(locale, "ui.task.refetch.action"); action == "" || !strings.Contains(text, action) {
			t.Fatalf("%q does not name the free refetch %q", text, action)
		}
	}
	for name, test := range map[string]struct {
		failure generation.Failure
		metered bool
		key     string
		charged bool
	}{
		"content rejected":      {generation.Failure{Class: generation.FailureContentRejected}, true, "failure.content_rejected", false},
		"upstream denied":       {generation.Failure{Class: generation.FailureUpstreamDenied}, true, "failure.upstream_denied", false},
		"plan upgrade required": {generation.Failure{Class: generation.FailurePlanUpgradeRequired, UpstreamStatus: 402}, true, "failure.plan_upgrade_required", false},
		"insufficient balance":  {generation.Failure{Class: generation.FailureInsufficientBalance}, true, "failure.insufficient_balance", false},
		"queue timeout":         {generation.Failure{Class: generation.FailureUpstreamQueueTimeout, Ambiguous: true}, true, "failure.upstream_queue_timeout", true},
		"ambiguous timeout":     {generation.Failure{Class: generation.FailureTimedOut, Ambiguous: true}, false, "failure.timed_out", true},
		"unknown submission":    {generation.Failure{Class: generation.FailureSubmissionUnknown}, false, "failure.submission_unknown", true},
		"charged, not stored":   {generation.Failure{Class: generation.FailureIntegrity}, true, "failure.integrity_failure", true},
		"free, not stored":      {generation.Failure{Class: generation.FailureIntegrity}, false, "failure.integrity_failure", false},
		"vendor failed":         {generation.Failure{Class: generation.FailureUpstreamUnavailable}, true, "failure.upstream_unavailable", true},
		"adapter gone": {generation.Failure{Class: generation.FailureInternal, SafeDetail: "adapter_unregistered",
			Reason: generation.FailureReasonAdapterUnavailable}, true, generation.FailureReasonAdapterUnavailable, false},
		// The reason's own text says that it may have been charged.
		"adapter gone after submit": {generation.Failure{Class: generation.FailureInternal, SafeDetail: "adapter_unregistered",
			Reason: generation.FailureReasonAdapterUnavailableAfterSubmit}, true, generation.FailureReasonAdapterUnavailableAfterSubmit, false},
	} {
		for _, locale := range []string{"", "en"} {
			t.Run(name+"/"+locale, func(t *testing.T) {
				want := texts.Message(locale, test.key)
				if want == "" {
					t.Fatalf("no public text %s", test.key)
				}
				if test.charged {
					want = strings.ReplaceAll(texts.Text(locale, charged), "{detail}", want)
				}
				if got := failedApproval(t, locale, test.metered, &test.failure); got != want {
					t.Fatalf("message = %q\nwant      %q", got, want)
				}
			})
		}
	}
}

func TestAFailedApprovalKeepsTheReviewReasonsAndTheUpstreamText(t *testing.T) {
	application, texts := application1285(t)
	rejected := failedApproval(t, "", true, &generation.Failure{Class: generation.FailureContentRejected,
		UpstreamExcerpt: "safety_violations=[sexual]"})
	if label := application.Chat.Presentation.Messages.ContentRejectedReasonLabels["sexual"]; label == "" ||
		!strings.HasPrefix(rejected, texts.Message("", "failure.content_rejected")) || !strings.Contains(rejected, label) {
		t.Fatalf("rejected = %q", rejected)
	}
	for _, test := range []struct {
		failure  generation.Failure
		contains []string
	}{
		{generation.Failure{Class: generation.FailureUpstreamDenied, UpstreamStatus: 403}, []string{"MeshyAI", "403"}},
		// The status alone would read as rate limiting or a missing permission.
		{generation.Failure{Class: generation.FailureInsufficientBalance, UpstreamStatus: 429},
			[]string{"MeshyAI", "429", texts.Message("", "failure.insufficient_balance")}},
		{generation.Failure{Class: generation.FailureInsufficientBalance, UpstreamStatus: 403},
			[]string{"MeshyAI", "403", texts.Message("", "failure.insufficient_balance")}},
		{generation.Failure{Class: generation.FailureSubmissionUnknown, Ambiguous: true, UpstreamStatus: 502},
			[]string{"MeshyAI", "502", "可能已经扣费", texts.Message("", "failure.submission_unknown")}},
	} {
		got := failedApproval(t, "", true, &test.failure)
		for _, part := range test.contains {
			if !strings.Contains(got, part) {
				t.Errorf("%s = %q, lacks %q", test.failure.Class, got, part)
			}
		}
	}
}
