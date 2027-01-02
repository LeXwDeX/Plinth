package generationtool

import (
	"context"
	"encoding/json"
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

// maxHoldLeads bounds the words between a step and what holds it back, maxSteps
// the steps read in one clause: a long run of one word would take minutes.
const (
	maxHoldLeads = 12
	maxSteps     = 20
)

var (
	// versionTarget is a model by its version, otherHandle one by any handle.
	versionTarget = regexp.MustCompile(`3d\s*v[0-9]+`)
	otherHandle   = regexp.MustCompile(`@([a-z]+)[0-9]+`)
	// stepTarget is the model or part a clause names.
	stepTarget = regexp.MustCompile(`@[a-z]+[0-9]*(?:\s*#\s*[0-9]+)?|3d\s*v[0-9]+|(?:第|#)?\s*[0-9]+\s*[号个]?`)
	// asides are marks that set words apart without ending a clause elsewhere.
	asides = strings.NewReplacer("（", "，", "）", "，", "(", "，", ")", "，", "…", "，", "—", "，", "：", "，", "~", "，", " - ", "，")
	// markedTarget is a stepTarget that cannot be an amount, as a bare number can.
	markedTarget = regexp.MustCompile(`@[a-z]+[0-9]*(?:\s*#\s*[0-9]+)?|3d\s*v[0-9]+|[第#]\s*[0-9]+|[0-9]+\s*[号个]`)
	// askFreed is a say first that the person gives up, right before the words for it.
	askFreed = regexp.MustCompile(`(?:不用|不必|无需|不需要|没必要|(?:^|[^分特])别)\s*(?:每次)?\s*(?:再|在)?\s*(?:(?:做|换)?(?:之前|前)|事前|事先|提前|先)?\s*(?:都|再)?\s*$`)
	// notBefore is a "前" that puts no look or yes before the step: a deadline
	// ("下班前") and what was said before ("按之前的要求").
	notBefore = regexp.MustCompile(`(?:下班|睡觉|今天|今晚|明天|明早|明晚|后天|晚上|中午|周末|月底|(?:周|星期)[一二三四五六日天]|[0-9]\s*点)(?:之|以)?前[^前]*$|(?:按|按照|照|照着|像|你)\s*(?:之|以)前[^前]*$`)
	// priceKnown is a price the person says they have.
	priceKnown = regexp.MustCompile(`已经|知道|清楚`)
	// amountOf is a number of credits written with a counter.
	amountOf = regexp.MustCompile(`[0-9]+\s*个\s*(?:积分|点数)`)
	// targetBefore is a part or a model right before a "、".
	targetBefore = regexp.MustCompile(`(?:@[a-z]+[0-9]*(?:\s*#\s*[0-9]+)?|[0-9]+)\s*[号个]?\s*$`)
)

// withdrawnQuestion is the text that stops a paid step the person's latest
// message holds back; "" lets it go on. The answer of a card is an option's label.
func (executor *Executor) withdrawnQuestion(ctx context.Context, command chat.ToolCommand, source generation.Task, part int) string {
	latest, template := executor.latestUserIndex(command.History, len(command.History)), executor.chat.Processing.PartDeclined
	if template == "" || latest < 0 || command.History[latest].ServerGenerated || command.Options.PlanContinuation != "" {
		return ""
	}
	handle := handleOf(command, source.ID)
	held := executor.withdrawn(command.History[latest].Content, executor.stepModel(ctx, command, source.ID, command.History[latest].Content), part)
	if !held && !executor.declinesHeld(ctx, command, source, part) || executor.answersCard(ctx, command) {
		return ""
	}
	return executor.fillText(command, template, "{source}", partName(handle, part))
}

// calledModel is how a lower-case text may name the model a step is called on,
// and the words for that step; nil for one that no words are known for.
type calledModel struct {
	handle, version string
	names           func(string) bool
	texture         bool
}

// stepNames tells the words for the step a call is for from those for others.
func (executor *Executor) stepNames(command chat.ToolCommand) func(string) bool {
	if command.Call.Name == "retexture_model" {
		return executor.asksTexture
	}
	var call struct {
		Step string `json:"step"`
	}
	if json.Unmarshal(command.Call.Arguments, &call) != nil {
		return nil
	}
	words := executor.chat.Processing.PartAnswer.CalledStepWords[call.Step]
	if len(words) == 0 {
		return nil
	}
	return func(text string) bool { return hasWord(text, words) }
}

func (executor *Executor) stepModel(ctx context.Context, command chat.ToolCommand, id generation.TaskID, text string) calledModel {
	model := calledModel{handle: strings.ToLower(handleOf(command, id)), names: executor.stepNames(command), texture: command.Call.Name == "retexture_model"}
	if versionTarget.MatchString(strings.ToLower(text)) {
		model.version = executor.versionLabels(ctx, command.OwnerID, command.SessionID)[id]
	}
	return model
}

// declinesHeld reports a no, with or without a reason ("先别，太贵了"), to the
// question about a request that the message before held back. One to a part is
// read with the part (partQuestion), which the panel and the canvas turn do not reach.
func (executor *Executor) declinesHeld(ctx context.Context, command chat.ToolCommand, source generation.Task, part int) bool {
	if part > 0 && command.Options.Harness == nil && command.Options.InputSource == "" {
		return false
	}
	latest := executor.latestUserIndex(command.History, len(command.History))
	before := executor.latestUserIndex(command.History, latest)
	if before < 0 || !executor.withdrawn(command.History[before].Content, executor.stepModel(ctx, command, source.ID, command.History[before].Content), part) ||
		!slices.ContainsFunc(command.History[before+1:latest], func(message chat.Message) bool {
			return slices.ContainsFunc(message.ToolCalls, func(call chat.ToolCall) bool { return call.TaskID == "" && call.Name == command.Call.Name })
		}) || !executor.refuses(ctx, command, command.History[latest].Content, source.ID, part) {
		return false
	}
	// "等一下，还是换贴图吧" goes on.
	return !slices.ContainsFunc(strings.FieldsFunc(answerText(command.History[latest].Content), func(mark rune) bool {
		return strings.ContainsRune(clauseEnds, mark)
	}), func(clause string) bool { return executor.asksAgain(strings.TrimSpace(clause)) })
}

// withdrawnRevision is withdrawnQuestion for a revision after which a plan has
// paid steps to run. "绑骨不做了，继续" asks for the revision that skips that step.
func (executor *Executor) withdrawnRevision(ctx context.Context, command chat.ToolCommand, plan processing.Plan, operation string, steps []processing.Step) (string, error) {
	if !slices.ContainsFunc(steps, func(step processing.Step) bool {
		return step.State != processing.Succeeded && step.State != processing.Skipped &&
			slices.ContainsFunc(executor.availableOfferings(step.Capability), func(offering generation.Offering) bool {
				return offering.ID == step.OfferingID && chargesForModel(offering)
			})
	}) {
		return "", nil
	}
	if latest := executor.latestUserIndex(command.History, len(command.History)); operation == processing.OperationSkip && latest >= 0 {
		text := answerText(command.History[latest].Content)
		if end := clauseEnd(text, clauseEnds); end >= 0 {
			clause := strings.TrimSpace(text[:end])
			if at, _ := firstWord(clause, executor.requestSteps()); at >= 0 && executor.madeOf(clause[:at], executor.chat.Processing.PartAnswer.LeadWords) {
				command.History = slices.Clone(command.History)
				_, size := utf8.DecodeRuneInString(text[end:])
				command.History[latest].Content = text[end+size:]
			}
		}
	}
	source, err := executor.gateway.Get(ctx, plan.OwnerID, plan.SourceTaskID)
	if generation.IsCode(err, generation.ErrNotFound) {
		// A later step runs on the result before it, whose source may be deleted.
		source, err = generation.Task{ID: plan.SourceTaskID}, nil
	}
	if err != nil {
		return "", err
	}
	return executor.withdrawnQuestion(ctx, command, source, assetPart(source, string(plan.SourceAssetID))), nil
}

// withdrawn reports a text that holds back the step it asks for. A condition
// does wherever it stands; a withdrawal does until another request follows, and
// only after something: "算了，用 Tripo" opens with one and goes on.
func (executor *Executor) withdrawn(text string, model calledModel, part int) bool {
	words := executor.chat.Processing.PartAnswer
	if len(words.WithdrawWords)+len(words.ConditionWords) == 0 {
		return false
	}
	text = executor.splitList(asides.Replace(answerText(text)))
	held, whole := false, text
	for first := true; text != ""; {
		start := len(whole) - len(text)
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
		earlier := whole[:start]
		another := executor.namesAnotherTarget(clause, model, part)
		// "减面前跟我确认，再换贴图" goes back to the texture after the yes.
		resumes := executor.asksLater(text, earlier, model, part)
		// "下班前跟我说一声，给 3 号减面" opens with a deadline.
		deadline := start == 0 && !strings.Contains(clause, "确认") && !strings.Contains(clause, "等我") && !hasWord(text, []string{"再", "然后", "才", "then"})
		if !another && (resumes || !executor.aboutLaterStep(clause, earlier, model)) && executor.waitsForAYes(clause, resumes && !deadline) {
			return true
		}
		if !asks && wishesCheaper.MatchString(clause) {
			first = false
			continue // "能便宜更好" is a wish, not a question.
		}
		opens := executor.holds(clause, words.ConditionWords, earlier, false, !another)
		if !another && !opens {
			opens = executor.onlyPrice(clause, earlier, asks)
		}
		if asks && !another && !opens && endsWith(clause, words.ConditionWords) {
			// "换成龙鳞贴图多少钱？", not "绑骨多少钱？".
			_, step := firstWord(clause, executor.requestSteps())
			opens = !executor.anotherStep(step, earlier)
		}
		if opens || executor.holdsAfterStep(clause, words.ConditionWords, earlier, first) {
			return true
		}
		switch {
		case another:
		case executor.holdsAfterStep(clause, words.WithdrawWords, earlier, first),
			(!first || strings.Trim(text, clauseEnds+" ") == "") && executor.holds(clause, words.WithdrawWords, earlier, false, true),
			!first && !unhurried(clause) && executor.isRefusal(clause):
			held = true
		case held && !asks && executor.asksAgain(clause):
			held = false
		}
		first = false
	}
	return held
}

// splitList ends a clause at a "、" ("换贴图、先别"), except between two parts or
// models and before another step, which the same words are about ("3 号、1 号换贴图
// 先别", "换贴图、绑骨多少钱？", "先别换贴图、绑骨"). "先给 3 号报价、再换贴图" asks
// the price on its own.
func (executor *Executor) splitList(text string) string {
	priced := slices.Concat(executor.chat.Processing.PartAnswer.PriceWords, executor.chat.Processing.PartAnswer.ConditionWords)
	var split strings.Builder
	for {
		before, after, found := strings.Cut(text, listMark)
		split.WriteString(before)
		if !found {
			return split.String()
		}
		next := strings.TrimSpace(after)
		if rest, noun := cutWord(next, executor.chat.Processing.PartAnswer.PartWords); noun {
			next = rest
		}
		at := stepTarget.FindStringIndex(next)
		stepAt, _ := firstWord(next, executor.requestSteps())
		if at != nil && at[0] == 0 && targetBefore.MatchString(before) ||
			stepAt >= 0 && executor.madeOf(next[:stepAt], executor.chat.Processing.PartAnswer.LeadWords) && !hasWord(lastClause(before), priced) {
			split.WriteString(listMark)
		} else {
			split.WriteString("，")
		}
		text = after
	}
}

// namesAnotherTarget reports a clause about another part or model than the called
// one ("2 号先别动", "3D v2 先别动"). A picture is one too ("@img3 先别用"), unless
// the clause asks for a step with it ("用 @img3 给它换贴图先别").
func (executor *Executor) namesAnotherTarget(clause string, model calledModel, part int) bool {
	if kind := otherHandle.FindStringSubmatch(model.handle); kind != nil && strings.Contains(clause, "@") && !mentions(clause, model.handle) {
		named := otherHandle.FindAllStringSubmatch(clause, -1)
		last := strings.LastIndex(clause, "@")
		if slices.ContainsFunc(named, func(other []string) bool { return other[1] == kind[1] }) || !hasWord(clause[last:], executor.requestSteps()) {
			return true
		}
	}
	if model.version != "" && versionTarget.MatchString(clause) && !namesVersion(clause, model.version) {
		return true
	}
	numbers := slices.DeleteFunc(executor.numbersIn(clause), func(mention numberMention) bool {
		return !mention.clear && !mention.numbered && !mention.ordinal
	})
	return len(numbers) > 0 && !slices.ContainsFunc(numbers, func(mention numberMention) bool { return mention.number == part })
}

// aboutLaterStep reports a clause about a step behind the one that is called
// and asked for, or agreed to, before it: "换贴图，绑骨之前跟我确认", "换贴图，之后再
// 绑骨，绑骨前跟我确认". "先绑骨再换贴图，绑骨前跟我确认" waits.
func (executor *Executor) aboutLaterStep(clause, earlier string, model calledModel) bool {
	_, step := firstWord(clause, executor.requestSteps())
	if model.names == nil || step == "" || model.names(clause) {
		return false
	}
	if at := strings.Index(earlier, step); at >= 0 {
		return model.names(earlier[:at]) || executor.saysYes(earlier[:at])
	}
	return model.names(earlier) && executor.anotherStep(step, earlier) || executor.saysYes(earlier)
}

// asksTexture reports a text that names a texture in any of the ways to ask for one.
func (executor *Executor) asksTexture(text string) bool {
	words := executor.chat.Processing.PartAnswer
	return hasWord(text, slices.Concat(words.RedoWords, words.ChangeWords)) ||
		slices.ContainsFunc([]string{"贴图", "材质", "纹理", "textur"}, func(word string) bool { return strings.Contains(text, word) })
}

// asksLater reports a text that goes back to the step that is called: "再换贴图",
// not a look for one asked for before ("贴图用蓝色", "颜色换成蓝色"), nor the
// step on another model ("再给 @model2 换贴图").
func (executor *Executor) asksLater(text, earlier string, model calledModel, part int) bool {
	words := executor.chat.Processing.PartAnswer
	return slices.ContainsFunc(strings.FieldsFunc(text, func(mark rune) bool { return strings.ContainsRune(clauseEnds, mark) }), func(clause string) bool {
		if executor.namesAnotherTarget(strings.TrimSpace(clause), model, part) {
			return false
		}
		named := strings.Contains(clause, "换") || executor.asksTexture(clause)
		if model.names != nil && !model.texture {
			named = model.names(clause) // "减面，绑骨之前跟我确认，再换贴图" does not go back to 减面.
		}
		if !named || model.names != nil && !model.names(earlier) || hasWord(clause, sequenceWords) || strings.Contains(clause, "继续") || strings.Contains(clause, "接着") {
			return named
		}
		if at, change := firstWord(clause, words.ChangeWords); at >= 0 && executor.isLook(clause[at+len(change):]) {
			return false
		}
		return strings.Contains(clause, "换") || hasWord(clause, executor.requestSteps())
	})
}

// waitsForAYes reports a clause that puts the person's yes before the step:
// "做之前跟我确认", "跟我确认了再换". "做完跟我说一声" does not wait.
func (executor *Executor) waitsForAYes(clause string, resumes bool) bool {
	words := executor.chat.Processing.PartAnswer
	if lead, look, waits := strings.Cut(clause, "等我"); waits && resumes && strings.Contains(look, "看") && !askFreed.MatchString(lead) {
		return true // "减面，做完等我看效果，再换贴图".
	}
	at, tell := firstWord(clause, words.TellWords)
	if at < 0 {
		return false
	}
	if freed := askFreed.FindStringIndex(clause[:at]); freed != nil {
		return false // "不用事前跟我确认".
	}
	after := clause[at+len(tell):]
	// "明天前跟我说一声" is a deadline, "明天前先跟我确认" and "明天前跟我确认再换" wait.
	untied := notBefore.MatchString(clause[:at]) && !resumes && !strings.Contains(clause[:at], "先") && !strings.ContainsAny(after, "再才后")
	return strings.HasPrefix(after, "了再") ||
		strings.Contains(clause[:at], "前") && !untied && !strings.HasPrefix(after, "的") && !strings.HasPrefix(after, "过")
}

// holds reports a text that starts with one of the words, after nothing but
// leads, the target and, behind a step, how it is to look. "先别动其他部件" and
// "先别太亮" hold nothing back, nor does "先别绑骨" when the text before it
// (earlier) asks for another step.
func (executor *Executor) holds(text string, held []string, earlier string, afterStep, target bool) bool {
	words := executor.chat.Processing.PartAnswer
	leads := slices.Concat(words.HoldLeads, words.LeadWords)
	if afterStep {
		leads = slices.Concat(leads, words.LookWords, words.TailWords, words.PartWords, words.FollowWords, []string{"个"})
	}
	text = strings.TrimSpace(text)
	behind := false
	for cut := 0; text != "" && cut <= maxHoldLeads; cut++ {
		if rest, found := cutWord(text, held); found {
			_, withdraws := cutWord(text, words.WithdrawWords)
			// "减面后跟我确认后再换贴图" waits for a yes; "换贴图后跟我确认一下" does not.
			after, tells := cutWord(text, words.TellWords)
			if behind && tells && !strings.Contains(after, "后") && !hasWord(after, executor.requestSteps()) {
				return false
			}
			// "加动画，先别加动画" takes back what it asked for.
			if after, waived := cutWord(rest, words.WaiveWords); waived && !(withdraws && strings.Contains(earlier, strings.TrimSpace(strings.TrimSuffix(rest, after)))) {
				return false
			}
			// "减面，明天再换贴图": the words took the "换" of the step behind them.
			if withdraws && (executor.isAnotherStep(rest, earlier) || strings.HasSuffix(strings.TrimSuffix(text, rest), "换") && executor.isAnotherStep("换"+rest, earlier)) {
				return false
			}
			kept, others := executor.cutKept(rest)
			used := ""
			if withdraws && !strings.ContainsAny(strings.TrimSuffix(text, rest), "想虑") {
				used, _ = cutWord(rest, []string{"用", "加", "带"}) // "先别用金色", not "先确认用木纹" or "再想想用木纹".
			}
			// "换成木纹，先别用木纹" takes back the look it asked for.
			rulesOut := used != "" && executor.isLook(used) && !strings.Contains(earlier, strings.Trim(used, "的了吧 "))
			return !(executor.degreeOfLook(rest) || executor.isLook(rest) || rulesOut || others && kept == "")
		}
		if at := stepTarget.FindStringIndex(text); target && at != nil && at[0] == 0 {
			text = strings.TrimSpace(text[at[1]:])
		} else if rest, found := cutWord(text, leads); found {
			lead := strings.TrimSpace(strings.TrimSuffix(text, rest))
			behind = lead == "后" || behind && lead == "再" // "换贴图后再告诉我一声".
			text = rest
		} else {
			return false
		}
	}
	return false
}

// holdsAfterStep is holds right after a step in the same clause ("换贴图先别").
// A later clause that starts with another step is about that one ("…，绑骨先别做");
// "…，换之前先问我" is about the one asked for.
func (executor *Executor) holdsAfterStep(clause string, held []string, earlier string, first bool) bool {
	words := executor.chat.Processing.PartAnswer
	steps := slices.Concat(executor.requestSteps(), words.ChangeWords, words.KeptVerbs)
	offset := 0
	for range maxSteps {
		at, step := firstWord(clause[offset:], steps)
		if at < 0 {
			return false
		}
		start := offset + at
		if offset = start + len(step); endsWith(clause[:offset], words.WaiveWords) {
			continue // "不管多少钱" names no step.
		}
		if (first || start > 0 || !executor.anotherStep(step, earlier)) && executor.holds(clause[offset:], held, earlier+clause[:offset], true, true) {
			return true
		}
	}
	return false
}

// isAnotherStep reports a text that only names a step the text before it does
// not ask for ("绑骨" after "换贴图，先别").
func (executor *Executor) isAnotherStep(text, earlier string) bool {
	words := executor.chat.Processing.PartAnswer
	for found := true; found; {
		if rest, cut := cutWord(text, slices.Concat(words.LeadWords, []string{"做", "着"})); cut {
			text = rest
		} else {
			found = false
		}
	}
	at, step := firstWord(text, executor.requestSteps())
	return at == 0 && executor.anotherStep(step, earlier) && executor.madeOf(text[len(step):], words.TailWords, []string{"了"})
}

// anotherStep reports a step that the text before it does not ask for, while it
// asks for one. The ways to ask for a texture count as one step.
func (executor *Executor) anotherStep(step, earlier string) bool {
	steps, texture := executor.requestSteps(), executor.asksTexture
	if !hasWord(step, steps) || !hasWord(earlier, steps) && !texture(earlier) {
		return false
	}
	return !containsWord(earlier, step) && !(texture(step) && texture(earlier))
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

// onlyPrice reports a clause that names the price and nothing else, behind the
// step it asks for or alone: "价格？", "费用呢", "换贴图价格？". "绑骨价格？" after
// another step is about that one, and "价格无所谓" says more. So does an amount
// that is no question ("预算 500"), a yes to the price ("就这个价格", not "我就想
// 知道价格") and "不管换贴图价格".
func (executor *Executor) onlyPrice(clause, earlier string, asks bool) bool {
	words := executor.chat.Processing.PartAnswer
	if !asks && !hasWord(clause, []string{"吗", "呢", "多少", "够不够"}) && (strings.Contains(clause, "就这个价") || strings.Contains(clause, "就这价") || executor.statesAmount(clause)) {
		return false
	}
	rest := stepTarget.ReplaceAllString(clause, " ")
	if at, step := firstWord(rest, executor.requestSteps()); at >= 0 {
		if !asks && priceKnown.MatchString(rest[:at]) && !strings.ContainsAny(rest[:at], "想要不没让得希你") {
			return false // "我已经知道换贴图价格", not "我想知道换贴图价格".
		}
		if executor.anotherStep(step, earlier) || hasWord(rest[:at], words.WaiveWords) || hasWord(rest[:at], executor.partNegations()) {
			return false
		}
		rest = rest[at+len(step):]
	}
	return hasWord(rest, words.PriceWords) && executor.madeOf(rest, words.PriceWords, words.HoldLeads, words.LeadWords,
		[]string{"呢", "吗", "呀", "啊", "是", "的", "一下", "多少", "几个", "够吗", "够不够", "the", "is", "what", "what's"})
}

// statesAmount reports a number that is no part, model or version: "预算 500".
func (executor *Executor) statesAmount(clause string) bool {
	if amountOf.MatchString(clause) {
		return true // "预算 3 个积分", not "3 个部件".
	}
	clause = markedTarget.ReplaceAllString(clause, " ")
	return slices.ContainsFunc(digitRun.FindAllStringIndex(clause, -1), func(at []int) bool {
		return !endsWith(clause[:at[0]], executor.chat.Processing.PartAnswer.PartWords)
	})
}

// asksForAnother reports that the clause after one that names no step asks for a
// step on another number in its place: not "2 号先别换贴图" or "2 号也换贴图".
func (executor *Executor) asksForAnother(clause, following string, number int) bool {
	steps := executor.requestSteps()
	if end := clauseEnd(following, clauseEnds); end >= 0 {
		following = following[:end]
	}
	if hasWord(following, executor.partNegations()) || strings.Contains(following, "也") {
		return false
	}
	return !hasWord(clause, steps) && hasWord(following, steps) && slices.ContainsFunc(executor.numbersIn(following), func(mention numberMention) bool {
		return mention.number != number && (mention.clear || mention.numbered || mention.ordinal)
	})
}

// waivesPrice reports a clause whose only question is waived: "换贴图多少钱都行".
func (executor *Executor) waivesPrice(clause string) bool {
	words := executor.chat.Processing.PartAnswer
	at, price := firstWord(clause, words.ConditionWords)
	if at < 0 {
		return false
	}
	before, after := clause[:at], clause[at+len(price):]
	_, waived := cutWord(after, words.WaiveWords)
	return (waived || endsWith(before, words.WaiveWords)) && !hasWord(before+" "+after, words.QuestionWords)
}
