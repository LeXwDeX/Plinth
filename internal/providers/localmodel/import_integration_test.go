package localmodel_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	inputassets "github.com/LeXwDeX/Plinth/internal/assets/input"
	"github.com/LeXwDeX/Plinth/internal/assets/local"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/assets/modelsource"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/providers/localmodel"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

type importStack struct {
	module *generation.Module
	repo   *sqlite.Repository
	native *inputassets.Service
	blobs  *local.Store
}

func newImportStack(t *testing.T) importStack {
	t.Helper()
	root := t.TempDir()
	repo, err := sqlitetest.Open(filepath.Join(root, "generation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	blobs, err := local.New(filepath.Join(root, "cas"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = blobs.Close() })
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	policy := uploadPolicyFrom(t, product)
	profile := product.Application().Runtime.InputAssets.ModelProfile
	validator := modelsource.WithImportUploads(modelsource.UploadValidator(policy, profile.AssetType, profile.Extensions, profile.MediaTypes))
	native, err := inputassets.NewWithConfig(repo, blobs, inputassets.Config{UploadValidator: validator})
	if err != nil {
		t.Fatal(err)
	}
	models, err := modelsource.New(native, policy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateSession(context.Background(), chat.Session{ID: "local-session", OwnerID: "owner", Title: "import fixture", CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	offering, _ := product.Get(importOfferingID)
	port, err := localmodel.New(localmodel.Config{Inputs: models, Assets: blobs})
	if err != nil {
		t.Fatal(err)
	}
	registry := providers.NewRegistry()
	if err := registry.Register(offering.AdapterKey, port); err != nil {
		t.Fatal(err)
	}
	fixture := fixtureCatalog{offerings: map[generation.OfferingID]generation.Offering{offering.ID: offering}}
	module, err := generation.New(generation.Dependencies{Conversions: generation.NoConversions, Repository: repo, Catalog: fixture, Providers: registry, Assets: blobs, Inputs: models})
	if err != nil {
		t.Fatal(err)
	}
	return importStack{module: module, repo: repo, native: native, blobs: blobs}
}

func (s importStack) upload(t *testing.T, name string, raw []byte) generation.InputAsset {
	t.Helper()
	return s.uploadAs(t, name, "model/gltf-binary", raw)
}

// uploadAs stores an import-source upload the way the upload route does: the
// media type is the registered format's, never the client's.
func (s importStack) uploadAs(t *testing.T, name, mediaType string, raw []byte) generation.InputAsset {
	t.Helper()
	asset, err := s.native.UploadAsset(context.Background(), "owner", generation.InputAssetUpload{Body: bytes.NewReader(raw), OriginalFilename: name, AssetType: schema.ImportSourceAssetType, MediaType: mediaType, MaxBytes: 100 << 20})
	if err != nil {
		t.Fatal(err)
	}
	return asset
}

func (s importStack) submit(t *testing.T, source generation.AssetID, key string) (generation.Accepted, error) {
	t.Helper()
	ctx := context.Background()
	input, _ := json.Marshal(map[string]string{"import_source": string(source)})
	prepared, err := s.module.PrepareInput(ctx, generation.PrepareInputCommand{OwnerID: "owner", SessionID: "local-session", Capability: generation.ModelImport, OfferingID: importOfferingID, Input: input})
	if err != nil {
		return generation.Accepted{}, err
	}
	grants := executiongrant.Service{Grants: s.repo, Prepared: s.repo}
	principal := executiongrant.Principal{OwnerID: "owner", ActorID: "fixture-human", Source: executiongrant.HumanBrowser}
	grant, err := grants.Prepare(ctx, executiongrant.PrepareCommand{Principal: principal, SessionID: prepared.SessionID, OfferingID: string(prepared.OfferingID), OfferingRevision: prepared.OfferingRevision, PreparedInputID: string(prepared.ID), PreparedInputHash: prepared.InputHash, IdempotencyKey: key, OperationID: key})
	if err != nil {
		t.Fatal(err)
	}
	if grant.Status != executiongrant.Approved {
		if _, err := grants.Decide(ctx, principal, grant.RequestID, executiongrant.Approve); err != nil {
			t.Fatal(err)
		}
	}
	return s.module.SubmitPrepared(ctx, generation.SubmitPreparedCommand{OwnerID: "owner", SessionID: "local-session", PreparedInputID: prepared.ID, IdempotencyKey: key, OperationID: key, AuthorizationRef: grant.RequestID})
}

func (s importStack) settle(t *testing.T, id generation.TaskID) generation.Task {
	t.Helper()
	for round := 0; round < 6; round++ {
		task, err := s.module.Get(context.Background(), "owner", id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State.Terminal() {
			return task
		}
		if _, err := s.module.ReconcileOnce(context.Background(), generation.CoordinatorConfig{WorkerID: "import-integration", BatchSize: 1, LeaseFor: time.Minute}); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("import task did not settle")
	return generation.Task{}
}

// #949 on the default Schema, through the real kernel, SQLite and CAS: an
// uploaded GLB becomes a SUCCEEDED free Task whose stored result is the same
// bytes, the animated file is refused by its Task with a reason, and a Task
// output or a plain model upload never passes as an import source.
func TestImportThroughTheKernelProducesTheSameBytesAndRefusesTheRest(t *testing.T) {
	ctx := context.Background()
	stack := newImportStack(t)

	raw := modelinputtest.Triangle(modelinputtest.Options{Indexed: true, Textured: true})
	upload := stack.upload(t, "mine.glb", raw)
	if upload.AssetType != schema.ImportSourceAssetType {
		t.Fatalf("upload identity = %+v", upload)
	}
	accepted, err := stack.submit(t, upload.ID, "import-ok")
	if err != nil {
		t.Fatal(err)
	}
	task := stack.settle(t, accepted.TaskID)
	if task.State != generation.TaskSucceeded || len(task.Assets) != 1 {
		t.Fatalf("import task = %s assets=%d failure=%+v", task.State, len(task.Assets), task.Failure)
	}
	if task.Offering.Capability != generation.ModelImport {
		t.Fatalf("task is not a free model-import: %+v", task)
	}
	result := task.Assets[0]
	sum := sha256.Sum256(raw)
	if result.Role != "model" || result.MediaType != "model/gltf-binary" || result.SHA256 != hex.EncodeToString(sum[:]) || result.Size != int64(len(raw)) {
		t.Fatalf("result = %+v", result)
	}
	body, err := stack.blobs.Open(ctx, result)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := io.ReadAll(body)
	_ = body.Close()
	if !bytes.Equal(stored, raw) {
		t.Fatal("stored result differs from the uploaded bytes")
	}

	// An animated GLB uploads and imports as a static model; the Task says what was ignored.
	document, binary := modelinputtest.Document(modelinputtest.Options{Indexed: true})
	document["animations"] = []any{map[string]any{}}
	animated := stack.upload(t, "dance.glb", modelinputtest.GLB(document, binary))
	accepted, err = stack.submit(t, animated.ID, "import-animated")
	if err != nil {
		t.Fatal(err)
	}
	stripped := stack.settle(t, accepted.TaskID)
	if stripped.State != generation.TaskSucceeded || len(stripped.Assets) != 1 || len(stripped.Notices) != 1 || stripped.Notices[0].Code != "import_ignored_motion" {
		t.Fatalf("animated import = %s notices=%+v failure=%+v", stripped.State, stripped.Notices, stripped.Failure)
	}

	// A Draco model uploads (its Task gives the verdict) and the Task fails with the reason.
	document, binary = modelinputtest.Document(modelinputtest.Options{Indexed: true})
	document["extensionsUsed"] = []any{"KHR_draco_mesh_compression"}
	document["extensionsRequired"] = []any{"KHR_draco_mesh_compression"}
	draco := stack.upload(t, "squeezed.glb", modelinputtest.GLB(document, binary))
	accepted, err = stack.submit(t, draco.ID, "import-draco")
	if err != nil {
		t.Fatal(err)
	}
	failed := stack.settle(t, accepted.TaskID)
	if failed.State != generation.TaskFailed || failed.Failure == nil || failed.Failure.Reason != "failure.reason.import_draco" || failed.Failure.SafeDetail == "" || len(failed.Assets) != 0 {
		t.Fatalf("Draco import = %s %+v", failed.State, failed.Failure)
	}

	// The import Task's own output is not an import source.
	if _, err := stack.submit(t, result.ID, "import-from-task"); err == nil {
		t.Fatal("a Task output was accepted as an import source")
	}
	// Nor is an ordinary model upload.
	plain, err := stack.native.UploadAsset(ctx, "owner", generation.InputAssetUpload{Body: bytes.NewReader(raw), OriginalFilename: "plain.glb", AssetType: "model", MediaType: "model/gltf-binary", MaxBytes: 100 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stack.submit(t, plain.ID, "import-from-plain"); err == nil {
		t.Fatal("an ordinary model upload was accepted as an import source")
	}
}
