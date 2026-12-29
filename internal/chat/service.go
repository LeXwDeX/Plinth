package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agentscope"
	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

var (
	ErrSessionNotFound = errors.New("chat: session not found")
	ErrMessageNotFound = errors.New("chat: message not found")
	ErrEmptyTitle      = errors.New("chat: empty title")
	ErrEmptyMessage    = errors.New("chat: empty message")
	// ErrInvalidInputSource rejects an input source the Schema does not declare;
	// ErrCanvasSourceMissing a canvas turn without a verified snapshot (#266).
	ErrInvalidInputSource = errors.New("chat: invalid input source")
	// ErrInvalidMultiview rejects a multiview request without a model, without
	// any view, with more than four or repeated views (#65), or with fewer views
	// than its model's Offering takes (#752: the wired views check).
	ErrInvalidMultiview = errors.New("chat: invalid multiview request")
	// ErrMultiviewModelUnavailable rejects a multiview request whose model is
	// not an enabled, runtime-available Offering that takes several views of
	// one object; the turn does not start (#373).
	ErrMultiviewModelUnavailable = errors.New("chat: multiview model unavailable")
	ErrCanvasSourceMissing       = errors.New("chat: canvas input source without a snapshot")
	// ErrSelectionMaskWithoutCanvas rejects a selection mask on a turn that is
	// not a canvas turn or whose snapshots did not verify; ErrSelectionMaskInvalid
	// a mask asset that cannot be read or is not owned; ErrSelectionMaskSizeMismatch
	// one whose size differs from the artboard snapshot (#244);
	// ErrSelectionMaskFormatMismatch one whose artboard snapshot is not of the
	// mask's format, PNG (#583). A mask never degrades into a whole-image
	// redraw and is never converted.
	ErrSelectionMaskWithoutCanvas  = errors.New("chat: selection mask without a canvas snapshot")
	ErrSelectionMaskInvalid        = errors.New("chat: selection mask invalid")
	ErrSelectionMaskSizeMismatch   = errors.New("chat: selection mask size mismatch")
	ErrSelectionMaskFormatMismatch = errors.New("chat: selection mask format mismatch")
	ErrTurnActive                  = errors.New("chat: turn already active")
	ErrStreamNotFound              = errors.New("chat: stream not found")
	ErrInvalidSessionPage          = errors.New("chat: invalid session page query")
	ErrInvalidMessagePage          = errors.New("chat: invalid message page query")
	ErrTurnCheckpointConflict      = errors.New("chat: turn checkpoint conflict")
	// ErrTurnStateChanged refuses a state write whose turn is no longer in
	// one of the states the write expects (#665): a finished turn is never
	// set running again.
	ErrTurnStateChanged    = errors.New("chat: turn state changed")
	ErrInvalidApprovalMode = errors.New("chat: invalid approval mode")
	ErrInvalidAgentScope   = errors.New("chat: invalid agent scope")
	// ErrNotLastTurn refuses a last-turn replacement (#645) whose messages
	// are not exactly the session's last turn: the page is out of date.
	ErrNotLastTurn = errors.New("chat: messages are not the session's last turn")
	// ErrItemSessionApprovalMode refuses an approval-mode write to an
	// asset-list item sub-session (#328): its mode is derived from the list
	// workflow, not chosen by a person.
	ErrItemSessionApprovalMode = errors.New("chat: an asset-list item session derives its approval mode")
	// ErrMCPSessionApprovalMode refuses an approval-mode write to an external
	// MCP asset session (#332, #330): its mode is derived from the step policy,
	// not chosen by a person.
	ErrMCPSessionApprovalMode = errors.New("chat: an external MCP asset session derives its approval mode")
	// ErrProjectNotFound reports an unknown or foreign project. The HTTP
	// boundary answers the same 404 as a missing project (#240).
	ErrProjectNotFound = errors.New("chat: project not found")
	// ErrSessionDeletionBlocked reports a session that cannot be deleted now
	// because a SkillRun of it has work in flight: a human grant waiting for
	// its decision, or a Task that has not ended. The person can wait, cancel
	// or decide, and delete again. Nothing was stopped or deleted (#384); the
	// HTTP boundary answers 409 with the Schema text.
	ErrSessionDeletionBlocked = errors.New("chat: session has work in flight that keeps it from being deleted")
	// ErrSelectionMaskNoModel rejects a turn whose frozen selection mask no
	// enabled, runtime-available image Offering can bind; the turn does not
	// start instead of failing at the tool (#244, #380 step 2).
	ErrSelectionMaskNoModel = errors.New("chat: selection mask without a mask-capable model")
)

// ProjectSource is the narrow port the chat service uses to attribute a
// session to an owner project (#240). A foreign project reports false; Context
// returns the frozen project snapshot for one owner project and
// ErrProjectNotFound for a missing or foreign one.
type ProjectSource interface {
	Exists(ctx context.Context, ownerID, projectID string) (bool, error)
	Context(ctx context.Context, ownerID, projectID string) (ProjectContext, error)
}

type Repository interface {
	ListSessions(context.Context, string) ([]Session, error)
	ListSessionsPage(context.Context, string, SessionListQuery) (SessionPage, error)
	CreateSession(context.Context, Session) (Session, error)
	RenameSession(
		context.Context,
		string,
		string,
		string,
		time.Time,
	) (Session, bool, error)
	DeleteSession(context.Context, string, string) (bool, error)
	Session(context.Context, string, string) (Session, bool, error)
	// ApplyAutoTitle sets the title only while it is still pending and
	// reports whether it did. It is one conditional write, so a rename
	// racing the summary wins.
	ApplyAutoTitle(ctx context.Context, owner, session, title string) (bool, error)
	OwnsSession(context.Context, string, string) (bool, error)
	// SetSessionApprovalMode changes only the mode of the owner's session and
	// reports whether the session exists. It does not touch updated_at.
	SetSessionApprovalMode(ctx context.Context, owner, session, mode string) (Session, bool, error)
	// SetSessionAgentScope changes only the Agent scope of the owner's session
	// and reports whether the session exists. It does not touch updated_at.
	// SessionAgentScope reads it (found is false for a missing or foreign
	// session).
	SetSessionAgentScope(ctx context.Context, owner, session, scope string) (Session, bool, error)
	SessionAgentScope(ctx context.Context, owner, session string) (string, bool, error)
	// SessionNotes and SetSessionNotes read and replace the session's settings
	// summary. Both are scoped to the owner; found is false for a missing or
	// foreign session. Writing does not touch updated_at.
	SessionNotes(ctx context.Context, owner, session string) (string, bool, error)
	SetSessionNotes(ctx context.Context, owner, session, notes string) (bool, error)
	// StyleLock and SetStyleLock read and replace the owner's session-level
	// style lock. References are stored in request order.
	StyleLock(ctx context.Context, owner, session string) (StyleLock, bool, error)
	SetStyleLock(ctx context.Context, owner, session string, lock StyleLock) (bool, error)
	// SetSessionProject assigns (or clears, with an empty project) the
	// owner's project on the session (#240). It does not touch updated_at.
	SetSessionProject(ctx context.Context, owner, session, projectID string) (Session, bool, error)
	// SessionProject reads the owner's session project ID (#240). found is
	// false for a missing or foreign session.
	SessionProject(ctx context.Context, owner, session string) (string, bool, error)
	// VisualAnchors and SetVisualAnchors read and replace the owner's session
	// visual anchors (#250). A missing or foreign session reports found=false.
	// Writing does not touch updated_at.
	VisualAnchors(ctx context.Context, owner, session string) ([]VisualAnchor, bool, error)
	SetVisualAnchors(ctx context.Context, owner, session string, anchors []VisualAnchor) (bool, error)
	// ListPreferences reads the active preference records of the owner's
	// session, newest first (#241). found is false for a missing or foreign
	// session. PutPreference inserts a record, replacing the same object's
	// previous active record in one transaction; UpdatePreference edits one
	// record and DeletePreference hides it (active=0). Every method is scoped
	// to both owner and session.
	ListPreferences(ctx context.Context, owner, session string) ([]Preference, bool, error)
	PutPreference(ctx context.Context, owner, session string, preference Preference) (Preference, bool, error)
	UpdatePreference(ctx context.Context, owner, session, preferenceID string, edit PreferenceEdit) (Preference, bool, error)
	DeletePreference(ctx context.Context, owner, session, preferenceID string) (bool, error)
	// SessionBrief and ReplaceSessionBrief read and conditionally replace the
	// session's structured production brief (#103). Both are scoped to the
	// owner; found is false for a missing or foreign session. Writing does not
	// touch updated_at.
	SessionBrief(ctx context.Context, owner, session string) (ProductionBrief, bool, error)
	// ReplaceSessionBrief writes next only when the stored brief still equals
	// expected, so two writers cannot silently drop each other's update
	// (#103 review C5). found is false for a missing or foreign session;
	// conflict is true when the stored brief changed since it was read.
	ReplaceSessionBrief(ctx context.Context, owner, session string, expected, next ProductionBrief) (found bool, conflict bool, err error)
	// SessionExplicitModel3D and SetSessionExplicitModel3D read and replace the
	// 3D model the person explicitly picked in the session (#103). An empty
	// model clears the pick. Both are owner scoped; writing does not touch
	// updated_at.
	SessionExplicitModel3D(ctx context.Context, owner, session string) (string, bool, error)
	SetSessionExplicitModel3D(ctx context.Context, owner, session, model string) (bool, error)
	// SessionExplicitModelImage and SetSessionExplicitModelImage read and
	// replace the 2D model the person explicitly picked in the session (#239).
	// An empty model clears the pick; both are owner scoped and writing does
	// not touch updated_at.
	SessionExplicitModelImage(ctx context.Context, owner, session string) (string, bool, error)
	SetSessionExplicitModelImage(ctx context.Context, owner, session, model string) (bool, error)
	// SessionPick and SetSessionPick read and replace the candidate the user
	// picked as the session's current object (platform IDs only; a zero
	// Attachment clears it). Both are scoped to the owner; found is false for a
	// missing or foreign session. Writing does not touch updated_at.
	SessionPick(ctx context.Context, owner, session string) (Attachment, bool, error)
	SetSessionPick(ctx context.Context, owner, session string, pick Attachment) (bool, error)
	ListMessages(context.Context, string, string) ([]Message, error)
	// ListMessagesPage reads one page of the owner's session, newest first by
	// the same order as ListMessages, returned oldest first.
	ListMessagesPage(context.Context, string, string, MessageListQuery) (MessagePage, error)
	// StartTurn writes the turn, its two messages, its first event and the
	// session's stream in one transaction. When the turn carries a Key it is
	// written there too (#665); a key that already names a live record of the
	// session writes nothing and returns *TurnKeyTakenError, and records that
	// have expired are removed.
	StartTurn(
		context.Context,
		string,
		Message,
		Message,
		Event,
		Stream,
		Turn,
	) (Message, Event, error)
	// TurnKey reads the owner's record of key in the session (#665). A record
	// expired at now, or one of another owner or session, is not found.
	TurnKey(ctx context.Context, owner, session, key string, now time.Time) (TurnKey, bool, error)
	// ReleaseTurnKey removes the owner's record of key in the session when it
	// names assistantMessageID; otherwise it does nothing.
	ReleaseTurnKey(ctx context.Context, owner, session, key, assistantMessageID string) error
	DeleteMessage(
		context.Context,
		string,
		string,
		string,
	) (bool, bool, error)
	UpdateMessage(
		context.Context,
		string,
		Message,
		time.Time,
	) (bool, error)
	// InsertMessageIfAbsent adds a message outside a turn, scoped to the
	// owner's session. A message with the same ID in that session is left
	// untouched and reported as not created, so a retried post is harmless.
	InsertMessageIfAbsent(ctx context.Context, ownerID string, message Message, at time.Time) (bool, error)
	AppendEvent(context.Context, Event) (Event, error)
	ListEvents(
		context.Context,
		string,
		string,
		int64,
	) ([]Event, bool, error)
	ReadStream(
		context.Context,
		string,
		string,
		int64,
		time.Time,
	) (Stream, []Event, bool, bool, error)
	FinishStream(context.Context, string, string, string, time.Time) error
	// FinishTurnStream ends the turn and its stream and appends the done event
	// in one transaction (#1092). The stream is finished and the event stored
	// only while the stream row still belongs to the turn and is not finished;
	// otherwise only the turn ends, without an error. The turn row missing is
	// ErrMessageNotFound and nothing is written.
	FinishTurnStream(context.Context, TurnFinish) (Event, bool, error)
	ListTurns(context.Context, []string) ([]Turn, error)
	GetTurn(context.Context, string, string, string) (Turn, error)
	ListTurnsPage(context.Context, []string, TurnPageCursor, int) ([]Turn, error)
	CompareAndSwapTurnCheckpoint(context.Context, string, string, string, int64, string, string, TurnCheckpoint, bool, time.Time) (int64, error)
	ListSessionTurns(context.Context, string, string, []string) ([]Turn, error)
	// PlanTaskFacts reads, for each named session, the Tasks a production plan
	// step pairs with and whether the session's turn still runs (#410). One
	// round trip for the whole list, so a session list does not read per
	// session. A session with neither is absent from the map.
	PlanTaskFacts(context.Context, string, []string, []string) (map[string]PlanTaskFacts, error)
	// RecentSessionTurnOptions lists the options of the session's newest
	// turns, newest first, at most the given number, in any state.
	RecentSessionTurnOptions(context.Context, string, string, int) ([]TurnOptions, error)
	// UpdateTurnState sets the turn's state and why it ended (#328): endReason
	// is the Schema's end reason string, empty when the turn is not finished or
	// the Schema declares none. Every call replaces the stored reason, so a
	// turn that runs again loses its old one. from, when given, are the
	// states the turn must be in: a turn in another state is left as it is
	// and ErrTurnStateChanged is returned (#665).
	UpdateTurnState(
		ctx context.Context,
		assistantMessageID string,
		state string,
		endReason string,
		at time.Time,
		from ...string,
	) error
	// FinishTurn ends the turn and drops the request its checkpoint still
	// holds: a terminal turn is never resumed (#382).
	FinishTurn(
		ctx context.Context,
		assistantMessageID string,
		state string,
		endReason string,
		at time.Time,
	) error
	// ListSessionTurnIDs lists the assistant message ids of the session's
	// turns in the given states, without their options or checkpoint.
	ListSessionTurnIDs(context.Context, string, string, []string) ([]string, error)
	RequestTurnStop(context.Context, string, string, []string, time.Time) (Turn, bool, error)
	TurnStopRequested(context.Context, string, string, string) (bool, error)
}

