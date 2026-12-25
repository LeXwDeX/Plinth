package processing

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// normalizingGateway prepares a step the way the kernel does: the Catalog's
// Normalize decides the input, so a surcharge without consent is refused.
type normalizingGateway struct {
	quotingGateway
}

func (g normalizingGateway) PrepareInput(ctx context.Context, command generation.PrepareInputCommand) (generation.PreparedInput, error) {
	if _, _, err := g.product.Normalize(command.Capability, command.OfferingID, command.Input); err != nil {
		return generation.PreparedInput{}, err
	}
	return g.quotingGateway.PrepareInput(ctx, command)
}

// #1025: Meshy Retexture at the default 8K has a 5-credit surcharge that needs
// consent. A revision is the Agent's, so the server freezes the consent into
// the revised step like the steps of an Agent plan (agentConsentInput); the
// step then prepares and is submitted instead of failing as rejected.
func TestRevisedRetextureStepCarriesTheServerConsent1025(t *testing.T) {
	ctx := context.Background()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	remesh, ok := product.Get("meshy/processing/remesh")
	if !ok {
		t.Fatal("meshy/processing/remesh missing")
	}
	source := generation.Task{ID: "source", OwnerID: "owner", SessionID: "session", Capability: "text-to-3d", State: generation.TaskSucceeded,
		Offering: generation.Offering{ID: "meshy/meshy-7.1/text-to-3d", ProviderID: "meshy"},
		Assets:   []generation.Asset{{ID: "model", Role: "model", Required: true, StorageKey: "ready", MediaType: "model/gltf-binary", Size: 1024}}}
	gateway := &gatewayFake{tasks: map[generation.TaskID]generation.Task{"source": source}, byKey: map[string]generation.TaskID{}}
	service, err := New(&memoryStore{plans: map[string]Plan{}}, alwaysAvailableCatalog{product},
		normalizingGateway{quotingGateway{gateway, product}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.WithSourcePreference(catalog.ProcessingSourcePreference(product.Application().Chat.Tools))
	plan, err := service.Create(ctx, CreateCommand{OwnerID: "owner", SessionID: "session", SourceTaskID: "source", SourceAssetID: "model",
		IdempotencyKey: "revise-retexture-1025", Origin: OriginAgent,
		Steps: []StepRequest{{OfferingID: remesh.ID, ExpectedOfferingRevision: remesh.Revision, Input: json.RawMessage(`{}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	revised, err := service.Revise(ctx, ReviseCommand{OwnerID: "owner", SessionID: "session", PlanID: plan.ID,
		ExpectedPlanVersion: plan.Version, Operation: OperationReplace, StepIndex: 0,
		Capability: "retexture", OfferingID: "meshy/processing/retexture",
		Parameters: json.RawMessage(`{"prompt":"oak"}`), Reason: "换成重贴图"})
	if err != nil {
		t.Fatal(err)
	}
	step := revised.Steps[0]
	var input map[string]json.RawMessage
	if err := json.Unmarshal(step.Input, &input); err != nil {
		t.Fatal(err)
	}
	if string(input["authorize_extra_credits"]) != "true" {
		t.Fatalf("revised step input %s carries no server consent", step.Input)
	}
	if step.NativeQuote == nil || step.NativeQuote.TotalAmount != "15" || step.NativeQuote.ExtraAmount != "5" {
		t.Fatalf("revised step quote = %+v, want 15 with 5 extra at the default 8K", step.NativeQuote)
	}
	if err := advanceApproved(ctx, service); err != nil {
		t.Fatal(err)
	}
	if len(gateway.commands) != 1 || gateway.commands[0].OfferingID != "meshy/processing/retexture" {
		plans, _ := service.List(ctx, "owner", "session")
		t.Fatalf("revised retexture step submits = %d; plans %+v", len(gateway.commands), plans)
	}
}

// A retexture step stored before #1025 (legacy 15 credits, no consent in its
// input) pauses as offering_changed; the person's continue prices it again
// under today's revision and freezes the consent, so the step prepares and is
// submitted instead of being refused at the default 8K.
func TestLegacyRetextureStepResumesWithTheConsent1025(t *testing.T) {
	ctx := context.Background()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	remesh, ok := product.Get("meshy/processing/remesh")
	if !ok {
		t.Fatal("meshy/processing/remesh missing")
	}
	retexture, ok := product.Get("meshy/processing/retexture")
	if !ok {
		t.Fatal("meshy/processing/retexture missing")
	}
	source := generation.Task{ID: "source", OwnerID: "owner", SessionID: "session", Capability: "text-to-3d", State: generation.TaskSucceeded,
		Offering: generation.Offering{ID: "meshy/meshy-7.1/text-to-3d", ProviderID: "meshy"},
		Assets:   []generation.Asset{{ID: "model", Role: "model", Required: true, StorageKey: "ready", MediaType: "model/gltf-binary", Size: 1024}}}
	gateway := &gatewayFake{tasks: map[generation.TaskID]generation.Task{"source": source}, byKey: map[string]generation.TaskID{}}
	store := &memoryStore{plans: map[string]Plan{}}
	service, err := New(store, alwaysAvailableCatalog{product}, normalizingGateway{quotingGateway{gateway, product}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.WithSourcePreference(catalog.ProcessingSourcePreference(product.Application().Chat.Tools))
	plan, err := service.Create(ctx, CreateCommand{OwnerID: "owner", SessionID: "session", SourceTaskID: "source", SourceAssetID: "model",
		IdempotencyKey: "legacy-retexture-1025", Origin: OriginAgent,
		Steps: []StepRequest{{OfferingID: remesh.ID, ExpectedOfferingRevision: remesh.Revision, Input: json.RawMessage(`{}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	stored := store.plans[plan.ID]
	stored.Steps[0] = Step{Capability: retexture.Capability, OfferingID: retexture.ID, Input: json.RawMessage(`{"prompt":"oak"}`),
		EstimatedCredits: 15, Revision: "2026-12-09.944.1", State: Pending}
	store.plans[plan.ID] = stored
	if err := service.advanceAll(ctx); err != nil {
		t.Fatal(err)
	}
	paused := store.plans[plan.ID]
	if paused.State != Paused || paused.Steps[0].Failure != ReasonOfferingChanged {
		t.Fatalf("legacy step = %s/%s, want paused as offering_changed", paused.State, paused.Steps[0].Failure)
	}
	shown, err := service.Get(ctx, "owner", plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := service.Resume(ctx, ResumeCommand{OwnerID: "owner", PlanID: plan.ID,
		ExpectedPlanVersion: paused.Version, ExpectedOfferingRevision: retexture.Revision, ExpectedPrice: priceShown(shown)})
	if err != nil {
		t.Fatal(err)
	}
	var input map[string]json.RawMessage
	if err := json.Unmarshal(resumed.Steps[0].Input, &input); err != nil {
		t.Fatal(err)
	}
	if string(input["authorize_extra_credits"]) != "true" || resumed.Steps[0].NativeQuote == nil || resumed.Steps[0].NativeQuote.TotalAmount != "15" {
		t.Fatalf("resumed step input %s quote %+v", resumed.Steps[0].Input, resumed.Steps[0].NativeQuote)
	}
	if err := advanceApproved(ctx, service); err != nil {
		t.Fatal(err)
	}
	if len(gateway.commands) != 1 || gateway.commands[0].OfferingID != retexture.ID {
		t.Fatalf("legacy retexture step submits = %d; plan %+v", len(gateway.commands), store.plans[plan.ID])
	}
}

// #1025, #700: a panel plan that submits Retexture at the default 8K without
// ticking the extra-credit consent is refused with the Schema's consent reason
// (execution message extra_credits_consent_required), not the generic invalid
// plan message, so the person sees the one step that lets them continue. The
// refusal still matches ErrInvalid for existing callers; ticking the consent
// makes the same plan acceptable.
func TestPanelRetextureWithoutConsentIsRefusedWithTheConsentReason1025(t *testing.T) {
	ctx := context.Background()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	retexture, ok := product.Get("meshy/processing/retexture")
	if !ok {
		t.Fatal("meshy/processing/retexture missing")
	}
	source := generation.Task{ID: "source", OwnerID: "owner", SessionID: "session", Capability: "text-to-3d", State: generation.TaskSucceeded,
		Offering: generation.Offering{ID: "meshy/meshy-7.1/text-to-3d", ProviderID: "meshy"},
		Assets:   []generation.Asset{{ID: "model", Role: "model", Required: true, StorageKey: "ready", MediaType: "model/gltf-binary", Size: 1024}}}
	gateway := &gatewayFake{tasks: map[generation.TaskID]generation.Task{"source": source}, byKey: map[string]generation.TaskID{}}
	service, err := New(&memoryStore{plans: map[string]Plan{}}, alwaysAvailableCatalog{product},
		normalizingGateway{quotingGateway{gateway, product}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.WithSourcePreference(catalog.ProcessingSourcePreference(product.Application().Chat.Tools))
	create := func(key, input string) (Plan, error) {
		return service.Create(ctx, CreateCommand{OwnerID: "owner", SessionID: "session", SourceTaskID: "source", SourceAssetID: "model",
			IdempotencyKey: key, Origin: OriginBrowser,
			Steps: []StepRequest{{OfferingID: retexture.ID, ExpectedOfferingRevision: retexture.Revision, Input: json.RawMessage(input)}}})
	}
	_, err = create("panel-retexture-1025", `{"prompt":"oak"}`)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("plan without consent err = %v, want ErrInvalid", err)
	}
	want := product.Application().Runtime.GenerationMessages.ExtraCreditsConsentRequired
	refusal := generation.UserFacingError(err)
	if want == "" || refusal == nil || refusal.Detail != want || refusal.DetailTemplate != want {
		t.Fatalf("plan without consent refusal = %+v, want the Schema consent reason %q", refusal, want)
	}
	if _, err := create("panel-retexture-consent-1025", `{"prompt":"oak","authorize_extra_credits":true}`); err != nil {
		t.Fatalf("plan with consent: %v", err)
	}
}
