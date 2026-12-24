package chat

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat/dsml"
)

// The platform tells the Agent which tools an earlier reply called with a
// Schema note (chat.context.tool_call_note_template). A model may copy that
// note into its own answer instead of calling the tool (#1405). The note is
// recognised by its exact shape only: the template's text around {tools} with
// nothing but tool names between, never by what a sentence seems to mean.

// toolNoteShape is one spelling of the note: the text before and after the
// tool names.
type toolNoteShape struct{ open, close string }

// toolNoteShapes are the spellings a reply is searched for: the note in use and
// the Schema's further ones (earlier wordings, variants seen from models).
type toolNoteShapes []toolNoteShape

// toolNoteNames is the text between: tool names in a list, each with an
// optional count ("refine_image×9").
var toolNoteNames = regexp.MustCompile(
	`^\s*[A-Za-z][A-Za-z0-9_-]*(?:\s*[×*]\s*[0-9]+)?(?:\s*[,，、]\s*[A-Za-z][A-Za-z0-9_-]*(?:\s*[×*]\s*[0-9]+)?)*\s*$`)

var toolNoteName = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`)

func (orchestrator *Orchestrator) toolNoteShapes() toolNoteShapes {
	templates := append([]string{orchestrator.schema.Context.ToolCallNote},
		orchestrator.schema.Context.ToolCallNoteEchoes...)
	var shapes toolNoteShapes
	for _, template := range templates {
		before, after, found := strings.Cut(strings.TrimSpace(template), "{tools}")
		shape := toolNoteShape{open: strings.TrimSpace(before), close: strings.TrimSpace(after)}
		if found && shape.open != "" && shape.close != "" {
			shapes = append(shapes, shape)
		}
	}
	return shapes
}

// match reads a note at the start of value. length is its size when it is
// whole, 0 otherwise; partial says value ends before that could be decided.
func (shapes toolNoteShapes) match(value string) (length int, names string, partial bool) {
	for _, shape := range shapes {
		if !strings.HasPrefix(value, shape.open) {
			partial = partial || strings.HasPrefix(shape.open, value)
			continue
		}
		body := value[len(shape.open):]
		if end := strings.Index(body, shape.close); end >= 0 {
			if toolNoteNames.MatchString(body[:end]) {
				return len(shape.open) + end + len(shape.close), body[:end], false
			}
			continue
		}
		partial = partial || toolNoteUnfinished(body, shape.close)
	}
	return 0, "", partial
}

// toolNoteUnfinished reports whether body may still become tool names and the
// closing text: a started closing text and a rune cut by the chunk boundary
// are left out, the rest holds only characters of a name list.
func toolNoteUnfinished(body, closing string) bool {
	for size := min(len(closing)-1, len(body)); size > 0; size-- {
		if strings.HasSuffix(body, closing[:size]) {
			body = body[:len(body)-size]
			break
		}
	}
	for start := max(0, len(body)-utf8.UTFMax+1); start < len(body); start++ {
		if utf8.RuneStart(body[start]) && !utf8.FullRuneInString(body[start:]) {
			body = body[:start]
			break
		}
	}
	return !strings.ContainsFunc(body, func(char rune) bool {
		return !unicode.IsSpace(char) && !strings.ContainsRune("_-,，、×*", char) &&
			(char > unicode.MaxASCII || !unicode.IsLetter(char) && !unicode.IsDigit(char))
	})
}

// inCode reports whether text ends inside a Markdown code block or code span. A
// note there is quoted, so it stays. A block ends with a fence of its own
// character at least as long as the one that opened it, a span with a backtick
// run of its own length; a span is looked for within one line.
func inCode(text string) bool {
	fence, line := "", ""
	for rest, more := text, true; more; {
		line, rest, more = strings.Cut(rest, "\n")
		run, info := codeFence(line)
		switch {
		case fence == "" && run != "" && !(run[0] == '`' && strings.Contains(info, "`")):
			fence = run
		case fence != "" && strings.HasPrefix(run, fence) && strings.TrimSpace(info) == "":
			fence = ""
		}
	}
	if fence != "" {
		return true
	}
	open := 0
	for index := 0; index < len(line); {
		size := len(line[index:]) - len(strings.TrimLeft(line[index:], "`"))
		if size > 0 && (open == 0 || open == size) {
			open = size - open
		}
		index += max(size, 1)
	}
	return open > 0
}

