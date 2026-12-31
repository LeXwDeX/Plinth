package generationtool

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// handlePolicy is the attachment handle syntax from chat.context.
func (executor *Executor) handlePolicy() chat.HandlePolicy {
	return chat.NewHandlePolicy(executor.chat.Context)
}

// handleTokens reads the handles a tool call named. The same argument may
// carry one string or a list.
func (executor *Executor) handleTokens(command chat.ToolCommand, arguments map[string]json.RawMessage, argument string) ([]string, error) {
	raw, present := arguments[argument]
	if !present || argument == "" {
		return nil, nil
	}
	var tokens []string
	if err := json.Unmarshal(raw, &tokens); err != nil {
		var single string
		if json.Unmarshal(raw, &single) != nil {
			return nil, &referenceRefusal{message: executor.localized(command, executor.chat.Presentation.Messages.InvalidReferenceIndices)}
		}
		tokens = []string{single}
	}
	cleaned := tokens[:0]
	for _, token := range tokens {
		if strings.TrimSpace(token) != "" {
			cleaned = append(cleaned, strings.TrimSpace(token))
		}
	}
	return cleaned, nil
}

// referenceRefusal is a reference the Agent named that cannot be used: a
// handle that names nothing here or an object of the wrong kind, an index out
// of range, a malformed list. Nothing was submitted; the Agent reads the
// Schema's wording and can call again (#25), so it is a refusal, not a failed
// generation.
type referenceRefusal struct {
	message string
}

func (refusal *referenceRefusal) Error() string { return refusal.message }

// refuseReference answers a call whose reference was refused; ok is false
// for any other error.
func (executor *Executor) refuseReference(command chat.ToolCommand, err error) (chat.ToolResult, bool) {
	var refusal *referenceRefusal
	if !errors.As(err, &refusal) {
		return chat.ToolResult{}, false
	}
	result, _ := executor.rejectBecause(command, refusal.message, err)
	return result, true
}

// handleFailure turns a handle refusal into the Schema's wording; any other
// error is returned unchanged.
func (executor *Executor) handleFailure(command chat.ToolCommand, err error) error {
	var unknown *chat.UnknownHandleError
	if !errors.As(err, &unknown) {
		return err
	}
	template := executor.localized(command, chat.HandleRefusalTemplate(executor.chat.Context, unknown.Handle, unknown.Reason))
	return &referenceRefusal{message: strings.ReplaceAll(template, "{handle}", unknown.Handle)}
}

// resolveImageHandles maps image handles (and the selection alias) to the
// picture URLs of the session's attachments. The history and selection come
// from the server, so a handle cannot name another owner's or session's
// object; the URLs are resolved to owned assets later like any reference.
func (executor *Executor) resolveImageHandles(command chat.ToolCommand, tokens []string) ([]string, error) {
	if len(tokens) == 0 {
		return nil, nil
	}
	urls := make([]string, 0, len(tokens))
	seen := make(map[string]bool, len(tokens))
	add := func(url string) {
		if url == "" || seen[url] {
			return
		}
		seen[url] = true
		urls = append(urls, url)
	}
	// A project handle is resolved from the frozen project snapshot first. A
	// token that starts with the declared prefix but names no project asset is
	// refused with the project copy; it never falls back to a session handle of
	// the same spelling (#240).
	for _, token := range tokens {
		// A board handle is resolved from the board snapshot frozen with the
		// turn (#709) and is an ordinary reference: no board size, layout or
		// mask comes with it. A token with the prefix that names no readable
		// layer is refused with the board copy.
		canvasPicture, canvasToken, canvasErr := chat.ResolveCanvasHandle(executor.chat.CanvasLayers, command.Options, token)
		if canvasToken {
			if canvasErr != nil {
				return nil, &referenceRefusal{message: executor.localized(command, canvasErr.Error())}
			}
			add(canvasPicture.URL)
			continue
		}
		projectURLs, projectToken, valid := executor.projectHandleURLs(command, token)
		if projectToken {
			if !valid {
				return nil, executor.projectHandleFailure(command, token)
			}
			for _, url := range projectURLs {
				add(url)
			}
			continue
		}
		resolved, err := executor.handlePolicy().ResolveHandles(
			command.ReferenceHistory(), command.Options.Selection, []string{token}, chat.AttachmentKindImage)
		if err != nil {
			return nil, executor.handleFailure(command, err)
		}
		for _, item := range resolved {
			add(item.URL)
		}
	}
	if len(urls) == 0 && len(tokens) > 0 {
		return nil, executor.handleFailure(command, &chat.UnknownHandleError{Handle: tokens[0], Reason: "unknown"})
	}
	return urls, nil
}

// selectedImageURLs are the pictures of the images selected on the workspace.
func selectedImageURLs(command chat.ToolCommand) []string {
	var urls []string
	for _, attachment := range command.Options.Selection {
		if attachment.Kind == chat.AttachmentKindImage && attachment.URL != "" {
			urls = append(urls, attachment.URL)
		}
	}
	return urls
}

