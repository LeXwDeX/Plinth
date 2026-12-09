package modelsource_test

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	inputassets "github.com/LeXwDeX/Plinth/internal/assets/input"
	"github.com/LeXwDeX/Plinth/internal/assets/local"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/assets/modelsource"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func targetUploadFixture(t *testing.T) (*inputassets.Service, *modelsource.Service, *sqlite.Repository) {
	t.Helper()
	dir := t.TempDir()
	repo, err := sqlitetest.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { repo.Close() })
	blobs, err := local.New(filepath.Join(dir, "storage"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { blobs.Close() })
	native, err := inputassets.NewWithConfig(repo, blobs, inputassets.Config{UploadValidator: modelsource.UploadValidator(policy(), "model", []string{".glb"}, []string{"model/gltf-binary"})})
	if err != nil {
		t.Fatal(err)
	}
	source, err := modelsource.New(native, policy())
	if err != nil {
		t.Fatal(err)
	}
	return native, source, repo
}

// budgetParameter is a source parameter whose frozen budget allows one triangle
// (the global policy of the fixture allows 500,000).
func budgetParameter(requireTextures bool) generation.Parameter {
	frozen := policy()
	frozen.Limits.MaxTriangles = 1
	parameter := offering(requireTextures).Parameters[0]
	parameter.UploadedModel.ProfileRevision = modelinput.ProfileRevision
	parameter.UploadedModel.ProfileLimits = frozenLimits(frozen)
	return parameter
}

func uploadFor(native *inputassets.Service, body []byte, target *generation.Parameter) (generation.InputAsset, error) {
	return native.UploadAsset(context.Background(), "owner", generation.InputAssetUpload{
		Body: bytes.NewReader(body), OriginalFilename: "mesh.glb", AssetType: "model", MediaType: "model/gltf-binary", MaxBytes: 10 << 20, ModelTarget: target,
	})
}

func registered(t *testing.T, repo *sqlite.Repository) int {
	t.Helper()
	_, total, err := repo.ListOwnedInputAssets(context.Background(), "owner", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	return total
}

// #1013: a file over the parameter's frozen budget is refused when it is
// uploaded for that parameter, registers nothing, and is exactly the file the
// selection-time check refuses; a file within the budget goes through; an
// upload that names no parameter keeps the global policy.
func TestUploadForAParameterIsJudgedUnderItsFrozenBudgetBeforeRegistration(t *testing.T) {
	ctx := context.Background()
	over := modelinputtest.Large(modelinputtest.LargeOptions{Grid: 3}) // 8 triangles
	within := modelinputtest.Triangle(modelinputtest.Options{})        // 1 triangle
	parameter := budgetParameter(false)

	t.Run("over the budget is refused and registers nothing", func(t *testing.T) {
		native, _, repo := targetUploadFixture(t)
		if _, err := uploadFor(native, over, &parameter); !generation.IsCode(err, generation.ErrModelInputLimit) {
			t.Fatalf("upload over the parameter budget: %v", err)
		}
		if n := registered(t, repo); n != 0 {
			t.Fatalf("registered %d assets after the refused upload", n)
		}
	})
	t.Run("within the budget registers and selection accepts it", func(t *testing.T) {
		native, source, repo := targetUploadFixture(t)
		asset, err := uploadFor(native, within, &parameter)
		if err != nil || registered(t, repo) != 1 {
			t.Fatalf("upload within the budget: %v", err)
		}
		if _, _, err := source.InspectForParameter(ctx, "owner", asset.ID, parameter); err != nil {
			t.Fatalf("selection refused a file the upload accepted: %v", err)
		}
	})
	t.Run("without a parameter the global policy applies and selection is where it fails", func(t *testing.T) {
		native, source, repo := targetUploadFixture(t)
		asset, err := uploadFor(native, over, nil)
		if err != nil || registered(t, repo) != 1 {
			t.Fatalf("a general upload over a parameter budget but within the global policy: %v", err)
		}
		if _, _, err := source.InspectForParameter(ctx, "owner", asset.ID, parameter); !generation.IsCode(err, generation.ErrModelInputLimit) {
			t.Fatalf("selection of the same file: %v", err)
		}
	})
	t.Run("a texture requirement is the same refusal at upload", func(t *testing.T) {
		native, _, repo := targetUploadFixture(t)
		needsTextures := budgetParameter(true)
		needsTextures.UploadedModel.ProfileLimits.MaxTriangles = 500000
		if _, err := uploadFor(native, within, &needsTextures); !generation.IsCode(err, generation.ErrUnsupportedModelInput) {
			t.Fatalf("untextured upload for a textured parameter: %v", err)
		}
		if registered(t, repo) != 0 {
			t.Fatal("registered the refused upload")
		}
	})
	t.Run("a parameter that takes no uploaded model, or has a broken snapshot, refuses", func(t *testing.T) {
		native, _, repo := targetUploadFixture(t)
		plain := schema.Parameter{Name: "x", Type: "asset"}
		if _, err := uploadFor(native, within, &plain); !generation.IsCode(err, generation.ErrUnsupportedModelInput) {
			t.Fatalf("parameter without uploaded_model: %v", err)
		}
		broken := budgetParameter(false)
		broken.UploadedModel.ProfileLimits = nil
		if _, err := uploadFor(native, within, &broken); !generation.IsCode(err, generation.ErrInvalidInput) {
			t.Fatalf("incomplete snapshot: %v", err)
		}
		if registered(t, repo) != 0 {
			t.Fatal("registered a refused upload")
		}
	})
}

func TestTargetMaxBytesIsTheSmallestOfTheProfileSnapshotAndParameter(t *testing.T) {
	snapshot := func(snapshotBytes, parameterBytes int64) generation.Parameter {
		frozen := policy()
		frozen.Limits.MaxBytes = snapshotBytes
		parameter := offering(false).Parameters[0]
		parameter.UploadedModel.ProfileRevision = modelinput.ProfileRevision
		parameter.UploadedModel.ProfileLimits = frozenLimits(frozen)
		parameter.MaxBytes = parameterBytes
		return parameter
	}
	const ceiling = 20 << 20
	for name, tc := range map[string]struct {
		parameter generation.Parameter
		want      int64
	}{
		"snapshot below the ceiling":   {snapshot(8<<20, 0), 8 << 20},
		"parameter below the snapshot": {snapshot(8<<20, 5<<20), 5 << 20},
		"ceiling below both":           {snapshot(30<<20, 50<<20), ceiling},
		"legacy declaration":           {func() generation.Parameter { p := offering(false).Parameters[0]; p.MaxBytes = 7 << 20; return p }(), 7 << 20},
	} {
		got, err := modelsource.TargetMaxBytes(tc.parameter, ceiling)
		if err != nil || got != tc.want {
			t.Fatalf("%s: got %d, %v; want %d", name, got, err, tc.want)
		}
	}
	if _, err := modelsource.TargetMaxBytes(schema.Parameter{Name: "x"}, ceiling); !generation.IsCode(err, generation.ErrUnsupportedModelInput) {
		t.Fatalf("a parameter without uploaded_model: %v", err)
	}
}
