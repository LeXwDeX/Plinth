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

// withModelUsedNote puts the closing model line at the end of a reply that
// ended any way: a finished turn, a stop (#1087) or a turn that went on in the
// background (#1087). The line is placed once: a reply that already ends with
// it (a finalizer that runs again after a failed write) does not get a second,
// and a reply that was empty becomes the line alone.
func withModelUsedNote(content, note string) string {
	if note == "" {
		return content
	}
	if strings.TrimSpace(content) == "" {
		return note
	}
	if strings.HasSuffix(content, note) {
		return content
	}
	return content + "\n\n" + note
}

// withoutModelUsedNote removes the closing model line a finalizer wrote, so the
// text ahead of it can be checked as it was before the line was added.
func withoutModelUsedNote(content, note string) string {
	if note == "" {
		return content
	}
	if content == note {
		return ""
	}
	return strings.TrimSuffix(content, "\n\n"+note)
}
