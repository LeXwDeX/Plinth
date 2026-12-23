package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1343: the public failure texts that follow a charge notice never say the
// step was not run, in either language. The text that joins them is optional,
// so an earlier custom Catalog still loads, and one without its placeholders is
// refused.
func TestTheCauseOfAChargedFailureNeverSaysTheStepWasNotRun(t *testing.T) {
	t.Parallel()
	application := applicationOf(t, defaultCatalogDocument(t))
	english := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)
	for name, messages := range map[string]map[string]any{
		"zh": application["content"].(map[string]any)["messages"].(map[string]any),
		"en": english["messages"].(map[string]any),
	} {
		for _, class := range []generation.FailureClass{
			generation.FailureInvalidInput, generation.FailureAuthentication, generation.FailureRateLimited, generation.FailureTransport,
			generation.FailureTimedOut, generation.FailureRejected, generation.FailureInsufficientBalance, generation.FailureCredentialQuota,
			generation.FailurePlanUpgradeRequired, generation.FailureUpstreamUnavailable, generation.FailureUpstreamDenied,
			generation.FailureContentRejected, generation.FailureSourceExpired, generation.FailureProtocol, generation.FailureInternal,
		} {
			text, _ := messages["failure."+string(class)].(string)
			if text == "" || strings.Contains(text, "没有执行") || strings.Contains(text, "not run") {
				t.Errorf("%s %s contradicts a charge: %q", name, class, text)
			}
		}
	}

	for name, test := range map[string]struct {
		text  string
		valid bool
	}{"absent": {"", true}, "no cause": {"{message}", false}, "no notice": {"{detail}", false}} {
		_, err := loadMutatedCatalog(t, func(document map[string]any) {
			messages := applicationOf(t, document)["chat"].(map[string]any)["presentation"].(map[string]any)["messages"].(map[string]any)
			fields := applicationOf(t, document)["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["fields"].(map[string]any)
			delete(messages, "generation_failed_charged_reason")
			delete(fields, "chat.presentation.messages.generation_failed_charged_reason")
			if test.text != "" {
				messages["generation_failed_charged_reason"] = test.text
			}
		})
		if test.valid != (err == nil) || !test.valid && !strings.Contains(err.Error(), "generation_failed_charged_reason") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
