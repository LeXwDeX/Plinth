package generationtool

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// #1497: a request for a paid step that the same message takes back ("给 3 号换
// 贴图，先别") or sets a condition on ("…，先报价"). It is read before the part is,
// so a request on a whole model is covered too. The words are withdraw_words,
// condition_words and hold_leads of chat.processing.part_answer.

var (
	// stepTarget is the model or part a clause names.
	stepTarget = regexp.MustCompile(`@[a-z]+[0-9]*(?:\s*#\s*[0-9]+)?|3d\s*v[0-9]+|(?:第|#)?\s*[0-9]+\s*[号个]?`)
	// asides are marks that set words apart without ending a clause elsewhere.
	asides = strings.NewReplacer("（", "，", "）", "，", "(", "，", ")", "，", "…", "，", "—", "，", "：", "，", "~", "，", " - ", "，")
)

// withdrawnQuestion is the text that stops a paid step the person's latest
// message holds back; "" lets it go on. The answer of a card is an option's label.
func (executor *Executor) withdrawnQuestion(ctx context.Context, command chat.ToolCommand, source generation.Task, part int) string {
	latest, template := executor.latestUserIndex(command.History, len(command.History)), executor.chat.Processing.PartDeclined
	if template == "" || latest < 0 || command.History[latest].ServerGenerated || command.Options.PlanContinuation != "" {
		return ""
	}
	handle := handleOf(command, source.ID)
	if !executor.withdrawn(command.History[latest].Content, strings.ToLower(handle), part) || executor.answersCard(ctx, command) {
		return ""
	}
	return executor.fillText(command, template, "{source}", partName(handle, part))
}

// withdrawnRevision is withdrawnQuestion for a revision after which a plan has
// paid steps to run.
func (executor *Executor) withdrawnRevision(ctx context.Context, command chat.ToolCommand, plan processing.Plan, steps []processing.Step) (string, error) {
	if !slices.ContainsFunc(steps, func(step processing.Step) bool {
		return step.State != processing.Succeeded && step.State != processing.Skipped &&
			slices.ContainsFunc(executor.availableOfferings(step.Capability), func(offering generation.Offering) bool {
				return offering.ID == step.OfferingID && chargesForModel(offering)
			})
	}) {
		return "", nil
	}
	source, err := executor.gateway.Get(ctx, plan.OwnerID, plan.SourceTaskID)
	if err != nil {
		return "", err
	}
	return executor.withdrawnQuestion(ctx, command, source, assetPart(source, string(plan.SourceAssetID))), nil
}

// withdrawn reports a text that holds back the step it asks for. A condition
// does wherever it stands; a withdrawal does until another request follows, and
// only after something: "算了，用 Tripo" opens with one and goes on.
func (executor *Executor) withdrawn(text, handle string, part int) bool {
	words := executor.chat.Processing.PartAnswer
	if len(words.WithdrawWords)+len(words.ConditionWords) == 0 {
		return false
	}
	text = asides.Replace(answerText(text))
	held := false
	for first := true; text != ""; {
		clause, asks := text, false
		if end := clauseEnd(text, clauseEnds); end >= 0 {
			mark, size := utf8.DecodeRuneInString(text[end:])
			clause, text, asks = text[:end], text[end+size:], mark == '？' || mark == '?'
		} else {
			text = ""
		}
		if clause = strings.TrimSpace(clause); clause == "" {
			continue
		}
		another := executor.namesAnotherTarget(clause, handle, part)
		opens := executor.holds(clause, words.ConditionWords, false, !another)
		if opens || executor.holdsAfterStep(clause, words.ConditionWords, first) {
			return true
		}
		switch {
		case another:
		case executor.holdsAfterStep(clause, words.WithdrawWords, first),
			(!first || strings.Trim(text, clauseEnds+" ") == "") && executor.holds(clause, words.WithdrawWords, false, true),
			!first && executor.isRefusal(clause):
			held = true
		case held && !asks && executor.asksAgain(clause):
			held = false
		}
		first = false
	}
	return held
}

// namesAnotherTarget reports a clause about another part or model than the called
// one ("2 号先别动").
func (executor *Executor) namesAnotherTarget(clause, handle string, part int) bool {
	if strings.HasPrefix(handle, "@") && strings.Contains(clause, "@") && !mentions(clause, handle) {
		return true
	}
	numbers := slices.DeleteFunc(executor.numbersIn(clause), func(mention numberMention) bool {
		return !mention.clear && !mention.numbered && !mention.ordinal
	})
	return len(numbers) > 0 && !slices.ContainsFunc(numbers, func(mention numberMention) bool { return mention.number == part })
}

// holds reports a text that starts with one of the words, after nothing but
// leads, the target and, behind a step, how it is to look. "先别动其他部件" and
// "先别太亮" hold nothing back.
func (executor *Executor) holds(text string, held []string, afterStep, target bool) bool {
	words := executor.chat.Processing.PartAnswer
	leads := slices.Concat(words.HoldLeads, words.LeadWords)
	if afterStep {
		leads = slices.Concat(leads, words.LookWords, words.TailWords, words.PartWords, words.FollowWords, []string{"个"})
	}
	for text = strings.TrimSpace(text); text != ""; {
		if rest, found := cutWord(text, held); found {
			kept, others := executor.cutKept(rest)
			return !(executor.degreeOfLook(rest) || executor.isLook(rest) || others && kept == "")
		}
		if at := stepTarget.FindStringIndex(text); target && at != nil && at[0] == 0 {
			text = strings.TrimSpace(text[at[1]:])
		} else if rest, found := cutWord(text, leads); found {
			text = rest
		} else {
			return false
		}
	}
	return false
}

// holdsAfterStep is holds right after a step in the same clause ("换贴图先别").
// A later clause that starts with a step is about that one ("…，绑骨先别做").
func (executor *Executor) holdsAfterStep(clause string, held []string, first bool) bool {
	words := executor.chat.Processing.PartAnswer
	steps := slices.Concat(executor.requestSteps(), words.ChangeWords, words.KeptVerbs)
	for offset := 0; ; {
		at, step := firstWord(clause[offset:], steps)
		if at < 0 {
			return false
		}
		start := offset + at
		if offset = start + len(step); (first || start > 0) && executor.holds(clause[offset:], held, true, true) {
			return true
		}
	}
}

// asksAgain reports a clause that asks for the step once more or picks its
// target, in words the Catalog knows: "还是给 3 号换贴图吧", "3 号". "我确认了再换贴图"
// still waits.
func (executor *Executor) asksAgain(clause string) bool {
	words := executor.chat.Processing.PartAnswer
	rest := stepTarget.ReplaceAllString(clause, " ")
	steps := slices.Concat(executor.requestSteps(), words.ChangeWords)
	known := slices.Concat(steps, words.LeadWords, words.TurnWords, words.FollowWords, words.PartWords, words.TailWords, []string{"还是"})
	if hasWord(rest, steps) {
		known = slices.Concat(known, words.LookWords, words.KeptWords)
	} else if rest == clause {
		return false
	}
	return executor.madeOf(rest, slices.DeleteFunc(known, func(word string) bool { return slices.Contains(sequenceWords, word) }))
}
