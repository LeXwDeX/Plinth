package meshyopenapiv1

import (
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

// #870: the stand-in of a "one-step 3D processing failure" for the Agent reply
// sampling (register entry meshy-openapi-v1/uv-unwrap-face-limit, constructed
// from https://docs.meshy.ai/en/api/uv-unwrap, checked 2026-12-08): a UV unwrap
// of a source over 40,000 faces answers 400 {message} at create and makes no
// task. The fake estimates the source's faces from its requested polycount (a
// quad counts twice); an unspecified polycount stays within the limit.
func TestUVUnwrapRefusesASourceOverTheFaceLimit(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	generate := func(extra map[string]any) string {
		body := map[string]any{"image_url": "https://example.test/a.png"}
		for name, value := range extra {
			body[name] = value
		}
		id := f.create("/image-to-3d", body)
		f.finish("/image-to-3d", id, key)
		return id
	}
	refused := func(t *testing.T, source string) bool {
		t.Helper()
		status, _, body := f.Do("POST", f.v1("/uv-unwrap"), key, map[string]any{"input_task_id": source})
		if status == http.StatusAccepted {
			return false
		}
		if status != http.StatusBadRequest {
			t.Fatalf("status %d body %v", status, body)
		}
		if message, _ := body["message"].(string); len(body) != 1 || message == "" {
			t.Fatalf("the refusal must be a message-only body, got %v", body)
		}
		return true
	}

	over := generate(map[string]any{"should_remesh": true, "target_polycount": 60000})
	limit := generate(map[string]any{"should_remesh": true, "target_polycount": core.MaxUVUnwrapFaces})
	quadOver := generate(map[string]any{"should_remesh": true, "target_polycount": 25000, "topology": "quad"})
	unnamed := generate(nil)

	if !refused(t, over) {
		t.Fatal("a source of 60,000 faces was accepted")
	}
	if !refused(t, quadOver) {
		t.Fatal("a quad source of 25,000 faces (50,000 triangles) was accepted")
	}
	if refused(t, limit) {
		t.Fatal("a source at exactly the limit was refused")
	}
	if refused(t, unnamed) {
		t.Fatal("a source with no named polycount was refused")
	}
}
