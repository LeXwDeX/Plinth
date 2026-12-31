package generationtool_test

import (
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func pictureHistory(h *processingHarness) []chat.Message {
	return []chat.Message{{Role: h.app.Chat.Roles.User, Content: "split it", ImageURLs: []string{"/api/v1/assets/asset-reference"},
		Attachments: []chat.Attachment{{Handle: "@img1", Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload, ImageSlot: 1}}}}
}

// #187 D: Bang segmentation of a local model needs a reference image; the
// free process_model tool now takes one by handle, like retexture_model.
func TestProcessModelPassesANamedReferenceImageToBang(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", hyper3DGLBTasks)
	result, _ := h.runAs("owner-a", "session-a", "process_model",
		`{"step":"mesh-segmentation","source_task_id":"model-1","offering_id":"hyper3d/bang/local-model","reference_handles":["@img1"]}`, pictureHistory(h))
	if result.NoSubmission {
		t.Fatalf("Bang with a reference image refused: %+v", result)
	}
	input := h.frozenInput(0)
	if input["reference_image"] != "configured-input-asset" || input["source_asset"] != "model-1-glb" {
		t.Fatalf("frozen input %+v", input)
	}
}

// A step whose service takes no reference image refuses a named one, and a
// picture that is only selected in the UI is not forced onto such a step.
func TestProcessModelReferenceOnlyWhenTheStepDeclaresOne(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ := h.runAs("owner-a", "session-a", "process_model", `{"step":"remesh","source_task_id":"model-1","reference_handles":["@img1"]}`, pictureHistory(h))
	h.expectRejected(result, "reference")

	h = newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ = h.runWith("owner-a", "session-a", "process_model", `{"step":"remesh","source_task_id":"model-1"}`, pictureHistory(h),
		chat.TurnOptions{ReferenceImageIndices: []int{1}})
	if result.NoSubmission {
		t.Fatalf("a selected picture blocked remesh: %+v", result)
	}
}

// #1264: a processing step records that its reference picture came from a board
// layer, as a generation step does (#1214); the same picture named by its chat
// handle records nothing.
func TestProcessingStepKeepsThatItsReferenceCameFromTheBoard1264(t *testing.T) {
	t.Parallel()
	for handle, want := range map[string][]generation.AssetID{"@canvas1": {"configured-input-asset"}, "@img1": nil} {
		h := newProcessingHarness(t, "auto", hyper3DGLBTasks)
		result, _ := h.runWith("owner-a", "session-a", "process_model",
			`{"step":"mesh-segmentation","source_task_id":"model-1","offering_id":"hyper3d/bang/local-model","reference_handles":["`+handle+`"]}`, pictureHistory(h),
			chat.TurnOptions{CanvasContext: &chat.CanvasContext{Total: 1, Layers: []chat.CanvasLayerContext{
				{ID: "n1", Type: "image", Handle: "@canvas1", Picture: &chat.Attachment{Kind: chat.AttachmentKindImage, URL: "/api/v1/assets/asset-reference"}}}}})
		if result.NoSubmission || len(h.gateway.frozen) != 1 {
			t.Fatalf("%s: %+v", handle, result)
		}
		if got := h.gateway.frozen[0].BoardAssets; !slices.Equal(got, want) {
			t.Fatalf("%s: board assets = %v, want %v", handle, got, want)
		}
	}
}
