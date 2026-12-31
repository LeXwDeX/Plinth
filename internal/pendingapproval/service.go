// Package pendingapproval keeps an Agent's approval request alive after the
// turn that made it has ended.
//
// A turn that waited for a human decision long enough (the Schema's consent
// wait) ends with its ExecutionGrant still pending and its operation marked
// detached. From then on this service owns the request: it projects the
// session's pending approvals, applies the human decision, submits the frozen
// PreparedInput exactly once through the public task kernel, and posts the
// outcome into the same chat session as an assistant message. A grant that
// waited past the Schema's expiry can no longer be approved; it leaves the
// pending list at once and the sweep posts a message that it expired.
//
// Stopping the turn that created an approval does not touch it once its card
// was detached from the turn. If the stop wins the race against the detach, the
// sweep denies the grant as the system and posts a cancellation message, so a
// card never ends as a silent dead one.
//
// A three-view card is not an Agent operation: it is a pending grant on a
// SkillRun step and never leaves its turn. The sweep denies such a card as the
// system when its turn was stopped, has ended or is gone, or when it expired,
// without posting anything and without touching the step (#765).
package pendingapproval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

var (
	// ErrUnavailable means the approval can no longer be used: its turn was
	// deleted, or its Offering changed or was disabled.
	ErrUnavailable = errors.New("pending approval: unavailable")
	// ErrSessionNotFound means the session is not the owner's.
	ErrSessionNotFound = errors.New("pending approval: session not found")
	// ErrBudgetNoticeFailed means a plan decision was applied but the chat
	// message reporting it could not be posted. The decision stands; callers
	// report success and log the cause.
	ErrBudgetNoticeFailed = errors.New("pending approval: budget decision notice not posted")
)

// Status of a listed approval.
const (
	StatusPending = "pending"
	StatusExpired = "expired"
)

// ItemKindPlan marks a budget-mode production plan card (#103). A step
// approval card omits the kind so clients that predate budgets keep reading
// the same object they always did.
const ItemKindPlan = "plan"

// ApprovalSourceHuman names a human decision on a posted tool call.
const approvalSourceHuman = "human"

// Gateway is the public task kernel the service submits through.
type Gateway interface {
	Offerings(generation.Capability) []generation.Offering
	OfferingAvailable(generation.OfferingID) bool
	GetPreparedInput(context.Context, generation.OwnerID, generation.PreparedInputID) (generation.PreparedInput, error)
	SubmitPrepared(context.Context, generation.SubmitPreparedCommand) (generation.Accepted, error)
	Get(context.Context, generation.OwnerID, generation.TaskID) (generation.Task, error)
}

// Chat is the part of the chat service the approvals use.
type Chat interface {
	OwnsSession(ctx context.Context, owner, session string) (bool, error)
	ListMessages(ctx context.Context, owner, session string) ([]chat.Message, error)
	TurnStopRequested(ctx context.Context, owner, session, assistantMessageID string) (bool, error)
	// TurnTerminalStates names the configured turn states that end a turn (done
	// and error); the sweep reads a three-view card's turn against them.
	TurnTerminalStates() []string
	PostAssistantMessage(ctx context.Context, owner string, message chat.Message) (chat.Message, bool, error)
	UpdateMessage(ctx context.Context, owner string, message chat.Message) error
	AttachResults(ctx context.Context, owner string, message *chat.Message, modelTasks map[string]bool)
}

// Operations is the durable operation store, including the detached part, and
// the SkillRun cards the sweep ends beside it (#765).
type Operations interface {
	generationtool.DetachedOperationStore
	SkillGrants
}

// SkillGrants is the sweep's access to three-view cards: pending Agent grants
// on a SkillRun step that waits on them. They have no Agent operation, so the
// operation lists above never return them.
type SkillGrants interface {
	// ListUnansweredSkillGrants returns, in request ID order after the cursor,
	// the pending cards whose trigger turn was stopped, has ended (one of the
	// given states) or is gone, and, when expiredBefore is not zero, those that
	// started waiting at or before it. The grants nothing can submit any more are
	// in it too: approved ones of a stopped turn, and ones no step names (#1478).
	ListUnansweredSkillGrants(ctx context.Context, afterRequestID string, limit int,
		endedTurnStates []string, expiredBefore time.Time) ([]executiongrant.Grant, error)
	// CancelUnansweredSkillGrant denies such a card as the system, audited:
	// executiongrant.StoppedActor for a stopped turn, TurnEndedActor for an
	// ended or missing one. False, changing nothing, when it
	// no longer applies (a decision or a claim committed first, or the turn is live).
	CancelUnansweredSkillGrant(ctx context.Context, grant executiongrant.Grant, endedTurnStates []string) (bool, error)
}

// Config wires the service.
type Config struct {
	// VerifyPreparedSource rechecks an original frozen Harness scope before
	// approval and before detached submission. Nonzero Harness bindings require it.
	VerifyPreparedSource func(context.Context, generationtool.Operation, generation.PreparedInput) error
	// ProcessingCorrection counts the paid processing step this operation
	// really submitted against the result it changes (#246). The operation
	// carries the owner, session and corrected Task. A sweep may retry an
	// unsettled operation, so the callback must count each operation only once.
	ProcessingCorrection func(context.Context, generationtool.Operation) error
	Operations           Operations
	Grants               *executiongrant.Service
	Gateway              Gateway
	Chat                 Chat
	Schema               catalog.ChatSchema
	Clock                func() time.Time
	// Texts gives the copy of the UI locale frozen with the turn that asked
	// for the approval. Nil keeps the Schema's default-locale copy.
	Texts *catalog.TextLocalizer
	// ProviderNames maps an Offering's adapter key to its connection's
	// display name for a failed Task's upstream HTTP error text
	// (catalog.ProviderDisplayNames). Nil keeps the failure class text.
	ProviderNames map[string]string
	// ModelVersions reads the version numbers the page shows for a session's
	// Tasks, for the source model of a finished step. Nil names it by handle.
	ModelVersions generationtool.ModelVersions
	// DefaultLocale is the Schema's default language. A turn frozen before
	// locales existed has an empty locale; it must not inherit the request
	// language of whatever sweep happens to pick it up.
	DefaultLocale string
	// ResumeConsentWait wakes the session's turn that waits for a consent
	// decision (the orchestrator's ResumeConsentWait). The sweep calls it after
	// it denied a three-view card as expired while the card's turn still waits for
	// it, so the turn reads the denial now and not when its own wait ends (#906).
	// Nil leaves the turn to its own wait.
	ResumeConsentWait func(ownerID, sessionID string) bool
}

// Service is safe for concurrent use.
type Service struct {
	verifyPreparedSource func(context.Context, generationtool.Operation, generation.PreparedInput) error
	processingCorrection func(context.Context, generationtool.Operation) error
	operations           Operations
	grants               *executiongrant.Service
	gateway              Gateway
	chat                 Chat
	schema               catalog.ChatSchema
	clock                func() time.Time
	tools                map[string]catalog.ChatToolSchema
	texts                *catalog.TextLocalizer
	providerNames        map[string]string
	defaultLocale        string
	resumeConsentWait    func(ownerID, sessionID string) bool
	modelVersions        generationtool.ModelVersions

	locks [64]sync.Mutex
	// The cursors page the background sweep through decided-but-unsettled
	// operations, through waiting ones (to mark the expired) and through
	// stopped ones that were never detached (to cancel them). The last one
	// pages through three-view cards by request ID.
	cursor, waitingCursor, stoppedCursor int64
	skillGrantCursor                     string
}

// New validates the dependencies.
func New(config Config) (*Service, error) {
	if config.Operations == nil || config.Grants == nil || config.Grants.Grants == nil ||
		config.Gateway == nil || config.Chat == nil {
		return nil, errors.New("pending approval: incomplete dependencies")
	}
	if len(config.Schema.Harness.TaskSourceModes) > 0 && config.VerifyPreparedSource == nil {
		return nil, errors.New("pending approval: Harness source verifier unavailable")
	}
	if config.Clock == nil {
		config.Clock = time.Now
	}
	tools := make(map[string]catalog.ChatToolSchema, len(config.Schema.Tools))
	for _, tool := range config.Schema.Tools {
		tools[tool.Name] = tool
	}
	return &Service{
		verifyPreparedSource: config.VerifyPreparedSource, processingCorrection: config.ProcessingCorrection,
		operations: config.Operations, grants: config.Grants, gateway: config.Gateway,
		chat: config.Chat, schema: config.Schema, clock: config.Clock, tools: tools, texts: config.Texts,
		defaultLocale: config.DefaultLocale, providerNames: config.ProviderNames,
		resumeConsentWait: config.ResumeConsentWait, modelVersions: config.ModelVersions,
	}, nil
}

