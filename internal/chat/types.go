package chat

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/harness/resolve"
	"github.com/LeXwDeX/Plinth/internal/project"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// MultiviewRequest is the person's structured request to make one 3D model
// from several views of one object (#65): the three-view card's button names
// its group and the exact picture of each view it showed; labelled uploads
// name no group. The service checks only its shape when the turn starts; the
// generation tool proves every picture against the owner, the session and the
// group before anything is prepared.
type MultiviewRequest struct {
	Group string          `json:"group,omitempty"`
	Model string          `json:"model"`
	Views []MultiviewView `json:"views"`
}

// MultiviewView is one picture of a MultiviewRequest and its view key. TaskID
// is empty for an input asset (an upload).
type MultiviewView struct {
	View    string `json:"view"`
	TaskID  string `json:"task_id,omitempty"`
	AssetID string `json:"asset_id"`
}

// MaximumMultiviewViews bounds a MultiviewRequest; a multiview Offering takes
// at most five pictures (Rodin, #1392).
const MaximumMultiviewViews = 5

// Valid reports whether the request has the shape the tool can resolve: a
// model, one to five views and a picture for each. A three-view group has each
// view once; whether labelled uploads may name a view twice, and how few and how
// many pictures a model takes, is the model's own rule, which the turn's start
// and the generation tool check (#752, #1392).
func (request MultiviewRequest) Valid() bool {
	if strings.TrimSpace(request.Model) == "" || len(request.Views) < 1 || len(request.Views) > MaximumMultiviewViews {
		return false
	}
	seen := map[string]bool{}
	for _, view := range request.Views {
		if strings.TrimSpace(view.View) == "" || strings.TrimSpace(view.AssetID) == "" ||
			(request.Group != "" && seen[view.View]) {
			return false
		}
		seen[view.View] = true
	}
	return true
}

