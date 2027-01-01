package generation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1017: the Meshy Remesh step refuses "a Retexture task that kept its quads"
// (OpenAPI v2 RemeshRequest.input_task_id, read 2026-12-09). Whether a Retexture
// kept its quads is a fact of the lineage, not of the Retexture's own input, so
// the Schema's source_input_rules of meshy/processing/remesh declare `through`:
// the rule applies to a source made by the Retexture step and judges the Tasks
// it was made from. The kernel applies it where it resolves the dependency, so
// the refusal comes before anything is submitted or paid, and a lineage it
// cannot read is refused too (the conservative side, said in the message).

const meshyRemeshID = "meshy/processing/remesh"

// lineageRepository holds the Tasks of a lineage by ID.
type lineageRepository struct {
	Repository
	tasks map[TaskID]Aggregate
	err   error
}

func (r lineageRepository) Load(_ context.Context, id TaskID) (Aggregate, error) {
	if r.err != nil {
		return Aggregate{}, r.err
	}
	aggregate, ok := r.tasks[id]
	if !ok {
		return Aggregate{}, fmt.Errorf("task %s: %w", id, RepositoryNotFound)
	}
	return aggregate, nil
}

// lineageTask is a succeeded Meshy Task with the frozen input given.
func lineageTask(id string, offeringID OfferingID, capability Capability, input string) Aggregate {
	job := UpstreamJob{ProviderID: "meshy", RemoteID: "private-" + id}
	return Aggregate{
		Task: Task{ID: TaskID(id), OwnerID: "owner", State: TaskSucceeded, Capability: capability, Input: json.RawMessage(input),
			Offering: Offering{ID: offeringID, ProviderID: "meshy", AdapterKey: "meshy.v2"}},
		CurrentAttempt: &Attempt{State: AttemptUpstreamSucceeded, UpstreamJob: &job},
	}
}

type lineageStep struct {
	id       string
	offering OfferingID
	input    string
}

func (s lineageStep) capability() Capability {
	switch {
	case strings.HasSuffix(string(s.offering), "/retexture"):
		return Retexture
	case strings.HasSuffix(string(s.offering), "/remesh"):
		return Remesh
	case strings.HasSuffix(string(s.offering), "/image-to-3d"):
		return ImageTo3D
	}
	return TextTo3D
}

const (
	generation71 OfferingID = "meshy/meshy-7.5/image-to-3d"
	retexture    OfferingID = "meshy/processing/retexture"
	remesh       OfferingID = "meshy/processing/remesh"
)

func remeshOf(t *testing.T, steps []lineageStep, sourceID string) (*catalog.Catalog, Offering, *Module, *dependencyProjection) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, found := product.Get(meshyRemeshID)
	if !found {
		t.Fatalf("%s is not in the Catalog", meshyRemeshID)
	}
	tasks := map[TaskID]Aggregate{}
	for _, step := range steps {
		tasks[TaskID(step.id)] = lineageTask(step.id, step.offering, step.capability(), step.input)
	}
	projection := &dependencyProjection{job: UpstreamJob{ProviderID: "meshy", RemoteID: "private-" + sourceID}}
	module := &Module{repository: lineageRepository{tasks: tasks}, providers: &dependencySourceRegistry{port: projection}}
	return product, offering, module, projection
}

