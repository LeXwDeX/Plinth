package httpapi

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// #121: a plan refused with a Schema reason (a Remesh budget over a later
// step's source limit) shows that reason with a 400; any other invalid plan
// keeps the generic message.
func TestProcessingPlanRefusalShowsTheSchemaReasonOnlyWhenItHasOne(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{application: product.Application()}
	messages := product.Application().Runtime.GenerationMessages
	reason := messages.PlanSourceFaceLimitRefusal("Meshy Remesh", "Meshy Rigging", 600000, 380000, "quad ≤ 190000 / triangle ≤ 380000")
	if reason == nil {
		t.Fatal("the default Catalog has no plan refusal text")
	}
	reason.Cause = processing.ErrInvalid

	recorder := httptest.NewRecorder()
	server.writeProcessingError(recorder, reason)
	var body struct {
		Code       string `json:"code"`
		Detail     string `json:"detail"`
		UserFacing bool   `json:"user_facing"`
	}
	if recorder.Code != http.StatusBadRequest || json.Unmarshal(recorder.Body.Bytes(), &body) != nil || body.Code != "invalid_input" ||
		!body.UserFacing || !strings.Contains(body.Detail, "600000") || !strings.Contains(body.Detail, "quad ≤ 190000 / triangle ≤ 380000") {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	generic := httptest.NewRecorder()
	server.writeProcessingError(generic, errors.Join(processing.ErrInvalid, &generation.Error{Code: generation.ErrInvalidInput, Detail: "internal parameter name"}))
	if generic.Code != http.StatusBadRequest || strings.Contains(generic.Body.String(), "internal parameter name") || strings.Contains(generic.Body.String(), "600000") {
		t.Fatalf("generic invalid plan: status=%d body=%s", generic.Code, generic.Body.String())
	}
}

// #1356: a plan retry held by a free refetch is refused with that reason; an
// older Catalog without the text keeps the generic one.
func TestProcessingPlanRetryHeldByARefetchSaysSo1356(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for held, want := range map[error][2]string{
		processing.ErrRetryRefetching: {"processing_retry_refetching", "ui.workspace.processing.plan_retry_refetching"},
		processing.ErrRetryDelivered:  {"processing_retry_delivered", "ui.workspace.processing.plan_retry_delivered"},
	} {
		server := &Server{application: product.Application()}
		for _, key := range []string{want[1], "error.processing_conflict"} {
			recorder := httptest.NewRecorder()
			server.writeProcessingError(recorder, held)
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