type TurnOptions struct {
	// Harness is read from the authenticated session when a new turn starts.
	// It stays frozen across restarts. Nil denotes a historical turn or a
	// service without Harness assembly; recovery must never replace it.
	Harness *resolve.Snapshot `json:"Harness,omitempty"`
	// StyleLock is the session lock snapshot frozen when the turn starts. The
	// generation tool never reads the mutable session row for a running turn.
	StyleLock StyleLock
	// ProjectID is the owner project the session belonged to when the turn
	// started (#240), empty outside a project. ProjectContext is the frozen
	// project snapshot: style guide, conventions and @projectN assets. A turn
	// never reads the mutable project rows.
	ProjectID      string          `json:"ProjectID,omitempty"`
	ProjectContext *ProjectContext `json:"ProjectContext,omitempty"`
	// CanvasContext is the workspace board snapshot frozen when a turn that is
	// not a canvas turn starts (#709): the layers view_canvas reads and
	// the @canvasN handles it names. Nil on a canvas turn and when the board
	// reading is off; a turn never reads the mutable board rows.
	CanvasContext *CanvasContext `json:"CanvasContext,omitempty"`
	// VisualAnchors is the session's reference-backed identity and style anchor
	// snapshot frozen when the turn starts (#250). A running turn never reads
	// the mutable session row, so an anchor edit cannot change a frozen task.
	VisualAnchors []VisualAnchor `json:"VisualAnchors,omitempty"`
	// StyleLockSkipped is the person's one-turn exemption. It is frozen with
	// the turn and is never inferred from the Agent's request.
	StyleLockSkipped bool `json:"StyleLockSkipped,omitempty"`
	CreativeDomain   string
	AspectRatio      string
	PoseMode         string
	AIModel          string
	Size             string
	ImageSize        string
	Parameters       map[string]json.RawMessage
	SkillID          string
	SkillName        string
	// SkillCarried marks a SkillID the service took from the turn that opened
	// the answered card or proposed the approved plan (#1447), never from the
	// request: Process drops one that cannot go on (carriedSkillOptions), and a
	// style Skill gives way to the model and price the person decided on.
	SkillCarried          bool `json:"SkillCarried,omitempty"`
	ReferenceImageIndices []int
	// DomainModels is the model the user picked in each workspace domain. The
	// workspace domain in view (CreativeDomain) is only a hint; a tool of the
	// other domain uses the model chosen for its own domain.
	DomainModels map[string]string `json:"DomainModels,omitempty"`
	// RetiredModels records the picks of retired generation models the
	// service moved to their successors when the turn started (#329
	// follow-up); AIModel and DomainModels already name the successors.
	RetiredModels []RetiredModelSwitch `json:"RetiredModels,omitempty"`
	// Selection is the objects the user had selected on the workspace when the
	// turn was sent. The server verified each one for the owner and session
	// and gave it a handle; the Agent reads it as the "current selection".
	Selection []Attachment `json:"Selection,omitempty"`
	// AttachmentPurposes maps server-assigned image handles to the requested roles.
	AttachmentPurposes map[string]string `json:"AttachmentPurposes,omitempty"`
	// SelectionPicked marks a Selection that is the session's picked candidate
	// ("选用") rather than something the client selected on the workspace.
	SelectionPicked bool `json:"SelectionPicked,omitempty"`
	// UnavailableModels are the `@` tokens of the message that claimed a 3D
	// model the server could not verify for this owner and session (#1461).
	// The text keeps them as written; the Agent is told they name nothing.
	UnavailableModels []string `json:"UnavailableModels,omitempty"`
	// SelectionMask is the selection mask of this canvas turn (#244), frozen
	// when the turn starts after the service verified the mask asset for the
	// owner, measured its pixel size, bounding box and coverage, and required
	// the size to equal the artboard snapshot. A mask that does not hold
	// refuses the turn; it is never dropped like an attachment claim.
	SelectionMask *SelectionMask `json:"SelectionMask,omitempty"`
	// Locale is the UI locale of the request that started the turn, frozen
	// so the reply, the title and the server's own messages in the turn use
	// it across restarts. Empty is the default locale.
	Locale string `json:"Locale,omitempty"`
	// InputSource is the source the person chose for the turn, verified and
	// frozen by the service (#266). The canvas value means Selection holds the
	// artboard snapshot taken at send time; generation tools that read images
	// then use it whatever the Agent named. Empty: no declared source.
	InputSource string `json:"InputSource,omitempty"`
	// Multiview is the person's structured multiview request (#65), frozen
	// with the turn. Nil for an ordinary turn.
	Multiview *MultiviewRequest `json:"Multiview,omitempty"`
	// AgentScope is the session's Agent scope when the turn started. The
	// service reads it from the stored session, never from the request, and the
	// turn keeps it across restarts: the tool list, the system context and the
	// server-side tool check of the whole turn use this one value. Empty (a
	// turn stored before scopes existed) means the Schema default.
	AgentScope string `json:"AgentScope,omitempty"`
	// Model and ReasoningEffort are the chat model and the thinking level of
	// the turn, frozen by the service from the stored session when the turn
	// starts and kept across restarts (#322). Every model request of the turn
	// uses them. Empty Model (a turn stored before #322) is the deployment's
	// model; empty ReasoningEffort sends the model profile's default.
	Model           string `json:"Model,omitempty"`
	ReasoningEffort string `json:"ReasoningEffort,omitempty"`
	// FollowUpReasoningEffort is the thinking level of the turn's rounds
	// after its tool results came back, frozen with the turn (#638): the
	// person's chosen level when the session has one, else the level the model
	// profile declares for turn_efforts.tool_followup. Empty (a turn stored
	// before it) sends ReasoningEffort; the first round always does.
	FollowUpReasoningEffort string `json:"FollowUpReasoningEffort,omitempty"`
	// ModelConnection is the connection that serves Model (#322 Scope 5);
	// empty (a turn stored before it, or a deployment with one model) is the
	// deployment's own connection.
	ModelConnection string `json:"ModelConnection,omitempty"`
	// Thinking is the thinking contract of the turn's model, frozen when the
	// turn starts: the wire it is served on, how it carries its thinking and
	// whether its vendor requires the reasoning of a tool loop back (#377). A
	// turn keeps it across restarts, so a Catalog that changed under a running
	// or recovered turn cannot change how that turn's reasoning is sent. Nil (a
	// turn stored before it) leaves the deployment's current profile deciding.
	Thinking *agents.Thinking `json:"Thinking,omitempty"`
	// ProductionBrief is the session's production brief when the turn started
	// (#103). The service reads it from the stored session, never from the
	// request, and freezes it with the turn. Nil or empty is no brief.
	ProductionBrief ProductionBrief `json:"ProductionBrief,omitempty"`
	// ExplicitModel3D is the 3D model the person explicitly picked in this
	// session (#103). While set it is locked: a production purpose and an
	// Agent-named model cannot replace it.
	ExplicitModel3D string `json:"ExplicitModel3D,omitempty"`
	// ExplicitModelImage is the 2D model the person explicitly picked in this
	// session (#239). While set it is locked: a 2D purpose and an Agent-named
	// model cannot replace it.
	ExplicitModelImage string `json:"ExplicitModelImage,omitempty"`
	// PlanContinuation is the production plan this turn runs: the server
	// started it when the person approved the plan (#134). Only the service
	// sets it; a request never does. Empty for an ordinary turn.
	PlanContinuation string `json:"PlanContinuation,omitempty"`
	// AssetListItemID is the production-list item this turn runs (#328). Only
	// StartItemTurn sets it; a request never does. Empty for an ordinary turn.
	AssetListItemID string `json:"AssetListItemID,omitempty"`
	// AssetListReferences is the item's references frozen with the turn
	// (#328). Only the service sets it; a request never does. The Agent reads
	// the frozen copy, so an item edit cannot change a running turn.
	AssetListReferences []project.Reference `json:"AssetListReferences,omitempty"`
	// TurnPlan is the turn's model decision, computed by the service from the
	// frozen session state and the Catalog's availability when the turn starts
	// and read by the generation tools and the production plan instead of
	// resolving the same layers again (#380 step 2). Nil for a turn stored
	// before it and for a service with no Catalog wired.
	TurnPlan *TurnPlan `json:"TurnPlan,omitempty"`
}

