package generationtool

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1466: a part of a split model (@model2#3) is not the whole model. A question
// about a part names the part, its answer settles that part only, and a call on
// the whole model (or another part) goes back to the Agent once.

// callPart is the number of the part a call names on source: written after the
// handle, or the file of a split result it names. 0 is the whole model.
func (executor *Executor) callPart(command chat.ToolCommand, arguments map[string]json.RawMessage, source generation.Task) int {
	processing := command.Tool.Processing
	if _, _, part, ok := executor.partToken(rawString(arguments[processing.SourceTaskArgument])); ok {
		return part
	}
	return assetPart(source, rawString(arguments[processing.SourceAssetArgument]))
}

// assetPart is the number of the part a file of a split result is; 0 for a
// file of any other model.
func assetPart(source generation.Task, id string) int {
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

// madeFromPart is the part of parent a processing result was made from, read
// from its frozen input like parentModel; 0 is the whole model.
func madeFromPart(task, parent generation.Task) int {
	var input map[string]json.RawMessage
	if json.Unmarshal(task.Input, &input) != nil {
		return 0
	}
	for _, parameter := range task.Offering.Parameters {
		if role, isSource := schema.SourceParameterRole(parameter); isSource && role == schema.SemanticSourceAsset {
			if part := assetPart(parent, rawString(input[parameter.Name])); part > 0 {
				return part
			}
		}
	}
	return 0
}

// SourceHandle names the source a processing Task really worked on, read from
// its frozen input: the model's handle, with the number of the part if one.
func SourceHandle(handle string, task, source generation.Task) string {
	return partName(handle, madeFromPart(task, source))
}

// stepPart is the part of parent that a step of this reply worked on: the one its
// call names, else the one in the Task's frozen input. The file bound for a
// whole split model is its first part's, so the input alone would say part 1.
func (executor *Executor) stepPart(command chat.ToolCommand, task, parent generation.Task) int {
	for _, call := range command.Turn.ToolCalls {
		if call.TaskID != string(task.ID) {
			continue
		}
		for _, tool := range executor.chat.Tools {
			var arguments map[string]json.RawMessage
			if tool.Name != call.Name || tool.Processing == nil || json.Unmarshal(call.Arguments, &arguments) != nil {
				continue
			}
			command.Tool = tool
			if executor.callNames(command, arguments, parent) {
				return executor.callPart(command, arguments, parent)
			}
		}
	}
	return madeFromPart(task, parent)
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

// partToken splits a source token that names a part: @model2#3, or <task id>#3
// for a model without a handle, which is how partName writes it.
func (executor *Executor) partToken(token string) (whole, kind string, part int, ok bool) {
	policy := executor.handlePolicy()
	if kind, number, part, ok := policy.ParsePart(token); ok {
		return policy.Format(kind, number), kind, part, true
	}
	whole, digits, found := strings.Cut(strings.TrimSpace(token), "#")
	part, err := strconv.Atoi(digits)
	if !found || whole == "" || strings.HasPrefix(whole, "@") || err != nil || part < 1 || strconv.Itoa(part) != digits {
		return "", "", 0, false
	}
	return whole, chat.AttachmentKindModel, part, true
}

// wholeHandle is a source token without the number of the part.
func (executor *Executor) wholeHandle(token string) string {
	if whole, _, _, ok := executor.partToken(token); ok {
		return whole
	}
	return token
}

// partFile is the saved file of a part of a split model; "" for the whole.
func partFile(source generation.Task, part int) generation.AssetID {
	for _, asset := range source.Assets {
		if part > 0 && asset.Role == modelRole && asset.Ordinal == part && asset.StorageKey != "" {
			return asset.ID
		}
	}
	return ""
}

// partName writes a part of a model as the Agent names it.
func partName(handle string, part int) string {
	if part == 0 {
		return handle
	}
	return handle + "#" + strconv.Itoa(part)
}

// calledHandle is how the conversation names what a call works on: the model,
// or its part when the call names one.
func (executor *Executor) calledHandle(command chat.ToolCommand, source generation.Task) string {
	handle := handleOf(command, source.ID)
	var arguments map[string]json.RawMessage
	if command.Tool.Processing == nil || json.Unmarshal(command.Call.Arguments, &arguments) != nil || !executor.callNames(command, arguments, source) {
		return handle
	}
	return partName(handle, executor.callPart(command, arguments, source))
}

// refusedParts are the parts of the model (0 the whole) the calls of this tool
// named in the reply before the person's latest message, submitting nothing. A
// call without a source is about what the message before that reply names. A
// call on the whole model that a later round replaced with one on a part was
// handed back to the Agent: nobody asked the person about it. Nor about one
// outside the only parts that message writes: the parts it writes stay meant.
func (executor *Executor) refusedParts(command chat.ToolCommand, latest int, source generation.Task) []int {
	var parts []int
	user := executor.latestUserIndex(command.History, latest)
	var written []int
	whole := false
	if user >= 0 {
		written, whole = partsWritten(source, command.History[user].Content, handleOf(command, source.ID))
	}
	for _, message := range command.History[user+1 : latest] {
		wholeRound, partRound := -1, -1
		for at, call := range message.ToolCalls {
			var arguments map[string]json.RawMessage
			if call.TaskID != "" || call.Name != command.Tool.Name || executor.ranLater(command, message.ToolCalls, at, source) ||
				json.Unmarshal(call.Arguments, &arguments) != nil {
				continue
			}
			if executor.callNames(command, arguments, source) {
				part := executor.callPart(command, arguments, source)
				if len(written) > 0 && !whole && !slices.Contains(written, part) {
					parts = append(parts, written...)
				} else if part > 0 {
					parts, partRound = append(parts, part), max(partRound, chat.ToolCallRound(call.ID))
				} else {
					wholeRound = max(wholeRound, chat.ToolCallRound(call.ID))
				}
				continue
			}
			processing := command.Tool.Processing
			if user < 0 || rawString(arguments[processing.SourceTaskArgument]) != "" || rawString(arguments[processing.SourceAssetArgument]) != "" {
				continue
			}
			before := modelsNamedIn(command, command.History[user].Content)
			if len(before) != 1 || before[0].TaskID != string(source.ID) {
				continue
			}
			if parts = append(parts, written...); whole {
				parts = append(parts, 0)
			}
		}
		if wholeRound >= 0 && wholeRound >= partRound {
			parts = append(parts, 0)
		}
	}
	return parts
}

// offeredParts are the parts of the model (0 the whole) that the reply before
// the person's latest message writes in its text or on a card, after a call of
// this tool that submitted nothing: a call without a source is refused, and the
// Agent asks about a part in its own words.
func (executor *Executor) offeredParts(command chat.ToolCommand, latest int, source generation.Task) []int {
	var parts []int
	refused, handle := false, handleOf(command, source.ID)
	add := func(text string) {
		written, whole := partsWritten(source, text, handle)
		if parts = append(parts, written...); whole {
			parts = append(parts, 0)
		}
	}
	for _, message := range command.History[executor.latestUserIndex(command.History, latest)+1 : latest] {
		add(message.Content)
		for at, call := range message.ToolCalls {
			if call.TaskID != "" || executor.ranLater(command, message.ToolCalls, at, source) {
				continue
			}
			refused = refused || call.Name == command.Tool.Name
			add(string(call.Arguments))
		}
	}
	if !refused {
		return nil
	}
	return parts
}

// hasParts reports a model saved as several parts: a split result, or more than
// one model file in the same format (other formats of one model are no parts).
func hasParts(source generation.Task) bool {
	saved := map[string]bool{}
	for _, asset := range source.Assets {
		if asset.Role == "parts_manifest" || asset.Role == modelRole && asset.StorageKey != "" && saved[asset.Variant] {
			return true
		}
		saved[asset.Variant] = saved[asset.Variant] || asset.Role == modelRole && asset.StorageKey != ""
	}
	return false
}

// modelHasParts is hasParts of a Task by its ID; false when it cannot be read.
func (executor *Executor) modelHasParts(ctx context.Context, command chat.ToolCommand, id string) bool {
	task, err := executor.gateway.Get(ctx, generation.OwnerID(command.OwnerID), generation.TaskID(id))
	return err == nil && hasParts(task)
}

// partsWritten is writtenParts for a known model: "#2" after a model without
// parts is something else ("@model2 #2 号配色"), so the text names the model.
func partsWritten(source generation.Task, text, handle string) (parts []int, whole bool) {
	parts, whole = writtenParts(text, handle)
	if len(parts) > 0 && !hasParts(source) {
		return nil, true
	}
	return parts, whole
}

// writtenPart reads the number of a part at the start of a lower-case text.
// After a space or a separator a "#" may start something else: a colour
// (#8b4513, #336699) or a tag (#3d) is no part.
func writtenPart(text string, apart bool) (part int, rest string, ok bool) {
	number, found := strings.CutPrefix(text, "#")
	if !found {
		number, found = strings.CutPrefix(text, "＃")
	}
	rest = strings.TrimLeft(number, "0123456789")
	digits := number[:len(number)-len(rest)]
	part, err := strconv.Atoi(digits)
	if !found || err != nil || part < 1 {
		return 0, text, false
	}
	if apart && (len(digits) > 2 || rest != "" && (rest[0] == '_' || rest[0] >= 'a' && rest[0] <= 'z')) {
		return 0, text, false
	}
	return part, rest, true
}

// writtenParts are the parts of the model a text names; whole reports that it
// also names the model itself. "@model2#1 和 #3" names two parts.
func writtenParts(text, handle string) (parts []int, whole bool) {
	if handle == "" {
		return nil, false
	}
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
		// The composer writes a space after a picked model ("@model2 #3"), and a
		// Chinese keyboard may write a full-width sign.
		near := strings.TrimLeft(after, " \u00a0\u3000")
		part, tail, isPart := writtenPart(near, near != after)
		whole = whole || !isPart
		for isPart {
			parts, rest = append(parts, part), tail
			next := strings.TrimLeft(tail, " \u00a0\u3000,，、/&+和与及跟以还有")
			next = strings.TrimLeft(strings.TrimPrefix(next, "and "), " ")
			part, tail, isPart = writtenPart(next, true)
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
	meant, whole := partsWritten(source, text, handle)
	if len(meant) == 0 && !whole && len(modelsNamedIn(command, text)) == 0 && len(command.Options.UnavailableModels) == 0 {
		labels := executor.versionLabels(ctx, command.OwnerID, command.SessionID)
		// A part may be written after the version too: "3D v2#3", "3Dv2 #3".
		label := labels[source.ID]
		for _, name := range []string{label, strings.Join(strings.Fields(label), "")} {
			if parts, too := partsWritten(source, text, name); len(parts) > 0 {
				meant, whole = append(meant, parts...), whole || too
			}
		}
		if len(meant) > 0 {
			return executor.partCorrection(command, arguments, source, meant, whole)
		}
		if namesVersion(text, label) || namesAnotherVersion(text, source.ID, labels) ||
			executor.pickedOptionNames(ctx, command, source.ID, executor.callPart(command, arguments, source), labels) {
			return "" // They named a model by its version, or picked an option that does.
		}
		// The option they picked may write the part in its description only.
		if meant, _ = partsWritten(source, executor.pickedOptionText(ctx, command), handle); len(meant) == 0 {
			meant = executor.refusedParts(command, latest, source)
		}
		if earlier := executor.latestUserIndex(command.History, latest); len(meant) == 0 && earlier >= 0 && executor.answersCard(ctx, command) {
			meant, whole = partsWritten(source, command.History[earlier].Content, handle)
		}
		if len(meant) == 0 && !whole {
			meant = executor.offeredParts(command, latest, source)
		}
	}
	return executor.partCorrection(command, arguments, source, meant, whole)
}

// partCorrection is the text that hands a call back when it works on none of
// the parts the person meant; "" when it does, or when they meant the whole.
func (executor *Executor) partCorrection(command chat.ToolCommand, arguments map[string]json.RawMessage, source generation.Task,
	meant []int, whole bool) string {
	template, handle := executor.chat.Processing.PartCorrection, handleOf(command, source.ID)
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

// splitSourceQuestion is the text that refuses a paid step on a whole split
// model: a step takes one file of it, so it would work on the first part only
// and be paid as if it were the whole. "" for any other source.
func (executor *Executor) splitSourceQuestion(command chat.ToolCommand, arguments map[string]json.RawMessage, source generation.Task) string {
	template := executor.chat.Processing.SplitSource
	if template == "" || executor.callPart(command, arguments, source) > 0 ||
		!slices.ContainsFunc(source.Assets, func(asset generation.Asset) bool { return asset.Role == "parts_manifest" }) {
		return ""
	}
	var parts []int
	for _, asset := range source.Assets {
		if asset.Role == modelRole && asset.StorageKey != "" {
			parts = append(parts, asset.Ordinal)
		}
	}
	slices.Sort(parts)
	if parts = slices.Compact(parts); len(parts) < 2 {
		return "" // One part is the whole model.
	}
	handle := handleOf(command, source.ID)
	names := partName(handle, parts[0]) + " … " + partName(handle, parts[len(parts)-1])
	return executor.fillText(command, template, "{source}", handle, "{parts}", names)
}

// choosesPart: the person was asked about the whole split model and their
// answer has the number of the part ("3 号").
func choosesPart(answer string, asked []int, part int) bool {
	return part > 0 && slices.Contains(asked, 0) && slices.Contains(strings.FieldsFunc(answer, func(r rune) bool { return r < '0' || r > '9' }), strconv.Itoa(part))
}
