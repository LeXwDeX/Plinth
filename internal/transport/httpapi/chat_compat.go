package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/access"
	"github.com/LeXwDeX/Plinth/internal/administration"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func (s *Server) registerLegacyChatContracts(
	routes catalog.LegacyHTTPRoutesSchema,
) {
	s.mux.HandleFunc(
		"GET "+routes.ChatSessions,
		s.withLegacyPrincipal(s.legacyListChatSessions),
	)
	s.mux.HandleFunc(
		"POST "+routes.ChatSessions,
		s.withLegacyPrincipal(s.legacyCreateChatSession),
	)
	s.mux.HandleFunc(
		"GET "+routes.ChatSession,
		s.withLegacyPrincipal(s.legacyGetChatSession),
	)
	s.mux.HandleFunc(
		"PATCH "+routes.ChatSession,
		s.withLegacyPrincipal(s.legacyRenameChatSession),
	)
	s.mux.HandleFunc(
		"DELETE "+routes.ChatSession,
		s.withLegacyPrincipal(s.legacyDeleteChatSession),
	)
	s.mux.HandleFunc(
		"GET "+routes.ChatMessages,
		s.withLegacyPrincipal(s.legacyListChatMessages),
	)
	s.mux.HandleFunc(
		"POST "+routes.ChatMessages,
		s.withLegacyPrincipal(s.legacySendChatMessage),
	)
	s.mux.HandleFunc(
		"DELETE "+routes.ChatMessage,
		s.withLegacyPrincipal(s.legacyDeleteChatMessage),
	)
	s.mux.HandleFunc(
		"GET "+routes.ChatStream,
		s.withLegacyPrincipal(s.legacyChatStream),
	)
	s.mux.HandleFunc(
		"POST "+routes.ChatTurnCancel,
		s.withLegacyPrincipal(s.legacyCancelChatTurn),
	)
	if _, ok := s.chatScheduler.(ChatTurnBackgrounder); ok && routes.ChatTurnBackground != "" {
		s.mux.HandleFunc(
			"GET "+routes.ChatTurnBackground,
			s.withLegacyPrincipal(s.legacyChatTurnBackgroundAvailable),
		)
		s.mux.HandleFunc(
			"POST "+routes.ChatTurnBackground,
			s.withLegacyPrincipal(s.legacyContinueChatTurnInBackground),
		)
	}
}

func (s *Server) withLegacyPrincipal(next principalHandler) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		principal, err := s.identity.Identify(request)
		if err != nil {
			s.writeChatError(
				writer,
				http.StatusUnauthorized,
				s.application.Chat.Presentation.Messages.Unauthenticated,
			)
			return
		}
		next(writer, request, principal)
	}
}

func (s *Server) legacyListChatSessions(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	values := request.URL.Query()
	if values.Has("limit") || values.Has("cursor") || values.Has("search") {
		listing := s.application.Chat.API.SessionList
		limit := listing.DefaultPageSize
		if raw := values.Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > listing.MaximumPageSize {
				s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidParameters)
				return
			}
			limit = parsed
		}
		page, err := s.chat.ListSessionsPage(request.Context(), principal.ID(), chat.SessionListQuery{
			Search:           strings.TrimSpace(values.Get("search")),
			Cursor:           values.Get("cursor"),
			Limit:            limit,
			ExcludeSessionID: values.Get("exclude_session"),
		})
		if err != nil {
			if errors.Is(err, chat.ErrInvalidSessionPage) {
				s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidParameters)
			} else {
				s.writeChatInternalError(writer, err)
			}
			return
		}
		result := make([]map[string]any, 0, len(page.Sessions))
		summaries := s.chatSessionBudgetSummaries(request.Context(), principal.ID(), page.Sessions)
		progress := s.chatPlanStepProgress(request.Context(), principal.ID(), summaries)
		sources := s.chatSessionSources(request.Context(), principal.ID(), page.Sessions)
		for _, session := range page.Sessions {
			result = append(result, s.withChatSessionUnread(
				s.chatSessionWireWithBudgets(request.Context(), writer, session, true, summaries, progress, sources), session))
		}
		writeJSON(writer, http.StatusOK, map[string]any{
			"sessions": result, "next_cursor": page.NextCursor, "total": page.Total, "unread_sessions": page.UnreadSessions,
		})
		return
	}
	sessions, err := s.chat.ListSessions(
		request.Context(),
		principal.ID(),
	)
	if err != nil {
		s.writeChatInternalError(writer, err)
		return
	}
	result := make([]map[string]any, 0, len(sessions))
	summaries := s.chatSessionBudgetSummaries(request.Context(), principal.ID(), sessions)
	progress := s.chatPlanStepProgress(request.Context(), principal.ID(), summaries)
	sources := s.chatSessionSources(request.Context(), principal.ID(), sessions)
	for _, session := range sessions {
		result = append(result, s.withChatSessionUnread(
			s.chatSessionWireWithBudgets(request.Context(), writer, session, true, summaries, progress, sources), session))
	}
	writeJSON(writer, http.StatusOK, result)
}

// chatSessionBudgetSummaries prefetches the current plan of every listed
// session in one store round trip, so the list does not read one budget per
// session (#103 review C6). It returns nil when the read failed and the list
// must fall back to per-session reads, which log their own failures.
func (s *Server) chatSessionBudgetSummaries(
	ctx context.Context,
	ownerID string,
	sessions []chat.Session,
) map[string]budget.Summary {
	if s.executionGrants == nil || len(sessions) == 0 {
		return nil
	}
	sessionIDs := make([]string, 0, len(sessions))
	for _, session := range sessions {
		sessionIDs = append(sessionIDs, session.ID)
	}
	summaries, err := s.executionGrants.ProductionBudgetSummaries(ctx, ownerID, sessionIDs)
	if err != nil {
		if s.logger != nil {
			s.logger.ErrorContext(ctx, "批量读取会话生产预算失败，回退逐条读取",
				"owner_id", ownerID, "session_count", len(sessionIDs), "error", err)
		}
		return nil
	}
	return summaries
}

// legacyGetChatSession reads one session of the caller. A session that does not
// exist and one that belongs to someone else are both 404.
func (s *Server) legacyGetChatSession(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	sessionID := configuredPathValue(
		request,
		s.application.Runtime.HTTP.LegacyRoutes.ChatSession,
		0,
	)
	session, found, err := s.chat.Session(request.Context(), principal.ID(), sessionID)
	switch {
	case err != nil:
		s.writeChatInternalError(writer, err)
	case !found:
		s.writeChatError(
			writer,
			http.StatusNotFound,
			s.application.Chat.Presentation.Messages.SessionNotFound,
		)
	default:
		wire := s.chatSessionWire(request.Context(), writer, session, true)
		// #318: the models last sent per domain, so a browser without local
		// picks restores them; the session read is owner-scoped above.
		models, retired, err := s.chat.SessionModels(request.Context(), principal.ID(), session.ID)
		if err != nil {
			s.writeChatInternalError(writer, err)
			return
		}
		if field := s.application.Chat.API.ResponseFields.GenerationModels; field != "" && len(models) > 0 {
			wire[field] = models
			// #329 follow-up: a retired model is reported as its successor;
			// this member names the retired one so the workspace says so.
			if field := s.application.Chat.API.ResponseFields.GenerationModelsRetired; field != "" && len(retired) > 0 {
				wire[field] = retired
			}
		}
		writeJSON(writer, http.StatusOK, wire)
	}
}

