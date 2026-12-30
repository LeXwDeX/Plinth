package generationtool

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1466: a part of a split model (@model2#3) is not the whole model. A question
// about a part names the part, its answer settles that part only, and a call on
// the whole model (or another part) goes back to the Agent once.

// callPart is the number of the part a call names on source: written after the
// handle, or the file of a split result it names. 0 is the whole model.
func (executor *Executor) callPart(command chat.ToolCommand, arguments map[string]json.RawMessage, source generation.Task) int {
	processing := command.Tool.Processing
	if _, _, part, ok := executor.handlePolicy().ParsePart(rawString(arguments[processing.SourceTaskArgument])); ok {
		return part
	}
	id := rawString(arguments[processing.SourceAssetArgument])
	if id == "" || !slices.ContainsFunc(source.Assets, func(asset generation.Asset) bool { return asset.Role == "parts_manifest" }) {
		return 0
	}
	for _, asset := range source.Assets {
		if string(asset.ID) == id && asset.Role == modelRole {
			return asset.Ordinal
		}
	}
	return 0
}

// callNames reports that a call's arguments name the model, a part or a file of it.
func (executor *Executor) callNames(command chat.ToolCommand, arguments map[string]json.RawMessage, source generation.Task) bool {
	processing := command.Tool.Processing
	token := executor.wholeHandle(rawString(arguments[processing.SourceTaskArgument]))
	if token == "" {
		id := rawString(arguments[processing.SourceAssetArgument])
		return id != "" && slices.ContainsFunc(source.Assets, func(asset generation.Asset) bool { return string(asset.ID) == id })
	}
	if token == string(source.ID) {
		return true
	}
	for _, message := range command.ReferenceHistory() {
		for _, attachment := range message.Attachments {
			if attachment.Kind == chat.AttachmentKindModel && attachment.TaskID == string(source.ID) && strings.EqualFold(attachment.Handle, token) {
				return true
			}
		}
	}
	return false
}

// wholeHandle is a source token without the number of the part.
func (executor *Executor) wholeHandle(token string) string {
	policy := executor.handlePolicy()
	if kind, number, _, ok := policy.ParsePart(token); ok {
		return policy.Format(kind, number)
	}
	return token
}

// partName writes a part of a model as the Agent names it.
func partName(handle string, part int) string {
	if part == 0 {
		return handle
	}
	return handle + "#" + strconv.Itoa(part)
}

// refusedParts are the parts of the model (0 the whole) the calls of this tool
// named in the reply before the person's latest message, submitting nothing.
func (executor *Executor) refusedParts(command chat.ToolCommand, latest int, source generation.Task) []int {
	var parts []int
	for _, message := range command.History[executor.latestUserIndex(command.History, latest)+1 : latest] {
		for at, call := range message.ToolCalls {
			var arguments map[string]json.RawMessage
			if call.TaskID != "" || call.Name != command.Tool.Name || ranLater(command, message.ToolCalls, at) ||
				json.Unmarshal(call.Arguments, &arguments) != nil || !executor.callNames(command, arguments, source) {
				continue
			}
			parts = append(parts, executor.callPart(command, arguments, source))
		}
	}
	return parts
}

// writtenParts are the parts of the model a text names; whole reports that it
// also names the model itself.
func writtenParts(text, handle string) (parts []int, whole bool) {
	rest, handle := strings.ToLower(text), strings.ToLower(handle)
	for {
		_, after, found := strings.Cut(rest, handle)
		if !found {
			return parts, whole
		}
		rest = after
		if after != "" && after[0] >= '0' && after[0] <= '9' {
			continue // Another model: @model12 is not @model1.
		}
		number, isPart := strings.CutPrefix(after, "#")
		digits := number[:len(number)-len(strings.TrimLeft(number, "0123456789"))]
		if part, err := strconv.Atoi(digits); isPart && err == nil && part > 0 {
			parts = append(parts, part)
		} else {
			whole = true
		}
	}
}

// otherPart: the person named parts of a model, or answered a question about
// one, and the call runs on the whole model or on another part of it.
func (executor *Executor) otherPart(ctx context.Context, command chat.ToolCommand, latest int) string {
	template := executor.chat.Processing.PartCorrection
	if template == "" || command.Tool.Processing == nil {
		return ""
	}
	var arguments map[string]json.RawMessage
	processing := command.Tool.Processing
	if json.Unmarshal(command.Call.Arguments, &arguments) != nil ||
		rawString(arguments[processing.SourceTaskArgument]) == "" && rawString(arguments[processing.SourceAssetArgument]) == "" {
		return ""
	}
	source, _, rejection, err := executor.resolveProcessingSource(ctx, command, arguments)
	if err != nil || rejection != nil {
		return "" // The ordinary path refuses a source that does not resolve.
	}
	handle := handleOf(command, source.ID)
	text := command.History[latest].Content
	meant, whole := writtenParts(text, handle)
	if len(meant) == 0 && !whole && len(modelsNamedIn(command, text)) == 0 && len(command.Options.UnavailableModels) == 0 {
		meant = executor.refusedParts(command, latest, source)
	}
	if whole || len(meant) == 0 || slices.Contains(meant, 0) || slices.Contains(meant, executor.callPart(command, arguments, source)) {
		return ""
	}
	slices.Sort(meant)
	names := make([]string, 0, len(meant))
	for _, part := range slices.Compact(meant) {
		names = append(names, partName(handle, part))
	}
	return executor.fillText(command, template, "{parts}", strings.Join(names, ", "),
		"{source}", partName(handle, executor.callPart(command, arguments, source)))
}
