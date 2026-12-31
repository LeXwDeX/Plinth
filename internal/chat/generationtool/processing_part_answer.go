package generationtool

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1475, #1467: how the person's words pick or decline a part of a split model.
// The words are chat.processing.part_answer; without them only the numbers and
// handles count, as before. When a sentence is not clear it picks nothing: one
// question too many costs less than a step paid for on the wrong part.

// partReading is what a text says about one part.
type partReading int

const (
	partUnwritten partReading = iota
	partPicked
	// partNotPicked: declined ("不要 3 号") or only asked about ("3 号多少面？").
	partNotPicked
)

// numberMention is a number that stands alone in a text. clear is one written as
// a part ("#3", "部件 3"), numbered one with a mark of its own ("3 号") or as an
// ordinal ("第 3 个"); a bare "3" is neither.
type numberMention struct {
	number, start, end       int
	clear, numbered, ordinal bool
}

var (
	chineseNumber = regexp.MustCompile(`第\s*([一二三四五六七八九十]+)|([一二三四五六七八九十]+)\s*号`)
	chineseDigits = regexp.MustCompile(`[一二三四五六七八九十]+`)
	digitRun      = regexp.MustCompile(`[0-9]+`)
	// namedTarget is a model, a part or a number, written before another one.
	namedTarget = regexp.MustCompile(`@[a-z]+[0-9]*|[0-9]+`)
	modelBefore = regexp.MustCompile(`(?:@[a-z]+[0-9]*)?\s*#?\s*$`)
)

// answerText is a lower-case text with Chinese part numbers in digits ("第一个",
// "三号"); "一个" counts something and stays.
func answerText(text string) string {
	text = strings.NewReplacer("’", "'", "＃", "#").Replace(strings.ToLower(text))
	return chineseNumber.ReplaceAllStringFunc(text, func(found string) string {
		return chineseDigits.ReplaceAllStringFunc(found, func(written string) string {
			tens, units, ten := strings.Cut(written, "十")
			digit := func(text string) int { return strings.Index("一二三四五六七八九", text)/3 + 1 }
			switch {
			case utf8.RuneCountInString(tens) > 1 || utf8.RuneCountInString(units) > 1:
				return written
			case !ten:
				return strconv.Itoa(digit(tens))
			}
			value := 10
			if tens != "" {
				value = 10 * digit(tens)
			}
			if units != "" {
				value += digit(units)
			}
			return strconv.Itoa(value)
		})
	})
}

// numbersIn finds the numbers of an answerText that stand alone. One in a word or
// in another number ("3D", "v3", "3.5", "3%"), or that counts something ("3 张",
// "3 天"), is none; "part3" is one, and "第 3 个" when nothing else is counted.
func (executor *Executor) numbersIn(text string) []numberMention {
	words := executor.chat.Processing.PartAnswer
	word := func(char byte) bool { return char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '_' }
	starts := func(text string, words []string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return strings.HasPrefix(text, strings.ToLower(word)) })
	}
	var found []numberMention
	for _, at := range digitRun.FindAllStringIndex(text, -1) {
		number, err := strconv.Atoi(text[at[0]:at[1]])
		before, after := strings.TrimSuffix(text[:at[0]], "part"), text[at[1]:]
		if err != nil || strconv.Itoa(number) != text[at[0]:at[1]] ||
			before != "" && (word(before[len(before)-1]) || before[len(before)-1] == '.') ||
			after != "" && (word(after[0]) || after[0] == '%') || len(after) > 1 && after[0] == '.' && word(after[1]) {
			continue
		}
		mention := numberMention{number: number, start: at[0], end: at[1]}
		near, next := strings.TrimRight(text[:at[0]], " "), strings.TrimLeft(after, " ")
		mention.ordinal = strings.HasSuffix(near, "第")
		mention.clear = strings.HasSuffix(near, "#") || mention.ordinal && starts(next, words.PartWords) ||
			slices.ContainsFunc(words.PartWords, func(noun string) bool { return strings.HasSuffix(near, strings.ToLower(noun)) })
		mention.numbered = strings.HasPrefix(next, "号")
		counted, size := utf8.DecodeRuneInString(next)
		if mention.ordinal && counted == '个' {
			rest := strings.TrimLeft(next[size:], " ")
			if rest == "" || clauseEnd(rest, clauseEnds+listMark) == 0 || starts(rest, words.PartWords) || starts(rest, words.FollowWords) {
				found = append(found, mention)
			}
			continue
		}
		if !strings.ContainsRune("个张种次遍套份倍步天秒分小周月年万千百元积米厘毫", counted) {
			found = append(found, mention)
		}
	}
	return found
}

