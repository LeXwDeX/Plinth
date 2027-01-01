package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"net/http"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/chat/references"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/pendingapproval"
)

// An operation identity is derived by the server from the immutable snapshot.
// A caller cannot reuse a decision for a different prepared input or plan step.
func standaloneOperationID(id generation.PreparedInputID) string {
	return "task:" + string(id)
}

// StandaloneOperationID is the same identity for packages that submit a
// prepared input on the caller's behalf, such as a retry.
func StandaloneOperationID(id generation.PreparedInputID) string { return standaloneOperationID(id) }

func (s *Server) taskSessionOwned(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID, sessionID string) bool {
	if strings.TrimSpace(sessionID) == "" {
		s.writeMessageProblem(writer, http.StatusBadRequest, "session_required", "error.session_required")
		return false
	}
	owned, err := s.chat.OwnsSession(request.Context(), string(owner), sessionID)
	if err != nil {
		s.writeChatInternalError(writer, err)
		return false
	}
	if !owned {
		s.writeMessageProblem(writer, http.StatusNotFound, "not_found", "error.task_not_found")
		return false
	}
	return true
}

// taskHumanPrincipal verifies a real, current session cookie. The ordinary
// IdentityResolver may also accept Bearer or development credentials; neither
// may be promoted to human approval by presenting an owner ID in JSON.
func (s *Server) taskHumanPrincipal(request *http.Request, owner generation.OwnerID) (executiongrant.Principal, bool) {
	if s.authentication == nil || strings.TrimSpace(request.Header.Get("Authorization")) != "" {
		return executiongrant.Principal{}, false
	}
	if _, err := request.Cookie(s.application.Authentication.Cookie.Name); err != nil {
		return executiongrant.Principal{}, false
	}
	user, exists, err := s.authentication.CurrentUser(request.Context(), request)
	if err != nil || !exists || user.ID == "" || user.ID != string(owner) {
		return executiongrant.Principal{}, false
	}
	return executiongrant.Principal{OwnerID: user.ID, ActorID: user.ID, Source: executiongrant.HumanBrowser}, true
}

// writeDirectProjectReferenceProblem refuses a direct prepare whose project
// style pictures cannot be copied into the owner's input assets (#240). It
// never submits a request with the pictures silently dropped.
func (s *Server) writeDirectProjectReferenceProblem(writer http.ResponseWriter, request *http.Request) {
	detail := ""
	if s.application.Project != nil {
		detail = s.application.Project.Messages.ReferenceInvalid
	}
	if detail == "" {
		detail = s.application.Chat.Presentation.Messages.InvalidParameters
	}
	if s.texts != nil {
		detail = s.texts.TextIn(request.Context(), detail)
	}
	writeProblem(writer, http.StatusBadRequest, "invalid_input", detail)
}

// directOffering is the Offering a direct prepare would run: the one it names,
// or the default of its capability, the same default the preparation selects.
func (s *Server) directOffering(capability generation.Capability, id generation.OfferingID) (generation.Offering, bool) {
	if id == "" {
		resolved, err := s.generation.DefaultOfferingID(capability)
		if err != nil {
			return generation.Offering{}, false
		}
		id = resolved
	}
	return s.generation.Offering(id)
}

// directPrepare is what a direct prepare freezes: the task API's prepare route
// and the external MCP service's tools (#332) both start from it, so a session's
// style lock and production purpose shape the input the same way whoever asks.
type directPrepare struct {
	SessionID           string
	Capability          generation.Capability
	OfferingID          generation.OfferingID
	Input               json.RawMessage
	SceneID             string
	ManifestID          string
	ManifestHash        string
	SourceSceneObjectID string
	SourceSceneRevision int64
	// StyleLockSkipped is the request's one-turn exemption (#187).
	StyleLockSkipped bool
	// ParameterReasons explains each advised parameter the request changed, as
	// the Agent tool's parameter_reasons does (#295).
	ParameterReasons map[string]string
	// EditedPicture is the size of the first picture of a masked edit whose
	// output size is to follow it (the external MCP, #1328); zero otherwise.
	EditedPicture image.Point
	// Verbatim freezes the input as it was written (the external MCP's
	// call_service, #1496): no style lock, no purpose values, and a picture list
	// longer than the service takes is refused instead of cut.
	Verbatim bool
}

