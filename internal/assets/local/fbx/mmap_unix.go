//go:build unix

package fbx

import (
	"math"
	"syscall"

	"github.com/tetratelabs/wazero/experimental"
)

// The default wazero allocator grows linear memory with append, so growing a
// guest to ~1 GiB leaves the old buffers as Go heap garbage and the host RSS
// reaches 2-3x the guest peak. This allocator reserves the guest's maximum once
// with an anonymous mapping (pages are committed only when touched) and never
// moves it, so host RSS tracks the guest's real peak.
type mmapAllocator struct{}

type mmapMemory struct{ buf []byte }

func (mmapAllocator) Allocate(_, max uint64) experimental.LinearMemory {
	if max > uint64(math.MaxInt) {
		return &heapMemory{max: max}
	}
	buf, err := syscall.Mmap(-1, 0, int(max), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		// wazero slices the initial buffer to the module minimum without a nil
		// check, so a failed reservation (RLIMIT_AS, strict overcommit) must not
		// return nil here or the host panics; fall back to Go-heap memory.
		return &heapMemory{max: max}
	}
	return &mmapMemory{buf: buf}
}

func (m *mmapMemory) Reallocate(size uint64) []byte {
	if size > uint64(cap(m.buf)) {
		return nil
	}
	return m.buf[:size]
}

func (m *mmapMemory) Free() {
	if m.buf != nil {
		_ = syscall.Munmap(m.buf[:cap(m.buf)])
		m.buf = nil
	}
}

// heapMemory is the fallback when the reservation cannot be mapped: it behaves
// like wazero's default allocator (append on growth so repeated page-sized
// memory.grow calls stay amortised, bounded by max).
type heapMemory struct {
	buf []byte
	max uint64
}

func (m *heapMemory) Reallocate(size uint64) []byte {
	if size > m.max || size > uint64(math.MaxInt) {
		return nil
	}
	if c := uint64(cap(m.buf)); size > c {
		m.buf = append(m.buf[:c], make([]byte, size-c)...)
	}
	m.buf = m.buf[:size]
	return m.buf
}

func (m *heapMemory) Free() { m.buf = nil }

func memoryAllocator() experimental.MemoryAllocator { return mmapAllocator{} }