type EventFieldPolicy struct {
	Type      string
	MessageID string
}

type EventTypePolicy struct {
	MessageCreated string
}

type PlaceholderHealingPolicy struct {
	StaleAfter                time.Duration
	PromptArgument            string
	PromptPreviewCharacters   int
	InterruptedMessage        string
	InterruptedPromptTemplate string
}

type ServiceConfig struct {
	Repository            Repository
	Clock                 func() time.Time
	NewID                 func(string) string
	DefaultTitle          string
	BranchTitleTemplate   string
	CanvasProjectIDPrefix string
	UserRole              string
	AssistantRole         string
	PendingContent        string
	StreamActive          string
	StreamDone            string
	StreamError           string
	TurnQueued            string
	TurnRunning           string
	TurnWaitingTask       string
	TurnDone              string
	TurnError             string
	PlaceholderHealing    PlaceholderHealingPolicy
	StreamCleanupTTL      time.Duration
	// TurnKeyRetention is application.chat.api.turn_idempotency (#665): how
	// long the Idempotency-Key of a send keeps naming the turn it started.
	// Zero keeps no key, and a keyed send starts a turn as an unkeyed one does.
	TurnKeyRetention     time.Duration
	SubscriberBufferSize int
	EventFields          EventFieldPolicy
	EventTypes           EventTypePolicy
	// TurnEndReasons is application.chat.state.turn_end_reasons (#328): the
	// strings stored with a finished turn to say why it ended. Optional; a zero
	// value records no reason.
	TurnEndReasons catalog.ChatTurnEndReasonsSchema
	// ApprovalPolicy comes from application.chat.approval_policy. A zero
	// policy offers only manual mode.
	ApprovalPolicy approvalpolicy.Policy
	// AgentScope comes from application.chat.agent_scope. A zero policy
	// declares no scope and leaves the Agent unrestricted.
	AgentScope agentscope.Policy
	// Handles is the attachment handle syntax from chat.context; Attachments
	// verifies the structured claims of a turn. Without either, messages carry
	// no structured attachments and the Agent keeps using history indices.
	Handles     HandlePolicy
	Attachments AttachmentVerifier
	// MaximumSessionNotes bounds the session settings summary, in characters
	// (chat.context.maximum_session_notes_characters). Zero disables notes.
	MaximumSessionNotes int
	// MaximumStyleLockText and MaximumStyleLockReferences are the Schema bounds
	// for the session style lock.
	MaximumStyleLockText       int
	MaximumStyleLockReferences int
	// StyleLockSources are the three-state sources declared by the Schema
	// (#240). Empty keeps the source read-only and rejects writes.
	StyleLockSources []string
	// CanvasInputSource is chat.context.canvas_input_source (#266). Empty: the
	// service accepts no input source.
	CanvasInputSource string
	// CanvasLayers is chat.canvas_layers (#709) and Canvas the canvas Port:
	// with both, a turn that is not a canvas turn freezes the board snapshot.
	CanvasLayers catalog.ChatCanvasLayersSchema
	Canvas       CanvasSource
	// Models names the sessions' chat model and reads its thinking profile
	// and context window (#322). A zero policy offers no level and no window.
	Models ModelPolicy
	// VisionBudget resolves the effective vision image budget for a model
	// (#247); nil leaves the context view without a budget.
	VisionBudget func(model string) int
	// VisionTokenBudget resolves the effective per-request vision token bound
	// for a model (#247); nil leaves the context view without a token bound.
	VisionTokenBudget func(model string) int
	// RetiredModels are the generation models no longer offered and the model
	// that replaces each (Schema runtime.frontend.retired_generation_models,
	// #329 follow-up). A turn's pick of a retired model is moved to its
	// successor and the turn records the switch; the session's explicit 3D
	// and 2D locks are moved the same way, unrecorded (#380).
	RetiredModels []catalog.RetiredModelSuccessor
	// Model3DUsage is application.chat.model3d_usage (#103): the purposes a
	// production brief may name, their parameter overrides and the brief's
	// field declarations. Zero disables the brief API and the purpose card.
	Model3DUsage catalog.ChatModel3DUsageSchema
	// Image2DUsage is application.chat.image2d_usage (#239): the 2D purposes a
	// production brief may name, their recommended offerings, parameter
	// overrides and delivery requirements. Zero disables the 2D purpose card.
	Image2DUsage catalog.ChatImage2DUsageSchema
	// ExplicitModel3DValid reports whether a pick names an enabled 3D
	// generation Offering (#103 review C4). Nil accepts any well-formed token,
	// for assemblies that do not load a Catalog.
	ExplicitModel3DValid func(model string) bool
	// ExplicitModelImageValid reports whether a 2D pick names an enabled image
	// Offering (#239). Nil accepts any well-formed token.
	ExplicitModelImageValid func(model string) bool
	// ChoiceKinds are application.chat.choice.kinds (#103, #239). The brief
	// write settles the kinds whose option source is a purpose table; without
	// them no card is settled.
	ChoiceKinds []catalog.ChatChoiceKindSchema
	// ChoiceMaxOptions bounds the options of an Agent-supplied direction card
	// (#239); zero accepts any non-empty list.
	ChoiceMaxOptions int
	// ConceptDirections is application.chat.concept_directions (#242): the
	// diverge-then-converge bounds and the cheap sketch overrides. A zero value
	// leaves concept direction cards unavailable.
	ConceptDirections catalog.ChatConceptDirectionsSchema
	// ChoiceTargetArguments maps a declared tool name to its parameter names,
	// so an Agent-supplied option can only carry arguments the target tool
	// really declares (#242). Nil accepts none when arguments are present.
	ChoiceTargetArguments map[string][]string
	// ChoiceStepTools maps each declared paid tool to its capabilities, so a
	// direction-card option can only name one step the server can run (#549).
	// Nil accepts no step.
	ChoiceStepTools map[string][]string
	// ChoiceStepMaskTools are the ChoiceStepTools whose selection_mask is
	// "bind": a step of such a tool is quoted with the turn's frozen selection
	// mask. A tool not listed ignores the mask, so its step is quoted on any
	// model, as the execution runs it (#1104).
	ChoiceStepMaskTools map[string]bool
	// HarnessOperations are the function operations of
	// application.chat.harness. A choice option's switch_operation action may
	// only name one of them that is wired, available and enabled in the
	// session's selection (#374). Nil accepts no switch.
	HarnessOperations []catalog.HarnessOperationSchema
	// WorkLedger is application.chat.work_ledger (#248). A zero value leaves
	// the ledger and the get_production_step tool unavailable.
	WorkLedger catalog.ChatWorkLedgerSchema
	// UserCanceled words a Task the person stopped in that ledger (#1444).
	UserCanceled catalog.ChatUserCanceledSchema
	// VisualAnchors is application.chat.visual_anchors (#250): the bounds,
	// declared kinds and Agent-facing copy of the session anchor settings. A
	// zero value leaves the anchor tool unavailable.
	VisualAnchors catalog.ChatVisualAnchorsSchema
	// Projects verifies the owner's project when a session is created in or
	// assigned to one (#240). Nil rejects every non-empty project.
	Projects ProjectSource
	// Preferences is application.chat.preferences (#241): the entry and prompt
	// bounds, the framing template and the declared rejection reasons. A zero
	// value disables preference storage, injection and the sidebar routes.
	Preferences catalog.ChatPreferencesSchema
	// ReadState records when each session was last viewed and counts what
	// happened after (#1174); ReadStateTerminalStates are the Task states the
	// Product Schema declares terminal. Without ReadState the session list
	// carries no unread counts.
	ReadState               SessionReadState
	ReadStateTerminalStates []string
}