// directFailureKind says what stopped a direct prepare, so each caller words it
// in its own protocol.
type directFailureKind int

const (
	// directSessionMissing: the purpose lookup found no such session.
	directSessionMissing directFailureKind = iota + 1
	// directProjectReferences: the project's style pictures cannot be copied
	// into the owner's input assets (#240); the request is refused rather than
	// submitted with the pictures silently dropped.
	directProjectReferences
	// directStyleReference: a style lock picture is no longer available.
	directStyleReference
	// directRefused: the generation kernel or the style lock merge refused the
	// input; err is the domain error.
	directRefused
	// directInternal: a read failed.
	directInternal
)

type directFailure struct {
	kind directFailureKind
	err  error
}

// prepareDirectInput freezes a direct request's input for the owner: the
// session's style lock is merged into it (a project's pictures copied into the
// owner's input assets), the session brief's purpose fills the parameters the
// request left unset (neither for a Verbatim request), and the kernel
// normalizes and freezes the result. It
// writes nothing to any response; a refusal comes back for the caller to word.
func (s *Server) prepareDirectInput(ctx context.Context, owner generation.OwnerID, body directPrepare) (generation.PreparedInput, *directFailure) {
	input := body.Input
	if !body.StyleLockSkipped && !body.Verbatim {
		style := s.application.Chat.StyleLock
		if s.chat != nil && chat.StyleLockAppliesToDirect(style, body.Capability) {
			offeringID := body.OfferingID
			if offeringID == "" {
				// The same default the preparation below would select.
				if resolved, resolveErr := s.generation.DefaultOfferingID(body.Capability); resolveErr == nil {
					offeringID = resolved
				}
			}
			if offering, found := s.generation.Offering(offeringID); found &&
				chat.StyleLockAppliesToDirect(style, offering.Capability) {
				lock, lockErr := s.chat.EffectiveStyleLock(ctx, string(owner), body.SessionID)
				if lockErr != nil {
					// The session was just proved owned, so this is a read failure.
					return generation.PreparedInput{}, &directFailure{kind: directInternal, err: lockErr}
				}
				// A project-source lock carries the project guide's canonical
				// URLs. Direct prepare accepts input assets, so they are copied
				// here exactly like the chat generation path copies a Task
				// picture; a failure refuses the request with the Schema copy
				// instead of silently dropping pictures (#240).
				if lock.ProjectID != "" && len(lock.ProjectReferences) > 0 {
					if s.directStyleReferences == nil {
						return generation.PreparedInput{}, &directFailure{kind: directProjectReferences}
					}
					assets, resolveErr := s.directStyleReferences.Resolve(ctx,
						references.ReferenceScope{
							Owner: owner, SessionID: body.SessionID, ProjectID: lock.ProjectID,
						}, lock.ProjectReferences)
					if resolveErr != nil {
						return generation.PreparedInput{}, &directFailure{kind: directProjectReferences, err: resolveErr}
					}
					lock.References = make([]string, 0, len(assets))
					for _, assetID := range assets {
						lock.References = append(lock.References, string(assetID))
					}
					lock.ProjectReferences = nil
				}
				merged, mergeErr := chat.ApplyStyleLockToDirectInput(lock, body.StyleLockSkipped,
					body.Capability, offering, style, input)
				if mergeErr != nil {
					if errors.Is(mergeErr, chat.ErrStyleLockReferenceUnavailable) {
						return generation.PreparedInput{}, &directFailure{kind: directStyleReference, err: mergeErr}
					}
					return generation.PreparedInput{}, &directFailure{kind: directRefused, err: mergeErr}
				}
				input = merged
			}
		}
	}
	// The session brief's purpose, platform and engine values fill the
	// parameters the request left unset, with the purpose's reason and source on
	// the advised ones: the Agent freezes the same values for the same session
	// (#295). The resolution is the business layer's, not the handler's.
	reasons, sources := body.ParameterReasons, map[string]string(nil)
	if offering, found := s.directOffering(body.Capability, body.OfferingID); found && s.chat != nil &&
		!body.Verbatim && offering.Capability == body.Capability {
		applied, applyErr := s.chat.ApplyPurposeToDirectInput(ctx, string(owner), body.SessionID,
			offering, input, reasons)
		switch {
		case errors.Is(applyErr, chat.ErrSessionNotFound):
			return generation.PreparedInput{}, &directFailure{kind: directSessionMissing, err: applyErr}
		case applyErr != nil:
			// The session was just proved owned, so this is a read failure.
			return generation.PreparedInput{}, &directFailure{kind: directInternal, err: applyErr}
		}
		input, reasons, sources = applied.Input, applied.Reasons, applied.Sources
		// After the purpose: a size it gives is a choice and is kept, as in the
		// chat (#1328).
		if body.EditedPicture != (image.Point{}) {
			sized, sizeErr := maskedEditInput(offering, input, body.EditedPicture)
			if sizeErr != nil {
				return generation.PreparedInput{}, &directFailure{kind: directInternal, err: sizeErr}
			}
			input = sized
		}
	}
	prepared, err := s.generation.PrepareInput(ctx, generation.PrepareInputCommand{
		OwnerID: owner, SessionID: body.SessionID, Capability: body.Capability,
		OfferingID: body.OfferingID, Input: input, SceneID: body.SceneID,
		ManifestID: body.ManifestID, ManifestHash: body.ManifestHash,
		SourceSceneObjectID: body.SourceSceneObjectID, SourceSceneRevision: body.SourceSceneRevision,
		ParameterReasons: reasons, ParameterSources: sources,
		// A direct request keeps the first reference pictures a single-picture
		// model takes, as the Agent does, and is told so (#329 follow-up).
		KeepFirstReferences: !body.Verbatim,
	})
	if err != nil {
		return generation.PreparedInput{}, &directFailure{kind: directRefused, err: err}
	}
	return prepared, nil
}

