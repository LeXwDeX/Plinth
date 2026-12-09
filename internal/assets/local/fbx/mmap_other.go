//go:build !unix

package fbx

import "github.com/tetratelabs/wazero/experimental"

func memoryAllocator() experimental.MemoryAllocator { return nil }
