package generation_test

import (
	"context"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// republishedCatalog serves every Offering under a new revision once
// published, as an upgrade does.
type republishedCatalog struct {
	*catalog.Catalog
	published bool
}

func (c *republishedCatalog) Get(id generation.OfferingID) (generation.Offering, bool) {
	offering, ok := c.Catalog.Get(id)
	if c.published {
		offering.Revision = "revision-after-publish"
	}
	return offering, ok
}

// #1337: the free refetch reads the failed Task's own frozen Offering and job,
// so an upgrade in between neither closes it nor makes it submit again.
func TestUpstreamRefetchSurvivesAnOfferingRevisionChange1337(t *testing.T) {
	t.Parallel()
	port := &countingPort{ProviderPort: mock.New()}
	var store *switchableStore
	var published *republishedCatalog
	h := newConfiguredHarness(t, port, nil, func(deps *generation.Dependencies) {
		store = &switchableStore{AssetStore: deps.Assets}
		deps.Assets = store
		published = &republishedCatalog{Catalog: deps.Catalog.(*catalog.Catalog)}
		deps.Catalog = published
	})
	ctx := context.Background()
	source := failAfterUpstream(t, h, store)
	published.published = true

	view, err := h.module.RefetchEligibility(ctx, "owner-a", source.ID)
	if err != nil || !view.Eligible || view.ChargedAmount == nil {
		t.Fatalf("eligibility = %#v, %v", view, err)
	}
	result, err := h.module.RefetchUpstreamResult(ctx, "owner-a", source.ID, generation.RefetchByOwner)
	if err != nil {
		t.Fatal(err)
	}
	recovered := h.runUntilTerminal(t, "owner-a", result.TaskID)
	if recovered.State != generation.TaskSucceeded || len(recovered.Assets) == 0 || recovered.Offering.Revision != source.Offering.Revision {
		t.Fatalf("refetch = %s %#v assets=%d", recovered.State, recovered.Failure, len(recovered.Assets))
	}
	if starts, _ := port.counts(); starts != 1 {
		t.Fatalf("starts = %d: the refetch submitted again", starts)
	}
}