// maskedEditInput gives a masked edit the output size covering the picture it
// edits when neither the caller nor the session's purpose set one.
func maskedEditInput(offering generation.Offering, input json.RawMessage, edited image.Point) (json.RawMessage, error) {
	var values map[string]any
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber() // A number is written back exactly as it was sent.
	if err := decoder.Decode(&values); err != nil {
		return nil, err
	}
	generationtool.ApplyMaskedOutputSize(offering, values, edited.X, edited.Y)
	return json.Marshal(values)
}

// writeDirectFailure answers a refused direct prepare on the task API.
func (s *Server) writeDirectFailure(writer http.ResponseWriter, request *http.Request, failure *directFailure) {
	switch failure.kind {
	case directSessionMissing:
		s.writeMessageProblem(writer, http.StatusNotFound, "not_found", "error.task_not_found")
	case directProjectReferences:
		if failure.err != nil {
			noteCause(writer, failure.err)
		}
		s.writeDirectProjectReferenceProblem(writer, request)
	case directStyleReference:
		detail := s.application.Chat.Presentation.Messages.StyleLockReferenceUnavailable
		if s.texts != nil {
			detail = s.texts.TextIn(request.Context(), detail)
		}
		writeProblem(writer, http.StatusBadRequest, "invalid_input", detail)
	case directRefused:
		s.writeDomainError(writer, failure.err)
	default:
		noteCause(writer, failure.err)
		s.writeMessageProblem(writer, http.StatusInternalServerError, "internal", "error.internal")
	}
}

