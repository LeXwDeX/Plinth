package generationtool

import (
	"context"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/catalog"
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
	// joinsNumbers is what may stand between two numbers of one list ("3 号和 1 号").
	joinsNumbers = regexp.MustCompile(`^\s*号?\s*(?:和|跟|与|及|或|、|/|&|and|or)\s*第?\s*(?:part)?(?:@[a-z]+[0-9]*)?\s*#?\s*$`)
	latinWord    = regexp.MustCompile(`[a-z']+`)
)

// plainMarks writes the marks and the traditional characters of the words these
// readings use as the Catalog does ("先別", "多少錢", #1501).
var plainMarks = strings.NewReplacer("’", "'", "＃", "#",
	"別", "别", "錢", "钱", "價", "价", "費", "费", "確", "确", "認", "认", "報", "报", "謝", "谢", "還", "还", "慮", "虑", "讓", "让",
	"換", "换", "貼", "贴", "圖", "图", "積", "积", "點", "点", "貴", "贵", "號", "号", "個", "个", "給", "给", "這", "这", "幾", "几",
	"動", "动", "綁", "绑", "減", "减", "須", "须", "沒", "没", "決", "决", "問", "问", "說", "说", "訴", "诉", "時", "时", "後", "后",
	"稍候", "稍等", "開", "开", "暫", "暂", "緩", "缓", "為", "为", "無", "无", "論", "论", "關", "关", "係", "系", "聲", "声", "會", "会",
	"屬", "属", "紋", "纹", "顏", "颜", "藍", "蓝", "綠", "绿", "夠", "够", "嗎", "吗", "預", "预", "餘", "余", "額", "额", "準", "准", "紅", "红", "銀", "银", "頭", "头", "條", "条", "過", "过", "來", "来",
	"丟", "丢", "麼", "么", "們", "们", "體", "体", "劃", "划", "勢", "势", "單", "单", "發", "发", "變", "变", "響", "响", "壞", "坏", "塊", "块", "處", "处", "對", "对",
	"將", "将", "態", "态", "總", "总", "執", "执", "撲", "扑", "損", "损", "構", "构", "標", "标", "樣", "样", "澤", "泽", "淺", "浅", "煩", "烦", "狀", "状", "現", "现",
	"畫", "画", "種", "种", "纖", "纤", "約", "约", "線", "线", "組", "组", "細", "细", "經", "经", "絨", "绒", "結", "结", "維", "维", "綢", "绸", "膩", "腻", "艷", "艳",
	"節", "节", "覺", "觉", "記", "记", "許", "许", "話", "话", "請", "请", "調", "调", "謂", "谓", "講", "讲", "質", "质", "輪", "轮", "運", "运", "跡", "迹", "選", "选",
	"鋼", "钢", "鈕", "钮", "銅", "铜", "鏽", "锈", "銹", "锈", "鍵", "键", "長", "长", "隨", "随", "難", "难", "顆", "颗", "題", "题", "鮮", "鲜", "黃", "黄", "絲", "丝",
	"醜", "丑", "著", "着", "與", "与", "數", "数")

// plainWords adds to the words of a Catalog how answerText writes them, so that
// "等我確認" in a custom one still matches.
func plainWords(words []string) []string {
	plain := slices.Clone(words)
	for _, word := range words {
		if written := plainMarks.Replace(strings.ToLower(word)); written != strings.ToLower(word) && !slices.Contains(plain, written) {
			plain = append(plain, written)
		}
	}
	return plain
}

// plainChat is the schema with plainWords for the lists answerText is read with.
func plainChat(schema catalog.ChatSchema) catalog.ChatSchema {
	schema.Processing.ModelStepWords = plainWords(schema.Processing.ModelStepWords)
	plainLists(reflect.ValueOf(&schema.Processing.PartAnswer).Elem())
	return schema
}

