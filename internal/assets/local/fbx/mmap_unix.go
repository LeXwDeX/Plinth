//go:build unix

package fbx

import (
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
	buf, err := syscall.Mmap(-1, 0, int(max), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return failedMemory{}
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

type failedMemory struct{}

func (failedMemory) Reallocate(uint64) []byte { return nil }
func (failedMemory) Free()                    {}

func memoryAllocator() experimental.MemoryAllocator { return mmapAllocator{} }
