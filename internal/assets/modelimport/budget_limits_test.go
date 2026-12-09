package modelimport

import (
	"fmt"
	"strings"
	"testing"
)

// #1029: the four shape limits are the Schema's, passed in the Budget. Each case
// converts one file under the default values (accepted or refused as before) and
// under a changed value (the verdict follows it), so a limit that is still a Go
// constant fails here.

func TestImportShapeLimitsFollowTheBudget(t *testing.T) {
	longLine := "v 0 0 0 " + strings.Repeat("1", 5000) + "\n" + cubeOBJ
	wideFace := "v 0 0 0\nv 1 0 0\nv 0 1 0\nv 1 1 0\nv 2 0 0\nf 1 2 3 4 5\n"
	// A PLY whose vertex element declares 3+extra properties, so only the
	// header-item limit decides the verdict.
	plyItems := func(extra int) []byte {
		var out strings.Builder
		out.WriteString("ply\nformat ascii 1.0\nelement vertex 4\nproperty float x\nproperty float y\nproperty float z\n")
		for i := 0; i < extra; i++ {
			fmt.Fprintf(&out, "property float extra%d\n", i)
		}
		out.WriteString("element face 1\nproperty list uchar int vertex_indices\nend_header\n")
		for _, corner := range []string{"0 0 0", "1 0 0", "1 1 0", "0 1 0"} {
			out.WriteString(corner + strings.Repeat(" 0", extra) + "\n")
		}
		out.WriteString("4 0 1 2 3\n")
		return []byte(out.String())
	}
	cases := map[string]struct {
		id     string
		raw    []byte
		narrow func(*Budget)
		want   string
	}{
		"text line":           {"obj", []byte(longLine), func(b *Budget) { b.MaxTextLine = 4096 }, "limit_text"},
		"polygon":             {"obj", []byte(wideFace), func(b *Budget) { b.MaxFaceVertices = 4 }, "limit_text"},
		"ply header size":     {"ply", []byte(asciiPLY("")), func(b *Budget) { b.MaxTextLine = 40 }, "corrupt"},
		"ply properties":      {"ply", plyItems(10), func(b *Budget) { b.MaxPLYHeaderItems = 8 }, "corrupt"},
		"ply elements":        {"ply", []byte(asciiPLY("")), func(b *Budget) { b.MaxPLYHeaderItems = 1 }, "corrupt"},
		"ply polygon":         {"ply", []byte(asciiPLY("")), func(b *Budget) { b.MaxFaceVertices = 2 }, "limit_text"},
		"skin influence sets": {"glb", skinnedFigureWithSets(2).glb(), func(b *Budget) { b.MaxSkinSets = 1 }, "limit_work"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			format, _ := ByID(tc.id)
			if _, err := format.Convert(t.Context(), tc.raw, policy(), testBudget()); err != nil {
				t.Fatalf("under the default limits the file must convert: %v", err)
			}
			narrow := testBudget()
			tc.narrow(&narrow)
			_, err := format.Convert(t.Context(), tc.raw, policy(), narrow)
			if got := reason(t, err); got != tc.want {
				t.Fatalf("under the narrowed limit: %q, want %q", got, tc.want)
			}
		})
	}
}

// skinnedFigureWithSets is the skinned fixture with extra JOINTS_n/WEIGHTS_n
// sets (all weights zero, so the baked pose is unchanged).
func skinnedFigureWithSets(sets int) *docBuilder {
	b := skinnedFigure()
	attributes := b.doc["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)["attributes"].(map[string]any)
	for i := 1; i < sets; i++ {
		attributes[fmt.Sprintf("JOINTS_%d", i)] = b.accessor(b.view(make([]byte, 16), 34962), 5121, 4, "VEC4", nil)
		attributes[fmt.Sprintf("WEIGHTS_%d", i)] = b.accessor(b.view(f32(make([]float32, 16)...), 34962), 5126, 4, "VEC4", nil)
	}
	return b
}

// A budget with a zero shape limit refuses what it bounds: the converters hold
// no default of their own to fall back on.
func TestImportZeroShapeLimitRefusesInsteadOfFallingBack(t *testing.T) {
	format, _ := ByID("obj")
	if _, err := format.Convert(t.Context(), []byte(cubeOBJ), policy(), Budget{MaxWork: 64 << 20}); err == nil {
		t.Fatal("a budget without a text-line limit must refuse, not use a built-in one")
	}
}
