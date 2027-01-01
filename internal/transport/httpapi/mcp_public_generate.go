package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/administration"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/mcppublic"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// The tools of the external MCP service that start a Task (#332):
// generate_image, remove_background, create_model and process_model, and
// call_service (#1496), whose own rules are in mcp_public_call.go.
//
// Each call works on one asset (a chat session the service keeps for a name)
// and takes the same road every other entry takes to a paid step, so nothing
// about admission is decided here:
//
//  1. the input is frozen by the same preparation the browser's prepare route
//     and the Agent use (style lock, production purpose, the kernel's
//     normalization and validation of every parameter);
//  2. a grant of source access_key is issued for the frozen input and decided in
//     place by the access-key policy: 2D is approved, a 3D step follows the
//     owner's MCP step mode, and a step only a person could approve (the repeat
//     of a charged attempt whose result was not stored, #294) is denied with its
//     own reason;
//  3. the Task is created by the generation kernel (SubmitPrepared), which
//     checks the grant against the frozen input and binds it to the Task.
//
// The call returns at once with the Task's ID; polling is get_task's.
//
// An idempotency key names one request. The Task's key and its grant's key are
// the Schema's prefix plus the caller's key; the grant's operation ID is a hash
// of the key and the call's content, so a retry of the same call finds its
// grant by key and continues it (a Task that exists is returned as it is, never
// started, counted or charged twice), while the same key with other content is
// a conflict.

// mcpGrantKeys is the read of a grant by its idempotency key.
type mcpGrantKeys interface {
	GrantByKey(ctx context.Context, owner, key string) (executiongrant.Grant, bool, error)
}

// mcpStartRequest is a start call as the tool understands it.
type mcpStartRequest struct {
	capability generation.Capability
	prompt     *string
	images     []string
	// mask is a picture ID of an edit mask (#332): image-to-image only, a PNG
	// the size of the first picture, its transparent pixels the region to redraw.
	mask       string
	service    string
	parameters map[string]any
	reasons    map[string]any
	// key is the caller's idempotency_key, asset and project name where the
	// call works.
	key     string
	asset   string
	project string
	// sourceTask and sourceAsset name the model a processing step takes.
	sourceTask  string
	sourceAsset string
	// direct marks a call_service call: parameters is the service's whole input,
	// run as the caller wrote it (mcp_public_call.go).
	direct bool
}

// mcpProblemOutcome is a business failure of a call, with what the status block
// should be about.
func mcpProblemOutcome(code, message string, subject mcppublic.Subject) mcpOutcome {
	return mcpOutcome{problem: &mcpProblem{Code: code, Message: message}, subject: subject}
}

// mcpFill words a Schema message in the request's language with its holders.
func (s *Server) mcpFill(locale, template string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(s.mcpText(locale, template))
}

func (s *Server) mcpMessageProblem(call *mcpCall, code, template string, subject mcppublic.Subject, pairs ...string) *mcpOutcome {
	outcome := mcpProblemOutcome(code, s.mcpFill(call.locale, template, pairs...), subject)
	return &outcome
}

func (s *Server) mcpStartArguments(call *mcpCall) (mcpStartRequest, *mcpOutcome) {
	request := mcpStartRequest{
		key: mcpStringArgument(call, "idempotency_key"), asset: mcpStringArgument(call, "asset"),
		project: mcpStringArgument(call, "project"), service: mcpStringArgument(call, "service"),
		mask:       mcpStringArgument(call, "mask"),
		sourceTask: mcpStringArgument(call, "source_task_id"), sourceAsset: mcpStringArgument(call, "source_asset_id"),
	}
	if _, present := call.arguments["prompt"]; present {
		prompt := mcpStringArgument(call, "prompt")
		request.prompt = &prompt
	}
	if list, ok := call.arguments["images"].([]any); ok {
		for _, item := range list {
			request.images = append(request.images, fmt.Sprint(item))
		}
	}
	if image := mcpStringArgument(call, "image"); image != "" {
		request.images = []string{image}
	}
	request.parameters, _ = call.arguments["parameters"].(map[string]any)
	request.reasons, _ = call.arguments["parameter_reasons"].(map[string]any)
	invalid := func(detail string) (mcpStartRequest, *mcpOutcome) {
		outcome := s.mcpInvalidArguments(call.locale, detail)
		return mcpStartRequest{}, &outcome
	}
	details := s.application.MCPPublic.Messages.InvalidDetails
	switch call.tool.declared.Name {
	case catalog.MCPToolCallService:
		// The service named decides the capability, when the input is frozen.
		request.direct = true
		request.parameters, _ = call.arguments["input"].(map[string]any)
		return request, nil
	case catalog.MCPToolGenerateImage:
		request.capability = generation.TextToImage
		if len(request.images) > 0 {
			request.capability = generation.ImageToImage
		}
	case catalog.MCPToolRemoveBackground:
		request.capability = schemacontract.BackgroundRemove
	case catalog.MCPToolCreateModel:
		switch {
		case len(request.images) > 0:
			request.capability = generation.ImageTo3D
		case request.prompt != nil:
			request.capability = generation.TextTo3D
		default:
			return invalid(s.mcpInvalidDetail(call.locale, "$", details.PromptOrImages))
		}
	case catalog.MCPToolProcessModel:
		request.capability = generation.Capability(mcpStringArgument(call, "operation"))
	default:
		return mcpStartRequest{}, nil
	}
	if !slices.Contains(call.tool.declared.Capabilities, request.capability) {
		return invalid(s.mcpInvalidDetail(call.locale, "$", details.ToolNotOffering, "{capability}", string(request.capability)))
	}
	if name := mcpReasonProblem(request.reasons); name != "" {
		return invalid(s.mcpInvalidDetail(call.locale, "$.parameter_reasons."+name, details.ReasonText))
	}
	return request, nil
}

// mcpReasonProblem names a parameter_reasons entry that is not a non-empty
// text of at most 4096 bytes; "" when every entry is one.
func mcpReasonProblem(reasons map[string]any) string {
	for key, value := range reasons {
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" || len(text) > 4096 {
			return key
		}
	}
	return ""
}

// mcpOperationID is the operation identity of a call: the key and what the call
// asks for, the asset by its normalized name. The same key with the same content
// is one operation; any change of content is another, which the grant found by
// the key then reports as a conflict.
func mcpOperationID(tool string, arguments map[string]any, assetKey, key string) string {
	content := make(map[string]any, len(arguments))
	for name, value := range arguments {
		if name != "idempotency_key" {
			content[name] = value
		}
	}
	if _, named := content["asset"]; named {
		content["asset"] = assetKey
	}
	encoded, _ := json.Marshal(map[string]any{"tool": tool, "key": key, "arguments": content})
	sum := sha256.Sum256(encoded)
	return "mcp:" + hex.EncodeToString(sum[:16])
}