func (s *Server) legacyCreateChatSession(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	body := s.decodeOptionalChatObject(writer, request)
	title := chatString(body, s.application.Chat.API.Fields.Title)
	projectID := chatString(body, s.application.Chat.API.Fields.ProjectID)
	session, err := s.chat.CreateSessionInProject(
		request.Context(),
		principal.ID(),
		principal.Claims.Name,
		title,
		projectID,
	)
	if err != nil {
		if errors.Is(err, chat.ErrProjectNotFound) {
			s.writeChatError(writer, http.StatusNotFound, s.projectUnknownMessage())
			return
		}
		s.writeChatInternalError(writer, err)
		return
	}
	s.logChatAudit(
		request,
		principal,
		s.application.Chat.Audit.CreateAction,
		s.application.Chat.Audit.SessionResourceType,
		session.ID,
	)
	writeJSON(writer, http.StatusCreated, s.chatSessionWire(request.Context(), writer, session, false))
}

func (s *Server) legacyRenameChatSession(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	body, ok := s.decodeRequiredChatObject(writer, request)
	if !ok {
		return
	}
	title := chatString(body, s.application.Chat.API.Fields.Title)
	sessionID := configuredPathValue(
		request,
		s.application.Runtime.HTTP.LegacyRoutes.ChatSession,
		0,
	)
	session, err := s.chat.RenameSession(
		request.Context(),
		principal.ID(),
		sessionID,
		title,
	)
	switch {
	case errors.Is(err, chat.ErrEmptyTitle):
		s.writeChatError(
			writer,
			http.StatusBadRequest,
			s.application.Chat.Presentation.Messages.EmptyTitle,
		)
	case errors.Is(err, chat.ErrSessionNotFound):
		s.writeChatError(
			writer,
			http.StatusNotFound,
			s.application.Chat.Presentation.Messages.SessionNotFound,
		)
	case err != nil:
		s.writeChatInternalError(writer, err)
	default:
		writeJSON(writer, http.StatusOK, s.chatSessionWire(request.Context(), writer, session, false))
	}
}

func (s *Server) legacyDeleteChatSession(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	sessionID := configuredPathValue(
		request,
		s.application.Runtime.HTTP.LegacyRoutes.ChatSession,
		0,
	)
	err := s.chat.DeleteSession(request.Context(), principal.ID(), sessionID)
	switch {
	case errors.Is(err, chat.ErrSessionNotFound):
		s.writeChatError(
			writer,
			http.StatusNotFound,
			s.application.Chat.Presentation.Messages.SessionNotFound,
		)
	case errors.Is(err, chat.ErrSessionDeletionBlocked):
		// A SkillRun of the session has work in flight (#384). Nothing was
		// stopped or deleted; the person can wait or decide and delete again.
		s.writeChatError(
			writer,
			http.StatusConflict,
			s.application.Chat.Presentation.Messages.SessionDeleteBlocked,
		)
	case err != nil:
		s.writeChatInternalError(writer, err)
	default:
		s.logChatAudit(
			request,
			principal,
			s.application.Chat.Audit.DeleteAction,
			s.application.Chat.Audit.SessionResourceType,
			sessionID,
		)
		writer.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) legacyListChatMessages(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	sessionID := configuredPathValue(
		request,
		s.application.Runtime.HTTP.LegacyRoutes.ChatMessages,
		0,
	)
	values := request.URL.Query()
	if values.Has("limit") || values.Has("before") {
		s.listChatMessagePage(writer, request, principal, sessionID)
		return
	}
	messages, err := s.chat.ListMessages(
		request.Context(),
		principal.ID(),
		sessionID,
	)
	switch {
	case errors.Is(err, chat.ErrSessionNotFound):
		s.writeChatError(
			writer,
			http.StatusNotFound,
			s.application.Chat.Presentation.Messages.SessionNotFound,
		)
	case err != nil:
		s.writeChatInternalError(writer, err)
	default:
		result := make([]map[string]any, 0, len(messages))
		for _, message := range messages {
			result = append(result, s.chatMessageWire(requestLocale(request), message))
		}
		writeJSON(writer, http.StatusOK, result)
	}
}

// listChatMessagePage answers a paged read of one conversation: the newest
// messages before the "before" cursor, oldest first, with the cursor of the
// page before them.
func (s *Server) listChatMessagePage(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
	sessionID string,
) {
	values := request.URL.Query()
	listing := s.application.Chat.API.MessageList
	limit := listing.DefaultPageSize
	if raw := values.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > listing.MaximumPageSize {
			s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidParameters)
			return
		}
		limit = parsed
	}
	page, err := s.chat.ListMessagesPage(request.Context(), principal.ID(), sessionID, chat.MessageListQuery{
		Before: values.Get("before"),
		Limit:  limit,
	})
	switch {
	case errors.Is(err, chat.ErrSessionNotFound):
		s.writeChatError(writer, http.StatusNotFound, s.application.Chat.Presentation.Messages.SessionNotFound)
	case errors.Is(err, chat.ErrInvalidMessagePage):
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidParameters)
	case err != nil:
		s.writeChatInternalError(writer, err)
	default:
		result := make([]map[string]any, 0, len(page.Messages))
		for _, message := range page.Messages {
			result = append(result, s.chatMessageWire(requestLocale(request), message))
		}
		writeJSON(writer, http.StatusOK, map[string]any{"messages": result, "next_cursor": page.NextCursor})
	}
}

