package skillrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
)

// GenerationGateway is the sole paid execution path. The Skill ledger does not
// own Provider state or inspect Provider-private data.
type GenerationGateway interface {
	PrepareInput(context.Context, generation.PrepareInputCommand) (generation.PreparedInput, error)
	GetPreparedInput(context.Context, generation.OwnerID, generation.PreparedInputID) (generation.PreparedInput, error)
	SubmitPrepared(context.Context, generation.SubmitPreparedCommand) (generation.Accepted, error)
	VerifyPreparedTaskReplay(context.Context, generation.SubmitPreparedCommand) (generation.Task, error)
	Get(context.Context, generation.OwnerID, generation.TaskID) (generation.Task, error)
	// AttemptRefetch says whether a failed attempt's result is being, or was,
	// fetched again for free.
	AttemptRefetch(context.Context, generation.OwnerID, generation.TaskID) (generation.RefetchEligibility, error)
}

type Runtime struct {
	Runs       *Service
	Generation GenerationGateway
	Grants     *executiongrant.Service
}

func NewRuntime(runs *Service, generationGateway GenerationGateway, grants *executiongrant.Service) (*Runtime, error) {
	if runs == nil || generationGateway == nil || grants == nil || grants.Grants == nil || grants.Prepared == nil {
		return nil, ErrInvalid
	}
	return &Runtime{Runs: runs, Generation: generationGateway, Grants: grants}, nil
}

func (r *Runtime) Create(ctx context.Context, cmd CreateCommand) (Run, error) {
	return r.Runs.Create(ctx, cmd)
}

func (r *Runtime) Get(ctx context.Context, owner generation.OwnerID, runID string) (Run, error) {
	return r.Runs.Get(ctx, owner, runID)
}

func (r *Runtime) List(ctx context.Context, owner generation.OwnerID, session, after string, limit int) ([]Run, error) {
	return r.Runs.List(ctx, owner, session, after, limit)
}

// ResolveAgentStep reads the first planner step and its exact grant. It never
// prepares or submits anything, including when submission accepted a Task but
// the Skill ledger binding failed. Stop uses the returned original step key.
func (r *Runtime) ResolveAgentStep(ctx context.Context, owner generation.OwnerID,
	session, runKey, turnID string,
) (Run, Execution, executiongrant.Grant, error) {
	return r.ResolveAgentStepAt(ctx, owner, session, runKey, turnID, "")
}

// ResolveAgentStepAt is ResolveAgentStep for a call whose Task may belong to
// any step of the run, not only the first (#243). An empty taskID keeps the
// first-step behavior. A redraw replaces the step's Task while the call keeps
// the one it started with, so a Task of an earlier attempt resolves to that
// attempt (earlierAgentAttempt). A task no attempt of the run binds is
// ErrMissing.
func (r *Runtime) ResolveAgentStepAt(ctx context.Context, owner generation.OwnerID,
	session, runKey, turnID, taskID string,
) (Run, Execution, executiongrant.Grant, error) {
	if !validID(session) || !validID(turnID) {
		return Run{}, Execution{}, executiongrant.Grant{}, ErrInvalid
	}
	run, err := r.Runs.GetByIdempotency(ctx, owner, runKey)
	if err != nil {
		return Run{}, Execution{}, executiongrant.Grant{}, err
	}
	if run.OwnerID != owner || run.SessionID != session || run.IdempotencyKey != runKey || len(run.Steps) == 0 {
		return Run{}, Execution{}, executiongrant.Grant{}, ErrConflict
	}
	stepKey := run.Steps[0].Spec.Key
	if taskID != "" {
		found := false
		for _, step := range run.Steps {
			if string(step.TaskID) == taskID {
				stepKey, found = step.Spec.Key, true
				break
			}
		}
		if !found {
			execution, grant, err := r.earlierAgentAttempt(ctx, run, turnID, taskID)
			if err != nil {
				return Run{}, Execution{}, executiongrant.Grant{}, err
			}
			return run, execution, grant, nil
		}
	}
	return r.resolveAgentStepKey(ctx, run, turnID, stepKey)
}

