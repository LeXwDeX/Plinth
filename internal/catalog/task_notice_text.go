package catalog

import (
	"strconv"
	"strings"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// ComposeTaskNotice is the sentence of a succeeded Task's notice (#284),
// built from Schema messages only: task.notice.<code>, or, when the notice
// lists positions and the Schema has the sentence that names them,
// task.notice.<code>_named with {inputs} replaced by the positions. Each
// position is the message task.notice.input with {ordinal} filled, joined by
// task.notice.input_separator. A notice that lists formats instead (#1395)
// fills {formats} with their upper-case names, joined the same way, and {limit}
// with limitBytes in decimal units (#1467). message looks a key up in the caller's locale
// (and may return "" for an unknown key). The result is "" when the Schema
// has no text for the code, so a caller drops a notice it cannot say rather
// than inventing the words.
func ComposeTaskNotice(message func(key string) string, code string, inputs []int, limitBytes int64, formats ...string) string {
	if code == "" || message == nil {
		return ""
	}
	base, plain := "task.notice."+code, message
	message = func(key string) string {
		return strings.ReplaceAll(plain(key), "{limit}", schemacontract.SizeText(limitBytes, false))
	}
	if len(formats) > 0 {
		if sentence := message(base + "_named"); sentence != "" {
			names := strings.ToUpper(strings.Join(formats, "\n"))
			return strings.ReplaceAll(sentence, "{formats}", strings.ReplaceAll(names, "\n", message("task.notice.input_separator")))
		}
	}
	if len(inputs) > 0 {
		if sentence := message(base + "_named"); sentence != "" {
			item := message("task.notice.input")
			names := make([]string, len(inputs))
			for index, position := range inputs {
				names[index] = strings.ReplaceAll(item, "{ordinal}", strconv.Itoa(position))
			}
			return strings.ReplaceAll(sentence, "{inputs}", strings.Join(names, message("task.notice.input_separator")))
		}
	}
	return message(base)
}

// TaskNoticeText is ComposeTaskNotice in a locale: the Schema's default text
// where a bundle does not translate a message.
func (l *TextLocalizer) TaskNoticeText(locale, code string, inputs []int, limitBytes int64, formats ...string) string {
	if l == nil {
		return ""
	}
	return ComposeTaskNotice(func(key string) string { return l.Message(locale, key) }, code, inputs, limitBytes, formats...)
}
