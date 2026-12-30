package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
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
		if offering := raw.(map[string]any); offering["id"] == nano31471 {
			old := maps.Clone(offering)
			old["id"], old["model_id"], old["model_name"], old["default"] = nanoPro1471, "nano-banana-pro", "Nano Banana Pro", false
			old["display_order"] = 1
			old["native_pricing"] = map[string]any{"version": 1, "unit": "meshy.credit", "unit_label": "Meshy credits", "base_amount": "9"}
			document["offerings"] = append(document["offerings"].([]any), old)
			break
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
