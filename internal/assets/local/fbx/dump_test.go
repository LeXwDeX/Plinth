package fbx_test

import (
	"os"
	"path/filepath"
	"testing"
)

// PLINTH_FBX_DUMP=<dir> writes the generated fixtures to disk for inspection with other tools.
func TestDumpFixtures(t *testing.T) {
	dir := os.Getenv("PLINTH_FBX_DUMP")
	if dir == "" {
		t.Skip("set PLINTH_FBX_DUMP=<dir> to write the fixtures")
	}
	for name, mode := range map[string]string{"big-binary.fbx": "binary", "big-deflate.fbx": "deflate", "big-ascii.fbx": "ascii"} {
		if os.Getenv("PLINTH_FBX_DUMP_BIG") == "" {
			break
		}
		raw, _ := bigGridFBX(100<<20, mode)
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("PLINTH_FBX_DUMP_BIG") != "" {
		heavy := map[string]sceneOpts{
			"big-texture.fbx":   {skin: true, texture: true, zUp: true, texBytes: 95 << 20},
			"big-animation.fbx": {skin: true, zUp: true, animKeys: 8_000_000},
		}
		for name, ho := range heavy {
			if err := os.WriteFile(filepath.Join(dir, name), binaryFixture(ho), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	o := sceneOpts{skin: true, texture: true, zUp: true, unitCM: 1}
	for name, raw := range map[string][]byte{"skinned-binary.fbx": binaryFixture(o), "skinned-ascii.fbx": asciiFixture(o)} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