// resolveAgentStepKey reads the current attempt of one step of the run and
// verifies its exact grant (see ResolveAgentStep).
func (r *Runtime) resolveAgentStepKey(ctx context.Context, run Run, turnID, stepKey string) (Run, Execution, executiongrant.Grant, error) {
	owner, session := run.OwnerID, run.SessionID
	execution, err := r.Runs.ResolveExecution(ctx, owner, run.ID, stepKey)
	if err != nil {
		return Run{}, Execution{}, executiongrant.Grant{}, err
	}
	step := execution.Step
	if step.GrantRequestID == "" {
		if step.TaskID != "" || step.Phase == TaskBound || step.Phase == OutputReady {
			return Run{}, Execution{}, executiongrant.Grant{}, ErrConflict
		}
		return run, execution, executiongrant.Grant{}, nil
	}
	grant, err := r.Grants.Grants.GetExecutionGrant(ctx, string(owner), step.GrantRequestID)
	if err != nil {
		return Run{}, Execution{}, executiongrant.Grant{}, err
	}
	if grant.RequestID != step.GrantRequestID || grant.OwnerID != string(owner) || grant.SessionID != session ||
		grant.Source != executiongrant.AgentPending || grant.TriggerTurnID != turnID ||
		grant.PreparedInputID != string(step.PreparedInputID) || grant.PreparedInputHash != step.PreparedInputHash ||
		grant.OfferingID != string(step.Spec.OfferingID) || grant.OfferingRevision != step.Spec.OfferingRevision ||
		grant.OperationID != execution.OperationID || grant.IdempotencyKey != execution.IdempotencyKey ||
		grant.PlanStepID != execution.PlanStepID || grant.Harness != execution.Harness {
		return Run{}, Execution{}, executiongrant.Grant{}, ErrConflict
	}
	prepared, err := r.Generation.GetPreparedInput(ctx, owner, step.PreparedInputID)
	if err != nil {
		return Run{}, Execution{}, executiongrant.Grant{}, err
	}
	matches, err := MatchesFittedPreparedInput(step.Spec, frozenSources(run, execution, prepared.NormalizedInput),
		prepared.NormalizedInput, r.fittedSource(ctx, owner))
	if err != nil {
		return Run{}, Execution{}, executiongrant.Grant{}, err
	}
	if prepared.ID != step.PreparedInputID || prepared.OwnerID != owner || prepared.SessionID != session ||
		prepared.InputHash != step.PreparedInputHash || prepared.Capability != step.Spec.Capability ||
		prepared.OfferingID != step.Spec.OfferingID || prepared.OfferingRevision != step.Spec.OfferingRevision ||
		!matches ||
		(grant.Status == executiongrant.Bound && grant.TaskID == "") ||
		(step.TaskID != "" && (grant.Status != executiongrant.Bound || grant.TaskID != string(step.TaskID))) {
		return Run{}, Execution{}, executiongrant.Grant{}, ErrConflict
	}
	return run, execution, grant, nil
}

// earlierAgentAttempt finds the attempt a restart replaced whose Task is taskID.
// The step names only its current attempt, so the earlier one is read from its
// own grant (#1105) and must be this turn's Agent grant, bound to that very
// Task and naming the frozen input the Task was submitted with. ErrMissing
// means no earlier attempt of the run has the Task.
func (r *Runtime) earlierAgentAttempt(ctx context.Context, run Run, turnID, taskID string) (Execution, executiongrant.Grant, error) {
	none := executiongrant.Grant{}
	reader, ok := r.Grants.Grants.(executiongrant.OperationGrantReader)
	if !ok {
		return Execution{}, none, ErrMissing
	}
	for _, step := range run.Steps {
		for attempt := step.Attempt - 1; attempt >= 0; attempt-- {
			operation, key, planStep := StepIdentityAt(run.ID, step.Spec.Key, attempt)
			grant, found, err := reader.GetExecutionGrantByOperation(ctx, string(run.OwnerID), run.SessionID, operation, planStep)
			if err != nil {
				return Execution{}, none, err
			}
			if !found || grant.TaskID != taskID {
				continue
			}
			if grant.Status != executiongrant.Bound || grant.Source != executiongrant.AgentPending ||
				grant.OwnerID != string(run.OwnerID) || grant.SessionID != run.SessionID ||
				grant.TriggerTurnID != turnID || grant.IdempotencyKey != key || grant.Harness != run.Harness ||
				grant.OfferingID != string(step.Spec.OfferingID) || grant.OfferingRevision != step.Spec.OfferingRevision {
				return Execution{}, none, ErrConflict
			}
			prepared, err := r.Generation.GetPreparedInput(ctx, run.OwnerID, generation.PreparedInputID(grant.PreparedInputID))
			if err != nil {
				return Execution{}, none, err
			}
			if prepared.OwnerID != run.OwnerID || prepared.SessionID != run.SessionID ||
				prepared.InputHash != grant.PreparedInputHash || prepared.Capability != step.Spec.Capability ||
				prepared.OfferingID != step.Spec.OfferingID || prepared.OfferingRevision != step.Spec.OfferingRevision {
				return Execution{}, none, ErrConflict
			}
			replaced := Step{Spec: step.Spec, Attempt: attempt, Phase: TaskBound, Review: Unreviewed,
				PreparedInputID: prepared.ID, PreparedInputHash: prepared.InputHash,
				GrantRequestID: grant.RequestID, TaskID: generation.TaskID(taskID)}
			return Execution{Harness: run.Harness, RunID: run.ID, OwnerID: run.OwnerID, SessionID: run.SessionID,
				Step: replaced, OperationID: operation, IdempotencyKey: key, PlanStepID: planStep}, grant, nil
		}
	}
	return Execution{}, none, ErrMissing
}