type Service struct {
	repository                 Repository
	readState                  SessionReadState
	terminalTaskStates         []string
	clock                      func() time.Time
	newID                      func(string) string
	defaultTitle               string
	branchTitleTemplate        string
	canvasProjectIDPrefix      string
	userRole                   string
	assistantRole              string
	pendingContent             string
	eventFields                EventFieldPolicy
	eventTypes                 EventTypePolicy
	streamActive               string
	streamDone                 string
	streamError                string
	turnQueued                 string
	turnRunning                string
	turnWaitingTask            string
	turnDone                   string
	turnError                  string
	turnEndReasons             catalog.ChatTurnEndReasonsSchema
	placeholderHealing         PlaceholderHealingPolicy
	streamCleanupTTL           time.Duration
	turnKeyRetention           time.Duration
	subscriberBufferSize       int
	streamMu                   sync.Mutex
	streamOperations           map[string]*streamOperation
	subscribers                map[string]map[chan Event]struct{}
	approvalPolicy             approvalpolicy.Policy
	agentScope                 agentscope.Policy
	handles                    HandlePolicy
	attachments                AttachmentVerifier
	maximumNotes               int
	maximumStyleLockText       int
	maximumStyleLockReferences int
	styleLockSources           map[string]bool
	canvasInputSource          string
	canvasLayers               catalog.ChatCanvasLayersSchema
	canvas                     CanvasSource
	retiredModels              map[string]catalog.RetiredModelSuccessor
	model3DUsage               catalog.ChatModel3DUsageSchema
	image2DUsage               catalog.ChatImage2DUsageSchema
	explicitModel3DValid       func(string) bool
	explicitModelImageValid    func(string) bool
	// multiviewModelValid is the check a structured multiview request's model
	// passes when a turn starts (#373); nil accepts any model.
	multiviewModelValid func(string) bool
	// multiviewViewsFit is the check a structured multiview request's views
	// must pass for its model (#752 review, #1392); nil accepts any.
	multiviewViewsFit func(MultiviewRequest) bool
	// turnPlanOfferings and turnPlanAvailable are the Catalog inputs of the
	// turn plan (#380 step 2); nil turnPlanOfferings leaves every turn without
	// a plan.
	turnPlanOfferings func() []generation.Offering
	turnPlanAvailable func(generation.OfferingID) bool
	// usageProfileKind and imageUsageProfileKind are the declared cards the
	// brief write settles; their IDs and argument names come from the Schema,
	// not from code (#103, #239).
	usageProfileKind      *catalog.ChatChoiceKindSchema
	imageUsageProfileKind *catalog.ChatChoiceKindSchema
	choiceMaxOptions      int
	conceptDirections     catalog.ChatConceptDirectionsSchema
	choiceTargetArguments map[string]map[string]bool
	choiceStepTools       map[string][]string
	choiceStepMaskTools   map[string]bool
	harnessOperations     []catalog.HarnessOperationSchema

	harnessSnapshotResolver HarnessSnapshotResolver

	// choices keeps the session's in-chat choice cards (#321); choiceLimit
	// bounds one session read.
	choices     ChoiceStore
	choiceLimit int

	// productionPlans is the budget-mode proposal writer and summary reader
	// (#103); nil leaves the tool and the budget context unavailable.
	productionPlans *ProductionPlanPolicy

	// assetLists is the production-list proposal writer (#327); nil leaves the
	// tool unavailable.
	assetLists *AssetListPolicy

	// mcpStepSessions names the sessions that are external MCP assets (#332):
	// they derive the internal steps mode and the mcp step entry (#330). Nil
	// leaves every session on its stored mode.
	mcpStepSessions MCPStepAssetReader

	// selfChecks is the persisted 3D self-check record service (#246); nil
	// leaves the record route, the tool and the prompt injection unavailable.
	selfChecks *SelfCheckService

	// models and contextStore serve the thinking level, the context usage
	// and the compactions of sessions (#322).
	models              ModelPolicy
	visionBudget        func(model string) int
	visionTokenBudget   func(model string) int
	contextStore        ContextStore
	compactionListLimit int

	// visualAnchors is application.chat.visual_anchors (#250): the Schema bounds,
	// declared kinds and result copy of the session anchor settings.
	visualAnchors catalog.ChatVisualAnchorsSchema
	// visualAnchorKind is the declared confirmation-card kind whose options
	// come from an Agent proposal (#250). Without it no Agent anchor write is
	// accepted: the gate must fail closed.
	visualAnchorKind *catalog.ChatChoiceKindSchema

	// projects verifies owner projects when a session joins one (#240).
	projects ProjectSource

	// preferenceSchema is application.chat.preferences (#241).
	preferenceSchema catalog.ChatPreferencesSchema

	// workLedger is application.chat.work_ledger (#248); workLedgerTasks is
	// the public-Task page source, workLedgerDetail the full single-Task read,
	// workDecisions the rejected-direction source and workParameterSource the
	// existing parameter store's last-writer state. All are set during
	// application assembly.
	workLedger          catalog.ChatWorkLedgerSchema
	userCanceled        catalog.ChatUserCanceledSchema
	workLedgerTasks     SessionTaskSource
	workLedgerDetail    SessionTaskDetail
	workDecisions       WorkDecisionReader
	workParameterSource WorkParameterSource

	// deletions marks the sessions being deleted; quiescers are the turn
	// runners that take their work off a session before it is deleted (#384).
	deletions  sessionDeletions
	quiescerMu sync.RWMutex
	quiescers  []SessionQuiescer
}

func NewService(config ServiceConfig) (*Service, error) {
	if config.Repository == nil {
		return nil, errors.New("chat: repository is required")
	}
	for name, value := range map[string]string{
		"default title":           config.DefaultTitle,
		"user role":               config.UserRole,
		"assistant role":          config.AssistantRole,
		"pending content":         config.PendingContent,
		"event type field":        config.EventFields.Type,
		"event message field":     config.EventFields.MessageID,
		"message-created event":   config.EventTypes.MessageCreated,
		"active stream state":     config.StreamActive,
		"done stream state":       config.StreamDone,
		"error stream state":      config.StreamError,
		"queued turn state":       config.TurnQueued,
		"running turn state":      config.TurnRunning,
		"waiting task turn state": config.TurnWaitingTask,
		"done turn state":         config.TurnDone,
		"error turn state":        config.TurnError,
		"healing prompt field":    config.PlaceholderHealing.PromptArgument,
		"interrupted message":     config.PlaceholderHealing.InterruptedMessage,
		"interrupted template":    config.PlaceholderHealing.InterruptedPromptTemplate,
	} {
		if value == "" {
			return nil, fmt.Errorf("chat: %s is required", name)
		}
	}
	if err := config.TurnEndReasons.Validate(); err != nil {
		return nil, fmt.Errorf("chat: %w", err)
	}
	if err := checkChoiceActionWiring(config.ChoiceKinds, config.HarnessOperations); err != nil {
		return nil, err
	}
	if config.Clock == nil {
		config.Clock = time.Now
	}
	if config.NewID == nil {
		config.NewID = randomID
	}
	if config.StreamCleanupTTL <= 0 {
		return nil, errors.New("chat: stream cleanup TTL must be positive")
	}
	if config.SubscriberBufferSize <= 0 {
		return nil, errors.New("chat: subscriber buffer size must be positive")
	}
	if config.PlaceholderHealing.StaleAfter <= 0 ||
		config.PlaceholderHealing.PromptPreviewCharacters <= 0 {
		return nil, errors.New(
			"chat: placeholder healing limits must be positive",
		)
	}
	if !strings.Contains(
		config.PlaceholderHealing.InterruptedPromptTemplate,
		"{prompt}",
	) {
		return nil, errors.New(
			"chat: interrupted prompt template requires {prompt}",
		)
	}
	return &Service{
		repository:                 config.Repository,
		readState:                  config.ReadState,
		terminalTaskStates:         config.ReadStateTerminalStates,
		clock:                      config.Clock,
		newID:                      config.NewID,
		defaultTitle:               config.DefaultTitle,
		branchTitleTemplate:        config.BranchTitleTemplate,
		canvasProjectIDPrefix:      config.CanvasProjectIDPrefix,
		userRole:                   config.UserRole,
		assistantRole:              config.AssistantRole,
		pendingContent:             config.PendingContent,
		eventFields:                config.EventFields,
		eventTypes:                 config.EventTypes,
		streamActive:               config.StreamActive,
		streamDone:                 config.StreamDone,
		streamError:                config.StreamError,
		turnQueued:                 config.TurnQueued,
		turnRunning:                config.TurnRunning,
		turnWaitingTask:            config.TurnWaitingTask,
		turnDone:                   config.TurnDone,
		turnError:                  config.TurnError,
		turnEndReasons:             config.TurnEndReasons,
		placeholderHealing:         config.PlaceholderHealing,
		streamCleanupTTL:           config.StreamCleanupTTL,
		turnKeyRetention:           config.TurnKeyRetention,
		subscriberBufferSize:       config.SubscriberBufferSize,
		subscribers:                map[string]map[chan Event]struct{}{},
		approvalPolicy:             config.ApprovalPolicy,
		agentScope:                 config.AgentScope,
		handles:                    config.Handles,
		attachments:                config.Attachments,
		maximumNotes:               config.MaximumSessionNotes,
		maximumStyleLockText:       config.MaximumStyleLockText,
		maximumStyleLockReferences: config.MaximumStyleLockReferences,
		styleLockSources:           styleLockSourceSet(config.StyleLockSources),
		canvasInputSource:          config.CanvasInputSource,
		canvasLayers:               config.CanvasLayers,
		canvas:                     config.Canvas,
		retiredModels:              retiredModelIndex(config.RetiredModels),
		model3DUsage:               config.Model3DUsage,
		image2DUsage:               config.Image2DUsage,
		explicitModel3DValid:       config.ExplicitModel3DValid,
		explicitModelImageValid:    config.ExplicitModelImageValid,
		usageProfileKind:           choiceKindOf(config.ChoiceKinds, "usage_profiles"),
		imageUsageProfileKind:      choiceKindOf(config.ChoiceKinds, "image_usage_profiles"),
		choiceMaxOptions:           config.ChoiceMaxOptions,
		conceptDirections:          config.ConceptDirections,
		choiceTargetArguments:      choiceTargetArgumentIndex(config.ChoiceTargetArguments),
		choiceStepTools:            config.ChoiceStepTools,
		choiceStepMaskTools:        config.ChoiceStepMaskTools,
		harnessOperations:          config.HarnessOperations,
		models:                     config.Models,
		visualAnchors:              config.VisualAnchors,
		visualAnchorKind:           choiceKindOf(config.ChoiceKinds, "agent_proposal"),
		workLedger:                 config.WorkLedger,
		userCanceled:               config.UserCanceled,
		visionBudget:               config.VisionBudget,
		visionTokenBudget:          config.VisionTokenBudget,
		projects:                   config.Projects,
		preferenceSchema:           config.Preferences,
	}, nil
}

