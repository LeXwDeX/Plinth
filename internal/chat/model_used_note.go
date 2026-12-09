package chat

import (
	"context"
	"strings"
)

// #810: the reply says which model each generation step ran on and why. The
// server writes the line from the models the finished steps reported
// (ModelUse), so it states what ran, not what the Agent believes ran; the Agent
// is told not to state the model itself. The texts are the Schema's
// (chat.presentation.messages.model_used_*), translated into the turn's locale.

// modelUsedNote is the closing line of a reply that ran generation steps, or ""
// when no step reported a model or the Schema declares no text.
func (orchestrator *Orchestrator) modelUsedNote(ctx context.Context, uses []ModelUse) string {
	messages := orchestrator.schema.Presentation.Messages
	if len(uses) == 0 || strings.TrimSpace(messages.ModelUsedNote) == "" {
		return ""
	}
	items := make([]string, 0, len(uses))
	seen := map[ModelUse]bool{}
	for _, use := range uses {
		use.CallID = ""
		if seen[use] {
			continue
		}
		seen[use] = true
		basis := messages.ModelUsedBasisDefault
		switch use.Source {
		case "user":
			basis = messages.ModelUsedBasisUser
		case "agent":
			basis = messages.ModelUsedBasisAgent
		case "profile":
			basis = messages.ModelUsedBasisProfile
			if use.Inferred {
				basis = messages.ModelUsedBasisInferred
			}
		}
		basis = strings.ReplaceAll(orchestrator.text(ctx, basis), "{profile}", orchestrator.text(ctx, use.Profile))
		items = append(items, strings.NewReplacer(
			"{model}", orchestrator.text(ctx, use.Model),
			"{basis}", basis,
		).Replace(orchestrator.text(ctx, messages.ModelUsedItem)))
	}
	return strings.ReplaceAll(orchestrator.text(ctx, messages.ModelUsedNote), "{models}",
		strings.Join(items, orchestrator.text(ctx, messages.ModelUsedSeparator)))
}