// mcpStartTask is the common road of the tools that start a Task.
func (s *Server) mcpStartTask(call *mcpCall) (mcpOutcome, error) {
	service := s.application.MCPPublic
	request, stopped := s.mcpStartArguments(call)
	if stopped != nil {
		return *stopped, nil
	}
	assetKey := ""
	if request.asset != "" {
		key, _, err := mcppublic.NormalizeAssetName(request.asset, service.Assets.NameMaxLength)
		if err != nil {
			return *s.mcpMessageProblem(call, "asset_name_invalid", service.Messages.AssetNameInvalid, mcppublic.Subject{},
				"{max}", strconv.Itoa(service.Assets.NameMaxLength)), nil
		}
		assetKey = key
	}
	key := service.Generation.IdempotencyKeyPrefix + request.key
	operation := mcpOperationID(call.tool.declared.Name, call.arguments, assetKey, key)

	// A retry of a call that already has its grant continues that grant.
	earlier, resumed, stopped, err := s.mcpEarlierGrant(call, key, operation)
	if err != nil || stopped != nil {
		if stopped != nil {
			return *stopped, nil
		}
		return mcpOutcome{}, err
	}
	var (
		asset    mcppublic.NamedAsset
		prepared generation.PreparedInput
		offering generation.Offering
		defaults = request.service == ""
	)
	if resumed {
		if earlier.Status == executiongrant.Bound && earlier.TaskID != "" {
			return s.mcpReplayedTask(call, request, earlier)
		}
		var found bool
		if asset, found, err = s.mcpAssets.Describe(call.ctx, string(call.owner), earlier.SessionID); err != nil || !found {
			if err != nil {
				return mcpOutcome{}, err
			}
			return *s.mcpMessageProblem(call, "idempotency_conflict", service.Messages.IdempotencyConflict, mcppublic.Subject{}), nil
		}
		subject := mcppublic.Subject{AssetID: asset.SessionID, AssetTitle: asset.Title}
		if prepared, err = s.generation.GetPreparedInput(call.ctx, call.owner, generation.PreparedInputID(earlier.PreparedInputID)); err != nil {
			if generation.IsCode(err, generation.ErrNotFound) || generation.IsCode(err, generation.ErrConflict) {
				return *s.mcpMessageProblem(call, "idempotency_conflict", service.Messages.IdempotencyConflict, subject), nil
			}
			return mcpOutcome{}, err
		}
		var known bool
		if offering, known = s.generation.Offering(prepared.OfferingID); !known {
			return *s.mcpMessageProblem(call, "idempotency_conflict", service.Messages.IdempotencyConflict, subject), nil
		}
	} else {
		var outcome *mcpOutcome
		if asset, prepared, offering, outcome, err = s.mcpFreeze(call, request, defaults); err != nil || outcome != nil {
			if outcome != nil {
				return *outcome, nil
			}
			return mcpOutcome{}, err
		}
	}
	subject := mcppublic.Subject{AssetID: asset.SessionID, AssetTitle: asset.Title}
	counted := s.executionGrants.Policy.Steps != nil && s.executionGrants.Policy.Steps.Counts(string(prepared.Capability))

	grant, prepared, outcome, err := s.mcpGrant(call, prepared, key, operation, resumed, subject)
	if err != nil || outcome != nil {
		if outcome != nil {
			return *outcome, nil
		}
		return mcpOutcome{}, err
	}
	// The grant is approved: create the Task. The submission is not abandoned
	// with the request, so a caller that hangs up cannot leave it half done.
	accepted, err := s.generation.SubmitPrepared(context.WithoutCancel(call.ctx), generation.SubmitPreparedCommand{
		OwnerID: call.owner, SessionID: prepared.SessionID, PreparedInputID: prepared.ID,
		IdempotencyKey: key, OperationID: operation, AuthorizationRef: grant.RequestID,
	})
	if err != nil {
		return s.mcpSubmitFailure(call, err, grant, subject)
	}
	task, err := s.generation.GetSummaryScoped(call.ctx, generation.OwnTasks(call.owner), accepted.TaskID)
	if err != nil {
		return mcpOutcome{}, err
	}
	s.mcpAuditTask(call, task, accepted.Replayed)
	// What a step of each service of the asset costs, now with this one among them.
	subject.Costs = s.mcpStepCosts(call.ctx, call.owner, asset.SessionID)
	note := ""
	if prepared.ReferenceLimit != nil {
		limit := *prepared.ReferenceLimit
		limit.Model = s.mcpText(call.locale, limit.Model)
		note = limit.Note(s.mcpText(call.locale, limit.Template))
	}
	started := s.mcpStartedOutcome(call, task, asset, offering, defaults, counted, accepted.Replayed, note, subject)
	s.mcpAddSizeNote(call, request, offering, prepared.NormalizedInput, started)
	s.mcpAddSourceNote(call, request, prepared.NormalizedInput, started)
	return started, nil
}

// mcpEarlierGrant finds the grant a retry of this call already has. A grant that
// carries the key but not this operation, or a Task made by another entry under
// the key, is a conflict.
func (s *Server) mcpEarlierGrant(call *mcpCall, key, operation string) (executiongrant.Grant, bool, *mcpOutcome, error) {
	service := s.application.MCPPublic
	conflict := s.mcpMessageProblem(call, "idempotency_conflict", service.Messages.IdempotencyConflict, mcppublic.Subject{})
	reader, ok := s.executionGrants.Grants.(mcpGrantKeys)
	if !ok {
		return executiongrant.Grant{}, false, nil, errors.New("mcp: the grant store cannot be read by key")
	}
	grant, found, err := reader.GrantByKey(call.ctx, string(call.owner), key)
	if err != nil {
		return executiongrant.Grant{}, false, nil, err
	}
	if found {
		if grant.Source != executiongrant.AccessKey || grant.OperationID != operation {
			return executiongrant.Grant{}, false, conflict, nil
		}
		return grant, true, nil, nil
	}
	if _, err := s.generation.LookupByIdempotency(call.ctx, call.owner, key); err == nil {
		return executiongrant.Grant{}, false, conflict, nil
	} else if !generation.IsCode(err, generation.ErrNotFound) {
		return executiongrant.Grant{}, false, nil, err
	}
	return executiongrant.Grant{}, false, nil, nil
}

