package skillrun

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
)

var (
	ErrInvalid  = errors.New("skill run: invalid request")
	ErrMissing  = errors.New("skill run: not found")
	ErrConflict = errors.New("skill run: identity or revision conflict")
)

// StepPhase tracks only orchestration checkpoints. The Generation Task remains
// the sole authority for queued/running/materializing/terminal execution state.
type StepPhase string

const (
	Planned      StepPhase = "planned"
	Prepared     StepPhase = "prepared"
	GrantPending StepPhase = "grant_pending"
	TaskBound    StepPhase = "task_bound"
	OutputReady  StepPhase = "output_ready"
)

type ReviewStatus string

const (
	Unreviewed ReviewStatus = "unreviewed"
	Accepted   ReviewStatus = "accepted"
	Rejected   ReviewStatus = "rejected"
)

// Recipe is an immutable, versioned execution definition supplied by Product
// Schema. SkillRun does not guess prompts or translate a static gallery card
// into a paid workflow. A runtime resolver must supply a real recipe.
type Recipe struct {
	ID       string     `json:"id"`
	Revision string     `json:"revision"`
	Steps    []StepSpec `json:"steps"`
}

type StepSpec struct {
	Key              string                     `json:"key"`
	Label            string                     `json:"label"`
	Capability       generation.Capability      `json:"capability"`
	OfferingID       generation.OfferingID      `json:"offering_id"`
	OfferingRevision string                     `json:"offering_revision"`
	PromptTemplate   string                     `json:"prompt_template"`
	PromptParameter  string                     `json:"prompt_parameter,omitempty"`
	SourceParameter  string                     `json:"source_parameter,omitempty"`
	StaticInput      map[string]json.RawMessage `json:"static_input,omitempty"`
	OutputRole       string                     `json:"output_role"`
	// SourceStepKey is empty when the original source asset is used. A step
	// may consume only an earlier, locally materialized step output.
	SourceStepKey string `json:"source_step_key,omitempty"`
	// AdditionalSourceStepKeys are the earlier views the step takes besides the
	// SourceStepKey one, in this order after it (#1429): a perspective view is
	// drawn from the front and the left view together. Each must be accepted (or
	// replaced by the person) before the step starts, like the SourceStepKey one.
	AdditionalSourceStepKeys []string `json:"additional_source_step_keys,omitempty"`
	// IncludeSourceAsset makes the run's original source picture the step's
	// last reference, after the views it is drawn from (#409). A design sheet's
	// side views are drawn from the approved front view and the original
	// picture together; false keeps the one-source input. It requires a
	// SourceStepKey, so the single-source behavior is unchanged.
	IncludeSourceAsset bool `json:"include_source_asset,omitempty"`
	// Optional marks a step the run is complete without; it still starts
	// only when a person asks for it (#65). The first step is never optional.
	Optional bool `json:"optional,omitempty"`
	// SourceFromBoard says the run's original source picture came from the
	// board (#1214). It is frozen into the steps when the run is created, so a
	// view started later still records where its picture came from.
	SourceFromBoard bool `json:"source_from_board,omitempty"`
}

// SourceStepKeys are the earlier steps whose pictures this step is drawn from,
// in the order they are sent; empty for a step drawn from the original picture.
func (spec StepSpec) SourceStepKeys() []string {
	if spec.SourceStepKey == "" {
		return nil
	}
	return append([]string{spec.SourceStepKey}, spec.AdditionalSourceStepKeys...)
}

type Step struct {
	Spec StepSpec `json:"spec"`
	// Attempt counts restarts of the step: 0 for the original, then one more
	// for every restart after a failure or a denial. It selects the step's
	// paid identity (StepIdentityAt).
	Attempt           int                        `json:"attempt"`
	Phase             StepPhase                  `json:"phase"`
	PreparedInputID   generation.PreparedInputID `json:"prepared_input_id,omitempty"`
	PreparedInputHash string                     `json:"prepared_input_hash,omitempty"`
	GrantRequestID    string                     `json:"grant_request_id,omitempty"`
	TaskID            generation.TaskID          `json:"task_id,omitempty"`
	OutputAssetID     generation.AssetID         `json:"output_asset_id,omitempty"`
	Review            ReviewStatus               `json:"review"`
	ReviewedAt        *time.Time                 `json:"reviewed_at,omitempty"`
	// ReviewFindings are the failed checks a rejection was decided on (#691):
	// the measurements only, worded by the reader with its Schema. Empty for an
	// accepted or unreviewed step, a rejection by hand, and one made before
	// findings were stored. Never serialized: the public card reads the worded
	// threeview Slot.review_reasons instead.
	ReviewFindings []ReviewFinding `json:"-"`
	// ReplacementAssetID is an input asset the person put in place of the
	// step's output (#65). The attempt, grant and task stay as they were.
	ReplacementAssetID generation.AssetID `json:"replacement_asset_id,omitempty"`
}

