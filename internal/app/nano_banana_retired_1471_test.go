package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/catalogrecipes"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	inputassets "github.com/LeXwDeX/Plinth/internal/assets/input"
	"github.com/LeXwDeX/Plinth/internal/assets/local"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

const (
	nanoPro1471 = "meshy/nano-banana-pro/text-to-image"
	nano31471   = "meshy/nano-banana-3/text-to-image"
)

// catalogBefore1471 is the shipped Catalog as it was before Nano Banana 3 took
// the place of Nano Banana Pro at Meshy: the Offering is there at 9 credits and
// not retired.
func catalogBefore1471(t *testing.T) *catalog.Catalog {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(catalog.DefaultDocument(), &document); err != nil {
		t.Fatal(err)
	}
	for _, raw := range document["offerings"].([]any) {
		if offering := raw.(map[string]any); offering["model_id"] == "nano-banana-3" {
			old := maps.Clone(offering)
			old["id"] = strings.Replace(offering["id"].(string), "nano-banana-3", "nano-banana-pro", 1)
			old["model_id"], old["model_name"], old["default"] = "nano-banana-pro", "Nano Banana Pro", false
			old["display_order"] = 1
			old["native_pricing"] = map[string]any{"version": 1, "unit": "meshy.credit", "unit_label": "Meshy credits", "base_amount": "9"}
			document["offerings"] = append(document["offerings"].([]any), old)
		}
	}
	application := document["application"].(map[string]any)
	frontend := application["runtime"].(map[string]any)["frontend"].(map[string]any)
	kept := []any{}
	for _, raw := range frontend["retired_generation_models"].([]any) {
		if raw.(map[string]any)["model_id"] != "nano-banana-pro" {
			kept = append(kept, raw)
		}
	}
	frontend["retired_generation_models"] = kept
	fields := application["localization"].(map[string]any)["bundles"].(map[string]any)["en"].(map[string]any)["fields"].(map[string]any)
	delete(fields, "runtime.frontend.retired_generation_models[model_id=nano-banana-pro].model_name")
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	product, err := catalog.Load(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	return product
}

// #1471: a release that removes a model leaves every step of it with one clear
// outcome. A Task that was submitted runs to its end on its frozen Offering and
// is sent once; a step that waited for the person, approved or not, is refused
// before anything is written or sent; making it again says which model to use.
func TestStepsOfARemovedModelAcrossAnUpgrade1471(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newUpgradeStack(t)
	shipped := s.product
	s.product = catalogBefore1471(t)
	s.open("before")

	type frozen struct {
		prepared generation.PreparedInput
		grant    executiongrant.Grant
		key      string
	}
	freeze := func(key string) frozen {
		t.Helper()
		prepared, err := s.module.PrepareInput(ctx, generation.PrepareInputCommand{OwnerID: "owner-a", SessionID: "session-a",
			Capability: generation.TextToImage, OfferingID: nanoPro1471, Input: json.RawMessage(`{"prompt":"a chair"}`)})
		if err != nil {
			t.Fatal(err)
		}
		grant, err := s.grants.Prepare(ctx, executiongrant.PrepareCommand{Principal: upgradeHuman, SessionID: "session-a", OfferingID: string(prepared.OfferingID),
			OfferingRevision: prepared.OfferingRevision, PreparedInputID: string(prepared.ID), PreparedInputHash: prepared.InputHash,
			IdempotencyKey: key, OperationID: key})
		if err != nil {
			t.Fatal(err)
		}
		return frozen{prepared, grant, key}
	}
	submit := func(step frozen) (generation.Accepted, error) {
		return s.module.SubmitPrepared(ctx, generation.SubmitPreparedCommand{OwnerID: "owner-a", SessionID: "session-a", PreparedInputID: step.prepared.ID,
			AuthorizationRef: step.grant.RequestID, OperationID: step.key, IdempotencyKey: step.key})
	}
	queued, approved, waiting := freeze("queued-1471"), freeze("approved-1471"), freeze("waiting-1471")
	s.approve(queued.grant.RequestID)
	accepted, err := submit(queued)
	if err != nil {
		t.Fatal(err)
	}
	s.approve(approved.grant.RequestID)

	s.product = shipped
	s.open("after")
	s.approve(waiting.grant.RequestID) // the card was still open
	for _, step := range []frozen{approved, waiting} {
		if _, err := submit(step); !generation.IsCode(err, generation.ErrConflict) {
			t.Errorf("%s = %v, want a refusal before the submission", step.key, err)
		}
	}
	// The click that was already accepted is answered with its own Task.
	if again, err := submit(queued); err != nil || again.TaskID != accepted.TaskID || !again.Replayed {
		t.Errorf("the accepted step again = %+v, %v", again, err)
	}
	var done generation.Task
	for range 30 {
		if _, err := s.module.ReconcileOnce(ctx, generation.CoordinatorConfig{WorkerID: "upgrade", LeaseFor: time.Minute, BatchSize: 10}); err != nil {
			t.Fatal(err)
		}
		s.clock.Advance(time.Minute)
		if done, err = s.module.Get(ctx, "owner-a", accepted.TaskID); err != nil || done.State == generation.TaskSucceeded {
			break
		}
	}
	if err != nil || done.State != generation.TaskSucceeded || done.Offering.ModelName != "Nano Banana Pro" || done.Offering.ModelID != "nano-banana-pro" ||
		done.NativeQuote == nil || done.NativeQuote.TotalAmount != "9" || len(done.Assets) == 0 {
		t.Fatalf("the queued step = %+v, %v", done, err)
	}
	if s.provider.starts[generation.TextToImage] != 1 || s.taskCount() != 1 {
		t.Fatalf("sent %d times, %d tasks", s.provider.starts[generation.TextToImage], s.taskCount())
	}

	_, err = s.module.PrepareInput(ctx, generation.PrepareInputCommand{OwnerID: "owner-a", SessionID: "session-a",
		Capability: generation.TextToImage, OfferingID: nanoPro1471, Input: json.RawMessage(`{"prompt":"a chair"}`)})
	var refusal *schema.Error
	if !errors.As(err, &refusal) || refusal.Code != schema.ErrInvalidInput || !refusal.UserFacing ||
		!strings.Contains(refusal.Detail, "Nano Banana Pro (高质量)") || !strings.Contains(refusal.Detail, "Nano Banana 3 (Meshy)") {
		t.Fatalf("made again = %v", err)
	}
	if s.taskCount() != 1 {
		t.Fatalf("tasks = %d", s.taskCount())
	}
}

// #1471: an approved plan and the panel values saved under a removed Offering
// id stand for its successor.
func TestSavedRecordsOfARemovedModelReachItsSuccessor1471(t *testing.T) {
	t.Parallel()
	store, _, product := parameterStore1430(t)
	save1430(t, store, nanoPro1471, params1430{"aspect_ratio": raw1430(`"16:9"`)})
	if state := store.OfferingStates(parameterScope1430, nano31471)["aspect_ratio"]; string(state.Value) != `"16:9"` || state.Source != "user" {
		t.Errorf("the panel shows %+v", state)
	}

	repository, err := sqlite.Open(filepath.Join(t.TempDir(), "removed-pins.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	activePlan(t, repository, "session-a", budget.Plan{Title: "旧计划", Steps: []budget.PlanStep{
		{Capability: "text-to-image", OfferingID: nanoPro1471, Purpose: "主图", Estimate: budget.Legacy(9)},
		{Capability: "image-to-image", OfferingID: "meshy/nano-banana-2/image-to-image", Purpose: "侧面", Estimate: budget.Legacy(6)},
		{Capability: "text-to-image", OfferingID: "nano-banana-2", Purpose: "道具", Estimate: budget.Legacy(6)},
	}}, time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC))
	summary, found, err := budgetPlanStore(repository, product.List, product.RetiredModelSuccessors()).
		ProductionBudgetSummary(context.Background(), "owner-a", "session-a")
	if err != nil || !found {
		t.Fatalf("summary found=%v err=%v", found, err)
	}
	for index, want := range []string{nano31471, "meshy/nano-banana-3/image-to-image", nano31471} {
		if step := summary.Plan.Steps[index]; step.OfferingID != want || !summary.Plan.Allows(step.Capability, want) {
			t.Errorf("step %d pin = %q, want %q", index, step.OfferingID, want)
		}
	}
}

