package generationtool

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// #1487, #1490: a request for the step beside a no or a question that is about
// something else. Each reading needs the words of chat.processing.part_answer
// for all of it; whatever they do not cover stays a no, and the person is asked.

func hasWord(text string, words []string) bool {
	return slices.ContainsFunc(words, func(word string) bool { return containsWord(text, strings.ToLower(word)) })
}

// cutWord takes the longest of the words off the start of a lower-case text. A
// Latin one must end there, a plural "s" allowed.
func cutWord(text string, words []string) (rest string, found bool) {
	letter := func(text string) bool { return text != "" && text[0] >= 'a' && text[0] <= 'z' }
	text = strings.TrimSpace(text)
	length := 0
	for _, word := range words {
		word = strings.ToLower(word)
		after, ok := strings.CutPrefix(text, word)
		if !ok || len(word) <= length {
			continue
		}
		if letter(word) && letter(after) {
			if after = after[1:]; text[len(word)] != 's' || letter(after) {
				continue
			}
		}
		rest, length = after, len(word)
	}
	return strings.TrimSpace(rest), length > 0
}

// cutKept takes what a no leaves alone off the start of a text: a verb, then
// other parts or things that are no step on this one ("动其他部件", "改形状和比例").
func (executor *Executor) cutKept(text string) (rest string, found bool) {
	words := executor.chat.Processing.PartAnswer
	if after, ok := cutWord(text, words.KeptVerbs); ok {
		text = after
	}
	kept := slices.Concat(words.OtherWords, words.KeptWords, words.WholeWords)
	for {
		if after, ok := cutWord(text, kept); ok {
			text, found = after, true
		} else if after, ok := cutWord(text, append([]string{"的", "和", "跟", "与", "或", "、", "任何", "the", "and", "or", "any"}, words.PartWords...)); ok {
			text = after
		} else {
			return strings.TrimSpace(text), found
		}
	}
}

// sparesOthers reports a no before a part that is about something else, after
// which the clause turns to the part: "不要动其他部件只换 3 号", "不要改形状给 3 号换贴图".
// "不要动其他部件和 3 号" goes on, and "不要改用 3 号" is about the part.
func (executor *Executor) sparesOthers(between, after string) bool {
	rest, found := executor.cutKept(modelBefore.ReplaceAllString(between, ""))
	if !found {
		return false
	}
	words := executor.chat.Processing.PartAnswer
	if _, turns := cutWord(rest, words.PartTurns); turns {
		return true
	}
	_, leads := cutWord(rest, words.LeadWords)
	return leads && hasWord(rest+" "+after, executor.chat.Processing.ModelStepWords)
}

func saysDegree(text string) bool {
	return slices.ContainsFunc([]string{"太", "超过", "那么", "这么", "too "}, func(degree string) bool { return strings.HasPrefix(text, degree) })
}

// isLook reports a text that is a look or a material and nothing else: "金属感"
// is one, "处理" or "换颜色" is something not to do.
func (executor *Executor) isLook(text string) bool {
	text, _ = strings.CutPrefix(strings.Trim(text, "的了吧 "), "有")
	for _, this := range []string{"这种", "那种", "any "} {
		text = strings.TrimPrefix(text, this)
	}
	rest, found := cutWord(text, executor.chat.Processing.PartAnswer.LookWords)
	return found && rest == ""
}

// refusesLook reports a no to a look ("不要金属感"); "留着木纹" keeps one.
func (executor *Executor) refusesLook(negation, refused string) bool {
	return slices.Contains(executor.chat.Processing.PartAnswer.LookNegations, negation) && executor.isLook(refused)
}

func (executor *Executor) isVerdict(text string) bool {
	rest, found := cutWord(text, executor.chat.Processing.PartAnswer.VerdictWords)
	return found && rest == ""
}

// asksStateOnly reports a question about how this one part is ("为什么是灰色的"),
// not about which part it is ("2 号和 3 号哪个是头") or another model.
func (executor *Executor) asksStateOnly(before, after string) bool {
	words := executor.chat.Processing.PartAnswer
	clause := modelBefore.ReplaceAllString(before, "") + " " + after
	return hasWord(clause, words.StateQuestions) && !strings.Contains(clause, "@") && len(executor.numbersIn(clause)) == 0 &&
		!hasWord(clause, slices.DeleteFunc(slices.Clone(words.QuestionWords), func(word string) bool { return slices.Contains(words.StateQuestions, word) }))
}

