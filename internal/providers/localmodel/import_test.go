package localmodel_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/localmodel"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

const importOfferingID generation.OfferingID = "local/model/import"

func importOffering(t testing.TB) generation.Offering {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get(importOfferingID)
	if !ok || !offering.Enabled || offering.Capability != generation.ModelImport {
		t.Fatal("default Schema must enable the free model-import Offering")
	}
	return offering
}

func importUpload(raw []byte) generation.InputAsset {
	return generation.InputAsset{ID: "upload-1", OwnerID: "owner", StorageKey: "cas-upload", OriginalFilename: "my-model.glb", AssetType: schema.ImportSourceAssetType, MediaType: "model/gltf-binary", Size: int64(len(raw)), SHA256: digest(raw)}
}

func importRequest(offering generation.Offering, asset generation.InputAsset) generation.StartRequest {
	return generation.StartRequest{TaskID: "import-task", OwnerID: "owner", AttemptID: "import-attempt", SubmissionKey: "import-submission", Offering: offering,
		Input:       json.RawMessage(`{"import_source":"upload-1","format":"glb"}`),
		InputAssets: map[string][]generation.InputAsset{"import_source": {asset}}}
}

func TestImportGLBIsStoredByteIdenticalAsAStoredAssetNotInline(t *testing.T) {
	offering := importOffering(t)
	raw := modelinputtest.Triangle(modelinputtest.Options{Indexed: true, Interleaved: true, Textured: true, MultiplePrimitives: true})
	input, store := &inputMemory{body: bytes.Clone(raw)}, &capturingStore{}
	port, err := localmodel.New(localmodel.Config{Inputs: input, Assets: store})
	if err != nil {
		t.Fatal(err)
	}
	request := importRequest(offering, importUpload(raw))
	observation, err := port.Start(generation.WithDeniedDispatchCheckpointer(context.Background()), request)
	if err != nil {
		t.Fatal(err)
	}
	if observation.Phase != generation.UpstreamCompleted || observation.Job != nil || observation.Dispatch != nil || len(observation.Artifacts) != 1 || len(observation.Notices) != 0 {
		t.Fatalf("not a synchronous local output: %#v", observation)
	}
	claim := observation.Artifacts[0]
	if claim.StoredAsset == nil || len(claim.Inline) != 0 || claim.Locator != "" || claim.Role != "model" || claim.Variant != "glb" || claim.MediaType != "model/gltf-binary" {
		t.Fatalf("an import must claim a stored asset, never inline bytes: %#v", claim)
	}
	if len(store.writes) != 1 || !bytes.Equal(store.bodies[0], raw) || claim.StoredAsset.SHA256 != digest(raw) || observation.DedupeKey != digest(raw) {
		t.Fatal("imported model is not the uploaded bytes (same SHA-256)")
	}
	write := store.writes[0]
	if write.OwnerID != "owner" || write.TaskID != request.TaskID || write.AttemptID != request.AttemptID || write.MaxBytes != offering.Outputs[0].MaxBytes || write.Role != "model" || write.Variant != "glb" {
		t.Fatalf("write identity = %#v", write)
	}
	if input.opens != 1 || store.opens != 0 || !bytes.Equal(input.body, raw) {
		t.Fatal("import read more than its one source or changed it")
	}
	if _, _, err := port.OpenAsset(context.Background(), generation.OpenAssetRequest{Offering: offering, Claim: claim}); err == nil {
		t.Fatal("a stored import must not be reopened through the Provider")
	}
}

