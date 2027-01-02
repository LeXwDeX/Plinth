package generationtool

import (
	"regexp"
	"slices"
	"strings"
)

// #1501: what people add to an answer about the price without taking their yes
// back. Each pattern is a whole clause, so that a clause that says more is asked about.
var (
	// otherTargets opens a clause about the parts that were not asked about.
	otherTargets = regexp.MustCompile(`^(?:其他|其它|其余|别的|剩下|另一个|另外)`)
	// wishesCheaper hopes for a lower price, now or next time, and asks nothing.
	wishesCheaper = regexp.MustCompile(`^(?:(?:下次|下回|以后)(?:能|可以|要是能|希望)?便宜(?:一点|点|些)?(?:吧|就好了?|就行)?|(?:要是|如果)?能?便宜(?:一点|点|些)?(?:就|会)?(?:更好|最好|就好)了?)$`)
	// asksOutcome asks how the step will go, not what it costs.
	asksOutcome = regexp.MustCompile(`^(?:大概|大约)?(?:需要|要|得)?(?:多久|多长时间)(?:能|可以)?(?:好|做完|完成)?$|^(?:大概)?(?:什么时候|啥时候)(?:能|可以)?(?:好|做完|完成)$|^会(?:不会)?失败[吗么]?$|^(?:好|行|可以)[吗么]$|^(?:行不行|好不好|能做吗|怎么样)$|^(?:颜色|之后|以后)?能改[吗么]$`)
	// delivery says when or how to hand the result over.
	delivery = regexp.MustCompile(`^(?:尽快|快点|越快越好)$|^一?(?:做|弄|换贴图|减面|绑骨)?(?:完成|完|好|出来|结束)(?:了|后|以后|之后)*就?(?:(?:告诉|通知|叫|跟|给|让|发)我(?:说|看看|一声|说一声)?|说一声|汇报一下)$|^(?:[^，]*前(?:做完|弄完|给我)|今天做完)$`)
	// asksLook says how the result is to look.
	asksLook = regexp.MustCompile(`^(?:颜色|配色|风格|细节|质感|效果|贴图|高清|做旧|鲜艳|写实)[^差少省贵便]*点$|^(?:保留|保持|别改|不改)(?:原来的|原)?(?:形状|颜色|造型|姿势)$|^(?:形状|颜色|造型|姿势)(?:不变|别变|别改)$|^(?:用|按|参考)\s*@img[0-9]+\s*做?$|^按图做$`)
)

// agreesToStep reports a yes that names the step asked about: "确认换贴图", "就减面吧".
func (executor *Executor) agreesToStep(clause, asked string) bool {
	words := executor.chat.Processing.PartAnswer
	_, step := firstWord(clause, executor.requestSteps())
	return step != "" && !executor.anotherStep(step, asked) && !strings.Contains(clause, "再") && !strings.Contains(clause, "然后") &&
		executor.madeOf(clause, executor.requestSteps(), words.AgreeWords, words.LeadWords, []string{"先", "开始", "我", "要", "想", "快", "还是", "吧", "了"})
}

// saysYes reports a text with a clause that is only a yes: "好的", "换吧".
func (executor *Executor) saysYes(text string) bool {
	words := executor.chat.Processing.PartAnswer
	return slices.ContainsFunc(strings.FieldsFunc(text, func(mark rune) bool { return strings.ContainsRune(clauseEnds, mark) }), func(clause string) bool {
		return hasWord(clause, words.AgreeWords) && executor.madeOf(clause, words.AgreeWords, words.LeadWords, []string{"吧", "了", "我", "还是"})
	})
}