// plainLists is plainWords for every list of a struct of word lists.
func plainLists(lists reflect.Value) {
	for index := range lists.NumField() {
		switch field := lists.Field(index); field.Kind() {
		case reflect.Struct:
			plainLists(field)
		case reflect.Slice:
			if words, isWords := field.Interface().([]string); isWords {
				field.Set(reflect.ValueOf(plainWords(words)))
			}
		case reflect.Map:
			if steps, isSteps := field.Interface().(map[string][]string); isSteps {
				plain := make(map[string][]string, len(steps))
				for step, words := range steps {
					plain[step] = plainWords(words)
				}
				field.Set(reflect.ValueOf(plain))
			}
		}
	}
}

// answerText is a lower-case text with Chinese part numbers in digits ("第一个",
// "三号"); "一个" counts something and stays.
func answerText(text string) string {
	text = plainMarks.Replace(strings.ToLower(text))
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
// "3 天"), is none; "part3" is one, and "第 3 个" or "第三" when nothing else is counted.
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
		if mention.ordinal && !mention.numbered {
			// "第 3 个方案" and "第一版" count something else.
			rest := next
			if counted == '个' {
				rest = strings.TrimLeft(next[size:], " ")
			}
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
		declined := false
		for at := index; at < len(mentions); at++ {
			next := len(text)
			if at+1 < len(mentions) {
				next = mentions[at+1].start
			}
			// "3 号和 1 号都不要" declines both.
			if declined = executor.partDeclinedAt(text, mentions[at], next); declined || !joinsNumbers.MatchString(text[mentions[at].end:next]) {
				break
			}
		}
		if declined {
			reading = partNotPicked
		} else if picks(mention) {
			return partPicked
		}
	}
	return reading
}

// declinedBefore reports a negation in the text of a clause before a name that
// declines the name. rest is all the text after the name.
func (executor *Executor) declinedBefore(before, rest string) bool {
	at := lastWordEnd(before, executor.partNegations())
	if at < 0 {
		return false
	}
	between := before[at:]
	if executor.sparesOthers(between, rest) {
		return false
	}
	if target := namedTarget.FindStringIndex(between); target != nil {
		// "不要 1 号用 3 号" turns to another one, "不要 1 号和 3 号" goes on.
		return !slices.ContainsFunc(executor.chat.Processing.PartAnswer.TurnWords, func(word string) bool {
			return containsWord(between[target[1]:], strings.ToLower(word))
		})
	}
	// A Latin word is about as long as two characters: "don't touch part 3".
	return utf8.RuneCountInString(strings.ReplaceAll(latinWord.ReplaceAllString(between, "xx"), " ", "")) <= negationWindow
}

func (executor *Executor) partNegations() []string {
	if words := executor.chat.Processing.PartAnswer.NegationWords; len(words) > 0 {
		return words
	}
	return executor.chat.Choice.MentionNegations
}

// lastClause is what a text says after its last clause end.
func lastClause(text string) string {
	for end := clauseEnd(text, clauseEnds); end >= 0; end = clauseEnd(text, clauseEnds) {
		_, size := utf8.DecodeRuneInString(text[end:])
		text = text[end+size:]
	}
	return text
}

// modelDeclined reports a text that writes a model only to decline it ("不要用
// @model1"). "不要 @model1 的贴图" is about its texture, and "@model1#2" about a part.
func (executor *Executor) modelDeclined(text, handle string) bool {
	text, handle = answerText(text), strings.ToLower(handle)
	declined := false
	for offset := 0; handle != ""; {
		at := strings.Index(text[offset:], handle)
		if at < 0 {
			break
		}
		start, end := offset+at, offset+at+len(handle)
		offset = end
		if end < len(text) && text[end] >= '0' && text[end] <= '9' {
			continue // Another model: @model12 is not @model1.
		}
		after := strings.TrimLeft(text[end:], " \u00a0\u3000")
		if strings.HasPrefix(after, "#") || strings.HasPrefix(after, "的") || strings.HasPrefix(after, "'s") || !executor.declinedBefore(lastClause(text[:start]), after) {
			return false
		}
		declined = true
	}
	return declined
}