// mcpReplayedTask answers a retry whose Task exists: the Task, as it was
// started, with nothing started, counted or charged again.
func (s *Server) mcpReplayedTask(call *mcpCall, request mcpStartRequest, grant executiongrant.Grant) (mcpOutcome, error) {
	asset, found, err := s.mcpAssets.Describe(call.ctx, string(call.owner), grant.SessionID)
	if err != nil {
		return mcpOutcome{}, err
	}
	if !found {
		return *s.mcpMessageProblem(call, "idempotency_conflict", s.application.MCPPublic.Messages.IdempotencyConflict, mcppublic.Subject{}), nil
	}
	task, err := s.generation.GetSummaryScoped(call.ctx, generation.OwnTasks(call.owner), generation.TaskID(grant.TaskID))
	if generation.IsCode(err, generation.ErrNotFound) {
		// The Task was deleted since: the key now names nothing a retry can return.
		return *s.mcpMessageProblem(call, "idempotency_conflict", s.application.MCPPublic.Messages.IdempotencyConflict,
			mcppublic.Subject{AssetID: asset.SessionID, AssetTitle: asset.Title}), nil
	}
	if err != nil {
		return mcpOutcome{}, err
	}
	offering, known := s.generation.Offering(task.Offering.ID)
	if !known {
		offering = task.Offering
	}
	subject := mcppublic.Subject{AssetID: asset.SessionID, AssetTitle: asset.Title, Costs: s.mcpStepCosts(call.ctx, call.owner, asset.SessionID)}
	counted := s.executionGrants.Policy.Steps != nil && s.executionGrants.Policy.Steps.Counts(string(task.Capability))
	s.mcpAuditTask(call, task, true)
	outcome := s.mcpStartedOutcome(call, task, asset, offering, mcpStringArgument(call, "service") == "", counted, true, "", subject)
	// The caller may have lost the first answer, so the retry says it too.
	var input json.RawMessage
	if request.mask != "" || request.sourceTask != "" && request.sourceAsset == "" {
		if prepared, err := s.generation.GetPreparedInput(call.ctx, call.owner, generation.PreparedInputID(grant.PreparedInputID)); err == nil {
			input = prepared.NormalizedInput
		}
	}
	s.mcpAddSizeNote(call, request, offering, input, outcome)
	s.mcpAddSourceNote(call, request, input, outcome)
	return outcome, nil
}

// mcpAddSizeNote gives an answer of generate_image its size_note: a masked edit
// frozen at a size that does not fit its first picture is not composed back onto
// it, so what lies outside the selection may change too (#1328). It only tells;
// the Task exists already, so a picture or input that cannot be read leaves the
// note null and fails nothing.
func (s *Server) mcpAddSizeNote(call *mcpCall, request mcpStartRequest, offering generation.Offering, input json.RawMessage, outcome mcpOutcome) {
	if call.tool.declared.Name != catalog.MCPToolGenerateImage {
		return
	}
	outcome.data["size_note"] = nil
	template := s.application.MCPPublic.Messages.MaskedSizeNote
	var values map[string]any
	if template == "" || request.mask == "" || len(request.images) == 0 || json.Unmarshal(input, &values) != nil {
		return
	}
	width, height, _, problem, err := s.mcpPictureSize(call, request.images[0])
	if err != nil || problem != nil {
		return
	}
	if size := generationtool.UncomposedMaskedSize(offering, values, width, height); size != "" {
		outcome.data["size_note"] = s.mcpFill(call.locale, template, "{size}", size,
			"{image_width}", strconv.Itoa(width), "{image_height}", strconv.Itoa(height))
	}
}

// mcpFreeze is the first call of a request: it names the service, builds and
// checks the input, finds or makes the asset and freezes the input there.
func (s *Server) mcpFreeze(call *mcpCall, request mcpStartRequest, defaults bool) (
	mcppublic.NamedAsset, generation.PreparedInput, generation.Offering, *mcpOutcome, error,
) {
	service := s.application.MCPPublic
	fail := func(outcome *mcpOutcome) (mcppublic.NamedAsset, generation.PreparedInput, generation.Offering, *mcpOutcome, error) {
		return mcppublic.NamedAsset{}, generation.PreparedInput{}, generation.Offering{}, outcome, nil
	}
	if request.direct {
		return s.mcpFreezeDirect(call, request)
	}
	processing := call.tool.declared.Name == catalog.MCPToolProcessModel
	// A processing step takes a model an asset made, so the asset has to exist;
	// every other step makes the asset the first time its name is used.
	resolve := func() (mcppublic.NamedAsset, *mcpOutcome, error) { return s.mcpResolveAsset(call, request, processing) }

	var (
		offering generation.Offering
		binding  *generation.ModelSourceBinding
		asset    mcppublic.NamedAsset
	)
	if processing {
		var outcome *mcpOutcome
		var err error
		if asset, outcome, err = resolve(); outcome != nil || err != nil {
			return mcppublic.NamedAsset{}, generation.PreparedInput{}, generation.Offering{}, outcome, err
		}
		subject := mcppublic.Subject{AssetID: asset.SessionID, AssetTitle: asset.Title}
		source, outcome, err := s.mcpProcessingSource(call, request, asset.SessionID, subject)
		if outcome != nil || err != nil {
			return mcppublic.NamedAsset{}, generation.PreparedInput{}, generation.Offering{}, outcome, err
		}
		if offering, binding, outcome = s.mcpProcessingOffering(call, request, source, subject); outcome != nil {
			return fail(outcome)
		}
		if text := service.Messages.SourcePartRequired; text != "" && request.sourceAsset == "" && generationtool.ChargesForModel(offering) {
			// Each part of a split model is a file of its own; without a name the
			// step would be paid for on the first one only (#1476).
			if parts := mcpSplitParts(source); len(parts) > 1 {
				return fail(s.mcpMessageProblem(call, "source_part_required", text, subject, "{parts}", strings.Join(parts, ", ")))
			}
		}
	} else {
		var outcome *mcpOutcome
		if offering, outcome = s.mcpOffering(call, request); outcome != nil {
			return fail(outcome)
		}
	}
	input, edited, outcome := s.mcpBuildInput(call, offering, request, binding)
	if outcome != nil {
		return fail(outcome)
	}
	if !processing {
		var outcome *mcpOutcome
		var err error
		if asset, outcome, err = resolve(); outcome != nil || err != nil {
			return mcppublic.NamedAsset{}, generation.PreparedInput{}, generation.Offering{}, outcome, err
		}
	}
	subject := mcppublic.Subject{AssetID: asset.SessionID, AssetTitle: asset.Title}
	reasons := map[string]string{}
	for name, value := range request.reasons {
		reasons[name], _ = value.(string)
	}
	prepared, failure := s.prepareDirectInput(call.ctx, call.owner, directPrepare{
		SessionID: asset.SessionID, Capability: request.capability, OfferingID: offering.ID, Input: input,
		ParameterReasons: reasons, EditedPicture: edited,
	})
	if failure != nil {
		outcome, err := s.mcpDirectFailure(call, failure, subject)
		return mcppublic.NamedAsset{}, generation.PreparedInput{}, generation.Offering{}, outcome, err
	}
	return asset, prepared, offering, nil, nil
}

// mcpResolveAsset finds the asset a call names, or makes it unless findOnly.
func (s *Server) mcpResolveAsset(call *mcpCall, request mcpStartRequest, findOnly bool) (mcppublic.NamedAsset, *mcpOutcome, error) {
	service := s.application.MCPPublic
	asset, err := s.mcpAssets.Resolve(call.ctx, mcppublic.AssetRequest{
		OwnerID: string(call.owner), OwnerName: call.ownerName, Locale: call.locale, Name: request.asset,
		ProjectID: request.project, FindOnly: findOnly,
	})
	switch {
	case err == nil:
		return asset, nil, nil
	case errors.Is(err, mcppublic.ErrInvalidAssetName):
		return asset, s.mcpMessageProblem(call, "asset_name_invalid", service.Messages.AssetNameInvalid, mcppublic.Subject{},
			"{max}", strconv.Itoa(service.Assets.NameMaxLength)), nil
	case errors.Is(err, mcppublic.ErrProjectMismatch):
		return asset, s.mcpMessageProblem(call, "asset_project_mismatch", service.Messages.AssetProjectMismatch, mcppublic.Subject{}), nil
	case errors.Is(err, chat.ErrProjectNotFound):
		return asset, s.mcpMessageProblem(call, "project_not_found", service.Messages.ProjectNotFound, mcppublic.Subject{}), nil
	case errors.Is(err, mcppublic.ErrAssetNotFound):
		return asset, s.mcpMessageProblem(call, "source_not_found", service.Messages.SourceNotFound, mcppublic.Subject{}), nil
	}
	return asset, nil, err
}

