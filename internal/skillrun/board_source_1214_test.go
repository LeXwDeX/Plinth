package skillrun

import (
	"context"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1214: only the steps that use the run's original picture carry its board
// mark, and a run without one keeps the recipe's hash as before.
func TestBoardSourceMarksOnlyTheStepsThatUseTheOriginalPicture1214(t *testing.T) {
	step := func(key, source string, include bool) StepSpec {
		return StepSpec{Key: key, Label: key, Capability: "image-to-image", OfferingID: "offering", OfferingRevision: "r2",
			PromptTemplate: key, PromptParameter: "prompt", SourceParameter: "reference_assets", OutputRole: "image",
			SourceStepKey: source, IncludeSourceAsset: include}
	}
	recipe := Recipe{ID: "three-view", Revision: "r1", Steps: []StepSpec{step("front", "", false), step("left", "front", false), step("back", "front", true)}}
	service, err := NewService(&createdRunStore{}, fixedRecipe{recipe})
	if err != nil {
		t.Fatal(err)
	}
	create := func(board bool) Run {
		run, err := service.Create(context.Background(), CreateCommand{OwnerID: "owner", SessionID: "session", RecipeID: "three-view",
			ExpectedRevision: "r1", SelectedOfferingID: "offering", SourceAssetID: "source", IdempotencyKey: "key", SourceFromBoard: board})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	want := map[string][]generation.AssetID{"front": {"source"}, "left": nil, "back": {"source"}}
	for _, made := range create(true).Steps {
		execution := Execution{Step: made, SourceAssetID: "source"}
		if made.Spec.SourceStepKey != "" {
			execution.SourceAssetID = "front-view"
		}
		if made.Spec.IncludeSourceAsset {
			execution.AdditionalSourceAssetIDs = []generation.AssetID{"source"}
		}
		if got := execution.boardAssets(); !reflect.DeepEqual(got, want[made.Spec.Key]) {
			t.Fatalf("%s = %v, want %v", made.Spec.Key, got, want[made.Spec.Key])
		}
	}
	for index, plain := range create(false).Steps {
		if !reflect.DeepEqual(plain.Spec, recipe.Steps[index]) {
			t.Fatalf("a run without a board source changed its recipe: %+v", plain.Spec)
		}
	}
}