// agentAttemptBefore finds the newest attempt this turn's Agent asked for of a
// step a person has started again on the card. Its approval was refused or its
// Task ended, or the step could not have been started again. ErrMissing means the
// turn never asked for the step.
func (r *Runtime) agentAttemptBefore(ctx context.Context, run Run, step Step, turnID string) (Execution, executiongrant.Grant, error) {
	reader, ok := r.Grants.Grants.(executiongrant.OperationGrantReader)
	if !ok {
		return Execution{}, executiongrant.Grant{}, ErrMissing
	}
	for attempt := step.Attempt - 1; attempt >= 0; attempt-- {
		operation, key, planStep := StepIdentityAt(run.ID, step.Spec.Key, attempt)
		grant, found, err := reader.GetExecutionGrantByOperation(ctx, string(run.OwnerID), run.SessionID, operation, planStep)
		if err != nil {
			return Execution{}, executiongrant.Grant{}, err
		}
		if !found || grant.Source != executiongrant.AgentPending || grant.TriggerTurnID != turnID {
			continue
		}
		if grant.IdempotencyKey != key || grant.Harness != run.Harness {
			return Execution{}, executiongrant.Grant{}, ErrConflict
		}
		return Execution{Harness: run.Harness, RunID: run.ID, OwnerID: run.OwnerID, SessionID: run.SessionID,
			Step:        Step{Spec: step.Spec, Attempt: attempt, GrantRequestID: grant.RequestID, TaskID: generation.TaskID(grant.TaskID)},
			OperationID: operation, IdempotencyKey: key, PlanStepID: planStep}, grant, nil
	}
	return Execution{}, executiongrant.Grant{}, ErrMissing
}

// OwnsPaidIdentity reports whether key is the paid identity of an attempt the
// run has made of one of its steps, the current one included.
func (run Run) OwnsPaidIdentity(key string) bool {
	for _, step := range run.Steps {
		for attempt := range step.Attempt + 1 {
			if _, own, _ := StepIdentityAt(run.ID, step.Spec.Key, attempt); own == key {
				return true
			}
		}
	}
	return false
}

// frozenSources are the pictures the frozen input of a step with an approval must
// hold: the step's sources now, except at the place of a view the person has
// replaced. The replacement may be newer than the frozen input, which keeps the
// picture it was approved with (#1429). AttachPrepared proved that picture when it
// was frozen, and the grant names exactly that input.
func frozenSources(run Run, execution Execution, normalized json.RawMessage) []generation.AssetID {
	spec, sources := execution.Step.Spec, execution.sources()
	var input map[string]json.RawMessage
	var frozen []generation.AssetID
	if json.Unmarshal(normalized, &input) != nil || json.Unmarshal(input[spec.SourceParameter], &frozen) != nil ||
		len(frozen) != len(sources) {
		return sources
	}
	for index, key := range spec.SourceStepKeys() {
		replaced := slices.ContainsFunc(run.Steps, func(step Step) bool {
			return step.Spec.Key == key && step.ReplacementAssetID != ""
		})
		if replaced && frozen[index] != "" {
			sources[index] = frozen[index]
		}
	}
	return sources
}

