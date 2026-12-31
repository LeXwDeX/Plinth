package generationtool_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

var identifier1294 = regexp.MustCompile(`[A-Za-z0-9]+_[A-Za-z0-9_]+`)

// #1294: the observation of a Task that failed during the turn is shown on the
// task card, so it carries the public text; the Agent's result keeps its own.
func TestAFailedTasksObservationCarriesThePublicText_1294(t *testing.T) {
	t.Parallel()
	application, texts := localeFixture(t)
	tool := application.Chat.Tools[0]
	charged := application.Chat.PendingApprovals.Messages.FailedMayHaveCharged
	providers := map[string]string{"meshy.v2": "MeshyAI"}
	run := func(t *testing.T, locale string, metered bool, failure generation.Failure) (shown, agent string) {
		t.Helper()
		gateway := failingTaskGateway(tool, failure)
		gateway.tasks[0].Offering = generation.Offering{AdapterKey: "meshy.v2", CreditsMetered: metered}
		executor, err := generationtool.New(generationtool.Config{
			Gateway: gateway, References: &fakeReferences{}, Chat: application.Chat,
			TaskStates: application.TaskStates, Texts: texts, ProviderNames: providers,
		})
		if err != nil {
			t.Fatal(err)
		}
		result, execErr := executor.Execute(context.Background(), chat.ToolCommand{
			OwnerID: "owner-a", SessionID: "session-a", Tool: tool,
			Call:    agents.ToolCall{ID: "call-a", Name: tool.Name, Arguments: []byte(`{"prompt":"paint"}`)},
			Options: chat.TurnOptions{AIModel: "configured-model", Locale: locale},
		}, func(observation chat.ToolObservation) error {
			if observation.Error != "" {
				shown = observation.Error
			}
			return nil
		})
		localize := func(text string) string { return texts.Text(locale, text) }
		want := generationtool.ChargedFailureText(application.Chat, "MeshyAI", metered, &failure,
			func(key string) string { return texts.Message(locale, key) }, localize)
		if want == "" {
			want = generationtool.LocalizedFailureMessage(application.Chat, "MeshyAI", metered, &failure, localize)
		}
		if execErr == nil || result.Error != want {
			t.Fatalf("the Agent's text = %q (%v), want %q", result.Error, execErr, want)
		}
		return shown, result.Error
	}
	for name, test := range map[string]struct {
		failure generation.Failure
		metered bool
		charged bool
	}{
		"plan":       {generation.Failure{Class: generation.FailurePlanUpgradeRequired, UpstreamStatus: 402}, true, false},
		"balance":    {generation.Failure{Class: generation.FailureInsufficientBalance}, true, false},
		"not stored": {generation.Failure{Class: generation.FailureIntegrity}, true, true},
		"ambiguous":  {generation.Failure{Class: generation.FailureTimedOut, Ambiguous: true}, false, true},
		"vendor":     {generation.Failure{Class: generation.FailureUpstreamUnavailable}, true, true},
		// #1329: a refusal says nothing about money unless the job reports it.
		"refused":         {generation.Failure{Class: generation.FailureRejected}, true, false},
		"refused charged": {generation.Failure{Class: generation.FailureRejected, Charged: true}, true, true},
	} {
		for _, locale := range []string{"", "en"} {
			t.Run(name+"/"+locale, func(t *testing.T) {
				want := texts.Message(locale, "failure."+string(test.failure.Class))
				if want == "" {
					t.Fatal("no public text")
				}
				if test.charged {
					want = strings.ReplaceAll(texts.Text(locale, charged), "{detail}", want)
				}
				shown, agent := run(t, locale, test.metered, test.failure)
				if shown != want || shown == agent {
					t.Fatalf("shown = %q, want %q (the Agent reads %q)", shown, want, agent)
				}
				if found := identifier1294.FindString(shown); found != "" {
					t.Fatalf("shown = %q names %q", shown, found)
				}
			})
		}
	}
	// What the review objected to stays.
	for _, locale := range []string{"", "en"} {
		label := texts.Text(locale, application.Chat.Presentation.Messages.ContentRejectedReasonLabels["sexual"])
		shown, _ := run(t, locale, true, generation.Failure{Class: generation.FailureContentRejected,
			UpstreamExcerpt: "safety_violations=[sexual]"})
		if label == "" || !strings.Contains(shown, label) {
			t.Errorf("shown = %q lacks the review reason %q", shown, label)
		}
	}
}

// #1294: a Catalog without the public text of a failure class still tells the
// person that the provider may already have charged.
func TestAFailureWithoutAPublicTextKeepsTheChargeNotice_1294(t *testing.T) {
	t.Parallel()
	application, _ := localeFixture(t)
	messages := application.Chat.Presentation.Messages
	noText := func(string) string { return "" }
	task := generation.Task{Failure: &generation.Failure{Class: generation.FailureUpstreamQueueTimeout, Ambiguous: true}}
	want := strings.ReplaceAll(application.Chat.PendingApprovals.Messages.FailedMayHaveCharged, "{detail}", messages.GenerationFailed)
	if got := generationtool.PublicTaskFailureText(application.Chat, "", task, noText, nil); got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if got := generationtool.PublicTaskFailureText(application.Chat, "", generation.Task{}, noText, nil); got != messages.GenerationFailed {
		t.Errorf("text without a failure = %q, want %q", got, messages.GenerationFailed)
	}
}
