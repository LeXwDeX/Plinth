package skillrun

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/harness"
)

type Service struct {
	store   Store
	recipes RecipeResolver
}

func NewService(store Store, recipes RecipeResolver) (*Service, error) {
	if store == nil || recipes == nil {
		return nil, fmt.Errorf("%w: store and recipe resolver required", ErrInvalid)
	}
	return &Service{store: store, recipes: recipes}, nil
}

func (s *Service) Create(ctx context.Context, cmd CreateCommand) (Run, error) {
	if !cmd.Harness.Valid() || !validID(string(cmd.OwnerID)) || !validID(cmd.SessionID) || !validID(cmd.RecipeID) ||
		!validID(cmd.ExpectedRevision) || !validID(string(cmd.SelectedOfferingID)) ||
		!validID(string(cmd.SourceAssetID)) ||
		!validID(cmd.IdempotencyKey) {
		return Run{}, ErrInvalid
	}
	recipe, ok, err := s.recipes.ResolveRecipe(ctx, cmd.RecipeID, cmd.SelectedOfferingID, cmd.SubjectType)
	if err != nil {
		return Run{}, err
	}
	if !ok || recipe.ID != cmd.RecipeID || recipe.Revision != cmd.ExpectedRevision {
		return Run{}, ErrConflict
	}
	if recipe, err = withStaticInput(recipe, cmd.StaticInput); err != nil {
		return Run{}, err
	}
	recipe = withBoardSource(recipe, cmd.SourceFromBoard)
	if err := ValidateRecipe(recipe); err != nil {
		return Run{}, err
	}
	selectedUsed := false
	for _, step := range recipe.Steps {
		if step.OfferingID == cmd.SelectedOfferingID {
			selectedUsed = true
		}
	}
	if !selectedUsed {
		return Run{}, ErrConflict
	}
	recipeEncoded, err := json.Marshal(recipe)
	if err != nil {
		return Run{}, err
	}
	recipeDigest := sha256.Sum256(recipeEncoded)
	requestEncoded, err := json.Marshal(struct {
		OwnerID               generation.OwnerID         `json:"owner_id"`
		SessionID             string                     `json:"session_id"`
		RecipeHash            string                     `json:"recipe_hash"`
		SelectedOfferingID    generation.OfferingID      `json:"selected_offering_id"`
		SourceAssetID         generation.AssetID         `json:"source_asset_id"`
		SourceTaskID          generation.TaskID          `json:"source_task_id"`
		SourcePreparedInputID generation.PreparedInputID `json:"source_prepared_input_id"`
	}{cmd.OwnerID, cmd.SessionID, hex.EncodeToString(recipeDigest[:]), cmd.SelectedOfferingID, cmd.SourceAssetID,
		cmd.SourceTaskID, cmd.SourcePreparedInputID})
	if err != nil {
		return Run{}, err
	}
	if !cmd.Harness.IsZero() {
		requestEncoded, err = json.Marshal(struct {
			Request json.RawMessage `json:"request"`
			Harness harness.Binding `json:"harness"`
		}{requestEncoded, cmd.Harness})
		if err != nil {
			return Run{}, err
		}
	}
	requestDigest := sha256.Sum256(requestEncoded)
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Run{}, err
	}
	now := time.Now().UTC()
	run := Run{Harness: cmd.Harness,
		ID: "skill_" + hex.EncodeToString(nonce[:]), OwnerID: cmd.OwnerID,
		SessionID: cmd.SessionID, RecipeID: recipe.ID, RecipeRevision: recipe.Revision,
		RecipeHash: hex.EncodeToString(recipeDigest[:]), SourceAssetID: cmd.SourceAssetID,
		SelectedOfferingID: cmd.SelectedOfferingID,
		SourceTaskID:       cmd.SourceTaskID, SourcePreparedInputID: cmd.SourcePreparedInputID,
		IdempotencyKey: cmd.IdempotencyKey, RequestHash: hex.EncodeToString(requestDigest[:]),
		CreatedAt: now, UpdatedAt: now,
	}
	for _, spec := range recipe.Steps {
		run.Steps = append(run.Steps, Step{Spec: spec, Phase: Planned, Review: Unreviewed})
	}
	return s.store.CreateSkillRun(ctx, run)
}

