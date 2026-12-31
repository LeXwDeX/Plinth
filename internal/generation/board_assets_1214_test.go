package generation_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// #1214: the board fact is stored with the prepared input and is evidence
// only: it changes neither the frozen input nor its hash, so a grant for the
// same input stays valid with or without it.
func TestPreparedInputKeepsBoardAssetsOutsideItsHash1214(t *testing.T) {
	t.Parallel()
	h := newConfiguredHarness(t, mock.New(), nil, nil)
	ctx := context.Background()
	h.submitFixtureState.ensureSession(t, ctx, h.repository, h.clock, "owner", "session")
	prepare := func(board ...generation.AssetID) generation.PreparedInput {
		t.Helper()
		prepared, err := h.module.PrepareInput(ctx, generation.PrepareInputCommand{OwnerID: "owner", SessionID: "session",
			Capability: generation.TextToImage, OfferingID: "openai/gpt-image-2/text-to-image", Input: json.RawMessage(`{"prompt":"a fox"}`), BoardAssets: board})
		if err != nil {
			t.Fatal(err)
		}
		stored, err := h.repository.GetPreparedInput(ctx, "owner", prepared.ID)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	marked, plain := prepare("layer-1"), prepare()
	if !reflect.DeepEqual(marked.BoardAssets, []generation.AssetID{"layer-1"}) || plain.BoardAssets != nil {
		t.Fatalf("stored board assets = %v and %v", marked.BoardAssets, plain.BoardAssets)
	}
	if marked.InputHash != plain.InputHash {
		t.Fatalf("the board fact changed the input hash: %s and %s", marked.InputHash, plain.InputHash)
	}
}