func (s *Server) prepareTask(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	var body struct {
		Capability          generation.Capability `json:"capability"`
		OfferingID          generation.OfferingID `json:"offering_id"`
		SessionID           string                `json:"session_id"`
		Input               json.RawMessage       `json:"input"`
		SceneID             string                `json:"scene_id,omitempty"`
		ManifestID          string                `json:"manifest_id,omitempty"`
		ManifestHash        string                `json:"manifest_hash,omitempty"`
		SourceSceneObjectID string                `json:"source_scene_object_id,omitempty"`
		SourceSceneRevision int64                 `json:"source_scene_revision,omitempty"`
		// StyleLockSkipped is this request's one-turn exemption (#187). The
		// direct prepare body uses DisallowUnknownFields, so the field ships
		// with the frontend that reads it.
		StyleLockSkipped bool `json:"style_lock_skipped,omitempty"`
		// ParameterReasons explains each advised parameter the request changed,
		// as the Agent tool's parameter_reasons does (#295): an advised change
		// without a reason is refused, a reason for any other parameter too.
		ParameterReasons map[string]string `json:"parameter_reasons,omitempty"`
	}
	if err := s.decodeJSON(writer, request, &body); err != nil {
		return
	}
	if !s.taskSessionOwned(writer, request, owner, body.SessionID) {
		return
	}
	prepared, failure := s.prepareDirectInput(request.Context(), owner, directPrepare{
		SessionID: body.SessionID, Capability: body.Capability, OfferingID: body.OfferingID, Input: body.Input,
		SceneID: body.SceneID, ManifestID: body.ManifestID, ManifestHash: body.ManifestHash,
		SourceSceneObjectID: body.SourceSceneObjectID, SourceSceneRevision: body.SourceSceneRevision,
		StyleLockSkipped: body.StyleLockSkipped, ParameterReasons: body.ParameterReasons,
	})
	if failure != nil {
		s.writeDirectFailure(writer, request, failure)
		return
	}
	// Return only the decision-relevant public identity. Private dependency
	// and Provider checkpoint material stays inside the prepared store.
	view := map[string]any{
		"prepared_input_id": prepared.ID,
		"input_hash":        prepared.InputHash,
		"session_id":        prepared.SessionID,
		"capability":        prepared.Capability,
		"offering_id":       prepared.OfferingID,
		"offering_revision": prepared.OfferingRevision,
	}
	if prepared.ReferenceLimit != nil {
		// The template and the model name in the reader's language, as on the approval card.
		limit := *prepared.ReferenceLimit
		limit.Model = s.texts.TextIn(request.Context(), limit.Model)
		view["reference_note"] = limit.Note(s.texts.TextIn(request.Context(), limit.Template))
	}
	if len(prepared.ParameterAdjustments) > 0 {
		// The frozen advised changes with their reasons and sources, projected as
		// the Agent's approval card does (#295).
		view["parameter_adjustments"] = s.parameterAdjustmentsIn(requestLocale(request), prepared.ParameterAdjustments)
	}
	writeJSON(writer, http.StatusCreated, frozenQuoteWire(view, prepared.NativeQuote))
}

