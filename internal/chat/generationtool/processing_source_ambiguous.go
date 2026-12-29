package generationtool

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1462: a paid step must not run on a model the person did not mean. The
// selected or named model is checked by sourceConfirmation; this file covers a
// model made earlier in the same reply and a call with nothing selected or named.

func madeInReply(command chat.ToolCommand, id generation.TaskID) bool {
	return id != "" && slices.ContainsFunc(command.Turn.ToolCalls, func(call chat.ToolCall) bool { return call.TaskID == string(id) })
}

// replyOrigin is the model a chain of this reply's own processing steps
// started from: a step on its result is a step on that model.
func (executor *Executor) replyOrigin(ctx context.Context, command chat.ToolCommand, source generation.Task) generation.Task {
	for steps := 0; steps <= len(command.Turn.ToolCalls) && madeInReply(command, source.ID); steps++ {
		parent, ok := executor.parentModel(ctx, command, source)
		if !ok {
			break
		}
		source = parent
	}
	return source
}

// asksForNewModel reports that the person's own words, or the option they
// picked, ask for a model to be made, so a step may go on with it. A Catalog
// without the words keeps letting every model of the reply through.
func (executor *Executor) asksForNewModel(command chat.ToolCommand) bool {
	words := executor.chat.Processing.NewModelWords
	if len(words) == 0 {
		return true
	}
	latest := executor.latestUserIndex(command.History, len(command.History))
	if latest < 0 {
		return true
	}
	texts := []string{command.History[latest].Content}
	if scope := command.ChoiceScope; scope != nil {
		if scope.Step != nil {
			for _, tool := range executor.chat.Tools {
				if tool.Name == scope.Step.Tool && tool.Processing == nil {
					return true
				}
			}
		}
		if earlier := executor.latestUserIndex(command.History, latest); earlier >= 0 {
			texts = append(texts, command.History[earlier].Content)
		}
	}
	has := func(text string, words []string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(text, strings.ToLower(word)) })
	}
	return slices.ContainsFunc(texts, func(text string) bool {
		text = strings.ToLower(text)
		if has(text, words) {
			return true
		}
		for _, word := range executor.chat.Processing.NewObjectWords {
			for rest := text; ; {
				_, after, found := strings.Cut(rest, strings.ToLower(word))
				if !found {
					break
				}
				clause := after
				if end := strings.IndexAny(after, "，。；、！？,.;!?\n"); end >= 0 {
					clause = after[:end]
				}
				if !has(clause, executor.chat.Processing.StepObjectWords) {
					return true
				}
				rest = after
			}
		}
		return false
	})
}

// ambiguousSource asks which model a paid step should use when the person
// selected and named none and the session has several the step takes.
func (executor *Executor) ambiguousSource(ctx context.Context, command chat.ToolCommand, source, origin generation.Task,
	capability generation.Capability) *sourceQuestion {
	processing := command.Tool.Processing
	template := processing.Messages.SourceChoice
	latest := executor.latestUserIndex(command.History, len(command.History))
	if template == "" || latest < 0 || command.Options.PlanContinuation != "" || command.History[latest].ServerGenerated {
		return nil
	}
	if madeInReply(command, origin.ID) && executor.asksForNewModel(command) {
		return nil
	}
	tasks, err := executor.sessionModelTasks(ctx, command.OwnerID, command.SessionID, executor.chat.Agent.MaxListedModels)
	if err != nil {
		executor.logger.Warn("session models unavailable for the source check", "session_id", command.SessionID, "error", err)
		return nil
	}
	labels := executor.versionLabels(ctx, command.OwnerID, command.SessionID)
	name := func(task generation.Task) string {
		if label := labels[task.ID]; label != "" {
			return handleOf(command, task.ID) + " (" + label + ")"
		}
		return handleOf(command, task.ID)
	}
	listed, others := []string{name(origin)}, 0
	for _, task := range tasks {
		if task.ID == origin.ID || madeInReply(command, task.ID) || len(executor.compatibleOfferings(capability, task, "", processing)) == 0 {
			continue
		}
		listed = append(listed, name(task))
		others++
	}
	if others == 0 || executor.modelNamedOrAnswered(command, latest, origin.ID, labels[origin.ID]) {
		return nil
	}
	view := sourceView(command, executor.modelDelivery, source, "", processing.SourceVariantPreference, labels, executor.localizeText(command))
	return &sourceQuestion{proposed: view, message: executor.fillText(command, template, "{step}", string(capability),
		"{source}", name(origin), "{models}", strings.Join(listed, ", "))}
}

// modelNamedOrAnswered reports that the person wrote the model's version
// label, or answered a question of the previous reply that offered the model
// after a call of this tool submitted nothing. A card's answer also counts
// the message the card was opened on.
func (executor *Executor) modelNamedOrAnswered(command chat.ToolCommand, latest int, id generation.TaskID, label string) bool {
	handle := handleOf(command, id)
	offers := func(text string) bool {
		text = strings.ToLower(text)
		return mentions(text, strings.ToLower(handle)) || (label != "" && mentions(text, strings.ToLower(label)))
	}
	for user := latest; user >= 0; {
		if offers(command.History[user].Content) {
			return true
		}
		previous := executor.latestUserIndex(command.History, user)
		refused, offered := false, false
		for _, message := range command.History[previous+1 : user] {
			offered = offered || offers(message.Content)
			for _, call := range message.ToolCalls {
				if call.TaskID != "" {
					continue
				}
				// The refused call named the model, or a choice card offered it.
				refused = refused || call.Name == command.Tool.Name
				offered = offered || offers(string(call.Arguments))
			}
		}
		if refused && offered {
			return true
		}
		if command.ChoiceScope == nil || user != latest {
			return false
		}
		user = previous
	}
	return false
}

// attachSourceModel says in the result which model a processing step or plan
// really used, read from the frozen Task and not from the call's arguments.
func (executor *Executor) attachSourceModel(ctx context.Context, command chat.ToolCommand, result *chat.ToolResult) {
	if command.Tool.Processing == nil || result.AgentContent == "" {
		return
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal([]byte(result.AgentContent), &payload) != nil || payload == nil {
		return
	}
	var source generation.Task
	owner := generation.OwnerID(command.OwnerID)
	if result.TaskID != "" {
		task, err := executor.gateway.Get(ctx, owner, generation.TaskID(result.TaskID))
		if err != nil {
			return
		}
		parent, ok := executor.parentModel(ctx, command, task)
		if !ok {
			return
		}
		source = parent
	} else if planned := rawString(payload["source_task_id"]); planned != "" {
		task, err := executor.gateway.Get(ctx, owner, generation.TaskID(planned))
		if err != nil || !executor.taskInSession(ctx, command.OwnerID, command.SessionID, task) {
			return
		}
		source = task
	} else {
		return
	}
	view := sourceView(command, executor.modelDelivery, source, "", command.Tool.Processing.SourceVariantPreference,
		executor.versionLabels(ctx, command.OwnerID, command.SessionID), executor.localizeText(command))
	encoded, err := json.Marshal(view)
	if err != nil {
		return
	}
	payload["source_model"] = encoded
	if content, err := json.Marshal(payload); err == nil {
		result.AgentContent = string(content)
	}
}
