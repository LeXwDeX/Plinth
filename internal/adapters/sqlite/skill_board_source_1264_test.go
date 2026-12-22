package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// boardGateway freezes inputs the way the kernel stores them.
type boardGateway struct {
	taskReader
	repo  *Repository
	count int
}

func (g *boardGateway) PrepareInput(ctx context.Context, cmd generation.PrepareInputCommand) (generation.PreparedInput, error) {
	var input struct {
		References []generation.AssetID `json:"reference_assets"`
	}
	if err := json.Unmarshal(cmd.Input, &input); err != nil {
		return generation.PreparedInput{}, err
	}
	var assets []generation.PreparedInputAsset
	for _, id := range input.References {
		assets = append(assets, generation.PreparedInputAsset{ID: id})
	}
	g.count++
	prepared := generation.PreparedInput{ID: generation.PreparedInputID(fmt.Sprintf("prepared-%d", g.count)), OwnerID: cmd.OwnerID,
		SessionID: cmd.SessionID, Capability: cmd.Capability, OfferingID: cmd.OfferingID, OfferingRevision: "r7",
		NormalizedInput: cmd.Input, InputHash: fmt.Sprintf("hash-%d", g.count), BoardAssets: cmd.BoardAssets,
		Assets: assets, CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	return prepared, g.repo.CreatePreparedInput(ctx, prepared)
}

func (g *boardGateway) GetPreparedInput(ctx context.Context, owner generation.OwnerID, id generation.PreparedInputID) (generation.PreparedInput, error) {
	return g.repo.GetPreparedInput(ctx, owner, id)
}

// #1264: a three-view run made from a board layer keeps saying so after the
// server restarts, when a view is started again, and when the later views go on
// from the front one: the views that take the original picture carry the mark,
// the one drawn from the front view alone does not. The stored rows also read
// the same with a field this program does not know, which is what an earlier
// version sees when it reads this version's rows after a rollback.
func TestThreeViewBoardMarkSurvivesRestartRetryAndLaterViews1264(t *testing.T) {
	repo, _, path := skillFixture(t)
	ctx := context.Background()
	step := func(key, source string, include bool) skillrun.StepSpec {
		return skillrun.StepSpec{Key: key, Label: key, Capability: "image-to-image", OfferingID: "offering-i2i", OfferingRevision: "r7",
			PromptTemplate: key + " view", PromptParameter: "prompt", SourceParameter: "reference_assets", OutputRole: "image",
			SourceStepKey: source, IncludeSourceAsset: include}
	}
	recipes := testRecipeResolver{skillrun.Recipe{ID: "three-view", Revision: "r1",
		Steps: []skillrun.StepSpec{step("front", "", false), step("left", "front", false), step("back", "front", true)}}}
	open := func(repo *Repository, prepared int) (*skillrun.Service, *skillrun.Runtime) {
		t.Helper()
		service, err := skillrun.NewService(repo, recipes)
		if err != nil {
			t.Fatal(err)
		}
		runtime, err := skillrun.NewRuntime(service, &boardGateway{repo: repo, count: prepared}, &executiongrant.Service{Grants: repo, Prepared: repo})
		if err != nil {
			t.Fatal(err)
		}
		return service, runtime
	}
	service, runtime := open(repo, 0)
	create := skillCreateCommand()
	create.SourceFromBoard = true
	run, err := service.Create(ctx, create)
	if err != nil {
		t.Fatal(err)
	}
	prepare := func(key string, want ...generation.AssetID) generation.PreparedInput {
		t.Helper()
		_, prepared, err := runtime.PrepareStep(ctx, "owner-a", run.ID, key)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		stored, err := repo.GetPreparedInput(ctx, "owner-a", prepared.ID)
		if err != nil || !reflect.DeepEqual(stored.BoardAssets, want) {
			t.Fatalf("%s board assets = %v, want %v (%v)", key, stored.BoardAssets, want, err)
		}
		return stored
	}
	first := prepare("front", "source-a")

	// The first attempt ends without a picture: its approval is denied.
	execution, err := service.ResolveExecution(ctx, "owner-a", run.ID, "front")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repo.db.Exec(`INSERT INTO execution_grants
		(request_id,owner_id,session_id,offering_id,offering_revision,prepared_input_id,prepared_input_hash,idempotency_key,
		operation_id,plan_step_id,status,source,request_version,created_at,updated_at)
		VALUES ('grant-front','owner-a','session-a','offering-i2i','r7',?,?,?,?,?,'pending','human_browser',1,
		'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`, first.ID, first.InputHash, execution.IdempotencyKey, execution.OperationID, execution.PlanStepID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.AttachGrant(ctx, skillrun.GrantCommand{GrantRequestID: "grant-front", StepCommand: skillrun.StepCommand{OwnerID: "owner-a",
		RunID: run.ID, StepKey: "front", OperationID: execution.OperationID, IdempotencyKey: execution.IdempotencyKey}}); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.db.Exec(`UPDATE execution_grants SET status='denied' WHERE request_id='grant-front'`); err != nil {
		t.Fatal(err)
	}

	// The server restarts, and the view is started again.
	if err = repo.Close(); err != nil {
		t.Fatal(err)
	}
	if repo, err = openTestRepository(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	service, runtime = open(repo, 1)
	if _, err = runtime.RestartStep(ctx, "owner-a", run.ID, "front", 0); err != nil {
		t.Fatal(err)
	}
	if again := prepare("front", "source-a"); again.ID == first.ID {
		t.Fatal("the restarted view reused the denied attempt's input")
	}

	// The later views go on from the front picture.
	if err = repo.CreateInputAsset(ctx, generation.InputAsset{ID: "front-view", OwnerID: "owner-a", StorageKey: "blobs/front-view",
		AssetType: "image", MediaType: "image/png", Size: 4, SHA256: "ef01"}); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ReplaceStepOutput(ctx, skillrun.ReplaceCommand{OwnerID: "owner-a", RunID: run.ID, StepKey: "front", AssetID: "front-view"}); err != nil {
		t.Fatal(err)
	}
	prepare("left")
	back := prepare("back", "source-a")

	stored, err := service.Get(ctx, "owner-a", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		// A prepared input is immutable, so the later version's row is a copy.
		`INSERT INTO generation_prepared_inputs(id,owner_id,session_id,input_hash,payload_json,created_at,native_quote_required)
			SELECT 'later',owner_id,session_id,input_hash,json_set(payload_json,'$.field_of_a_later_version',json('{"nested":["value"]}')),created_at,native_quote_required
			FROM generation_prepared_inputs WHERE id='` + string(back.ID) + `'`,
		`UPDATE skill_run_steps SET spec_json=json_set(spec_json,'$.field_of_a_later_version',json('{"nested":["value"]}'))`,
	} {
		if _, err = repo.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := repo.GetPreparedInput(ctx, "owner-a", "later"); err != nil || !reflect.DeepEqual(got, back) {
		t.Fatalf("prepared input with an unknown field = %+v (%v), want %+v", got, err, back)
	}
	if got, err := service.Get(ctx, "owner-a", run.ID); err != nil || !reflect.DeepEqual(got, stored) {
		t.Fatalf("run with an unknown field = %+v (%v), want %+v", got, err, stored)
	}
	// The response of a run names the mark in the step's frozen spec.
	encoded, err := json.Marshal(stored.Steps[2].Spec)
	var fields map[string]any
	if err != nil || json.Unmarshal(encoded, &fields) != nil || fields["source_from_board"] != true {
		t.Fatalf("spec = %s (%v)", encoded, err)
	}
}
