package generationtool

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/catalog"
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
// started from: a step on its result is a step on that model. settled reports
// that the chain has a paid processing step: that step was checked here before
// it ran, so the person is not asked about the same model again. part is the
// part of the origin the chain works on, 0 the whole model (#1466).
func (executor *Executor) replyOrigin(ctx context.Context, command chat.ToolCommand, arguments map[string]json.RawMessage,
	source generation.Task) (origin generation.Task, part int, settled bool) {
	part = executor.callPart(command, arguments, source)
	for steps := 0; steps <= len(command.Turn.ToolCalls) && madeInReply(command, source.ID); steps++ {
		parent, ok := executor.parentModel(ctx, command, source)
		if !ok {
			break
		}
		settled = settled || (chargesForModel(source.Offering) && executor.madeByProcessing(command, source.ID))
		source, part = parent, executor.stepPart(command, source, parent)
	}
	return source, part, settled
}

// madeByProcessing reports whether a processing tool of this reply made the Task.
func (executor *Executor) madeByProcessing(command chat.ToolCommand, id generation.TaskID) bool {
	return slices.ContainsFunc(command.Turn.ToolCalls, func(call chat.ToolCall) bool {
		return call.TaskID == string(id) && slices.ContainsFunc(executor.chat.Tools, func(tool catalog.ChatToolSchema) bool {
			return tool.Name == call.Name && tool.Processing != nil
		})
	})
}

// asksForNewModel reports that the person's own words, or the option they
// picked, ask for a model to be made, so a step may go on with it. A Catalog
// without the words keeps letting every model of the reply through, and so does
// a turn whose text the service wrote (an approved plan, a production-list
// item): the person already decided its steps, and its words are not theirs.
func (executor *Executor) asksForNewModel(ctx context.Context, command chat.ToolCommand) bool {
	return executor.asksToMake(ctx, command, executor.madeForModel)
}

// asksForAnyObject also counts a thing made for an existing model: a call that
// makes the tail or the chair the person asked for is no rebuild of that model.
func (executor *Executor) asksForAnyObject(ctx context.Context, command chat.ToolCommand) bool {
	return executor.asksToMake(ctx, command, func(string, string) bool { return false })
}

func (executor *Executor) asksToMake(ctx context.Context, command chat.ToolCommand, forModel func(before, after string) bool) bool {
	words := executor.chat.Processing.NewModelWords
	if len(words) == 0 {
		return true
	}
	latest := executor.latestUserIndex(command.History, len(command.History))
	if latest < 0 || command.Options.PlanContinuation != "" || command.History[latest].ServerGenerated {
		return true
	}
	texts := []string{command.History[latest].Content}
	earlier := executor.latestUserIndex(command.History, latest)
	if scope := command.ChoiceScope; scope != nil {
		if scope.Step != nil {
			for _, tool := range executor.chat.Tools {
				if tool.Name == scope.Step.Tool && tool.Processing == nil {
					return true
				}
			}
		}
	}
	// A card's answer, or an answer to a reply that ran nothing (the Agent only
	// asked something), goes on with the request of the message before it.
	if earlier >= 0 && (executor.answersCard(ctx, command) || !slices.ContainsFunc(command.History[earlier+1:latest], func(message chat.Message) bool {
		return slices.ContainsFunc(message.ToolCalls, func(call chat.ToolCall) bool { return call.TaskID != "" })
	})) {
		texts = append(texts, command.History[earlier].Content)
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
				after, found := afterWord(rest, strings.ToLower(word))
				if !found {
					break
				}
				made := text[:len(text)-len(after)]
				before := made[:strings.LastIndex(made, strings.ToLower(word))]
				if !forModel(before, after) && !executor.namesStepObject(executor.objectOf(after)) {
					return true
				}
				rest = after
			}
		}
		return false
	})
}

// afterWord is what follows a word in a lower-case text. One that ends in a
// Latin letter must end there: "design a" is not in "the design and", but it is
// in "design an owl".
func afterWord(text, word string) (string, bool) {
	letter := func(text string) bool { return text != "" && text[0] >= 'a' && text[0] <= 'z' }
	for word != "" {
		_, after, found := strings.Cut(text, word)
		if !found {
			break
		}
		rest := after
		if strings.HasSuffix(word, " a") && strings.HasPrefix(rest, "n") {
			rest = rest[1:]
		}
		if !letter(word[len(word)-1:]) || !letter(rest) {
			return rest, true
		}
		text = after
	}
	return "", false
}