// SelectionMaskRef is the client's claim about the selection mask of a canvas
// turn (#244): one of its own input assets. It is untrusted until the service
// measures it for the owner.
type SelectionMaskRef struct {
	MaskAssetID string
}

// SelectionMask is the frozen selection mask of a canvas turn (#244). The mask
// is a picture the size of the artboard snapshot; its transparent pixels are
// the region the person selected to redraw and its opaque pixels are kept.
// Width and Height are the measured pixel size, BBox the inclusive pixel box
// x0,y0,x1,y1 of the transparent region (all zero when nothing is selected)
// and Coverage its share of the picture in [0,1].
type SelectionMask struct {
	MaskAssetID string  `json:"MaskAssetID"`
	Width       int     `json:"Width"`
	Height      int     `json:"Height"`
	BBox        [4]int  `json:"BBox"`
	Coverage    float64 `json:"Coverage"`
}

// Editable reports whether the mask selects any pixel at all.
func (mask SelectionMask) Editable() bool {
	return mask.BBox[2] >= mask.BBox[0] && mask.BBox[3] >= mask.BBox[1] && mask.Coverage > 0
}

type Turn struct {
	OwnerID            string
	SessionID          string
	AssistantMessageID string
	Options            TurnOptions
	State              string
	StopRequested      bool
	Checkpoint         TurnCheckpoint
	CheckpointVersion  int64
	CreatedAt          time.Time
	UpdatedAt          time.Time
	// EndReason is the Schema string (application.chat.state.turn_end_reasons)
	// of why the turn ended (#328). Empty while the turn runs, for a turn that
	// ended before reasons were recorded, and when the Schema declares none.
	EndReason string
	// Key is the record of the Idempotency-Key the turn was started with
	// (#665). Repository.StartTurn writes it with the turn; no read of a turn
	// returns it.
	Key *TurnKey
}