// asksOutcome reports a question about what a step would do: "换贴图会变形吗",
// not "能换贴图吗".
func (executor *Executor) asksOutcome(clause string) bool {
	at, step := firstWord(clause, executor.chat.Processing.ModelStepWords)
	return at >= 0 && hasWord(clause[at+len(step):], executor.chat.Processing.PartAnswer.OutcomeWords)
}

// requested reports that the clauses after one about a part ask for the step on
// it. A remark on it may come first ("太暗了，重新贴图"). What follows the request
// may only say how to do it or what to leave alone: "先报价", "等我确认" or words
// the Catalog does not know leave it a question.
func (executor *Executor) requested(text string) bool {
	words, found := executor.chat.Processing.PartAnswer, false
	for text != "" {
		clause, asks := text, false
		if end := clauseEnd(text, clauseEnds); end >= 0 {
			mark, size := utf8.DecodeRuneInString(text[end:])
			clause, text, asks = text[:end], text[end+size:], mark == '？' || mark == '?'
		} else {
			text = ""
		}
		clause = strings.TrimSpace(clause)
		negated, _ := firstWord(clause, executor.partNegations())
		switch {
		case clause == "":
		case asks:
			return false
		case negated < 0 && executor.requestsStep(clause):
			found = true
		case found:
			if !executor.keepsRequest(clause) {
				return false
			}
		case negated >= 0 || !saysDegree(clause) || hasWord(clause, words.OtherWords) || strings.Contains(clause, "@") || len(executor.numbersIn(clause)) > 0:
			return false
		}
	}
	return found
}

// keepsRequest reports a clause after a request that only says how to do it or
// what to leave alone: "颜色深一点", "不要太亮", "不要金属感", "不要动其他部件",
// "其他部件不要动".
func (executor *Executor) keepsRequest(clause string) bool {
	words := executor.chat.Processing.PartAnswer
	at, negation := firstWord(clause, executor.partNegations())
	if at < 0 {
		return executor.madeOf(clause, words.LookWords, words.TailWords, words.KeptWords)
	}
	before, refused := strings.TrimSpace(clause[:at]), strings.TrimSpace(clause[at+len(negation):])
	if rest, others := executor.cutKept(before); others && rest == "" {
		// Nothing but a verb may follow: "其他部件不要动" leaves them, "形状不对" judges.
		return !executor.isVerdict(negation) && (refused == "" || executor.madeOf(refused, words.KeptVerbs))
	}
	rest, others := executor.cutKept(refused)
	return before == "" && (saysDegree(refused) || executor.refusesLook(negation, refused) || others && rest == "")
}

// madeOf reports a text that is some of the words and nothing else.
func (executor *Executor) madeOf(text string, lists ...[]string) bool {
	words, more := slices.Concat(lists...), true
	for text = strings.TrimSpace(text); text != "" && more; {
		text, more = cutWord(text, words)
	}
	return more
}

// requestsStep reports a clause that asks for a step and names nothing else to
// do it on: "重新换贴图" and "给它换个贴图", not "给尾巴换贴图" or "换贴图太贵了". What
// "换成…" changes to may be another part, so it has to be a look ("换成木纹").
func (executor *Executor) requestsStep(clause string) bool {
	words := executor.chat.Processing.PartAnswer
	steps := slices.DeleteFunc(slices.Concat(words.RedoWords, executor.chat.Processing.ModelStepWords), func(word string) bool {
		return slices.Contains(words.ChangeWords, word)
	})
	for _, kind := range [][]string{steps, words.ChangeWords} {
		at, step := firstWord(clause, kind)
		if at < 0 || !executor.madeOf(clause[:at], words.LeadWords) || !executor.madeOf(clause[at+len(step):], words.LookWords, words.TailWords) {
			continue
		}
		if slices.Contains(words.ChangeWords, step) && !hasWord(clause[at:], words.LookWords) {
			continue
		}
		return true
	}
	return false
}
