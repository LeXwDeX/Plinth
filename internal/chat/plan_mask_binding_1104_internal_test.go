package chat

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1104: only the steps refine_image runs resolve with the frozen mask's test; a
// background-removal step, a 3D step and a turn without a mask are not narrowed.
// A text-to-image step binds the mask only when it names refine_image: a plan
// step that names no tool and makes a new picture is not an edit of the masked
// one (#1104 review).
func TestAPlanStepBindsTheMaskOnlyWhereTheExecutionDoes1104(t *testing.T) {
	withMask := ToolCommand{Options: TurnOptions{SelectionMask: &SelectionMask{MaskAssetID: "mask"}}}
	image := string(generation.DomainImage)
	for _, named := range []bool{false, true} {
		if planStepMaskBinding(withMask, image, string(generation.ImageToImage), named) == nil {
			t.Fatalf("an image-to-image step on a mask turn binds the mask (named=%v)", named)
		}
		if planStepMaskBinding(withMask, image, "background-removal", named) != nil {
			t.Fatalf("remove_background ignores the mask (named=%v)", named)
		}
		if planStepMaskBinding(withMask, string(generation.DomainModel3D), string(generation.ImageTo3D), named) != nil {
			t.Fatalf("a 3D step has no mask to bind (named=%v)", named)
		}
		if planStepMaskBinding(ToolCommand{}, image, string(generation.ImageToImage), named) != nil {
			t.Fatalf("no mask, nothing to bind (named=%v)", named)
		}
	}
	if planStepMaskBinding(withMask, image, string(generation.TextToImage), true) == nil {
		t.Fatal("refine_image named on a text-to-image step binds the mask, as it runs it")
	}
	if planStepMaskBinding(withMask, image, string(generation.TextToImage), false) != nil {
		t.Fatal("a plan's text-to-image step that names no tool is no edit of the masked picture")
	}
}