// withStaticInput returns the recipe with extra static input frozen into every
// step. The steps get their own copy of the map: the resolver may hand out a
// map shared with the Schema. A key a step already declares is refused; the
// prompt and source parameter names are refused by ValidateRecipe.
func withStaticInput(recipe Recipe, extra map[string]json.RawMessage) (Recipe, error) {
	if len(extra) == 0 {
		return recipe, nil
	}
	steps := make([]StepSpec, len(recipe.Steps))
	for index, step := range recipe.Steps {
		merged := make(map[string]json.RawMessage, len(step.StaticInput))
		for key, value := range step.StaticInput {
			merged[key] = value
		}
		for key, value := range extra {
			if _, declared := merged[key]; declared {
				return Recipe{}, ErrInvalid
			}
			merged[key] = append(json.RawMessage(nil), value...)
		}
		step.StaticInput = merged
		steps[index] = step
	}
	recipe.Steps = steps
	return recipe, nil
}

// withBoardSource marks the steps that use the run's original source picture
// when that picture came from the board (#1214). Any other run keeps the
// recipe, and so its hash, as it was.
func withBoardSource(recipe Recipe, fromBoard bool) Recipe {
	if !fromBoard {
		return recipe
	}
	steps := append([]StepSpec(nil), recipe.Steps...)
	for index := range steps {
		steps[index].SourceFromBoard = steps[index].SourceStepKey == "" || steps[index].IncludeSourceAsset
	}
	recipe.Steps = steps
	return recipe
}

// boardAssets is the step's picture that came from the board: the run's
// original source, never a view another step made from it.
func (execution Execution) boardAssets() []generation.AssetID {
	switch additional := execution.AdditionalSourceAssetIDs; {
	case !execution.Step.Spec.SourceFromBoard:
		return nil
	case execution.Step.Spec.SourceStepKey == "":
		return []generation.AssetID{execution.SourceAssetID}
	case execution.Step.Spec.IncludeSourceAsset && len(additional) > 0:
		return []generation.AssetID{additional[len(additional)-1]}
	}
	return nil
}

// sources are the step's references in the order they are sent.
func (execution Execution) sources() []generation.AssetID {
	return append([]generation.AssetID{execution.SourceAssetID}, execution.AdditionalSourceAssetIDs...)
}

// StepSources is the one rule for which pictures a step is drawn from now, in
// the order they are sent: its SourceStepKey view (the run's original picture
// without one), its AdditionalSourceStepKeys views, then the original picture
// when IncludeSourceAsset asks for it. A picture the person put in place of a
// view is that view, whatever its own attempt did (#65, #243); a view that is
// neither replaced nor accepted refuses the step.
func StepSources(run Run, spec StepSpec) ([]generation.AssetID, error) {
	keys := spec.SourceStepKeys()
	if len(keys) == 0 {
		if spec.IncludeSourceAsset || len(spec.AdditionalSourceStepKeys) > 0 {
			return nil, ErrConflict
		}
		return []generation.AssetID{run.SourceAssetID}, nil
	}
	sources := make([]generation.AssetID, 0, len(keys)+1)
	for _, key := range keys {
		source := generation.AssetID("")
		for _, prior := range run.Steps {
			switch {
			case prior.Spec.Key != key:
			case prior.ReplacementAssetID != "":
				source = prior.ReplacementAssetID
			case prior.Phase == OutputReady && prior.Review == Accepted:
				source = prior.OutputAssetID
			}
		}
		if source == "" {
			return nil, ErrConflict
		}
		sources = append(sources, source)
	}
	if spec.IncludeSourceAsset {
		sources = append(sources, run.SourceAssetID)
	}
	return sources, nil
}

