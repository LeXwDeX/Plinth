package skillrun

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

func sourceSteps1429(include bool) []StepSpec {
	step := func(key, source string, more ...string) StepSpec {
		return StepSpec{Key: key, Label: key, Capability: "image-to-image", OfferingID: "offering", OfferingRevision: "r2",
			PromptTemplate: key, PromptParameter: "prompt", SourceParameter: "reference_assets", OutputRole: "image",
			SourceStepKey: source, AdditionalSourceStepKeys: more, IncludeSourceAsset: include && source != ""}
	}
	return []StepSpec{step("front", ""), step("left", "front"), step("perspective", "front", "left")}
}

// #1429: a step drawn from several views gets them in the declared order, the
// original picture last, and none of them may be missing or refused.
func TestStepSourcesAreTheViewsInOrderThenTheOriginal1429(t *testing.T) {
	for _, include := range []bool{false, true} {
		run := Run{SourceAssetID: "original"}
		for _, spec := range sourceSteps1429(include) {
			run.Steps = append(run.Steps, Step{Spec: spec, Phase: Planned, Review: Unreviewed})
		}
		perspective := run.Steps[2].Spec
		front, left := &run.Steps[0], &run.Steps[1]
		front.Phase, front.Review, front.OutputAssetID = OutputReady, Accepted, "front-view"
		for _, state := range []struct {
			phase  StepPhase
			review ReviewStatus
		}{{Planned, Unreviewed}, {TaskBound, Unreviewed}, {OutputReady, Unreviewed}, {OutputReady, Rejected}} {
			left.Phase, left.Review, left.OutputAssetID = state.phase, state.review, "left-view"
			if got, err := StepSources(run, perspective); !errors.Is(err, ErrConflict) {
				t.Fatalf("left %+v: sources = %v, %v", state, got, err)
			}
		}
		left.Review = Accepted
		want := ids("front-view", "left-view")
		if include {
			want = append(want, "original")
		}
		if got, err := StepSources(run, perspective); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("sources = %v, %v, want %v", got, err, want)
		}
		input, err := stepInput(perspective, want)
		if err != nil || !MatchesPreparedInput(perspective, want, input) {
			t.Fatalf("frozen input = %s, %v", input, err)
		}
		if swapped := append(ids("left-view", "front-view"), want[2:]...); MatchesPreparedInput(perspective, swapped, input) {
			t.Fatal("the frozen order of the views does not count")
		}
		left.ReplacementAssetID, want[1] = "left-upload", "left-upload"
		if got, err := StepSources(run, perspective); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("sources after a replacement = %v, %v, want %v", got, err, want)
		}
	}
}

func TestRecipeAdditionalSourcesAreEarlierDistinctSteps1429(t *testing.T) {
	recipe := func(change func([]StepSpec)) Recipe {
		steps := sourceSteps1429(false)
		change(steps)
		return Recipe{ID: "three-view", Revision: "r1", Steps: steps}
	}
	if err := ValidateRecipe(recipe(func([]StepSpec) {})); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func([]StepSpec){
		"later step":     func(steps []StepSpec) { steps[1].AdditionalSourceStepKeys = []string{"perspective"} },
		"unknown step":   func(steps []StepSpec) { steps[2].AdditionalSourceStepKeys = []string{"top"} },
		"same as source": func(steps []StepSpec) { steps[2].AdditionalSourceStepKeys = []string{"front"} },
		"twice":          func(steps []StepSpec) { steps[2].AdditionalSourceStepKeys = []string{"left", "left"} },
		"no main source": func(steps []StepSpec) { steps[2].SourceStepKey = "" },
	} {
		if err := ValidateRecipe(recipe(change)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The board mark stays on the original picture, which is the last one sent.
func TestBoardMarkIsOnTheOriginalAmongSeveralSources1429(t *testing.T) {
	steps := sourceSteps1429(true)
	service, err := NewService(&createdRunStore{}, fixedRecipe{Recipe{ID: "three-view", Revision: "r1", Steps: steps}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := service.Create(context.Background(), CreateCommand{OwnerID: "owner", SessionID: "session", RecipeID: "three-view",
		ExpectedRevision: "r1", SelectedOfferingID: "offering", SourceAssetID: "source", IdempotencyKey: "key", SourceFromBoard: true})
	if err != nil {
		t.Fatal(err)
	}
	execution := Execution{Step: run.Steps[2], SourceAssetID: "front-view",
		AdditionalSourceAssetIDs: []generation.AssetID{"left-view", "source"}}
	if got := execution.boardAssets(); !reflect.DeepEqual(got, ids("source")) {
		t.Fatalf("board pictures = %v", got)
	}
}
