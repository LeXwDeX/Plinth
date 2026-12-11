package fbx

import (
	"context"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fbxfixture"
)

// engineKept reports the memory ceiling of the engine the process keeps (0 when
// none), read under the same slot a conversion holds.
func engineKept() uint32 {
	slot <- struct{}{}
	defer func() { <-slot }()
	if current == nil {
		return 0
	}
	return current.pages
}

// #1069: the process keeps one engine, for the memory ceiling of the latest call.
// Two ceilings (a Catalog change of max_fbx_memory_pages while old and new Tasks
// overlap) used to leave two sandboxes alive, the old one never released.
func TestOnlyOneEngineIsKeptWhateverTheMemoryCeilings(t *testing.T) {
	raw := fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true})
	run := func(pages uint32) {
		t.Helper()
		lim := DefaultLimits()
		lim.MemoryPages = pages
		if res, err := Extract(context.Background(), raw, lim); err != nil || len(res.Primitives) == 0 {
			t.Fatalf("pages %d: %v", pages, err)
		}
	}
	run(24576)
	if got := engineKept(); got != 24576 {
		t.Fatalf("kept engine = %d pages, want 24576", got)
	}
	old := current.runtime
	run(16384)
	if got := engineKept(); got != 16384 {
		t.Fatalf("after a different ceiling the kept engine = %d pages, want 16384", got)
	}
	// The replaced runtime was closed, not left in memory: a closed runtime refuses new modules.
	if _, err := old.CompileModule(context.Background(), extractModule); err == nil {
		t.Fatal("the replaced engine's runtime is still open")
	}
	// The same ceiling again reuses the kept engine.
	kept := current
	run(16384)
	if current != kept {
		t.Fatal("the same ceiling rebuilt the engine")
	}
	// Overlapping Tasks with different ceilings take turns on the one slot.
	// t.Fatalf must not be called off the test goroutine, so these report with t.Errorf.
	var wait sync.WaitGroup
	for _, pages := range []uint32{16384, 24576, 16384, 24576} {
		wait.Add(1)
		go func() {
			defer wait.Done()
			lim := DefaultLimits()
			lim.MemoryPages = pages
			if res, err := Extract(context.Background(), raw, lim); err != nil || len(res.Primitives) == 0 {
				t.Errorf("concurrent pages %d: %v", pages, err)
			}
		}()
	}
	wait.Wait()
	if got := engineKept(); got != 16384 && got != 24576 {
		t.Fatalf("kept engine = %d pages", got)
	}
}