func (s *Server) requestTaskGrant(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	principal, ok := s.taskHumanPrincipal(request, owner)
	if !ok {
		s.writeMessageProblem(writer, http.StatusForbidden, "forbidden", "error.forbidden")
		return
	}
	if s.executionGrants == nil {
		s.writeMessageProblem(writer, http.StatusServiceUnavailable, "unavailable", "error.unavailable")
		return
	}
	var body struct {
		PreparedInputID generation.PreparedInputID `json:"prepared_input_id"`
		PlanID          string                     `json:"plan_id,omitempty"`
		PlanStepID      string                     `json:"plan_step_id,omitempty"`
	}
	if err := s.decodeJSON(writer, request, &body); err != nil {
		return
	}
	// A plan step takes its key from its plan, and a header sent with it must
	// agree (below). Any other grant is bound to the client's Idempotency-Key,
	// which the submission repeats: without a usable one the request is refused
	// by name rather than as generic invalid input (#302).
	forPlanStep := body.PlanID != "" || body.PlanStepID != ""
	var key string
	if forPlanStep {
		key = strings.TrimSpace(request.Header.Get(idempotencyKeyHeader))
	} else {
		var usable bool
		if key, usable = requireIdempotencyKey(writer, request, taskIdempotencyKeyRule, s.message(idempotencyKeyRequiredMessage)); !usable {
			return
		}
	}
	prepared, err := s.generation.GetPreparedInput(request.Context(), owner, body.PreparedInputID)
	if err != nil {
		s.writeDomainError(writer, err)
		return
	}
	if !s.taskSessionOwned(writer, request, owner, prepared.SessionID) {
		return
	}
	operationID := standaloneOperationID(prepared.ID)
	planStepID := ""
	binding := harness.Binding{}
	// A plan step keeps the eligibility its plan gave it: the person approving
	// an Agent-created plan's paused step re-prepares that step's own grant,
	// it does not start a browser step (#120). A standalone step is never
	// eligible.
	budgetEligible := false
	if forPlanStep {
		if body.PlanID == "" || body.PlanStepID == "" || s.processing == nil {
			s.writeMessageProblem(writer, http.StatusBadRequest, "invalid_input", "error.invalid_input")
			return
		}
		planIdentity, err := s.processing.ExecutionGrantIdentity(request.Context(), owner,
			body.PlanID, string(prepared.ID), body.PlanStepID)
		if err != nil {
			s.writeProcessingError(writer, err)
			return
		}
		if planIdentity.SessionID != prepared.SessionID ||
			(key != "" && key != planIdentity.IdempotencyKey) {
			s.writeMessageProblem(writer, http.StatusConflict, "conflict", "error.conflict")
			return
		}
		key = planIdentity.IdempotencyKey
		operationID = planIdentity.OperationID
		planStepID = planIdentity.PlanStepID
		binding = planIdentity.Harness
		budgetEligible = planIdentity.BudgetEligible
	}
	grant, err := s.executionGrants.Prepare(request.Context(), executiongrant.PrepareCommand{
		Harness:   binding,
		Principal: principal, SessionID: prepared.SessionID,
		OfferingID: string(prepared.OfferingID), OfferingRevision: prepared.OfferingRevision,
		PreparedInputID: string(prepared.ID), PreparedInputHash: prepared.InputHash,
		IdempotencyKey: key,
		OperationID:    operationID,
		PlanStepID:     planStepID,
		BudgetEligible: budgetEligible,
	})
	if err != nil {
		s.writeTaskGrantError(writer, err)
		return
	}
	// The session approval mode may approve this step without a person. The
	// response status tells the client whether a decision is still needed.
	grant, err = s.executionGrants.ApplyPolicy(request.Context(), grant)
	if err != nil {
		s.writeTaskGrantError(writer, err)
		return
	}
	// A step an approved production plan covered needs no click either (#135):
	// the processing panel re-prepares an Agent plan's step with its budget
	// eligibility (#120).
	writeJSON(writer, http.StatusCreated, frozenQuoteWire(map[string]any{
		"request_id":         grant.RequestID,
		"status":             grant.Status,
		"request_version":    grant.RequestVersion,
		"prepared_input_id":  grant.PreparedInputID,
		"approved_by_policy": grant.ApprovedByPolicy() || grant.ApprovedByBudget(),
	}, prepared.NativeQuote))
}