// TurnCheckpoint is the durable continuation of one assistant tool round.
// Request already contains completed earlier rounds; Completed contains only
// this round's tool replies, in call order. A waiting call is never completed.
type TurnCheckpoint struct {
	Configuration *AgentConfigurationSnapshot `json:"configuration,omitempty"`
	Round         int                         `json:"round"`
	Assistant     Message                     `json:"assistant"`
	Request       agents.Request              `json:"request"`
	Completion    agents.Completion           `json:"completion"`
	Completed     []agents.Message            `json:"completed,omitempty"`
	ImageURLs     []string                    `json:"image_urls,omitempty"`
	// MalformedCalls lists the calls of this round whose arguments the model
	// wrote as invalid JSON (#378). Completion holds them with an empty object
	// as arguments, never the raw text; the round answers each of them with the
	// Schema's error text instead of running the tool, also after a restart.
	MalformedCalls []string `json:"malformed_calls,omitempty"`
	// InvalidJSONCalls are the MalformedCalls whose arguments were not valid
	// JSON at all (#665): their result says so instead of naming a field the
	// empty object put in their place lacks. A checkpoint of an earlier
	// version lacks the list; its calls get the declaration's text.
	InvalidJSONCalls []string `json:"invalid_json_calls,omitempty"`
	// UnexecutedCalls lists the calls of the whole turn, every round kept,
	// that were answered with a result instead of running a tool (#501): a
	// tool this reply is not offered, a scope refusal or invalid arguments.
	// Such a call never reached the tool, or the tool could not read its
	// arguments and stopped (#1428); it cannot have submitted a Task,
	// so a stop treats it as task-free. A checkpoint of an earlier version
	// lacks the list and keeps the stop's protective branch for its calls.
	UnexecutedCalls []string `json:"unexecuted_calls,omitempty"`
	// GenerationUnits holds, for every call of the whole turn (every round
	// kept) that counted against max_generation_calls_per_turn, the units it
	// added (#665). A restart, or an executor that no longer holds the turn,
	// rebuilds the count from it instead of from task-bound calls only. A
	// checkpoint of an earlier version lacks it; its task-bound calls count
	// one each.
	GenerationUnits map[string]int `json:"generation_units,omitempty"`
	// Waiting lists the calls of this round that have no receipt yet: tasks
	// in flight and submissions queued for a retry. It replaces the single
	// WaitingTaskID/WaitingCallID/WaitDeadline of older checkpoints.
	Waiting []WaitingCall `json:"waiting,omitempty"`
	// WaitingTaskID, WaitingCallID and WaitDeadline are the single-call format
	// that checkpoints of earlier versions still hold. They are only read (see
	// WaitingCalls) and never written: SetWaiting clears them.
	WaitingTaskID string    `json:"waiting_task_id,omitempty"`
	WaitingCallID string    `json:"waiting_call_id,omitempty"`
	WaitDeadline  time.Time `json:"wait_deadline,omitempty"`
	HadToolError  bool      `json:"had_tool_error,omitempty"`
	// FailedSteps are the steps whose calls of this round returned a failed
	// result (#832), as failedStepName records them, in call order and without repeats. Each round starts a
	// new checkpoint, so a step that failed in an earlier round and was done
	// again in a later one is not listed. It is kept with the checkpoint so a
	// turn woken or restarted after the round still knows what failed.
	FailedSteps []string `json:"failed_steps,omitempty"`
	// ModelUses are the models the turn's finished generation steps ran on and
	// who chose them, for the reply's closing line (#810): one entry per call
	// of the whole turn, every round kept, so a restart or a wake still has
	// them when the reply ends.
	ModelUses []ModelUse `json:"model_uses,omitempty"`
	// Claim is what the reply said it called by copying the platform's tool
	// note, and whether the Agent was already sent back for it (#1405).
	Claim *ToolClaim `json:"claim,omitempty"`
	// Background records that the person chose to stop waiting while the
	// Tasks of Waiting keep running (#137). The next Process of the turn ends
	// it without cancelling them, also after a restart, and a stop that comes
	// later no longer cancels them.
	Background bool `json:"background,omitempty"`
	// Unconfirmed lists the paid calls whose submission could be neither
	// confirmed nor ruled out, each with the time the turn first suspended on
	// it (#516). Replays look for the Task again; once the Agent request
	// timeout has passed since that time, the turn ends failed instead of
	// suspending once more. A Task that was accepted stays with the kernel.
	Unconfirmed []UnconfirmedCall `json:"unconfirmed,omitempty"`
}

