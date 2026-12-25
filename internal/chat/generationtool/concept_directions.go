package generationtool

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// conceptSketchLimit refuses a concept sketch beyond the count in force
// (#242, #360): the count the person chose on the quantity card of this reply,
// or the Schema bound when no choice was recorded. EarlierCalls is the reply's
// own call list, so a resumed reply keeps counting where it left off; a new
// reply starts from zero. A sketch in the reply that only opened the quantity
// card is refused too: the person has not chosen anything yet.
func (executor *Executor) conceptSketchLimit(ctx context.Context, command chat.ToolCommand) string {
	concept := executor.chat.ConceptDirections
	if !concept.Enabled || command.Tool.Name != concept.SketchTool || concept.MaxCount <= 0 {
		return ""
	}
	limit := concept.MaxCount
	quantity := concept.Quantity
	if executor.choices != nil && strings.TrimSpace(quantity.Kind) != "" {
		pageSize := executor.chat.Choice.ListLimit
		if pageSize <= 0 {
			pageSize = 1
		}
		if choices, err := executor.choices.ListChoices(ctx, command.OwnerID, command.SessionID, pageSize); err == nil {
			if chat.ConceptQuantityPending(choices, quantity, command.AssistantMessageID) {
				return quantity.SketchRefusal
			}
		}
		if chosen, ok := chat.SelectedConceptQuantity(ctx, executor.choices, concept, executor.chat.Roles.User,
			pageSize, command.OwnerID, command.SessionID, command.History); ok {
			limit = chosen
		}
	}
	used := 0
	for _, call := range command.EarlierCalls {
		if call.Name == concept.SketchTool && !executor.refusedBeforePreparation(ctx, command, call) {
			used++
		}
	}
	if used < limit {
		return ""
	}
	if strings.TrimSpace(concept.LimitReached) == "" {
		return "concept sketch limit reached"
	}
	return strings.ReplaceAll(concept.LimitReached, "{maximum}", strconv.Itoa(limit))
}

// refusedBeforePreparation reports whether an earlier call of the reply was
// refused before anything was prepared for it (#1447): it drew nothing and
// charged nothing, so the Agent may draw that sketch again on another model. A
// step the person declined was prepared, and one that cannot be read counts.
func (executor *Executor) refusedBeforePreparation(ctx context.Context, command chat.ToolCommand, call chat.ToolCall) bool {
	if call.TaskID != "" || !executor.UsesExecutionGrants() {
		return false
	}
	_, err := executor.operations.LoadAgentOperation(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID, call.ID)
	return errors.Is(err, ErrOperationNotFound)
}

// conceptSketchParameterValues returns the cheap parameter values the Schema
// declares for this sketch's Offering (#242). A sketch value may fix a
// parameter only the person can set (adjustment_policy "user", #360), but a
// backend-fixed parameter is never overridden; an Offering the table does not
// name, or a parameter it does not declare, is used as is. A null override
// omits the parameter (the Seedream sketch declares no max_images).
func (executor *Executor) conceptSketchParameterValues(command chat.ToolCommand, offering generation.Offering) map[string]json.RawMessage {
	concept := executor.chat.ConceptDirections
	if !concept.Enabled || command.Tool.Name != concept.SketchTool {
		return nil
	}
	overrides := concept.ParameterOverrides[string(offering.ID)]
	if len(overrides) == 0 {
		return nil
	}
	values := make(map[string]json.RawMessage, len(overrides))
	for name, value := range overrides {
		for _, parameter := range offering.Parameters {
			if parameter.Name != name {
				continue
			}
			if offering.OverrideParameterAllowed(parameter) {
				values[name] = value
			}
			break
		}
	}
	return values
}

// isNullParameter reports a Schema override that omits a parameter instead of
// fixing a value.
func isNullParameter(raw json.RawMessage) bool {
	return strings.TrimSpace(string(raw)) == "null"
}
