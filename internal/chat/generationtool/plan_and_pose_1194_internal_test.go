package generationtool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1194: neither the Agent's result nor the public detail of a plan refusal may
// read as an empty account, although its HTTP status is the same 402.
func TestPlanRefusalNeverReadsAsAnEmptyAccount1194(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	executor := Executor{chat: application.Chat,
		providerNames: catalog.ProviderDisplayNames(application.Runtime.ProviderConnections)}
	offering := generation.Offering{AdapterKey: "meshy.v2", CreditsMetered: true}
	plan := &generation.Failure{Class: generation.FailurePlanUpgradeRequired, UpstreamStatus: 402}
	want := application.Chat.Presentation.Messages.GenerationFailedByClass["plan_upgrade_required"]
	if got := executor.failureMessage(chat.ToolCommand{}, offering, plan); want == "" || got != want {
		t.Errorf("agent = %q, want %q", got, want)
	}
	if got := PublicFailureDetail(application.Chat, "MeshyAI", plan, "plan text", func(text string) string { return text }); got != "plan text" {
		t.Errorf("public = %q", got)
	}
	report, _ := TaskFailureReport(application.Chat, generation.Task{Offering: offering, Failure: plan})
	if report.Category != generation.CategoryUpstreamRefused || report.Action != generation.ActionAskUser || report.Retryable {
		t.Errorf("report = %+v", report)
	}
	balance := &generation.Failure{Class: generation.FailureInsufficientBalance, UpstreamStatus: 402}
	if got := executor.failureMessage(chat.ToolCommand{}, offering, balance); !strings.Contains(got, "余额不足") {
		t.Errorf("balance = %q", got)
	}
}

// #1194: a frozen value the Offering leaves out of the request is reported as
// not sent, so the Agent does not claim a frame the model never received.
func TestParameterReportMarksAValueThatWasNotSent1194(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, found := product.Get("meshy/nano-banana-3/text-to-image")
	if !found {
		t.Fatal("offering missing")
	}
	executor, command := reportTestExecutor(), reportTestCommand()
	for input, notSent := range map[string]bool{
		`{"prompt":"a","aspect_ratio":"16:9","pose_mode":"a-pose"}`: true,
		`{"prompt":"a","aspect_ratio":"16:9"}`:                      false,
	} {
		encoded, _ := json.Marshal(executor.parameterReport(command, offering, json.RawMessage(input), nil))
		var report []map[string]any
		if err := json.Unmarshal(encoded, &report); err != nil {
			t.Fatal(err)
		}
		seen := false
		for _, entry := range report {
			marked := entry["not_sent_to_model"] == true
			if entry["name"] == "aspect_ratio" {
				seen = true
				if marked != notSent || entry["value"] != "16:9" {
					t.Errorf("%s: %v, want not_sent_to_model %v", input, entry, notSent)
				}
			} else if marked {
				t.Errorf("%s: %v was sent", input, entry)
			}
		}
		if !seen {
			t.Errorf("%s: aspect_ratio is not reported: %v", input, report)
		}
	}
}
