package meshyopenapiv1

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

// #1063: the Rigging page (v1) and the OpenAPI v2 RiggingRequest, read
// 2026-12-09, give the same input limit: at most 380,000 triangles, a quad
// counts as 2. The 2026-10-29 capture was taken against a documented 320000, so
// the fake must not keep that figure: a source between 320000 and 380000
// triangles rigs, and only one above 380000 fails the task when it runs (the
// real behaviour observed with a 600000-triangle source; see
// TestRiggingOfAnOversizedModelFailsTheTask).
func TestRiggingFaceLimitIsTheDocumented380000Triangles(t *testing.T) {
	if core.MaxRigFaces != 380000 {
		t.Fatalf("MaxRigFaces = %d, the Rigging page documents 380,000 triangles", core.MaxRigFaces)
	}
	f := newFixture(t, fakeupstream.Config{})
	source := f.source()
	for _, tc := range []struct {
		name      string
		topology  string
		polycount int
		rigs      bool
	}{
		{"triangle at the Remesh maximum", "triangle", 300000, true},
		{"quad over the old 320000 limit and within 380000 triangles", "quad", 160001, true},
		{"quad at exactly 380000 triangles", "quad", 190000, true},
		{"quad one face over 380000 triangles", "quad", 190001, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remesh := f.create("/remesh", map[string]any{"input_task_id": source, "topology": tc.topology, "target_polycount": tc.polycount})
			f.finish("/remesh", remesh, key)
			rig := f.create("/rigging", map[string]any{"input_task_id": remesh})
			statuses, _ := f.finish("/rigging", rig, key)
			want := core.StatusFailed
			if tc.rigs {
				want = core.StatusSucceeded
			}
			if got := statuses[len(statuses)-1]; got != want {
				t.Fatalf("%s %d: flow = %v, want %s", tc.topology, tc.polycount, statuses, want)
			}
		})
	}
}