// ResolveAgentCurrentStep finds the run step whose Task is still in flight, so
// stopping a turn cancels the view the Agent is actually waiting for rather
// than only the first one (#243). A step that lost its Task binding is read by
// its bound grant. A view a person started on the card while the turn runs is not
// the turn's to cancel, so it is passed over. When nothing of the turn is in
// flight it falls back to the call's own Task (boundTaskID, which may be an
// attempt a redraw replaced), then to the first step, which is what Stop used
// before continuations existed, or to the turn's own last attempt of it when a
// person has started that step again.
func (r *Runtime) ResolveAgentCurrentStep(ctx context.Context, owner generation.OwnerID,
	session, runKey, turnID, boundTaskID string,
) (Run, Execution, executiongrant.Grant, error) {
	if !validID(session) || !validID(turnID) {
		return Run{}, Execution{}, executiongrant.Grant{}, ErrInvalid
	}
	run, err := r.Runs.GetByIdempotency(ctx, owner, runKey)
	if err != nil {
		return Run{}, Execution{}, executiongrant.Grant{}, err
	}
	if run.OwnerID != owner || run.SessionID != session || run.IdempotencyKey != runKey {
		return Run{}, Execution{}, executiongrant.Grant{}, ErrConflict
	}
	firstIsPersons := false
	for index, step := range run.Steps {
		taskID, person := step.TaskID, false
		if step.GrantRequestID != "" {
			grant, err := r.Grants.Grants.GetExecutionGrant(ctx, string(owner), step.GrantRequestID)
			if err != nil {
				return Run{}, Execution{}, executiongrant.Grant{}, err
			}
			person = grant.Source == executiongrant.HumanBrowser
			// The Task was accepted, but the step did not record it.
			if taskID == "" && grant.Status == executiongrant.Bound {
				taskID = generation.TaskID(grant.TaskID)
			}
		}
		if index == 0 {
			firstIsPersons = person
		}
		if taskID == "" || person {
			continue
		}
		task, err := r.Generation.Get(ctx, owner, taskID)
		if err != nil {
			return Run{}, Execution{}, executiongrant.Grant{}, err
		}
		switch task.State {
		case generation.TaskSucceeded, generation.TaskFailed, generation.TaskCanceled:
			continue
		}
		return r.resolveAgentStepKey(ctx, run, turnID, step.Spec.Key)
	}
	if boundTaskID != "" {
		run, execution, grant, err := r.ResolveAgentStepAt(ctx, owner, session, runKey, turnID, boundTaskID)
		if !errors.Is(err, ErrMissing) {
			return run, execution, grant, err
		}
	}
	if firstIsPersons {
		execution, grant, err := r.agentAttemptBefore(ctx, run, run.Steps[0], turnID)
		if err != nil {
			return Run{}, Execution{}, executiongrant.Grant{}, err
		}
		return run, execution, grant, nil
	}
	return r.ResolveAgentStep(ctx, owner, session, runKey, turnID)
}

// PrepareStep persists the frozen Generation input before any consent request.
// Repeated calls after restart recover that exact input.
func (r *Runtime) PrepareStep(ctx context.Context, owner generation.OwnerID, runID, stepKey string) (Run, generation.PreparedInput, error) {
	execution, err := r.Runs.ResolveExecution(ctx, owner, runID, stepKey)
	if err != nil {
		return Run{}, generation.PreparedInput{}, err
	}
	if execution.Step.PreparedInputID != "" {
		prepared, err := r.Generation.GetPreparedInput(ctx, owner, execution.Step.PreparedInputID)
		if err != nil {
			return Run{}, generation.PreparedInput{}, err
		}
		if prepared.InputHash != execution.Step.PreparedInputHash {
			return Run{}, generation.PreparedInput{}, ErrConflict
		}
		run, err := r.Runs.Get(ctx, owner, runID)
		return run, prepared, err
	}
	if execution.Step.Phase != Planned {
		return Run{}, generation.PreparedInput{}, ErrConflict
	}
	input, err := stepInput(execution.Step.Spec, execution.sources())
	if err != nil {
		return Run{}, generation.PreparedInput{}, err
	}
	prepared, err := r.Generation.PrepareInput(ctx, generation.PrepareInputCommand{
		OwnerID: owner, SessionID: execution.SessionID, Capability: execution.Step.Spec.Capability,
		OfferingID: execution.Step.Spec.OfferingID, Input: input, BoardAssets: execution.boardAssets(),
	})
	if err != nil {
		return Run{}, generation.PreparedInput{}, err
	}
	if prepared.OfferingRevision != execution.Step.Spec.OfferingRevision {
		return Run{}, generation.PreparedInput{}, ErrConflict
	}
	run, err := r.Runs.AttachPrepared(ctx, PreparedCommand{
		StepCommand: StepCommand{OwnerID: owner, RunID: runID, StepKey: stepKey,
			OperationID: execution.OperationID, IdempotencyKey: execution.IdempotencyKey},
		PreparedInputID: prepared.ID, PreparedInputHash: prepared.InputHash,
	})
	if err != nil {
		return Run{}, generation.PreparedInput{}, err
	}
	return run, prepared, nil
}

// stepInput freezes one step's provider input: the recipe prompt and the
// step's pictures in their order (StepSources). The same picture twice is
// refused, so a recipe cannot silently send one again.
func stepInput(spec StepSpec, sources []generation.AssetID) (json.RawMessage, error) {
	if spec.PromptParameter == "" || spec.SourceParameter == "" ||
		spec.PromptParameter == spec.SourceParameter || len(sources) == 0 {
		return nil, ErrInvalid
	}
	for index, source := range sources {
		if source == "" || slices.Contains(sources[:index], source) {
			return nil, ErrInvalid
		}
	}
	input := make(map[string]json.RawMessage, len(spec.StaticInput)+2)
	for key, value := range spec.StaticInput {
		if key == "" || key == spec.PromptParameter || key == spec.SourceParameter || !json.Valid(value) {
			return nil, ErrInvalid
		}
		input[key] = append(json.RawMessage(nil), value...)
	}
	prompt, _ := json.Marshal(spec.PromptTemplate)
	encodedAssets, _ := json.Marshal(sources)
	input[spec.PromptParameter] = prompt
	input[spec.SourceParameter] = encodedAssets
	encoded, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return encoded, nil
}