func (service *Service) ListSessions(
	ctx context.Context,
	ownerID string,
) ([]Session, error) {
	sessions, err := service.repository.ListSessions(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	if err := service.fillUnread(ctx, ownerID, sessions); err != nil {
		return nil, err
	}
	return sessions, nil
}

func (service *Service) ListSessionsPage(
	ctx context.Context,
	ownerID string,
	query SessionListQuery,
) (SessionPage, error) {
	if ownerID == "" || query.Limit < 1 || query.Limit > 100 || len(query.Search) > 200 {
		return SessionPage{}, ErrInvalidSessionPage
	}
	page, err := service.repository.ListSessionsPage(ctx, ownerID, query)
	if err != nil {
		return SessionPage{}, err
	}
	if err := service.fillUnread(ctx, ownerID, page.Sessions); err != nil {
		return SessionPage{}, err
	}
	if service.readState != nil {
		page.UnreadSessions, err = service.readState.UnreadSessionCount(
			ctx, ownerID, query.ExcludeSessionID, service.terminalTaskStates)
		if err != nil {
			return SessionPage{}, err
		}
	}
	return page, nil
}

func (service *Service) CreateSession(
	ctx context.Context,
	ownerID string,
	ownerName string,
	title string,
) (Session, error) {
	return service.CreateSessionInProject(ctx, ownerID, ownerName, title, "")
}

// CreateSessionInProject creates a session and, when projectID is non-empty,
// attributes it to the owner's project. A missing or foreign project is
// ErrProjectNotFound and creates no session. New sessions default their style
// source to the project (#240).
func (service *Service) CreateSessionInProject(
	ctx context.Context,
	ownerID string,
	ownerName string,
	title string,
	projectID string,
) (Session, error) {
	session, err := service.NewSessionInProject(ctx, ownerID, ownerName, title, projectID)
	if err != nil {
		return Session{}, err
	}
	return service.repository.CreateSession(ctx, session)
}

// NewSessionInProject builds the session CreateSessionInProject would store,
// with the same project checks and defaults, without storing it. A caller that
// has to store the session together with something else (the external MCP
// service's asset mapping, #332) does so itself.
func (service *Service) NewSessionInProject(
	ctx context.Context,
	ownerID string,
	ownerName string,
	title string,
	projectID string,
) (Session, error) {
	projectID = strings.TrimSpace(projectID)
	var projectBrief ProductionBrief
	if projectID != "" {
		if service.projects == nil {
			return Session{}, ErrProjectNotFound
		}
		projectContext, err := service.projects.Context(ctx, ownerID, projectID)
		if err != nil {
			if errors.Is(err, ErrProjectNotFound) {
				return Session{}, ErrProjectNotFound
			}
			return Session{}, err
		}
		// The project's production defaults seed an empty session brief as a
		// system default (no audit). The next turn freezes the result, like
		// any other brief (#240).
		if !projectContext.Conventions.Brief.Empty() {
			projectBrief = cloneProductionBrief(projectContext.Conventions.Brief)
		}
	}
	title = strings.TrimSpace(title)
	titleSource := TitleSourceUser
	if title == "" || title == service.defaultTitle {
		title = service.defaultTitle
		titleSource = TitleSourcePending
	}
	now := service.clock()
	return Session{
		ID:          service.newID("session"),
		OwnerID:     ownerID,
		OwnerName:   ownerName,
		Title:       title,
		TitleSource: titleSource,
		CreatedAt:   now,
		UpdatedAt:   now,
		ProjectID:   projectID,
		Brief:       projectBrief,
		// New sessions inherit their project's style guide by default.
		StyleLockSource: StyleLockSourceProject,
		// Every new session starts in the Schema default mode.
		ApprovalMode: service.approvalPolicy.NormalizeMode(service.approvalPolicy.DefaultMode),
		// ... and in the Schema default Agent scope (auto).
		AgentScope: service.agentScope.Normalize(service.agentScope.DefaultMode),
	}, nil
}

// cloneProductionBrief copies a frozen brief so a caller cannot mutate the
// project context it came from.
func cloneProductionBrief(brief ProductionBrief) ProductionBrief {
	if len(brief) == 0 {
		return nil
	}
	cloned := make(ProductionBrief, len(brief))
	for name, value := range brief {
		cloned[name] = append(json.RawMessage(nil), value...)
	}
	return cloned
}

// SetSessionProject assigns an existing owner session to a project, or clears
// the assignment with an empty projectID. A missing/foreign project is
// ErrProjectNotFound; a missing/foreign session is ErrSessionNotFound.
func (service *Service) SetSessionProject(
	ctx context.Context,
	ownerID, sessionID, projectID string,
) (Session, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID != "" {
		if service.projects == nil {
			return Session{}, ErrProjectNotFound
		}
		exists, err := service.projects.Exists(ctx, ownerID, projectID)
		if err != nil {
			return Session{}, err
		}
		if !exists {
			return Session{}, ErrProjectNotFound
		}
	}
	session, found, err := service.repository.SetSessionProject(ctx, ownerID, sessionID, projectID)
	if err != nil {
		return Session{}, err
	}
	if !found {
		return Session{}, ErrSessionNotFound
	}
	return session, nil
}

// SetAgentScope keeps a session on the unrestricted Agent scope. The public
// scope picker was removed (#103 review F1); accepting 2D/3D here would let a
// stale client or API call lock the session out of the other workspace with no
// way back, so only "auto" is writable. It returns the updated session and the
// previous scope so the caller can audit a real change.
func (service *Service) SetAgentScope(
	ctx context.Context,
	ownerID string,
	sessionID string,
	scope string,
) (Session, string, error) {
	if scope != agentscope.ModeAuto || !service.agentScope.Allows(scope) {
		return Session{}, "", ErrInvalidAgentScope
	}
	previous, found, err := service.repository.SessionAgentScope(ctx, ownerID, sessionID)
	if err != nil {
		return Session{}, "", err
	}
	if !found {
		return Session{}, "", ErrSessionNotFound
	}
	session, found, err := service.repository.SetSessionAgentScope(ctx, ownerID, sessionID, scope)
	if err != nil {
		return Session{}, "", err
	}
	if !found {
		return Session{}, "", ErrSessionNotFound
	}
	return session, service.agentScope.Normalize(previous), nil
}

// NormalizeAgentScope maps a stored scope to one the Schema offers.
func (service *Service) NormalizeAgentScope(scope string) string {
	return service.agentScope.Normalize(scope)
}

// AgentScopePolicy exposes the Schema scope policy to the orchestrator.
func (service *Service) AgentScopePolicy() agentscope.Policy {
	return service.agentScope
}

// SetApprovalMode switches a session's approval mode. The mode must be one the
// Schema offers. It returns the updated session and the previous mode so the
// caller can audit a real change.
func (service *Service) SetApprovalMode(
	ctx context.Context,
	ownerID string,
	sessionID string,
	mode string,
) (Session, string, error) {
	// An item sub-session's mode comes from the list workflow (#328): a person
	// cannot flip it while the list schedules the item.
	if _, itemSession, err := service.itemForSession(ctx, ownerID, sessionID); err != nil {
		return Session{}, "", err
	} else if itemSession {
		return Session{}, "", ErrItemSessionApprovalMode
	}
	// An external MCP asset session derives the steps mode from the step
	// policy (#330); a person cannot flip it either.
	if mcpSession, err := service.isMCPStepSession(ctx, ownerID, sessionID); err != nil {
		return Session{}, "", err
	} else if mcpSession {
		return Session{}, "", ErrMCPSessionApprovalMode
	}
	if !service.approvalPolicy.Allows(mode) {
		return Session{}, "", ErrInvalidApprovalMode
	}
	previous, found, err := service.repository.Session(ctx, ownerID, sessionID)
	if err != nil {
		return Session{}, "", err
	}
	if !found {
		return Session{}, "", ErrSessionNotFound
	}
	session, found, err := service.repository.SetSessionApprovalMode(ctx, ownerID, sessionID, mode)
	if err != nil {
		return Session{}, "", err
	}
	if !found {
		return Session{}, "", ErrSessionNotFound
	}
	return session, service.approvalPolicy.NormalizeMode(previous.ApprovalMode), nil
}

// itemForSession reports the asset-list item whose sub-session this is (#328).
// A deployment without the list workflow has no item sessions. A read failure
// is returned: no caller may guess a session's role.
func (service *Service) itemForSession(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (assetlist.Item, bool, error) {
	if service.assetLists == nil || service.assetLists.Service == nil {
		return assetlist.Item{}, false, nil
	}
	return service.assetLists.Service.ItemBySession(ctx, ownerID, sessionID)
}

// SessionApprovalMode implements executiongrant.SessionModeReader. An item
// sub-session derives the internal steps mode while the deployment declares
// application.step_policy (#328, #330), and an external MCP asset session
// derives it when the application installed the MCP asset reader (#332,
// #330); every other session keeps the stored mode's normalization. It is
// owner-scoped; an unknown or foreign session is an error, never a default,
// and a lookup failure is an error, never a guess.
func (service *Service) SessionApprovalMode(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (string, error) {
	_, itemSession, err := service.itemForSession(ctx, ownerID, sessionID)
	if err != nil {
		return "", err
	}
	if itemSession && service.assetLists.StepsEnabled {
		return approvalpolicy.ModeSteps, nil
	}
	// An external MCP asset session (#332) derives the steps mode when the
	// application installed the MCP asset reader (#330).
	if mcpSession, err := service.isMCPStepSession(ctx, ownerID, sessionID); err != nil {
		return "", err
	} else if mcpSession {
		return approvalpolicy.ModeSteps, nil
	}
	// Not an item or MCP asset session, or no step policy: the stored mode is
	// the stricter result, so a missing derivation never approves a step by
	// itself.
	session, found, err := service.repository.Session(ctx, ownerID, sessionID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", ErrSessionNotFound
	}
	return service.approvalPolicy.NormalizeMode(session.ApprovalMode), nil
}

// SessionStepEntry implements executiongrant.StepSessionReader (#328, #330,
// #332). An item sub-session has the list entry and an external MCP asset
// session the mcp entry; any other session returns an empty entry without an
// error, which ValidStepEntry rejects so a counted 3D step falls back to a
// person. A read failure is returned unchanged.
func (service *Service) SessionStepEntry(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (string, error) {
	_, itemSession, err := service.itemForSession(ctx, ownerID, sessionID)
	if err != nil {
		return "", err
	}
	if itemSession {
		return approvalpolicy.StepEntryList, nil
	}
	if mcpSession, err := service.isMCPStepSession(ctx, ownerID, sessionID); err != nil {
		return "", err
	} else if mcpSession {
		return approvalpolicy.StepEntryMCP, nil
	}
	return "", nil
}

func (service *Service) RenameSession(
	ctx context.Context,
	ownerID string,
	sessionID string,
	title string,
) (Session, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return Session{}, ErrEmptyTitle
	}
	session, found, err := service.repository.RenameSession(
		ctx,
		ownerID,
		sessionID,
		title,
		service.clock(),
	)
	if err != nil {
		return Session{}, err
	}
	if !found {
		return Session{}, ErrSessionNotFound
	}
	return session, nil
}

// ApplyAutoTitle stores the automatic title unless the session is gone, is not
// the owner's, or its title was already set (by a person or an earlier
// summary). It reports whether the title was written.
func (service *Service) ApplyAutoTitle(
	ctx context.Context,
	ownerID string,
	sessionID string,
	title string,
) (bool, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return false, ErrEmptyTitle
	}
	return service.repository.ApplyAutoTitle(ctx, ownerID, sessionID, title)
}

// Session 读取单个会话（B16：标题限流需要校验当前标题仍是默认值）。
func (service *Service) Session(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (Session, bool, error) {
	return service.repository.Session(ctx, ownerID, sessionID)
}

// sessionModelTurnWindow is how many recent turns SessionModels reads; a
// domain the person has not sent in for that long is not restored.
const sessionModelTurnWindow = 20

// SessionModels returns, per workspace domain, the model the owner last sent
// with in this session (#318): the domain in view carries AIModel, the other
// domains DomainModels. Newer turns win per domain; a turn that chose no
// model for a domain leaves the older choice in place. A recorded retired
// model is returned as its successor, and retired names, per domain, the
// retired model that was recorded (#329 follow-up), so the workspace can say
// it switched.
func (service *Service) SessionModels(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (models map[string]string, retired map[string]string, err error) {
	recent, err := service.repository.RecentSessionTurnOptions(ctx, ownerID, sessionID, sessionModelTurnWindow)
	if err != nil {
		return nil, nil, err
	}
	models, retired = map[string]string{}, map[string]string{}
	remember := func(options TurnOptions, domain, model string) {
		if domain == "" || model == "" {
			return
		}
		if _, newer := models[domain]; newer {
			return
		}
		models[domain] = service.currentModel(model)
		if entry, ok := service.retiredModels[model]; ok {
			// Named by model_id, "provider/model" or an Offering id (#844),
			// the retired model is reported by the model_id the workspace
			// looks up in runtime.frontend.retired_generation_models.
			retired[domain] = entry.ModelID
		} else if switched, ok := options.RetiredModelFor(domain); ok && switched.To == model {
			// The turn named the retired model and was moved when it started.
			retired[domain] = switched.From
		}
	}
	for _, options := range recent {
		remember(options, options.CreativeDomain, options.AIModel)
		for domain, model := range options.DomainModels {
			if domain != options.CreativeDomain {
				remember(options, domain, model)
			}
		}
	}
	if len(models) == 0 {
		models = nil
	}
	if len(retired) == 0 {
		retired = nil
	}
	return models, retired, nil
}

func (service *Service) OwnsSession(
	ctx context.Context,
	ownerID string,
	sessionID string,
) (bool, error) {
	return service.repository.OwnsSession(ctx, ownerID, sessionID)
}

func (service *Service) ListMessages(
	ctx context.Context,
	ownerID string,
	sessionID string,
) ([]Message, error) {
	messages, err := service.repository.ListMessages(ctx, ownerID, sessionID)
	if err != nil {
		return nil, err
	}
	return service.applyTurnState(ctx, ownerID, sessionID, messages)
}

// ListMessagesPage reads one page of the conversation for the workspace. The
// page gets the same placeholder healing and running-turn marking as
// ListMessages. Callers that need the whole conversation (Agent context, picks,
// attachments) use ListMessages.
func (service *Service) ListMessagesPage(
	ctx context.Context,
	ownerID string,
	sessionID string,
	query MessageListQuery,
) (MessagePage, error) {
	if ownerID == "" || query.Limit < 1 {
		return MessagePage{}, ErrInvalidMessagePage
	}
	page, err := service.repository.ListMessagesPage(ctx, ownerID, sessionID, query)
	if err != nil {
		return MessagePage{}, err
	}
	page.Messages, err = service.applyTurnState(ctx, ownerID, sessionID, page.Messages)
	if err != nil {
		return MessagePage{}, err
	}
	return page, nil
}

// applyTurnState reads the session's unfinished turns once and applies them to
// the messages a reader gets. The assistant message of a turn that has not ended
// is marked TurnActive, whatever its stored text is (#403): the Orchestrator
// stores the real text and tool calls after the first round, so the placeholder
// alone cannot say that the turn still runs. The pending placeholder of an
// assistant message whose turn is no longer active is replaced, so a reader
// never waits on a turn that ended.
func (service *Service) applyTurnState(
	ctx context.Context,
	ownerID string,
	sessionID string,
	messages []Message,
) ([]Message, error) {
	// Only the turn ids are needed here: the message is marked active by
	// membership, so the session's options and checkpoints are never decoded
	// for a message list (#382).
	turnIDs, err := service.repository.ListSessionTurnIDs(
		ctx,
		ownerID,
		sessionID,
		[]string{service.turnQueued, service.turnRunning, service.turnWaitingTask},
	)
	if err != nil {
		return nil, err
	}
	activeTurns := make(map[string]struct{}, len(turnIDs))
	for _, turnID := range turnIDs {
		activeTurns[turnID] = struct{}{}
	}
	now := service.clock()
	for index := range messages {
		message := &messages[index]
		if message.Role != service.assistantRole {
			continue
		}
		_, active := activeTurns[message.ID]
		message.TurnActive = active
		if message.Content != service.pendingContent || active {
			continue
		}
		replacement := ""
		if len(message.ImageURLs) == 0 {
			if now.Sub(message.CreatedAt) <=
				service.placeholderHealing.StaleAfter {
				continue
			}
			replacement = service.interruptedContent(*message)
		}
		message.Content = replacement
		updated, err := service.repository.UpdateMessage(
			ctx,
			ownerID,
			*message,
			now,
		)
		if err != nil {
			return nil, err
		}
		if !updated {
			return nil, ErrMessageNotFound
		}
	}
	return messages, nil
}

func (service *Service) interruptedContent(message Message) string {
	for _, call := range message.ToolCalls {
		var arguments map[string]json.RawMessage
		if err := json.Unmarshal(call.Arguments, &arguments); err != nil {
			continue
		}
		var prompt string
		if err := json.Unmarshal(
			arguments[service.placeholderHealing.PromptArgument],
			&prompt,
		); err != nil {
			continue
		}
		prompt = strings.TrimSpace(prompt)
		if prompt == "" {
			continue
		}
		prompt = truncateRunes(
			prompt,
			service.placeholderHealing.PromptPreviewCharacters,
		)
		return strings.ReplaceAll(
			service.placeholderHealing.InterruptedPromptTemplate,
			"{prompt}",
			prompt,
		)
	}
	return service.placeholderHealing.InterruptedMessage
}

type StartTurn struct {
	OwnerID   string
	SessionID string
	Content   string
	ImageURLs []string
	Options   TurnOptions
	// Attachments are the client's claims about the message's images (capture
	// lineage, asset and task IDs) and Selection the objects selected on the
	// workspace. Both are untrusted: the service verifies each against the
	// owner and session and drops what does not hold.
	Attachments        []AttachmentRef
	AttachmentPurposes []AttachmentPurpose
	Selection          []AttachmentRef
	// Mentions are the `@` references the person wrote in Content. Each names a
	// picture without a handle yet (a picture waiting in the message, a
	// generated version, a canvas layer); the service verifies the claim like
	// any other, gives its object a handle in the usual order and rewrites the
	// token in the stored text to that handle. Untrusted like the claims.
	Mentions []MentionRef
	// SelectionMask is the client's claim about this canvas turn's selection
	// mask (#244). Unlike an attachment it is never dropped: a mask that does
	// not verify for the owner, does not match the snapshot size or arrives
	// without a canvas turn refuses the whole turn.
	SelectionMask *SelectionMaskRef
	// OnMentionsDropped, when set, receives the tokens that were left as plain
	// text because they were not written in Content or their claim did not hold.
	OnMentionsDropped func(tokens []string)
	// ChoiceAnswer answers an open choice card of the session with this turn
	// (#321). The card is checked against the owner and session and answered
	// once; the Agent then reads the exact next call from the card.
	ChoiceAnswer *ChoiceAnswer
	// IdempotencyKey is the browser's Idempotency-Key of this send (#665), and
	// RequestFingerprint the digest of the request it came with. A repeat of
	// a key that started a turn of the session answers that turn and starts
	// nothing; the same key with another fingerprint is ErrIdempotencyConflict.
	// An empty key starts a turn as before.
	IdempotencyKey     string
	RequestFingerprint string
}

// SetMultiviewModelValid installs the check a structured multiview request's
// model must pass when a turn starts (#373): it names an enabled,
// runtime-available Offering that takes several views of one object. It is
// wired after the generation module exists, because availability is runtime
// state; without it any model is accepted, for an assembly with no Catalog.
func (service *Service) SetMultiviewModelValid(valid func(model string) bool) {
	service.multiviewModelValid = valid
}

// SetMultiviewViewsFit installs the check a structured multiview request's
// views must pass when a turn starts (#752 review): the request's shape takes
// one view, and how few and how many the model takes, and whether one may repeat
// (#1392), is its Offering's own rule (an ordered Offering takes one front, a
// labelled one at least chat.three_view.multiview.minimum_views). Without it any
// request of the shape is accepted and the generation tool refuses the step.
func (service *Service) SetMultiviewViewsFit(fit func(MultiviewRequest) bool) {
	service.multiviewViewsFit = fit
}

// SetTurnPlanCatalog installs the Catalog view the turn plan is computed from
// (#380 step 2): the Offerings a turn may resolve its capabilities against and
// which of them can run now. Availability is runtime state, so it is wired once
// the generation module exists; without it every turn runs without a plan and
// the tools keep reading the frozen session options.
func (service *Service) SetTurnPlanCatalog(
	offerings func() []generation.Offering,
	available func(generation.OfferingID) bool,
) {
	service.turnPlanOfferings = offerings
	service.turnPlanAvailable = available
}

func (service *Service) StartTurn(
	ctx context.Context,
	command StartTurn,
) (Message, error) {
	assistant, _, err := service.StartKeyedTurn(ctx, command)
	return assistant, err
}

// StartKeyedTurn starts a person's turn like StartTurn and reports whether the
// command's IdempotencyKey had already started one (#665). Then nothing is
// written or published, and the message is that turn's assistant message with
// only its ID and session set: the caller answers it as it answered the first
// request and does not schedule it again.
func (service *Service) StartKeyedTurn(
	ctx context.Context,
	command StartTurn,
) (Message, bool, error) {
	return service.startTurn(ctx, command, "", nil)
}

// startTurn starts a turn; planContinuation names the approved production
// plan a server-started continuation runs (#134), empty for a person's turn.
// serverOptions carries the fields only the service may set on a turn (#328);
// StartTurn passes nil.
func (service *Service) startTurn(
	ctx context.Context,
	command StartTurn,
	planContinuation string,
	serverOptions *ServerTurnOptions,
) (Message, bool, error) {
	assistant, err := service.startTurnOnce(ctx, command, planContinuation, serverOptions)
	var replay *turnReplay
	if errors.As(err, &replay) {
		return replay.assistant, true, replay.err
	}
	return assistant, false, err
}

// turnReplay carries the answer to a keyed send whose key had already started
// a turn out of startTurnOnce: the earlier turn's assistant message, or err
// when the key came with a different request.
type turnReplay struct {
	assistant Message
	err       error
}

func (replay *turnReplay) Error() string { return "chat: keyed send answered by its earlier turn" }

func (service *Service) startTurnOnce(
	ctx context.Context,
	command StartTurn,
	planContinuation string,
	serverOptions *ServerTurnOptions,
) (Message, error) {
	if serverOptions != nil || planContinuation != "" {
		// A turn the service starts itself is never keyed by a browser.
		command.IdempotencyKey, command.RequestFingerprint = "", ""
	}
	// Client-supplied execution context never becomes a durable turn snapshot.
	command.Options.Harness = nil
	command.Options.Selection = nil
	command.Options.AttachmentPurposes = nil
	command.Options.SelectionPicked = false
	command.Options.UnavailableModels = nil
	// The asset-list marks are the service's, never the caller's (#328).
	command.Options.AssetListItemID = ""
	command.Options.AssetListReferences = nil
	command.Options.PlanContinuation = planContinuation
	command.Options.SkillCarried = planContinuation != "" && command.Options.SkillID != ""
	if serverOptions != nil {
		if serverOptions.Continuation != "" {
			command.Content = serverOptions.Continuation
		}
		command.Options.AssetListItemID = serverOptions.AssetListItemID
		command.Options.AssetListReferences = slices.Clone(serverOptions.AssetListReferences)
	}
	command.Content = strings.TrimSpace(command.Content)
	if command.Content == "" && len(command.ImageURLs) == 0 {
		return Message{}, ErrEmptyMessage
	}
	// A session whose deletion has begun takes no new turn: it would write rows
	// the deletion is about to remove (#384).
	if service.sessionDeleting(command.OwnerID, command.SessionID) {
		return Message{}, ErrSessionNotFound
	}
	// A repeat of a keyed send is answered before anything of the session is
	// read or checked again: the turn it started may be running (the session
	// is busy) or have answered the choice card the request carries (#665).
	if assistant, found, err := service.replayTurnKey(ctx, command); found || err != nil {
		if !found {
			return Message{}, err
		}
		return Message{}, &turnReplay{assistant: assistant, err: err}
	}
	// The turn runs in the scope the stored session has now. The client cannot
	// name a scope for a turn: whatever Options carries is replaced.
	scope, found, err := service.repository.SessionAgentScope(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return Message{}, err
	}
	if !found {
		return Message{}, ErrSessionNotFound
	}
	command.Options.AgentScope = service.agentScope.Normalize(scope)
	// The production brief and the explicitly picked 3D model are frozen from
	// the stored session like the scope, never taken from the request (#103).
	brief, found, err := service.repository.SessionBrief(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return Message{}, err
	}
	if !found {
		return Message{}, ErrSessionNotFound
	}
	command.Options.ProductionBrief = brief
	explicitModel, found, err := service.repository.SessionExplicitModel3D(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return Message{}, err
	}
	if !found {
		return Message{}, ErrSessionNotFound
	}
	command.Options.ExplicitModel3D = explicitModel
	explicitImage, found, err := service.repository.SessionExplicitModelImage(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return Message{}, err
	}
	if !found {
		return Message{}, ErrSessionNotFound
	}
	command.Options.ExplicitModelImage = explicitImage
	// The style lock is a session setting, but generation must use the snapshot
	// taken with this turn so later edits do not change a frozen task.
	styleLock, found, err := service.repository.StyleLock(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return Message{}, err
	}
	if !found {
		return Message{}, ErrSessionNotFound
	}
	styleLock.References = append([]string(nil), styleLock.References...)
	// The project is frozen with the turn (#240): a project edit applies to the
	// next turn, and a running or recovered turn keeps the same guide,
	// conventions and @projectN handles.
	projectID, found, err := service.repository.SessionProject(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return Message{}, err
	}
	if !found {
		return Message{}, ErrSessionNotFound
	}
	command.Options.ProjectID = projectID
	var projectContext *ProjectContext
	if projectID != "" && service.projects != nil {
		frozen, projectErr := service.projects.Context(ctx, command.OwnerID, projectID)
		switch {
		case projectErr == nil:
			projectContext = &frozen
			command.Options.ProjectContext = projectContext
		case errors.Is(projectErr, ErrProjectNotFound):
			// The project vanished between the session read and the context
			// read (deleted elsewhere). The session continues unassigned.
			command.Options.ProjectID = ""
		default:
			return Message{}, projectErr
		}
	}
	// The effective style lock follows the frozen three-state source: project
	// inherits the project guide, session keeps this session's lock, off
	// injects nothing. The two reference sets are never merged.
	command.Options.StyleLock = effectiveStyleLock(styleLock, projectContext)
	// The visual anchors are frozen with the turn for the same reason: an edit
	// by the person or a later Agent write must not change a running turn or a
	// recovered one (#250).
	visualAnchors, found, err := service.repository.VisualAnchors(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return Message{}, err
	}
	if !found {
		return Message{}, ErrSessionNotFound
	}
	command.Options.VisualAnchors = cloneVisualAnchors(visualAnchors)
	// A pick of a retired generation model runs on its successor; the turn
	// records the switch (#329 follow-up). The explicit locks frozen above
	// move with it, so this stays after them (#380).
	service.moveRetiredModels(&command.Options)
	// The turn's model and thinking level are frozen from the stored session,
	// never taken from the request (#322).
	// The model is the session's choice while the administrator offers it,
	// else the default (#322 Scope 5); the level falls back to what that
	// model offers.
	model, effort, chosen, err := service.turnModelChoice(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return Message{}, err
	}
	command.Options.Model = model.Model
	command.Options.ModelConnection = model.ID
	command.Options.ReasoningEffort = effort
	// The rounds after tool results think less unless the person chose the
	// level (#638); frozen with the turn like the level itself.
	profile, _ := service.models.Profile(model.Model)
	command.Options.FollowUpReasoningEffort = profile.EffortForFollowUp(effort, chosen, model.EffortLevels)
	// The thinking contract of the model is frozen with the turn for the same
	// reason (#377): the reasoning of a tool loop is only ever sent back to the
	// connection, model, wire and kind it came from, and a Catalog that changed
	// under a running or recovered turn must not change that rule.
	command.Options.Thinking = service.models.TurnThinking(model.Model)
	if command.Options.InputSource != "" && command.Options.InputSource != service.canvasInputSource {
		return Message{}, ErrInvalidInputSource
	}
	// A card answer carries no attachment of its own: continue on the pictures
	// and the multiview group the card was opened on (#381).
	service.carryChoiceTurnAttachments(ctx, &command)
	service.carryChoiceTurnSkill(ctx, &command)
	// After the carry, so a request from before its model was retired moves too.
	service.moveRetiredMultiview(&command.Options)
	if command.Options.Multiview != nil && !command.Options.Multiview.Valid() {
		return Message{}, ErrInvalidMultiview
	}
	// The request's model is the person's pick of this turn (#373): refuse it
	// now when no available multiview Offering carries it, instead of letting
	// the Agent run a whole turn that can only end in a refusal.
	if request := command.Options.Multiview; request != nil && service.multiviewModelValid != nil &&
		!service.multiviewModelValid(request.Model) {
		return Message{}, ErrMultiviewModelUnavailable
	}
	// #752 review: views the model does not take (too few or too many, or one
	// named twice, #1392) refuse the request now, with or without a group, rather
	// than a turn that can only end in a refusal.
	if request := command.Options.Multiview; request != nil && service.multiviewViewsFit != nil &&
		!service.multiviewViewsFit(*request) {
		return Message{}, ErrInvalidMultiview
	}
	if err := validateAttachmentPurposes(command.AttachmentPurposes, len(command.ImageURLs)); err != nil {
		return Message{}, err
	}
	for _, purpose := range command.AttachmentPurposes {
		claims := 0
		for index, claim := range command.Attachments {
			if claim.ImageSlot != purpose.ImageSlot {
				continue
			}
			claims++
			if claims > 1 || (service.handles.MaximumAttachments > 0 && index >= service.handles.MaximumAttachments) {
				return Message{}, ErrAttachmentPurposeAttachmentInvalid
			}
		}
	}
	verified := service.verifyTurnAttachments(ctx, command)
	note, err := service.applyItemTurnReferences(ctx, command.OwnerID, command.Options.Locale, serverOptions, &verified)
	if err != nil {
		return Message{}, err
	}
	if note != "" {
		command.Content += "\n\n" + note
	}
	for _, purpose := range command.AttachmentPurposes {
		if purpose.ImageSlot > len(verified.imageVerified) || !verified.imageVerified[purpose.ImageSlot-1] {
			return Message{}, ErrAttachmentPurposeAttachmentInvalid
		}
	}
	if command.OnMentionsDropped != nil && len(verified.droppedMentions) > 0 {
		command.OnMentionsDropped(verified.droppedMentions)
	}
	command.Options.UnavailableModels = verified.unavailableModels
	now := service.clock()
	user := Message{
		ID:        service.newID("message"),
		SessionID: command.SessionID,
		Role:      service.userRole,
		Content:   command.Content,
		ImageURLs: append([]string(nil), command.ImageURLs...),
		Multiview: command.Options.Multiview,
		CreatedAt: now,
		// A turn the service starts itself (a list item's, #962) carries text
		// nobody wrote: it never starts a new self-check count, unless a person
		// caused it (a returned item's rework).
		ServerGenerated: serverOptions != nil && !serverOptions.PersonInitiated,
	}
	assistant := Message{
		ID:        service.newID("message"),
		SessionID: command.SessionID,
		Role:      service.assistantRole,
		Content:   service.pendingContent,
		CreatedAt: now,
	}
	event := Event{
		SessionID: command.SessionID,
		Data: map[string]any{
			service.eventFields.Type:      service.eventTypes.MessageCreated,
			service.eventFields.MessageID: assistant.ID,
		},
		CreatedAt: now,
	}
	unlock, err := service.lockStreamSession(ctx, command.SessionID)
	if err != nil {
		return Message{}, err
	}
	defer unlock()
	if service.sessionDeleting(command.OwnerID, command.SessionID) {
		return Message{}, ErrSessionNotFound
	}
	// Two copies of one keyed send that arrived together both passed the read
	// above; the second to take the session's lock answers the first's turn.
	if assistant, found, err := service.replayTurnKey(ctx, command); found || err != nil {
		if !found {
			return Message{}, err
		}
		return Message{}, &turnReplay{assistant: assistant, err: err}
	}
	if err := service.applyTurnAttachments(ctx, command, verified, &user, &command.Options); err != nil {
		return Message{}, err
	}
	if command.Options.InputSource != "" && !canvasSnapshotSelected(command.Options) {
		// The person chose the canvas: without its verified snapshot the turn
		// does not run, rather than continue from another picture or none.
		return Message{}, ErrCanvasSourceMissing
	}
	if err := service.freezeSelectionMask(ctx, command, &command.Options); err != nil {
		return Message{}, err
	}
	// #709: a turn that is not a canvas turn freezes the board snapshot the
	// fallback tool reads; the board still takes no part in the turn itself.
	service.freezeCanvasContext(ctx, command, &command.Options)
	command.Options.Harness, err = service.freezeHarnessSnapshot(ctx, command.OwnerID, command.SessionID, command.Options.Selection)
	if err != nil {
		return Message{}, err
	}
	// The turn's model decision, from the session state frozen above and the
	// Catalog's availability now (#380 step 2). The plan is frozen with the
	// turn, so a later restart or a Catalog change does not change what the
	// turn runs; a plan that cannot serve what the turn itself asks for refuses
	// the turn here instead of failing minutes later at the tool.
	service.freezeTurnPlan(&command.Options)
	if plan := command.Options.TurnPlan; plan != nil && command.Options.SelectionMask != nil &&
		!plan.MaskCapable(string(generation.DomainImage)) {
		// The person circled a region to redraw and no available image model
		// can bind a mask: the mask can never be honoured, so the turn does not
		// start (#244, #380 step 2). A turn without a plan (no Catalog wired)
		// keeps the tool's own refusal.
		return Message{}, ErrSelectionMaskNoModel
	}
	answeredChoice := ""
	if command.ChoiceAnswer != nil {
		if err := service.answerChoice(ctx, command, user.ID, now); err != nil {
			if errors.Is(err, ErrChoiceClosed) {
				// Another server process may have taken the same keyed send
				// after the reads above: it answered the card and started the
				// key's turn. Answer that turn, not "card closed" (#665).
				if replayed, found, replayErr := service.replayTurnKey(ctx, command); found {
					return Message{}, &turnReplay{assistant: replayed, err: replayErr}
				}
			}
			return Message{}, err
		}
		answeredChoice = command.ChoiceAnswer.ChoiceID
	}
	stored, storedEvent, err := service.repository.StartTurn(
		ctx,
		command.OwnerID,
		user,
		assistant,
		event,
		Stream{
			SessionID:          command.SessionID,
			AssistantMessageID: assistant.ID,
			Status:             service.streamActive,
			// The session is busy while the turn of its stream is in one of
			// these states; a stream row left active by a finished turn is not.
			BusyTurnStates: []string{service.turnQueued, service.turnRunning, service.turnWaitingTask},
		},
		Turn{
			OwnerID:            command.OwnerID,
			SessionID:          command.SessionID,
			AssistantMessageID: assistant.ID,
			Options:            command.Options,
			State:              service.turnQueued,
			CreatedAt:          now,
			UpdatedAt:          now,
			Key:                service.turnKeyRecord(command, user, assistant, now),
		},
	)
	var taken *TurnKeyTakenError
	if errors.As(err, &taken) {
		// Another server process started the key's turn between the reads
		// above and this write: answer it the same way.
		replayed, _, replayErr := replayedTurn(taken.Existing, command)
		err = &turnReplay{assistant: replayed, err: replayErr}
	}
	if err == nil {
		service.streamMu.Lock()
		service.publishLocked(storedEvent)
		service.streamMu.Unlock()
	} else if answeredChoice != "" {
		// The turn did not start: the card stays answerable.
		_ = service.choices.ReopenChoice(ctx, command.OwnerID, command.SessionID, answeredChoice, user.ID)
	}
	return stored, err
}

// SetChoices installs the store of the in-chat choice cards (#321). Without
// it a turn that carries an answer is refused.
func (service *Service) SetChoices(store ChoiceStore, limit int) {
	service.choices, service.choiceLimit = store, limit
}

// SetSelfChecks installs the persisted 3D self-check store (#246). Without it
// the record route, record_self_check and the prompt injection stay
// unavailable; the read-only review tools keep working.
func (service *Service) SetSelfChecks(store SelfCheckStore, schema catalog.ChatSelfCheckSchema) {
	if store == nil {
		service.selfChecks = nil
		return
	}
	service.selfChecks = NewSelfCheckService(store, schema)
}

// SelfCheckService returns the installed self-check record service, or nil.
func (service *Service) SelfCheckService() *SelfCheckService {
	return service.selfChecks
}

// ListSelfChecks returns the owner's self-check records of one session. A
// missing or foreign session is ErrSessionNotFound.
func (service *Service) ListSelfChecks(ctx context.Context, ownerID, sessionID string) ([]SelfCheckRecord, error) {
	if service.selfChecks == nil {
		return nil, nil
	}
	owned, err := service.repository.OwnsSession(ctx, ownerID, sessionID)
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, ErrSessionNotFound
	}
	return service.selfChecks.List(ctx, ownerID, sessionID)
}

// SessionSelfCheckView returns what the owner's session shows about its 3D
// results' self-checks, including the models a branch inherited (#1400). A
// missing or foreign session is ErrSessionNotFound.
func (service *Service) SessionSelfCheckView(ctx context.Context, ownerID, sessionID string) ([]SessionSelfCheck, error) {
	if service.selfChecks == nil {
		return nil, nil
	}
	owned, err := service.repository.OwnsSession(ctx, ownerID, sessionID)
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, ErrSessionNotFound
	}
	return service.selfChecks.SessionView(ctx, ownerID, sessionID)
}

// selfCheckTurnPage is how many messages SelfCheckTurnStart reads per page,
// newest first, while it looks for the person's latest one. A turn is usually
// one user and one assistant message, but late approval results are posted as
// assistant messages without a user message, so the scan pages back until it
// finds one.
const selfCheckTurnPage = 8

// SelfCheckTurnStart returns when the person's latest message of the session
// was created: the point the self-check round, render and correction limits
// count from (#873). A message the service wrote itself, such as a production
// list runner's item turn, is not the person's (#962). Zero means the session
// has none, so the whole record counts. A missing or foreign session is ErrSessionNotFound.
func (service *Service) SelfCheckTurnStart(ctx context.Context, ownerID, sessionID string) (time.Time, error) {
	query := MessageListQuery{Limit: selfCheckTurnPage}
	for {
		page, err := service.repository.ListMessagesPage(ctx, ownerID, sessionID, query)
		if err != nil {
			return time.Time{}, err
		}
		for index := len(page.Messages) - 1; index >= 0; index-- {
			if page.Messages[index].Role == service.userRole && !page.Messages[index].ServerGenerated {
				return page.Messages[index].CreatedAt, nil
			}
		}
		if page.NextCursor == "" {
			return time.Time{}, nil
		}
		query.Before = page.NextCursor
	}
}

// SessionSelfChecks returns, for each listed task of the owner's session, the
// record that states its delivery state: the session's own concluded record,
// else the owner's newest concluded record of the task in another session (a
// branch's ancestor, #512), else the session's own record. A missing or foreign
// session is ErrSessionNotFound.
func (service *Service) SessionSelfChecks(ctx context.Context, ownerID, sessionID string,
	taskIDs []string) (map[string]SelfCheckRecord, error) {
	if service.selfChecks == nil {
		return map[string]SelfCheckRecord{}, nil
	}
	owned, err := service.repository.OwnsSession(ctx, ownerID, sessionID)
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, ErrSessionNotFound
	}
	return service.selfChecks.SessionRecords(ctx, ownerID, sessionID, taskIDs)
}

// SelfCheck returns one record of the owner's session, if any.
func (service *Service) SelfCheck(ctx context.Context, ownerID, sessionID, taskID string) (SelfCheckRecord, bool, error) {
	if service.selfChecks == nil {
		return SelfCheckRecord{}, false, nil
	}
	return service.selfChecks.Get(ctx, ownerID, sessionID, taskID)
}

// SelfCheckByTask returns the owner's newest self-check record of one task,
// across the owner's sessions. It deliberately checks no session ownership:
// the record may have been written in a branch or ancestor session, and the
// store scopes the read to the owner.
func (service *Service) SelfCheckByTask(ctx context.Context, ownerID, taskID string) (SelfCheckRecord, bool, error) {
	if service.selfChecks == nil {
		return SelfCheckRecord{}, false, nil
	}
	return service.selfChecks.SelfCheckByTask(ctx, ownerID, taskID)
}

// AttachSelfCheckHandles names the pictures one recorded check produced; the
// orchestrator calls it after the reply assigned the attachment handles.
func (service *Service) AttachSelfCheckHandles(ctx context.Context, ownerID, sessionID, taskID, tool string,
	handles []string) error {
	if service.selfChecks == nil {
		return nil
	}
	return service.selfChecks.AttachCheckHandles(ctx, ownerID, sessionID, taskID, tool, handles)
}

// ListChoices returns the session's cards, newest first. A missing or
// foreign session is ErrSessionNotFound.
func (service *Service) ListChoices(ctx context.Context, ownerID, sessionID string) ([]Choice, error) {
	if service.choices == nil {
		return nil, nil
	}
	owned, err := service.repository.OwnsSession(ctx, ownerID, sessionID)
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, ErrSessionNotFound
	}
	choices, err := service.choices.ListChoices(ctx, ownerID, sessionID, service.choiceLimit)
	if err != nil {
		return nil, err
	}
	service.moveRetiredChoiceSteps(choices)
	return choices, nil
}