// InFlight reports whether work is running on the step's behalf that deleting
// its session would cut off (#384, #430): a grant waiting for its decision or
// being claimed, a grant whose bound Task has not reached a terminal state, or
// a Task bound on the step that has not ended. Every other step is at rest. A
// run is in flight when any of its steps is. The Generation Task stays the only
// authority for Task state and the execution grant for the grant's, so the
// caller passes what it read: taskState is the step's own bound Task,
// grantTaskState the Task the step's grant binds (both empty when absent).
//
// A grant_pending step is at rest once its grant is approved: an approval has
// no Task yet (only a bound grant has one) and no terminal or expiry transition
// of its own, so counting it as in flight would make a session whose approved
// turn was stopped and never submitted undeletable forever. The submitting side
// is that session's own turn, which deletion interrupts and awaits. A bound
// grant is in flight only while its Task is not terminal: once the Task ended,
// the run holds a recoverable result or failure, yet there is no generation
// work left to cut off, and deleting the session is the person's explicit
// choice. A claimed grant is only visible inside the submission transaction and
// counts as work.
func (step Step) InFlight(taskState generation.TaskState, grantStatus executiongrant.Status, grantTaskState generation.TaskState) bool {
	switch step.Phase {
	case GrantPending:
		switch grantStatus {
		case executiongrant.Pending, executiongrant.Claimed:
			return true
		case executiongrant.Bound:
			return !grantTaskState.Terminal()
		default:
			return false
		}
	case TaskBound:
		return !taskState.Terminal()
	default:
		return false
	}
}

type Run struct {
	Harness               harness.Binding            `json:"harness,omitempty"`
	ID                    string                     `json:"id"`
	OwnerID               generation.OwnerID         `json:"-"`
	SessionID             string                     `json:"session_id"`
	RecipeID              string                     `json:"recipe_id"`
	RecipeRevision        string                     `json:"recipe_revision"`
	RecipeHash            string                     `json:"recipe_hash"`
	SelectedOfferingID    generation.OfferingID      `json:"selected_offering_id"`
	SourceAssetID         generation.AssetID         `json:"source_asset_id"`
	SourceTaskID          generation.TaskID          `json:"source_task_id,omitempty"`
	SourcePreparedInputID generation.PreparedInputID `json:"source_prepared_input_id,omitempty"`
	IdempotencyKey        string                     `json:"-"`
	RequestHash           string                     `json:"-"`
	Steps                 []Step                     `json:"steps"`
	CreatedAt             time.Time                  `json:"created_at"`
	UpdatedAt             time.Time                  `json:"updated_at"`
}

type CreateCommand struct {
	Harness               harness.Binding `json:"harness,omitempty"`
	OwnerID               generation.OwnerID
	SessionID             string
	RecipeID              string
	ExpectedRevision      string
	SelectedOfferingID    generation.OfferingID
	SourceAssetID         generation.AssetID
	SourceTaskID          generation.TaskID
	SourcePreparedInputID generation.PreparedInputID
	IdempotencyKey        string
	// SubjectType picks the recipe's subject constraint template (#243). An
	// empty value lets the resolver use its declared default.
	SubjectType string `json:"subject_type,omitempty"`
	// StaticInput is frozen into every step of the run next to the recipe's own
	// static input, before the recipe is hashed (#283): the three-view frame
	// follows the source picture, which only the run's creator knows. A key a
	// step already declares, or that names its prompt or source parameter, is
	// refused (ErrInvalid), so the recipe's own fields cannot be replaced.
	StaticInput map[string]json.RawMessage `json:"static_input,omitempty"`
	// SourceFromBoard says SourceAssetID came from the board (#1214).
	SourceFromBoard bool `json:"source_from_board,omitempty"`
}

type StepCommand struct {
	OwnerID generation.OwnerID
	RunID   string
	StepKey string
	// OperationID and IdempotencyKey bind one logical paid submission. They
	// must be persisted before a grant is requested and survive process death.
	OperationID    string
	IdempotencyKey string
}

type PreparedCommand struct {
	StepCommand
	PreparedInputID   generation.PreparedInputID
	PreparedInputHash string
}

type GrantCommand struct {
	StepCommand
	GrantRequestID string
}

type TaskCommand struct {
	StepCommand
	TaskID generation.TaskID
}

type OutputCommand struct {
	OwnerID generation.OwnerID
	RunID   string
	StepKey string
	AssetID generation.AssetID
}

// RestartCommand starts the next attempt of a step that ended without a
// result. Exactly one of FailedTaskID and DeniedGrantRequestID names what the
// attempt being replaced ended with; the store verifies it against the ledger.
type RestartCommand struct {
	OwnerID         generation.OwnerID
	RunID           string
	StepKey         string
	ExpectedAttempt int
	FailedTaskID    generation.TaskID
	DeniedGrantID   string
	// RejectedReview replaces a succeeded output the automatic consistency
	// check rejected (#243). Exactly one of FailedTaskID, DeniedGrantID and
	// this flag names why the attempt is replaced.
	RejectedReview bool
}