// MatchesPreparedInput checks the recipe-owned fields after Catalog
// normalization. Offering defaults may add fields, but no caller can replace
// the prompt or the source assets while retaining the Skill checkpoint.
func MatchesPreparedInput(spec StepSpec, sources []generation.AssetID, normalized json.RawMessage) bool {
	matches, _ := MatchesFittedPreparedInput(spec, sources, normalized, nil)
	return matches
}

// FittedSource names the input asset an owner's re-encoded copy was made
// from (#276); found is false for any asset that is not such a copy. It is
// the owner-scoped derivation record, never a guess from the input.
type FittedSource func(generation.AssetID) (source generation.AssetID, found bool, err error)

// MatchesFittedPreparedInput is MatchesPreparedInput for a kernel that may
// replace a source picture over its Offering's limits with a re-encoded copy
// before freezing it (#629): a source position holds either the expected
// asset or a copy the derivation record proves was made from it. Any other
// asset is still a mismatch. A nil fitted accepts only the exact assets.
func MatchesFittedPreparedInput(spec StepSpec, sources []generation.AssetID, normalized json.RawMessage,
	fitted FittedSource,
) (bool, error) {
	if spec.PromptParameter == "" || spec.SourceParameter == "" {
		return false, nil
	}
	var input map[string]json.RawMessage
	if err := json.Unmarshal(normalized, &input); err != nil {
		return false, nil
	}
	var prompt string
	if err := json.Unmarshal(input[spec.PromptParameter], &prompt); err != nil ||
		prompt != spec.PromptTemplate {
		return false, nil
	}
	var assets []generation.AssetID
	if err := json.Unmarshal(input[spec.SourceParameter], &assets); err != nil {
		return false, nil
	}
	if len(assets) != len(sources) {
		return false, nil
	}
	for index, asset := range assets {
		if asset == sources[index] {
			continue
		}
		if fitted == nil || asset == "" {
			return false, nil
		}
		origin, found, err := fitted(asset)
		if err != nil {
			return false, err
		}
		if !found || origin != sources[index] {
			return false, nil
		}
	}
	for key, value := range spec.StaticInput {
		var expected, actual any
		if json.Unmarshal(value, &expected) != nil ||
			json.Unmarshal(input[key], &actual) != nil ||
			!reflect.DeepEqual(expected, actual) {
			return false, nil
		}
	}
	return true, nil
}

// fittedInputs is the kernel's owner-scoped proof that a frozen input asset
// is a re-encoded copy of another (generation.Module implements it).
type fittedInputs interface {
	InputAssetDerivationSource(context.Context, generation.OwnerID, generation.AssetID) (generation.AssetID, bool, error)
}

// fittedSource reads the derivation proof through the gateway when it offers
// one; without it only the exact source assets match.
func (r *Runtime) fittedSource(ctx context.Context, owner generation.OwnerID) FittedSource {
	deriver, ok := r.Generation.(fittedInputs)
	if !ok {
		return nil
	}
	return func(id generation.AssetID) (generation.AssetID, bool, error) {
		return deriver.InputAssetDerivationSource(ctx, owner, id)
	}
}

// RequestGrant creates a pending, exact-input grant. Unless the session approval
// policy approves the step by itself, a separate authenticated human decision
// must approve it before SubmitStep can create a paid Task.
func (r *Runtime) RequestGrant(ctx context.Context, principal executiongrant.Principal, runID, stepKey string) (Run, executiongrant.Grant, error) {
	if principal.Source != executiongrant.HumanBrowser || principal.OwnerID == "" || principal.ActorID == "" {
		return Run{}, executiongrant.Grant{}, ErrInvalid
	}
	return r.requestGrant(ctx, principal, runID, stepKey, "", false)
}

// RequestAgentGrant records a pending proposal from the planner. The Agent
// cannot approve it; only the separate authenticated human decision endpoint
// can move the grant to approved before SubmitStep accepts a paid Task.
func (r *Runtime) RequestAgentGrant(ctx context.Context, owner generation.OwnerID, runID, stepKey,
	assistantMessageID string) (Run, executiongrant.Grant, error) {
	if owner == "" || !validID(assistantMessageID) {
		return Run{}, executiongrant.Grant{}, ErrInvalid
	}
	return r.requestGrant(ctx, executiongrant.Principal{OwnerID: string(owner), ActorID: "chat-agent",
		Source: executiongrant.AgentPending}, runID, stepKey, assistantMessageID, false)
}

