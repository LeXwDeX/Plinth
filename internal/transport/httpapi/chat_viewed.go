package httpapi

import (
	"errors"
	"net/http"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// postChatSessionViewed records that the caller opened one of their sessions
// (#1174). It only moves the session's last viewed time, which the unread
// marker of the session list reads; the session, its Tasks and its list order
// are untouched. A missing session and a foreign one are the same 404.
func (s *Server) postChatSessionViewed(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	err := s.chat.MarkSessionViewed(request.Context(), string(owner), request.PathValue("sessionID"))
	switch {
	case errors.Is(err, chat.ErrSessionNotFound):
		s.writeChatError(writer, http.StatusNotFound, s.application.Chat.Presentation.Messages.SessionNotFound)
	case err != nil:
		s.writeChatInternalError(writer, err)
	default:
		writer.Header().Set("Cache-Control", s.application.Runtime.HTTP.PrivateCacheControl)
		writer.WriteHeader(http.StatusNoContent)
	}
}

// withChatSessionUnread adds the unread members of one listed session. Only the
// session list calls it: the unread count is filled by the list reads, and a
// single-session read does not claim a count it never computed.
func (s *Server) withChatSessionUnread(wire map[string]any, session chat.Session) map[string]any {
	fields := s.application.Chat.API.ResponseFields
	if fields.HasUnread != "" {
		wire[fields.HasUnread] = session.UnreadTasks > 0
	}
	if fields.UnreadTaskCount != "" {
		wire[fields.UnreadTaskCount] = session.UnreadTasks
	}
	return wire
}
