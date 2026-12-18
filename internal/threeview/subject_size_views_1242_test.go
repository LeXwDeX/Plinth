package threeview

import (
	"context"
	"image"
	"image/color"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// #1242: a flat subject (a disc) seen from the side is a thin strip of the
// same height. Its subject share is far below the front's whatever is drawn,
// so comparing it only rejects every redraw. The scene is synthetic.
func flatDiscPicture(halfWidth int) *image.NRGBA {
	picture := image.NewNRGBA(image.Rect(0, 0, sceneWidth, sceneHeight))
	backdrop := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	disc := color.NRGBA{R: 160, G: 60, B: 40, A: 255}
	centre := sceneWidth / 2
	for y := 0; y < sceneHeight; y++ {
		for x := 0; x < sceneWidth; x++ {
			fill := backdrop
			if y >= 40 && y < 200 && x >= centre-halfWidth && x < centre+halfWidth {
				fill = disc
			}
			picture.SetNRGBA(x, y, fill)
		}
	}
	return picture
}

func flatDiscChecks(t *testing.T, view string, side *image.NRGBA) []viewCheck {
	t.Helper()
	service := &Service{schema: defaultThreeViewSchema(t), assets: checkAssets{pictures: map[generation.AssetID][]byte{
		"front-output": scenePNG(t, flatDiscPicture(80)), "view-output": scenePNG(t, side),
	}}}
	run := skillrun.Run{RecipeID: "image-three-view", Steps: []skillrun.Step{
		{Spec: skillrun.StepSpec{Key: "front"}, Phase: skillrun.OutputReady, Review: skillrun.Accepted,
			OutputAssetID: "front-output"},
		{Spec: skillrun.StepSpec{Key: view, SourceStepKey: "front", IncludeSourceAsset: true},
			Phase: skillrun.OutputReady, OutputAssetID: "view-output"},
	}}
	checks, err := service.viewChecks(context.Background(), "owner", run, run.Steps[1])
	if err != nil {
		t.Fatal(err)
	}
	return checks
}

func checkNamed(checks []viewCheck, name string) (viewCheck, bool) {
	for _, check := range checks {
		if check.Name == name {
			return check, true
		}
	}
	return viewCheck{}, false
}

func TestSideViewOfAFlatSubjectIsNotComparedBySubjectShare(t *testing.T) {
	checks := flatDiscChecks(t, "left", flatDiscPicture(6))
	if check, found := checkNamed(checks, "subject_size_delta"); found {
		t.Fatalf("the side view was compared by subject share: %+v", check)
	}
	// The other geometry checks still read the side view: the strip has the
	// disc's height, so the height check runs and passes.
	height, found := checkNamed(checks, "silhouette_height_delta")
	if !found || height.Status != imageinspect.StatusPass {
		t.Fatalf("silhouette height on the side view = %+v found=%v", height, found)
	}
	// A side view of a different height is still rejected.
	short := image.NewNRGBA(image.Rect(0, 0, sceneWidth, sceneHeight))
	for y := 0; y < sceneHeight; y++ {
		for x := 0; x < sceneWidth; x++ {
			short.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			if y >= 100 && y < 140 && x >= 94 && x < 106 {
				short.SetNRGBA(x, y, color.NRGBA{R: 160, G: 60, B: 40, A: 255})
			}
		}
	}
	if !failedNames(flatDiscChecks(t, "left", short))["silhouette_height_delta"] {
		t.Fatal("a side view of a different height was not rejected")
	}
}

func TestBackViewIsStillComparedBySubjectShare(t *testing.T) {
	checks := flatDiscChecks(t, "back", flatDiscPicture(6))
	check, found := checkNamed(checks, "subject_size_delta")
	if !found || check.Status != imageinspect.StatusFail {
		t.Fatalf("the back view is no longer compared by subject share: %+v found=%v", check, found)
	}
	if check, found := checkNamed(flatDiscChecks(t, "back", flatDiscPicture(80)), "subject_size_delta"); !found ||
		check.Status != imageinspect.StatusPass {
		t.Fatalf("a back view with the front's outline = %+v found=%v", check, found)
	}
}