func TestMeshyRemeshRefusesARetextureThatKeptItsQuadsBeforeAnythingIsSent(t *testing.T) {
	t.Parallel()
	const (
		quadRemesh      = `{"topology":"quad","target_polycount":10000}`
		triangleRemesh  = `{"topology":"triangle","target_polycount":10000}`
		remeshedQuad    = `{"topology":"quad","should_remesh":true,"target_polycount":20000}`
		unremeshedQuad  = `{"topology":"quad","should_remesh":false}`
		retextureOf     = `{"source_task":"%s","prompt":"rust"}`
		retextureAsset  = `{"source_asset":"asset-1","prompt":"rust"}`
		retextureURL    = `{"source_url":"https://example.test/a.obj","prompt":"rust"}`
		remeshRequest   = `{"source_task":"source"}`
		unreadableInput = `not json`
	)
	chain := func(base string, baseOffering OfferingID, hops int) []lineageStep {
		steps := []lineageStep{{"base", baseOffering, base}}
		previous := "base"
		for hop := 0; hop < hops; hop++ {
			id := fmt.Sprintf("retexture-%d", hop)
			steps = append(steps, lineageStep{id, retexture, fmt.Sprintf(retextureOf, previous)})
			previous = id
		}
		return steps
	}
	// last renames the final step of a chain "source", the Task the remesh names.
	last := func(steps []lineageStep) []lineageStep {
		steps[len(steps)-1].id = "source"
		return steps
	}
	for _, tc := range []struct {
		name    string
		steps   []lineageStep
		refused bool
		reason  string
	}{
		{"a retexture of a quad remesh", last(chain(quadRemesh, remesh, 1)), true, "四边面"},
		{"a retexture of a retexture of a quad remesh", last(chain(quadRemesh, remesh, 2)), true, "四边面"},
		{"a retexture of a remeshed quad generation", last(chain(remeshedQuad, generation71, 1)), true, "四边面"},
		{"a quad remesh itself", []lineageStep{{"source", remesh, quadRemesh}}, false, ""},
		{"a remeshed quad generation itself", []lineageStep{{"source", generation71, remeshedQuad}}, false, ""},
		{"a retexture of a triangle remesh", last(chain(triangleRemesh, remesh, 1)), false, ""},
		// "A standard model ignores topology without a remesh": no quads to keep.
		{"a retexture of an unremeshed quad request", last(chain(unremeshedQuad, generation71, 1)), false, ""},
		{"a retexture of a Smart Topology model", last(chain(`{"target_polycount":20000}`, "meshy/meshy-t2.5/image-to-3d", 1)), false, ""},
		// A GLB stores triangles only: a retexture of an uploaded GLB has no quads.
		{"a retexture of an uploaded GLB", []lineageStep{{"source", retexture, retextureAsset}}, false, ""},
		// A public URL may be an OBJ or FBX with quads: not confirmable.
		{"a retexture of a model at a URL", []lineageStep{{"source", retexture, retextureURL}}, true, "链接"},
		{"a retexture of a retexture of a model at a URL", last(append([]lineageStep{{"base", retexture, retextureURL}}, lineageStep{"source", retexture, fmt.Sprintf(retextureOf, "base")})), true, "链接"},
		// A Remesh made from a link decides the mesh by its own topology: the link
		// rule is about a Retexture made from a link, not a Remesh.
		{"a retexture of a triangle remesh of a model at a URL", last(chain(`{"source_url":"https://example.test/a.obj","topology":"triangle","target_polycount":10000}`, remesh, 1)), false, ""},
		{"a retexture of a quad remesh of a model at a URL", last(chain(`{"source_url":"https://example.test/a.obj","topology":"quad","target_polycount":10000}`, remesh, 1)), true, "四边面"},
		// A lineage that cannot be read is refused on the conservative side.
		{"a retexture whose source Task is gone", []lineageStep{{"source", retexture, fmt.Sprintf(retextureOf, "vanished")}}, true, "无法确认"},
		{"a retexture whose own input cannot be read", []lineageStep{{"source", retexture, unreadableInput}}, true, "无法确认"},
		{"a lineage longer than the kernel follows", last(chain(triangleRemesh, remesh, 40)), true, "无法确认"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			product, offering, module, projection := remeshOf(t, tc.steps, "source")
			dependencies, err := module.resolveTaskDependencies(context.Background(), "owner", offering, json.RawMessage(remeshRequest), "")
			if !tc.refused {
				if err != nil || dependencies["source_task"].TaskID != "source" {
					t.Fatalf("the source was refused: %v (%+v)", err, dependencies)
				}
				return
			}
			refusal := UserFacingError(err)
			if refusal == nil || refusal.Code != ErrInvalidInput {
				t.Fatalf("the source was not refused as invalid input: %v", err)
			}
			for _, want := range []string{tc.reason, "这一步没有提交，也没有扣积分"} {
				if !strings.Contains(refusal.Detail, want) {
					t.Errorf("the refusal %q does not say %q", refusal.Detail, want)
				}
			}
			// The person reads labels, not parameter names; the way on is said.
			for _, internal := range []string{"source_task", "source_url", "should_remesh", "topology", "input_task_unsupported"} {
				if strings.Contains(refusal.Detail, internal) {
					t.Errorf("the refusal names %q: %q", internal, refusal.Detail)
				}
			}
			texts, err := catalog.NewTextLocalizer(product.Application())
			if err != nil {
				t.Fatal(err)
			}
			english := refusal.LocalizedDetail(func(text string) string { return texts.Text("en", text) })
			if english == refusal.Detail || strings.ContainsAny(english, "{}") || strings.Contains(english, "，") {
				t.Errorf("the English refusal is not English text: %q", english)
			}
			if projection.calls != 0 || len(dependencies) != 0 {
				t.Errorf("the provider was asked (%d calls) before the refusal; dependencies %+v", projection.calls, dependencies)
			}
		})
	}
}