func (s *Server) legacySendChatMessage(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	// #665: the Idempotency-Key header is optional here. Without it the send
	// starts a turn as before; with it a repeat answers the turn it started.
	idempotencyKey := strings.TrimSpace(request.Header.Get(idempotencyKeyHeader))
	if idempotencyKey != "" {
		rule := idempotencyKeyRule{minimum: 1, maximum: s.application.Chat.API.TurnIdempotency.MaximumKeyBytes}
		if refusal := rule.refusal(idempotencyKey); refusal != nil {
			writeProblem(writer, http.StatusBadRequest, idempotencyKeyInvalidCode, s.message(idempotencyKeyRequiredMessage), refusal)
			return
		}
	}
	body, ok := s.decodeRequiredChatObject(writer, request)
	if !ok {
		return
	}
	sessionID := configuredPathValue(
		request,
		s.application.Runtime.HTTP.LegacyRoutes.ChatMessages,
		0,
	)
	requestFields := s.application.Chat.API.Fields
	purposes, purposesOK := s.chatAttachmentPurposes(body, requestFields.AttachmentPurposes)
	if !purposesOK {
		writeProblem(writer, http.StatusBadRequest, "attachment_purpose_invalid", s.application.Content.Messages["error.attachment_purpose_invalid"])
		return
	}
	if len(purposes) > 0 {
		if raw, present := body[requestFields.Attachments]; present {
			var claims []map[string]json.RawMessage
			limit := s.application.Chat.Context.MaximumAttachmentsPerMessage + s.application.Chat.Context.MaximumSelection
			if string(raw) == "null" || json.Unmarshal(raw, &claims) != nil || (limit > 0 && len(claims) > limit) {
				writeProblem(writer, http.StatusBadRequest, "attachment_purpose_attachment_invalid", s.application.Content.Messages["error.attachment_purpose_attachment_invalid"])
				return
			}
			for _, claim := range claims {
				var slot int
				if claim == nil || json.Unmarshal(claim[s.application.Chat.API.Attachment.ImageSlot], &slot) != nil || slot < 1 {
					writeProblem(writer, http.StatusBadRequest, "attachment_purpose_attachment_invalid", s.application.Content.Messages["error.attachment_purpose_attachment_invalid"])
					return
				}
				names := s.application.Chat.API.Attachment
				for _, name := range []string{names.Kind, names.URL, names.AssetID, names.TaskID, names.CaptureID} {
					if value, exists := claim[name]; exists {
						var text string
						if string(value) == "null" || json.Unmarshal(value, &text) != nil {
							writeProblem(writer, http.StatusBadRequest, "attachment_purpose_attachment_invalid", s.application.Content.Messages["error.attachment_purpose_attachment_invalid"])
							return
						}
					}
				}
			}
		}
	}
	skill := map[string]json.RawMessage{}
	_ = json.Unmarshal(body[requestFields.Skill], &skill)
	choiceAnswer, choiceOK := chatChoiceAnswer(body, requestFields.ChoiceAnswer)
	if !choiceOK {
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.ChoiceRejected)
		return
	}
	parameters, ok := chatParameters(body, requestFields.Parameters)
	if !ok {
		s.writeChatError(
			writer,
			http.StatusBadRequest,
			s.application.Chat.Presentation.Messages.InvalidParameters,
		)
		return
	}
	options := chat.TurnOptions{
		Locale:         requestLocale(request),
		CreativeDomain: chatString(body, requestFields.CreativeDomain),
		AspectRatio:    chatString(body, requestFields.AspectRatio),
		PoseMode:       chatString(body, requestFields.PoseMode),
		AIModel:        chatString(body, requestFields.AIModel),
		Size:           chatString(body, requestFields.Size),
		ImageSize:      chatString(body, requestFields.ImageSize),
		Parameters:     parameters,
		SkillID:        chatString(skill, requestFields.SkillID),
		SkillName:      chatString(skill, requestFields.SkillName),
		ReferenceImageIndices: chatInts(
			body,
			requestFields.ReferenceImageIndices,
		),
		DomainModels: chatDomainModels(body, requestFields.DomainModels),
		InputSource:  chatString(body, requestFields.InputSource),
	}
	if requestFields.StyleLockSkipped != "" {
		if raw, present := body[requestFields.StyleLockSkipped]; present {
			if string(raw) == "null" || json.Unmarshal(raw, &options.StyleLockSkipped) != nil {
				s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidParameters)
				return
			}
		}
	}
	if raw, present := body[requestFields.Multiview]; present && requestFields.Multiview != "" && string(raw) != "null" {
		var multiview chat.MultiviewRequest
		if err := json.Unmarshal(raw, &multiview); err != nil || !multiview.Valid() {
			s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidParameters)
			return
		}
		options.Multiview = &multiview
	}
	selectionMask := s.chatSelectionMask(body, requestFields.SelectionMask)
	fingerprint := ""
	if idempotencyKey != "" {
		fingerprint = chatSendFingerprint(body, requestLocale(request))
	}
	assistant, replayed, err := s.chat.StartKeyedTurn(request.Context(), chat.StartTurn{
		OwnerID:   principal.ID(),
		SessionID: sessionID,
		Content:   chatString(body, s.application.Chat.API.Fields.Content),
		ImageURLs: chatStrings(body, s.application.Chat.API.Fields.ImageURLs),
		Options:   options,
		// Claims only: the service verifies every one against the owner and
		// session before it can reach the Agent.
		Attachments:        s.chatAttachmentRefs(body, requestFields.Attachments),
		AttachmentPurposes: purposes,
		Selection:          s.chatAttachmentRefs(body, requestFields.Selection),
		SelectionMask:      selectionMask,
		Mentions:           s.chatMentions(body, requestFields.Mentions),
		OnMentionsDropped: func(tokens []string) {
			s.logger.InfoContext(request.Context(), "Chat 提及未采用，保持原文", "session_id", sessionID, "count", len(tokens))
		},
		ChoiceAnswer:       choiceAnswer,
		IdempotencyKey:     idempotencyKey,
		RequestFingerprint: fingerprint,
	})
	if err != nil && s.writeChoiceAnswerError(writer, err) {
		return
	}
	switch {
	case errors.Is(err, chat.ErrIdempotencyConflict):
		writeProblem(writer, http.StatusConflict, string(generation.ErrIdempotencyConflict), s.message("error.idempotency_conflict"), err)
	case err == nil && replayed:
		// The key already started this turn: the first request's answer again,
		// and the turn is not scheduled a second time.
		s.logger.InfoContext(request.Context(), "Chat 发送按幂等键返回原回合", "session_id", sessionID, "assistant_message_id", assistant.ID)
		responseFields := s.application.Chat.API.ResponseFields
		writeJSON(writer, http.StatusAccepted, map[string]any{
			responseFields.MessageID: assistant.ID,
			responseFields.SessionID: sessionID,
		})
	case errors.Is(err, chat.ErrInvalidAttachmentPurpose):
		writeProblem(writer, http.StatusBadRequest, "attachment_purpose_invalid", s.application.Content.Messages["error.attachment_purpose_invalid"])
	case errors.Is(err, chat.ErrAttachmentPurposeAttachmentInvalid):
		writeProblem(writer, http.StatusBadRequest, "attachment_purpose_attachment_invalid", s.application.Content.Messages["error.attachment_purpose_attachment_invalid"])
	case errors.Is(err, chat.ErrSessionNotFound):
		s.writeChatError(
			writer,
			http.StatusNotFound,
			s.application.Chat.Presentation.Messages.SessionNotFound,
		)
	case errors.Is(err, chat.ErrTurnActive):
		s.writeChatError(writer, http.StatusConflict, s.application.Chat.Presentation.Messages.TurnActive)
	case errors.Is(err, chat.ErrEmptyMessage):
		s.writeChatError(
			writer,
			http.StatusBadRequest,
			s.application.Chat.Presentation.Messages.EmptyMessage,
		)
	case errors.Is(err, chat.ErrInvalidMultiview):
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidParameters)
	case errors.Is(err, chat.ErrMultiviewModelUnavailable):
		// The person's model of this turn cannot run: say so now (#373). A
		// Schema without the text keeps the generic parameter refusal.
		message := s.application.Chat.Presentation.Messages.MultiviewModelUnavailable
		if message == "" {
			message = s.application.Chat.Presentation.Messages.InvalidParameters
		}
		s.writeChatError(writer, http.StatusBadRequest, message)
	case errors.Is(err, chat.ErrInvalidInputSource):
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidInputSource)
	case errors.Is(err, chat.ErrCanvasSourceMissing):
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.CanvasSourceMissing)
	case errors.Is(err, chat.ErrSelectionMaskWithoutCanvas):
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.SelectionMaskWithoutCanvas)
	case errors.Is(err, chat.ErrSelectionMaskInvalid):
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.SelectionMaskInvalid)
	case errors.Is(err, chat.ErrSelectionMaskSizeMismatch):
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.SelectionMaskSizeMismatch)
	case errors.Is(err, chat.ErrSelectionMaskFormatMismatch):
		// The artboard snapshot is not of the mask's format (#583): refused
		// before anything is submitted. A Schema without the text keeps the
		// invalid-mask refusal.
		message := s.application.Chat.Presentation.Messages.SelectionMaskFormatMismatch
		if message == "" {
			message = s.application.Chat.Presentation.Messages.SelectionMaskInvalid
		}
		s.writeChatError(writer, http.StatusBadRequest, message)
	case errors.Is(err, chat.ErrSelectionMaskNoModel):
		// The frozen mask cannot be bound by any available image model: say so
		// now instead of failing at the tool (#380 step 2). A Schema without the
		// text keeps the generic parameter refusal.
		message := s.application.Chat.Presentation.Messages.MaskNoSupportedModel
		if message == "" {
			message = s.application.Chat.Presentation.Messages.InvalidParameters
		}
		s.writeChatError(writer, http.StatusBadRequest, message)
	case err != nil:
		s.writeChatInternalError(writer, err)
	default:
		scheduleErr := s.chatScheduler.Schedule(
			request.Context(),
			chat.ProcessTurn{
				OwnerID:            principal.ID(),
				SessionID:          sessionID,
				AssistantMessageID: assistant.ID,
				Options:            options,
			},
		)
		if scheduleErr != nil {
			s.logger.ErrorContext(
				request.Context(),
				"提交 Chat Agent 任务失败",
				"session_id", sessionID,
				"assistant_message_id", assistant.ID,
				"error", scheduleErr,
			)
			// The turn was failed at once and never ran: a repeat of this send
			// starts a fresh turn instead of answering the failed one (#665).
			if releaseErr := s.chat.ReleaseTurnKey(context.WithoutCancel(request.Context()), principal.ID(), sessionID, idempotencyKey, assistant.ID); releaseErr != nil {
				s.logger.ErrorContext(request.Context(), "释放 Chat 发送幂等键失败", "session_id", sessionID, "error", releaseErr)
			}
			s.writeChatError(
				writer,
				http.StatusServiceUnavailable,
				s.application.Chat.Presentation.Messages.AgentBusy,
			)
			return
		}
		responseFields := s.application.Chat.API.ResponseFields
		writeJSON(writer, http.StatusAccepted, map[string]any{
			responseFields.MessageID: assistant.ID,
			responseFields.SessionID: sessionID,
		})
	}
}