// selectedModelTask is the Task of the 3D model selected on the workspace.
func selectedModelTask(command chat.ToolCommand) (taskID, assetID string) {
	for _, attachment := range command.Options.Selection {
		if attachment.Kind == chat.AttachmentKindModel && attachment.TaskID != "" {
			return attachment.TaskID, attachment.AssetID
		}
	}
	return "", ""
}

// modelsNamedIn are the session's 3D models whose handle the text writes, one
// entry per Task in the order written (#1461).
func modelsNamedIn(command chat.ToolCommand, text string) []chat.Attachment {
	type written struct {
		model chat.Attachment
		at    int
	}
	text = strings.ToLower(text)
	var found []written
	seen := map[string]bool{}
	for _, message := range command.ReferenceHistory() {
		for _, attachment := range message.Attachments {
			handle := strings.ToLower(attachment.Handle)
			if attachment.Kind != chat.AttachmentKindModel || handle == "" || attachment.TaskID == "" ||
				seen[attachment.TaskID] || !mentions(text, handle) {
				continue
			}
			seen[attachment.TaskID] = true
			found = append(found, written{attachment, strings.Index(text, handle)})
		}
	}
	sort.SliceStable(found, func(left, right int) bool { return found[left].at < found[right].at })
	models := make([]chat.Attachment, 0, len(found))
	for _, item := range found {
		models = append(models, item.model)
	}
	return models
}

// mentionedModels are the 3D models the person named in their latest message
// (#1461). A text the service wrote itself names none. asked are the ones of
// the message a choice card was opened on, when this turn answers that card
// (of any kind: ChoiceScope is set for direction cards only) and the answer
// names none itself.
func (executor *Executor) mentionedModels(ctx context.Context, command chat.ToolCommand) (named, asked []chat.Attachment) {
	latest := executor.latestUserIndex(command.History, len(command.History))
	if latest < 0 || command.Options.PlanContinuation != "" || command.History[latest].ServerGenerated {
		return nil, nil
	}
	named = modelsNamedIn(command, command.History[latest].Content)
	// An answer that names a model that cannot be used leaves the one named before
	// the card: it is no yes to it.
	if len(named) == 0 && len(command.Options.UnavailableModels) == 0 && executor.answersCard(ctx, command) {
		if earlier := executor.latestUserIndex(command.History, latest); earlier >= 0 && !command.History[earlier].ServerGenerated {
			asked = modelsNamedIn(command, command.History[earlier].Content)
		}
	}
	return named, asked
}

// unnamedModelSource is the model a call that names no source works on: the one
// model the person named with its handle, else the model selected on the
// workspace. Several named models, or one that cannot be used, leave the call
// without a source: the Agent has to name it (#1461). So does one part of a
// split model (@model2#3): its handle alone would mean the whole model.
func (executor *Executor) unnamedModelSource(ctx context.Context, command chat.ToolCommand) (taskID, assetID string) {
	named, asked := executor.mentionedModels(ctx, command)
	if len(named) == 0 {
		named = asked
	}
	switch {
	case len(named) > 1 || len(command.Options.UnavailableModels) > 0:
		return "", ""
	case len(named) == 1:
		if executor.namesPartOf(ctx, command, named[0]) {
			return "", ""
		}
		return named[0].TaskID, ""
	}
	return selectedModelTask(command)
}

// namesPartOf reports whether the person's latest message, or the one before
// it when a card's answer goes on with that one, writes a part of the model.
func (executor *Executor) namesPartOf(ctx context.Context, command chat.ToolCommand, model chat.Attachment) bool {
	handle := model.Handle
	latest := executor.latestUserIndex(command.History, len(command.History))
	for user := latest; user >= 0; user = executor.latestUserIndex(command.History, user) {
		text := strings.ToLower(command.History[user].Content)
		if !mentions(text, strings.ToLower(handle)) {
			if user != latest {
				return false
			}
			continue
		}
		parts, _ := writtenParts(text, handle)
		// "@model2 #2 号配色" is no part of a model without parts (#1466).
		return len(parts) > 0 && (strings.Contains(text, strings.ToLower(handle)+"#") || executor.modelHasParts(ctx, command, model.TaskID))
	}
	return false
}

// cardArguments are the call's arguments as a card keeps them. A call that
// named no source ran on the model the person's message named; the answer comes
// with another message, so the card has to say which model that was (#1461).
func (executor *Executor) cardArguments(ctx context.Context, command chat.ToolCommand, source generation.Task) json.RawMessage {
	processing := command.Tool.Processing
	var arguments map[string]json.RawMessage
	if processing.SourceTaskArgument == "" || json.Unmarshal(command.Call.Arguments, &arguments) != nil ||
		rawString(arguments[processing.SourceTaskArgument]) != "" || rawString(arguments[processing.SourceAssetArgument]) != "" {
		return command.Call.Arguments
	}
	named, asked := executor.mentionedModels(ctx, command)
	if !slices.ContainsFunc(append(slices.Clone(named), asked...), func(model chat.Attachment) bool { return model.TaskID == string(source.ID) }) {
		return command.Call.Arguments
	}
	return withArguments(command.Call.Arguments, func(values map[string]any) {
		values[processing.SourceTaskArgument] = handleOf(command, source.ID)
	})
}
