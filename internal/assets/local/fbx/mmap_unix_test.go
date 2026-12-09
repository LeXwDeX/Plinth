//go:build unix

package fbx

import "testing"

// The heap fallback must hand wazero a non-nil buffer for the module minimum
// (wazero slices it without a nil check), keep contents across growth and
// refuse to grow past max.
func TestHeapMemoryFallback(t *testing.T) {
	m := &heapMemory{max: 4 << 16}
	b := m.Reallocate(1 << 16)
	if len(b) != 1<<16 {
		t.Fatalf("initial len %d", len(b))
	}
	b[0], b[len(b)-1] = 7, 9
	b = m.Reallocate(3 << 16)
	if len(b) != 3<<16 || b[0] != 7 || b[1<<16-1] != 9 {
		t.Fatalf("growth lost contents: len %d", len(b))
	}
	if m.Reallocate(5<<16) != nil {
		t.Fatal("grew past max")
	}
	m.Free()
}
