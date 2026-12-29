package generationtool

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1463: two paid 3D calls the source check of processing steps (#1462) never
// sees. The Agent makes a new model although the person asked for a step on an
// existing one, or it sends a picture the person did not mean. Like #753 the
// call goes back to the Agent once and the person sees nothing of it; the same
// call in a later round runs. Everything read here is stored with the turn, so
// a replay after a restart decides the same.
func (executor *Executor) objectCorrection(ctx context.Context, command chat.ToolCommand) (chat.ToolResult, bool) {
	latest := executor.latestUserIndex(command.History, len(command.History))
	options := command.Options
	if latest < 0 || command.History[latest].ServerGenerated || options.PlanContinuation != "" || options.InputSource != "" ||
		options.Multiview != nil || executor.answersCard(ctx, command) {
		return chat.ToolResult{}, false
	}
	text := executor.objectMismatch(ctx, command, latest)
	if text == "" {
		return chat.ToolResult{}, false
	}
	round := chat.ToolCallRound(command.Call.ID)
	if limit := executor.chat.Agent.MaxToolRoundsPerTurn; limit > 0 && round+1 >= limit {
		// Handed back this late, the step would not run in this reply at all.
		return chat.ToolResult{}, false
	}
	for _, call := range command.EarlierCalls {
		if chat.ToolCallRound(call.ID) < round && executor.mismatchedBefore(ctx, command, call, latest) {
			return chat.ToolResult{}, false
		}
	}
	executor.logger.Info("agent tool call handed back: not the object or step the person asked for",
		"session_id", command.SessionID, "assistant_message_id", command.AssistantMessageID,
		"call_id", command.Call.ID, "tool", command.Tool.Name)
	return chat.ToolResult{Error: text, NoSubmission: true, NotFailure: true}, true
}

func (executor *Executor) mismatchedBefore(ctx context.Context, command chat.ToolCommand, call chat.ToolCall, latest int) bool {
	for _, tool := range executor.chat.Tools {
		if tool.Name == call.Name {
			command.Tool = tool
			command.Call.ID, command.Call.Name, command.Call.Arguments = call.ID, call.Name, call.Arguments
			return executor.objectMismatch(ctx, command, latest) != ""
		}
	}
	return false
}

// objectMismatch is the correction a call needs; "" when it fits.
func (executor *Executor) objectMismatch(ctx context.Context, command chat.ToolCommand, latest int) string {
	if text := executor.rebuildInsteadOfStep(ctx, command, latest); text != "" {
		return text
	}
	return executor.otherPicture(command, latest)
}

// rebuildInsteadOfStep: a selected or named model, words that ask for a step
// on it, none that ask for a new one, and a call that builds from scratch.
func (executor *Executor) rebuildInsteadOfStep(ctx context.Context, command chat.ToolCommand, latest int) string {
	schema := executor.chat.Processing
	if schema.RebuildCorrection == "" || command.Tool.Processing != nil ||
		(command.Tool.Capability != generation.TextTo3D && command.Tool.Capability != generation.ImageTo3D) {
		return ""
	}
	model := ""
	if named, _ := executor.mentionedModels(ctx, command); len(named) > 0 {
		model = named[0].Handle
	} else if task, _ := selectedModelTask(command); task != "" {
		model = handleOf(command, generation.TaskID(task))
	}
	text := strings.ToLower(command.History[latest].Content)
	if model == "" || executor.asksForNewModel(ctx, command) ||
		!slices.ContainsFunc(schema.ModelStepWords, func(word string) bool { return strings.Contains(text, strings.ToLower(word)) }) {
		return ""
	}
	return executor.fillText(command, schema.RebuildCorrection, "{model}", model)
}

// otherPicture: the person named pictures (else selected some, else attached
// them) and a paid 3D call sends none of those. A picture this reply made, such
// as a cleaned-up copy, and a three-view group are the Agent's own work on them.
func (executor *Executor) otherPicture(command chat.ToolCommand, latest int) string {
	template := executor.chat.Processing.PictureCorrection
	if template == "" || len(command.Options.ReferenceImageIndices) > 0 {
		return ""
	}
	var arguments map[string]json.RawMessage
	if json.Unmarshal(command.Call.Arguments, &arguments) != nil {
		return ""
	}
	var used []string
	var err error
	switch processing := command.Tool.Processing; {
	case processing != nil:
		if processing.ReferenceArgument == "" {
			return ""
		}
		used, err = executor.selectReferencesBy(command, arguments, processing.ReferenceArgument)
	case command.Tool.Capability == generation.ImageTo3D || command.Tool.Capability == "image-to-splat":
		if executor.isMultiviewTool(command) && rawString(arguments[executor.chat.ThreeView.Multiview.GroupArgument]) != "" {
			return ""
		}
		used, err = executor.callReferences(command, arguments)
	default:
		return ""
	}
	if err != nil || len(used) == 0 {
		return "" // The ordinary path refuses pictures that do not resolve.
	}
	wanted, handles := executor.personPictures(command, latest)
	if len(wanted) == 0 {
		return ""
	}
	made := slices.Clone(command.Turn.ImageURLs)
	for _, attachment := range command.Turn.Attachments {
		made = append(made, attachment.URL)
	}
	if slices.ContainsFunc(used, func(url string) bool { return slices.Contains(wanted, url) || slices.Contains(made, url) }) {
		return ""
	}
	return executor.fillText(command, template, "{pictures}", strings.Join(handles, ", "))
}

// personPictures are the addresses of the pictures the person meant and how to
// name them. A handle that names no usable picture settles nothing.
func (executor *Executor) personPictures(command chat.ToolCommand, latest int) (urls, handles []string) {
	policy := executor.handlePolicy()
	message := command.History[latest]
	pictures := policy
	pictures.Prefixes = maps.Clone(policy.Prefixes)
	delete(pictures.Prefixes, chat.AttachmentKindModel)
	if executor.chat.CanvasLayers.HandlePrefix != "" && strings.Contains(strings.ToLower(message.Content), strings.ToLower(executor.chat.CanvasLayers.HandlePrefix)) {
		return nil, nil // A board picture was named; the board tools settle it.
	}
	add := func(token string) {
		resolved, err := policy.ResolveHandles(command.ReferenceHistory(), command.Options.Selection, []string{token}, chat.AttachmentKindImage)
		if err != nil {
			return
		}
		for _, item := range resolved {
			if item.URL != "" {
				urls, handles = append(urls, item.URL), append(handles, token)
			}
		}
	}
	if pictures.NamesHandle(message.Content) {
		for _, token := range handleTokenPattern.FindAllString(message.Content, -1) {
			if _, _, ok := pictures.Parse(token); ok {
				add(strings.ToLower(token))
			}
		}
		return urls, handles
	}
	for _, attachment := range command.Options.Selection {
		if attachment.Kind != chat.AttachmentKindImage {
			continue
		}
		if attachment.URL != "" {
			urls = append(urls, attachment.URL)
		}
		if attachment.Handle != "" {
			add(attachment.Handle)
		}
	}
	urls = append(urls, message.ImageURLs...)
	for _, attachment := range message.Attachments {
		if attachment.Kind == chat.AttachmentKindImage && attachment.Handle != "" {
			handles = append(handles, attachment.Handle)
		}
	}
	slices.Sort(handles)
	handles = slices.Compact(handles)
	if len(handles) == 0 {
		return nil, nil
	}
	return urls, handles
}