func (s *Server) legacyDeleteChatMessage(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	route := s.application.Runtime.HTTP.LegacyRoutes.ChatMessage
	sessionID := configuredPathValue(request, route, 0)
	messageID := configuredPathValue(request, route, 1)
	var err error
	// #645: a deletion that replaces the last turn names the turn's messages
	// still to delete; the server deletes only when they are its last turn.
	if field := s.application.Chat.API.Fields.LastTurn; field != "" && request.URL.Query().Has(field) {
		err = s.chat.DeleteLastTurnMessage(request.Context(), principal.ID(), sessionID, messageID,
			request.URL.Query()[field])
	} else {
		err = s.chat.DeleteMessage(
			request.Context(),
			principal.ID(),
			sessionID,
			messageID,
		)
	}
	switch {
	case errors.Is(err, chat.ErrTurnActive):
		s.writeChatError(writer, http.StatusConflict, s.application.Chat.Presentation.Messages.TurnActive)
	case errors.Is(err, chat.ErrNotLastTurn):
		s.writeChatError(writer, http.StatusConflict, s.application.Chat.Presentation.Messages.NotLastTurn)
	case errors.Is(err, chat.ErrSessionNotFound):
		s.writeChatError(
			writer,
			http.StatusNotFound,
			s.application.Chat.Presentation.Messages.SessionNotFound,
		)
	case errors.Is(err, chat.ErrMessageNotFound):
		s.writeChatError(
			writer,
			http.StatusNotFound,
			s.application.Chat.Presentation.Messages.MessageNotFound,
		)
	case err != nil:
		s.writeChatInternalError(writer, err)
	default:
		s.logChatAudit(
			request,
			principal,
			s.application.Chat.Audit.DeleteAction,
			s.application.Chat.Audit.MessageResourceType,
			messageID,
		)
		writer.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) legacyChatStream(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	route := s.application.Runtime.HTTP.LegacyRoutes.ChatStream
	sessionID := configuredPathValue(request, route, 0)
	fromID, _ := strconv.ParseInt(
		request.URL.Query().Get(s.application.Chat.API.Fields.FromID),
		10,
		64,
	)
	if lastID, err := strconv.ParseInt(request.Header.Get("Last-Event-ID"), 10, 64); err == nil && lastID >= 0 && lastID < int64(^uint64(0)>>1) && lastID+1 > fromID {
		fromID = lastID + 1
	}
	if fromID < 0 {
		fromID = 0
	}
	subscription, err := s.chat.Subscribe(
		request.Context(),
		principal.ID(),
		sessionID,
		fromID,
	)
	switch {
	case errors.Is(err, chat.ErrSessionNotFound):
		s.writeChatError(
			writer,
			http.StatusNotFound,
			s.application.Chat.Presentation.Messages.SessionNotFound,
		)
		return
	case errors.Is(err, chat.ErrStreamNotFound):
		writer.WriteHeader(http.StatusNoContent)
		return
	case err != nil:
		s.writeChatInternalError(writer, err)
		return
	}
	defer subscription.Close()
	for name, value := range s.application.Chat.Stream.Headers {
		writer.Header().Set(name, value)
	}
	controller := http.NewResponseController(writer)
	setDeadline := func() bool {
		err := controller.SetWriteDeadline(time.Now().Add(time.Duration(s.application.Chat.Stream.WriteTimeoutMilliseconds) * time.Millisecond))
		return err == nil || errors.Is(err, http.ErrNotSupported)
	}
	if !setDeadline() {
		return
	}
	defer controller.SetWriteDeadline(time.Time{})
	writer.WriteHeader(http.StatusOK)
	flush := func() bool { err := controller.Flush(); return err == nil || errors.Is(err, http.ErrNotSupported) }
	retryFrame := strings.ReplaceAll(
		s.application.Chat.Stream.RetryFrameTemplate,
		"{milliseconds}",
		strconv.Itoa(s.application.Chat.Stream.RetryMilliseconds),
	)
	if _, err := io.WriteString(writer, retryFrame); err != nil {
		return
	}
	for _, event := range subscription.Replay {
		if !setDeadline() {
			return
		}
		if !s.writeChatEvent(writer, event) {
			return
		}
		if s.chatEventIsDone(event) {
			if !flush() {
				return
			}
			return
		}
	}
	if !flush() {
		return
	}
	if subscription.Status != s.application.Chat.State.Active {
		return
	}
	heartbeat := time.NewTicker(
		time.Duration(
			s.application.Chat.Stream.HeartbeatMilliseconds,
		) * time.Millisecond,
	)
	defer heartbeat.Stop()
	heartbeatFrame := s.chatHeartbeatFrame()
	for {
		select {
		case <-request.Context().Done():
			return
		case event, open := <-subscription.Events:
			if !open || !setDeadline() || !s.writeChatEvent(writer, event) {
				return
			}
			if !flush() {
				return
			}
			if s.chatEventIsDone(event) {
				return
			}
		case <-heartbeat.C:
			if !setDeadline() {
				return
			}
			if _, err := io.WriteString(writer, heartbeatFrame); err != nil {
				return
			}
			if !flush() {
				return
			}
		}
	}
}

// chatHeartbeatFrame is what the stream writes while a turn is quiet. With
// stream.event_types.heartbeat declared (#375) it is a data frame an EventSource
// can observe, {"<event_fields.type>":"<heartbeat>"} in the Schema's prefix and
// suffix, written without an id line: it is not a stored event, takes no event
// id and so never moves the client's replay cursor, and it carries no progress.
// Without that declaration it stays the comment frame, which no EventSource
// handler sees.
func (s *Server) chatHeartbeatFrame() string {
	stream := s.application.Chat.Stream
	if stream.EventTypes.Heartbeat == "" {
		return stream.HeartbeatFrame
	}
	encoded, err := json.Marshal(map[string]string{
		stream.EventFields.Type: stream.EventTypes.Heartbeat,
	})
	if err != nil {
		return stream.HeartbeatFrame
	}
	return stream.EventPrefix + string(encoded) + stream.EventSuffix
}

func (s *Server) writeChatEvent(
	writer io.Writer,
	event chat.Event,
) bool {
	encoded, err := json.Marshal(event.Data)
	if err != nil {
		return false
	}
	_, err = io.WriteString(
		writer,
		strings.ReplaceAll(s.application.Chat.Stream.IDFrameTemplate, "{id}", strconv.FormatInt(event.ID, 10))+
			s.application.Chat.Stream.EventPrefix+
			string(encoded)+
			s.application.Chat.Stream.EventSuffix,
	)
	return err == nil
}

func (s *Server) chatEventIsDone(event chat.Event) bool {
	return event.Data[s.application.Chat.Stream.EventFields.Type] ==
		s.application.Chat.Stream.EventTypes.Done
}

func (s *Server) chatSessionWire(
	ctx context.Context,
	writer http.ResponseWriter,
	session chat.Session,
	includeCount bool,
) map[string]any {
	return s.chatSessionWireWithBudgets(ctx, writer, session, includeCount, nil, nil, nil)
}

// chatSessionSources reads, per session, where it came from (#332): the
// Schema's mcp source for a session an outside caller reached through the
// external MCP service, the chat one for every other. The sessions are read in
// one batch, so a page of the list costs one lookup and not one per row. A
// failed read is logged and leaves every session on the chat source: the list
// itself is still served, and a group heading is not worth failing it for.
func (s *Server) chatSessionSources(
	ctx context.Context,
	ownerID string,
	sessions []chat.Session,
) map[string]string {
	sources := make(map[string]string, len(sessions))
	for _, session := range sessions {
		sources[session.ID] = chat.SessionSourceChat
	}
	if s.mcpAssets == nil || len(sessions) == 0 {
		return sources
	}
	sessionIDs := make([]string, 0, len(sessions))
	for _, session := range sessions {
		sessionIDs = append(sessionIDs, session.ID)
	}
	marked, err := s.mcpAssets.Marked(ctx, ownerID, sessionIDs)
	if err != nil {
		if s.logger != nil {
			s.logger.ErrorContext(ctx, "读取会话的 MCP 来源失败，按普通会话处理",
				"owner_id", ownerID, "session_count", len(sessionIDs), "error", err)
		}
		return sources
	}
	for sessionID, isMCP := range marked {
		if isMCP {
			sources[sessionID] = chat.SessionSourceMCP
		}
	}
	return sources
}

// chatPlanStepProgress projects the plan steps of the given sessions (#410).
// summaries is the same batch the budget member is read from, so the steps and
// the plan they belong to can never come from two different reads. A failed
// projection is logged and yields no statuses: the card then pairs steps with
// Tasks itself, as it did before, instead of showing a half-projected plan.
func (s *Server) chatPlanStepProgress(
	ctx context.Context,
	ownerID string,
	summaries map[string]budget.Summary,
) map[string][]budget.StepStatus {
	if len(summaries) == 0 {
		return map[string][]budget.StepStatus{}
	}
	progress, err := s.chat.ProductionPlanProgress(ctx, ownerID, summaries)
	if err != nil {
		if s.logger != nil {
			s.logger.ErrorContext(ctx, "投影制作计划步骤失败",
				"owner_id", ownerID, "session_count", len(summaries), "error", err)
		}
		return map[string][]budget.StepStatus{}
	}
	return progress
}

// chatSessionWireWithBudgets projects one session. summaries is the list
// prefetch: a non-nil map means the caller read every listed session's current
// plan in one round trip, so a missing key is a session without a plan. A nil
// map keeps the single-session read, whose failure is logged instead of
// silently dropping the budget member (#103 review C6). sources is the same
// kind of prefetch for where a session came from (#332); nil reads that one
// session.
func (s *Server) chatSessionWireWithBudgets(
	ctx context.Context,
	writer http.ResponseWriter,
	session chat.Session,
	includeCount bool,
	summaries map[string]budget.Summary,
	progress map[string][]budget.StepStatus,
	sources map[string]string,
) map[string]any {
	fields := s.application.Chat.API.ResponseFields
	if fields.Source != "" && sources == nil {
		sources = s.chatSessionSources(ctx, session.OwnerID, []chat.Session{session})
	}
	title := session.Title
	if session.TitleSource == chat.TitleSourcePending {
		// Until the automatic title arrives the session shows the Schema
		// default, in the reader's locale; the stored title stays the default.
		title = traceFromWriter(writer).localeText(title)
	}
	result := map[string]any{
		fields.ID:               session.ID,
		fields.Title:            title,
		fields.CreatedAt:        session.CreatedAt,
		fields.UpdatedAt:        session.UpdatedAt,
		fields.ApprovalMode:     s.chat.NormalizeApprovalMode(session.ApprovalMode),
		fields.AgentScope:       s.chat.NormalizeAgentScope(session.AgentScope),
		fields.EstimatedCredits: session.EstimatedCredits,
	}
	if fields.Source != "" {
		// #332: where the session came from, so the person can tell an outside
		// caller's session (the external MCP service) from an ordinary one.
		result[fields.Source] = sources[session.ID]
	}
	if session.ParentSessionID != "" {
		if fields.ParentSessionID != "" {
			result[fields.ParentSessionID] = session.ParentSessionID
		}
		if fields.ParentMessageID != "" {
			result[fields.ParentMessageID] = session.ParentMessageID
		}
		if fields.ParentTitle != "" {
			result[fields.ParentTitle] = session.ParentTitle
		}
		if fields.ParentDeleted != "" {
			result[fields.ParentDeleted] = session.ParentDeleted
		}
	}
	if fields.Brief != "" {
		result[fields.Brief] = productionBriefWire(session.Brief)
	}
	if fields.StyleLock != "" {
		lockWire := map[string]any{
			s.application.Chat.API.StyleLock.Enabled:    session.StyleLock.Enabled,
			s.application.Chat.API.StyleLock.Text:       session.StyleLock.Text,
			s.application.Chat.API.StyleLock.References: append([]string(nil), session.StyleLock.References...),
		}
		if names := s.application.Chat.API.StyleLock; names.Source != "" {
			lockWire[names.Source] = session.StyleLockSource
		}
		result[fields.StyleLock] = lockWire
	}
	if fields.ProjectID != "" && session.ProjectID != "" {
		result[fields.ProjectID] = session.ProjectID
	}
	if fields.StyleLockSource != "" && session.StyleLockSource != "" {
		result[fields.StyleLockSource] = session.StyleLockSource
	}
	if fields.ExplicitModel3D != "" && session.ExplicitModel3D != "" {
		result[fields.ExplicitModel3D] = session.ExplicitModel3D
	}
	if fields.ExplicitModelImage != "" && session.ExplicitModelImage != "" {
		result[fields.ExplicitModelImage] = session.ExplicitModelImage
	}
	if len(session.PriceTotals) > 0 {
		delete(result, fields.EstimatedCredits)
		result["price_totals"] = session.PriceTotals
	}
	if field := fields.Budget; field != "" && s.executionGrants != nil {
		// The session's current production plan (#103). A session without a plan
		// omits the member rather than claiming an empty one.
		if summaries != nil {
			if summary, found := summaries[session.ID]; found {
				result[field] = summary
			}
		} else if summary, found, err := s.executionGrants.BudgetSummary(ctx, session.OwnerID, session.ID); err != nil {
			if s.logger != nil {
				s.logger.ErrorContext(ctx, "读取会话生产预算失败",
					"owner_id", session.OwnerID, "session_id", session.ID, "error", err)
			}
		} else if found {
			// #410: the plan's per-step standing, read from the session's
			// Tasks. A caller that did not project it leaves Steps empty and
			// the browser pairs steps with Tasks itself.
			if progress == nil {
				progress = s.chatPlanStepProgress(ctx, session.OwnerID,
					map[string]budget.Summary{session.ID: summary})
			}
			summary.Steps = progress[session.ID]
			result[field] = summary
		}
	}
	if includeCount {
		result[fields.Count] = map[string]any{
			fields.Messages: session.Messages,
		}
	}
	return result
}

func (s *Server) chatMessageWire(locale string, message chat.Message) map[string]any {
	fields := s.application.Chat.API.ResponseFields
	images, _ := json.Marshal(message.ImageURLs)
	tools := make([]map[string]any, 0, len(message.ToolCalls))
	for _, call := range message.ToolCalls {
		item := map[string]any{
			fields.ToolName:      call.Name,
			fields.ToolArguments: string(call.Arguments),
		}
		if call.TaskID != "" {
			item[fields.TaskID] = call.TaskID
		}
		if call.NativeQuote != nil {
			item["native_quote"] = s.quoteIn(locale, generation.Offering{}, call.NativeQuote)
		}
		if call.NativeQuote == nil && call.EstimatedCredits > 0 {
			item[fields.EstimatedCredits] = call.EstimatedCredits
		}
		if call.ApprovalSource != "" {
			item[fields.ApprovalSource] = call.ApprovalSource
		}
		// #103: a read-only tool's compact result, shown as one line. The
		// field name is the Schema's; old Catalogs leave the member out.
		if len(call.Summary) > 0 && fields.ToolSummary != "" {
			item[fields.ToolSummary] = call.Summary
		}
		tools = append(tools, item)
	}
	toolJSON, _ := json.Marshal(tools)
	wire := map[string]any{
		fields.ID:          message.ID,
		fields.SessionID:   message.SessionID,
		fields.Role:        message.Role,
		fields.Content:     message.Content,
		fields.ImageURLs:   string(images),
		fields.Attachments: s.chatAttachmentWire(message.Attachments),
		fields.ToolCalls:   string(toolJSON),
		fields.CreatedAt:   message.CreatedAt,
	}
	// #548: the Skills this reply used, read from its persisted calls. A system Skill's name is Schema
	// text in the reader's locale; a personal Skill's name stays as written.
	if fields.UsedSkills != "" {
		if used := chat.UsedSkills(message.ToolCalls); len(used) > 0 {
			for index := range used {
				used[index].DisplayName = s.textIn(locale, used[index].DisplayName)
			}
			wire[fields.UsedSkills] = used
		}
	}
	// #65: the structured multiview request, so regenerating the reply binds the same pictures and views.
	if message.Multiview != nil && fields.Multiview != "" {
		wire[fields.Multiview] = message.Multiview
	}
	// #403: the reply of a turn that has not ended is pending whatever text it holds. The member is left
	// out for every other message (the placeholder text still reads as pending to the browser, as before).
	if message.TurnActive && fields.IsPending != "" {
		wire[fields.IsPending] = true
	}
	return wire
}

// chatAttachmentWire projects a message's attachments with the Schema's member
// names. It carries platform IDs and handles only.
func (s *Server) chatAttachmentWire(attachments []chat.Attachment) []map[string]any {
	names := s.application.Chat.API.Attachment
	result := make([]map[string]any, 0, len(attachments))
	for _, attachment := range attachments {
		item := map[string]any{
			names.Handle: attachment.Handle,
			names.Kind:   attachment.Kind,
		}
		for name, value := range map[string]string{
			names.Role:      attachment.Role,
			names.AssetID:   attachment.AssetID,
			names.TaskID:    attachment.TaskID,
			names.CaptureID: attachment.CaptureID,
			names.URL:       attachment.URL,
		} {
			if value != "" {
				item[name] = value
			}
		}
		if attachment.ImageSlot > 0 {
			item[names.ImageSlot] = attachment.ImageSlot
		}
		result = append(result, item)
	}
	return result
}

// maximumAttachmentClaimLength bounds each string of an attachment claim; a
// platform ID or URL is far shorter.
const maximumAttachmentClaimLength = 2048

// maximumCanvasSourceClaims bounds the layer pictures one artboard snapshot
// claim may name (#189): each is verified with storage reads, and resolving a
// source Task needs only the few picture layers a person arranges.
const maximumCanvasSourceClaims = 64

// chatAttachmentRefs reads untrusted attachment claims. Only the Schema's
// member names are read, every value is bounded, and unknown members are
// ignored; the service decides what is true.
func (s *Server) chatAttachmentPurposes(body map[string]json.RawMessage, field string) ([]chat.AttachmentPurpose, bool) {
	raw, present := body[field]
	if field == "" || !present {
		return nil, true
	}
	var items []map[string]json.RawMessage
	if string(raw) == "null" || json.Unmarshal(raw, &items) != nil {
		return nil, false
	}
	names := s.application.Chat.API.Attachment
	result := make([]chat.AttachmentPurpose, 0, len(items))
	for _, item := range items {
		var purpose chat.AttachmentPurpose
		if len(item) != 2 || names.ImageSlot == "" || names.Purpose == "" || names.ImageSlot == names.Purpose ||
			json.Unmarshal(item[names.ImageSlot], &purpose.ImageSlot) != nil || json.Unmarshal(item[names.Purpose], &purpose.Purpose) != nil {
			return nil, false
		}
		result = append(result, purpose)
	}
	return result, true
}

func (s *Server) chatAttachmentRefs(body map[string]json.RawMessage, field string) []chat.AttachmentRef {
	if field == "" {
		return nil
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(body[field], &items); err != nil {
		return nil
	}
	limit := s.application.Chat.Context.MaximumAttachmentsPerMessage + s.application.Chat.Context.MaximumSelection
	refs := make([]chat.AttachmentRef, 0, len(items))
	for _, item := range items {
		if limit > 0 && len(refs) >= limit {
			break
		}
		refs = append(refs, s.chatAttachmentRef(item))
	}
	return refs
}

// chatMentions reads the untrusted `@` references of a message: a token and the
// claim about the picture it names, with the Schema's member names.
func (s *Server) chatMentions(body map[string]json.RawMessage, field string) []chat.MentionRef {
	if field == "" {
		return nil
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(body[field], &items); err != nil {
		return nil
	}
	limit := s.application.Chat.Context.MaximumAttachmentsPerMessage + s.application.Chat.Context.MaximumSelection
	tokenName := s.application.Chat.API.Attachment.Token
	mentions := make([]chat.MentionRef, 0, len(items))
	for _, item := range items {
		if limit > 0 && len(mentions) >= limit {
			break
		}
		var token string
		if err := json.Unmarshal(item[tokenName], &token); err != nil {
			continue
		}
		mentions = append(mentions, chat.MentionRef{Token: token, Ref: s.chatAttachmentRef(item)})
	}
	return mentions
}

// chatSelectionMask reads the selection mask claim of a canvas turn (#244).
// An absent or null member is no mask; an object without the declared asset
// member is a mask with an empty ID and is refused by the service.
func (s *Server) chatSelectionMask(body map[string]json.RawMessage, field string) *chat.SelectionMaskRef {
	if field == "" {
		return nil
	}
	raw, present := body[field]
	if !present || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return &chat.SelectionMaskRef{}
	}
	nested := s.application.Chat.API.SelectionMask.MaskAssetID
	var assetID string
	if nested != "" {
		_ = json.Unmarshal(members[nested], &assetID)
	}
	if len(assetID) > maximumAttachmentClaimLength {
		assetID = ""
	}
	return &chat.SelectionMaskRef{MaskAssetID: assetID}
}

// chatAttachmentRef reads one untrusted claim with the Schema's member names.
func (s *Server) chatAttachmentRef(item map[string]json.RawMessage) chat.AttachmentRef {
	names := s.application.Chat.API.Attachment
	text := func(name string) string {
		var value string
		if err := json.Unmarshal(item[name], &value); err != nil || len(value) > maximumAttachmentClaimLength {
			return ""
		}
		return value
	}
	var slot, layers int
	_ = json.Unmarshal(item[names.ImageSlot], &slot)
	if names.CanvasLayers != "" {
		// Only a count; the service bounds it and reads it for the canvas snapshot alone (#272).
		_ = json.Unmarshal(item[names.CanvasLayers], &layers)
	}
	var sources []string
	if names.CanvasSources != "" {
		// Picture URLs of the snapshot's layers (#189); the service verifies
		// each one and keeps only the session's Tasks.
		var claimed []string
		if err := json.Unmarshal(item[names.CanvasSources], &claimed); err == nil {
			for _, source := range claimed {
				if source != "" && len(source) <= maximumAttachmentClaimLength && len(sources) < maximumCanvasSourceClaims {
					sources = append(sources, source)
				}
			}
		}
	}
	return chat.AttachmentRef{
		Kind:          text(names.Kind),
		URL:           text(names.URL),
		AssetID:       text(names.AssetID),
		TaskID:        text(names.TaskID),
		CaptureID:     text(names.CaptureID),
		ImageSlot:     slot,
		CanvasLayers:  layers,
		CanvasSources: sources,
	}
}

func (s *Server) decodeOptionalChatObject(
	writer http.ResponseWriter,
	request *http.Request,
) map[string]json.RawMessage {
	if request.Body == nil {
		return map[string]json.RawMessage{}
	}
	request.Body = http.MaxBytesReader(
		writer,
		request.Body,
		s.application.Runtime.HTTP.JSONBodyMaxBytes,
	)
	var body map[string]json.RawMessage
	if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
		return map[string]json.RawMessage{}
	}
	return body
}

func (s *Server) decodeRequiredChatObject(
	writer http.ResponseWriter,
	request *http.Request,
) (map[string]json.RawMessage, bool) {
	request.Body = http.MaxBytesReader(
		writer,
		request.Body,
		s.application.Runtime.HTTP.JSONBodyMaxBytes,
	)
	decoder := json.NewDecoder(request.Body)
	var body map[string]json.RawMessage
	if err := decoder.Decode(&body); err != nil {
		s.writeChatInternalError(writer, err)
		return nil, false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		s.writeChatInternalError(writer, err)
		return nil, false
	}
	return body, true
}

func chatString(body map[string]json.RawMessage, field string) string {
	var value string
	_ = json.Unmarshal(body[field], &value)
	return value
}

func chatStrings(body map[string]json.RawMessage, field string) []string {
	var value []string
	_ = json.Unmarshal(body[field], &value)
	return value
}

func chatInts(body map[string]json.RawMessage, field string) []int {
	var value []int
	_ = json.Unmarshal(body[field], &value)
	return value
}

// chatParameters 只接受对象形式的参数映射；标量、数组或 null 都按无效请求处理。
func chatParameters(
	body map[string]json.RawMessage,
	field string,
) (map[string]json.RawMessage, bool) {
	if field == "" {
		return nil, true
	}
	raw, exists := body[field]
	if !exists {
		return nil, true
	}
	var parameters map[string]json.RawMessage
	if err := json.Unmarshal(raw, &parameters); err != nil || parameters == nil {
		return nil, false
	}
	return parameters, true
}

// chatSendFingerprint is the digest a keyed send is compared by (#665): the
// request body with its top-level members in name order, and the request
// language the turn is started in. A browser repeating a send sends the same
// bytes, so the same request always has the same digest.
func chatSendFingerprint(body map[string]json.RawMessage, locale string) string {
	canonical, _ := json.Marshal(body)
	digest := sha256.New()
	digest.Write([]byte(locale))
	digest.Write([]byte{0})
	digest.Write(canonical)
	return hex.EncodeToString(digest.Sum(nil))
}

func (s *Server) writeChatError(
	writer http.ResponseWriter,
	status int,
	message string,
) {
	body := map[string]string{
		s.application.Chat.API.ResponseFields.Error: traceFromWriter(writer).localeText(message),
	}
	// #240: the error the person sees carries the ID the access log records.
	if trace := traceFromWriter(writer); trace != nil {
		trace.noteProblem("chat_error", message, nil)
		body["request_id"] = trace.id
	}
	writeJSON(writer, status, body)
}

func (s *Server) writeChatInternalError(writer http.ResponseWriter, causes ...error) {
	for _, cause := range causes {
		noteCause(writer, cause)
	}
	s.writeChatError(
		writer,
		http.StatusInternalServerError,
		s.application.Chat.Presentation.Messages.InternalError,
	)
}

// legacyCancelChatTurn 用户停止当前会话的活动轮次：服务端中断 LLM 与
// 工具执行并尽力取消已绑定的生成任务，而不是只断开前端 SSE。
func (s *Server) legacyCancelChatTurn(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	sessionID := configuredPathValue(
		request,
		s.application.Runtime.HTTP.LegacyRoutes.ChatTurnCancel,
		0,
	)
	if sessionID == "" {
		s.writeChatError(
			writer,
			http.StatusBadRequest,
			s.application.Chat.Presentation.Messages.InvalidParameters,
		)
		return
	}
	active, err := s.chatScheduler.CancelTurn(
		request.Context(),
		principal.ID(),
		sessionID,
	)
	if err != nil {
		s.logger.ErrorContext(
			request.Context(),
			"停止对话轮次失败",
			"session_id", sessionID,
			"error", err,
		)
		s.writeChatInternalError(writer, err)
		return
	}
	s.logChatAudit(
		request,
		principal,
		s.application.Chat.Audit.DeleteAction,
		s.application.Chat.Audit.MessageResourceType,
		sessionID,
	)
	writeJSON(writer, http.StatusOK, map[string]any{
		s.application.Chat.API.Fields.TurnCanceled: active,
	})
}

// legacyChatTurnBackgroundAvailable tells the composer whether the session's
// waiting turn may stop waiting while its Tasks keep running (#137). The
// owner scope comes from the principal; another person's session reads false.
// The composer polls it, so a read that fails is answered false: the
// implementation logs the failure at a bounded rate instead of a 500 per poll.
func (s *Server) legacyChatTurnBackgroundAvailable(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	sessionID := configuredPathValue(request, s.application.Runtime.HTTP.LegacyRoutes.ChatTurnBackground, 0)
	backgrounder, ok := s.chatScheduler.(ChatTurnBackgrounder)
	if sessionID == "" || !ok {
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidParameters)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		s.application.Chat.API.Fields.TurnBackgroundAvailable: backgrounder.TurnBackgroundAvailable(
			request.Context(), principal.ID(), sessionID),
	})
}