// madeForModel reports that what the person asks to be made is for a model that
// exists: "给它做一个尾巴", "make a tail for it" (#1465). before and after are the
// lower-case text around the word that asks. A model named anywhere before it
// counts, also in an earlier clause ("给它换个颜色，再做一个尾巴"): one question too
// many costs less than a step paid for on the wrong model. After it "它" is
// mostly the new thing ("做一个机器人，给它绑骨"), so only its own clause counts,
// or words that attach it to a model.
func (executor *Executor) madeForModel(before, after string) bool {
	words := executor.chat.Processing.ExistingModel
	aimed := func(text string, targets []string) bool {
		return slices.ContainsFunc(targets, func(target string) bool {
			target = strings.ToLower(target)
			for rest := text; target != ""; {
				at := strings.Index(rest, target)
				if at < 0 {
					break
				}
				named := containsWord(rest[at:], target) && !executor.namesOtherTarget(executor.clauseOf(rest[at+len(target):]))
				rest = rest[at+len(target):]
				if named {
					return true
				}
			}
			return false
		})
	}
	before, after = blankWords(before, words.LookalikeWords), blankWords(after, words.LookalikeWords)
	last := before
	for end := clauseEnd(last, clauseEnds); end >= 0; end = clauseEnd(last, clauseEnds) {
		_, size := utf8.DecodeRuneInString(last[end:])
		last = last[end+size:]
	}
	opens := func(target string) bool {
		rest, found := strings.CutPrefix(strings.TrimSpace(last), strings.ToLower(target))
		return found && !executor.namesOtherTarget(executor.clauseOf(rest))
	}
	if aimed(before, words.TargetWords) || slices.ContainsFunc(words.OpeningTargetWords, opens) || aimed(after, words.AttachedTargetWords) {
		return true
	}
	clause := clauseUpTo(after, slices.DeleteFunc(slices.Clone(executor.chat.Processing.ClauseBreakWords),
		func(word string) bool { return slices.Contains(words.JoiningWords, word) }))
	return aimed(clause, words.TrailingTargetWords) || slices.ContainsFunc(words.ClosingTargetWords, func(target string) bool {
		return target != "" && strings.HasSuffix(strings.TrimSpace(clause), strings.ToLower(target))
	})
}

// namesOtherTarget reports that what follows a target word names no model: its
// noun, the last word before any FillerWords, is one of OtherTargetWords.
func (executor *Executor) namesOtherTarget(text string) bool {
	words := executor.chat.Processing.ExistingModel
	text = clauseUpTo(text, words.PhraseEndWords)
	for {
		text = strings.TrimSpace(text)
		if slices.ContainsFunc(words.OtherTargetWords, func(other string) bool {
			other = strings.ToLower(other)
			return (strings.HasSuffix(text, other) || strings.HasSuffix(text, other+"s")) && containsWord(text, other) &&
				!slices.ContainsFunc(executor.chat.Processing.StepObjectWords, func(object string) bool { // "换贴图" is about no "图".
					object = strings.ToLower(object)
					return object != other && strings.HasSuffix(object, other) && strings.HasSuffix(text, object)
				})
		}) {
			return true
		}
		at := slices.IndexFunc(words.FillerWords, func(filler string) bool {
			return filler != "" && strings.HasSuffix(text, strings.ToLower(filler))
		})
		if at < 0 {
			return false
		}
		text = strings.TrimSuffix(text, strings.ToLower(words.FillerWords[at]))
	}
}

// blankWords takes words out of a lower-case text.
func blankWords(text string, words []string) string {
	for _, word := range words {
		if word != "" {
			text = strings.ReplaceAll(text, strings.ToLower(word), " ")
		}
	}
	return text
}