// readsPart is what a text says about one part. ordinals lets "第 3 个" pick it;
// one that is declined always counts.
func (executor *Executor) readsPart(text string, part int, ordinals bool) partReading {
	return executor.readsPartIn(text, part, func(mention numberMention) bool { return ordinals || !mention.ordinal })
}

func (executor *Executor) readsPartIn(text string, part int, picks func(numberMention) bool) partReading {
	text = answerText(text)
	mentions := executor.numbersIn(text)
	reading := partUnwritten
	for index, mention := range mentions {
		if mention.number != part {
			continue
		}
		next := len(text)
		if index+1 < len(mentions) {
			next = mentions[index+1].start
		}
		if executor.partDeclinedAt(text, mention, next) {
			reading = partNotPicked
		} else if picks(mention) {
			return partPicked
		}
	}
	return reading
}

// partDeclinedAt reports a number the sentence declines or only asks about: a
// negation before it ("不要 3 号") or right after it ("3 号不要", "3 号，不要"), or
// a question in its clause. next is where the following number starts.
func (executor *Executor) partDeclinedAt(text string, mention numberMention, next int) bool {
	words := executor.chat.Processing.PartAnswer
	start := 0
	for end := clauseEnd(text[start:mention.start], clauseEnds); end >= 0; end = clauseEnd(text[start:mention.start], clauseEnds) {
		_, size := utf8.DecodeRuneInString(text[start+end:])
		start += end + size
	}
	before, rest := text[start:mention.start], text[mention.end:]
	after, following := rest, ""
	if end := clauseEnd(rest, clauseEnds); end >= 0 {
		_, size := utf8.DecodeRuneInString(rest[end:])
		after, following = rest[:end], rest[end+size:]
	}
	has := func(text string, words []string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return containsWord(text, strings.ToLower(word)) })
	}
	if has(before+" "+after, words.QuestionWords) {
		return true
	}
	negations := words.NegationWords
	if len(negations) == 0 {
		negations = executor.chat.Choice.MentionNegations
	}
	if at := lastWordEnd(before, negations); at >= 0 {
		between := before[at:]
		if target := namedTarget.FindStringIndex(between); target != nil {
			// "不要 1 号用 3 号" turns to another one, "不要 1 号和 3 号" goes on.
			return !has(between[target[1]:], words.TurnWords)
		}
		if utf8.RuneCountInString(between) <= negationWindow {
			return true
		}
	}
	if end := next - mention.end; end < len(after) {
		after = after[:max(end, 0)]
	}
	if at, negation := firstWord(after, negations); at >= 0 {
		refused := strings.TrimSpace(after[at+len(negation):])
		if next < len(text) && refused == "" && endsWith(before, words.TurnWords) {
			return false // "要 3 号不要 1 号": the no is about the next one.
		}
		between := strings.TrimPrefix(strings.TrimSpace(after[:at]), "号")
		if utf8.RuneCountInString(between) > negationWindow/2 || has(between, words.TurnWords) {
			return false
		}
		for _, noun := range append(slices.Clone(words.PartWords), "个", "的", "就", "先", "也", "都") {
			between = strings.ReplaceAll(between, strings.ToLower(noun), "")
		}
		// "3 号颜色不要太深" says how to do it, "3 号的贴图不要换" not to do it.
		return strings.TrimSpace(between) == "" || refused == "" ||
			slices.ContainsFunc(words.TurnWords, func(word string) bool { return strings.HasPrefix(refused, strings.ToLower(word)) })
	}
	if end := clauseEnd(following, clauseEnds); end >= 0 {
		following = following[:end]
	}
	return strings.TrimSpace(after) != "" && executor.isRefusal(following)
}

