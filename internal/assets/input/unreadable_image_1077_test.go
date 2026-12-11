package input_test

import (
	"bytes"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1077: a plain upload is not sniffed (a model's text named m.png and declared
// image/png is stored as a picture; refusing it at upload would be a new limit
// for nobody's protection, #700). What protects the person is the first step
// that really needs a picture: it refuses the content with the Schema's own
// words and does not send the file on to a provider.
func TestAPictureThatIsNotOneIsRefusedWithTheSchemaTextWhereAPictureIsNeeded(t *testing.T) {
	h := newFitHarness(t, fitPolicy)
	asset, err := h.service.UploadAsset(t.Context(), "owner-a", generation.InputAssetUpload{
		Body: bytes.NewReader([]byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n")), OriginalFilename: "m.png", AssetType: "image",
		MediaType: "image/png", MaxBytes: 1 << 20,
	})
	if err != nil {
		t.Fatalf("the upload itself is not judged by content: %v", err)
	}
	if asset.AssetType != "image" || asset.MediaType != "image/png" {
		t.Fatalf("stored as %s %s", asset.AssetType, asset.MediaType)
	}
	constraint := schema.ImageInputConstraint{MinWidth: 15, MinHeight: 15, MaxPixels: 50_000}
	_, err = h.service.Resolve(t.Context(), "owner-a",
		referenceOffering(generation.Parameter{MaxBytes: 1 << 20, ImageInput: &constraint}), referenceInput(asset.ID))
	if got := refusalDetail(t, err); got != "参考图 unreadable" {
		t.Fatalf("refusal = %q, want the Schema's unreadable-image text", got)
	}
}
