package chat

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// failedStepName is what TurnCheckpoint.FailedSteps records for a failed call:
// the capability its step argument chose when the tool performs several, else
// the tool's name. stepLabel turns either into the public name (#1294).
func failedStepName(tool catalog.ChatToolSchema, call agents.ToolCall) string {
	if tool.Processing == nil || tool.Processing.StepArgument == "" {
		return call.Name
	}
	var values map[string]json.RawMessage
	var step string
	if json.Unmarshal(call.Arguments, &values) != nil ||
		json.Unmarshal(values[tool.Processing.StepArgument], &step) != nil {
		return call.Name
	}
	if capability := tool.Processing.Steps[step]; capability != "" {
		return string(capability)
	}
	return call.Name
}

// stepLabel is the public name of a recorded failed step (failedStepName, or
// a tool name an earlier version stored): the Schema's name of its capability,
// for a tool the one the conversation shows while its step is pending. "" for
// a tool without one, or one that performs several steps: which one failed is
// not known then.
func (orchestrator *Orchestrator) stepLabel(ctx context.Context, step string) string {
	for _, tool := range orchestrator.schema.Tools {
		if tool.Name != step {
			continue
		}
		if tool.Processing != nil && len(tool.Processing.Steps) > 0 {
			return ""
		}
		step = tool.PendingCapability
		break
	}
	label := orchestrator.capabilityLabel(step)
	if label == step {
		return ""
	}
	return orchestrator.texts.Field(catalog.LocaleFrom(ctx), "capabilities[id="+step+"].label_cn", label)
}

// unnamedStepMessageKey is the content message that stands for a failed step
// the Schema has no public name for (#1294).
const unnamedStepMessageKey = "chat.failed_step.unnamed"

// cardFailureNotice is the Schema's notice for the steps that failed in the
// round of an open card (#832), with {step} filled by their public names,
// never a tool name (#1294); empty when no step failed or the Schema declares
// no text.
func (orchestrator *Orchestrator) cardFailureNotice(ctx context.Context, steps []string) string {
	if len(steps) == 0 {
		return ""
	}
	template := orchestrator.text(ctx, orchestrator.schema.Presentation.Messages.CardFailureNotice)
	if template == "" {
		return ""
	}
	labels := make([]string, 0, len(steps))
	for _, step := range steps {
		label := orchestrator.stepLabel(ctx, step)
		if label == "" {
			label = orchestrator.texts.Message(catalog.LocaleFrom(ctx), unnamedStepMessageKey)
		}
		if label == "" {
			// A custom Catalog without the message.
			label = orchestrator.text(ctx, orchestrator.schema.Presentation.Messages.GenerationFailed)
		}
		if !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	return strings.ReplaceAll(template, "{step}", strings.Join(labels, ", "))
}