// namesStepObject leaves out the names of whole things: a "动作人偶" is no "动作".
func (executor *Executor) namesStepObject(text string) bool {
	text = blankWords(text, executor.chat.Processing.ExistingModel.WholeObjectWords)
	return slices.ContainsFunc(executor.chat.Processing.StepObjectWords, func(word string) bool {
		return containsWord(text, strings.ToLower(word))
	})
}

// clauseEnds end a clause; listMark only does so where it lists what to make or
// do, not in "给它的头、手做一个护甲".
const (
	clauseEnds = "，。；！？,.;!?\n"
	listMark   = "、"
)

// clauseEnd is where the first of the marks ends a clause, or -1. A mark in a
// number ("H3.5", "1,000") ends none.
func clauseEnd(text, marks string) int {
	digit := func(at int) bool { return at >= 0 && at < len(text) && text[at] >= '0' && text[at] <= '9' }
	for at, mark := range text {
		if strings.ContainsRune(marks, mark) && !((mark == '.' || mark == ',') && digit(at-1) && digit(at+1)) {
			return at
		}
	}
	return -1
}

// clauseOf is a lower-case text up to the end of its first clause.
func (executor *Executor) clauseOf(text string) string {
	return clauseUpTo(text, executor.chat.Processing.ClauseBreakWords)
}

func clauseUpTo(text string, breaks []string) string {
	if end := clauseEnd(text, clauseEnds+listMark); end >= 0 {
		text = text[:end]
	}
	for _, word := range breaks {
		text, _, _ = strings.Cut(text, strings.ToLower(word))
	}
	return text
}

// objectOf is the thing asked for at the start of a lower-case text: up to the
// end of the clause, without what only describes it ("木头材质的椅子" is a chair).
func (executor *Executor) objectOf(text string) string {
	text = executor.clauseOf(text)
	if at := strings.LastIndex(text, "的"); at >= 0 && strings.TrimSpace(text[at+len("的"):]) != "" {
		text = text[at+len("的"):]
	}
	return text
}

// containsWord finds a word in a lower-case text. A word in Latin letters must
// stand alone, a plural "s" allowed: "rig" is not in "bright".
func containsWord(text, word string) bool {
	letter := func(at int) bool { return at >= 0 && at < len(text) && text[at] >= 'a' && text[at] <= 'z' }
	latin := word != "" && word[0] >= 'a' && word[0] <= 'z'
	for offset := 0; word != ""; {
		at := strings.Index(text[offset:], word)
		if at < 0 {
			break
		}
		start, end := offset+at, offset+at+len(word)
		if !latin || !letter(start-1) && (!letter(end) || text[end] == 's' && !letter(end+1)) {
			return true
		}
		offset = end
	}
	return false
}

// ambiguousSource asks which model a paid step should use when the person
// selected and named none and the session has several the step takes.
func (executor *Executor) ambiguousSource(ctx context.Context, command chat.ToolCommand, source, origin generation.Task,
	part int, capability generation.Capability) *sourceQuestion {
	processing := command.Tool.Processing
	template := processing.Messages.SourceChoice
	latest := executor.latestUserIndex(command.History, len(command.History))
	if template == "" || latest < 0 || command.Options.PlanContinuation != "" || command.History[latest].ServerGenerated {
		return nil
	}
	if madeInReply(command, origin.ID) && executor.asksForNewModel(ctx, command) {
		return nil
	}
	tasks, err := executor.sessionModelTasks(ctx, command.OwnerID, command.SessionID, executor.chat.Agent.MaxListedModels)
	if err != nil {
		executor.logger.Warn("session models unavailable for the source check", "session_id", command.SessionID, "error", err)
		return nil
	}
	labels := executor.versionLabels(ctx, command.OwnerID, command.SessionID)
	name := func(task generation.Task, part int) string {
		handle := partName(handleOf(command, task.ID), part)
		if label := labels[task.ID]; label != "" {
			return handle + " (" + label + ")"
		}
		return handle
	}
	// An answer about a part settles that part only (#1466).
	refused := executor.refusedParts(ctx, command, latest, origin)
	if len(refused) == 0 {
		refused = executor.offeredParts(ctx, command, latest, origin)
	}
	answer := command.History[latest].Content
	settled := executor.choosesPart(ctx, command, answer, refused, part) || namesVersion(answer, labels[origin.ID]) ||
		mentions(strings.ToLower(answer), strings.ToLower(handleOf(command, origin.ID))) ||
		(len(refused) == 0 || slices.Contains(refused, part)) && !executor.refuses(ctx, command, answer, origin.ID, part)
	listed, others := []string{name(origin, part)}, 0
	for _, task := range tasks {
		if task.ID == origin.ID || madeInReply(command, task.ID) || len(executor.compatibleOfferings(capability, task, "", processing)) == 0 {
			continue
		}
		listed = append(listed, name(task, 0))
		others++
	}
	if others == 0 || executor.pickedOptionNames(ctx, command, origin.ID, part, labels) || settled && executor.modelNamedOrAnswered(ctx, command, latest, origin, labels) {
		return nil
	}
	file := generation.AssetID("")
	if origin.ID == source.ID {
		file = partFile(source, part)
	}
	view := sourceView(command, executor.modelDelivery, source, file, processing.SourceVariantPreference, labels, executor.localizeText(command))
	if origin.ID == source.ID {
		view["handle"] = partName(handleOf(command, source.ID), part)
	}
	return &sourceQuestion{proposed: view, message: executor.fillText(command, template, "{step}", string(capability),
		"{source}", name(origin, part), "{models}", strings.Join(listed, ", "))}
}