// ModelUse is the model one finished generation step ran on and why it was
// chosen (#810). The strings are the Catalog's own text; the orchestrator
// translates them into the turn's locale when it writes the reply's line.
type ModelUse struct {
	// CallID is the tool call that ran the step; a replayed call replaces its
	// entry instead of adding a second one.
	CallID string `json:"call_id,omitempty"`
	// Model is the model's display name.
	Model string `json:"model"`
	// Source is who chose it, in the public vocabulary of model_choice: user
	// (the person's lock, request or approved plan), agent, profile or default.
	Source string `json:"source"`
	// Profile is the display name of the purpose that recommended it, and
	// Inferred says the Schema's default purpose stood in for a brief that
	// names none.
	Profile  string `json:"profile,omitempty"`
	Inferred bool   `json:"inferred,omitempty"`
}

// noteModelUse records the model a call's finished step ran on (#810), once per
// call.
func (checkpoint *TurnCheckpoint) noteModelUse(callID string, use *ModelUse) {
	if use == nil || use.Model == "" {
		return
	}
	entry := *use
	entry.CallID = callID
	for index := range checkpoint.ModelUses {
		if callID != "" && checkpoint.ModelUses[index].CallID == callID {
			checkpoint.ModelUses[index] = entry
			return
		}
	}
	checkpoint.ModelUses = append(checkpoint.ModelUses, entry)
}

// UnconfirmedCall is one entry of TurnCheckpoint.Unconfirmed.
type UnconfirmedCall struct {
	CallID string    `json:"call_id"`
	Since  time.Time `json:"since"`
}

// unconfirmedSince is when the turn first suspended on the call's unknown
// submission, if it did.
func (checkpoint TurnCheckpoint) unconfirmedSince(callID string) (time.Time, bool) {
	for _, entry := range checkpoint.Unconfirmed {
		if entry.CallID == callID {
			return entry.Since, true
		}
	}
	return time.Time{}, false
}

// clearUnconfirmed drops the call's entry once its outcome is known.
func (checkpoint *TurnCheckpoint) clearUnconfirmed(callID string) {
	checkpoint.Unconfirmed = slices.DeleteFunc(checkpoint.Unconfirmed, func(entry UnconfirmedCall) bool {
		return entry.CallID == callID
	})
	if len(checkpoint.Unconfirmed) == 0 {
		checkpoint.Unconfirmed = nil
	}
}

// WithoutRequests is what a turn keeps once it has ended (#382): the request
// with its messages and their base64 pictures is dropped, because no path
// resumes a turn that reached a terminal state. What stays is what a reader
// still needs: the frozen configuration snapshot the turn ran on, the round
// number, the assistant message, the round's completions and tool replies,
// the malformed calls and the waiting list. The checkpoint of a turn that
// never started carries nothing anyway. The reasoning a reply carried is
// dropped with them (#377): it is one model's thinking, no reader needs it
// once the turn has ended, and it is plaintext.
func (checkpoint TurnCheckpoint) WithoutRequests() TurnCheckpoint {
	checkpoint.Request = agents.Request{}
	checkpoint.ImageURLs = nil
	checkpoint.Completion = checkpoint.Completion.WithoutReasoning()
	return checkpoint
}

// markUnexecuted records that the call was answered without running a tool
// (#501). Callers record only a call with no Task bound: a bound Task is
// reconciled through its binding.
func (checkpoint *TurnCheckpoint) markUnexecuted(callID string) {
	if !slices.Contains(checkpoint.UnexecutedCalls, callID) {
		checkpoint.UnexecutedCalls = append(checkpoint.UnexecutedCalls, callID)
	}
}

// noteFailedStep records that a call of this round failed (#832), once per
// step.
func (checkpoint *TurnCheckpoint) noteFailedStep(name string) {
	if name != "" && !slices.Contains(checkpoint.FailedSteps, name) {
		checkpoint.FailedSteps = append(checkpoint.FailedSteps, name)
	}
}