// turnReader is the part of the chat service that knows a turn's frozen
// options; fakes without it keep the default locale.
type turnReader interface {
	GetTurn(ctx context.Context, ownerID, sessionID, assistantID string) (chat.Turn, error)
}

type defaultLocaleContextKey struct{}

func withDefaultLocale(ctx context.Context) context.Context {
	return context.WithValue(ctx, defaultLocaleContextKey{}, true)
}

func defaultLocaleRequested(ctx context.Context) bool {
	requested, _ := ctx.Value(defaultLocaleContextKey{}).(bool)
	return requested
}

// inTurnLocale carries the UI locale of the turn that asked for the approval,
// so what the service posts into the conversation, even from the background
// sweep, reads in the language the person used for that turn.
func (s *Service) inTurnLocale(ctx context.Context, op generationtool.Operation) context.Context {
	return s.frozenLocale(ctx, op.OwnerID, op.SessionID, op.AssistantMessageID)
}

// budgetLocale is inTurnLocale for a production plan card: its anchor is the
// assistant message that called the proposal tool (#103).
func (s *Service) budgetLocale(ctx context.Context, production budget.ProductionBudget) context.Context {
	return s.frozenLocale(ctx, production.OwnerID, production.SessionID, production.MessageID)
}

// frozenLocale reads the locale frozen on a turn. A missing turn or an empty
// locale must not inherit the request/background language.
func (s *Service) frozenLocale(ctx context.Context, ownerID, sessionID, assistantMessageID string) context.Context {
	reader, ok := s.chat.(turnReader)
	if !ok || assistantMessageID == "" {
		return ctx
	}
	turn, err := reader.GetTurn(ctx, ownerID, sessionID, assistantMessageID)
	if err != nil {
		// A failed read cannot freeze the turn's locale. Never inherit the
		// request/background language.
		return s.schemaDefaultLocale(ctx)
	}
	locale := turn.Options.Locale
	if locale == "" {
		// An empty frozen locale is the Schema default, not the request's
		// language (a background sweep may carry any Accept-Language).
		locale = s.defaultLocale
	}
	if locale == "" {
		return s.schemaDefaultLocale(ctx)
	}
	return catalog.WithLocale(ctx, locale)
}

func (s *Service) schemaDefaultLocale(ctx context.Context) context.Context {
	// No default locale was wired (a legacy test or caller). Keep the
	// Schema's own copy rather than the request's language.
	if s.defaultLocale == "" {
		return withDefaultLocale(ctx)
	}
	return catalog.WithLocale(ctx, s.defaultLocale)
}

func (s *Service) text(ctx context.Context, text string) string {
	if defaultLocaleRequested(ctx) {
		return s.texts.Text("", text)
	}
	return s.texts.TextIn(ctx, text)
}

// Input is one input the approval would send to the model: a reference image
// or the source model. Handle is the session handle the user and the Agent
// already know it by, when the session shows it.
type Input struct {
	Parameter string `json:"parameter"`
	// Kind is InputAsset for a picture or file the step sends and InputTask for
	// the earlier task (a 3D model) the step works on.
	Kind      string `json:"kind,omitempty"`
	Role      string `json:"role,omitempty"`
	AssetID   string `json:"asset_id,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	TaskID    string `json:"task_id,omitempty"`
	Handle    string `json:"handle,omitempty"`
	// View is the view key of a reference picture of a multiview step (#65),
	// such as front or left; the card labels the picture with the Offering's
	// option label for it.
	View string `json:"view,omitempty"`
	// ViewLabel is that option label in the reader's language.
	ViewLabel string `json:"view_label,omitempty"`
}

// Kinds of approval input.
const (
	InputAsset = "asset"
	InputTask  = "task"
)

// Item is the public projection of one pending approval.
type Item struct {
	NativeQuote          *generation.NativeQuote          `json:"native_quote,omitempty"`
	ParameterAdjustments []generation.ParameterAdjustment `json:"parameter_adjustments,omitempty"`
	RequestID            string                           `json:"request_id"`
	Status               string                           `json:"status"`
	Tool                 string                           `json:"tool"`
	Capability           string                           `json:"capability"`
	Model                string                           `json:"model,omitempty"`
	// ModelChoice names who chose the model and, for a purpose, its reason
	// (#239). Nil when the step did not report one.
	ModelChoice *generation.ModelChoice `json:"model_choice,omitempty"`
	// SkillChoice names the style Skill the step applies and who chose it
	// (#548). Nil when the step applies none.
	SkillChoice *generation.SkillChoice `json:"skill_choice,omitempty"`
	Provider    string                  `json:"provider,omitempty"`
	// ProviderID is the provider's account key, which the client matches to the
	// provider's balance.
	ProviderID string `json:"provider_id,omitempty"`
	// EstimatedCredits is the total the step is estimated to cost: the base
	// price plus ExtraCredits. BaseCredits and ExtraCredits split it when the
	// step spends extra credits (extra export formats, billed options);
	// ExtraLabel names what they pay for and ExtraItems lists the chosen
	// options by display name.
	EstimatedCredits int      `json:"estimated_credits"`
	BaseCredits      int      `json:"base_credits,omitempty"`
	ExtraCredits     int      `json:"extra_credits,omitempty"`
	ExtraLabel       string   `json:"extra_label,omitempty"`
	ExtraItems       []string `json:"extra_items,omitempty"`
	Prompt           string   `json:"prompt,omitempty"`
	// RechargeTaskID is set when the step repeats an earlier attempt of the
	// session that was charged upstream but whose result was not stored
	// (#294): the card then says approving charges again.
	RechargeTaskID string `json:"recharge_task_id,omitempty"`
	// RechargeUnconfirmed is true when that attempt only may have been charged
	// (#1321): the card says so instead of saying it was.
	RechargeUnconfirmed bool `json:"recharge_unconfirmed,omitempty"`
	// ReferenceNote says, in the reader's language, that the step uses only
	// the first of the reference pictures the turn gave because the model
	// takes fewer (#329 E); the inputs list only the pictures it uses.
	ReferenceNote string `json:"reference_note,omitempty"`
	// MaskNote says the step changes only the region the person selected
	// (#244). The mask itself appears among Inputs with parameter=mask; this
	// note explains the transparency meaning in the reader's language.
	MaskNote  string    `json:"mask_note,omitempty"`
	Inputs    []Input   `json:"inputs"`
	MessageID string    `json:"message_id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`

	// Kind is ItemKindPlan for a production plan card and empty for a step
	// approval (#103). RequestID of a plan card is its budget ID, decided
	// through the session budget route rather than the grant route.
	Kind string `json:"kind,omitempty"`
	// Plan is the plan the person approves; Budgets are its limits per credit
	// unit and EstimatedTotals the server's quotes of all steps per unit
	// (#120). Different units are never added, so a plan card carries no
	// single total.
	Plan            *budget.Plan    `json:"plan,omitempty"`
	Budgets         []budget.Amount `json:"budgets,omitempty"`
	EstimatedTotals []budget.Amount `json:"estimated_totals,omitempty"`
	// StepTotals and ContingencyTotals split the worst-case estimate (#251),
	// so the card never makes the usual route look as expensive as the
	// declared repairs.
	StepTotals        []budget.Amount `json:"step_totals,omitempty"`
	ContingencyTotals []budget.Amount `json:"contingency_totals,omitempty"`
}

// Outcome is what a decision produced. TaskID and MessageID are empty while
// the work was not submitted or posted yet; the background sweep completes it.
type Outcome struct {
	RequestID string
	Status    executiongrant.Status
	TaskID    string
	MessageID string
}

func (s *Service) lock(requestID string) *sync.Mutex {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(requestID))
	return &s.locks[hash.Sum32()%uint32(len(s.locks))]
}

// MessageID is the deterministic ID of the message that reports a request, so
// posting it twice cannot create two.
func MessageID(requestID string) string { return "pa_" + requestID }