func (s *Server) decideTaskGrant(writer http.ResponseWriter, request *http.Request, owner generation.OwnerID) {
	principal, ok := s.taskHumanPrincipal(request, owner)
	if !ok {
		s.writeMessageProblem(writer, http.StatusForbidden, "forbidden", "error.forbidden")
		return
	}
	if s.executionGrants == nil {
		s.writeMessageProblem(writer, http.StatusServiceUnavailable, "unavailable", "error.unavailable")
		return
	}
	decision, ok := s.decodeApprovalDecision(writer, request)
	if !ok {
		return
	}
	requestID := request.PathValue("requestID")
	if s.pendingApprovals != nil {
		// An Agent approval whose turn already ended is decided, submitted once
		// and reported into its session by the pending-approval service. Any
		// other grant is not "handled" and is decided the ordinary way below.
		outcome, handled, err := s.pendingApprovals.Decide(request.Context(), principal, requestID, decision)
		if err != nil {
			s.writeTaskGrantError(writer, err)
			return
		}
		if handled {
			writeJSON(writer, http.StatusOK, pendingOutcomeWire(outcome))
			return
		}
	}
	grant, err := s.executionGrants.Decide(request.Context(), principal, requestID, decision)
	if err != nil {
		s.writeTaskGrantError(writer, err)
		return
	}
	// A card the Agent raised (its own step or a Skill run's step, such as a
	// three-view) has a turn suspended on it. Wake that turn the way
	// PUT /api/v1/agent/consent does, or it only resumes when the consent wait
	// times out (#909). Approval and denial both wake it: the turn reports
	// either. A grant of the processing panel has no turn waiting for it. Only
	// the grant's own trigger turn, while it is still active, is woken: a card
	// left by a turn that already ended must not wake (or leave a wake token
	// for) a later turn of the session that waits on another card.
	if grant.Source == executiongrant.AgentPending && grant.SessionID != "" && grant.TriggerTurnID != "" &&
		s.chatScheduler != nil {
		// The decision is already committed: a client that leaves now (a page
		// refresh) must not cancel the lookup and so the wake.
		lookup := request.WithContext(context.WithoutCancel(request.Context()))
		active, err := s.agentGrantTurnActive(lookup, owner, grant.SessionID, grant.TriggerTurnID)
		// A trigger turn that no longer exists has nothing waiting on the card;
		// only a real read failure is worth a warning.
		if err != nil && !errors.Is(err, chat.ErrMessageNotFound) && s.logger != nil {
			// The decision is written; the turn, if any, resumes at its consent
			// wait timeout instead of now.
			attributes := []any{"grant_request_id", grant.RequestID, "session_id", grant.SessionID,
				"trigger_turn_id", grant.TriggerTurnID, "error", err}
			if trace := requestTraceFrom(request.Context()); trace != nil {
				attributes = append(attributes, "request_id", trace.id)
			}
			s.logger.WarnContext(request.Context(), "任务接口决定 Agent 授权后读取触发回合失败，未唤醒", attributes...)
		}
		if err == nil && active {
			s.chatScheduler.ResumeConsentWait(string(owner), grant.SessionID)
		}
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"request_id":      grant.RequestID,
		"status":          grant.Status,
		"request_version": grant.RequestVersion,
	})
}

func (s *Server) writeTaskGrantError(writer http.ResponseWriter, err error) {
	noteCause(writer, err)
	switch {
	case errors.Is(err, executiongrant.ErrInvalid):
		s.writeMessageProblem(writer, http.StatusBadRequest, "invalid_input", "error.invalid_input")
	case errors.Is(err, executiongrant.ErrExpired):
		s.writeMessageProblem(writer, http.StatusConflict, "pending_approval_expired", "error.pending_approval_expired")
	case errors.Is(err, pendingapproval.ErrUnavailable):
		s.writeMessageProblem(writer, http.StatusConflict, "pending_approval_unavailable", "error.pending_approval_unavailable")
	case errors.Is(err, executiongrant.ErrConflict), errors.Is(err, executiongrant.ErrState),
		errors.Is(err, executiongrant.ErrBudgetState), errors.Is(err, executiongrant.ErrBudgetGone),
		errors.Is(err, executiongrant.ErrBudgetOver):
		s.writeMessageProblem(writer, http.StatusConflict, "conflict", "error.conflict")
	case errors.Is(err, executiongrant.ErrNoBudget), errors.Is(err, pendingapproval.ErrSessionNotFound), errors.Is(err, sql.ErrNoRows):
		s.writeMessageProblem(writer, http.StatusNotFound, "not_found", "error.task_not_found")
	default:
		// Every rejection carries a Schema message (`detail`) the approval card
		// shows; a bare 500 body would leave the card with a generic text.
		s.writeDomainError(writer, err)
	}
}
