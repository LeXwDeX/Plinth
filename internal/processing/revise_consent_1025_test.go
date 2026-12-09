package processing

import (
	"context"
	"encoding/json"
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
