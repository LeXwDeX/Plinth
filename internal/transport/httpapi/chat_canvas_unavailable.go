package httpapi

import (
	"errors"
	"net/http"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// getChatSessionCanvasUnavailable names the picture layers of the caller's own
// board that the Agent would not receive (#1300). It only reads; a missing
// session and a foreign one are the same 404.
func (s *Server) getChatSessionCanvasUnavailable(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	layers, err := s.chat.UnavailableCanvasLayers(request.Context(), string(owner), request.PathValue("sessionID"))
	if err != nil {
		if errors.Is(err, chat.ErrSessionNotFound) {
			noteCause(writer, err)
			s.writeChatError(writer, http.StatusNotFound, s.application.Chat.Presentation.Messages.SessionNotFound)
			return
		}
		s.writeChatInternalError(writer, err)
		return
	}
	writer.Header().Set("Cache-Control", s.application.Runtime.HTTP.PrivateCacheControl)
	writeJSON(writer, http.StatusOK, map[string]any{"layer_ids": append([]string{}, layers...)})
}