// Only the owner's own import-source upload is a source. Every other asset the
// resolver could project (a Task output, an upload made for another purpose,
// someone else's file, another format) is refused before a byte is read.
func TestImportRefusesEverySourceThatIsNotTheOwnersImportUpload(t *testing.T) {
	offering := importOffering(t)
	raw := modelinputtest.Triangle(modelinputtest.Options{Indexed: true})
	for name, mutate := range map[string]func(*generation.InputAsset){
		"plain model upload": func(a *generation.InputAsset) { a.AssetType = "model" },
		"image upload":       func(a *generation.InputAsset) { a.AssetType = "image" },
		"untyped asset":      func(a *generation.InputAsset) { a.AssetType = "" },
		"task model output":  func(a *generation.InputAsset) { a.AssetType, a.Role, a.TaskID = "", "model", "task-1" },
		"task output typed":  func(a *generation.InputAsset) { a.TaskID = "task-1" },
		"variant":            func(a *generation.InputAsset) { a.Variant = "glb" },
		"foreign owner":      func(a *generation.InputAsset) { a.OwnerID = "foreign" },
		"obj file":           func(a *generation.InputAsset) { a.OriginalFilename = "model.obj" },
		"no extension":       func(a *generation.InputAsset) { a.OriginalFilename = "model" },
		"png media type":     func(a *generation.InputAsset) { a.MediaType = "image/png" },
		"octet-stream":       func(a *generation.InputAsset) { a.MediaType = "application/octet-stream" },
		"no storage":         func(a *generation.InputAsset) { a.StorageKey = "" },
		"bad digest":         func(a *generation.InputAsset) { a.SHA256 = "abc" },
		"empty":              func(a *generation.InputAsset) { a.Size = 0 },
		"other id":           func(a *generation.InputAsset) { a.ID = "upload-2" },
	} {
		asset := importUpload(raw)
		mutate(&asset)
		input, store := &inputMemory{body: bytes.Clone(raw)}, &capturingStore{}
		port, _ := localmodel.New(localmodel.Config{Inputs: input, Assets: store})
		request := importRequest(offering, asset)
		validation := generation.InputValidationRequest{OwnerID: request.OwnerID, Offering: offering, Input: request.Input, InputAssets: request.InputAssets}
		if err := port.ValidateInput(context.Background(), validation); err == nil {
			t.Errorf("%s: passed validation", name)
		}
		if _, err := port.Start(context.Background(), request); err == nil {
			t.Errorf("%s: started", name)
		}
		if input.opens != 0 || len(store.writes) != 0 {
			t.Errorf("%s: read or stored bytes", name)
		}
	}
	// A task dependency is not an import source either.
	request := importRequest(offering, importUpload(raw))
	validation := generation.InputValidationRequest{OwnerID: "owner", Offering: offering, Input: request.Input, InputAssets: request.InputAssets,
		TaskDependencies: map[string]generation.TaskDependency{"import_source": {TaskID: "t"}}}
	port, _ := localmodel.New(localmodel.Config{Inputs: &inputMemory{body: raw}, Assets: &capturingStore{}})
	if err := port.ValidateInput(context.Background(), validation); err == nil {
		t.Fatal("task dependency accepted as import source")
	}
}

// ValidateInput is a cheap identity check: it never reads the file, so a
// prepare or submit does not cost a large source. The content is judged once,
// in Start, where a refusal becomes a failed Task with the concrete reason.
func TestImportContentIsJudgedOnlyInStartWithAConcreteReason(t *testing.T) {
	offering := importOffering(t)
	cases := map[string]struct {
		mutate func(map[string]any)
		reason string
		arg    string
	}{
		"required draco": {func(d map[string]any) {
			d["extensionsUsed"] = []any{"KHR_draco_mesh_compression"}
			d["extensionsRequired"] = []any{"KHR_draco_mesh_compression"}
		}, "failure.reason.import_draco", ""},
		"required unknown extension": {func(d map[string]any) {
			d["extensionsUsed"] = []any{"VENDOR_effect"}
			d["extensionsRequired"] = []any{"VENDOR_effect"}
		}, "failure.reason.import_required_extension", "VENDOR_effect"},
		"external buffer": {func(d map[string]any) {
			d["buffers"].([]any)[0].(map[string]any)["uri"] = "http://example.com/x.bin"
		}, "failure.reason.import_external_buffer", ""},
	}
	for name, test := range cases {
		document, binary := modelinputtest.Document(modelinputtest.Options{Indexed: true})
		test.mutate(document)
		raw := modelinputtest.GLB(document, binary)
		input, store := &inputMemory{body: bytes.Clone(raw)}, &capturingStore{}
		port, _ := localmodel.New(localmodel.Config{Inputs: input, Assets: store})
		request := importRequest(offering, importUpload(raw))
		validation := generation.InputValidationRequest{OwnerID: "owner", Offering: offering, Input: request.Input, InputAssets: request.InputAssets}
		if err := port.ValidateInput(context.Background(), validation); err != nil || input.opens != 0 {
			t.Fatalf("%s: validation must pass without reading: %v opens=%d", name, err, input.opens)
		}
		_, err := port.Start(context.Background(), request)
		var provider *generation.ProviderError
		if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.Retryable || provider.Failure.Class != generation.FailureInvalidInput {
			t.Fatalf("%s: want a terminal invalid-input failure, got %v", name, err)
		}
		// The failure names the Schema message and its argument; Go words nothing (#1029).
		if provider.Failure.Reason != test.reason || provider.Failure.ReasonArg != test.arg ||
			provider.Failure.SafeDetail != "model_import."+strings.TrimPrefix(test.reason, "failure.reason.import_") {
			t.Errorf("%s: reason %q arg %q detail %q", name, provider.Failure.Reason, provider.Failure.ReasonArg, provider.Failure.SafeDetail)
		}
		if len(store.writes) != 0 {
			t.Errorf("%s: a refused import stored bytes", name)
		}
	}
}