// codeFence splits a line that starts with a code fence, also one in a list or
// a quote, into the fence and what follows it; run is "" for another line.
func codeFence(line string) (run, info string) {
	line = strings.TrimLeft(line, " \t>")
	for _, char := range []string{"`", "~"} {
		info = strings.TrimLeft(line, char)
		if size := len(line) - len(info); size >= 3 {
			return line[:size], info
		}
	}
	return "", ""
}

// scan passes text on without the notes in it. before is the reply's text ahead
// of it. It returns the tool names of the notes and the rest it held back
// because a note may have started there.
func (shapes toolNoteShapes) scan(before, text string, emit func(string) error) (names []string, held string, err error) {
	start := 0
	pass := func(end int) error {
		if end <= start {
			return nil
		}
		return emit(text[start:end])
	}
	for position := 0; position < len(text); {
		length, found, partial := shapes.match(text[position:])
		if length > 0 && !inCode(before+text[:position]) {
			if err := pass(position); err != nil {
				return names, "", err
			}
			names = append(names, toolNoteName.FindAllString(found, -1)...)
			position += length
			start = position
			continue
		}
		if partial {
			return names, text[position:], pass(position)
		}
		position++
	}
	return names, "", pass(len(text))
}

// strip is text without the notes in it, and the tool names they list. Text
// without a note is returned as it is.
func (shapes toolNoteShapes) strip(text string) (string, []string) {
	var kept strings.Builder
	names, held, _ := shapes.scan("", text, func(part string) error {
		kept.WriteString(part)
		return nil
	})
	if len(names) == 0 {
		return text, nil
	}
	// What was held is an unfinished note at the end: not a note.
	kept.WriteString(held)
	return strings.TrimRightFunc(kept.String(), unicode.IsSpace), names
}

// toolNoteFilter keeps the notes out of the streamed reply. Text that may
// still become a note waits for the next chunk; other text passes at once.
type toolNoteFilter struct {
	shapes toolNoteShapes
	held   string
	// seen is the text already decided on, notes included.
	seen string
}

func (filter *toolNoteFilter) Push(chunk string, emit func(string) error) error {
	text := filter.held + chunk
	_, held, err := filter.shapes.scan(filter.seen, text, emit)
	filter.held = held
	filter.seen += text[:len(text)-len(held)]
	return err
}

func (filter *toolNoteFilter) Flush(emit func(string) error) error {
	held := filter.held
	filter.held = ""
	if held == "" {
		return nil
	}
	return emit(held)
}

// passText is what the DSML filter hands on: the text without copied tool
// notes goes to emitText.
func (round *thinkingRound) passText(content string) error {
	return round.notes.Push(content, round.emitText)
}

// flush sends what both filters still hold once the round is complete.
func (round *thinkingRound) flush(filter *dsml.Filter) error {
	if err := filter.Flush(round.passText); err != nil {
		return err
	}
	return round.notes.Flush(round.emitText)
}

// ToolClaim is what a reply said it called by copying the platform's note
// (#1405). It is kept with the checkpoint, so a turn resumed after a wait or a
// restart does not get a second correction.
type ToolClaim struct {
	// Tools are the tools of the copied notes, each name once.
	Tools []ClaimedTool `json:"tools"`
	// Corrected is set once the Agent was sent back to call them.
	Corrected bool `json:"corrected,omitempty"`
}

// ClaimedTool is one tool a copied note names.
type ClaimedTool struct {
	Name string `json:"name"`
	// CallsBefore is how many calls the reply had when a note first named it.
	CallsBefore int `json:"calls_before,omitempty"`
}

func (claim *ToolClaim) names(name string) bool {
	return slices.ContainsFunc(claim.Tools, func(tool ClaimedTool) bool { return tool.Name == name })
}

// with adds the names of one round's notes; nil stays nil without any.
func (claim *ToolClaim) with(names []string, callsBefore int) *ToolClaim {
	if len(names) == 0 {
		return claim
	}
	next := ToolClaim{}
	if claim != nil {
		next = *claim
		next.Tools = slices.Clone(claim.Tools)
	}
	for _, name := range names {
		if !next.names(name) {
			next.Tools = append(next.Tools, ClaimedTool{Name: name, CallsBefore: callsBefore})
		}
	}
	return &next
}

