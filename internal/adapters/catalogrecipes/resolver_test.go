package catalogrecipes_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/adapters/catalogrecipes"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

func TestThreeViewRecipeResolvesSelectedImageOffering(t *testing.T) {
	source, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	recipe, ok, err := catalogrecipes.New(source).ResolveRecipe(context.Background(), "image-three-view",
		"openai/gpt-image-2/image-to-image", "")
	if err != nil || !ok {
		t.Fatalf("resolve: %+v %v", recipe, err)
	}
	if recipe.Revision != "2026-12-25.1429.1" || len(recipe.Steps) != 5 {
		t.Fatalf("unexpected versioned recipe: %+v", recipe)
	}
	// The views are the multiview view keys; only the right view (#65) and
	// the perspective view (#1429) are optional, the first uses the original source and every later view uses the
	// front view (#243).
	for index, key := range []string{"front", "left", "back", "right", "perspective"} {
		step := recipe.Steps[index]
		if step.Optional != (key == "right" || key == "perspective") {
			t.Fatalf("%s optional = %v", key, step.Optional)
		}
		if step.Key != key || step.OfferingID != "openai/gpt-image-2/image-to-image" ||
			step.PromptParameter != "prompt" || step.SourceParameter != "reference_assets" ||
			step.OfferingRevision == "" || step.PromptTemplate == "" {
			t.Fatalf("unresolved %s step: %+v", key, step)
		}
		wantSource := "front"
		if index == 0 {
			wantSource = ""
		}
		if step.SourceStepKey != wantSource {
			t.Fatalf("%s source_step_key = %q, want %q", key, step.SourceStepKey, wantSource)
		}
		wantMore := []string(nil)
		if key == "perspective" {
			wantMore = []string{"left"}
		}
		if !slices.Equal(step.AdditionalSourceStepKeys, wantMore) {
			t.Fatalf("%s additional_source_step_keys = %v, want %v", key, step.AdditionalSourceStepKeys, wantMore)
		}
	}
	if _, ok, err := catalogrecipes.New(source).ResolveRecipe(context.Background(), "image-three-view",
		"openai/gpt-image-2/text-to-image", ""); err != nil || ok {
		t.Fatalf("text offering accepted: ok=%v err=%v", ok, err)
	}
}

func TestThreeViewRecipeAppliesTheSelectedSubjectType(t *testing.T) {
	source, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(subject string) (string, string, bool, error) {
		recipe, ok, err := catalogrecipes.New(source).ResolveRecipe(context.Background(), "image-three-view",
			"openai/gpt-image-2/image-to-image", subject)
		if !ok {
			return "", "", ok, err
		}
		return recipe.Steps[0].PromptTemplate, recipe.Steps[1].PromptTemplate, ok, err
	}
	defFront, defView, ok, err := resolve("")
	if !ok || err != nil {
		t.Fatalf("default resolve: %v %v", ok, err)
	}
	if !strings.Contains(defFront, "one complete object") || strings.Contains(defFront, "{subject_") ||
		!strings.Contains(defView, "orthographic") || strings.Contains(defView, "{subject_") {
		t.Fatalf("default generic template not applied: front=%q view=%q", defFront, defView)
	}
	humanFront, humanView, ok, err := resolve("humanoid")
	if !ok || err != nil {
		t.Fatalf("humanoid resolve: %v %v", ok, err)
	}
	if !strings.Contains(humanFront, "A-pose") || !strings.Contains(humanView, "A-pose") {
		t.Fatalf("humanoid template not applied: front=%q view=%q", humanFront, humanView)
	}
	if _, _, ok, err := resolve("no-such-subject"); ok || err != nil {
		t.Fatalf("unknown subject type accepted: ok=%v err=%v", ok, err)
	}
}

// #1429: the perspective view takes the pose rule of the subject type meant for
// it, never the orthographic one of the other views, in both recipes.
func TestPerspectiveViewIsNotAskedForInOrthographicProjection(t *testing.T) {
	source, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	three := source.Application().Chat.ThreeView
	for _, purpose := range three.Purposes {
		for _, subject := range three.SubjectTypes {
			recipe, ok, err := catalogrecipes.New(source).ResolveRecipe(context.Background(), purpose.RecipeID,
				"openai/gpt-image-2/image-to-image", subject.ID)
			if !ok || err != nil {
				t.Fatalf("%s %s: %v %v", purpose.RecipeID, subject.ID, ok, err)
			}
			step := recipe.Steps[len(recipe.Steps)-1]
			prompt := step.PromptTemplate
			if step.Key != "perspective" || strings.Contains(prompt, "orthographic") || strings.Contains(prompt, "{") {
				t.Fatalf("%s %s: %s prompt = %q", purpose.RecipeID, subject.ID, step.Key, prompt)
			}
			for _, want := range []string{"Image 1 is the approved front view", "image 2 is the approved left view",
				"about 40 degrees", "toward the lower left of the frame", "true perspective projection", "50mm-equivalent",
				"never mirror the subject", "Change only the camera", "one single picture"} {
				if !strings.Contains(prompt, want) {
					t.Errorf("%s %s: the prompt lacks %q", purpose.RecipeID, subject.ID, want)
				}
			}
			if purpose.RecipeID == three.RecipeID && !strings.Contains(prompt, subject.PerspectiveConstraints) {
				t.Errorf("%s: the pose rule of %s is missing", purpose.RecipeID, subject.ID)
			}
			// The side views say which way the subject faces in the picture.
			for index, side := range map[int]string{1: "left", 3: "right"} {
				if !strings.Contains(recipe.Steps[index].PromptTemplate, "the subject faces toward the "+side+" edge of the frame") {
					t.Errorf("%s: the %s view does not say which way the subject faces", purpose.RecipeID, side)
				}
			}
		}
	}
}