func lastWordEnd(text string, words []string) int {
	last := -1
	for _, word := range words {
		word = strings.ToLower(word)
		for offset := 0; word != "" && containsWord(text[offset:], word); {
			at := strings.Index(text[offset:], word)
			end := offset + at + len(word)
			if containsWord(text[offset:end], word) {
				last = max(last, end)
			}
			offset = end
		}
	}
	return last
}

// endsWith reports a word right before a number and the model it is written after.
func endsWith(text string, words []string) bool {
	text = strings.TrimSpace(modelBefore.ReplaceAllString(text, ""))
	return slices.ContainsFunc(words, func(word string) bool { return strings.HasSuffix(text, strings.ToLower(word)) })
}

func firstWord(text string, words []string) (int, string) {
	first, found := -1, ""
	for _, word := range words {
		word = strings.ToLower(word)
		if at := strings.Index(text, word); at >= 0 && containsWord(text, word) && (first < 0 || at < first || at == first && len(word) > len(found)) {
			first, found = at, word
		}
	}
	return first, found
}

// isRefusal reports a clause that only says no.
func (executor *Executor) isRefusal(clause string) bool {
	clause = strings.TrimRight(strings.TrimSpace(clause), "吧啊呀哦啦呢 ")
	return clause != "" && slices.ContainsFunc(executor.chat.Processing.PartAnswer.RefusalWords, func(word string) bool { return clause == strings.ToLower(word) })
}

// refuses reports an answer that starts with a no ("不", "不用改，还是原来那个"):
// it agrees to nothing the question proposed (#1467). A card's answer is an
// option's label, not the person's own no.
func (executor *Executor) refuses(ctx context.Context, command chat.ToolCommand, text string) bool {
	text = strings.TrimSpace(answerText(text))
	first := text
	if end := clauseEnd(text, clauseEnds); end >= 0 {
		first = text[:end]
	}
	return (executor.isRefusal(first) || slices.ContainsFunc(executor.chat.Processing.PartAnswer.RefusalOpenings, func(opening string) bool {
		return strings.HasPrefix(text, strings.ToLower(opening))
	})) && !executor.answersCard(ctx, command)
}

// picksAll reports an answer that means every part of the model: "都要" after a
// question about the whole, "整个模型都换" after one about a part as well.
func (executor *Executor) picksAll(text string, asked []int) bool {
	words := executor.chat.Processing.PartAnswer
	text = answerText(text)
	means := func(words []string) bool {
		return slices.ContainsFunc(words, func(word string) bool {
			word = strings.ToLower(word)
			at := strings.Index(text, word)
			return at >= 0 && containsWord(text, word) && !executor.negatedAt(text, at)
		})
	}
	if means(words.WholeWords) {
		return true
	}
	// A number says which ones; "除了 1 号都要" declines it and means the others.
	numbers := executor.numbersIn(text)
	return slices.Contains(asked, 0) && means(words.AllWords) && !slices.ContainsFunc(numbers, func(mention numberMention) bool {
		return executor.readsPart(text, mention.number, true) == partPicked
	})
}

// choosesPart: the person was asked about a split model or parts of it, and
// their answer picks this one ("3 号", "第 3 个", "都要"). "第 3 个" does only when
// more than one part was in question, and a number that may be an option of the
// reply ("1. 木纹 2. 石头") or of a card ("方案 3") only when the whole was.
func (executor *Executor) choosesPart(ctx context.Context, command chat.ToolCommand, answer string, asked []int, part int) bool {
	if len(asked) == 0 {
		return false
	}
	whole := slices.Contains(asked, 0)
	several := whole || slices.ContainsFunc(asked, func(other int) bool { return other != asked[0] })
	card := executor.answersCard(ctx, command)
	reading := executor.readsPartIn(answer, part, func(mention numberMention) bool {
		if mention.ordinal && !several {
			return false
		}
		return whole || !card && (mention.clear || !executor.listsOption(command, part))
	})
	if reading != partUnwritten {
		return part > 0 && reading == partPicked
	}
	return !card && executor.picksAll(answer, asked)
}

