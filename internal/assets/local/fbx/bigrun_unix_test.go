//go:build unix

package fbx_test

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assets/local/fbx"
	"github.com/LeXwDeX/Plinth/internal/testutil/fbxfixture"
)

// maxRSSMiB reads the process peak RSS. Getrusage reports ru_maxrss in bytes on
// Darwin and in KiB on Linux and the BSDs.
func maxRSSMiB() float64 {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		return float64(ru.Maxrss) / (1 << 20)
	}
	return float64(ru.Maxrss) / (1 << 10)
}

// PLINTH_FBX_BIG=1 runs the ~100 MiB measurements and logs the numbers cited in #956.
// PLINTH_FBX_FILE=<path> measures one existing file instead (use a fresh process
// per file so Getrusage max RSS is meaningful).
func TestHundredMiBRun(t *testing.T) {
	if os.Getenv("PLINTH_FBX_BIG") == "" && os.Getenv("PLINTH_FBX_FILE") == "" {
		t.Skip("set PLINTH_FBX_BIG=1 or PLINTH_FBX_FILE=<path> for the 100 MiB measurement")
	}
	var raw []byte
	if path := os.Getenv("PLINTH_FBX_FILE"); path != "" {
		var err error
		if raw, err = os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
	} else {
		raw, _ = fbxfixture.BigGrid(100<<20, "binary")
	}
	pages := uint32(32768) // extract.wasm's own maximum (2 GiB); a larger runtime limit is never applied
	if v, err := strconv.Atoi(os.Getenv("PLINTH_FBX_PAGES")); err == nil {
		pages = uint32(v)
	}
	lim := fbx.DefaultLimits()
	lim.MaxInputBytes = 128 << 20
	lim.MaxTriangles = 8_000_000
	if v, err := strconv.Atoi(os.Getenv("PLINTH_FBX_TRIS")); err == nil {
		lim.MaxTriangles = uint64(v)
	}
	lim.MaxOutputBytes = 1024 << 20
	lim.MaxUfbxBytes = uint64(pages) * 65536 / 2
	lim.MemoryPages = pages
	lim.Timeout = 5 * time.Minute
	t.Logf("input %.1f MiB, wasm ceiling %d pages (%d MiB), ufbx limit %d MiB each", float64(len(raw))/(1<<20), pages, pages/16, lim.MaxUfbxBytes>>20)
	before := maxRSSMiB()
	start := time.Now()
	r, err := fbx.Extract(context.Background(), raw, lim)
	elapsed := time.Since(start)
	t.Logf("cold-engine run: %v, max RSS before %.0f MiB, after %.0f MiB", elapsed, before, maxRSSMiB())
	if err != nil {
		t.Logf("result: error %v", err)
		return
	}
	verts, indices := counts(r)
	t.Logf("wasm memory at exit %.0f MiB (%d pages); %d vertices, %d indices, response ~%.0f MiB", float64(r.MemoryPages)/16, r.MemoryPages, verts, indices, float64(verts*32+indices*4)/(1<<20))
	if os.Getenv("PLINTH_FBX_ONCE") != "" {
		return
	}
	start = time.Now()
	if _, err := fbx.Extract(context.Background(), raw, lim); err != nil {
		t.Fatal(err)
	}
	t.Logf("second run on the warm engine: %v", time.Since(start))
}