// A Repository failure other than "not found" is not a verdict on the lineage:
// it surfaces as the failure it is, so a retry can succeed.
func TestMeshyRemeshLineageReadFailureIsNotARefusal(t *testing.T) {
	t.Parallel()
	_, offering, module, _ := remeshOf(t, []lineageStep{
		{"base", remesh, `{"topology":"quad"}`},
		{"source", retexture, `{"source_task":"base"}`},
	}, "source")
	repository := module.repository.(lineageRepository)
	failure := errors.New("database is locked")
	module.repository = failingBelowSource{lineageRepository: repository, failure: failure}
	_, err := module.resolveTaskDependencies(context.Background(), "owner", offering, json.RawMessage(`{"source_task":"source"}`), "")
	if err == nil || UserFacingError(err) != nil {
		t.Fatalf("a read failure was turned into a refusal: %v", err)
	}
	if !errors.Is(err, failure) {
		t.Fatalf("the read failure was lost: %v", err)
	}
}

type failingBelowSource struct {
	lineageRepository
	failure error
}

func (r failingBelowSource) Load(ctx context.Context, id TaskID) (Aggregate, error) {
	if id != "source" {
		return Aggregate{}, r.failure
	}
	return r.lineageRepository.Load(ctx, id)
}

// #1017: the saved model another Provider made is inlined as a data URI, which
// the official v2 pages say holds a GLB or glTF file. The Schema narrows the
// source_asset of Remesh, Convert and Retexture to those types, so the panel and
// the Agent bind only a GLB and a chosen FBX, OBJ or STL is refused before
// anything is frozen.
func TestMeshyInlineProcessingBindsOnlyGLBOrGLTFSavedModels(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	file := func(id, variant, mediaType string) Asset {
		return Asset{ID: AssetID(id), Role: "model", Variant: variant, StorageKey: "key/" + id, MediaType: mediaType, Size: 100}
	}
	foreign := func(assets ...Asset) Task {
		return Task{ID: "other", State: TaskSucceeded, Capability: ImageTo3D, Offering: Offering{ID: "tripo/tripo-v3.1/image-to-3d", ProviderID: "tripo"}, Assets: assets}
	}
	for _, id := range []OfferingID{"meshy/processing/remesh", "meshy/processing/convert", "meshy/processing/retexture"} {
		offering, found := product.Get(id)
		if !found {
			t.Fatalf("%s is not in the Catalog", id)
		}
		t.Run(string(id), func(t *testing.T) {
			glb, gltf := file("glb", "glb", "model/gltf-binary"), file("gltf", "gltf", "model/gltf+json")
			fbx, obj, stl := file("fbx", "fbx", "model/fbx"), file("obj", "obj", "model/obj"), file("stl", "stl", "model/stl")
			for _, accepted := range []Asset{glb, gltf} {
				binding, err := BindModelSource(offering, foreign(accepted), "", nil)
				if err != nil || binding.Parameter != "source_asset" || binding.AssetID != accepted.ID {
					t.Fatalf("%s: binding = %+v, %v", accepted.ID, binding, err)
				}
			}
			for _, refused := range []Asset{fbx, obj, stl} {
				if binding, err := BindModelSource(offering, foreign(refused), "", nil); err == nil {
					t.Fatalf("%s was bound: %+v", refused.ID, binding)
				}
				if binding, err := BindModelSource(offering, foreign(glb, refused), refused.ID, nil); err == nil {
					t.Fatalf("the chosen %s was bound next to a GLB: %+v", refused.ID, binding)
				}
			}
			// With no choice made the GLB beside them is the one bound.
			if binding, err := BindModelSource(offering, foreign(fbx, glb, obj), "", nil); err != nil || binding.AssetID != "glb" {
				t.Fatalf("binding = %+v, %v", binding, err)
			}
		})
	}
}

// A processing plan predicts a step from the source Offering's declared outputs.
// Narrowing the Meshy steps to GLB and glTF must not turn away a source whose
// model output declares no media types (Tripo v3.1 and P2): its saved file is
// checked by BindModelSourceAt when the step binds it, not by the prediction.
func TestMeshyInlineProcessingStillProjectsFromUndeclaredModelOutputs(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, sourceID := range []OfferingID{"tripo/tripo-v3.1-full/text-to-3d", "tripo/tripo-p2/image-to-3d"} {
		source, found := product.Get(sourceID)
		if !found {
			t.Fatalf("%s is not in the Catalog", sourceID)
		}
		for _, id := range []OfferingID{"meshy/processing/remesh", "meshy/processing/convert", "meshy/processing/retexture"} {
			target, _ := product.Get(id)
			contract, err := BindProjectedModelSource(target, source)
			if err != nil || contract.Parameter != "source_asset" {
				t.Errorf("%s -> %s: contract %+v, %v", sourceID, id, contract, err)
			}
		}
	}
}