// listsOption reports that the reply before the person's latest message lists
// numbered choices and the one with this number names no part.
func (executor *Executor) listsOption(command chat.ToolCommand, number int) bool {
	latest := executor.latestUserIndex(command.History, len(command.History))
	mark := func(number int) *regexp.Regexp {
		return regexp.MustCompile(`(?:^|[\s:：，,；;。.！!？?（(])(?:方案|选项|option)?\s*` + strconv.Itoa(number) + `\s*[.、)）:：]`)
	}
	for _, message := range command.History[executor.latestUserIndex(command.History, latest)+1 : max(latest, 0)] {
		text := strings.ToLower(message.Content)
		at := mark(number).FindStringIndex(text)
		if at == nil || !mark(number-1).MatchString(text) && !mark(number+1).MatchString(text) {
			continue
		}
		item := text[at[1]:]
		if end := mark(number + 1).FindStringIndex(item); end != nil {
			item = item[:end[0]]
		}
		if !strings.Contains(item, "#") && !slices.ContainsFunc(executor.chat.Processing.PartAnswer.PartWords, func(noun string) bool {
			return containsWord(item, strings.ToLower(noun))
		}) {
			return true
		}
	}
	return false
}

// partsMeant is partsWritten without the parts the text declines or only asks about.
func (executor *Executor) partsMeant(ctx context.Context, command chat.ToolCommand, source generation.Task, text string) (parts []int, whole bool) {
	parts, whole = executor.partsWritten(ctx, command, source, text)
	return slices.DeleteFunc(parts, func(part int) bool { return executor.readsPart(text, part, true) == partNotPicked }), whole
}

// partQuestion stops a paid step on a part the person declined or only asked
// about, and one that the Agent insists on after it was handed back for being
// another part than they meant (#1475). "" lets it go on.
func (executor *Executor) partQuestion(ctx context.Context, command chat.ToolCommand, arguments map[string]json.RawMessage, source generation.Task) string {
	latest, options := executor.latestUserIndex(command.History, len(command.History)), command.Options
	if latest < 0 || command.History[latest].ServerGenerated || options.PlanContinuation != "" || options.InputSource != "" {
		return ""
	}
	texts := executor.chat.Processing
	origin, part, _ := executor.replyOrigin(ctx, command, arguments, source)
	if texts.PartDeclined != "" && part > 0 && hasParts(origin) {
		text, asked := command.History[latest].Content, executor.refusedParts(ctx, command, latest, origin)
		declined := executor.readsPart(text, part, true) == partNotPicked && slices.ContainsFunc(executor.numbersIn(answerText(text)), func(mention numberMention) bool {
			return mention.number == part && (len(asked) > 0 || mention.clear || mention.numbered || mention.ordinal)
		})
		// A no to the question about a part is no yes to it nor to another one. One
		// to the service the question named leaves the part agreed on.
		if declined || len(asked) > 0 && executor.refuses(ctx, command, text) && !executor.choosesPart(ctx, command, text, asked, part) &&
			!(slices.Contains(asked, part) && executor.changesService(command, latest, arguments)) {
			return executor.fillText(command, texts.PartDeclined, "{source}", partName(handleOf(command, origin.ID), part))
		}
	}
	if texts.PartConfirmation == "" {
		return ""
	}
	return executor.otherPart(ctx, command, latest, texts.PartConfirmation)
}

// changesService reports a call that names a service none of this tool's refused
// calls in the reply before the person's latest message named.
func (executor *Executor) changesService(command chat.ToolCommand, latest int, arguments map[string]json.RawMessage) bool {
	choice := command.Tool.Processing.Choice
	if choice == nil {
		return false
	}
	requested := rawString(arguments[choice.OfferingArgument])
	for _, message := range command.History[executor.latestUserIndex(command.History, latest)+1 : latest] {
		for _, call := range message.ToolCalls {
			var earlier map[string]json.RawMessage
			if call.TaskID == "" && call.Name == command.Tool.Name && json.Unmarshal(call.Arguments, &earlier) == nil &&
				rawString(earlier[choice.OfferingArgument]) == requested {
				return false
			}
		}
	}
	return true
}