// A skeleton and an animation do not refuse the file: they are stripped, the
// model is stored, and the Task says what was ignored.
func TestImportStripsMotionAndSaysSo(t *testing.T) {
	offering := importOffering(t)
	document, binary := modelinputtest.Document(modelinputtest.Options{Indexed: true})
	document["animations"] = []any{map[string]any{}}
	document["skins"] = []any{map[string]any{"joints": []any{0}}}
	raw := modelinputtest.GLB(document, binary)
	store := &capturingStore{}
	port, _ := localmodel.New(localmodel.Config{Inputs: &inputMemory{body: bytes.Clone(raw)}, Assets: store})
	observation, err := port.Start(context.Background(), importRequest(offering, importUpload(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if len(store.writes) != 1 || bytes.Equal(store.bodies[0], raw) {
		t.Fatal("the stripped model must be stored, and it is not the uploaded bytes")
	}
	if len(observation.Notices) != 1 || observation.Notices[0].Code != "import_ignored_motion" {
		t.Fatalf("notices = %+v", observation.Notices)
	}
}

// Conversion of a source holds it in memory, so Start takes one of the
// Offering's declared slots: a third concurrent import waits for one of two.
func TestImportConversionsAreBoundedByTheDeclaredSlots(t *testing.T) {
	offering := importOffering(t)
	var options schema.ModelConversionOptions
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil || options.MaxConcurrent != 2 {
		t.Fatalf("the default Schema must declare two import slots: %v %d", err, options.MaxConcurrent)
	}
	raw := modelinputtest.Triangle(modelinputtest.Options{Indexed: true})
	gate := &gatedInputs{release: make(chan struct{}), body: raw}
	port, _ := localmodel.New(localmodel.Config{Inputs: gate, Assets: &capturingStore{}})
	done := make(chan error, 3)
	for i := 0; i < 3; i++ {
		go func() {
			_, err := port.Start(context.Background(), importRequest(offering, importUpload(raw)))
			done <- err
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for gate.opened() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if got := gate.opened(); got != 2 {
		t.Fatalf("%d imports read their source at once, want exactly the 2 declared slots", got)
	}
	close(gate.release)
	for i := 0; i < 3; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if gate.opened() != 3 {
		t.Fatalf("the waiting import never ran: %d", gate.opened())
	}
}

type gatedInputs struct {
	mu      sync.Mutex
	opens   int
	release chan struct{}
	body    []byte
}

func (*gatedInputs) Resolve(context.Context, generation.OwnerID, generation.Offering, json.RawMessage) (map[string][]generation.InputAsset, error) {
	return nil, nil
}

func (g *gatedInputs) opened() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.opens
}

func (g *gatedInputs) Open(ctx context.Context, _ generation.InputAsset) (io.ReadCloser, error) {
	g.mu.Lock()
	g.opens++
	g.mu.Unlock()
	select {
	case <-g.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return io.NopCloser(bytes.NewReader(g.body)), nil
}

func TestImportRechecksTheSignatureAndTheFrozenDigestInStart(t *testing.T) {
	offering := importOffering(t)
	raw := modelinputtest.Triangle(modelinputtest.Options{Indexed: true})
	// A file whose bytes are not a GLB, whatever its name says.
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)
	port, _ := localmodel.New(localmodel.Config{Inputs: &inputMemory{body: png}, Assets: &capturingStore{}})
	_, err := port.Start(context.Background(), importRequest(offering, importUpload(png)))
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.Reason != "failure.reason.import_format_mismatch" || provider.Failure.ReasonArg != "GLB" {
		t.Fatalf("PNG renamed .glb: %v", err)
	}
	// Bytes that changed after the digest was frozen are never imported.
	tampered := bytes.Clone(raw)
	tampered[len(tampered)-1] ^= 0xff
	store := &capturingStore{}
	port, _ = localmodel.New(localmodel.Config{Inputs: &inputMemory{body: tampered}, Assets: store})
	if _, err := port.Start(context.Background(), importRequest(offering, importUpload(raw))); err == nil || len(store.writes) != 0 {
		t.Fatal("changed source bytes were imported")
	}
}

// #952: the import output and the validating profile both take a model of the
// size a person drops from a local tool. This one is well over the 10 MiB the
// profile had in #949 and just under the 100 MiB it has now.
func TestHundredMiBImportAcceptsAStaticModel(t *testing.T) {
	offering := importOffering(t)
	var options schema.ModelConversionOptions
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	if options.ProfileLimits.MaxBytes != 100<<20 || offering.Outputs[0].MaxBytes < options.ProfileLimits.MaxBytes {
		t.Fatalf("profile %d, output slot %d: both must hold 100 MiB", options.ProfileLimits.MaxBytes, offering.Outputs[0].MaxBytes)
	}
	for name, grid := range map[string]int{"over the old 10 MiB limit": 500, "near the profile limit": 1360} {
		raw := modelinputtest.Large(modelinputtest.LargeOptions{Grid: grid})
		if name == "over the old 10 MiB limit" && int64(len(raw)) <= 10<<20 || int64(len(raw)) > options.ProfileLimits.MaxBytes {
			t.Fatalf("%s: fixture is %d bytes", name, len(raw))
		}
		store := &capturingStore{}
		port, err := localmodel.New(localmodel.Config{Inputs: &inputMemory{body: raw}, Assets: store})
		if err != nil {
			t.Fatal(err)
		}
		observation, err := port.Start(generation.WithDeniedDispatchCheckpointer(context.Background()), importRequest(offering, importUpload(raw)))
		if err != nil || len(observation.Artifacts) != 1 || len(store.writes) != 1 || !bytes.Equal(store.bodies[0], raw) {
			t.Fatalf("%s: import of %d bytes = %v", name, len(raw), err)
		}
	}
}

func TestImportOversizedUploadIsRefusedBeforeReading(t *testing.T) {
	offering := importOffering(t)
	var options schema.ModelConversionOptions
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	asset := importUpload([]byte("x"))
	asset.Size = options.ProfileLimits.MaxBytes + 1
	input := &inputMemory{}
	port, _ := localmodel.New(localmodel.Config{Inputs: input, Assets: &capturingStore{}})
	request := importRequest(offering, asset)
	validation := generation.InputValidationRequest{OwnerID: "owner", Offering: offering, Input: request.Input, InputAssets: request.InputAssets}
	if err := port.ValidateInput(context.Background(), validation); !schema.IsCode(err, generation.ErrModelInputLimit) {
		t.Fatalf("oversize: %v", err)
	}
	_, err := port.Start(context.Background(), request)
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.Reason != "failure.reason.import_limit_size" || input.opens != 0 {
		t.Fatalf("oversize start: %v opens=%d", err, input.opens)
	}
}

func TestImportContractIsClosed(t *testing.T) {
	base := importOffering(t)
	if err := localmodel.ValidateOffering(base); err != nil {
		t.Fatal(err)
	}
	clone := func() generation.Offering {
		raw, _ := json.Marshal(base)
		var copy generation.Offering
		if err := json.Unmarshal(raw, &copy); err != nil {
			t.Fatal(err)
		}
		return copy
	}
	for name, mutate := range map[string]func(*generation.Offering){
		"format_conversion_capability": func(o *generation.Offering) { o.Capability = generation.FormatConversion },
		"paid":                         func(o *generation.Offering) { o.EstimatedCredits = 1 },
		"source_role":                  func(o *generation.Offering) { o.Parameters[0].Semantic = generation.SemanticSourceAsset },
		"uploaded_model_route": func(o *generation.Offering) {
			o.Parameters[0].UploadedModel = &schema.UploadedModel{ProfileID: "static-glb-v1"}
		},
		"no_declaration":          func(o *generation.Offering) { o.Parameters[0].ImportSource = nil },
		"wrong_type":              func(o *generation.Offering) { o.Parameters[0].ImportSource.AssetType = "model" },
		"task_parameter":          func(o *generation.Offering) { o.Parameters[0].Type = "task" },
		"optional":                func(o *generation.Offering) { o.Parameters[0].Required = false },
		"fbx_extension":           func(o *generation.Offering) { o.Parameters[0].Extensions = []string{".fbx"} },
		"obj_only_with_glb_media": func(o *generation.Offering) { o.Parameters[0].Extensions = []string{".obj"} },
		"png_media":               func(o *generation.Offering) { o.Parameters[0].MediaTypes = []string{"image/png"} },
		"extra_media": func(o *generation.Offering) {
			o.Parameters[0].MediaTypes = []string{"model/gltf-binary", "application/octet-stream"}
		},
		"gltf_target":      func(o *generation.Offering) { o.Outputs[0].MediaTypes = []string{"model/gltf+json"} },
		"output_too_small": func(o *generation.Offering) { o.Outputs[0].MaxBytes = 1 << 20 },
		"no_concurrency_bound": func(o *generation.Offering) {
			var options schema.ModelConversionOptions
			_ = json.Unmarshal(o.ProviderOptions, &options)
			options.MaxConcurrent = 0
			o.ProviderOptions, _ = json.Marshal(options)
		},
		"unbounded_concurrency": func(o *generation.Offering) {
			var options schema.ModelConversionOptions
			_ = json.Unmarshal(o.ProviderOptions, &options)
			options.MaxConcurrent = 99
			o.ProviderOptions, _ = json.Marshal(options)
		},
		"unknown_direction": func(o *generation.Offering) {
			var options schema.ModelConversionOptions
			_ = json.Unmarshal(o.ProviderOptions, &options)
			options.Direction = "fbx-to-glb"
			o.ProviderOptions, _ = json.Marshal(options)
		},
		"conversion_direction_on_import_capability": func(o *generation.Offering) {
			var options schema.ModelConversionOptions
			_ = json.Unmarshal(o.ProviderOptions, &options)
			options.Direction = schema.ModelConversionGLBToGLTF
			o.ProviderOptions, _ = json.Marshal(options)
		},
		"no_text_line_limit": func(o *generation.Offering) {
			setImportLimit(o, func(x *schema.ModelConversionOptions) { x.MaxTextLineBytes = 0 })
		},
		"polygon_limit_low": func(o *generation.Offering) {
			setImportLimit(o, func(x *schema.ModelConversionOptions) { x.MaxFaceVertices = 2 })
		},
		"header_limit_huge": func(o *generation.Offering) {
			setImportLimit(o, func(x *schema.ModelConversionOptions) { x.MaxPLYHeaderItems = 1 << 20 })
		},
		"skin_sets_undeclared": func(o *generation.Offering) {
			setImportLimit(o, func(x *schema.ModelConversionOptions) { x.MaxSkinSets = 0 })
		},
		"generated_profile": func(o *generation.Offering) {
			var options schema.ModelConversionOptions
			_ = json.Unmarshal(o.ProviderOptions, &options)
			options.ProfileID = "generated-glb-v1"
			o.ProviderOptions, _ = json.Marshal(options)
		},
	} {
		offering := clone()
		mutate(&offering)
		if err := localmodel.ValidateOffering(offering); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func setImportLimit(offering *generation.Offering, change func(*schema.ModelConversionOptions)) {
	var options schema.ModelConversionOptions
	_ = json.Unmarshal(offering.ProviderOptions, &options)
	change(&options)
	offering.ProviderOptions, _ = json.Marshal(options)
}

// #1029: the shape limits are the Offering's frozen Schema values. The same
// OBJ is imported under the default limit and refused once the Offering
// declares a smaller one, with the stable reason the Schema words.
func TestImportShapeLimitComesFromTheFrozenOffering(t *testing.T) {
	obj := []byte("v 0 0 0\nv 1 0 0\nv 0 1 0 " + strings.Repeat("1", 3000) + "\nf 1 2 3\n")
	upload := func(offering generation.Offering) (generation.Observation, error) {
		asset := importUpload(obj)
		asset.OriginalFilename, asset.MediaType = "model.obj", "model/obj"
		input := &inputMemory{body: bytes.Clone(obj)}
		port, _ := localmodel.New(localmodel.Config{Inputs: input, Assets: &capturingStore{}})
		request := importRequest(offering, asset)
		return port.Start(context.Background(), request)
	}
	offering := importOffering(t)
	if _, err := upload(offering); err != nil {
		t.Fatalf("under the default limit: %v", err)
	}
	narrow := importOffering(t)
	setImportLimit(&narrow, func(x *schema.ModelConversionOptions) { x.MaxTextLineBytes = 1 << 10 })
	if err := localmodel.ValidateOffering(narrow); err != nil {
		t.Fatal(err)
	}
	_, err := upload(narrow)
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.Reason != "failure.reason.import_limit_text" {
		t.Fatalf("under a declared 1 KiB line limit: %v", err)
	}
}