// RequestAgentGrantWithBudget is RequestAgentGrant for an Agent step a budget
// continuation may run (#243): the grant records its budget eligibility, so
// session budget policy can approve it from the active plan. The Agent still
// never approves anything itself; a grant outside the plan stays pending.
func (r *Runtime) RequestAgentGrantWithBudget(ctx context.Context, owner generation.OwnerID, runID, stepKey,
	assistantMessageID string) (Run, executiongrant.Grant, error) {
	if owner == "" || !validID(assistantMessageID) {
		return Run{}, executiongrant.Grant{}, ErrInvalid
	}
	return r.requestGrant(ctx, executiongrant.Principal{OwnerID: string(owner), ActorID: "chat-agent",
		Source: executiongrant.AgentPending}, runID, stepKey, assistantMessageID, true)
}

func (r *Runtime) requestGrant(ctx context.Context, principal executiongrant.Principal, runID, stepKey,
	triggerTurnID string, budgetEligible bool,
) (Run, executiongrant.Grant, error) {
	owner := generation.OwnerID(principal.OwnerID)
	execution, err := r.Runs.ResolveExecution(ctx, owner, runID, stepKey)
	if err != nil {
		return Run{}, executiongrant.Grant{}, err
	}
	if execution.Step.GrantRequestID != "" {
		grant, err := r.Grants.Grants.GetExecutionGrant(ctx, principal.OwnerID, execution.Step.GrantRequestID)
		if err != nil {
			return Run{}, executiongrant.Grant{}, err
		}
		if grant.Source != principal.Source || grant.TriggerTurnID != triggerTurnID || grant.Harness != execution.Harness {
			return Run{}, executiongrant.Grant{}, ErrConflict
		}
		// The session policy decided this grant before it was recorded on the
		// step (below), so a replay never consults it again: a step that was
		// left to a person under one approval mode is not approved by a later
		// switch to another mode, only by the person on its card. This is the
		// generation tools' rule (PolicyEvaluated, #665).
		run, err := r.Runs.Get(ctx, owner, runID)
		return run, grant, err
	}
	if execution.Step.Phase != Prepared {
		return Run{}, executiongrant.Grant{}, ErrConflict
	}
	// Once the grant is stored the step must record it too (#1469): the sweep
	// closes only grants a step names, and one left behind refuses every later
	// start of the step. So a Stop does not end this halfway.
	if err := ctx.Err(); err != nil {
		return Run{}, executiongrant.Grant{}, err
	}
	ctx = context.WithoutCancel(ctx)
	grant, err := r.Grants.Prepare(ctx, executiongrant.PrepareCommand{
		Principal: principal, SessionID: execution.SessionID, Harness: execution.Harness,
		OfferingID:        string(execution.Step.Spec.OfferingID),
		OfferingRevision:  execution.Step.Spec.OfferingRevision,
		PreparedInputID:   string(execution.Step.PreparedInputID),
		PreparedInputHash: execution.Step.PreparedInputHash,
		IdempotencyKey:    execution.IdempotencyKey,
		OperationID:       execution.OperationID, PlanStepID: execution.PlanStepID,
		TriggerTurnID: triggerTurnID, BudgetEligible: budgetEligible,
	})
	if err != nil {
		return Run{}, executiongrant.Grant{}, err
	}
	// The session policy decides the grant before the step records it. Until
	// the step names the grant, no card shows it, and a restart in between
	// prepares the same grant again (Prepare is idempotent for one identity)
	// and repeats this decision: an approved grant stays approved, and a
	// pending one has never been in front of a person. Once the step records
	// it, the decision is final for the policy (#665). A step that needs a
	// human stays pending.
	requestID := grant.RequestID
	grant, policyErr := r.Grants.ApplyPolicy(ctx, grant)
	if policyErr != nil && !errors.Is(policyErr, executiongrant.ErrState) {
		return Run{}, executiongrant.Grant{}, policyErr
	}
	run, err := r.Runs.AttachGrant(ctx, GrantCommand{
		StepCommand: StepCommand{OwnerID: owner, RunID: runID, StepKey: stepKey,
			OperationID: execution.OperationID, IdempotencyKey: execution.IdempotencyKey},
		GrantRequestID: requestID,
	})
	if policyErr != nil {
		// The turn was stopped before the policy decided. The step names the
		// pending grant now, so the sweep denies it and a person can try again.
		return Run{}, executiongrant.Grant{}, errors.Join(policyErr, err)
	}
	return run, grant, err
}

