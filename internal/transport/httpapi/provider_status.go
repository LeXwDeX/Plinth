package httpapi

import (
	"context"
	"net/http"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providerstatus"
)

// ProviderStatusReader is the shared, briefly kept summary of the providers
// (providerstatus.Service).
type ProviderStatusReader interface {
	Snapshot(ctx context.Context) (*providerstatus.Snapshot, error)
}

// providerStatusRow is one provider on the wire. FailureRate is a fraction of
// one, and null when no Task ended in the window.
type providerStatusRow struct {
	Provider    string   `json:"provider"`
	Name        string   `json:"name"`
	State       string   `json:"state"`
	Queued      int      `json:"queued"`
	Running     int      `json:"running"`
	FailureRate *float64 `json:"failure_rate"`
}

type providerStatusResponse struct {
	WindowSeconds int                 `json:"window_seconds"`
	Providers     []providerStatusRow `json:"providers"`
}

// registerProviderStatusContract serves the providers' status (#1263) to every
// signed-in person. It is registered only when the Catalog declares
// application.provider_status and its route.
func (s *Server) registerProviderStatusContract() {
	if route := s.application.Runtime.HTTP.Routes.ProviderStatus; route != "" && s.providerStatus != nil {
		s.mux.HandleFunc("GET "+route, s.withIdentity(s.getProviderStatus))
	}
}

func (s *Server) getProviderStatus(writer http.ResponseWriter, request *http.Request, _ generation.OwnerID) {
	snapshot, err := s.providerStatus.Snapshot(request.Context())
	if err != nil {
		noteCause(writer, err)
		s.writeMessageProblem(writer, http.StatusInternalServerError, "internal", "error.internal")
		return
	}
	locale := requestLocale(request)
	response := providerStatusResponse{WindowSeconds: snapshot.WindowSeconds, Providers: make([]providerStatusRow, len(snapshot.Providers))}
	for index, row := range snapshot.Providers {
		response.Providers[index] = providerStatusRow{Provider: row.ID, Name: s.textIn(locale, row.Name), State: row.State,
			Queued: row.Queued, Running: row.Running, FailureRate: row.FailureRate}
	}
	writer.Header().Set("Cache-Control", s.application.Runtime.HTTP.PrivateCacheControl)
	writeJSON(writer, http.StatusOK, response)
}