// missing are the claimed tools the reply never ran. unexecuted are the IDs of
// its calls answered without running a tool; previous are the calls of the
// reply before this one.
//
// A claimed tool is not missing when
//   - the reply ran it;
//   - a tool no note names submitted a Task after the claim: the step was done
//     another way. A claimed tool's own Task answers only for that tool;
//   - the reply had submitted a Task before the claim and the previous reply did
//     call the tool: the note then repeats the platform's record of that reply,
//     and sending the Agent back could pay for the step again.
func (claim *ToolClaim) missing(calls []ToolCall, unexecuted []string, previous []ToolCall) []string {
	if claim == nil {
		return nil
	}
	var missing []string
	for _, tool := range claim.Tools {
		named := func(call ToolCall) bool { return call.Name == tool.Name }
		submittedBefore, done := false, false
		for index, call := range calls {
			submittedBefore = submittedBefore || index < tool.CallsBefore && call.TaskID != ""
			done = done || named(call) && !slices.Contains(unexecuted, call.ID) ||
				index >= tool.CallsBefore && call.TaskID != "" && !claim.names(call.Name)
		}
		if !done && !(submittedBefore && slices.ContainsFunc(previous, named)) {
			missing = append(missing, tool.Name)
		}
	}
	return missing
}

// missingClaims are the claimed tools the turn's reply never ran, none while a
// production plan it proposed waits for the person: the plan card says what
// comes next, not another round or a request to send a message.
func (orchestrator *Orchestrator) missingClaims(
	ctx context.Context, command ProcessTurn, claim *ToolClaim, calls []ToolCall, unexecuted []string, history []Message,
) []string {
	var previous []ToolCall
	for _, message := range slices.Backward(history) {
		if message.Role == orchestrator.schema.Roles.Assistant {
			previous = message.ToolCalls
			break
		}
	}
	missing := claim.missing(calls, unexecuted, previous)
	if len(missing) == 0 {
		return nil
	}
	proposed, err := orchestrator.service.proposedPendingPlan(ctx, command.OwnerID, command.SessionID, command.AssistantMessageID)
	if err != nil {
		orchestrator.logger.Warn("读取回复提出的制作计划失败，按没有待批准计划处理",
			"session_id", command.SessionID,
			"assistant_message_id", command.AssistantMessageID,
			"error", err,
		)
	}
	if proposed {
		return nil
	}
	return missing
}

// claimCorrection is the request that sends the Agent back, in the same reply,
// to call the tools it only wrote about: the round's own words and the Schema
// note. ok is false when the Schema declares no note.
//
// The words go back as plain text, without the round's reasoning: only an
// assistant message that calls tools has to carry it. A round that wrote
// nothing but the copied note leaves no assistant message, because upstreams
// refuse an empty one, and the note then joins the person's message instead of
// being a second user message in a row.
func (orchestrator *Orchestrator) claimCorrection(
	request agents.Request, completion agents.Completion, missing []string,
) (agents.Request, bool) {
	template := orchestrator.schema.Context.ToolCallClaimNote
	if template == "" {
		return request, false
	}
	note := strings.ReplaceAll(template, "{tools}", strings.Join(missing, ", "))
	messages := slices.Clone(request.Messages)
	if strings.TrimSpace(completion.Content) != "" {
		messages = append(messages, agents.Message{
			Role:    orchestrator.schema.Roles.Assistant,
			Content: completion.Content,
		})
	} else if last := len(messages) - 1; last >= 0 && messages[last].Role == orchestrator.schema.Roles.User {
		if len(messages[last].Parts) > 0 {
			messages[last].Parts = append(slices.Clone(messages[last].Parts), agents.ContentPart{
				Kind: orchestrator.schema.Context.TextPartKind, Text: "\n" + note,
			})
		} else {
			messages[last].Content += "\n" + note
		}
		request.Messages = messages
		return request, true
	}
	request.Messages = append(messages, agents.Message{
		Role:         orchestrator.schema.Roles.User,
		Content:      note,
		PicturesOnly: true,
	})
	return request, true
}

// wordlessReply stands for a stored reply without text, such as one that only
// opened a card. The message stays: some upstreams refuse an empty assistant
// message, and some two user messages in a row. A Schema without the text keeps
// the tool note there.
func (orchestrator *Orchestrator) wordlessReply(note string) string {
	if text := orchestrator.schema.Context.WordlessReply; text != "" {
		return text
	}
	return strings.TrimSpace(note)
}

// toolCallNote is the note of the tools one stored reply called, "" for a
// message that called none.
func (orchestrator *Orchestrator) toolCallNote(message Message) string {
	if len(message.ToolCalls) == 0 || message.Role != orchestrator.schema.Roles.Assistant {
		return ""
	}
	names := make([]string, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		names = append(names, call.Name)
	}
	return "\n" + strings.ReplaceAll(orchestrator.schema.Context.ToolCallNote, "{tools}", strings.Join(names, ", "))
}