// recordGenerationUnits keeps what a call added to the turn's generation
// count. A result that counted nothing leaves an earlier entry as it is.
func (checkpoint *TurnCheckpoint) recordGenerationUnits(callID string, units int) {
	if units <= 0 || callID == "" {
		return
	}
	if checkpoint.GenerationUnits == nil {
		checkpoint.GenerationUnits = map[string]int{}
	}
	checkpoint.GenerationUnits[callID] = units
}

// takeBackGenerationUnits drops the call's entry: the tool took the call back
// out of the turn's generation count (#665). An explicit removal, unlike a
// result that counted nothing, so a count an earlier suspension persisted is
// not added back for later calls.
func (checkpoint *TurnCheckpoint) takeBackGenerationUnits(callID string) {
	delete(checkpoint.GenerationUnits, callID)
	if len(checkpoint.GenerationUnits) == 0 {
		checkpoint.GenerationUnits = nil
	}
}

// priorGenerationUnits is the turn's generation count before callID: the
// recorded units of every other call, and one for each other task-bound call
// without a record (a checkpoint of an earlier version, or a count lost
// before it was saved).
func (checkpoint TurnCheckpoint) priorGenerationUnits(callID string, bound ...map[string]string) int {
	total := 0
	for id, units := range checkpoint.GenerationUnits {
		if id != callID {
			total += units
		}
	}
	counted := map[string]struct{}{}
	for _, tasks := range bound {
		for id := range tasks {
			if _, recorded := checkpoint.GenerationUnits[id]; recorded || id == callID {
				continue
			}
			if _, seen := counted[id]; !seen {
				counted[id] = struct{}{}
				total++
			}
		}
	}
	return total
}

// ownGenerationUnits is what the turn's generation count holds for callID
// itself; a task-bound call without a record counts one, as in
// priorGenerationUnits.
func (checkpoint TurnCheckpoint) ownGenerationUnits(callID string, bound bool) int {
	if units := checkpoint.GenerationUnits[callID]; units > 0 {
		return units
	}
	if bound {
		return 1
	}
	return 0
}

// WaitingCall is one call of a tool round that still lacks its receipt.
// With a TaskID it is a paid step in flight: the turn wakes once the Task is
// terminal or Deadline passed. Without one the generation kernel refused the
// submission for lack of admission room (nothing was submitted): the call is
// submitted again, with the same frozen idempotency key, once RetryAt passed,
// until Deadline (QueuedSince plus the Schema request timeout).
type WaitingCall struct {
	CallID      string    `json:"call_id"`
	TaskID      string    `json:"task_id,omitempty"`
	Deadline    time.Time `json:"deadline,omitempty"`
	RetryAt     time.Time `json:"retry_at,omitempty"`
	QueuedSince time.Time `json:"queued_since,omitempty"`
}

// WaitingCalls returns the calls the round waits for. A checkpoint of the
// single-call format reads as a list of one; the result is a copy.
func (checkpoint TurnCheckpoint) WaitingCalls() []WaitingCall {
	if len(checkpoint.Waiting) > 0 {
		return append([]WaitingCall(nil), checkpoint.Waiting...)
	}
	if checkpoint.WaitingTaskID != "" || checkpoint.WaitingCallID != "" {
		return []WaitingCall{{CallID: checkpoint.WaitingCallID, TaskID: checkpoint.WaitingTaskID,
			Deadline: checkpoint.WaitDeadline}}
	}
	return nil
}

// SetWaiting stores the waiting calls in the list format and clears the
// single-call fields, so a saved checkpoint is always of the new format.
func (checkpoint *TurnCheckpoint) SetWaiting(calls []WaitingCall) {
	checkpoint.Waiting = append([]WaitingCall(nil), calls...)
	checkpoint.WaitingTaskID, checkpoint.WaitingCallID, checkpoint.WaitDeadline = "", "", time.Time{}
}

type TurnPageCursor struct {
	CreatedAt          time.Time
	AssistantMessageID string
}