// DetachedSession names the session of the owner's detached Agent operation
// that this grant belongs to; ok is false when it is not one. It has no side
// effect.
func (s *Service) DetachedSession(ctx context.Context, owner, requestID string) (session string, ok bool, err error) {
	op, err := s.operations.LoadAgentOperationByGrant(ctx, owner, requestID)
	if errors.Is(err, generationtool.ErrOperationNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return op.SessionID, op.Detached, nil
}

// List projects the session's pending approvals, newest first. Each belongs to
// the owner's session. An approval past its expiry is not listed: it neither
// shows nor counts, and does not use up one of MaximumListed. (A card the page
// already shows turns "expired" by its own expires_at; the sweep posts the
// message that it expired.)
func (s *Service) List(ctx context.Context, owner, session string) ([]Item, error) {
	owned, err := s.chat.OwnsSession(ctx, owner, session)
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, ErrSessionNotFound
	}
	ops, err := s.operations.ListPendingDetached(ctx, owner, session,
		s.schema.PendingApprovals.MaximumListed, s.grants.ExpiryCutoff())
	if err != nil {
		return nil, err
	}
	items := make([]Item, 0, len(ops))
	if len(ops) > 0 {
		messages, err := s.chat.ListMessages(ctx, owner, session)
		if err != nil {
			return nil, err
		}
		for _, op := range ops {
			grant, err := s.grants.Grants.GetExecutionGrant(ctx, owner, op.GrantRequestID)
			if err != nil {
				return nil, err
			}
			if !generationtool.AgentGrantMatchesOperation(grant, op) || grant.Status != executiongrant.Pending ||
				s.grants.Expired(grant) {
				continue
			}
			prepared, err := s.gateway.GetPreparedInput(ctx, generation.OwnerID(owner), op.PreparedInputID)
			if err != nil {
				return nil, err
			}
			if prepared.InputHash != op.PreparedInputHash || prepared.SessionID != session {
				continue
			}
			items = append(items, s.item(ctx, owner, op, grant, prepared, messages))
		}
	}
	// A plan card lives beside the step cards (#103): it is the one card that
	// authorizes a chain of steps, so it must not disappear when no detached
	// operation happens to be listed. Expired plans are not listed; the sweep
	// posts their expiry message.
	pendingBudgets, err := s.grants.PendingBudgets(ctx, owner, session)
	if err != nil {
		return nil, err
	}
	for _, production := range pendingBudgets {
		items = append(items, s.planItem(production))
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	if maximum := s.schema.PendingApprovals.MaximumListed; maximum > 0 && len(items) > maximum {
		items = items[:maximum]
	}
	return items, nil
}

// planItem projects one pending production plan as the card the person
// decides. It carries the plan's steps and its limits per unit; the step
// quotes are the server's, never the Agent's.
func (s *Service) planItem(production budget.ProductionBudget) Item {
	plan := production.Plan
	return Item{
		Kind: ItemKindPlan, RequestID: production.ID, Status: StatusPending,
		Tool: s.planToolName(), Budgets: production.Limits, EstimatedTotals: plan.EstimatedTotals(),
		StepTotals: plan.StepTotals(), ContingencyTotals: plan.ContingencyTotals(),
		Plan: &plan, Inputs: []Input{},
		MessageID: production.MessageID, CreatedAt: production.CreatedAt,
		ExpiresAt: s.grants.PendingBudgetExpiry(production),
	}
}

// planToolName is the declared proposal tool's name. The plan card names the
// tool whose result proposed it, so renaming the tool in the Schema needs no
// code change (#103 review B4).
func (s *Service) planToolName() string {
	for _, tool := range s.schema.AgentTools {
		if tool.Execution.ImplementationKey == "plan.propose" {
			return tool.Name
		}
	}
	for _, tool := range s.schema.Tools {
		if tool.Execution.ImplementationKey == "plan.propose" {
			return tool.Name
		}
	}
	return ""
}

func (s *Service) item(ctx context.Context, owner string, op generationtool.Operation, grant executiongrant.Grant,
	prepared generation.PreparedInput, messages []chat.Message) Item {
	status := StatusPending
	if s.grants.Expired(grant) {
		status = StatusExpired
	}
	item := Item{
		NativeQuote: prepared.NativeQuote, ParameterAdjustments: prepared.ParameterAdjustments,
		ModelChoice: prepared.ModelChoice, SkillChoice: prepared.SkillChoice,
		RequestID: grant.RequestID, Status: status, Tool: op.ToolName,
		Capability: string(prepared.Capability), MessageID: op.AssistantMessageID,
		CreatedAt: grant.PendingSince(), ExpiresAt: s.grants.ExpiresAt(grant),
		RechargeTaskID: op.RechargeTaskID, Inputs: []Input{},
	}
	item.RechargeUnconfirmed = op.RechargeTaskID != "" && generationtool.ChargeUnconfirmed(ctx, s.gateway,
		generation.OwnerID(owner), generation.TaskID(op.RechargeTaskID))
	offering, offeringKnown := s.offering(prepared.Capability, op.OfferingID, op.OfferingRevision)
	if offeringKnown {
		item.Model = offering.ModelName
		if item.Model == "" {
			item.Model = offering.ModelID
		}
		item.Provider = offering.ProviderName
		item.ProviderID = offering.ProviderID
		item.ReferenceNote = s.referenceNote(ctx, op, prepared.Capability, offering)
		if note := generationtool.ReferenceViewsNote(s.tools[op.ToolName], offering, s.schema.ThreeView.Multiview,
			prepared.NormalizedInput, func(text string) string { return s.text(ctx, text) }); note != "" {
			item.ReferenceNote = note
			// A marked multiview step can also lose style pictures to the model's
			// limit (#1392). Only the note frozen at the submission names them.
			if op.ReferenceNote != "" && op.ReferenceCount < op.ReferenceTotal {
				item.ReferenceNote = op.ReferenceNote
			}
		}
		if name := maskParameter(offering); name != "" && preparedUsesParameter(prepared, name) {
			item.MaskNote = s.text(ctx, s.schema.Presentation.Messages.MaskApprovalNote)
		}
		if prepared.NativeQuote == nil {
			item.EstimatedCredits = offering.EstimateTotalCredits(prepared.NormalizedInput)
		}
		if extra := offering.ExtraCreditDetail(prepared.NormalizedInput); extra.Credits > 0 {
			item.ExtraCredits, item.ExtraLabel, item.ExtraItems = extra.Credits, extra.Label, extra.Items
			item.BaseCredits = item.EstimatedCredits - extra.Credits
		}
		var values map[string]json.RawMessage
		if json.Unmarshal(prepared.NormalizedInput, &values) == nil {
			for _, parameter := range offering.Parameters {
				if parameter.Semantic == generation.SemanticPrompt {
					_ = json.Unmarshal(values[parameter.Name], &item.Prompt)
				}
			}
		}
	}
	var views []string
	viewParameter := ""
	if offeringKnown {
		views, _ = generationtool.StepReferenceViews(op.ToolName, offering, s.schema.ThreeView.Multiview, prepared.NormalizedInput)
		for _, parameter := range offering.Parameters {
			if parameter.Semantic == generation.SemanticReferenceImage {
				viewParameter = parameter.Name
			}
		}
	}
	for _, asset := range prepared.Assets {
		input := Input{Parameter: asset.Parameter, Kind: InputAsset, Role: asset.Role, AssetID: string(asset.ID)}
		if asset.Parameter == viewParameter && asset.Index >= 0 && asset.Index < len(views) {
			// #752: a picture of an ordered step after the first has no view of
			// its own; it keeps View empty and is labelled as another view.
			input.View = views[asset.Index]
			input.ViewLabel = s.text(ctx, generationtool.ReferenceViewDisplayLabel(offering, s.schema.ThreeView.Multiview, input.View))
		}
		var attachment chat.Attachment
		var preview string
		var modelFound bool
		if offeringKnown && modelSourceParameter(offering, asset) {
			attachment, preview, modelFound = s.modelWithAssetID(ctx, owner, prepared.SessionID, messages, asset.ID)
		}
		if modelFound {
			// The exact frozen model belongs to this Task and its session handle (#324).
			input.Kind, input.Handle, input.TaskID, input.AssetID = InputTask, attachment.Handle, attachment.TaskID, preview
		} else if attachment, ok := sessionAttachment(messages, func(a chat.Attachment) bool {
			// A handle is shown only for the exact asset the session already knows.
			// The input copy stays the picture address: its TaskID is never mixed with
			// the attachment's TaskID, and a matching SHA is not an identity (#80).
			return !strings.HasPrefix(asset.MediaType, "model/") && a.Kind != chat.AttachmentKindModel && a.AssetID == string(asset.ID)
		}); ok {
			input.Handle = attachment.Handle
		}
		if input.Kind == InputAsset {
			input.MediaType = asset.MediaType
		}
		item.Inputs = append(item.Inputs, input)
	}
	for _, dependency := range prepared.Dependencies {
		input := Input{Parameter: dependency.Parameter, Kind: InputTask, TaskID: string(dependency.TaskID)}
		for _, output := range dependency.OutputAssets {
			if input.AssetID == "" || output.Role == "thumbnail" {
				input.AssetID, input.Role = string(output.ID), output.Role
			}
		}
		if attachment, ok := sessionAttachment(messages, func(a chat.Attachment) bool {
			return a.TaskID == string(dependency.TaskID)
		}); ok {
			input.Handle = attachment.Handle
		}
		item.Inputs = append(item.Inputs, input)
	}
	return item
}

// preparedUsesParameter reports whether the frozen input carries an asset of
// the named parameter.
func preparedUsesParameter(prepared generation.PreparedInput, parameter string) bool {
	for _, asset := range prepared.Assets {
		if asset.Parameter == parameter {
			return true
		}
	}
	return false
}

// maskParameter names the Offering's mask-semantic parameter, or "".
func maskParameter(offering generation.Offering) string {
	for _, parameter := range offering.Parameters {
		if parameter.Semantic == generation.SemanticMask {
			return parameter.Name
		}
	}
	return ""
}

// referenceNote says which pictures a step uses, in the locale ctx carries.
// An image-to-3D step reads the source fact frozen with its prepared input; an
// operation written before that fact was kept makes no source claim. Other
// steps keep the Offering's reference-limit note (#329 E).
func (s *Service) referenceNote(ctx context.Context, op generationtool.Operation,
	capability generation.Capability, offering generation.Offering) string {
	text := func(text string) string { return s.text(ctx, text) }
	if capability == generation.ImageTo3D {
		return generationtool.ReferenceSourceNote(s.tools[op.ToolName], offering,
			s.schema.ThreeView.ModelSourceNote, op.ReferenceSource, text)
	}
	return generationtool.ReferenceLimitNote(s.tools[op.ToolName], offering, op.ReferenceCount, op.ReferenceTotal, text)
}

func modelSourceParameter(offering generation.Offering, asset generation.PreparedInputAsset) bool {
	if !strings.HasPrefix(asset.MediaType, "model/") {
		return false
	}
	for _, parameter := range offering.Parameters {
		role, source := schemacontract.SourceParameterRole(parameter)
		if parameter.Name != asset.Parameter || !source || role != schemacontract.SemanticSourceAsset ||
			(parameter.Type != "asset" && parameter.Type != "asset-array") {
			continue
		}
		if len(parameter.MediaTypes) == 0 {
			if asset.MediaType == "model/gltf-binary" {
				for _, extension := range parameter.Extensions {
					if strings.EqualFold(strings.TrimPrefix(extension, "."), "glb") {
						return true
					}
				}
			}
			return false
		}
		for _, mediaType := range parameter.MediaTypes {
			if mediaType == asset.MediaType {
				return true
			}
		}
	}
	return false
}

// maximumContentMatches bounds how many model attachments one approval examines.
const maximumContentMatches = 24

// taskInSession accepts a model Task from the session itself or, in a branch,
// from an ancestor session (#186). Approval cards for a branch step must find
// the copied message attachment that names the ancestor model.
func (s *Service) taskInSession(ctx context.Context, owner, session string, task generation.Task) bool {
	if task.SessionID == session {
		return true
	}
	scope, ok := s.gateway.(generation.SessionTaskScope)
	if !ok {
		return false
	}
	allowed, err := scope.TaskInSession(ctx, generation.OwnerID(owner), session, task.ID)
	return err == nil && allowed
}

// modelWithAssetID names a model only when the frozen asset and its handle identify one Task.
func (s *Service) modelWithAssetID(ctx context.Context, owner, session string, messages []chat.Message, assetID generation.AssetID) (chat.Attachment, string, bool) {
	if assetID == "" {
		return chat.Attachment{}, "", false
	}
	looked := 0
	seen := map[string]generation.Task{}
	var match chat.Attachment
	var matchPreview string
	for index := len(messages) - 1; index >= 0; index-- {
		for _, attachment := range messages[index].Attachments {
			if attachment.TaskID == "" || attachment.Kind != chat.AttachmentKindModel {
				continue
			}
			if looked++; looked > maximumContentMatches {
				return chat.Attachment{}, "", false
			}
			task, ok := seen[attachment.TaskID]
			if !ok {
				var err error
				task, err = s.gateway.Get(ctx, generation.OwnerID(owner), generation.TaskID(attachment.TaskID))
				if err != nil || task.OwnerID != generation.OwnerID(owner) ||
					!s.taskInSession(ctx, owner, session, task) || string(task.ID) != attachment.TaskID {
					return chat.Attachment{}, "", false
				}
				seen[attachment.TaskID] = task
			}
			if task.State != generation.TaskSucceeded || attachment.AssetID != string(assetID) {
				continue
			}
			matched, preview := false, ""
			for _, asset := range task.Assets {
				if asset.Role == "thumbnail" {
					if preview == "" {
						preview = string(asset.ID)
					}
				} else if asset.Role == "model" && asset.ID == assetID {
					matched = true
				}
			}
			if matched {
				if match.TaskID != "" && match.TaskID != attachment.TaskID {
					return chat.Attachment{}, "", false
				}
				if match.TaskID == "" || (match.Handle == "" && attachment.Handle != "") {
					match, matchPreview = attachment, preview
				}
			}
		}
	}
	return match, matchPreview, match.TaskID != "" && match.Handle != ""
}

// sessionAttachment finds the latest attachment of the session that matches.
func sessionAttachment(messages []chat.Message, match func(chat.Attachment) bool) (chat.Attachment, bool) {
	for index := len(messages) - 1; index >= 0; index-- {
		for _, attachment := range messages[index].Attachments {
			if attachment.Handle != "" && match(attachment) {
				return attachment, true
			}
		}
	}
	return chat.Attachment{}, false
}

func (s *Service) offering(capability generation.Capability, id generation.OfferingID, revision string) (generation.Offering, bool) {
	for _, offering := range s.gateway.Offerings(capability) {
		if offering.ID == id && offering.Revision == revision {
			return offering, true
		}
	}
	return generation.Offering{}, false
}

// Decide applies a human decision to a detached approval of the owner. It
// reports handled=false, with no effect, when the request is not one: the
// caller then decides it the ordinary way. An approval is submitted exactly
// once however often or concurrently it is approved, and an expired one is
// refused with executiongrant.ErrExpired.
func (s *Service) Decide(ctx context.Context, principal executiongrant.Principal, requestID string,
	decision executiongrant.Decision) (Outcome, bool, error) {
	op, err := s.operations.LoadAgentOperationByGrant(ctx, principal.OwnerID, requestID)
	if errors.Is(err, generationtool.ErrOperationNotFound) {
		return Outcome{}, false, nil
	}
	if err != nil {
		return Outcome{}, false, err
	}
	if !op.Detached {
		return Outcome{}, false, nil
	}
	mutex := s.lock(requestID)
	mutex.Lock()
	defer mutex.Unlock()
	grant, err := s.grants.Grants.GetExecutionGrant(ctx, principal.OwnerID, requestID)
	if err != nil {
		return Outcome{}, true, err
	}
	if !generationtool.AgentGrantMatchesOperation(grant, op) {
		return Outcome{}, true, executiongrant.ErrConflict
	}
	if grant.Status == executiongrant.Pending {
		if err := s.checkUsable(ctx, op, decision); err != nil {
			return Outcome{}, true, err
		}
	}
	grant, err = s.grants.Decide(ctx, principal, requestID, decision)
	if err != nil {
		return Outcome{}, true, err
	}
	// The decision is durable from here on. A transient failure below is
	// finished by the background sweep, so it is not the caller's failure.
	outcome, _ := s.continueLocked(ctx, op)
	outcome.RequestID, outcome.Status = grant.RequestID, grant.Status
	if outcome.TaskID == "" {
		outcome.TaskID = grant.TaskID
	}
	return outcome, true, nil
}

// BudgetOutcome is what a production plan decision produced: the plan's new
// state and the deterministic message that reports it.
type BudgetOutcome struct {
	BudgetID  string
	State     string
	MessageID string
}

// BudgetMessageID is the deterministic ID of the message that reports a plan
// decision, so retrying the decision cannot post it twice.
func BudgetMessageID(budgetID string) string { return "pa_" + budgetID }

// DecideBudget applies the person's decision to a pending production plan of
// the owner's session (#103). Approval makes the plan active and closes the
// session's former active plan in the same transaction; denial makes it
// denied. The decision and the message that reports it are separate, so a
// transient post failure never undoes the decision.
func (s *Service) DecideBudget(ctx context.Context, principal executiongrant.Principal,
	sessionID, budgetID string, decision executiongrant.Decision) (BudgetOutcome, error) {
	if s.grants == nil || sessionID == "" || budgetID == "" ||
		principal.OwnerID == "" || principal.Source != executiongrant.HumanBrowser {
		return BudgetOutcome{}, executiongrant.ErrInvalid
	}
	owned, err := s.chat.OwnsSession(ctx, principal.OwnerID, sessionID)
	if err != nil {
		return BudgetOutcome{}, err
	}
	if !owned {
		return BudgetOutcome{}, ErrSessionNotFound
	}
	production, err := s.grants.GetBudget(ctx, principal.OwnerID, budgetID)
	if err != nil {
		return BudgetOutcome{}, err
	}
	if production.SessionID != sessionID {
		return BudgetOutcome{}, executiongrant.ErrConflict
	}
	decided, err := s.grants.DecideBudget(ctx, principal, budgetID, decision)
	if err != nil {
		return BudgetOutcome{}, err
	}
	ctx = s.budgetLocale(ctx, decided)
	content := s.budgetDecisionText(ctx, decided)
	messageID := BudgetMessageID(budgetID)
	if _, _, err := s.chat.PostAssistantMessage(ctx, principal.OwnerID, chat.Message{
		ID: messageID, SessionID: sessionID, Content: content,
	}); err != nil && !errors.Is(err, chat.ErrSessionNotFound) {
		return BudgetOutcome{BudgetID: budgetID, State: decided.State, MessageID: messageID},
			fmt.Errorf("%w: %w", ErrBudgetNoticeFailed, err)
	}
	return BudgetOutcome{BudgetID: budgetID, State: decided.State, MessageID: messageID}, nil
}

// Kinds of production plan notices posted by the sweep.
const (
	budgetNoticeExpired   = "expired"
	budgetNoticeExhausted = "exhausted"
)

// postBudgetNotice posts the one expired or exhausted notice of a plan. The ID
// is deterministic, so a repeated sweep never posts it twice.
func (s *Service) postBudgetNotice(ctx context.Context, production budget.ProductionBudget, kind string) error {
	messages := s.schema.ApprovalPolicy.Budget.Messages
	template := messages.Expired
	if kind == budgetNoticeExhausted {
		template = messages.Exhausted
	}
	if strings.TrimSpace(template) == "" {
		return nil
	}
	ctx = s.budgetLocale(ctx, production)
	format := s.budgetAmountFormat(ctx)
	content := strings.NewReplacer(
		"{title}", production.Plan.Title,
		"{limit}", format.List(production.Limits),
		"{remaining}", format.List(zeroAmounts(production.Limits)),
	).Replace(s.text(ctx, template))
	messageID := BudgetMessageID(production.ID) + ":" + kind
	if _, _, err := s.chat.PostAssistantMessage(ctx, production.OwnerID, chat.Message{
		ID: messageID, SessionID: production.SessionID, Content: content,
	}); err != nil && !errors.Is(err, chat.ErrSessionNotFound) {
		return err
	}
	return nil
}

// postBudgetNoticeAndMark posts the one notice of a plan and records that it
// was posted. Recording is what stops the sweep retrying it; a failed post
// leaves the plan unmarked so a later sweep tries again.
func (s *Service) postBudgetNoticeAndMark(ctx context.Context, production budget.ProductionBudget, kind string) error {
	if err := s.postBudgetNotice(ctx, production, kind); err != nil {
		return err
	}
	return s.grants.MarkProductionBudgetNoticeSent(ctx, production.OwnerID, production.ID)
}

// budgetDecisionText renders the Schema's approved or denied message with the
// plan's title, limits and remaining budget, each listed per unit.
func (s *Service) budgetDecisionText(ctx context.Context, production budget.ProductionBudget) string {
	messages := s.schema.ApprovalPolicy.Budget.Messages
	format := s.budgetAmountFormat(ctx)
	template := messages.Denied
	remaining := zeroAmounts(production.Limits)
	if production.State == budget.StateActive {
		template = messages.Approved
		remaining = production.Limits
		if summary, found, err := s.grants.BudgetSummary(ctx, production.OwnerID, production.SessionID); err == nil && found {
			remaining = make([]budget.Amount, 0, len(summary.Units))
			for _, unit := range summary.Units {
				remaining = append(remaining, unit.Amount(unit.Remaining))
			}
		}
	}
	return strings.NewReplacer(
		"{title}", production.Plan.Title,
		"{limit}", format.List(production.Limits),
		"{remaining}", format.List(remaining),
	).Replace(s.text(ctx, template))
}

// budgetAmountFormat renders plan amounts per unit with the Schema's label of
// the legacy bucket and separator between units (#120), in the reader's
// language.
func (s *Service) budgetAmountFormat(ctx context.Context) budget.AmountFormat {
	config := s.schema.ApprovalPolicy.Budget
	return budget.AmountFormat{LegacyLabel: s.text(ctx, config.LegacyUnitLabel), Separator: config.UnitSeparator}
}

// zeroAmounts is nothing left in each unit of the limits.
func zeroAmounts(limits []budget.Amount) []budget.Amount {
	result := make([]budget.Amount, 0, len(limits))
	for _, limit := range limits {
		result = append(result, budget.Amount{Unit: limit.Unit, UnitLabel: limit.UnitLabel})
	}
	return result
}

// checkUsable refuses a decision on an approval that can never run: its turn
// is gone, or (to approve) its Offering changed. A turn that was stopped after
// the card was detached does not matter: the card left the turn.
func (s *Service) checkUsable(ctx context.Context, op generationtool.Operation, decision executiongrant.Decision) error {
	if _, err := s.chat.TurnStopRequested(ctx, op.OwnerID, op.SessionID, op.AssistantMessageID); errors.Is(err, chat.ErrMessageNotFound) {
		return ErrUnavailable
	} else if err != nil {
		return err
	}
	if decision != executiongrant.Approve {
		return nil
	}
	prepared, err := s.gateway.GetPreparedInput(ctx, generation.OwnerID(op.OwnerID), op.PreparedInputID)
	if err != nil {
		return err
	}
	if _, ok := s.offering(prepared.Capability, op.OfferingID, op.OfferingRevision); !ok ||
		!s.gateway.OfferingAvailable(op.OfferingID) {
		return ErrUnavailable
	}
	return s.verifyHarnessPreparedSource(ctx, op, prepared)
}

func (s *Service) verifyHarnessPreparedSource(ctx context.Context, op generationtool.Operation, prepared generation.PreparedInput) error {
	if s.verifyPreparedSource == nil {
		if !op.Harness.IsZero() {
			return ErrUnavailable
		}
		return nil
	}
	return s.verifyPreparedSource(ctx, op, prepared)
}

// Continue drives one detached operation as far as its grant allows. It is
// idempotent and is what the background sweep calls.
func (s *Service) Continue(ctx context.Context, op generationtool.Operation) error {
	mutex := s.lock(op.GrantRequestID)
	mutex.Lock()
	defer mutex.Unlock()
	_, err := s.continueLocked(ctx, op)
	return err
}

func (s *Service) continueLocked(ctx context.Context, op generationtool.Operation) (Outcome, error) {
	var outcome Outcome
	stored, err := s.operations.LoadAgentOperationByGrant(ctx, op.OwnerID, op.GrantRequestID)
	if err != nil {
		return outcome, err
	}
	op = stored
	outcome.MessageID = ""
	if !op.Detached || op.Settled {
		return outcome, nil
	}
	grant, err := s.grants.Grants.GetExecutionGrant(ctx, op.OwnerID, op.GrantRequestID)
	if err != nil {
		return outcome, err
	}
	if !generationtool.AgentGrantMatchesOperation(grant, op) {
		return outcome, generationtool.ErrOperationConflict
	}
	switch grant.Status {
	case executiongrant.Denied:
		return s.settleDenied(ctx, op, grant)
	case executiongrant.Approved, executiongrant.Bound:
		return s.runApproved(ctx, op, grant)
	default:
		// Pending waits for a person; Claimed is being submitted right now.
		return outcome, nil
	}
}

// settleDenied posts the denial, or the cancellation when the system denied the
// grant because its turn was stopped before the card was handed over.
func (s *Service) settleDenied(ctx context.Context, op generationtool.Operation, grant executiongrant.Grant) (Outcome, error) {
	ctx = s.inTurnLocale(ctx, op)
	content := s.text(ctx, s.schema.PendingApprovals.Messages.Denied)
	switch {
	case grant.CancelledByStop():
		content = s.text(ctx, s.schema.PendingApprovals.Messages.Cancelled)
	case grant.ExpiredUndecided():
		// An expiry whose post failed after the grant was denied (#665).
		content = s.text(ctx, s.schema.PendingApprovals.Messages.Expired)
	default:
		if extra, ok := s.deniedExtraCredits(ctx, op); ok {
			content = extra
		}
	}
	return s.postAndSettle(ctx, op, content)
}

// deniedExtraCredits words the refusal of a step that also asked to spend extra
// credits: the step was not done and how to continue, in the Schema's own two
// sentences. The card already showed the amounts, so the message repeats none of
// them (#870). ok is false for a step with no extra credits, whose refusal keeps
// the plain message.
func (s *Service) deniedExtraCredits(ctx context.Context, op generationtool.Operation) (string, bool) {
	prepared, err := s.gateway.GetPreparedInput(ctx, generation.OwnerID(op.OwnerID), op.PreparedInputID)
	if err != nil {
		return "", false
	}
	offering, found := s.offering(prepared.Capability, op.OfferingID, op.OfferingRevision)
	if !found {
		return "", false
	}
	var template string
	if prepared.NativeQuote != nil {
		extra, e := prepared.NativeQuote.HasExtra()
		if e != nil || !extra {
			return "", false
		}
		template = s.schema.PendingApprovals.Messages.DeniedNativeExtra
	} else {
		if prepared.ExtraCredits <= 0 || offering.ExtraCreditDetail(prepared.NormalizedInput).Credits <= 0 {
			return "", false
		}
		template = s.schema.PendingApprovals.Messages.DeniedExtraCredits
	}
	if template == "" {
		return "", false
	}
	model := offering.ModelName
	if model == "" {
		model = offering.ModelID
	}
	return strings.NewReplacer("{model}", s.text(ctx, model)).Replace(s.text(ctx, template)), true
}

// settleExpired posts that the approval expired without a decision.
func (s *Service) settleExpired(ctx context.Context, op generationtool.Operation) (Outcome, error) {
	ctx = s.inTurnLocale(ctx, op)
	return s.postAndSettle(ctx, op, s.text(ctx, s.schema.PendingApprovals.Messages.Expired))
}

// settleOperation finalizes the operation and gives back the plan reservation
// of an approved grant that ended without a bound Task. The abandon is
// idempotent and does nothing for a denied, pending, bound or unbudgeted
// grant; without it a permanently rejected submit would hold the plan's
// credits forever (#103 review B2).
func (s *Service) settleOperation(ctx context.Context, op generationtool.Operation) error {
	if op.GrantRequestID != "" {
		if err := s.grants.AbandonBudgetReservation(ctx, op.OwnerID, op.GrantRequestID); err != nil {
			return err
		}
	}
	return s.operations.SettleAgentOperation(ctx, op)
}

// postAndSettle posts the one message that reports a request (a fixed ID makes
// a second post a no-op) and marks the operation settled.
func (s *Service) postAndSettle(ctx context.Context, op generationtool.Operation, content string) (Outcome, error) {
	messageID := MessageID(op.GrantRequestID)
	if _, _, err := s.chat.PostAssistantMessage(ctx, op.OwnerID, chat.Message{
		ID: messageID, SessionID: op.SessionID, Content: content,
	}); err != nil && !errors.Is(err, chat.ErrSessionNotFound) {
		return Outcome{}, err
	}
	if err := s.settleOperation(ctx, op); err != nil {
		return Outcome{}, err
	}
	return Outcome{MessageID: messageID}, nil
}

func (s *Service) runApproved(ctx context.Context, op generationtool.Operation, grant executiongrant.Grant) (Outcome, error) {
	taskID := generation.TaskID(grant.TaskID)
	if grant.Status == executiongrant.Approved {
		prepared, err := s.gateway.GetPreparedInput(ctx, generation.OwnerID(op.OwnerID), op.PreparedInputID)
		if err != nil {
			if permanentSubmitFailure(err) {
				return s.settleSubmitFailed(ctx, op)
			}
			return Outcome{}, err
		}
		if err = s.verifyHarnessPreparedSource(ctx, op, prepared); err != nil {
			if errors.Is(err, harness.ErrStale) || errors.Is(err, generationtool.ErrOperationConflict) || errors.Is(err, ErrUnavailable) {
				return s.postAndSettle(ctx, op, s.text(s.inTurnLocale(ctx, op), s.schema.Harness.ChangedMessage))
			}
			return Outcome{}, err
		}
		accepted, err := s.gateway.SubmitPrepared(context.WithoutCancel(ctx), generation.SubmitPreparedCommand{
			OwnerID: generation.OwnerID(op.OwnerID), SessionID: op.SessionID,
			PreparedInputID: op.PreparedInputID, IdempotencyKey: op.IdempotencyKey,
			OperationID: op.OperationID, AuthorizationRef: op.GrantRequestID, Harness: op.Harness,
		})
		if err != nil {
			// A paused production list refuses the new Task without consuming
			// the approval (#328 §2.5.5): the grant, the frozen input and the
			// card stay, and the next sweep retries this same submit after the
			// run resumes.
			if errors.Is(err, generation.ErrSubmissionBlocked) {
				return Outcome{}, err
			}
			if errors.Is(err, harness.ErrStale) {
				return s.postAndSettle(ctx, op, s.text(s.inTurnLocale(ctx, op), s.schema.Harness.ChangedMessage))
			}
			if permanentSubmitFailure(err) {
				return s.settleSubmitFailed(ctx, op)
			}
			return Outcome{}, err
		}
		taskID = accepted.TaskID
	}
	task, err := s.gateway.Get(ctx, generation.OwnerID(op.OwnerID), taskID)
	if err != nil {
		return Outcome{TaskID: string(taskID)}, err
	}
	if task.OwnerID != generation.OwnerID(op.OwnerID) || task.SessionID != op.SessionID || task.ID != taskID {
		return Outcome{TaskID: string(taskID)}, generationtool.ErrOperationConflict
	}
	// The step is really accepted now (a fresh submit above, or a bound grant
	// the sweep is finishing). Count its correction before the outcome is
	// posted; the callback's per-operation idempotency makes the retries of an
	// unsettled operation harmless.
	s.countProcessingCorrection(ctx, op)
	return s.report(ctx, op, task)
}

// countProcessingCorrection reports a paid processing step to the owner's
// self-check record. Evidence bookkeeping never blocks the paid result: an
// unreadable record only leaves the correction uncounted, like the tool-side
// path.
func (s *Service) countProcessingCorrection(ctx context.Context, op generationtool.Operation) {
	if s.processingCorrection == nil || op.CorrectionTaskID == "" {
		return
	}
	// The Task is already accepted; a cancelled request context must not
	// discard its evidence.
	_ = s.processingCorrection(context.WithoutCancel(ctx), op)
}

// permanentSubmitFailure tells a submit error that no later attempt can
// fix from one that a later sweep may: the frozen input is gone, invalid or
// no longer matches the catalog, the Offering is gone, or the grant can no
// longer be claimed (its turn was stopped). A kernel conflict is permanent
// too, since it means the frozen input, the Schema or the input assets
// changed under the approval; only the repository's own concurrent-update
// conflict and an overlapping active conversion (#330) are retries. The
// conversion refusal wrote no Task and claimed no grant, so the approval can
// stay pending until the other run ends.
func permanentSubmitFailure(err error) bool {
	if errors.Is(err, generation.ErrSubmissionBlocked) {
		// A paused list refuses new Tasks; resuming makes the same submit
		// admissible again, so the approval must never be settled as failed.
		return false
	}
	if errors.Is(err, generation.ErrConversionInProgress) {
		return false
	}
	for _, code := range []generation.ErrorCode{
		generation.ErrInvalidCapability, generation.ErrInvalidInput,
		generation.ErrUnknownOffering, generation.ErrNoOffering,
		generation.ErrNotFound, generation.ErrForbidden,
	} {
		if generation.IsCode(err, code) {
			return true
		}
	}
	if generation.IsCode(err, generation.ErrConflict) && !errors.Is(err, generation.RepositoryConflict) {
		return true
	}
	return errors.Is(err, executiongrant.ErrState) || errors.Is(err, executiongrant.ErrConflict)
}

func (s *Service) settleSubmitFailed(ctx context.Context, op generationtool.Operation) (Outcome, error) {
	ctx = s.inTurnLocale(ctx, op)
	return s.postAndSettle(ctx, op, s.text(ctx, s.schema.PendingApprovals.Messages.SubmitFailed))
}

// report posts (once) and finalizes (once the task is terminal) the message
// that carries the task's handle and result.
func (s *Service) report(ctx context.Context, op generationtool.Operation, task generation.Task) (Outcome, error) {
	messageID := MessageID(op.GrantRequestID)
	outcome := Outcome{TaskID: string(task.ID), MessageID: messageID}
	messages, err := s.chat.ListMessages(ctx, op.OwnerID, op.SessionID)
	if errors.Is(err, chat.ErrSessionNotFound) {
		// The session is gone; nothing is left to report into.
		return outcome, s.settleOperation(ctx, op)
	}
	if err != nil {
		return outcome, err
	}
	tool := s.tools[op.ToolName]
	ctx = s.inTurnLocale(ctx, op)
	model := s.text(ctx, task.Offering.ModelName)
	if model == "" {
		model = task.Offering.ModelID
	}
	posted, exists := chat.Message{}, false
	for _, message := range messages {
		if message.ID == messageID {
			posted, exists = message, true
		}
	}
	if !exists {
		posted, _, err = s.chat.PostAssistantMessage(ctx, op.OwnerID, chat.Message{
			ID: messageID, SessionID: op.SessionID,
			Content: strings.NewReplacer("{model}", model).Replace(s.text(ctx, s.schema.PendingApprovals.Messages.Started)),
			ToolCalls: []chat.ToolCall{{
				ID: op.CallID, Name: op.ToolName, Arguments: originalArguments(messages, op),
				TaskID: string(task.ID), NativeQuote: task.NativeQuote, EstimatedCredits: legacyTaskCredits(task),
				ApprovalSource: approvalSourceHuman,
			}},
		})
		if err != nil {
			if errors.Is(err, chat.ErrSessionNotFound) {
				return outcome, s.settleOperation(ctx, op)
			}
			return outcome, err
		}
	}
	switch task.State {
	case generation.TaskSucceeded:
		posted.Content = strings.NewReplacer("{model}", model).Replace(s.text(ctx, s.schema.PendingApprovals.Messages.Succeeded))
		// The conversation keeps which pictures the model really used (#329 E),
		// in the current Schema text when the Offering is still listed: a task
		// frozen before the text changed says it as the card did (#329 note 99647).
		noteOffering := task.Offering
		if current, ok := s.offering(task.Offering.Capability, op.OfferingID, op.OfferingRevision); ok {
			noteOffering.ExecutionMessages = current.ExecutionMessages
		}
		capability := tool.Capability
		if frozen, err := s.gateway.GetPreparedInput(ctx, generation.OwnerID(op.OwnerID), op.PreparedInputID); err == nil &&
			frozen.SessionID == op.SessionID && frozen.InputHash == op.PreparedInputHash {
			capability = frozen.Capability
		}
		if note, template := s.referenceNote(ctx, op, capability, noteOffering), s.schema.PendingApprovals.Messages.SucceededWithNote; note != "" && template != "" {
			posted.Content = strings.NewReplacer("{model}", model, "{note}", note).Replace(s.text(ctx, template))
		}
		posted.Content = s.withSourceModel(ctx, op, task, messages, posted.Content)
		posted.ImageURLs = generationtool.ResultAssetURLs(s.schema, tool, task)
		modelTasks := map[string]bool{}
		if tool.ResultAttachmentKind == chat.AttachmentKindModel {
			modelTasks[string(task.ID)] = true
		}
		s.chat.AttachResults(ctx, op.OwnerID, &posted, modelTasks)
	case generation.TaskFailed, generation.TaskCanceled:
		posted.Content = s.failureText(ctx, task)
	default:
		return outcome, nil
	}
	if err := s.chat.UpdateMessage(ctx, op.OwnerID, posted); err != nil && !errors.Is(err, chat.ErrMessageNotFound) {
		return outcome, err
	}
	return outcome, s.settleOperation(ctx, op)
}

// withSourceModel adds the 3D model a processing step ran on to its finished
// text (#1462), read from the operation frozen with the step and named as the
// conversation does. A model without a handle here leaves the text as it is.
func (s *Service) withSourceModel(ctx context.Context, op generationtool.Operation, task generation.Task, messages []chat.Message, content string) string {
	texts := s.schema.PendingApprovals.Messages
	if texts.SourceModel == "" || op.CorrectionTaskID == "" {
		return content
	}
	attachment, ok := sessionAttachment(messages, func(a chat.Attachment) bool {
		return a.Kind == chat.AttachmentKindModel && a.TaskID == op.CorrectionTaskID
	})
	if !ok {
		return content
	}
	source := attachment.Handle
	// One part of a split model is not the whole of it (#1466); a source that
	// cannot be read keeps the model's handle and never blocks the result.
	if model, err := s.gateway.Get(ctx, generation.OwnerID(op.OwnerID), generation.TaskID(op.CorrectionTaskID)); err == nil {
		source = generationtool.SourceHandle(source, task, model)
	}
	if template := s.schema.Context.ModelVersionTemplate; s.modelVersions != nil && template != "" && texts.SourceVersion != "" {
		// An unreadable version never blocks the paid result.
		versions, err := s.modelVersions(ctx, generation.OwnerID(op.OwnerID), op.SessionID)
		if version := versions[generation.TaskID(op.CorrectionTaskID)]; err == nil && version > 0 {
			source = strings.NewReplacer("{handle}", source, "{version}", strings.ReplaceAll(template, "{version}", strconv.Itoa(version))).
				Replace(s.text(ctx, texts.SourceVersion))
		}
	}
	return strings.NewReplacer("{result}", content, "{source}", source).Replace(s.text(ctx, texts.SourceModel))
}

// failureText is what the person reads when an approved step's Task failed
// (#1285), in the turn's locale.
func (s *Service) failureText(ctx context.Context, task generation.Task) string {
	locale := catalog.LocaleFrom(ctx)
	if defaultLocaleRequested(ctx) {
		locale = ""
	}
	return generationtool.PublicTaskFailureText(s.schema, s.providerNames[task.Offering.AdapterKey], task,
		func(key string) string { return s.texts.Message(locale, key) },
		func(text string) string { return s.text(ctx, text) })
}

// originalArguments recovers the arguments of the tool call that asked for the
// approval, from the turn's own message. A message that is gone yields "{}".
func originalArguments(messages []chat.Message, op generationtool.Operation) []byte {
	for _, message := range messages {
		if message.ID != op.AssistantMessageID {
			continue
		}
		for _, call := range message.ToolCalls {
			if call.ID == op.CallID && len(call.Arguments) > 0 {
				return call.Arguments
			}
		}
	}
	return []byte("{}")
}

// Sweep finishes one batch of work per kind and returns how many approvals it
// settled:
//   - ended Tasks of a production plan: it marks their reservations charged or
//     released and posts the plan's one exhausted notice (#103);
//   - pending plans past their expiry: it refuses them and posts that they
//     expired;
//   - decided but unsettled operations: it submits an approval whose submit
//     never ran, posts denials, and finalizes the message of a finished task;
//   - waiting operations past their expiry: it posts that they expired;
//   - never-detached operations whose turn was stopped: it denies their grant
//     as the system and posts the cancellation;
//   - three-view cards whose turn was stopped, has ended or is gone, or that
//     expired: it denies their grant as the system. It posts nothing and
//     touches neither the step nor any Task: the card was never an operation,
//     and the person restarts the view from the panel (#765).
func (s *Service) Sweep(ctx context.Context) (int, error) {
	batch := s.schema.PendingApprovals.MonitorBatchSize
	var failures []error
	settled := 0
	exhausted, err := s.grants.SettleBudgets(ctx)
	if err != nil {
		failures = append(failures, err)
	}
	failedNotices := map[string]bool{}
	for _, production := range exhausted {
		if err := s.postBudgetNoticeAndMark(ctx, production, budgetNoticeExhausted); err != nil {
			failures = append(failures, err)
			failedNotices[production.ID] = true
			continue
		}
		settled++
	}
	expiredPlans, err := s.grants.ExpireBudgets(ctx, s.grants.ExpiryCutoff())
	if err != nil {
		failures = append(failures, err)
	}
	for _, production := range expiredPlans {
		if ctx.Err() != nil {
			break
		}
		if err := s.postBudgetNoticeAndMark(ctx, production, budgetNoticeExpired); err != nil {
			failures = append(failures, err)
			failedNotices[production.ID] = true
			continue
		}
		settled++
	}
	// The state transition commits before the notice is posted. A plan whose
	// post failed (or whose process stopped before posting) keeps no notice
	// date and is retried here until the deterministic message is stored
	// (#103 review B3). This sweep already tried the plans above once.
	if pending, err := s.grants.ProductionBudgetsAwaitingNotice(ctx, batch); err != nil {
		failures = append(failures, err)
	} else {
		for _, production := range pending {
			if ctx.Err() != nil {
				break
			}
			if failedNotices[production.ID] {
				continue
			}
			kind := budgetNoticeExhausted
			if production.State == budget.StateDenied {
				kind = budgetNoticeExpired
			}
			if err := s.postBudgetNoticeAndMark(ctx, production, kind); err != nil {
				failures = append(failures, err)
				continue
			}
			settled++
		}
	}
	run := func(list func(int64, int) ([]generationtool.Operation, error), cursor *int64,
		handle func(generationtool.Operation) error) {
		ops, err := list(*cursor, batch)
		if err != nil {
			failures = append(failures, err)
			return
		}
		if len(ops) < batch {
			*cursor = 0
		} else {
			*cursor = ops[len(ops)-1].Seq
		}
		for _, op := range ops {
			if ctx.Err() != nil {
				return
			}
			if err := handle(op); err != nil {
				failures = append(failures, err)
				continue
			}
			if after, err := s.operations.LoadAgentOperationByGrant(ctx, op.OwnerID, op.GrantRequestID); err == nil && after.Settled {
				settled++
			}
		}
	}
	run(func(after int64, limit int) ([]generationtool.Operation, error) {
		return s.operations.ListUnsettledDetached(ctx, after, limit)
	}, &s.cursor, func(op generationtool.Operation) error { return s.Continue(ctx, op) })
	run(func(after int64, limit int) ([]generationtool.Operation, error) {
		return s.operations.ListWaitingDetached(ctx, after, limit)
	}, &s.waitingCursor, func(op generationtool.Operation) error { return s.expire(ctx, op) })
	run(func(after int64, limit int) ([]generationtool.Operation, error) {
		return s.operations.ListStoppedUndetached(ctx, after, limit)
	}, &s.stoppedCursor, func(op generationtool.Operation) error { return s.cancelStopped(ctx, op) })
	ended, err := s.endUnansweredSkillGrants(ctx, batch)
	if err != nil {
		failures = append(failures, err)
	}
	settled += ended
	return settled, errors.Join(failures...)
}

// endUnansweredSkillGrants denies one batch of three-view cards nobody can
// answer: a stopped trigger turn (executiongrant.StoppedActor), an ended or
// missing one (executiongrant.TurnEndedActor) or an expired card
// (executiongrant.ExpiredActor). Only a pending grant is
// ever changed, and by one conditional statement, so a decision that committed
// first wins. It returns how many cards it ended.
func (s *Service) endUnansweredSkillGrants(ctx context.Context, batch int) (int, error) {
	endedStates := s.chat.TurnTerminalStates()
	grants, err := s.operations.ListUnansweredSkillGrants(ctx, s.skillGrantCursor, batch, endedStates, s.grants.ExpiryCutoff())
	if err != nil {
		return 0, err
	}
	if len(grants) < batch {
		s.skillGrantCursor = ""
	} else {
		s.skillGrantCursor = grants[len(grants)-1].RequestID
	}
	var failures []error
	ended := 0
	for _, grant := range grants {
		if ctx.Err() != nil {
			break
		}
		done, err := s.endSkillGrant(ctx, grant, endedStates)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if done {
			ended++
		}
	}
	return ended, errors.Join(failures...)
}

func (s *Service) endSkillGrant(ctx context.Context, grant executiongrant.Grant, endedStates []string) (bool, error) {
	mutex := s.lock(grant.RequestID)
	mutex.Lock()
	defer mutex.Unlock()
	cancelled, err := s.operations.CancelUnansweredSkillGrant(ctx, grant, endedStates)
	if err != nil || cancelled {
		return cancelled, err
	}
	// The turn can still answer it: the listing returned it because it expired.
	if !s.grants.Expired(grant) {
		return false, nil
	}
	after, err := s.grants.ExpirePending(ctx, grant)
	if err != nil {
		return false, err
	}
	expired := after.ExpiredUndecided()
	if expired && s.resumeConsentWait != nil {
		// The turn that waits for this card reads the denial now (#906).
		s.resumeConsentWait(after.OwnerID, after.SessionID)
	}
	return expired, nil
}

// expire posts the expiry of a waiting approval that nobody decided in time. A
// decision that committed first wins: the approval is then finished by the
// ordinary path.
func (s *Service) expire(ctx context.Context, op generationtool.Operation) error {
	mutex := s.lock(op.GrantRequestID)
	mutex.Lock()
	defer mutex.Unlock()
	stored, err := s.operations.LoadAgentOperationByGrant(ctx, op.OwnerID, op.GrantRequestID)
	if err != nil || !stored.Detached || stored.Settled {
		return err
	}
	grant, err := s.grants.Grants.GetExecutionGrant(ctx, stored.OwnerID, stored.GrantRequestID)
	if err != nil {
		return err
	}
	if !generationtool.AgentGrantMatchesOperation(grant, stored) {
		return generationtool.ErrOperationConflict
	}
	if !s.grants.Expired(grant) {
		return nil
	}
	// The grant is denied as expired before the card is settled, so it does not
	// stay pending behind a card that says it can no longer be approved (#665).
	// A decision that committed first comes back unchanged and is finished by
	// the ordinary path.
	grant, err = s.grants.ExpirePending(ctx, grant)
	if err != nil {
		return err
	}
	if grant.Status != executiongrant.Pending && !grant.ExpiredUndecided() {
		_, err = s.continueLocked(ctx, stored)
		return err
	}
	_, err = s.settleExpired(ctx, stored)
	return err
}

// cancelStopped ends an approval whose turn was stopped before it was detached:
// nothing can approve it any more. The grant is denied as the system and the
// cancellation is posted.
func (s *Service) cancelStopped(ctx context.Context, op generationtool.Operation) error {
	mutex := s.lock(op.GrantRequestID)
	mutex.Lock()
	defer mutex.Unlock()
	cancelled, err := s.operations.CancelStoppedAgentOperation(ctx, op)
	if err != nil || !cancelled {
		return err
	}
	_, err = s.continueLocked(ctx, op)
	return err
}

// Run sweeps until the context ends. A failed sweep is retried at the next
// tick; the durable state makes every step repeatable.
func (s *Service) Run(ctx context.Context, onError func(error)) error {
	interval := time.Duration(s.schema.PendingApprovals.MonitorIntervalMilliseconds) * time.Millisecond
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := s.Sweep(ctx); err != nil && ctx.Err() == nil && onError != nil {
				onError(err)
			}
		}
	}
}