func (r *Runtime) SubmitStep(ctx context.Context, owner generation.OwnerID, runID, stepKey string) (Run, generation.Accepted, error) {
	execution, err := r.Runs.ResolveExecution(ctx, owner, runID, stepKey)
	if err != nil {
		return Run{}, generation.Accepted{}, err
	}
	if execution.Step.TaskID != "" {
		if execution.Step.GrantRequestID != "" || !execution.Harness.IsZero() {
			verified, err := r.Generation.VerifyPreparedTaskReplay(ctx, generation.SubmitPreparedCommand{
				OwnerID: owner, SessionID: execution.SessionID, Harness: execution.Harness,
				PreparedInputID: execution.Step.PreparedInputID, IdempotencyKey: execution.IdempotencyKey,
				OperationID: execution.OperationID, PlanStepID: execution.PlanStepID, AuthorizationRef: execution.Step.GrantRequestID,
			})
			if err != nil {
				return Run{}, generation.Accepted{}, err
			}
			if verified.ID != execution.Step.TaskID || verified.OwnerID != owner || verified.SessionID != execution.SessionID {
				return Run{}, generation.Accepted{}, ErrConflict
			}
		}
		task, err := r.Generation.Get(ctx, owner, execution.Step.TaskID)
		if err != nil {
			return Run{}, generation.Accepted{}, err
		}
		if task.SessionID != execution.SessionID {
			return Run{}, generation.Accepted{}, ErrConflict
		}
		run, err := r.Runs.Get(ctx, owner, runID)
		return run, generation.Accepted{TaskID: task.ID, Replayed: true}, err
	}
	if execution.Step.Phase != GrantPending || execution.Step.GrantRequestID == "" {
		return Run{}, generation.Accepted{}, ErrConflict
	}
	grant, err := r.Grants.Grants.GetExecutionGrant(ctx, string(owner), execution.Step.GrantRequestID)
	if err != nil {
		return Run{}, generation.Accepted{}, err
	}
	if grant.Harness != execution.Harness {
		return Run{}, generation.Accepted{}, ErrConflict
	}
	if grant.Status != executiongrant.Approved && grant.Status != executiongrant.Bound {
		return Run{}, generation.Accepted{}, ErrConflict
	}
	// A retry accepted before a free refetch started is not paid for (#1421). Its
	// approval stays while the refetch runs and is given back once that delivered.
	// A bound grant already has its Task.
	var attempts []generation.TaskID
	if grant.Status == executiongrant.Approved {
		if err := r.holdSubmit(ctx, owner, execution, runID, grant.RequestID); err != nil {
			return Run{}, generation.Accepted{}, err
		}
		if attempts, err = r.attemptTasks(ctx, owner, execution.SessionID, runID, execution.Step); err != nil {
			return Run{}, generation.Accepted{}, err
		}
	}
	accepted, err := r.Generation.SubmitPrepared(ctx, generation.SubmitPreparedCommand{
		Harness: execution.Harness,
		OwnerID: owner, SessionID: execution.SessionID,
		PreparedInputID: execution.Step.PreparedInputID,
		IdempotencyKey:  execution.IdempotencyKey, OperationID: execution.OperationID,
		PlanStepID: execution.PlanStepID, AuthorizationRef: grant.RequestID, RetryOf: attempts,
	})
	if errors.Is(err, generation.ErrResultRefetched) {
		// The refetch started after it was asked for above (#1430).
		if held := r.holdSubmit(ctx, owner, execution, runID, grant.RequestID); held != nil {
			return Run{}, generation.Accepted{}, held
		}
		return Run{}, generation.Accepted{}, ErrRefetching
	}
	if err != nil {
		if generation.RefusedPermanently(err) || errors.Is(err, harness.ErrStale) {
			// The kernel refused this authorization for good before writing a
			// Task (a stale frozen input, #516, a stale harness, an input or
			// Offering it no longer accepts): deny the approval and give back
			// the plan reservation (and the 3D step) it holds (#665). The
			// grant is denied whoever approved it, so the step is not counted
			// as in flight and can be started again. Idempotent. A transient
			// refusal (an overlapping conversion, a full admission) keeps the
			// approval for the next submit.
			_ = r.Grants.AbandonRefusedGrant(context.WithoutCancel(ctx), string(owner), grant.RequestID)
		}
		return Run{}, generation.Accepted{}, err
	}
	run, err := r.Runs.BindTask(ctx, TaskCommand{
		StepCommand: StepCommand{OwnerID: owner, RunID: runID, StepKey: stepKey,
			OperationID: execution.OperationID, IdempotencyKey: execution.IdempotencyKey},
		TaskID: accepted.TaskID,
	})
	return run, accepted, err
}