// mcpDirectFailure words a refused preparation for the calling Agent, or hands
// back the failure the caller cannot act on.
func (s *Server) mcpDirectFailure(call *mcpCall, failure *directFailure, subject mcppublic.Subject) (*mcpOutcome, error) {
	switch failure.kind {
	case directProjectReferences:
		text := ""
		if s.application.Project != nil {
			text = s.application.Project.Messages.ReferenceInvalid
		}
		if text == "" {
			text = s.application.MCPPublic.Messages.InputRefused
		}
		outcome := mcpProblemOutcome("input_refused", s.mcpText(call.locale, text), subject)
		return &outcome, nil
	case directStyleReference:
		outcome := mcpProblemOutcome("input_refused",
			s.mcpText(call.locale, s.application.Chat.Presentation.Messages.StyleLockReferenceUnavailable), subject)
		return &outcome, nil
	case directRefused:
		return s.mcpDomainProblem(call, failure.err, subject)
	}
	if failure.err == nil {
		return nil, errors.New("mcp: the input could not be prepared")
	}
	return nil, failure.err
}

// mcpDomainProblem words a refusal of the generation kernel for the calling
// Agent: what the caller can fix is a business error with the Schema's text,
// anything else is a failure of the service. Only a reason the kernel marks as
// meant for the requester is quoted; every other detail stays in the log.
func (s *Server) mcpDomainProblem(call *mcpCall, err error, subject mcppublic.Subject) (*mcpOutcome, error) {
	service := s.application.MCPPublic
	var domain *generation.Error
	if !errors.As(err, &domain) {
		return nil, err
	}
	// A picture ID that is not one of the caller's (an upload of their own, or a
	// picture output of their own tasks) is the one input refusal worth naming:
	// the kernel's input resolution refuses it without a reason of its own.
	if domain.Code == generation.ErrInvalidInput && domain.Operation == "resolve_input_assets" &&
		generation.UserFacingError(err) == nil {
		return s.mcpMessageProblem(call, "image_not_found", service.Messages.ImageNotFound, subject), nil
	}
	switch domain.Code {
	case generation.ErrInvalidInput, generation.ErrInvalidCapability, generation.ErrUnknownOffering, generation.ErrNoOffering,
		generation.ErrInvalidModelInput, generation.ErrUnsupportedModelInput, generation.ErrModelInputLimit, generation.ErrNotFound:
		message := s.mcpText(call.locale, service.Messages.InputRefused)
		if reason := generation.UserFacingError(err).LocalizedDetailBy(
			func(key string) string { return s.messageIn(call.locale, key) },
			func(text string) string { return s.mcpText(call.locale, text) }); reason != "" {
			message = reason
		}
		s.logger.Info("MCP 生成：输入被生成内核拒绝", "owner_id", string(call.owner), "tool", call.tool.declared.Name,
			"code", string(domain.Code), "operation", domain.Operation, "error", err)
		outcome := mcpProblemOutcome("input_refused", message, subject)
		return &outcome, nil
	case generation.ErrIdempotencyConflict, generation.ErrConflict:
		return s.mcpMessageProblem(call, "idempotency_conflict", service.Messages.IdempotencyConflict, subject), nil
	}
	return nil, err
}

// mcpSubmitFailure answers a refused or failed submission. A full in-flight
// admission wrote nothing: the caller retries with the same key, which finds
// the approved grant and submits it.
func (s *Server) mcpSubmitFailure(call *mcpCall, err error, grant executiongrant.Grant, subject mcppublic.Subject) (mcpOutcome, error) {
	service := s.application.MCPPublic
	wait := generation.AdmissionRetryAfter(err)
	if wait == 0 && generationtool.KnownNotSubmitted(err) {
		// Refused for good before any Task was written: the approved grant
		// would otherwise hold a 3D step of the asset forever, as the Agent
		// path's abandonBudgetReservation prevents. A retry with the same key
		// finds the denied grant and has it issued and decided again.
		if releaseErr := s.executionGrants.AbandonBudgetReservation(context.WithoutCancel(call.ctx), string(call.owner), grant.RequestID); releaseErr != nil {
			s.logger.Warn("MCP 生成：释放被拒提交的授权失败", "owner_id", string(call.owner), "request_id", grant.RequestID, "error", releaseErr)
		}
	}
	if wait > 0 {
		seconds := int(wait.Round(time.Second) / time.Second)
		outcome := mcpProblemOutcome("too_many_in_flight",
			s.mcpFill(call.locale, service.Messages.TooManyInFlight, "{seconds}", strconv.Itoa(seconds)), subject)
		outcome.problem.RetryAfterSeconds = &seconds
		return outcome, nil
	}
	if outcome, failure := s.mcpDomainProblem(call, err, subject); outcome != nil || failure != nil {
		if outcome != nil {
			return *outcome, nil
		}
		return mcpOutcome{}, failure
	}
	return mcpOutcome{}, err
}

// mcpGrant issues and decides the grant of the frozen input and reports why a
// step is not taken. It returns the approved grant and the frozen input the
// grant is for: a call of the same request that prepared the grant a moment
// earlier decides which input that is.
func (s *Server) mcpGrant(call *mcpCall, prepared generation.PreparedInput, key, operation string, resumed bool,
	subject mcppublic.Subject) (executiongrant.Grant, generation.PreparedInput, *mcpOutcome, error) {
	service := s.application.MCPPublic
	owner := string(call.owner)
	conflict := func() (executiongrant.Grant, generation.PreparedInput, *mcpOutcome, error) {
		return executiongrant.Grant{}, generation.PreparedInput{},
			s.mcpMessageProblem(call, "idempotency_conflict", service.Messages.IdempotencyConflict, subject), nil
	}
	grant, err := s.executionGrants.Prepare(call.ctx, executiongrant.PrepareCommand{
		Principal: executiongrant.Principal{OwnerID: owner, ActorID: "access_key:" + call.keyID, Source: executiongrant.AccessKey},
		SessionID: prepared.SessionID, OfferingID: string(prepared.OfferingID), OfferingRevision: prepared.OfferingRevision,
		PreparedInputID: string(prepared.ID), PreparedInputHash: prepared.InputHash,
		IdempotencyKey: key, OperationID: operation, AccessKeyID: call.keyID,
	})
	if errors.Is(err, executiongrant.ErrConflict) && !resumed {
		// A call with the same key and content won the preparation a moment
		// ago: its grant, and the input it froze, are this request's too.
		reader := s.executionGrants.Grants.(mcpGrantKeys)
		won, found, lookupErr := reader.GrantByKey(call.ctx, owner, key)
		if lookupErr != nil {
			return executiongrant.Grant{}, generation.PreparedInput{}, nil, lookupErr
		}
		if !found || won.Source != executiongrant.AccessKey || won.OperationID != operation {
			return conflict()
		}
		winner, err := s.generation.GetPreparedInput(call.ctx, call.owner, generation.PreparedInputID(won.PreparedInputID))
		if err != nil {
			return conflict()
		}
		grant, prepared = won, winner
	} else if errors.Is(err, executiongrant.ErrConflict) {
		return conflict()
	} else if err != nil {
		return executiongrant.Grant{}, generation.PreparedInput{}, nil, err
	}
	decided, outcome, err := s.mcpDecide(call, grant, prepared, subject)
	return decided, prepared, outcome, err
}

