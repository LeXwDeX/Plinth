package chat

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1104: only the steps refine_image runs resolve with the frozen mask's test; a
// background-removal step, a 3D step and a turn without a mask are not narrowed.
func TestAPlanStepBindsTheMaskOnlyWhereTheExecutionDoes1104(t *testing.T) {
	withMask := ToolCommand{Options: TurnOptions{SelectionMask: &SelectionMask{MaskAssetID: "mask"}}}
	image := string(generation.DomainImage)
	if planStepMaskBinding(withMask, image, string(generation.ImageToImage)) == nil {
		t.Fatal("an image-to-image step on a mask turn binds the mask")
	}
	if planStepMaskBinding(withMask, image, string(generation.TextToImage)) == nil {
		t.Fatal("refine_image binds the mask for text-to-image too")
	}
	if planStepMaskBinding(withMask, image, "background-removal") != nil {
		t.Fatal("remove_background ignores the mask")
	}
	if planStepMaskBinding(withMask, string(generation.DomainModel3D), string(generation.ImageTo3D)) != nil {
		t.Fatal("a 3D step has no mask to bind")
	}
	if planStepMaskBinding(ToolCommand{}, image, string(generation.ImageToImage)) != nil {
		t.Fatal("no mask, nothing to bind")
	}
}
