package httpapi

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// #1421: a view held by a free refetch is refused with that reason; an older
// Catalog without the text keeps the generic one.
func TestThreeViewHeldByARefetchSaysSo1421(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for held, want := range map[error][2]string{
		skillrun.ErrRefetching: {"three_view_refetching", "ui.workspace.processing.plan_retry_refetching"},
		skillrun.ErrRefetched:  {"three_view_refetched", "ui.studio.three_view.refetch_delivered"},
		// #1429: a view drawn from another view waits for it, and says so.
		threeview.ErrSourceNotReady: {"three_view_source_not_ready", "ui.studio.three_view.source_not_ready"},
	} {
		server := &Server{application: product.Application()}
		for _, key := range []string{want[1], "error.three_view_conflict"} {
			recorder := httptest.NewRecorder()
			server.writeThreeViewError(recorder, errors.Join(threeview.ErrConflict, held))
			var body struct{ Code, Detail string }
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || recorder.Code != http.StatusConflict ||
				body.Code != want[0] || body.Detail == "" || body.Detail != server.message(key) {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			messages := maps.Clone(server.application.Content.Messages)
			delete(messages, want[1])
			server.application.Content.Messages = messages
		}
	}
}