// mcpDecide decides a pending grant with the access-key policy. A grant that is
// already decided keeps its decision: an approved one goes on to its Task, and a
// denied one was re-issued by Prepare and is decided again, so a cap the person
// raised since lets the same retry through.
func (s *Server) mcpDecide(call *mcpCall, grant executiongrant.Grant, prepared generation.PreparedInput, subject mcppublic.Subject) (executiongrant.Grant, *mcpOutcome, error) {
	service := s.application.MCPPublic
	switch grant.Status {
	case executiongrant.Approved, executiongrant.Bound:
		// Bound: a call of the same request created the Task a moment ago; the
		// kernel replays it for this one.
		return grant, nil, nil
	case executiongrant.Claimed:
		return executiongrant.Grant{}, s.mcpMessageProblem(call, "in_progress", service.Messages.InProgress, subject), nil
	}
	// The repeat of an attempt that was, or may have been, charged and gave no
	// result is the one step the Agent path also never lets its policy approve.
	offering, _ := s.generation.Offering(prepared.OfferingID)
	unstored, err := generationtool.UnstoredChargedTasks(call.ctx, s.generation, s.application.Chat, call.owner, prepared.SessionID,
		generationtool.RechargeKinds(offering, prepared.Capability, s.mcpRepeatCapabilities(call, prepared.Capability)))
	if err != nil {
		return executiongrant.Grant{}, nil, err
	}
	result, err := s.executionGrants.ApproveForAccessKey(call.ctx, string(call.owner), grant.RequestID,
		executiongrant.AccessKeyStep{NeedsPerson: len(unstored) > 0})
	switch {
	case err == nil:
		return result.Grant, nil, nil
	case errors.Is(err, executiongrant.ErrStepCapReached):
		used, limit := 0, 0
		if result.Steps != nil {
			used, limit = result.Steps.Used, result.Steps.Cap
		}
		text := s.application.StepPolicy.Messages.CapReached
		message := strings.NewReplacer("{used}", strconv.Itoa(used), "{cap}", strconv.Itoa(limit)).Replace(s.mcpText(call.locale, text))
		return executiongrant.Grant{}, ptrOutcome(mcpProblemOutcome("step_cap_reached", message, subject)), nil
	case errors.Is(err, executiongrant.ErrAccessKeyNeedsPerson):
		task, message := "", service.Messages.NeedsPerson
		if len(unstored) > 0 {
			task = string(unstored[0])
			if service.Messages.NeedsPersonUnconfirmed != "" && generationtool.ChargeUnconfirmed(call.ctx, s.generation, call.owner, unstored[0]) {
				message = service.Messages.NeedsPersonUnconfirmed
			}
		}
		return executiongrant.Grant{}, s.mcpMessageProblem(call, "needs_person", message, subject, "{task_id}", task), nil
	}
	return executiongrant.Grant{}, nil, err
}

func ptrOutcome(outcome mcpOutcome) *mcpOutcome { return &outcome }

// mcpStartedOutcome is the answer of a call that has its Task.
func (s *Server) mcpStartedOutcome(call *mcpCall, task generation.Task, asset mcppublic.NamedAsset, offering generation.Offering,
	defaulted, counted, replayed bool, note string, subject mcppublic.Subject) mcpOutcome {
	if call.tool.declared.Name == catalog.MCPToolCallService {
		return s.mcpCalledOutcome(call, task, subject)
	}
	view, _ := s.mcpTaskView(call.locale, task)
	var name *string
	if asset.Name != "" {
		name = &asset.Name
	}
	var reference *string
	if note != "" {
		reference = &note
	}
	outcome := mcpOutcome{
		data: map[string]any{
			"task_id": string(task.ID), "state": view.State, "state_label": view.StateLabel, "terminal": view.Terminal,
			"replayed":           replayed,
			"asset":              map[string]any{"id": asset.SessionID, "name": name, "title": asset.Title},
			"service":            map[string]any{"id": string(offering.ID), "provider": offering.ProviderID, "model": offering.ModelID, "capability": string(task.Capability), "defaulted": defaulted},
			"step_counted":       counted,
			"poll_after_seconds": view.PollAfterSeconds,
			"reference_note":     reference,
		},
		subject: subject,
	}
	// A client that declared the Tasks extension receives a CreateTaskResult
	// referencing this Task instead (the transport decides, from the request's
	// capabilities); the ordinary result above stays what a client without the
	// extension gets.
	if s.application.MCPPublic.Tasks.Enabled {
		reference := mcpTaskReference(s.application.MCPPublic, task, view)
		outcome.task = &reference
	}
	return outcome
}

// mcpAuditTask writes the same audit event the browser writes when a Task is
// created, marked with the entry and the access key.
func (s *Server) mcpAuditTask(call *mcpCall, task generation.Task, replayed bool) {
	audit, marks := s.application.Runtime.TaskAudit, s.application.MCPPublic.Audit
	client, _ := call.ctx.Value(mcpClientKey{}).(mcpClient)
	s.writeAuditEvent(call.ctx, administration.AuditEvent{
		Action: audit.CreateAction, ActorID: string(call.owner), ActorName: call.ownerName,
		ResourceType: audit.ResourceType, ResourceID: string(task.ID),
		Detail: map[string]any{
			audit.DetailFields.Capability: task.Capability, audit.DetailFields.OfferingID: task.Offering.ID,
			audit.DetailFields.Replayed: replayed, marks.EntryField: marks.EntryValue, marks.AccessKeyField: call.keyID,
		},
		IPAddress: client.address, UserAgent: client.userAgent,
	})
}

// ---- the service, the input and the source ---------------------------------------

