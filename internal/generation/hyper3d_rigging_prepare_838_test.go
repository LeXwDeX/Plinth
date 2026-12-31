package generation_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// #838: Rodin Rigging takes only a native Rodin Gen-2.5 task of the same owner
// and session. A Texture, Bang or Rigging result is refused in Prepare, before a
// grant, a Task or an upstream request exists, with the Schema's own text.
func TestHyper3DRiggingPrepareAcceptsOnlyRodinGenerationSources(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../catalog/default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	taskCatalog, err := catalog.Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	adapter := &bangPreparationAdapter{ProviderPort: mock.New()}
	registry := providers.NewRegistry()
	if err := registry.Register("hyper3d.rodin.v1", adapter); err != nil {
		t.Fatal(err)
	}
	h := newConfiguredHarness(t, adapter, nil, func(d *generation.Dependencies) {
		d.Catalog, d.Providers = taskCatalog, registry
	})
	ctx := context.Background()
	const owner = generation.OwnerID("rigging-owner")
	const session = "rigging-session"
	h.submitFixtureState.ensureSession(t, ctx, h.repository, h.clock, string(owner), session)
	h.submitFixtureState.ensureSession(t, ctx, h.repository, h.clock, string(owner), "rigging-other-session")
	h.submitFixtureState.ensureSession(t, ctx, h.repository, h.clock, "rigging-other-owner", "rigging-other-owner-session")

	db, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const stamp = "2026-12-04T00:00:00Z"
	// insertSource saves a succeeded Task of the Offering with an accepted
	// upstream job, the way the kernel finds a source.
	insertSource := func(taskID string, offeringID generation.OfferingID, input string) {
		t.Helper()
		offering, ok := taskCatalog.Get(offeringID)
		if !ok {
			t.Fatalf("offering %s missing", offeringID)
		}
		offeringJSON, err := json.Marshal(offering)
		if err != nil {
			t.Fatal(err)
		}
		// The source row carries the native quote the Catalog freezes, as a
		// charged Task does; the text-to-3D price depends on its frozen input.
		frozen := json.RawMessage(input)
		if offering.Capability == generation.TextTo3D {
			_, frozen, err = taskCatalog.Normalize(offering.Capability, offering.ID, frozen)
			if err != nil {
				t.Fatal(err)
			}
		}
		native, err := offering.EvaluateNativeQuote(frozen)
		if err != nil {
			t.Fatal(err)
		}
		quote, _ := json.Marshal(native)
		attemptID := taskID + "-attempt"
		if _, err := db.Exec(`INSERT INTO generation_tasks(id,owner_id,session_id,capability,offering_json,input_json,request_hash,state,current_attempt_id,version,created_at,updated_at,finished_at,native_quote_json,native_quote_required) VALUES (?,?,?,?,?,?,?,'SUCCEEDED',?,1,?,?,?,?,1)`,
			taskID, owner, session, string(offering.Capability), string(offeringJSON), input, "hash-"+taskID, attemptID, stamp, stamp, stamp, string(quote)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO generation_attempts(id,task_id,ordinal,offering_json,state,submission_key,upstream_provider_id,upstream_job_id,started_at,updated_at,finished_at) VALUES (?,?,1,?,'UPSTREAM_SUCCEEDED',?,'hyper3d',?,?,?,?)`,
			attemptID, taskID, string(offeringJSON), "key-"+taskID, "upstream-"+taskID, stamp, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	insertSource("rodin-text-source", "hyper3d/rodin-gen-2.5/text-to-3d", `{"prompt":"a wooden chair","authorize_extra_credits":true}`)
	insertSource("texture-source", "hyper3d/texture/local-model", `{}`)
	insertSource("bang-source", "hyper3d/bang/rodin-task", `{}`)
	insertSource("rigging-source", "hyper3d/rigging/rodin-task", `{}`)

	prepare := func(who generation.OwnerID, in, taskID string) (generation.PreparedInput, error) {
		return h.module.PrepareInput(ctx, generation.PrepareInputCommand{
			OwnerID: who, SessionID: in, Capability: generation.Rigging, OfferingID: "hyper3d/rigging/rodin-task",
			Input: json.RawMessage(`{"source_task":"` + taskID + `"}`),
		})
	}
	prepared, err := prepare(owner, session, "rodin-text-source")
	if err != nil {
		t.Fatalf("a Rodin text-to-3D source was refused: %v", err)
	}
	if len(prepared.Dependencies) != 1 || prepared.Dependencies[0].TaskID != "rodin-text-source" || prepared.Dependencies[0].SourceSessionID != session {
		t.Errorf("the source task and session were not frozen together: %+v", prepared.Dependencies)
	}
	for name, taskID := range map[string]string{"texture": "texture-source", "bang": "bang-source", "rigging": "rigging-source"} {
		_, err := prepare(owner, session, taskID)
		refusal := generation.UserFacingError(err)
		if refusal == nil || refusal.Code != generation.ErrInvalidInput {
			t.Errorf("a %s result was not refused as invalid input: %v", name, err)
			continue
		}
		for _, want := range []string{"来源 Rodin 模型", "这一步没有提交，也没有扣积分", "Rodin Gen-2.5 文生或图生 3D"} {
			if !strings.Contains(refusal.Detail, want) {
				t.Errorf("the %s refusal %q does not say %q", name, refusal.Detail, want)
			}
		}
	}
	if _, err := prepare(owner, "rigging-other-session", "rodin-text-source"); err == nil {
		t.Error("a same-owner source from another session was accepted")
	}
	if _, err := prepare("rigging-other-owner", "rigging-other-owner-session", "rodin-text-source"); err == nil {
		t.Error("a cross-owner source was accepted")
	}
	if adapter.starts != 0 {
		t.Fatalf("preparation dispatched %d provider starts", adapter.starts)
	}
}