func (s *Service) Get(ctx context.Context, owner generation.OwnerID, runID string) (Run, error) {
	return s.store.GetSkillRun(ctx, owner, runID)
}

// GetByTask finds the run whose current step projects this Task.
func (s *Service) GetByTask(ctx context.Context, owner generation.OwnerID, session string, taskID generation.TaskID) (Run, error) {
	if !validID(string(owner)) || !validID(session) || !validID(string(taskID)) {
		return Run{}, ErrInvalid
	}
	return s.store.GetSkillRunByTask(ctx, owner, session, taskID)
}

// GetByIdempotency reads an existing run without resolving today's recipe or
// sources. A recovered paid call must retain its original execution identity.
func (s *Service) GetByIdempotency(ctx context.Context, owner generation.OwnerID, key string) (Run, error) {
	if !validID(string(owner)) || !validID(key) {
		return Run{}, ErrInvalid
	}
	return s.store.GetSkillRunByIdempotency(ctx, owner, key)
}

func (s *Service) List(ctx context.Context, owner generation.OwnerID, session, after string, limit int) ([]Run, error) {
	if !validID(string(owner)) || !validID(session) || limit < 1 || limit > 100 {
		return nil, ErrInvalid
	}
	return s.store.ListSkillRuns(ctx, owner, session, after, limit)
}

// PendingGrant returns the oldest owner/session-scoped grant awaiting human
// consent. The repository verifies the persisted run, step, and grant identities.
func (s *Service) PendingGrant(ctx context.Context, owner generation.OwnerID, session string) (PendingGrant, error) {
	if !validID(string(owner)) || !validID(session) {
		return PendingGrant{}, ErrInvalid
	}
	return s.store.PendingGrant(ctx, owner, session)
}

// PendingGrants is PendingGrant for the oldest limit of them, oldest first (#978).
func (s *Service) PendingGrants(ctx context.Context, owner generation.OwnerID, session string, limit int) ([]PendingGrant, error) {
	if !validID(string(owner)) || !validID(session) || limit < 1 {
		return nil, ErrInvalid
	}
	return s.store.PendingGrants(ctx, owner, session, limit)
}

func (s *Service) AttachPrepared(ctx context.Context, cmd PreparedCommand) (Run, error) {
	return s.store.AttachSkillPrepared(ctx, cmd)
}
func (s *Service) AttachGrant(ctx context.Context, cmd GrantCommand) (Run, error) {
	return s.store.AttachSkillGrant(ctx, cmd)
}
func (s *Service) BindTask(ctx context.Context, cmd TaskCommand) (Run, error) {
	return s.store.BindSkillTask(ctx, cmd)
}
func (s *Service) RecordOutput(ctx context.Context, cmd OutputCommand) (Run, error) {
	return s.store.RecordSkillOutput(ctx, cmd)
}
func (s *Service) RestartSkillStep(ctx context.Context, cmd RestartCommand) (Run, error) {
	reasons := 0
	if cmd.FailedTaskID != "" {
		reasons++
	}
	if cmd.DeniedGrantID != "" {
		reasons++
	}
	if cmd.RejectedReview {
		reasons++
	}
	if !validID(string(cmd.OwnerID)) || !validID(cmd.RunID) || !validID(cmd.StepKey) || cmd.ExpectedAttempt < 0 ||
		reasons != 1 {
		return Run{}, ErrInvalid
	}
	return s.store.RestartSkillStep(ctx, cmd)
}
func (s *Service) ReplaceStepOutput(ctx context.Context, cmd ReplaceCommand) (Run, error) {
	if !validID(string(cmd.OwnerID)) || !validID(cmd.RunID) || !validID(cmd.StepKey) || !validID(string(cmd.AssetID)) {
		return Run{}, ErrInvalid
	}
	return s.store.ReplaceSkillStepOutput(ctx, cmd)
}
func (s *Service) Review(ctx context.Context, cmd ReviewCommand) (Run, error) {
	return s.store.ReviewSkillOutput(ctx, cmd)
}