// mcpOffering names the service of a call that has no source: the one asked
// for, or the default of the capability (for several pictures of one model, a
// service that takes several views). An unavailable service is refused, never
// replaced.
func (s *Server) mcpOffering(call *mcpCall, request mcpStartRequest) (generation.Offering, *mcpOutcome) {
	service := s.application.MCPPublic
	if request.mask != "" {
		return s.mcpMaskOffering(call, request)
	}
	if request.service != "" {
		return s.mcpNamedOffering(call, request)
	}
	if request.capability == generation.ImageTo3D && len(request.images) > 1 {
		chosen := mcppublic.ChooseOffering(s.generation.Offerings(request.capability), s.generation.OfferingAvailable,
			mcppublic.OfferingNeed{SeveralViews: true})
		if outcome := s.mcpSelectionProblem(call, chosen.Code, mcppublic.Subject{}); outcome != nil {
			return generation.Offering{}, outcome
		}
		return chosen.Offering, nil
	}
	id, err := s.generation.DefaultOfferingID(request.capability)
	if err != nil {
		return generation.Offering{}, s.mcpMessageProblem(call, "no_service", service.Messages.NoService, mcppublic.Subject{})
	}
	offering, _ := s.generation.Offering(id)
	return offering, nil
}

// mcpNamedOffering checks a service the caller named.
func (s *Server) mcpNamedOffering(call *mcpCall, request mcpStartRequest) (generation.Offering, *mcpOutcome) {
	service := s.application.MCPPublic
	offering, found := s.generation.Offering(generation.OfferingID(request.service))
	if !found || !offering.Enabled || offering.Capability != request.capability {
		// #1430: a retired model's service names the one that replaced it, by
		// the ids the service argument takes, if that one can run now. It is still
		// never substituted. The retired service itself may be gone (#1471), so
		// the capability is read from its successor, which has the same one.
		if replacement, ok := s.mcpReplacement(request.service); ok && replacement.Capability == request.capability {
			return generation.Offering{}, s.mcpMessageProblem(call, "service_mismatch", s.application.Runtime.GenerationMessages.RetiredModel,
				mcppublic.Subject{}, "{from}", request.service, "{to}", string(replacement.ID))
		}
		return generation.Offering{}, s.mcpMessageProblem(call, "service_mismatch", service.Messages.ServiceMismatch, mcppublic.Subject{},
			"{service}", request.service)
	}
	if !s.generation.OfferingAvailable(offering.ID) {
		return generation.Offering{}, s.mcpMessageProblem(call, "service_unavailable", service.Messages.ServiceUnavailable, mcppublic.Subject{},
			"{service}", request.service)
	}
	return offering, nil
}

// mcpReplacement is the service that replaced a retired one, if the Schema has
// the words to name it and it can run now.
func (s *Server) mcpReplacement(retired string) (generation.Offering, bool) {
	successor, _ := s.generation.SuccessorOffering(generation.OfferingID(retired))
	replacement, found := s.generation.Offering(successor)
	return replacement, found && s.application.Runtime.GenerationMessages.RetiredModel != "" && s.generation.OfferingAvailable(successor)
}

// mcpMaskOffering names the service of an image-to-image call that carries a
// mask (#332). Only an Offering that declares a mask parameter can take one: a
// named service without it is refused, never replaced, and a call that names
// no service uses the default if it declares one, else the first mask-capable
// available service. No mask-capable service is no_service.
func (s *Server) mcpMaskOffering(call *mcpCall, request mcpStartRequest) (generation.Offering, *mcpOutcome) {
	service := s.application.MCPPublic
	if request.capability != generation.ImageToImage {
		return generation.Offering{}, s.mcpMessageProblem(call, "mask_not_supported", service.Messages.MaskNotSupported, mcppublic.Subject{})
	}
	if request.service != "" {
		offering, outcome := s.mcpNamedOffering(call, request)
		if outcome != nil {
			return generation.Offering{}, outcome
		}
		if _, declared := mcpSemanticParameter(offering, generation.SemanticMask); !declared {
			return generation.Offering{}, s.mcpMessageProblem(call, "mask_not_supported", service.Messages.MaskNotSupported, mcppublic.Subject{})
		}
		return offering, nil
	}
	chosen := mcppublic.ChooseOffering(s.generation.Offerings(request.capability), s.generation.OfferingAvailable,
		mcppublic.OfferingNeed{Mask: true})
	if outcome := s.mcpSelectionProblem(call, chosen.Code, mcppublic.Subject{}); outcome != nil {
		return generation.Offering{}, outcome
	}
	return chosen.Offering, nil
}

// mcpSelectionProblem words why no service was chosen (#517): the selection's
// code is the problem code, its message the Schema's. nil when one was chosen.
func (s *Server) mcpSelectionProblem(call *mcpCall, code mcppublic.SelectionCode, subject mcppublic.Subject) *mcpOutcome {
	messages := s.application.MCPPublic.Messages
	switch code {
	case mcppublic.SelectionChosen:
		return nil
	case mcppublic.SelectionSourceIncompatible:
		return s.mcpMessageProblem(call, string(code), messages.SourceIncompatible, subject)
	default:
		return s.mcpMessageProblem(call, string(mcppublic.SelectionNoService), messages.NoService, subject)
	}
}

// mcpSemanticParameter finds the parameter an Offering declares for a semantic
// slot (the mask a picture edit writes, #244/#332).
func mcpSemanticParameter(offering generation.Offering, semantic generation.ParameterSemantic) (generation.Parameter, bool) {
	for _, parameter := range offering.Parameters {
		if parameter.Semantic == semantic {
			return parameter, true
		}
	}
	return generation.Parameter{}, false
}

// mcpProcessingSource finds the model a processing step takes: a succeeded task
// of this very asset (or one a branch of it inherits) that saved a model file.
func (s *Server) mcpProcessingSource(call *mcpCall, request mcpStartRequest, session string, subject mcppublic.Subject) (generation.Task, *mcpOutcome, error) {
	service := s.application.MCPPublic
	missing := func() (generation.Task, *mcpOutcome, error) {
		return generation.Task{}, s.mcpMessageProblem(call, "source_not_found", service.Messages.SourceNotFound, subject), nil
	}
	task, err := s.generation.Get(call.ctx, call.owner, generation.TaskID(request.sourceTask))
	if generation.IsCode(err, generation.ErrNotFound) || generation.IsCode(err, generation.ErrForbidden) {
		return missing()
	}
	if err != nil {
		return generation.Task{}, nil, err
	}
	if task.OwnerID != call.owner || task.ID != generation.TaskID(request.sourceTask) {
		return missing()
	}
	if task.SessionID != session {
		inSession, err := s.generation.TaskInSession(call.ctx, call.owner, session, task.ID)
		if err != nil {
			return generation.Task{}, nil, err
		}
		if !inSession {
			return missing()
		}
	}
	saved, named := false, request.sourceAsset == ""
	for _, asset := range task.Assets {
		if asset.Role == "model" && asset.StorageKey != "" {
			saved = true
			named = named || string(asset.ID) == request.sourceAsset
		}
	}
	if !named {
		return missing()
	}
	if task.State != generation.TaskSucceeded || !saved {
		return generation.Task{}, s.mcpMessageProblem(call, "source_not_ready", service.Messages.SourceNotReady, subject), nil
	}
	return task, nil, nil
}