// answerChoice answers the card this turn carries, bound to the turn's user
// message. Only an open card of this owner and session, and only one of its
// options (or its default when it offers one), is accepted.
func (service *Service) answerChoice(ctx context.Context, command StartTurn, messageID string, now time.Time) error {
	answer := *command.ChoiceAnswer
	if service.choices == nil || strings.TrimSpace(answer.ChoiceID) == "" {
		return ErrChoiceRejected
	}
	choice, err := service.choices.GetChoice(ctx, command.OwnerID, command.SessionID, answer.ChoiceID)
	if err != nil {
		return err
	}
	option, err := choice.Resolve(answer)
	if err != nil {
		return err
	}
	_, err = service.choices.AnswerChoice(ctx, command.OwnerID, command.SessionID, choice.ID, ChoiceRecord{
		OptionID: option.ID, UseDefault: answer.UseDefault, Source: ChoiceAnsweredOnCard, MessageID: messageID, AnsweredAt: now})
	return err
}

// SupersedeStaleChoices ends the cards an earlier reply left open when the
// person's own turn ends (#645). The person typed a new message instead of
// answering: during the turn the cards stay pending, so the Agent can still map
// the typed text to one (ChoiceAnsweredByAgent); whatever it did not map is
// superseded at the end, whether the turn completed, failed or was stopped.
// Only cards created no later than the turn started are touched, never the
// turn's own. A server-started turn (a plan continuation, a production-list
// item) is not the person's message and leaves the cards alone.
func (service *Service) SupersedeStaleChoices(ctx context.Context, turn Turn) error {
	if service.choices == nil || turn.Options.PlanContinuation != "" || turn.Options.AssetListItemID != "" ||
		turn.CreatedAt.IsZero() {
		return nil
	}
	return service.choices.SupersedeChoicesBefore(ctx, turn.OwnerID, turn.SessionID, turn.AssistantMessageID, turn.CreatedAt)
}