// ReplaceCommand puts an input asset of the owner in place of one step's
// output. The store refuses it while the step's approval or Task is still in
// flight, so a paid result is never overwritten while it is being made.
type ReplaceCommand struct {
	OwnerID generation.OwnerID
	RunID   string
	StepKey string
	AssetID generation.AssetID
	// KeepInputs are the steps drawn from this one that are being started right
	// now: their frozen input stays, because the approval about to be asked for
	// names it, and one approval identity cannot name a second input (#1429).
	KeepInputs []string
}

type ReviewCommand struct {
	OwnerID  generation.OwnerID
	RunID    string
	StepKey  string
	Decision ReviewStatus
	// Findings are stored with a rejection (#691); an acceptance has none.
	Findings []ReviewFinding
}

// ReviewFinding is one failed automatic check of a rejected output (#691):
// the check's name and its measurement, and the other view a mirror check
// compared it with. It holds no worded text: readers word it with the
// Schema's reasons, so a stored rejection follows the copy of the day.
type ReviewFinding struct {
	Check    string `json:"check"`
	Actual   string `json:"actual,omitempty"`
	Expected string `json:"expected,omitempty"`
	Partner  string `json:"partner,omitempty"`
}

// PendingGrant is the exact human-consent identity for one prepared recipe
// step. It carries no provider execution state; Generation remains its owner.
type PendingGrant struct {
	RunID             string
	StepKey           string
	GrantRequestID    string
	PreparedInputID   generation.PreparedInputID
	PreparedInputHash string
	OfferingID        generation.OfferingID
	OfferingRevision  string
	OperationID       string
	IdempotencyKey    string
}

// Execution is a frozen orchestration instruction for one recipe step. The
// caller still uses Generation.PrepareInput and ExecutionGrant; no paid work is
// issued by this package.
type Execution struct {
	Harness       harness.Binding `json:"harness,omitempty"`
	RunID         string
	OwnerID       generation.OwnerID
	SessionID     string
	Step          Step
	SourceAssetID generation.AssetID
	// AdditionalSourceAssetIDs are the step's references after SourceAssetID, in
	// the frozen order: the AdditionalSourceStepKeys views (#1429), then the
	// run's original picture for a recipe that declares IncludeSourceAsset
	// (#409). Empty keeps the one-source input.
	AdditionalSourceAssetIDs []generation.AssetID
	OperationID              string
	IdempotencyKey           string
	PlanStepID               string
}

type RecipeResolver interface {
	// The resolver validates the human-selected Offering and the subject type
	// against the recipe's Product Schema contract, then materializes concrete
	// step Offering IDs, revisions and prompts. This keeps recipes
	// provider-independent until creation. An empty subject type means the
	// declaration's default; unknown types are refused.
	ResolveRecipe(context.Context, string, generation.OfferingID, string) (Recipe, bool, error)
}

type Store interface {
	CreateSkillRun(context.Context, Run) (Run, error)
	GetSkillRun(context.Context, generation.OwnerID, string) (Run, error)
	GetSkillRunByIdempotency(context.Context, generation.OwnerID, string) (Run, error)
	GetSkillRunByTask(context.Context, generation.OwnerID, string, generation.TaskID) (Run, error)
	ListSkillRuns(context.Context, generation.OwnerID, string, string, int) ([]Run, error)
	PendingGrant(context.Context, generation.OwnerID, string) (PendingGrant, error)
	PendingGrants(context.Context, generation.OwnerID, string, int) ([]PendingGrant, error)
	AttachSkillPrepared(context.Context, PreparedCommand) (Run, error)
	AttachSkillGrant(context.Context, GrantCommand) (Run, error)
	BindSkillTask(context.Context, TaskCommand) (Run, error)
	RecordSkillOutput(context.Context, OutputCommand) (Run, error)
	ReviewSkillOutput(context.Context, ReviewCommand) (Run, error)
	// RestartSkillStep moves a failed or denied step to its next attempt. It
	// is a compare-and-set on the attempt number: a repeated request for an
	// attempt that was already replaced changes nothing.
	RestartSkillStep(context.Context, RestartCommand) (Run, error)
	// ReplaceSkillStepOutput records a replacement picture for one step.
	ReplaceSkillStepOutput(context.Context, ReplaceCommand) (Run, error)
}

// InputTemplate and provider parameters are deliberately absent from this
// ledger: actual input bytes are frozen by Generation.PreparedInput. Integrators
// must create that record from the recipe and verify the source asset before
// AttachSkillPrepared; the repository repeats the ownership/content checks.
