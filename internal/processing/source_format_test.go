package processing

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #334 (4): from the second step on, a plan binds the previous step's result
// itself. Meshy Rigging delivers the rigged FBX before the rigged GLB (both
// required); Meshy Resize takes a source file and accepts both media types.
// The step must get the GLB — the format the chat tool and the panel pick for
// a source by the Schema's source_variant_preference — not whichever file the
// Provider listed first.
func TestLaterPlanStepBindsThePreferredModelFormat(t *testing.T) {
	ctx := context.Background()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	revision := func(id generation.OfferingID) string {
		offering, ok := product.Get(id)
		if !ok {
			t.Fatalf("offering %s missing from the product catalog", id)
		}
		return offering.Revision
	}
	source := generation.Task{ID: "source", OwnerID: "owner", SessionID: "session", Capability: "text-to-3d", State: generation.TaskSucceeded,
		Offering: generation.Offering{ID: "meshy/meshy-7.1/text-to-3d", ProviderID: "meshy"},
		Assets:   []generation.Asset{{ID: "model", Role: "model", Required: true, StorageKey: "ready", MediaType: "model/gltf-binary", Size: 1024}}}
	gateway := &gatewayFake{tasks: map[generation.TaskID]generation.Task{"source": source}, byKey: map[string]generation.TaskID{}}
	service, err := New(&memoryStore{plans: map[string]Plan{}}, alwaysAvailableCatalog{product}, quotingGateway{gateway, product}, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.WithSourcePreference(catalog.ProcessingSourcePreference(product.Application().Chat.Tools))
	resize, ok := product.Get("meshy/processing/resize")
	// Resize has one flat price, in Meshy credits since #626 (2026-12-02 batch).
	resizeQuote, err := resize.DefaultNativeQuote(json.RawMessage(`{"resize_height":1}`))
	if !ok || err != nil || resizeQuote == nil || resizeQuote.TotalAmount != "1" || resizeQuote.ExtraAmount != "0" ||
		resize.Cost != nil || resize.CostPolicy != nil || resize.EstimatedCreditsUnitParameter != "" || resize.EstimatedCredits != 0 {
		t.Fatalf("test requires the catalog's flat-priced resize offering: %+v %v", resizeQuote, err)
	}
	plan, err := service.Create(ctx, CreateCommand{OwnerID: "owner", SessionID: "session", SourceTaskID: "source", SourceAssetID: "model",
		IdempotencyKey: "rig-then-resize-plan-key",
		Steps: []StepRequest{
			{OfferingID: "meshy/processing/rigging", ExpectedOfferingRevision: revision("meshy/processing/rigging"), Input: json.RawMessage(`{}`)},
			{OfferingID: "meshy/processing/resize", ExpectedOfferingRevision: revision("meshy/processing/resize"), Input: json.RawMessage(`{"resize_height":1}`)},
		}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 2 {
		t.Fatalf("created plan steps = %d, want 2", len(plan.Steps))
	}
	quoted := plan.Steps[1]
	if quoted.OfferingID != resize.ID || quoted.Revision != resize.Revision || quoted.EstimatedCredits != 0 || !schema.SameNativeQuote(quoted.NativeQuote, resizeQuote) {
		t.Fatalf("created resize step = %+v, want offering %s revision %s and the flat native quote %+v", quoted, resize.ID, resize.Revision, resizeQuote)
	}
	if err := advanceApproved(ctx, service); err != nil {
		t.Fatal(err)
	}
	if len(gateway.commands) != 1 {
		t.Fatalf("first step submits = %d", len(gateway.commands))
	}
	rigged := gateway.tasks["step-1"]
	rigged.State = generation.TaskSucceeded
	rigged.Offering, _ = product.Get("meshy/processing/rigging")
	rigged.Assets = []generation.Asset{
		{ID: "rigged-fbx", Role: "model", Variant: "rigged_character_fbx_url", Required: true, Ordinal: 0,
			StorageKey: "ready", MediaType: "application/octet-stream", Size: 2048},
		{ID: "rigged-glb", Role: "model", Variant: "rigged_character_glb_url", Required: true, Ordinal: 1,
			StorageKey: "ready", MediaType: "model/gltf-binary", Size: 2048},
	}
	gateway.tasks[rigged.ID] = rigged
	// One pass records the first step's success; the next submits the second.
	for pass := 0; pass < 2; pass++ {
		if err := advanceApproved(ctx, service); err != nil {
			t.Fatal(err)
		}
	}
	if len(gateway.commands) != 2 {
		plans, _ := service.List(ctx, "owner", "session")
		t.Fatalf("second step submits = %d; plans %+v", len(gateway.commands), plans)
	}
	plans, err := service.List(ctx, "owner", "session")
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || len(plans[0].Steps) != 2 {
		t.Fatalf("submitted plans = %+v", plans)
	}
	step := plans[0].Steps[1]
	if step.OfferingID != quoted.OfferingID || step.Revision != quoted.Revision || step.EstimatedCredits != quoted.EstimatedCredits || !schema.SameNativeQuote(step.NativeQuote, quoted.NativeQuote) {
		t.Fatalf("submitted resize step = %+v, want created quote %+v", step, quoted)
	}
	prepared, ok := gateway.prepared[step.PreparedInputID]
	if !ok || step.PreparedInputID == "" {
		t.Fatalf("prepared input %q missing", step.PreparedInputID)
	}
	if prepared.OfferingID != quoted.OfferingID || !schema.SameNativeQuote(prepared.NativeQuote, quoted.NativeQuote) || gateway.commands[1].OfferingID != quoted.OfferingID || string(prepared.NormalizedInput) != string(gateway.commands[1].Input) {
		t.Fatalf("prepared input %+v and submitted command %+v do not match created quote %+v", prepared, gateway.commands[1], quoted)
	}
	var input map[string]json.RawMessage
	if err := json.Unmarshal(prepared.NormalizedInput, &input); err != nil {
		t.Fatal(err)
	}
	if got := string(input["source_asset"]); got != `"rigged-glb"` {
		t.Fatalf("second step bound source_asset %s, want the rigged GLB; input %s", got, gateway.commands[1].Input)
	}
	if got := string(input["resize_height"]); got != `1` {
		t.Fatalf("second step resize_height = %s, want 1; input %s", got, prepared.NormalizedInput)
	}
}

// quotingGateway freezes the native quote of a natively priced step the way the
// kernel's PrepareInput does (#626: both Meshy steps here are priced in Meshy
// credits), so the plan can compare it with the quote the step was created with.
type quotingGateway struct {
	*gatewayFake
	product *catalog.Catalog
}

func (g quotingGateway) PrepareInput(ctx context.Context, command generation.PrepareInputCommand) (generation.PreparedInput, error) {
	prepared, err := g.gatewayFake.PrepareInput(ctx, command)
	if err != nil {
		return prepared, err
	}
	if offering, ok := g.product.Get(command.OfferingID); ok && offering.NativePricing != nil {
		if prepared.NativeQuote, err = offering.DefaultNativeQuote(command.Input); err != nil {
			return generation.PreparedInput{}, err
		}
		g.gatewayFake.prepared[prepared.ID] = prepared
	}
	return prepared, nil
}