// SyncOutput reads only the current Generation Task and records a locally
// materialized asset for the declared role. Pending or failed tasks remain
// visible as Tasks; they are not promoted to successful Skill outputs.
func (r *Runtime) SyncOutput(ctx context.Context, owner generation.OwnerID, runID, stepKey string) (Run, error) {
	execution, err := r.Runs.ResolveExecution(ctx, owner, runID, stepKey)
	if err != nil {
		return Run{}, err
	}
	if execution.Step.Phase == OutputReady {
		return r.Runs.Get(ctx, owner, runID)
	}
	if execution.Step.Phase != TaskBound || execution.Step.TaskID == "" {
		return Run{}, ErrConflict
	}
	task, err := r.Generation.Get(ctx, owner, execution.Step.TaskID)
	if err != nil {
		return Run{}, err
	}
	if task.SessionID != execution.SessionID || task.State != generation.TaskSucceeded {
		return Run{}, ErrConflict
	}
	for _, asset := range task.Assets {
		if asset.Role == execution.Step.Spec.OutputRole && asset.StorageKey != "" &&
			asset.SHA256 != "" && asset.Size > 0 {
			return r.Runs.RecordOutput(ctx, OutputCommand{
				OwnerID: owner, RunID: runID, StepKey: stepKey, AssetID: asset.ID,
			})
		}
	}
	return Run{}, ErrConflict
}

func (r *Runtime) Review(ctx context.Context, cmd ReviewCommand) (Run, error) {
	if err := ctx.Err(); err != nil {
		return Run{}, err
	}
	return r.Runs.Review(ctx, cmd)
}

// RestartStep starts the next attempt of a step whose previous attempt ended
// without a result: its Task failed with a retryable, unambiguous failure or
// was canceled, or its approval was denied. It prepares nothing and submits nothing; the next
// attempt is a planned step with its own paid identity, which goes through
// PrepareStep, a grant and SubmitStep like any other. A step that is still
// running, waiting for a decision or done is never restarted, nor is one whose
// result is being, or was, fetched again for free (RefetchHold).
//
// expectedAttempt is the attempt the caller saw. When the step has already
// moved past it, the request is a repeat of one that was served and the
// current run is returned unchanged.
func (r *Runtime) RestartStep(ctx context.Context, owner generation.OwnerID, runID, stepKey string,
	expectedAttempt int) (Run, error) {
	if expectedAttempt < 0 {
		return Run{}, ErrInvalid
	}
	run, err := r.Runs.Get(ctx, owner, runID)
	if err != nil {
		return Run{}, err
	}
	var step *Step
	for i := range run.Steps {
		if run.Steps[i].Spec.Key == stepKey {
			step = &run.Steps[i]
		}
	}
	if step == nil {
		return Run{}, ErrMissing
	}
	if step.Attempt > expectedAttempt {
		return run, nil
	}
	if step.Attempt < expectedAttempt {
		return Run{}, ErrConflict
	}
	if _, err := r.RefetchHold(ctx, owner, run.SessionID, runID, *step); err != nil {
		return Run{}, err
	}
	command := RestartCommand{OwnerID: owner, RunID: runID, StepKey: stepKey, ExpectedAttempt: expectedAttempt}
	switch {
	case step.Review == Rejected:
		// A finished picture the automatic consistency check rejected is made
		// again as the next attempt (#243). Its Task succeeded, so the failure
		// branches below do not apply.
		if step.TaskID == "" || step.Phase != OutputReady {
			return Run{}, ErrConflict
		}
		task, err := r.Generation.Get(ctx, owner, step.TaskID)
		if err != nil {
			return Run{}, err
		}
		if task.SessionID != run.SessionID || task.State != generation.TaskSucceeded {
			return Run{}, ErrConflict
		}
		command.RejectedReview = true
	case step.TaskID != "":
		task, err := r.Generation.Get(ctx, owner, step.TaskID)
		if err != nil {
			return Run{}, err
		}
		// A task the person canceled can be started again; a failed one only
		// when the person may retry a standalone task that failed so
		// (generation.UserRetryable, #1212): never an uncertain submission.
		restartable := task.State == generation.TaskCanceled ||
			(task.State == generation.TaskFailed && generation.UserRetryable(task.Failure))
		if task.SessionID != run.SessionID || !restartable {
			return Run{}, ErrConflict
		}
		command.FailedTaskID = task.ID
	case step.GrantRequestID != "" && step.Phase == GrantPending:
		grant, err := r.Grants.Grants.GetExecutionGrant(ctx, string(owner), step.GrantRequestID)
		if err != nil {
			return Run{}, err
		}
		if grant.Status != executiongrant.Denied {
			return Run{}, ErrConflict
		}
		command.DeniedGrantID = grant.RequestID
	default:
		return Run{}, ErrConflict
	}
	return r.Runs.RestartSkillStep(ctx, command)
}
