package generationtool

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// handBackRounds is what a call handed back still needs of the turn's round
// bound: one round to look at the board and one to call again.
const handBackRounds = 2

// newPictureCorrection hands an image-to-3D call back to the Agent (#753): the
// person put a picture on the board after the last turn and named no picture,
// and the call uses one of the conversation although the Agent had not seen the
// board when it wrote the call: a look made side by side with it does not
// count. It protects the person from paying for a model of the wrong picture;
// they see nothing of it, and the same call in the reply's next round runs.
// Everything it reads is stored with the turn, so a replay after a restart
// decides the same.
func (executor *Executor) newPictureCorrection(ctx context.Context, command chat.ToolCommand) (chat.ToolResult, bool) {
	board := executor.chat.CanvasLayers
	if !board.Enabled() || strings.TrimSpace(board.NewPictureCorrection) == "" ||
		!newBoardPicture(command.Options.CanvasContext) || executor.personNamedPicture(command) ||
		!executor.usesConversationPicture(command) {
		return chat.ToolResult{}, false
	}
	round := chat.ToolCallRound(command.Call.ID)
	if limit := executor.chat.Agent.MaxToolRoundsPerTurn; limit > 0 && round+handBackRounds >= limit {
		// Handed back this late, the step would not run in this reply at all.
		return chat.ToolResult{}, false
	}
	for _, call := range command.EarlierCalls {
		if chat.ToolCallRound(call.ID) < round && (call.Name == board.ToolName || executor.handedBack(command, call)) {
			return chat.ToolResult{}, false
		}
	}
	if executor.answersCard(ctx, command) {
		return chat.ToolResult{}, false
	}
	if executor.logger != nil {
		executor.logger.Info("agent tool call handed back: new board picture not looked at",
			"session_id", command.SessionID, "assistant_message_id", command.AssistantMessageID,
			"call_id", command.Call.ID, "tool", command.Tool.Name)
	}
	text := strings.ReplaceAll(executor.localized(command, board.NewPictureCorrection), "{tool}", board.ToolName)
	return chat.ToolResult{Error: text, NoSubmission: true, NotFailure: true}, true
}

// newBoardPicture reports a readable picture added to the board after the last turn.
func newBoardPicture(board *chat.CanvasContext) bool {
	return board != nil && slices.ContainsFunc(board.Layers, func(layer chat.CanvasLayerContext) bool {
		return layer.AddedAfterLastTurn && layer.Picture != nil && layer.Handle != ""
	})
}

// personNamedPicture reports a turn whose pictures the person settled: the
// canvas turn, an attached, selected or structurally picked picture, or a
// picture handle in the message. A turn the server started (an approved plan, a
// production-list item's own rounds) has no new message to read either; the
// first turn of an item the person returned carries their note and does.
func (executor *Executor) personNamedPicture(command chat.ToolCommand) bool {
	options := command.Options
	if options.InputSource != "" || options.Multiview != nil || len(options.ReferenceImageIndices) > 0 ||
		options.PlanContinuation != "" || chat.CanvasTurnHasMaterial(command, executor.chat.Roles.User) {
		return true
	}
	latest := executor.latestUserIndex(command.History, len(command.History))
	if latest < 0 || command.History[latest].ServerGenerated {
		return true
	}
	handles := executor.handlePolicy()
	handles.Prefixes = maps.Clone(handles.Prefixes)
	delete(handles.Prefixes, chat.AttachmentKindModel)
	handles.Prefixes["board"], handles.Prefixes["project"] = executor.chat.CanvasLayers.HandlePrefix, executor.projectHandlePrefix()
	return handles.NamesHandle(command.History[latest].Content)
}

// answersCard reports whether the person's message answered a choice card. Cards
// that cannot be read count as answered: the check never blocks on a guess.
func (executor *Executor) answersCard(ctx context.Context, command chat.ToolCommand) bool {
	if command.ChoiceScope != nil {
		return true
	}
	latest := executor.latestUserIndex(command.History, len(command.History))
	if executor.choices == nil || latest < 0 || command.History[latest].ID == "" {
		return false
	}
	cards, err := executor.choices.ListChoices(ctx, command.OwnerID, command.SessionID, executor.chat.Choice.ListLimit)
	return err != nil || slices.ContainsFunc(cards, func(card chat.Choice) bool {
		return card.State == chat.ChoiceAnswered && card.AnswerMessageID == command.History[latest].ID
	})
}

// usesConversationPicture reports an image-to-3D call whose pictures resolve
// and are named without a board handle. It reads them as the step does: a named
// group replaces the handles, and a handle written elsewhere (the prompt) sends
// no picture. A call whose pictures do not resolve is refused by the ordinary
// path instead.
func (executor *Executor) usesConversationPicture(command chat.ToolCommand) bool {
	tool := command.Tool
	if tool.Capability != generation.ImageTo3D || tool.Processing != nil ||
		tool.AcceptReferenceImages != nil && !*tool.AcceptReferenceImages {
		return false
	}
	var arguments map[string]json.RawMessage
	if json.Unmarshal(command.Call.Arguments, &arguments) != nil {
		return false
	}
	if executor.isMultiviewTool(command) && strings.TrimSpace(rawString(arguments[executor.chat.ThreeView.Multiview.GroupArgument])) != "" {
		return true
	}
	tokens, err := executor.handleTokens(command, arguments, executor.chat.Context.ReferenceHandlesArgument)
	if err != nil || slices.ContainsFunc(tokens, func(token string) bool {
		return chat.IsCanvasHandle(executor.chat.CanvasLayers, token)
	}) {
		return false
	}
	urls, err := executor.callReferences(command, arguments)
	return err == nil && len(urls) > 0
}

// handedBack reports whether an earlier round's call was handed back. The turn's
// own conditions are the same for every call of the reply, so it was when that
// call used a picture of the conversation.
func (executor *Executor) handedBack(command chat.ToolCommand, call chat.ToolCall) bool {
	index := slices.IndexFunc(executor.chat.Tools, func(tool catalog.ChatToolSchema) bool { return tool.Name == call.Name })
	if index < 0 {
		return false
	}
	command.Tool = executor.chat.Tools[index]
	command.Call.ID, command.Call.Name, command.Call.Arguments = call.ID, call.Name, call.Arguments
	return executor.usesConversationPicture(command)
}
