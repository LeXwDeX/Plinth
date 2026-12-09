//go:build ignore

// import_fixtures writes the FBX files the import-model regression (#951) needs, from the same programmatic
// generator the converter tests use (internal/testutil/fbxfixture): no third-party file and nothing committed.
// It is run from the repository root as
//
//	go run scripts/smoke/import_fixtures.go <directory>
//
// and writes, into the directory:
//
//	plain.fbx         binary FBX 7.4, a one-metre cube, no skeleton or animation (imports without a notice)
//	motion.fbx        binary FBX 7.4, a cube with two bones, a skin deformer and an animation stack (notice: motion ignored)
//	motion-ascii.fbx  the same scene as ASCII FBX
//
// The build tag keeps it out of normal builds.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/LeXwDeX/Plinth/internal/testutil/fbxfixture"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run scripts/smoke/import_fixtures.go <directory>")
		os.Exit(2)
	}
	dir := os.Args[1]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	files := map[string][]byte{
		"plain.fbx":        fbxfixture.Binary(fbxfixture.SceneOpts{}),
		"motion.fbx":       fbxfixture.Binary(fbxfixture.SceneOpts{Skin: true, UnitCM: 1}),
		"motion-ascii.fbx": fbxfixture.ASCII(fbxfixture.SceneOpts{Skin: true, UnitCM: 1}),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s %d\n", name, len(data))
	}
}
