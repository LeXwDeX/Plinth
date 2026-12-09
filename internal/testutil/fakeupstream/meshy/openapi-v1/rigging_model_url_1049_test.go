package meshyopenapiv1

import (
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #1049: the Rigging page (https://docs.meshy.ai/en/api/rigging-and-animation,
// read 2026-12-09) takes a GLB file only: a model_url with another extension is
// a 400 "Only .glb is supported." under Invalid model format. A URL without an
// extension is not judged, as the texture_image_url format is not.
func TestRiggingRefusesAModelURLThatIsNotAGLB(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for _, tc := range []struct {
		modelURL string
		refused  bool
	}{
		{"https://example.test/character.glb", false},
		{"https://example.test/character.GLB?sig=1", false},
		{"https://example.test/character", false},
		{"https://example.test/character.fbx", true},
		{"https://example.test/character.gltf", true},
		{"https://example.test/character.obj?sig=1", true},
	} {
		status, _, body := f.Do("POST", f.v1("/rigging"), key, map[string]any{"model_url": tc.modelURL})
		if tc.refused {
			if status != http.StatusBadRequest || body["message"] != "Only .glb is supported." {
				t.Errorf("%s = %d %v, want 400 Only .glb is supported.", tc.modelURL, status, body)
			}
		} else if status != http.StatusAccepted {
			t.Errorf("%s = %d %v, want 202", tc.modelURL, status, body)
		}
	}
}
