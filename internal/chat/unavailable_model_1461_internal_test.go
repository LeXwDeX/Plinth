package chat

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

func TestUnavailableModelsPromptNamesTheTokens(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator := &Orchestrator{schema: product.Application().Chat}
	if prompt := orchestrator.unavailableModelsPrompt(TurnOptions{}); prompt != "" {
		t.Fatalf("a turn without one says %q", prompt)
	}
	prompt := orchestrator.unavailableModelsPrompt(TurnOptions{UnavailableModels: []string{"@3Dv2", "@3Dv4"}})
	if !strings.Contains(prompt, "@3Dv2 @3Dv4") || strings.Contains(prompt, "{tokens}") {
		t.Fatalf("prompt = %q", prompt)
	}
}
