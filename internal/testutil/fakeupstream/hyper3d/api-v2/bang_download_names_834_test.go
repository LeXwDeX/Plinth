package hyper3dapiv2

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #834: the file a finished Bang run lists depends on the material it was asked
// for. The two names with evidence are None, "base.glb" (the Bang sample of
// 2026-10-29, which asked for None), and PBR, "base_high_pbr.glb" (the real
// round of 2026-11-24, #568). The names of Shaded, All and Hybrid have no
// official text and no sample; the fake lists the PBR pack name for them, which
// is constructed and a gap (docs/fake-register.md), so a Plinth rule that
// selects those packs is not proved real by this fake.
func TestBangListsTheFileOfItsMaterial(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	gen := submit(t, f, "/rodin", textForm())
	poll(t, f, gen)
	for _, tc := range []struct {
		material   string
		resolution string
		want       string
	}{
		{"None", "High", "base.glb"},
		{"None", "Basic", "base.glb"},
		{"PBR", "High", "base_high_pbr.glb"},
		{"PBR", "Basic", "base_basic_pbr.glb"},
		{"Shaded", "High", "base_high_pbr.glb"},
		{"All", "High", "base_high_pbr.glb"},
		{"Hybrid", "High", "base_high_pbr.glb"},
	} {
		bang := submit(t, f, "/bang", form(map[string]string{"asset_id": gen.uuid, "material": tc.material, "resolution": tc.resolution}))
		poll(t, f, bang)
		if list := listOf(t, f, bang); len(list) != 1 || list[0].name != tc.want {
			t.Errorf("material %s, resolution %s lists %v, want the one file %s", tc.material, tc.resolution, list, tc.want)
		}
	}
}