// mcpAddSourceNote gives an answer of process_model its source_note: a free step
// on a split model whose call names no file took one part only, read from the
// frozen input (#1476). A paid one asks for the file instead. Like the size note
// it only tells.
func (s *Server) mcpAddSourceNote(call *mcpCall, request mcpStartRequest, input json.RawMessage, outcome mcpOutcome) {
	template := s.application.MCPPublic.Messages.SourceFirstPartNote
	if call.tool.declared.Name != catalog.MCPToolProcessModel || template == "" {
		return
	}
	outcome.data["source_note"] = nil
	if request.sourceAsset != "" {
		return
	}
	source, err := s.generation.Get(call.ctx, call.owner, generation.TaskID(request.sourceTask))
	if err != nil {
		return
	}
	parts := mcpSplitParts(source)
	if len(parts) < 2 {
		return
	}
	for _, part := range parts {
		if number, file, _ := strings.Cut(part, " = "); strings.Contains(string(input), `"`+file+`"`) {
			outcome.data["source_note"] = s.mcpFill(call.locale, template, "{part}", number, "{parts}", strings.Join(parts, ", "))
		}
	}
}

// mcpSplitParts lists the files of a split result with their numbers; none for
// any other model.
func mcpSplitParts(task generation.Task) []string {
	files := map[int]string{}
	split := false
	for _, asset := range task.Assets {
		split = split || asset.Role == "parts_manifest"
		if asset.Role == "model" && asset.StorageKey != "" && files[asset.Ordinal] == "" {
			files[asset.Ordinal] = string(asset.ID)
		}
	}
	if !split {
		return nil
	}
	var parts []string
	for _, number := range slices.Sorted(maps.Keys(files)) {
		parts = append(parts, fmt.Sprintf("#%d = %s", number, files[number]))
	}
	return parts
}

// mcpProcessingOffering names the service of a processing step and how the
// source feeds it. Asked for by name, a service that cannot take the source is
// refused; otherwise the default of the capability among the available services
// that accept the source is used (the first of the Schema's order that is
// marked default, else the first).
func (s *Server) mcpProcessingOffering(call *mcpCall, request mcpStartRequest, source generation.Task, subject mcppublic.Subject) (
	generation.Offering, *generation.ModelSourceBinding, *mcpOutcome,
) {
	service := s.application.MCPPublic
	prefer := service.Generation.SourceVariantPreference
	bind := func(offering generation.Offering) *generation.ModelSourceBinding {
		binding, err := generation.BindModelSource(offering, source, generation.AssetID(request.sourceAsset), prefer)
		if err != nil {
			return nil
		}
		return &binding
	}
	if request.service != "" {
		offering, outcome := s.mcpNamedOffering(call, request)
		if outcome != nil {
			return generation.Offering{}, nil, outcome
		}
		if binding := bind(offering); binding != nil {
			return offering, binding, nil
		}
		return generation.Offering{}, nil, s.mcpMessageProblem(call, "source_incompatible", service.Messages.SourceIncompatible, subject)
	}
	chosen := mcppublic.ChooseOffering(s.generation.Offerings(request.capability), s.generation.OfferingAvailable,
		mcppublic.OfferingNeed{Source: &source, SourceAsset: generation.AssetID(request.sourceAsset), Prefer: prefer})
	if outcome := s.mcpSelectionProblem(call, chosen.Code, subject); outcome != nil {
		return generation.Offering{}, nil, outcome
	}
	return chosen.Offering, chosen.Binding, nil
}

// mcpBuildInput lays the call's arguments over the service's declared
// parameters. The caller's parameters must be ones the service lets a caller
// set: a fixed, hidden, read-only or file-taking parameter is refused by name,
// and one the service advises against changing needs its reason. Their values
// are not checked here: the kernel normalizes and validates every one when the
// input is frozen, the same way for every entry. It also returns the size of the
// picture a masked call edits, zero without a mask or when it could not be read.
func (s *Server) mcpBuildInput(call *mcpCall, offering generation.Offering, request mcpStartRequest, binding *generation.ModelSourceBinding) (json.RawMessage, image.Point, *mcpOutcome) {
	invalid := func(detail string) (json.RawMessage, image.Point, *mcpOutcome) {
		outcome := s.mcpInvalidArguments(call.locale, detail)
		return nil, image.Point{}, &outcome
	}
	details := s.application.MCPPublic.Messages.InvalidDetails
	declared := make(map[string]generation.Parameter, len(offering.Parameters))
	var promptName, referenceName string
	for _, parameter := range offering.Parameters {
		declared[parameter.Name] = parameter
		switch parameter.Semantic {
		case generation.SemanticPrompt:
			promptName = parameter.Name
		case generation.SemanticReferenceImage:
			referenceName = parameter.Name
		}
	}
	input := map[string]any{}
	names := make([]string, 0, len(request.parameters))
	for name := range request.parameters {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		parameter, known := declared[name]
		switch {
		case !known || !offering.AgentParameterAllowed(parameter):
			return invalid(s.mcpInvalidDetail(call.locale, "$.parameters."+name, details.ParameterNotSettable))
		case name == promptName:
			return invalid(s.mcpInvalidDetail(call.locale, "$.parameters."+name, details.PromptInParameters))
		}
		input[name] = request.parameters[name]
		if parameter.AdjustmentPolicy == "advised" && !sameParameterDefault(request.parameters[name], parameter.Default) {
			if reason, _ := request.reasons[name].(string); strings.TrimSpace(reason) == "" {
				return invalid(s.mcpInvalidDetail(call.locale, "$.parameter_reasons."+name, details.ReasonRequired))
			}
		}
	}
	for name := range request.reasons {
		if parameter, known := declared[name]; !known || parameter.AdjustmentPolicy != "advised" {
			return invalid(s.mcpInvalidDetail(call.locale, "$.parameter_reasons."+name, details.ReasonNotTaken))
		}
	}
	if request.prompt != nil {
		if promptName == "" {
			return invalid(s.mcpInvalidDetail(call.locale, "$.prompt", details.PromptNotTaken))
		}
		input[promptName] = *request.prompt
	}
	if len(request.images) > 0 {
		if referenceName == "" {
			return invalid(s.mcpInvalidDetail(call.locale, "$.images", details.ImagesNotTaken))
		}
		if declared[referenceName].Type == "asset" {
			if len(request.images) != 1 {
				return invalid(s.mcpInvalidDetail(call.locale, "$.images", details.ImagesExactlyOne))
			}
			input[referenceName] = request.images[0]
		} else {
			input[referenceName] = request.images
		}
	}
	var edited image.Point
	if request.mask != "" {
		parameter, declaredMask := mcpSemanticParameter(offering, generation.SemanticMask)
		if !declaredMask {
			return invalid(s.mcpInvalidDetail(call.locale, "$.mask", details.MaskNotDeclared))
		}
		if len(request.images) == 0 {
			return invalid(s.mcpInvalidDetail(call.locale, "$.mask", details.MaskWithoutImage))
		}
		input[parameter.Name] = request.mask
		width, height, outcome := s.mcpMaskProblem(call, request, parameter)
		if outcome != nil {
			return nil, image.Point{}, outcome
		}
		edited = image.Pt(width, height)
	}
	if binding != nil {
		input[binding.Parameter] = binding.Value
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return invalid(s.mcpInvalidDetail(call.locale, "$.parameters", details.ParametersNotEncodable))
	}
	// An Offering that bills extra credits for some inputs needs the consent
	// flag. The server sets it, as for the Agent: the caller cannot name it, the
	// kernel measures what the frozen input then costs extra, and the access-key
	// policy decides that exact input.
	consented, err := generationtool.ConsentInput(offering, encoded)
	if err != nil {
		return invalid(s.mcpInvalidDetail(call.locale, "$.parameters", details.ParametersNotEncodable))
	}
	return consented, edited, nil
}