type Session struct {
	ID              string
	OwnerID         string
	OwnerName       string
	Title           string
	ParentSessionID string
	ParentMessageID string
	ParentTitle     string
	ParentDeleted   bool
	// BranchCanvasCopied, BranchSceneCopied and BranchCapturesCopied are set
	// only on the immediate branch creation result. They describe the current
	// state copied at creation time, not a point-in-time snapshot of the
	// selected message.
	//
	// BranchCanvasCopied is a bool; the 3D flags name whether a scene or a
	// capture was copied (a branch with neither remains a plain 2D branch).
	BranchCanvasCopied   bool
	BranchSceneCopied    bool
	BranchCapturesCopied bool
	// TitleSource is TitleSourcePending, TitleSourceAuto or TitleSourceUser.
	// It is storage state for the automatic summary and is not projected.
	TitleSource string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Messages    int
	// ApprovalMode is the session's paid-step approval mode ("auto"/"manual").
	ApprovalMode string
	// AgentScope is the session's Agent scope ("2d", "3d" or "auto"): which
	// tools the Agent may use. It is stored with the session.
	AgentScope string
	// Brief is the session's structured production brief (#103).
	Brief ProductionBrief
	// StyleLock is the session-level style lock. It is owner-scoped and is
	// projected only when the Catalog declares its session DTO field. Source
	// is the effective three-state origin (#240): project, session or off.
	StyleLock StyleLock
	// ProjectID is the owner project the session belongs to (#240); empty
	// means the session is unassigned.
	ProjectID string
	// StyleLockSource persists the three-state style source (#240). New
	// sessions default to "project"; upgraded sessions with an enabled lock
	// are backfilled to "session".
	StyleLockSource string
	// VisualAnchors are the session's reference-backed identity and style
	// anchors (#250). They are server-side only; the browser reads no anchor
	// projection.
	VisualAnchors []VisualAnchor
	// ExplicitModel3D is the 3D model the person explicitly picked in this
	// session (#103); empty means no explicit pick.
	ExplicitModel3D string
	// ExplicitModelImage is the 2D model the person explicitly picked in this
	// session (#239); empty means no explicit pick.
	ExplicitModelImage string
	// EstimatedCredits is the sum of the estimated credits of the tasks this
	// session has accepted. It is an estimate, never a settled charge.
	EstimatedCredits int
	PriceTotals      []schema.NativeAmount
	// UnreadTasks counts what the owner has not seen in this session since
	// they last viewed it (#1174): public Tasks that reached a terminal state
	// and execution requests still waiting for a decision. It is filled only
	// by the session list; the single-session read leaves it zero.
	UnreadTasks int
}

// Where a session title came from. Only a pending title may be replaced by
// the automatic summary; a title a person set is never overwritten.
const (
	TitleSourcePending = "pending"
	TitleSourceAuto    = "auto"
	TitleSourceUser    = "user"
)

type SessionListQuery struct {
	Search string
	Cursor string
	Limit  int
	// ExcludeSessionID leaves one session out of SessionPage.UnreadSessions,
	// so the caller can ask about the sessions other than the one being viewed.
	ExcludeSessionID string
}

type SessionPage struct {
	Sessions   []Session
	NextCursor string
	// Total is the number of the owner's sessions matching Search, independent
	// of Cursor and Limit. It answers how many sessions the list has, not how
	// many were loaded.
	Total int
	// UnreadSessions is the number of the owner's sessions with something unread
	// (#1174), independent of Search, Cursor and Limit; ExcludeSessionID is
	// the only session left out of it.
	UnreadSessions int
}

// MessageListQuery asks for the newest Limit messages of a session that come
// before Before (an opaque cursor from an earlier page; empty means the newest).
type MessageListQuery struct {
	Before string
	Limit  int
}

// MessagePage holds one page of messages in conversation order (oldest first).
// NextCursor reads the messages before this page; it is empty when there are
// none.
type MessagePage struct {
	Messages   []Message
	NextCursor string
}

