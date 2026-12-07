package chat_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #875 item 1: resolving a list step reads the Catalog's enabled Offerings
// (a deep copy each time) a fixed number of times per route, not once per
// earlier step of the route, and the resolved Offering stays the same.
func TestAssetListRouteReadsTheOfferingsOncePerRoute(t *testing.T) {
	reads := 0
	repository := newMemoryChatRepository()
	repository.sessions["session-a"] = chat.Session{ID: "session-a", OwnerID: "owner-a"}
	service := newChatService(t, repository)
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget: shippedBudgetSchema(t),
		Offerings: func() []generation.Offering {
			reads++
			return sourceProviderOfferings()
		},
		Store: &recordingProductionPlans{}, SourceProviderFirst: []generation.Capability{"rigging"},
	})
	resolve := func(previous ...assetlist.RouteStep) (string, int) {
		t.Helper()
		reads = 0
		step, err := service.ResolveAssetListStepAfter(context.Background(), "owner-a", "session-a", "rigging", previous)
		if err != nil || !step.Available {
			t.Fatalf("route %+v resolved to %+v, %v", previous, step, err)
		}
		return step.OfferingID, reads
	}

	oneID, oneReads := resolve(assetlist.RouteStep{Capability: "text-to-3d", OfferingID: "tripo-3d", Available: true})
	if oneID != "tripo-rig" {
		t.Fatalf("a Tripo route rigs with %q, want tripo-rig", oneID)
	}
	// A longer route that ends on the same provider: Tripo model, a step that
	// makes no model, a step that was not resolved, then a Tripo step again.
	longID, longReads := resolve(
		assetlist.RouteStep{Capability: "text-to-3d", OfferingID: "tripo-3d", Available: true},
		assetlist.RouteStep{Capability: "background-removal", OfferingID: "matting-cutout", Available: true},
		assetlist.RouteStep{Capability: "remesh", Reason: "unavailable"},
		assetlist.RouteStep{Capability: "text-to-3d", OfferingID: "tripo-3d", Available: true},
	)
	if longID != oneID {
		t.Fatalf("a longer route rigs with %q, want %q", longID, oneID)
	}
	if longReads != oneReads {
		t.Fatalf("a 4-step route read the Offerings %d times, a 1-step route %d: reads must not grow with the route", longReads, oneReads)
	}
}