// partDeclinedAt reports a number the sentence declines or only asks about: a
// negation before it ("不要 3 号") or right after it ("3 号不要", "3 号，不要"), or
// a question in its clause. A no about its look or its result, and a question
// about its state, decline nothing when a request for the step follows
// (processing_part_request.go). next is where the following number starts.
func (executor *Executor) partDeclinedAt(text string, mention numberMention, next int) bool {
	words := executor.chat.Processing.PartAnswer
	before, rest := lastClause(text[:mention.start]), text[mention.end:]
	after, following, asks := rest, "", false
	if end := clauseEnd(rest, clauseEnds); end >= 0 {
		mark, size := utf8.DecodeRuneInString(rest[end:])
		asks = mark == '？' || mark == '?'
		after, following = rest[:end], rest[end+size:]
	}
	has, clause := hasWord, before+" "+after
	if executor.waivesPrice(clause) && executor.asksForAnother(clause, following, mention.number) {
		return true // "3 号多少钱都行，2 号换贴图".
	}
	alone := next >= mention.end+len(after) // No other number is in this clause.
	if has(clause, words.QuestionWords) && !executor.waivesPrice(clause) {
		return !alone || !executor.asksStateOnly(before, after) || executor.declinedBefore(before, rest) || !executor.requested(following)
	}
	// "3 号？" and "3 号是尾巴吗" ask; "能给 3 号换贴图吗？" asks for the step.
	if asks = asks || strings.HasSuffix(strings.TrimSpace(after), "吗"); asks && (!has(clause, executor.chat.Processing.ModelStepWords) || executor.asksOutcome(clause)) {
		return true
	}
	if executor.declinedBefore(before, rest) {
		return true
	}
	if end := next - mention.end; end < len(after) {
		after = after[:max(end, 0)]
	}
	if at, negation := firstWord(after, executor.partNegations()); at >= 0 {
		refused := strings.TrimSpace(after[at+len(negation):])
		if next < len(text) && refused == "" && endsWith(before, words.TurnWords) {
			return false // "要 3 号不要 1 号": the no is about the next one.
		}
		if saysDegree(refused) {
			return false // "3 号不要太亮" says how to do it.
		}
		if alone && (executor.isVerdict(negation) && strings.Trim(refused, "了 ") == "" && !executor.judgesChoice(before) || executor.refusesLook(negation, refused)) && executor.requested(following) {
			return false // "3 号不对，重新贴图", "3 号不要金属感，换成木纹".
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
	later := "" // Nothing is requested after "不对？".
	if end := clauseEnd(following, clauseEnds); end >= 0 {
		if mark, size := utf8.DecodeRuneInString(following[end:]); mark != '？' && mark != '?' {
			later = following[end+size:]
		}
		following = following[:end]
	}
	at, _ := firstWord(after, []string{"太", "too"})
	dislikes := at < 0 || executor.degreeOfLook(after[at:]) // "太贵了，不行" is no remark on the result.
	return executor.isRefusal(following) && !(dislikes && executor.isVerdict(following) && !executor.judgesChoice(before) && executor.requested(later))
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

// refusesAll reports a clause that only says no to every part ("全部都不要").
func (executor *Executor) refusesAll(clause string) bool {
	words := executor.chat.Processing.PartAnswer
	clause = strings.TrimSpace(clause)
	for _, word := range append(slices.Clone(words.WholeWords), words.AllWords...) {
		if rest, found := strings.CutPrefix(clause, strings.ToLower(word)); found && executor.isRefusal(strings.TrimPrefix(strings.TrimSpace(rest), "都")) {
			return true
		}
	}
	rest, found := strings.CutPrefix(clause, "都")
	return found && executor.isRefusal(rest)
}

// isRefusal reports a clause that only says no.
func (executor *Executor) isRefusal(clause string) bool {
	clause = strings.TrimRight(strings.TrimSpace(clause), "吧啊呀哦啦呢 ")
	return clause != "" && slices.ContainsFunc(executor.chat.Processing.PartAnswer.RefusalWords, func(word string) bool { return clause == strings.ToLower(word) })
}

// refuses reports an answer that starts with a no ("不", "不用改，还是原来那个"):
// it agrees to nothing the question proposed (#1467). A card's answer is an
// option's label, not the person's own no.
func (executor *Executor) refuses(ctx context.Context, command chat.ToolCommand, text string, source generation.TaskID, part int) bool {
	text = strings.TrimSpace(answerText(text))
	first, following := text, ""
	if end := clauseEnd(text, clauseEnds); end >= 0 {
		first, following = text[:end], text[end:]
	}
	if executor.isRefusal(first) && hasWord(first, executor.chat.Processing.PartAnswer.PriceRemarks) && executor.agreesAfter(following, executor.askedBefore(command), func(clause string) bool {
		return executor.namesAnotherTarget(clause, calledModel{handle: strings.ToLower(handleOf(command, source))}, part)
	}) {
		return false
	}
	return (executor.isRefusal(first) || executor.refusesAll(first) || slices.ContainsFunc(executor.chat.Processing.PartAnswer.RefusalOpenings, func(opening string) bool {
		return strings.HasPrefix(text, strings.ToLower(opening))
	})) && !executor.answersCard(ctx, command)
}

// agreesAfter reports a yes, or the request once more, behind a remark on the
// price: "有点贵，不过换吧". A question ("太贵了，可以吗？") or a later no is none;
// one about another model or part ("换吧，2 号多少钱？") changes nothing.
func (executor *Executor) agreesAfter(text, asked string, another func(string) bool) bool {
	yes := executor.chat.Processing.PartAnswer.AgreeWords
	known := append(slices.Clone(executor.chat.Processing.PartAnswer.LeadWords), "但", "但是", "不过", "还是", "也", "吧", "了", "我", "付费", "扣费", "but")
	agreed := false
	for text != "" {
		clause, asks := text, false
		if end := clauseEnd(text, clauseEnds); end >= 0 {
			mark, size := utf8.DecodeRuneInString(text[end:])
			clause, text, asks = text[:end], text[end+size:], mark == '？' || mark == '?'
		} else {
			text = ""
		}
		clause = strings.TrimSpace(clause)
		if another(clause) || unhurried(clause) || otherTargets.MatchString(clause) {
			continue // "其他的不用" declines the others only.
		}
		if agreed && (wishesCheaper.MatchString(clause) || asks && asksOutcome.MatchString(clause)) {
			continue // "换吧，下次便宜点" and "换吧，要多久？" take nothing back.
		}
		if _, step := firstWord(clause, executor.requestSteps()); asks && step != "" && executor.anotherStep(step, asked) {
			continue // "换贴图吧，绑骨多少钱？" asks about that step.
		}
		switch {
		case asks || strings.Contains(clause, "便宜") || executor.isRefusal(clause) || executor.refusesStep(clause, asked):
			agreed = false
		case hasWord(clause, yes) && executor.madeOf(clause, yes, known):
			agreed = true
		case executor.saysHow(clause):
			agreed = true // "有点贵，别用金色".
		case executor.agreesToStep(clause, asked), delivery.MatchString(clause), asksLook.MatchString(clause):
			agreed = true // "有点贵，就减面吧", "有点贵，尽快".
		case executor.asksAgain(clause):
			// "太贵了，绑骨吧" asks for that step, not for the one the price was about.
			if _, step := firstWord(clause, executor.requestSteps()); step == "" || !executor.anotherStep(step, asked) {
				agreed = true
			}
		}
	}
	return agreed
}

// unhurried reports "不急" on its own: no haste, not a no to what was asked for.
func unhurried(clause string) bool {
	return strings.TrimRight(clause, "吧啊呀哦啦呢的 ") == "不急"
}

// saysHow reports a clause that only asks for a look or rules one out.
func (executor *Executor) saysHow(clause string) bool {
	if executor.degreeOfLook(clause) || executor.isLook(clause) {
		return true
	}
	if wanted, found := cutWord(clause, []string{"用", "要", "做成"}); found && executor.isLook(wanted) {
		return true
	}
	at, negation := firstWord(clause, executor.partNegations())
	if at != 0 {
		return false
	}
	return executor.refusesLook(negation, clause[len(negation):]) || (negation == "别用" || negation == "不用") && executor.isLook(clause[len(negation):])
}

// refusesStep reports a no to the step itself: "那就不换", "不做这个了", "不换贴图",
// not "别用金色", which says how to do it, nor "不要绑骨" when asked is for a texture.
func (executor *Executor) refusesStep(clause, asked string) bool {
	words := executor.chat.Processing.PartAnswer
	at, negation := firstWord(clause, executor.partNegations())
	if at < 0 {
		return false
	}
	rest := clause[at+len(negation):]
	if _, step := firstWord(rest, executor.requestSteps()); step != "" && executor.anotherStep(step, asked) {
		return false
	}
	// "绑骨算了" is about that step, "绑骨可以贴图不要" is not.
	if _, step := firstWord(clause[:at], executor.requestSteps()); step != "" && executor.anotherStep(step, asked) &&
		executor.madeOf(clause[:at], []string{step}, words.LeadWords) {
		return false
	}
	return executor.madeOf(rest, executor.requestSteps(), words.LeadWords, words.TailWords, []string{"了", "个"})
}

// askedBefore is the person's message before their latest one, as answerText.
func (executor *Executor) askedBefore(command chat.ToolCommand) string {
	latest := executor.latestUserIndex(command.History, len(command.History))
	if latest < 0 {
		return ""
	}
	if earlier := executor.latestUserIndex(command.History, latest); earlier >= 0 {
		return answerText(command.History[earlier].Content)
	}
	return ""
}

// readsAll is what a text says about every part, read from the words that mean
// all of them: "全部都不要" and "每个部件多少面？" agree to none.
func (executor *Executor) readsAll(text string, all []string) partReading {
	text = answerText(text)
	numbers := executor.numbersIn(text)
	reading := partUnwritten
	for _, word := range all {
		word = strings.ToLower(word)
		at := strings.Index(text, word)
		if at < 0 || !containsWord(text, word) {
			continue
		}
		start, end, next := 0, at+len(word), len(text)
		for _, mention := range numbers {
			if mention.end <= at {
				start = mention.end // "除了 1 号都要" declines that one only.
			} else if mention.start >= end {
				next = min(next, mention.start)
			}
		}
		if executor.negatedAt(text[start:], at-start) || executor.partDeclinedAt(text[start:], numberMention{start: at - start, end: end - start}, next-start) {
			reading = partNotPicked
			continue
		}
		return partPicked
	}
	return reading
}

// picksAll reports an answer that means every part of the model: "都要" after a
// question about the whole, "整个模型都换" after one about a part as well.
func (executor *Executor) picksAll(text string, asked []int) bool {
	words := executor.chat.Processing.PartAnswer
	if executor.readsAll(text, words.WholeWords) == partPicked {
		return true
	}
	// A number says which ones; "除了 1 号都要" declines it and means the others.
	return slices.Contains(asked, 0) && executor.readsAll(text, words.AllWords) == partPicked &&
		!slices.ContainsFunc(executor.numbersIn(answerText(text)), func(mention numberMention) bool {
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
	if part == 0 && whole {
		return false // The whole was the question itself: a yes or a no settles it.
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
	if latest < 0 || command.History[latest].ServerGenerated || options.PlanContinuation != "" {
		return ""
	}
	texts := executor.chat.Processing
	origin, part, _ := executor.replyOrigin(ctx, command, arguments, source)
	// A turn on the canvas picture can take its request back too.
	if question := executor.withdrawnQuestion(ctx, command, origin, part); question != "" || options.InputSource != "" {
		return question
	}
	if handle := handleOf(command, origin.ID); texts.PartDeclined != "" && executor.modelDeclined(command.History[latest].Content, handle) {
		return executor.fillText(command, texts.PartDeclined, "{source}", handle)
	}
	if texts.PartDeclined != "" && part > 0 && hasParts(origin) {
		text, asked := command.History[latest].Content, executor.refusedParts(ctx, command, latest, origin)
		declined := executor.readsPart(text, part, true) == partNotPicked && slices.ContainsFunc(executor.numbersIn(answerText(text)), func(mention numberMention) bool {
			return mention.number == part && (len(asked) > 0 || mention.clear || mention.numbered || mention.ordinal)
		})
		// A no to the question about a part is no yes to it nor to another one. One
		// to the service the question named leaves the part agreed on.
		if declined || len(asked) > 0 && executor.refuses(ctx, command, text, origin.ID, part) && !executor.choosesPart(ctx, command, text, asked, part) &&
			!(slices.Contains(asked, part) && executor.changesService(command, latest, arguments)) {
			return executor.fillText(command, texts.PartDeclined, "{source}", partName(handleOf(command, origin.ID), part))
		}
		if !executor.answersCard(ctx, command) {
			if question := executor.unpickedPart(ctx, command, text, asked, origin, part); question != "" {
				return question
			}
		}
	}
	if texts.PartConfirmation == "" {
		return ""
	}
	return executor.otherPart(ctx, command, latest, texts.PartConfirmation)
}

// unpickedPart asks when the person's words are about other parts than the called
// one: they picked another ("2 号"), or only declined some or all of them
// ("不要 1 号") and nobody asked them about this one yet. "" lets it go on.
func (executor *Executor) unpickedPart(ctx context.Context, command chat.ToolCommand, text string, asked []int, source generation.Task, part int) string {
	texts, parts := executor.chat.Processing, splitParts(source)
	proposed, whole := slices.Contains(asked, part), slices.Contains(asked, 0)
	read := func(part int) partReading {
		return executor.readsPartIn(text, part, func(mention numberMention) bool {
			// A bare number answers a question about the whole only.
			return whole || mention.clear || mention.numbered && (len(asked) == 0 || !executor.listsOption(command, part))
		})
	}
	if len(parts) == 0 || read(part) == partPicked || executor.choosesPart(ctx, command, text, asked, part) {
		return ""
	}
	handle := handleOf(command, source.ID)
	var picked []string
	left, declined := 0, false
	for _, other := range parts {
		switch reading := read(other.Ordinal); {
		case reading == partPicked:
			picked = append(picked, partName(handle, other.Ordinal))
		case reading == partNotPicked && slices.ContainsFunc(executor.numbersIn(answerText(text)), func(mention numberMention) bool {
			return mention.number == other.Ordinal && (whole || mention.clear || mention.numbered || mention.ordinal)
		}):
			declined = true
		default:
			left++
		}
	}
	if len(picked) > 0 && texts.PartConfirmation != "" {
		return executor.fillText(command, texts.PartConfirmation, "{parts}", strings.Join(picked, ", "), "{source}", partName(handle, part))
	}
	words := texts.PartAnswer
	all := executor.readsAll(text, append(slices.Clone(words.WholeWords), words.AllWords...))
	// One part left is the one they mean; "第 3 个颜色" counts something else.
	unclear := declined && left > 1 && all != partPicked || all == partNotPicked ||
		len(asked) > 0 && executor.readsPart(text, part, true) == partUnwritten && strings.Contains(strings.ReplaceAll(answerText(text), " ", ""), "第"+strconv.Itoa(part)+"个")
	if !proposed && unclear {
		return executor.fillText(command, texts.PartDeclined, "{source}", partName(handle, part))
	}
	return ""
}

// changesService reports a call that names a service none of this tool's refused
// calls in the reply before the person's latest message named.
func (executor *Executor) changesService(command chat.ToolCommand, latest int, arguments map[string]json.RawMessage) bool {
	choice := command.Tool.Processing.Choice
	if choice == nil {
		return false
	}
	requested := rawString(arguments[choice.OfferingArgument])
	if requested == "" {
		return false // Leaving the service out names no other one.
	}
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