type ToolCall struct {
	ID        string
	Name      string
	Arguments []byte
	TaskID    string
	// IdempotencyKey is frozen when the call is planned. Stop recovery uses it
	// even if the tool or its Offering later disappears from Product Schema.
	IdempotencyKey string
	// EstimatedCredits is the estimated credits of the accepted step (0 when
	// unknown). ApprovalSource says who approved it: "policy" or "human".
	EstimatedCredits int
	NativeQuote      *schema.NativeQuote
	ApprovalSource   string
	// Summary is the compact, display-ready result of a read-only tool (#103).
	// It is stored with the call and projected as the call's summary member; a
	// nil summary leaves the member out.
	Summary json.RawMessage
	// Background means the person stopped waiting for this call's Task and the
	// Task kept running after the turn ended (#137). A later turn lists such a
	// Task to the Agent while it still runs.
	Background bool
}

type Message struct {
	ID        string
	SessionID string
	Role      string
	Content   string
	ImageURLs []string
	ToolCalls []ToolCall
	// Attachments describe the images and models this message shows or sends
	// (platform IDs, lineage and the stable handle the Agent uses).
	Attachments []Attachment
	// Multiview is the structured multiview request a user message was sent
	// with (#65); regenerating the reply sends it again. Nil otherwise.
	Multiview *MultiviewRequest
	CreatedAt time.Time
	// ServerGenerated marks a user-role message the service wrote itself, not
	// the person: the text a production-list runner composes for each item turn
	// (#962). It is stored with the message. The self-check limits count from
	// the person's latest message, and a server-written one is not that.
	ServerGenerated bool
	// TurnActive is a read-time projection, never stored: Service.ListMessages
	// and ListMessagesPage set it on the assistant message of a turn that has
	// not ended (queued, running or waiting for its Tasks, #403). Stored text
	// cannot tell: the Orchestrator writes the real text and tool calls after
	// the first round while the turn keeps running. Excluded from the
	// checkpoint encoding, where Message is embedded.
	TurnActive bool `json:"-"`
}

type Image struct {
	URL    string
	TaskID string
}

// FrontendMessage 是稳定语义投影；旧 HTTP 字段名由 Product Schema 在
// transport 层映射，避免把历史 camelCase 字段重新固化为 Go 类型协议。
type FrontendMessage struct {
	ID                    string
	Role                  string
	Content               string
	Images                []Image
	IsPending             bool
	PendingTaskTypes      []string
	CreatedAtMilliseconds int64
}

type ProjectionPolicy struct {
	PendingContent   string
	ToolCapabilities map[string]string
}

type Event struct {
	ID        int64
	SessionID string
	Data      map[string]any
	CreatedAt time.Time
}

type Stream struct {
	AssistantMessageID string
	SessionID          string
	Status             string
	CleanupAt          *time.Time
	// BusyTurnStates is an input of StartTurn only: the turn states in which
	// the turn that owns the session's current stream still keeps the session
	// busy (#384). A stream row that says active while its turn is in any other
	// state is stale (its finishing write was late or lost) and does not
	// refuse the next turn. Empty keeps the older rule, where the stream row
	// alone decides.
	BusyTurnStates []string
}

type Subscription struct {
	Replay []Event
	Events <-chan Event
	Status string
	close  func()
	once   sync.Once
}

func (subscription *Subscription) Close() {
	if subscription != nil {
		subscription.once.Do(func() {
			if subscription.close != nil {
				subscription.close()
			}
		})
	}
}

// ModelFor returns the model the user chose for a workspace domain. The
// domain in view uses AIModel (the long-standing field); another domain uses
// its entry of DomainModels. An empty result means the user chose none there.
func (options TurnOptions) ModelFor(domain string) string {
	if domain == "" || options.CreativeDomain == "" || domain == options.CreativeDomain {
		return options.AIModel
	}
	return options.DomainModels[domain]
}

// ExplicitModelFor is the model the person explicitly locked for a workspace
// domain: the 2D pick for the image workspace, the 3D pick otherwise (#239).
func (options TurnOptions) ExplicitModelFor(domain string) string {
	if domain == "image" {
		return options.ExplicitModelImage
	}
	return options.ExplicitModel3D
}