// modelNamedOrAnswered reports that the person wrote the model's version
// label, or answered a question of the previous reply that offered the model
// after a call of this tool submitted nothing. A card's answer also counts
// the message the card was opened on.
func (executor *Executor) modelNamedOrAnswered(ctx context.Context, command chat.ToolCommand, latest int, model generation.Task,
	labels map[generation.TaskID]string) bool {
	id := model.ID
	handle := handleOf(command, id)
	offers := func(text string) bool {
		text = strings.ToLower(text)
		return mentions(text, strings.ToLower(handle)) || strings.Contains(text, strings.ToLower(string(id))) || namesVersion(text, labels[id])
	}
	for user := latest; user >= 0; {
		if offers(command.History[user].Content) {
			return true
		}
		if namesAnotherVersion(command.History[user].Content, id, labels) {
			// The answer picked another of the models offered.
			return false
		}
		previous := executor.latestUserIndex(command.History, user)
		refused, offered := false, false
		for _, message := range command.History[previous+1 : user] {
			offered = offered || offers(message.Content)
			for at, call := range message.ToolCalls {
				if call.TaskID != "" || executor.ranLater(command, message.ToolCalls, at, model) {
					continue
				}
				// The refused call named the model, or a choice card offered it.
				refused = refused || call.Name == command.Tool.Name
				offered = offered || offers(string(call.Arguments))
				var arguments map[string]json.RawMessage
				if !offered && call.Name == command.Tool.Name && json.Unmarshal(call.Arguments, &arguments) == nil {
					_, offered = executor.refusedOrigin(ctx, command, message, arguments, model)
				}
			}
		}
		if refused && offered {
			return true
		}
		if user != latest || !executor.answersCard(ctx, command) {
			return false
		}
		user = previous
	}
	return false
}

// ranLater reports a refused call of this tool that the same reply made again
// on the same source and ran: the Agent corrected it (#1463), so it asked the
// person nothing and their next message is no answer to it. So does one that ran
// on another part of the model, or on a part of it instead of the whole (#1466).
func (executor *Executor) ranLater(command chat.ToolCommand, calls []chat.ToolCall, at int, model generation.Task) bool {
	partOf := func(call chat.ToolCall) (int, bool) {
		var arguments map[string]json.RawMessage
		if json.Unmarshal(call.Arguments, &arguments) != nil || !executor.callNames(command, arguments, model) {
			return 0, false
		}
		return executor.callPart(command, arguments, model), true
	}
	source := func(call chat.ToolCall) string {
		var arguments map[string]json.RawMessage
		if json.Unmarshal(call.Arguments, &arguments) != nil {
			return ""
		}
		return rawString(arguments[command.Tool.Processing.SourceTaskArgument])
	}
	if calls[at].Name != command.Tool.Name {
		return false
	}
	refused, named := partOf(calls[at])
	for index, call := range calls {
		if call.TaskID == "" || call.Name != calls[at].Name {
			continue
		}
		if index > at && strings.EqualFold(source(call), source(calls[at])) {
			return true
		}
		if ran, same := partOf(call); named && same && ran != refused && chat.ToolCallRound(call.ID) >= chat.ToolCallRound(calls[at].ID) {
			return true
		}
	}
	return false
}

