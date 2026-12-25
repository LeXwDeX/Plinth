package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

func (s *Server) createProcessingPlan(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	var command processing.CreateCommand
	if err := s.decodeJSON(writer, request, &command); err != nil {
		return
	}
	// The plan ID derives from the key: a request without a usable one is
	// refused by name rather than as an invalid plan (#302).
	idempotencyKey, usable := requireIdempotencyKey(writer, request, planIdempotencyKeyRule, s.message(idempotencyKeyRequiredMessage))
	if !usable {
		return
	}
	command.OwnerID = owner
	command.IdempotencyKey = idempotencyKey
	if !s.fillPlanPurpose(writer, request, owner, &command) {
		return
	}
	plan, err := s.processing.Create(request.Context(), command)
	if err != nil {
		s.writeProcessingError(writer, err)
		return
	}
	writeJSON(writer, http.StatusCreated, plan)
}

// fillPlanPurpose checks that the session is the owner's and fills its purpose
// into the steps, for a plan and for its quote alike; false once it has answered.
func (s *Server) fillPlanPurpose(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID, command *processing.CreateCommand) bool {
	owned, err := s.chat.OwnsSession(request.Context(), string(owner), command.SessionID)
	if err != nil {
		s.writeChatInternalError(writer, err)
		return false
	}
	if !owned {
		s.writeMessageProblem(writer, http.StatusNotFound, "not_found", "error.task_not_found")
		return false
	}
	// The panel leaves a parameter that follows the session purpose out of a step
	// until the person picks a value (#292); the session brief fills it here, the
	// way the Agent and the direct task API resolve it. Nothing else of the step is
	// touched, and a session without a purpose changes nothing.
	for index := range command.Steps {
		step := &command.Steps[index]
		offering, found := s.generation.Offering(step.OfferingID)
		if !found {
			continue // The plan refuses an unknown Offering.
		}
		input, applyErr := s.chat.ApplyPurposeToPlanStep(request.Context(), string(owner), command.SessionID, offering, step.Input)
		switch {
		case errors.Is(applyErr, chat.ErrSessionNotFound):
			s.writeMessageProblem(writer, http.StatusNotFound, "not_found", "error.task_not_found")
			return false
		case applyErr != nil:
			s.writeChatInternalError(writer, applyErr)
			return false
		}
		step.Input = input
	}
	return true
}

// quoteProcessingPlan answers what each step of a plan would cost with the
// parameters given, before the person confirms it (#1449). It needs no source
// model or Idempotency-Key and creates nothing. For a file or a text the panel
// sends only that there is one.
func (s *Server) quoteProcessingPlan(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	var command processing.CreateCommand
	if err := s.decodeJSON(writer, request, &command); err != nil {
		return
	}
	if len(command.Steps) == 0 || len(command.Steps) > processing.MaxPlanSteps {
		s.writeProcessingError(writer, processing.ErrInvalid)
		return
	}
	if !s.fillPlanPurpose(writer, request, owner, &command) {
		return
	}
	writer.Header().Set("Cache-Control", s.application.Runtime.HTTP.PrivateCacheControl)
	writeJSON(writer, http.StatusOK, map[string]any{"quotes": s.processing.Quote(command.Steps)})
}

func (s *Server) listProcessingPlans(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	sessionID := strings.TrimSpace(request.URL.Query().Get("session_id"))
	owned, err := s.chat.OwnsSession(request.Context(), string(owner), sessionID)
	if err != nil {
		s.writeChatInternalError(writer, err)
		return
	}
	if !owned {
		s.writeMessageProblem(writer, http.StatusNotFound, "not_found", "error.task_not_found")
		return
	}
	plans, err := s.processing.List(request.Context(), owner, sessionID)
	if err != nil {
		s.writeChatInternalError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"plans": plans})
}

func (s *Server) getProcessingPlan(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	plan, err := s.processing.Get(request.Context(), owner, request.PathValue("planID"))
	if err != nil {
		s.writeProcessingError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, plan)
}

func (s *Server) retryProcessingPlan(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	var command processing.RetryCommand
	if err := s.decodeJSON(writer, request, &command); err != nil {
		return
	}
	command.OwnerID = owner
	command.PlanID = request.PathValue("planID")
	plan, err := s.processing.Retry(request.Context(), command)
	if err != nil {
		s.writeProcessingError(writer, err)
		return
	}
	writeJSON(writer, http.StatusAccepted, plan)
}

// resumeProcessingPlan requires the revisions displayed when the user clicked
// Resume; a delayed request cannot authorize another paid attempt.
func (s *Server) resumeProcessingPlan(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	var command processing.ResumeCommand
	if err := s.decodeJSON(writer, request, &command); err != nil {
		return
	}
	command.OwnerID = owner
	command.PlanID = request.PathValue("planID")
	plan, err := s.processing.Resume(request.Context(), command)
	if err != nil {
		s.writeProcessingError(writer, err)
		return
	}
	writeJSON(writer, http.StatusAccepted, plan)
}

func (s *Server) reconcileProcessingPlan(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	var command processing.ReconcileCommand
	if err := s.decodeJSON(writer, request, &command); err != nil {
		return
	}
	command.OwnerID = owner
	command.PlanID = request.PathValue("planID")
	plan, err := s.processing.Reconcile(request.Context(), command)
	if err != nil {
		s.writeProcessingError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, plan)
}

func (s *Server) writeProcessingError(writer http.ResponseWriter, err error) {
	noteCause(writer, err)
	switch {
	case errors.Is(err, processing.ErrReconcileFrozenChanged):
		s.writeMessageProblem(writer, http.StatusConflict, "processing_reconcile_frozen_changed", "ui.workspace.processing.plan_reconcile_frozen_changed")
	case errors.Is(err, processing.ErrReconcileUndetermined):
		s.writeMessageProblem(writer, http.StatusConflict, "processing_reconcile_undetermined", "ui.workspace.processing.plan_reconcile_undetermined")
	case errors.Is(err, processing.ErrMissing):
		s.writeMessageProblem(writer, http.StatusNotFound, "not_found", "error.task_not_found")
	case errors.Is(err, processing.ErrInvalid):
		// A plan refused for a reason the Schema words (a Remesh budget over a
		// later step's source limit, #121) shows that reason; every other
		// invalid plan keeps the generic message.
		if reason := s.userFacingReason(writer, http.StatusBadRequest, err); reason != "" {
			writeReasonProblem(writer, http.StatusBadRequest, "invalid_input", reason)
			return
		}
		s.writeMessageProblem(writer, http.StatusBadRequest, "invalid_input", "error.processing_invalid")
	case errors.Is(err, processing.ErrRetryRefetching):
		s.writePlanRetryHeld(writer, "processing_retry_refetching", processing.ReasonRetryRefetching)
	case errors.Is(err, processing.ErrRetryDelivered):
		s.writePlanRetryHeld(writer, "processing_retry_delivered", processing.ReasonRetryDelivered)
	case errors.Is(err, processing.ErrConflict):
		s.writeMessageProblem(writer, http.StatusConflict, "conflict", "error.processing_conflict")
	default:
		s.writeChatInternalError(writer, err)
	}
}

// writePlanRetryHeld refuses a paid attempt whose result is, or was, fetched
// again for free (#1356). An older custom Catalog may lack the reason's text.
func (s *Server) writePlanRetryHeld(writer http.ResponseWriter, code, reason string) {
	key := "ui.workspace.processing." + reason
	if s.message(key) == "" {
		key = "error.processing_conflict"
	}
	s.writeMessageProblem(writer, http.StatusConflict, code, key)
}