// legacyContinueChatTurnInBackground ends the session's waiting turn without
// cancelling its Tasks (#137). A turn that does not qualify (no paid-task step
// the Schema allows waiting, not queued upstream nor past the Schema threshold,
// or a stop already requested) is refused with the Schema's reason and keeps
// waiting. A SkillRun's Task joins that wait only in a batch behind a waiting
// generation step.
func (s *Server) legacyContinueChatTurnInBackground(
	writer http.ResponseWriter,
	request *http.Request,
	principal access.Principal,
) {
	sessionID := configuredPathValue(request, s.application.Runtime.HTTP.LegacyRoutes.ChatTurnBackground, 0)
	backgrounder, ok := s.chatScheduler.(ChatTurnBackgrounder)
	if sessionID == "" || !ok {
		s.writeChatError(writer, http.StatusBadRequest, s.application.Chat.Presentation.Messages.InvalidParameters)
		return
	}
	err := backgrounder.ContinueTurnInBackground(request.Context(), principal.ID(), sessionID)
	if errors.Is(err, chat.ErrTurnBackgroundUnavailable) {
		noteCause(writer, err)
		message := s.application.Chat.Presentation.Messages.InvalidParameters
		if policy := s.application.Chat.Agent.BackgroundWait; policy != nil {
			message = policy.UnavailableMessage
		}
		s.writeChatError(writer, http.StatusConflict, message)
		return
	}
	if err != nil {
		s.logger.ErrorContext(request.Context(), "停止等待并转入后台失败", "session_id", sessionID, "error", err)
		s.writeChatInternalError(writer, err)
		return
	}
	// Audited like the stop route: the action, the actor and the session.
	s.logChatAudit(
		request,
		principal,
		s.application.Chat.Audit.TurnBackgroundAction,
		s.application.Chat.Audit.MessageResourceType,
		sessionID,
	)
	writeJSON(writer, http.StatusOK, map[string]any{
		s.application.Chat.API.Fields.TurnBackgrounded: true,
	})
}

