package generationtool

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// mergedWhole hands a merge back once when it takes every part of a split model
// although the person's words mention parts or part numbers (#1500). The page
// selects a split model with its first file, so @selected is the whole model even
// when they said "the selected one's 1 号". Which parts they mean is for the Agent
// to read: a merge is free and keeps its sources, so a return too many costs a
// round and no more. "" lets the merge go on.
func (executor *Executor) mergedWhole(ctx context.Context, command chat.ToolCommand, latest int) string {
	config, template := command.Tool.Processing, executor.chat.Processing.MergeWhole
	if template == "" || config == nil || config.SourceAssetsArgument == "" {
		return ""
	}
	var arguments map[string]json.RawMessage
	var names []string
	if json.Unmarshal(command.Call.Arguments, &arguments) != nil || json.Unmarshal(arguments[config.SourceAssetsArgument], &names) != nil {
		return ""
	}
	mentioned := executor.mentionsParts(command.History[latest].Content)
	if earlier := executor.latestUserIndex(command.History, latest); !mentioned && earlier >= 0 && executor.answersCard(ctx, command) {
		mentioned = executor.mentionsParts(command.History[earlier].Content)
	}
	if !mentioned {
		return ""
	}
	contract := modelSourceContract{VariantPreference: config.SourceVariantPreference, SourceRequired: config.Messages.SourceRequired,
		SourceNotFound: config.Messages.SourceNotFound, SourceNotReady: config.Messages.SourceNotReady}
	var sources, all []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		if _, _, _, onePart := executor.partToken(name); onePart || name == "" {
			continue
		}
		source, file, rejection, err := executor.resolveModelSource(ctx, command, name, "", contract)
		if err != nil || rejection != nil {
			continue // A saved file, or a name the merge itself refuses.
		}
		parts := splitParts(source)
		if len(parts) == 0 || file != parts[0].ID {
			continue
		}
		handle := handleOf(command, source.ID)
		sources = append(sources, handle)
		for _, part := range parts {
			all = append(all, partName(handle, part.Ordinal))
		}
	}
	if len(sources) == 0 {
		return ""
	}
	return executor.fillText(command, template, "{parts}", strings.Join(all, ", "), "{source}", strings.Join(sources, ", "))
}

// mentionsParts reports a text with a part number or a word for a part in it. One
// that asks for every part and writes no number does not count.
func (executor *Executor) mentionsParts(text string) bool {
	text = answerText(text)
	words := executor.chat.Processing.PartAnswer
	if slices.ContainsFunc(executor.numbersIn(text), func(mention numberMention) bool {
		return mention.clear || mention.numbered || mention.ordinal
	}) {
		return true
	}
	return slices.ContainsFunc(words.PartWords, func(word string) bool { return strings.Contains(text, strings.ToLower(word)) }) &&
		executor.readsAll(text, words.WholeWords) != partPicked
}