// mcpMaskProblem checks a mask before anything is prepared or paid for (#332):
// the picture must be the caller's, a PNG within the Offering's byte cap, hold
// at least one transparent (redrawn) pixel, and have exactly the format and
// the size of the first picture the wire sends. A missing picture is
// image_not_found; the mask itself is checked with the platform's own mask
// decoder, so the rule cannot drift from the canvas's. The format rule (#582)
// is the image-edit wire's: "The image to edit and mask must be of the same
// format and size". Both formats are read from the bytes, and a picture of
// another format is refused here with what to do, never converted silently
// nor sent to fail upstream. It returns the size of that first picture, 0 when
// it could not be read.
func (s *Server) mcpMaskProblem(call *mcpCall, request mcpStartRequest, parameter generation.Parameter) (int, int, *mcpOutcome) {
	service := s.application.MCPPublic
	limit := parameter.MaxBytes
	if limit <= 0 {
		limit = s.application.Runtime.InputAssets.UploadMaxBytes
	}
	data, size, outcome, err := s.mcpPictureBytes(call, request.mask, limit)
	if err != nil || outcome != nil {
		return 0, 0, outcome
	}
	if size > limit {
		return 0, 0, s.mcpMessageProblem(call, "mask_invalid", service.Messages.MaskInvalid, mcppublic.Subject{},
			"{max}", strconv.FormatInt(limit, 10))
	}
	limits := imageinspect.Limits{MaxBytes: limit, MaxPixels: s.application.Runtime.InputAssets.ImageFitting.MaxDecodePixels}
	report, err := imageinspect.MeasureMask(data, limits)
	if err != nil || report.Coverage <= 0 {
		// Not a PNG, unreadable, or nothing transparent to redraw.
		return 0, 0, s.mcpMessageProblem(call, "mask_invalid", service.Messages.MaskInvalid, mcppublic.Subject{},
			"{max}", strconv.FormatInt(limit, 10))
	}
	width, height, format, outcome, err := s.mcpPictureSize(call, request.images[0])
	if err != nil || outcome != nil {
		return 0, 0, outcome
	}
	// MeasureMask reads only a PNG, so the mask's format is png here.
	if format != "png" {
		return 0, 0, s.mcpMessageProblem(call, "mask_format_mismatch", service.Messages.MaskFormatMismatch, mcppublic.Subject{},
			"{mask_format}", "PNG", "{image_format}", strings.ToUpper(format))
	}
	if report.Width != width || report.Height != height {
		return 0, 0, s.mcpMessageProblem(call, "mask_size_mismatch", service.Messages.MaskSizeMismatch, mcppublic.Subject{},
			"{mask_width}", strconv.Itoa(report.Width), "{mask_height}", strconv.Itoa(report.Height),
			"{image_width}", strconv.Itoa(width), "{image_height}", strconv.Itoa(height))
	}
	return width, height, nil
}

// mcpPictureSize reads the pixel size and the format (sniffed from the bytes
// by the registered decoders: png, jpeg, webp) of a picture the caller names,
// an upload or a saved Task output.
func (s *Server) mcpPictureSize(call *mcpCall, id string) (int, int, string, *mcpOutcome, error) {
	_, body, outcome, err := s.mcpOpenPicture(call, id)
	if err != nil || outcome != nil {
		return 0, 0, "", outcome, err
	}
	defer body.Close()
	config, format, err := image.DecodeConfig(body)
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		// The kernel would refuse the same picture before dispatch; the mask is
		// the reason this call had to read it.
		service := s.application.MCPPublic
		return 0, 0, "", s.mcpMessageProblem(call, "input_refused", service.Messages.InputRefused, mcppublic.Subject{}), nil
	}
	return config.Width, config.Height, format, nil, nil
}

// mcpPictureBytes reads at most max bytes of a picture the caller names plus
// one, so the caller can tell an over-limit picture without buffering more.
func (s *Server) mcpPictureBytes(call *mcpCall, id string, max int64) ([]byte, int64, *mcpOutcome, error) {
	asset, body, outcome, err := s.mcpOpenPicture(call, id)
	if err != nil || outcome != nil {
		return nil, 0, outcome, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, max+1))
	if err != nil {
		return nil, 0, nil, err
	}
	size := asset.Size
	if size <= 0 {
		size = int64(len(data))
	}
	return data, size, nil, nil
}

// mcpOpenPicture opens an upload or a saved picture output of one of the
// caller's succeeded Tasks, the two picture IDs the tools accept.
func (s *Server) mcpOpenPicture(call *mcpCall, id string) (generation.InputAsset, io.ReadCloser, *mcpOutcome, error) {
	missing := func() (generation.InputAsset, io.ReadCloser, *mcpOutcome, error) {
		outcome := mcpProblemOutcome("image_not_found", s.mcpText(call.locale, s.application.MCPPublic.Messages.ImageNotFound), mcppublic.Subject{})
		return generation.InputAsset{}, nil, &outcome, nil
	}
	if s.inputAssets != nil {
		asset, body, err := s.inputAssets.OpenAuthorized(call.ctx, call.owner, generation.AssetID(id), false)
		if err == nil {
			return asset, body, nil, nil
		}
		var domain *generation.Error
		if !errors.As(err, &domain) || domain.Code != generation.ErrNotFound {
			return generation.InputAsset{}, nil, nil, err
		}
	}
	if s.pictureAssets == nil || s.generation == nil {
		return missing()
	}
	loaded, err := s.pictureAssets.LoadInputAssets(call.ctx, call.owner, []generation.AssetID{generation.AssetID(id)})
	if err != nil {
		return generation.InputAsset{}, nil, nil, err
	}
	asset, found := loaded[generation.AssetID(id)]
	if !found || asset.TaskID == "" || asset.Role != "image" || asset.StorageKey == "" {
		return missing()
	}
	content, err := s.generation.OpenAsset(call.ctx, call.owner, asset.TaskID, asset.ID)
	if err != nil {
		if generation.IsCode(err, generation.ErrNotFound) {
			return missing()
		}
		return generation.InputAsset{}, nil, nil, err
	}
	return asset, content.Body, nil, nil
}

// sameParameterDefault reports whether a caller's value is the declared default.
func sameParameterDefault(value any, declared json.RawMessage) bool {
	if len(declared) == 0 {
		return false
	}
	var fallback any
	if json.Unmarshal(declared, &fallback) != nil {
		return false
	}
	return reflect.DeepEqual(value, fallback)
}
