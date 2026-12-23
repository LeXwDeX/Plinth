package pendingapproval

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

var schemaIdentifier = regexp.MustCompile(`[A-Za-z0-9]+_[A-Za-z0-9_]+`)

// Whatever a Task fails with, the message names no tool and no parameter (every
// one of the Schema's has an underscore or is listed by name) and does not
// speak to the Agent about the person.
func TestAFailedApprovalNamesNoToolOrParameter(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{"告诉用户", "Tell the user"}
	for _, tool := range application.Chat.Tools {
		forbidden = append(forbidden, tool.Name)
	}
	for _, tool := range application.Chat.AgentTools {
		forbidden = append(forbidden, tool.Name)
	}
	check := func(t *testing.T, text string) {
		t.Helper()
		if found := schemaIdentifier.FindString(text); found != "" {
			t.Errorf("text names the identifier %q: %q", found, text)
		}
		for _, word := range forbidden {
			if strings.Contains(text, word) {
				t.Errorf("text contains %q: %q", word, text)
			}
		}
	}
	// The Agent's texts do name them: the check can fail.
	if agent := application.Chat.Presentation.Messages.GenerationFailedByClass["plan_upgrade_required"]; !schemaIdentifier.MatchString(agent) {
		t.Fatalf("the Agent's plan text names no tool: %q", agent)
	}

	var failures []generation.Failure
	for key := range application.Content.Messages {
		switch {
		case strings.HasPrefix(key, "failure.reason."):
			failures = append(failures, generation.Failure{Class: generation.FailureInternal, Reason: key, ReasonArg: "GLB"})
		case strings.HasPrefix(key, "failure."):
			failures = append(failures, generation.Failure{Class: generation.FailureClass(strings.TrimPrefix(key, "failure."))})
		}
	}
	if len(failures) < 20 {
		t.Fatalf("only %d failures", len(failures))
	}
	service := &Service{schema: application.Chat, texts: texts, providerNames: map[string]string{"meshy.v2": "MeshyAI"}}
	for _, locale := range []string{"", "en"} {
		ctx := catalog.WithLocale(context.Background(), locale)
		for _, failure := range failures {
			for _, status := range []int{0, 402, 403, 502} {
				for _, flags := range []struct{ metered, ambiguous bool }{{false, false}, {true, false}, {true, true}} {
					failure := failure
					failure.UpstreamStatus, failure.Ambiguous = status, flags.ambiguous
					text := service.failureText(ctx, generation.Task{Failure: &failure,
						Offering: generation.Offering{AdapterKey: "meshy.v2", CreditsMetered: flags.metered}})
					if text == "" {
						t.Errorf("%s %s: empty text", failure.Class, failure.Reason)
					}
					check(t, text)
				}
			}
		}
	}
}