// cardOffered reports that the answered card, or the question before it, put
// this very model to the person.
func (executor *Executor) cardOffered(ctx context.Context, command chat.ToolCommand, model generation.Task) bool {
	latest := executor.latestUserIndex(command.History, len(command.History))
	return latest >= 0 && executor.modelNamedOrAnswered(ctx, command, latest, model, executor.versionLabels(ctx, command.OwnerID, command.SessionID))
}

// pickedOptionNames reports that the option the person picked on a card names
// the model in its text. One that writes only parts of it names those parts,
// not the whole model or another part (#1466).
func (executor *Executor) pickedOptionNames(ctx context.Context, command chat.ToolCommand, id generation.TaskID, part int,
	labels map[generation.TaskID]string) bool {
	text, handle := executor.pickedOptionText(ctx, command), handleOf(command, id)
	if parts, whole := writtenPartsOf(text, handle, labels[id]); len(parts) > 0 && !whole && executor.modelHasParts(ctx, command, string(id)) {
		return slices.Contains(parts, part)
	}
	return mentions(text, strings.ToLower(handle)) || namesVersion(text, labels[id])
}

// pickedOptionText is the lower-case text of the option the person picked on a
// card, "" without one. The answer's message carries the option's label only.
func (executor *Executor) pickedOptionText(ctx context.Context, command chat.ToolCommand) string {
	scope := command.ChoiceScope
	if scope == nil || scope.ChoiceID == "" || executor.choices == nil {
		return ""
	}
	cards, err := executor.choices.ListChoices(ctx, command.OwnerID, command.SessionID, executor.chat.Choice.ListLimit)
	if err != nil {
		executor.logger.Warn("choice cards unavailable for the source check", "session_id", command.SessionID, "error", err)
		return ""
	}
	for _, card := range cards {
		if card.ID != scope.ChoiceID {
			continue
		}
		if option, found := card.Option(scope.OptionID); found {
			return strings.ToLower(option.Title() + "\n" + option.Description)
		}
	}
	return ""
}

// namesVersion reports a version label ("3D v2", "3Dv2") written in the text.
func namesVersion(text, label string) bool {
	text, label = strings.ToLower(text), strings.ToLower(label)
	return label != "" && (mentions(text, label) || mentions(text, strings.Join(strings.Fields(label), "")))
}

// namesAnotherVersion reports a text that writes another model's label and not this one's.
func namesAnotherVersion(text string, id generation.TaskID, labels map[generation.TaskID]string) bool {
	if namesVersion(text, labels[id]) {
		return false
	}
	for other, label := range labels {
		if other != id && label != labels[id] && namesVersion(text, label) {
			return true
		}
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
	part := 0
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
		source, part = parent, madeFromPart(task, parent)
	} else if planned := rawString(payload["source_task_id"]); planned != "" {
		task, err := executor.gateway.Get(ctx, owner, generation.TaskID(planned))
		if err != nil || !executor.taskInSession(ctx, command.OwnerID, command.SessionID, task) {
			return
		}
		source, part = task, assetPart(task, rawString(payload["source_asset_id"]))
	} else {
		return
	}
	view := sourceView(command, executor.modelDelivery, source, partFile(source, part), command.Tool.Processing.SourceVariantPreference,
		executor.versionLabels(ctx, command.OwnerID, command.SessionID), executor.localizeText(command))
	view["handle"] = partName(handleOf(command, source.ID), part)
	encoded, err := json.Marshal(view)
	if err != nil {
		return
	}
	payload["source_model"] = encoded
	if note := executor.firstPartNote(command, source, part); note != "" {
		payload["source_note"], _ = json.Marshal(note)
	}
	if content, err := json.Marshal(payload); err == nil {
		result.AgentContent = string(content)
	}
}