// SetAttachmentVerifier installs the verifier of structured attachment claims.
// Application assembly calls it once, before the service takes requests,
// because the verifier needs the reference resolver that is built after it.
func (service *Service) SetAttachmentVerifier(verifier AttachmentVerifier) {
	service.attachments = verifier
}

func (service *Service) RecoverTurns(ctx context.Context) ([]Turn, error) {
	return service.repository.ListTurns(
		ctx,
		[]string{service.turnQueued, service.turnRunning},
	)
}

// RunningTurns lists the turns whose state is running. The live reclaim of
// turns no worker holds reads them (#516).
func (service *Service) RunningTurns(ctx context.Context) ([]Turn, error) {
	return service.repository.ListTurns(ctx, []string{service.turnRunning})
}

func (service *Service) GetTurn(ctx context.Context, ownerID, sessionID, assistantID string) (Turn, error) {
	return service.repository.GetTurn(ctx, ownerID, sessionID, assistantID)
}

func (service *Service) ListWakeCandidates(ctx context.Context, cursor TurnPageCursor, limit int) ([]Turn, error) {
	return service.repository.ListTurnsPage(ctx, []string{service.turnWaitingTask, service.turnQueued}, cursor, limit)
}

func (service *Service) SaveTurnCheckpoint(ctx context.Context, turn Turn, state string, checkpoint TurnCheckpoint, allowStopped bool) (int64, error) {
	return service.repository.CompareAndSwapTurnCheckpoint(ctx, turn.OwnerID, turn.SessionID,
		turn.AssistantMessageID, turn.CheckpointVersion, turn.State, state, checkpoint, allowStopped, service.clock())
}

