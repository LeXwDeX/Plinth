package tripov3

import (
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #837: the 2026-12 changelog entry and the models-texture and mesh-segment pages
// (read 2026-12-04) retire two more versions with the generation endpoints' v2.5:
// POST /models/texture model v2.5-20250123 and POST /mesh/segment model
// v1.0-20250506 are HTTP 400, code 2015 since 2026-12-01. mesh/complete's
// v1.0-20250506 and animations/rig's v2.5-20260210 "remain supported" (the same
// changelog entry). The 2015 text is the error-handling page's, as for #834;
// nothing real was sent.
func TestProcessingRetirementsAreAnswered2015(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{AccountConcurrencyLimit: -1})
	text := f.create("/generation/text-to-model", textBody(), key)
	f.finish(text, key)

	for name, tc := range map[string]struct {
		path string
		body map[string]any
	}{
		"texture on v2.5":                      {"/models/texture", map[string]any{"input": text, "model": "v2.5-20250123"}},
		"segment on v1.0":                      {"/mesh/segment", map[string]any{"input": text, "model": "v1.0-20250506"}},
		"texture v2.5 before the other values": {"/models/texture", map[string]any{"input": text, "model": "v2.5-20250123", "texture_quality": "ultra", "pbr": "yes"}},
		"segment v1.0 before the other values": {"/mesh/segment", map[string]any{"input": text, "model": "v1.0-20250506", "segmentation_granularity": "fine"}},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, body := f.do(http.MethodPost, tc.path, key, tc.body)
			if status != http.StatusBadRequest || body["code"] != float64(2015) || body["message"] != versionDeprecated || body["status"] != "error" {
				t.Fatalf("POST %s = %d %v, want 400 / 2015 %q", tc.path, status, body, versionDeprecated)
			}
		})
	}

	segment := f.create("/mesh/segment", map[string]any{"input": text, "model": "v2.0-20260430"}, key)
	f.finish(segment, key)
	for name, tc := range map[string]struct {
		path string
		body map[string]any
	}{
		"texture on the default model":   {"/models/texture", map[string]any{"input": text}},
		"texture on v3.0 (runs as v3.5)": {"/models/texture", map[string]any{"input": text, "model": "v3.0-20250812"}},
		"texture on v3.5":                {"/models/texture", map[string]any{"input": text, "model": "v3.5-20260815"}},
		"segment on the default model":   {"/mesh/segment", map[string]any{"input": text}},
		"segment on v2.0":                {"/mesh/segment", map[string]any{"input": text, "model": "v2.0-20260430"}},
		"complete keeps v1.0-20250506":   {"/mesh/complete", map[string]any{"input": segment, "model": "v1.0-20250506"}},
		"rig keeps v2.5-20260210":        {"/animations/rig", map[string]any{"input": text, "model": "v2.5-20260210", "rig_type": "quadruped"}},
	} {
		t.Run("still accepts "+name, func(t *testing.T) {
			f.expect(tc.path, tc.body, http.StatusOK, 0)
		})
	}
}

// Drift: the processing 2015 answer has the keys of the generation endpoints'
// (code, message, request_id, status, suggestion), which are the keys of the real
// create refusals of the samples, so a retirement cannot add or drop a field.
func TestDriftProcessingRetirementEnvelopeMatchesTheGenerationOne(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{AccountConcurrencyLimit: -1})
	text := f.create("/generation/text-to-model", textBody(), key)
	f.finish(text, key)
	_, _, generation := f.do(http.MethodPost, "/generation/text-to-model", key, map[string]any{"model": modelH25, "prompt": "a"})
	for _, body := range []map[string]any{
		{"input": text, "model": "v2.5-20250123"},
	} {
		_, _, texture := f.do(http.MethodPost, "/models/texture", key, body)
		assertSameKeys(t, "texture", generation, texture)
	}
	_, _, segment := f.do(http.MethodPost, "/mesh/segment", key, map[string]any{"input": text, "model": "v1.0-20250506"})
	assertSameKeys(t, "segment", generation, segment)
}

func assertSameKeys(t *testing.T, name string, want, got map[string]any) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("%s refusal keys = %v, want the generation refusal's %v", name, got, want)
	}
	for key := range want {
		if _, ok := got[key]; !ok {
			t.Fatalf("%s refusal lacks %q: %v", name, key, got)
		}
	}
}