func (s *Server) logChatAudit(
	request *http.Request,
	principal access.Principal,
	action string,
	resourceType string,
	resourceID string,
) {
	s.recordProductAudit(request, administration.AuditEvent{
		Action:       action,
		ActorID:      principal.ID(),
		ActorName:    principal.Claims.Name,
		ResourceType: resourceType,
		ResourceID:   resourceID,
	})
}

func configuredPathValue(
	request *http.Request,
	route string,
	index int,
) string {
	names := configuredPathParameters(route)
	if index < 0 || index >= len(names) {
		return ""
	}
	return request.PathValue(names[index])
}

func configuredPathParameters(route string) []string {
	var names []string
	for {
		start := strings.IndexByte(route, '{')
		if start < 0 {
			break
		}
		route = route[start+1:]
		end := strings.IndexByte(route, '}')
		if end < 0 {
			break
		}
		names = append(names, route[:end])
		route = route[end+1:]
	}
	return names
}

// maximumDomainModels bounds the per-domain model map of one request.
const maximumDomainModels = 8

// chatDomainModels reads the model the user chose in each workspace domain.
// Only plain string entries are kept; the tools match them against real
// Offerings, so an unknown domain or model id has no effect.
func chatDomainModels(body map[string]json.RawMessage, field string) map[string]string {
	if field == "" {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body[field], &raw); err != nil {
		return nil
	}
	result := make(map[string]string, len(raw))
	for domain, encoded := range raw {
		var model string
		if len(result) >= maximumDomainModels || json.Unmarshal(encoded, &model) != nil ||
			model == "" || len(model) > maximumAttachmentClaimLength || len(domain) > maximumAttachmentClaimLength {
			continue
		}
		result[domain] = model
	}
	if len(result) == 0 {
		return nil
	}
	return result
}
