package fbx_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fbxfixture"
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
		raw, _ := fbxfixture.BigGrid(100<<20, mode)
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("PLINTH_FBX_DUMP_BIG") != "" {
		heavy := map[string]fbxfixture.SceneOpts{
			"big-texture.fbx":   {Skin: true, Texture: true, ZUp: true, TexBytes: 95 << 20},
			"big-animation.fbx": {Skin: true, ZUp: true, AnimKeys: 8_000_000},
		}
		for name, ho := range heavy {
			if err := os.WriteFile(filepath.Join(dir, name), fbxfixture.Binary(ho), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	o := fbxfixture.SceneOpts{Skin: true, Texture: true, ZUp: true, UnitCM: 1}
	for name, raw := range map[string][]byte{"skinned-binary.fbx": fbxfixture.Binary(o), "skinned-ascii.fbx": fbxfixture.ASCII(o)} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
