package generationtool

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness/resolve"
	"github.com/LeXwDeX/Plinth/internal/processing"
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
	if part := assetPart(source, rawString(arguments[processing.SourceAssetArgument])); part > 0 {
		return part
	}
	return executor.selectedPart(command, arguments, source)
}

// selectedPart is the part the selection stands for in a call that names no
// source of its own. The page selects a split model with its first file, so that
// file means the whole model; only a later one is a part somebody picked.
func (executor *Executor) selectedPart(command chat.ToolCommand, arguments map[string]json.RawMessage, source generation.Task) int {
	processing := command.Tool.Processing
	token := rawString(arguments[processing.SourceTaskArgument])
	if rawString(arguments[processing.SourceAssetArgument]) != "" || token != "" && !executor.handlePolicy().IsSelectionAlias(token) {
		return 0
	}
	latest := executor.latestUserIndex(command.History, len(command.History))
	if token == "" && latest >= 0 && len(modelsNamedIn(command, command.History[latest].Content)) > 0 {
		return 0 // The model they named is the source, not the selected file.
	}
	task, asset := selectedModelTask(command)
	if part := assetPart(source, asset); task == string(source.ID) && part > 1 {
		return part
	}
	return 0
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
// call names, or the selected one when it names no source, else the one in the
// Task's frozen input. The file bound for a whole split model is its first
// part's, so the input alone would say part 1.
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
			token := rawString(arguments[tool.Processing.SourceTaskArgument])
			unnamed := rawString(arguments[tool.Processing.SourceAssetArgument]) == "" && (token == "" || executor.handlePolicy().IsSelectionAlias(token))
			if unnamed || executor.callNames(command, arguments, parent) {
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
// outside the only parts that message writes: the parts it writes stay meant,
// unless the Agent insisted on the other one, which asks the person (#1475).
func (executor *Executor) refusedParts(ctx context.Context, command chat.ToolCommand, latest int, source generation.Task) []int {
	var parts []int
	user := executor.latestUserIndex(command.History, latest)
	var written []int
	whole := false
	if user >= 0 {
		written, whole = executor.partsMeant(ctx, command, source, command.History[user].Content)
	}
	insists := executor.chat.Processing.PartConfirmation != ""
	for _, message := range command.History[user+1 : latest] {
		wholeRound, partRound := -1, -1
		tried := map[int]int{}
		for at, call := range message.ToolCalls {
			var arguments map[string]json.RawMessage
			if call.TaskID == "" && call.Name != command.Tool.Name {
				// Another tool's try on a part, handed back, is the first one too.
				if part := executor.otherToolPart(command, call, source); part > 0 {
					if _, before := tried[part]; !before {
						tried[part] = chat.ToolCallRound(call.ID)
					}
				}
			}
			if call.TaskID != "" || call.Name != command.Tool.Name || executor.ranLater(command, message.ToolCalls, at, source) ||
				json.Unmarshal(call.Arguments, &arguments) != nil {
				continue
			}
			if executor.callNames(command, arguments, source) {
				part := executor.callPart(command, arguments, source)
				if len(written) > 0 && !whole && !slices.Contains(written, part) {
					parts = append(parts, written...)
					round, before := tried[part]
					if now := chat.ToolCallRound(call.ID); !before {
						tried[part] = now
					} else if insists && part > 0 && now > round {
						parts = append(parts, part)
					}
				} else if part > 0 {
					parts, partRound = append(parts, part), max(partRound, chat.ToolCallRound(call.ID))
				} else {
					wholeRound = max(wholeRound, chat.ToolCallRound(call.ID))
				}
				continue
			}
			if part, ok := executor.refusedOrigin(ctx, command, message, arguments, source); ok {
				parts = append(parts, part)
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

// otherToolPart is the part of source that a call of another processing tool
// names; 0 for the whole model, another one or a tool that processes none.
func (executor *Executor) otherToolPart(command chat.ToolCommand, call chat.ToolCall, source generation.Task) int {
	for _, tool := range executor.chat.Tools {
		var arguments map[string]json.RawMessage
		if tool.Name != call.Name || tool.Processing == nil || json.Unmarshal(call.Arguments, &arguments) != nil {
			continue
		}
		command.Tool = tool
		if executor.callNames(command, arguments, source) {
			return executor.callPart(command, arguments, source)
		}
	}
	return 0
}

// refusedOrigin is the part of source (0 the whole) a refused call was about when
// it names what its own reply made of that model: the question named the model,
// not the step's result (#1479).
func (executor *Executor) refusedOrigin(ctx context.Context, command chat.ToolCommand, message chat.Message,
	arguments map[string]json.RawMessage, source generation.Task) (int, bool) {
	command.Turn = message
	for _, call := range message.ToolCalls {
		if call.TaskID == "" {
			continue
		}
		made, err := executor.gateway.Get(ctx, generation.OwnerID(command.OwnerID), generation.TaskID(call.TaskID))
		if err != nil || !executor.callNames(command, arguments, made) {
			continue
		}
		origin, part, _ := executor.replyOrigin(ctx, command, arguments, made)
		return part, origin.ID == source.ID && made.ID != source.ID
	}
	return 0, false
}

// offeredParts are the parts of the model (0 the whole) that the reply before
// the person's latest message writes in its text or on a card, after a call of
// this tool that submitted nothing: a call without a source is refused, and the
// Agent asks about a part in its own words.
func (executor *Executor) offeredParts(ctx context.Context, command chat.ToolCommand, latest int, source generation.Task) []int {
	var parts []int
	refused := false
	add := func(text string) {
		written, whole := executor.partsWritten(ctx, command, source, text)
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
func (executor *Executor) partsWritten(ctx context.Context, command chat.ToolCommand, source generation.Task, text string) (parts []int, whole bool) {
	label := ""
	if strings.ContainsAny(text, "#＃") {
		label = executor.versionLabels(ctx, command.OwnerID, command.SessionID)[source.ID]
	}
	parts, whole = writtenPartsOf(text, handleOf(command, source.ID), label)
	if len(parts) > 0 && !hasParts(source) {
		return nil, true
	}
	return parts, whole
}

// writtenPartsOf is writtenParts for a model named by its handle or its version:
// a part may be written after either ("3D v2#3", "3Dv2 #3"). The version alone
// beside a part ("@model2#3 (3D v2)") does not name the whole model.
func writtenPartsOf(text, handle, label string) (parts []int, whole bool) {
	parts, whole = writtenParts(text, handle)
	for _, name := range slices.Compact([]string{label, strings.Join(strings.Fields(label), "")}) {
		if more, too := writtenParts(text, name); len(more) > 0 {
			parts, whole = append(parts, more...), whole || too
		}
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
// template is what it says of them.
func (executor *Executor) otherPart(ctx context.Context, command chat.ToolCommand, latest int, template string) string {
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
	text := command.History[latest].Content
	meant, whole := executor.partsMeant(ctx, command, source, text)
	if len(meant) == 0 && !whole && len(modelsNamedIn(command, text)) == 0 && len(command.Options.UnavailableModels) == 0 {
		labels := executor.versionLabels(ctx, command.OwnerID, command.SessionID)
		if namesVersion(text, labels[source.ID]) || namesAnotherVersion(text, source.ID, labels) ||
			executor.pickedOptionNames(ctx, command, source.ID, executor.callPart(command, arguments, source), labels) {
			return "" // They named a model by its version, or picked an option that does.
		}
		// The option they picked may write the part in its description only.
		if meant, _ = executor.partsWritten(ctx, command, source, executor.pickedOptionText(ctx, command)); len(meant) == 0 {
			if meant = executor.refusedParts(ctx, command, latest, source); len(meant) > 0 && executor.refuses(ctx, command, text) {
				return "" // They meant none of those: partQuestion asks.
			}
		}
		if earlier := executor.latestUserIndex(command.History, latest); len(meant) == 0 && earlier >= 0 && executor.answersCard(ctx, command) {
			meant, whole = executor.partsMeant(ctx, command, source, command.History[earlier].Content)
		}
		if len(meant) == 0 && !whole {
			meant = executor.offeredParts(ctx, command, latest, source)
		}
		if executor.choosesPart(ctx, command, text, meant, executor.callPart(command, arguments, source)) {
			return "" // Asked about some parts, they answered with the number of this one.
		}
	}
	return executor.partCorrection(command, arguments, source, template, meant, whole)
}

// partCorrection is the text that hands a call back when it works on none of
// the parts the person meant; "" when it does, or when they meant the whole.
func (executor *Executor) partCorrection(command chat.ToolCommand, arguments map[string]json.RawMessage, source generation.Task,
	template string, meant []int, whole bool) string {
	handle := handleOf(command, source.ID)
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
// and be paid as if it were the whole. So is one on what a free step of this
// reply made of the whole: that step took the first part. "" for any other source.
func (executor *Executor) splitSourceQuestion(ctx context.Context, command chat.ToolCommand, arguments map[string]json.RawMessage,
	source generation.Task) string {
	template := executor.chat.Processing.SplitSource
	if template == "" {
		return ""
	}
	split := func() bool {
		return slices.ContainsFunc(source.Assets, func(asset generation.Asset) bool { return asset.Role == "parts_manifest" })
	}
	part := executor.callPart(command, arguments, source)
	for steps := 0; steps < len(command.Turn.ToolCalls) && part == 0 && !split() && madeInReply(command, source.ID) &&
		!chargesForModel(source.Offering); steps++ {
		parent, ok := executor.parentModel(ctx, command, source)
		if !ok {
			break
		}
		source, part = parent, executor.stepPart(command, source, parent)
	}
	if part > 0 || !split() {
		return ""
	}
	parts := splitParts(source)
	if len(parts) == 0 {
		return ""
	}
	handle := handleOf(command, source.ID)
	names := partName(handle, parts[0].Ordinal) + " … " + partName(handle, parts[len(parts)-1].Ordinal)
	return executor.fillText(command, template, "{source}", handle, "{parts}", names)
}

// splitParts are the saved files of a split model by their number, none for any
// other model or a split into one part, which is the whole model.
func splitParts(source generation.Task) []generation.Asset {
	if !slices.ContainsFunc(source.Assets, func(asset generation.Asset) bool { return asset.Role == "parts_manifest" }) {
		return nil
	}
	parts := slices.DeleteFunc(slices.Clone(source.Assets), func(asset generation.Asset) bool { return asset.Role != modelRole || asset.StorageKey == "" })
	slices.SortStableFunc(parts, func(left, right generation.Asset) int { return left.Ordinal - right.Ordinal })
	parts = slices.CompactFunc(parts, func(left, right generation.Asset) bool { return left.Ordinal == right.Ordinal })
	if len(parts) < 2 {
		return nil
	}
	return parts
}

// firstPartNote says that a step whose call names a whole split model took one
// part's file only, the first one the service takes (#1476). A paid step asks instead; a free one runs.
func (executor *Executor) firstPartNote(command chat.ToolCommand, source generation.Task, used int) string {
	template := executor.chat.Processing.FirstPartOnly
	parts := splitParts(source)
	var arguments map[string]json.RawMessage
	if template == "" || len(parts) == 0 || used == 0 || json.Unmarshal(command.Call.Arguments, &arguments) != nil ||
		executor.callPart(command, arguments, source) != 0 {
		return ""
	}
	handle := handleOf(command, source.ID)
	return executor.fillText(command, template, "{source}", handle, "{part}", partName(handle, used))
}

// panelPartQuestion asks which part of a split model a paid operation picked in
// the 加工 panel works on, when its source was left to the Agent (#1476). The
// panel binds the first file for the whole model, and its call names files, not
// handles, so the text lists the file of each part. "" lets it go on.
func (executor *Executor) panelPartQuestion(ctx context.Context, command chat.ToolCommand, offering generation.Offering, named bool) (string, error) {
	template, snapshot := executor.chat.Processing.SplitSourcePanel, command.Options.Harness
	bound := snapshot.BoundSources()
	if template == "" || !resolve.AgentSource(snapshot.Selection) || len(bound) != 1 || !chargesForModel(offering) || command.Options.PlanContinuation != "" {
		return "", nil
	}
	source, err := executor.gateway.Get(ctx, generation.OwnerID(command.OwnerID), generation.TaskID(bound[0].TaskID))
	if err != nil {
		return "", err
	}
	parts, part := splitParts(source), assetPart(source, bound[0].AssetID)
	if len(parts) == 0 {
		return "", nil
	}
	latest, asked, proposed, text := executor.latestUserIndex(command.History, len(command.History)), false, false, ""
	if latest >= 0 && !command.History[latest].ServerGenerated {
		text = command.History[latest].Content
		for _, message := range command.History[executor.latestUserIndex(command.History, latest)+1 : latest] {
			asked = asked || slices.ContainsFunc(message.ToolCalls, func(call chat.ToolCall) bool {
				return call.TaskID == "" && call.Name == command.Call.Name
			})
			proposed = proposed || slices.ContainsFunc(message.ToolCalls, func(call chat.ToolCall) bool {
				return call.TaskID == "" && call.Name == command.Call.Name && strings.Contains(string(call.Arguments), `"`+bound[0].AssetID+`"`)
			})
		}
	}
	reads := func(part int) partReading {
		return executor.readsPartIn(text, part, func(mention numberMention) bool {
			return asked || mention.clear || mention.numbered || mention.ordinal
		})
	}
	var questioned []int
	if asked {
		questioned = []int{0}
	}
	// Every part takes a call that names its file.
	picked := reads(part) == partPicked || named && executor.picksAll(text, questioned)
	other := slices.ContainsFunc(parts, func(asset generation.Asset) bool { return asset.Ordinal != part && reads(asset.Ordinal) == partPicked })
	left := 0
	for _, asset := range parts {
		if reads(asset.Ordinal) != partNotPicked {
			left++
		}
	}
	words := executor.chat.Processing.PartAnswer
	all := executor.readsAll(text, append(slices.Clone(words.WholeWords), words.AllWords...))
	// "不要 1 号" does not say which of the others, "都不要" picks none.
	unclear := left > 1 && left < len(parts) && all != partPicked && !(proposed && part != parts[0].Ordinal) || asked && all == partNotPicked
	// A file the Agent names after it asked, or one past the first, was chosen.
	chosen := part != parts[0].Ordinal || named && asked
	if picked || chosen && !other && !unclear && reads(part) != partNotPicked && !(asked && executor.refuses(ctx, command, text)) {
		return "", nil
	}
	files := make([]string, 0, len(parts))
	for _, asset := range parts {
		files = append(files, "#"+strconv.Itoa(asset.Ordinal)+" = "+string(asset.ID))
	}
	return executor.fillText(command, template, "{source}", string(source.ID), "{parts}", strings.Join(files, ", ")), nil
}

// splitPlanText refuses a paid step after a split in one plan: a step takes one
// file of the result, so it would work on the first part only. The parts are
// known once the split has run.
func (executor *Executor) splitPlanText(command chat.ToolCommand) string {
	return executor.fillText(command, executor.chat.Processing.SplitSource, "{source}", string(generation.ModelSplit), "{parts}", "#1, #2 …")
}

// splitRevisionQuestion refuses a revision that has a paid step work on a whole
// split model: the step it brings is paid after a split of the plan, splits
// before a paid step, or is the first paid one of a plan on a split model. Free
// steps take the whole, so that plan was made without asking which part. "" else.
func (executor *Executor) splitRevisionQuestion(ctx context.Context, command chat.ToolCommand, plan processing.Plan,
	arguments reviseProcessingArguments, contingency *budget.PlanContingency) (string, error) {
	is := func(kind func(generation.Offering) bool) func(processing.Step) bool {
		return func(step processing.Step) bool {
			return step.State != processing.Skipped && slices.ContainsFunc(executor.availableOfferings(step.Capability), func(offering generation.Offering) bool {
				return offering.ID == step.OfferingID && kind(offering)
			})
		}
	}
	paid, split := is(chargesForModel), is(splits)
	before, after := arguments.StepIndex, arguments.StepIndex+1
	switch arguments.Operation {
	case processing.OperationReplace:
	case processing.OperationInsert:
	default:
		return "", nil
	}
	if after > len(plan.Steps) {
		return "", nil // The revision itself refuses this one.
	}
	if arguments.Operation == processing.OperationInsert && plan.Steps[arguments.StepIndex].State != processing.Failed {
		before = after // It goes in after the step it names; one that failed made nothing, and the repair replaces it.
	}
	going := plan
	going.State = processing.Running // Only the step the revision brings, not the rest of a stopped plan.
	brought := stepsAfterRevision(going, arguments, contingency)
	pays := slices.ContainsFunc(brought, paid)
	if pays && slices.ContainsFunc(plan.Steps[:before], split) ||
		slices.ContainsFunc(brought, split) && slices.ContainsFunc(plan.Steps[after:], paid) {
		return executor.splitPlanText(command), nil
	}
	if !pays || slices.ContainsFunc(plan.Steps, paid) {
		return "", nil
	}
	source, err := executor.gateway.Get(ctx, plan.OwnerID, plan.SourceTaskID)
	if err != nil {
		return "", err
	}
	if assetPart(source, string(plan.SourceAssetID)) > 1 ||
		executor.meansFirstPart(ctx, command, source, plan.ID, func(earlier reviseProcessingArguments) bool {
			return slices.ContainsFunc(stepsAfterRevision(going, earlier, contingency), paid)
		}) {
		return "", nil
	}
	for _, tool := range executor.chat.Tools {
		if tool.Processing != nil && tool.Processing.Plan != nil {
			command.Tool = tool
			named, _ := json.Marshal(plan.SourceTaskID)
			return executor.splitSourceQuestion(ctx, command, map[string]json.RawMessage{tool.Processing.SourceTaskArgument: named}, source), nil
		}
	}
	return "", nil
}

// meansFirstPart tells a plan on the first part of a split model from one on the
// whole, which stores the same file: the person's latest message writes that
// part and no other, or answers with its number after a paid revision of this
// free plan was refused. A part they declined ("不要 1 号", "1 号不要") or only
// asked about is not meant.
func (executor *Executor) meansFirstPart(ctx context.Context, command chat.ToolCommand, source generation.Task, planID string,
	pays func(reviseProcessingArguments) bool) bool {
	latest := executor.latestUserIndex(command.History, len(command.History))
	if latest < 0 || command.History[latest].ServerGenerated {
		return false
	}
	text := command.History[latest].Content
	if executor.declines(text, handleOf(command, source.ID)) {
		return false
	}
	other := func(part int) bool { return part != 1 }
	if written, whole := executor.partsMeant(ctx, command, source, text); len(written) > 0 || whole {
		return !whole && !slices.ContainsFunc(written, other)
	}
	if executor.readsPart(text, 1, true) != partPicked || slices.ContainsFunc(source.Assets, func(asset generation.Asset) bool {
		return asset.Role == modelRole && asset.Ordinal > 1 && executor.readsPart(text, asset.Ordinal, true) == partPicked
	}) {
		return false
	}
	for _, message := range command.History[executor.latestUserIndex(command.History, latest)+1 : latest] {
		for _, call := range message.ToolCalls {
			var earlier reviseProcessingArguments
			if call.Name == command.Call.Name && json.Unmarshal(call.Arguments, &earlier) == nil && earlier.PlanID == planID && pays(earlier) {
				return true
			}
		}
	}
	return false
}

// declines reports a negation shortly before any mention of name in a text.
func (executor *Executor) declines(text, name string) bool {
	text, name = chat.ASCIILower(text), chat.ASCIILower(name)
	for offset := 0; name != ""; {
		at := strings.Index(text[offset:], name)
		if at < 0 {
			return false
		}
		if executor.negatedAt(text, offset+at) {
			return true
		}
		offset += at + len(name)
	}
	return false
}

// splits reports a service whose result is a split model.
func splits(offering generation.Offering) bool {
	return slices.ContainsFunc(offering.Outputs, func(output schema.AssetRequirement) bool { return output.Role == "parts_manifest" })
}

// allCharge reports that whichever of the services runs, it is paid.
func allCharge(candidates []selectedOffering) bool {
	return len(candidates) > 0 && !slices.ContainsFunc(candidates, func(candidate selectedOffering) bool { return !chargesForModel(candidate.offering) })
}