// TurnTerminalStates lists the configured turn states that end a turn: done and
// error (TurnStateTerminal reads the same two).
//
// Two checks rely on the turn states being exactly queued, running,
// waiting_task, done and error: the sweep's SQL (sqlite skillCardTurnCanAnswer,
// "not stopped and not one of these") and the HTTP consent check
// (httpapi agentGrantTurnActive, "not stopped and queued, running or
// waiting_task") must agree on which turn can still answer a three-view card
// (#765). A new turn state has to be added to both.
func (service *Service) TurnTerminalStates() []string {
	return []string{service.turnDone, service.turnError}
}

func (service *Service) TurnWaitingTaskState() string { return service.turnWaitingTask }
func (service *Service) TurnQueuedState() string      { return service.turnQueued }
func (service *Service) TurnRunningState() string     { return service.turnRunning }

// TurnStateTerminal reports whether state is one of the configured terminal
// turn states (done or error). The asset-list runner (#328) uses it to tell a
// finished item turn from one still queued, running or waiting for a Task.
func (service *Service) TurnStateTerminal(state string) bool {
	return state == service.turnDone || state == service.turnError
}

func (service *Service) RequestTurnStop(ctx context.Context, ownerID, sessionID string) (Turn, bool, error) {
	return service.repository.RequestTurnStop(ctx, ownerID, sessionID,
		[]string{service.turnQueued, service.turnRunning, service.turnWaitingTask}, service.clock())
}