// ResolveExecution returns the exact source and paid-step identity after a
// fresh owner-scoped read. Dependent steps cannot consume an unreviewed or
// rejected output. AttachPrepared repeats this test in its write transaction.
func (s *Service) ResolveExecution(ctx context.Context, owner generation.OwnerID, runID, stepKey string) (Execution, error) {
	run, err := s.Get(ctx, owner, runID)
	if err != nil {
		return Execution{}, err
	}
	for _, step := range run.Steps {
		if step.Spec.Key != stepKey {
			continue
		}
		sources, err := StepSources(run, step.Spec)
		if err != nil {
			return Execution{}, err
		}
		op, key, planStep := StepIdentityAt(run.ID, stepKey, step.Attempt)
		return Execution{Harness: run.Harness, RunID: run.ID, OwnerID: owner, SessionID: run.SessionID,
			Step: step, SourceAssetID: sources[0], AdditionalSourceAssetIDs: sources[1:], OperationID: op,
			IdempotencyKey: key, PlanStepID: planStep}, nil
	}
	return Execution{}, ErrMissing
}

func ValidateRecipe(recipe Recipe) error {
	if !validID(recipe.ID) || !validID(recipe.Revision) || len(recipe.Steps) == 0 || len(recipe.Steps) > 16 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, step := range recipe.Steps {
		if !validID(step.Key) || !validID(step.Label) || !validID(string(step.Capability)) ||
			!validID(string(step.OfferingID)) || !validID(step.OfferingRevision) ||
			!validID(step.PromptTemplate) || !validID(step.OutputRole) || seen[step.Key] {
			return ErrInvalid
		}
		if (step.PromptParameter == "") != (step.SourceParameter == "") ||
			(step.PromptParameter != "" && (step.PromptParameter == step.SourceParameter ||
				!validID(step.PromptParameter) || !validID(step.SourceParameter))) {
			return ErrInvalid
		}
		for key, value := range step.StaticInput {
			if !validID(key) || key == step.PromptParameter || key == step.SourceParameter ||
				len(value) == 0 || !json.Valid(value) {
				return ErrInvalid
			}
		}
		if (step.SourceStepKey != "" && !seen[step.SourceStepKey]) || (step.Optional && len(seen) == 0) ||
			((step.IncludeSourceAsset || len(step.AdditionalSourceStepKeys) > 0) && step.SourceStepKey == "") {
			return ErrInvalid
		}
		used := map[string]bool{step.SourceStepKey: true}
		for _, key := range step.AdditionalSourceStepKeys {
			if !seen[key] || used[key] {
				return ErrInvalid
			}
			used[key] = true
		}
		seen[step.Key] = true
	}
	return nil
}

func validID(value string) bool { return value != "" && value == strings.TrimSpace(value) }

// StepIdentity yields stable keys from a persisted run and recipe step. The
// same keys are reused after a crash; a retry must never invent a paid step.
func StepIdentity(runID, stepKey string) (operationID, idempotencyKey, planStepID string) {
	return StepIdentityAt(runID, stepKey, 0)
}

// StepIdentityAt is the identity of one attempt of a step. Attempt 0 is the
// original step and hashes exactly as before, so stored runs keep their keys.
// A later attempt exists only after the earlier one ended without a result
// (its Task failed with a retryable, unambiguous failure, or its grant was
// denied); it never reuses the paid identity of the attempt it replaces.
func StepIdentityAt(runID, stepKey string, attempt int) (operationID, idempotencyKey, planStepID string) {
	material := runID + "\x00" + stepKey
	if attempt > 0 {
		material += "\x00" + strconv.Itoa(attempt)
	}
	sum := sha256.Sum256([]byte(material))
	part := hex.EncodeToString(sum[:])
	return "skill_op_" + part, "skill_submit_" + part, "skill_step_" + part
}