// #1471: a three-view group froze the removed Offering in every step. After the
// upgrade the group still opens with its finished view, a step that was not sent
// is refused naming the model to use and is not charged, and a new group runs.
func TestAThreeViewGroupOfARemovedModelAcrossAnUpgrade1471(t *testing.T) {
	t.Parallel()
	const oldID, newID = "meshy/nano-banana-pro/image-to-image", "meshy/nano-banana-3/image-to-image"
	ctx := context.Background()
	s := newUpgradeStack(t)
	shipped := s.product
	s.product = catalogBefore1471(t)
	s.open("before")

	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
		t.Fatal(err)
	}
	files, err := local.New(filepath.Join(s.root, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := inputassets.NewWithConfig(s.repo, files, inputassets.Config{ProviderAssetRoute: s.product.Application().Runtime.HTTP.Routes.ProviderAsset})
	if err != nil {
		t.Fatal(err)
	}
	source, err := inputs.Upload(ctx, "owner-a", &picture, "image/png", 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	runtime := func() *skillrun.Runtime {
		t.Helper()
		runs, err := skillrun.NewService(s.repo, catalogrecipes.New(s.product))
		if err != nil {
			t.Fatal(err)
		}
		result, err := skillrun.NewRuntime(runs, s.module, s.grants)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	create := func(groups *skillrun.Runtime, offering, key string) skillrun.Run {
		t.Helper()
		revision := ""
		for _, recipe := range s.product.Application().Chat.Skills.Recipes {
			if recipe.ID == "image-three-view" {
				revision = recipe.Revision
			}
		}
		run, err := groups.Create(ctx, skillrun.CreateCommand{OwnerID: "owner-a", SessionID: "session-a", RecipeID: "image-three-view",
			ExpectedRevision: revision, SelectedOfferingID: generation.OfferingID(offering), SourceAssetID: source.ID, IdempotencyKey: key})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	approve := func(groups *skillrun.Runtime, run skillrun.Run) {
		t.Helper()
		if _, _, err := groups.PrepareStep(ctx, "owner-a", run.ID, "front"); err != nil {
			t.Fatal(err)
		}
		_, grant, err := groups.RequestGrant(ctx, upgradeHuman, run.ID, "front")
		if err != nil {
			t.Fatal(err)
		}
		if grant.Status == executiongrant.Pending {
			s.approve(grant.RequestID)
		}
	}
	finish := func(groups *skillrun.Runtime, run skillrun.Run) skillrun.Run {
		t.Helper()
		_, accepted, err := groups.SubmitStep(ctx, "owner-a", run.ID, "front")
		if err != nil {
			t.Fatal(err)
		}
		for range 30 {
			if _, err := s.module.ReconcileOnce(ctx, generation.CoordinatorConfig{WorkerID: "upgrade", LeaseFor: time.Minute, BatchSize: 10}); err != nil {
				t.Fatal(err)
			}
			s.clock.Advance(time.Minute)
			if task, err := s.module.Get(ctx, "owner-a", accepted.TaskID); err != nil || task.State == generation.TaskSucceeded {
				break
			}
		}
		done, err := groups.SyncOutput(ctx, "owner-a", run.ID, "front")
		if err != nil || done.Steps[0].Phase != skillrun.OutputReady {
			t.Fatalf("the front view = %+v, %v", done.Steps[0], err)
		}
		if done, err = groups.Review(ctx, skillrun.ReviewCommand{OwnerID: "owner-a", RunID: run.ID, StepKey: "front", Decision: skillrun.Accepted}); err != nil {
			t.Fatal(err)
		}
		return done
	}
	before := runtime()
	half, approved := create(before, oldID, "half-1471"), create(before, oldID, "approved-1471")
	approve(before, half)
	half = finish(before, half)
	approve(before, approved)

	s.product = shipped
	s.open("after")
	after := runtime()
	if shown, err := after.Get(ctx, "owner-a", half.ID); err != nil || shown.Steps[0].OutputAssetID == "" || shown.Steps[0].OutputAssetID != half.Steps[0].OutputAssetID {
		t.Fatalf("the old group = %+v, %v", shown, err)
	}
	if _, _, err := after.SubmitStep(ctx, "owner-a", approved.ID, "front"); !generation.IsCode(err, generation.ErrConflict) {
		t.Errorf("the approved step = %v, want a refusal before the submission", err)
	}
	restarted, err := after.RestartStep(ctx, "owner-a", approved.ID, "front", 0)
	if err != nil || restarted.Steps[0].Phase != skillrun.Planned {
		t.Fatalf("the approved step is stuck: %+v, %v", restarted, err)
	}
	for id, step := range map[string]string{half.ID: half.Steps[1].Spec.Key, approved.ID: "front"} {
		_, _, err := after.PrepareStep(ctx, "owner-a", id, step)
		var refusal *schema.Error
		if !errors.As(err, &refusal) || refusal.Code != schema.ErrInvalidInput || !refusal.UserFacing || !strings.Contains(refusal.Detail, "Nano Banana 3 (Meshy)") {
			t.Errorf("%s = %v, want a refusal that names the model to use", step, err)
		}
	}
	if s.provider.starts[generation.ImageToImage] != 1 || s.taskCount() != 1 {
		t.Fatalf("sent %d times, %d tasks", s.provider.starts[generation.ImageToImage], s.taskCount())
	}
	again := create(after, newID, "again-1471")
	approve(after, again)
	finish(after, again)
	if s.provider.starts[generation.ImageToImage] != 2 {
		t.Fatalf("sent %d times", s.provider.starts[generation.ImageToImage])
	}
}