// WaitingTurn returns the session's turn that is parked on its Tasks, if any
// (#137). A session has at most one active turn; the newest one wins should
// older data hold more.
func (service *Service) WaitingTurn(ctx context.Context, ownerID, sessionID string) (Turn, bool, error) {
	turns, err := service.repository.ListSessionTurns(ctx, ownerID, sessionID, []string{service.turnWaitingTask})
	if err != nil || len(turns) == 0 {
		return Turn{}, false, err
	}
	latest := turns[0]
	for _, turn := range turns[1:] {
		if turn.CreatedAt.After(latest.CreatedAt) {
			latest = turn
		}
	}
	return latest, true, nil
}

func (service *Service) TurnStopRequested(ctx context.Context, ownerID, sessionID, assistantMessageID string) (bool, error) {
	return service.repository.TurnStopRequested(ctx, ownerID, sessionID, assistantMessageID)
}

// MarkTurnRunning sets the turn running. It stores no end reason, so a turn
// that runs again loses the reason of its earlier end (#328).
// MarkTurnRunning sets a queued, running or waiting turn running. The write
// is conditional on that state (#665): a command that read the turn before it
// finished cannot reopen it; it gets ErrTurnStateChanged.
func (service *Service) MarkTurnRunning(
	ctx context.Context,
	assistantMessageID string,
) error {
	return service.repository.UpdateTurnState(
		ctx,
		assistantMessageID,
		service.turnRunning,
		"",
		service.clock(),
		service.turnQueued, service.turnRunning, service.turnWaitingTask,
	)
}

// FinishTurn ends the turn as failed or as a normal end. A caller that knows
// more about why the turn ended uses FinishTurnWithReason.
func (service *Service) FinishTurn(
	ctx context.Context,
	assistantMessageID string,
	failed bool,
) error {
	reason := TurnEndCompleted
	if failed {
		reason = TurnEndError
	}
	return service.FinishTurnWithReason(ctx, assistantMessageID, reason)
}

func (service *Service) DeleteMessage(
	ctx context.Context,
	ownerID string,
	sessionID string,
	messageID string,
) error {
	sessionFound, deleted, err := service.repository.DeleteMessage(
		ctx,
		ownerID,
		sessionID,
		messageID,
	)
	if err != nil {
		return err
	}
	if !sessionFound {
		return ErrSessionNotFound
	}
	if !deleted {
		return ErrMessageNotFound
	}
	return nil
}

// DeleteLastTurnMessage deletes one message of the turn the person replaces
// (#645: regenerate, or edit and resend). lastTurn names the messages of that
// turn still to delete, this one included; they must be exactly the session's
// last turn now: its last user message and every message after it. A page that
// is out of date (a newer turn, an extra reply it never read) is refused with
// ErrNotLastTurn and nothing is deleted. The check and the deletion hold the
// session's stream lock, so no turn starts between them.
func (service *Service) DeleteLastTurnMessage(
	ctx context.Context,
	ownerID string,
	sessionID string,
	messageID string,
	lastTurn []string,
) error {
	expected := map[string]bool{}
	for _, id := range lastTurn {
		if id = strings.TrimSpace(id); id != "" {
			expected[id] = true
		}
	}
	if !expected[messageID] {
		return ErrNotLastTurn
	}
	unlock, err := service.lockStreamSession(ctx, sessionID)
	if err != nil {
		return err
	}
	defer unlock()
	// The tail can only match when it is at most len(expected) long, so one
	// more message is enough to see the user message that opens it.
	page, err := service.repository.ListMessagesPage(ctx, ownerID, sessionID, MessageListQuery{Limit: len(expected) + 1})
	if err != nil {
		return err
	}
	start := -1
	for index := len(page.Messages) - 1; index >= 0; index-- {
		if page.Messages[index].Role == service.userRole {
			start = index
			break
		}
	}
	if start < 0 {
		return ErrNotLastTurn
	}
	tail := page.Messages[start:]
	if len(tail) != len(expected) {
		return ErrNotLastTurn
	}
	for _, message := range tail {
		if !expected[message.ID] {
			return ErrNotLastTurn
		}
	}
	return service.DeleteMessage(ctx, ownerID, sessionID, messageID)
}

func (service *Service) UpdateMessage(
	ctx context.Context,
	ownerID string,
	message Message,
) error {
	found, err := service.repository.UpdateMessage(
		ctx,
		ownerID,
		message,
		service.clock(),
	)
	if err != nil {
		return err
	}
	if !found {
		return ErrMessageNotFound
	}
	return nil
}

// PostAssistantMessage adds an assistant message to an existing session
// without a turn: the late result of an approval decided after its turn ended.
// The ID is chosen by the caller so a retry cannot post it twice; created is
// false when the message already exists. The message belongs to the owner's
// session or the call fails with ErrSessionNotFound.
func (service *Service) PostAssistantMessage(
	ctx context.Context,
	ownerID string,
	message Message,
) (Message, bool, error) {
	if ownerID == "" || message.ID == "" || message.SessionID == "" {
		return Message{}, false, ErrMessageNotFound
	}
	message.Role = service.assistantRole
	if message.CreatedAt.IsZero() {
		message.CreatedAt = service.clock()
	}
	created, err := service.repository.InsertMessageIfAbsent(ctx, ownerID, message, service.clock())
	if err != nil {
		return Message{}, false, err
	}
	return message, created, nil
}

func (service *Service) AppendEvent(
	ctx context.Context,
	event Event,
) (Event, error) {
	if event.CreatedAt.IsZero() {
		event.CreatedAt = service.clock()
	}
	unlock, err := service.lockStreamSession(ctx, event.SessionID)
	if err != nil {
		return Event{}, err
	}
	defer unlock()
	stored, err := service.repository.AppendEvent(ctx, event)
	if err == nil {
		service.streamMu.Lock()
		service.publishLocked(stored)
		service.streamMu.Unlock()
	}
	return stored, err
}

func (service *Service) ListEvents(
	ctx context.Context,
	ownerID string,
	sessionID string,
	fromID int64,
) ([]Event, error) {
	events, found, err := service.repository.ListEvents(
		ctx,
		ownerID,
		sessionID,
		fromID,
	)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrSessionNotFound
	}
	return events, nil
}

func (service *Service) Subscribe(
	ctx context.Context,
	ownerID string,
	sessionID string,
	fromID int64,
) (*Subscription, error) {
	unlock, err := service.lockStreamSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	stream, replay, sessionFound, streamFound, err :=
		service.repository.ReadStream(
			ctx,
			ownerID,
			sessionID,
			fromID,
			service.clock(),
		)
	if err != nil {
		return nil, err
	}
	if !sessionFound {
		return nil, ErrSessionNotFound
	}
	if !streamFound {
		return nil, ErrStreamNotFound
	}
	service.streamMu.Lock()
	defer service.streamMu.Unlock()
	events := make(chan Event, service.subscriberBufferSize)
	if service.subscribers[sessionID] == nil {
		service.subscribers[sessionID] = map[chan Event]struct{}{}
	}
	service.subscribers[sessionID][events] = struct{}{}
	subscription := &Subscription{
		Replay: replay,
		Events: events,
		Status: stream.Status,
	}
	subscription.close = func() {
		service.streamMu.Lock()
		defer service.streamMu.Unlock()
		if _, exists := service.subscribers[sessionID][events]; !exists {
			return
		}
		delete(service.subscribers[sessionID], events)
		if len(service.subscribers[sessionID]) == 0 {
			delete(service.subscribers, sessionID)
		}
		close(events)
	}
	return subscription, nil
}

func (service *Service) FinishStream(
	ctx context.Context,
	sessionID string,
	assistantMessageID string,
	failed bool,
) error {
	status := service.streamDone
	if failed {
		status = service.streamError
	}
	unlock, err := service.lockStreamSession(ctx, sessionID)
	if err != nil {
		return err
	}
	defer unlock()
	return service.repository.FinishStream(
		ctx,
		sessionID,
		assistantMessageID,
		status,
		service.clock().Add(service.streamCleanupTTL),
	)
}

func (service *Service) publishLocked(event Event) {
	for subscriber := range service.subscribers[event.SessionID] {
		select {
		case subscriber <- event:
		default:
			// Persistence precedes publication. An overflowing client reconnects
			// using its cursor and replays every event from the repository.
			delete(service.subscribers[event.SessionID], subscriber)
			close(subscriber)
		}
	}
	if len(service.subscribers[event.SessionID]) == 0 {
		delete(service.subscribers, event.SessionID)
	}
}

// NormalizeApprovalMode maps a stored mode to one the Schema offers; anything
// else reads as manual, the stricter mode.
func (service *Service) NormalizeApprovalMode(mode string) string {
	return service.approvalPolicy.NormalizeMode(mode)
}

// canvasSnapshotSelected reports whether the turn's verified selection carries
// a picture the client sent with it, not the session pick standing in for an
// empty selection (#266).
func canvasSnapshotSelected(options TurnOptions) bool {
	if options.SelectionPicked {
		return false
	}
	for _, attachment := range options.Selection {
		if attachment.Kind == AttachmentKindImage && attachment.URL != "" {
			return true
		}
	}
	return false
}
