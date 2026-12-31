package tripo

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1467: the paid result of a processing step may be larger than the file
// models/convert accepts. It is delivered without the exports. The tests lower
// the declared limits instead of writing files of 150 MB.

// limitExports lowers max_source_bytes and, when slot is positive, the limit of
// the slot the processed GLB is delivered in.
func limitExports(t *testing.T, o generation.Offering, exports, slot int64) generation.Offering {
	t.Helper()
	var options map[string]any
	if err := json.Unmarshal(o.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	options["native_conversion"].(map[string]any)["max_source_bytes"] = exports
	o.ProviderOptions, _ = json.Marshal(options)
	if slot > 0 {
		role := "model"
		if slices.ContainsFunc(o.Outputs, func(out generation.AssetRequirement) bool { return out.Role == "original_model" }) {
			role = "original_model"
		}
		o.Outputs = slices.Clone(o.Outputs)
		for i := range o.Outputs {
			if o.Outputs[i].Role == role && o.Outputs[i].Variant == "glb" {
				o.Outputs[i].MaxBytes = slot
			}
		}
	}
	return o
}

type oversizeRun struct {
	t     *testing.T
	stack exportStack
	r     generation.StartRequest
	q     generation.ObserveRequest
	// body is the processed GLB the CDN serves.
	body []byte
}

func startOversize(t *testing.T, r generation.StartRequest) *oversizeRun {
	t.Helper()
	r.Offering.AssetHosts = []string{exportAssetHost}
	run := &oversizeRun{t: t, stack: newExportStack(t, nil), r: r, body: nativeBoundGLB("A")}
	source := fakeTask(t, run.stack.fixture, "generation/text-to-model", map[string]any{"model": "v3.1-20260211", "prompt": "a robot"})
	dependency := r.TaskDependencies["source_task"]
	if dependency.Capability == generation.Capability("mesh-segmentation") {
		source = fakeTask(t, run.stack.fixture, "mesh/segment", map[string]any{"input": source, "model": "v2.0-20260430"})
	}
	dependency.UpstreamJob.RemoteID = source
	r.TaskDependencies = map[string]generation.TaskDependency{"source_task": dependency}
	accepted, err := run.adapter().Start(generation.WithDispatchCheckpointer(t.Context(), &nativeDeliveryPermit{}), r)
	if err != nil {
		t.Fatal(err)
	}
	run.q = rigObserve(r, accepted)
	return run
}

// adapter is a new one each time, as after a restart.
func (run *oversizeRun) adapter() *Adapter {
	a := run.stack.adapter()
	a.nativeSourceClient = nativeDeliveryTestSourceClient(func() []byte { return run.body }, nil)
	return a
}

func (run *oversizeRun) finish(ctx context.Context) (generation.Observation, error) {
	run.t.Helper()
	for range 60 {
		observed, err := run.adapter().Observe(ctx, run.q)
		if err != nil || observed.Phase == generation.UpstreamCompleted || observed.Phase == generation.UpstreamFailed {
			return observed, err
		}
		run.q.Opaque = observed.Opaque
	}
	run.t.Fatal("the step did not finish")
	return generation.Observation{}, nil
}

func (run *oversizeRun) converts() int { return len(run.stack.recorder.posts("models/convert")) }

func oversizeRequests(t *testing.T) map[string]generation.StartRequest {
	texture := nativeProcessingFixture(generation.Retexture)
	texture.Offering = shippedOffering(t, "tripo/processing/texture")
	values := map[string]json.RawMessage{"source_task": json.RawMessage(`"source"`), "authorize_extra_credits": json.RawMessage(`true`)}
	for _, p := range texture.Offering.Parameters {
		if len(p.Default) > 0 {
			values[p.Name] = p.Default
		}
		if p.WireName == "texture_prompt.text" {
			values[p.Name] = json.RawMessage(`"brass"`)
		}
	}
	texture.Input, _ = json.Marshal(values)
	return map[string]generation.StartRequest{
		"texture": texture, "rigging-v3": shippedRigging(t, "tripo/processing/rigging-v3", nil),
		"segment": geometryCatalogFixture(t, "segment"), "decimate-triangle": geometryCatalogFixture(t, "decimate-triangle"),
	}
}

func TestResultOverTheExportLimitIsDeliveredWithoutExports1467(t *testing.T) {
	for name, r := range oversizeRequests(t) {
		t.Run(name, func(t *testing.T) {
			size := int64(len(nativeBoundGLB("A")))
			r.Offering = limitExports(t, r.Offering, size-1, 0)
			run := startOversize(t, r)
			// No dispatch permit exists for a refresh or a free refetch: neither
			// needs one here.
			observed, err := run.finish(generation.WithDeniedDispatchCheckpointer(t.Context()))
			if err != nil || observed.Phase != generation.UpstreamCompleted {
				t.Fatalf("observed %+v, %v", observed, err)
			}
			if run.converts() != 0 {
				t.Fatalf("%d paid exports were requested", run.converts())
			}
			claims := claimsBySlot(t, observed.Artifacts)
			var missing []string
			for _, out := range r.Offering.Outputs {
				claim, claimed := claims[out.Role+":"+out.Variant]
				if out.Delivery != schema.AssetDeliveryRequired {
					continue
				}
				if out.Variant != "glb" {
					missing = append(missing, out.Variant)
					if claimed {
						t.Fatalf("%s claimed: %+v", out.Variant, claim)
					}
					continue
				}
				if !claimed {
					t.Fatalf("%s/glb is not delivered: %+v", out.Role, observed.Artifacts)
				}
				if got := readClaim(t, run, claim); !bytes.Equal(got, run.body) {
					t.Fatalf("%s/glb = %d bytes", out.Role, len(got))
				}
			}
			if len(observed.Notices) != 1 || observed.Notices[0].Code != schema.NoticeFormatsSourceOversize || observed.Notices[0].LimitBytes != size-1 {
				t.Fatalf("notices = %+v", observed.Notices)
			}
			named := slices.Sorted(slices.Values(observed.Notices[0].Formats))
			slices.Sort(missing)
			if !reflect.DeepEqual(named, missing) {
				t.Fatalf("named %v, missing %v", named, missing)
			}
			if original, model := claims["original_model:glb"], claims["model:glb"]; original.ID != "" && model.SameBytesAs != original.ID {
				t.Fatalf("the model is not declared the same file: %+v", model)
			}

			// Read again after a restart: the same answer and still no export.
			run.q.Opaque = observed.Opaque
			again, err := run.finish(generation.WithDispatchCheckpointer(t.Context(), &nativeDeliveryPermit{}))
			if err != nil || !reflect.DeepEqual(again.Notices, observed.Notices) || len(again.Artifacts) != len(observed.Artifacts) || run.converts() != 0 {
				t.Fatalf("second read %+v, %v, %d exports", again, err, run.converts())
			}

			// Other bytes behind the address, larger or small enough to export: refused
			// when stored and when read again, and nothing is exported from them.
			for _, changed := range [][]byte{nativeBoundGLB("B"), nativeTestGLB()} {
				run.body = changed
				for _, out := range []string{"original_model:glb", "model:glb"} {
					if claim, ok := claims[out]; ok {
						if body, _, err := run.adapter().OpenAsset(t.Context(), generation.OpenAssetRequest{Offering: run.r.Offering, Claim: claim}); err == nil {
							_, err = io.ReadAll(body)
							body.Close()
							if err == nil {
								t.Fatalf("%s: replaced bytes were read", out)
							}
						}
					}
				}
				if replaced, err := run.finish(generation.WithDispatchCheckpointer(t.Context(), &nativeDeliveryPermit{})); err == nil || run.converts() != 0 {
					t.Fatalf("replaced result accepted: %+v, %d exports", replaced, run.converts())
				}
			}
		})
	}
}

func readClaim(t *testing.T, run *oversizeRun, claim generation.ArtifactClaim) []byte {
	t.Helper()
	body, _, err := run.adapter().OpenAsset(t.Context(), generation.OpenAssetRequest{Offering: run.r.Offering, Claim: claim})
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A result exactly at the limit is exported as before.
func TestResultAtTheExportLimitIsExported1467(t *testing.T) {
	for name, r := range oversizeRequests(t) {
		t.Run(name, func(t *testing.T) {
			r.Offering = limitExports(t, r.Offering, int64(len(nativeBoundGLB("A"))), 0)
			run := startOversize(t, r)
			observed, err := run.finish(generation.WithDispatchCheckpointer(t.Context(), &nativeDeliveryPermit{}))
			if err != nil || observed.Phase != generation.UpstreamCompleted || len(observed.Notices) != 0 {
				t.Fatalf("observed %+v, %v", observed, err)
			}
			var options providerOptions
			_ = json.Unmarshal(r.Offering.ProviderOptions, &options)
			if run.converts() != len(options.NativeConversion.Formats) {
				t.Fatalf("%d exports, want %d", run.converts(), len(options.NativeConversion.Formats))
			}
		})
	}
}

// A task frozen before the change has a GLB slot no larger than the export
// limit: a result over it still cannot be saved, so the step fails as before,
// and nothing is exported.
func TestResultOverItsOwnSlotStillFails1467(t *testing.T) {
	r := geometryCatalogFixture(t, "segment")
	size := int64(len(nativeBoundGLB("A")))
	r.Offering = limitExports(t, r.Offering, size-1, size-1)
	run := startOversize(t, r)
	observed, err := run.finish(generation.WithDispatchCheckpointer(t.Context(), &nativeDeliveryPermit{}))
	if err == nil || !strings.Contains(err.Error(), "大小上限") || run.converts() != 0 {
		t.Fatalf("observed %+v, %v, %d exports", observed, err, run.converts())
	}
}

func TestSourceOnlyCheckpointMustBeOverTheLimit1467(t *testing.T) {
	r := nativeDeliveryFixture(generation.Rigging)
	_, options, err := nativeProcessingDeclaration(r.Offering)
	if err != nil {
		t.Fatal(err)
	}
	limit := options.NativeConversion.MaxSourceBytes
	check := func(source nativeConversionSource) error {
		return nativeConversionCheckpoint(nativeConversionLedger{ConversionSource: &source}, r.Offering, r.Input, options)
	}
	valid := nativeConversionSource{Alias: options.NativeConversion.SourceAlias, SHA256: testAssetSHA, Size: limit + 1}
	if err := check(valid); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*nativeConversionSource){
		func(s *nativeConversionSource) { s.Size = limit }, func(s *nativeConversionSource) { s.Alias = "other" }, func(s *nativeConversionSource) { s.SHA256 = "x" },
	} {
		bad := valid
		change(&bad)
		if check(bad) == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestSmartSegmentOverTheExportLimitDeliversTheGLBAndMask1467(t *testing.T) {
	for _, kind := range []string{"image", "model"} {
		t.Run(kind, func(t *testing.T) {
			f := newSmartSegmentDeliveryFixture(t, kind)
			f.request.Offering = limitExports(t, f.request.Offering, int64(len(f.sourceBytes))-1, 0)
			observed := f.observeUntilDone(t, f.accept(t))
			w := f.wire()
			if observed.Phase != generation.UpstreamCompleted || w.creates != 1 || len(w.converts) != 0 {
				t.Fatalf("observed %+v, wire %+v", observed, w)
			}
			claims := claimsBySlot(t, observed.Artifacts)
			if len(claims) != 2 || claims["model:glb"].Locator == "" || claims["mask:png"].Locator == "" {
				t.Fatalf("claims = %+v", claims)
			}
			if len(observed.Notices) != 1 || !reflect.DeepEqual(observed.Notices[0].Formats, []string{"fbx", "obj", "stl", "usdz", "3mf"}) {
				t.Fatalf("notices = %+v", observed.Notices)
			}
		})
	}
}

// A rig delivered without its FBX still drives an animation; a rig that lacks
// it for any other reason does not.
func TestRetargetAcceptsARigDeliveredWithoutExports1467(t *testing.T) {
	offering := shippedOffering(t, "tripo/processing/rigging-v3")
	binding := func(size int64) error {
		request := generation.DependencyBindingRequest{TaskID: "rig", AttemptID: "rig-attempt", Offering: offering,
			Input: json.RawMessage(`{"rig_type":"biped","spec":"tripo"}`), Job: generation.UpstreamJob{ProviderID: "tripo", RemoteID: "task_rig"}}
		for _, role := range []string{"model", "original_model"} {
			request.Assets = append(request.Assets, generation.Asset{ID: generation.AssetID(role), TaskID: "rig", AttemptID: "rig-attempt", Role: role, Variant: "glb", Required: true, Size: size, SHA256: testAssetSHA})
		}
		_, err := nativeRigDependencyBinding(request)
		return err
	}
	if err := binding(150_000_001); err != nil {
		t.Fatal(err)
	}
	if binding(150_000_000) == nil {
		t.Fatal("a rig without its FBX was accepted")
	}
}

// A model over the upload limit is refused while the input is checked, before
// anything is uploaded or paid, and the refusal names both sizes.
func TestSmartSegmentRefusesAModelOverTheUploadLimitBeforePaying1467(t *testing.T) {
	if source := shippedOffering(t, "tripo/geometry/smartsegment-model").Parameters[0]; source.Name != "source_asset" || source.MaxBytes != 150_000_000 {
		t.Fatalf("source = %+v", source)
	}
	f := newSmartSegmentDeliveryFixture(t, "model")
	f.request.Offering.Parameters = slices.Clone(f.request.Offering.Parameters)
	f.request.Offering.Parameters[0].MaxBytes = f.request.InputAssets["source_asset"][0].Size - 1
	refusal := generation.UserFacingError(f.adapter.ValidateInput(t.Context(), validation(f.request)))
	if refusal == nil || refusal.DetailTemplate != f.request.Offering.ExecutionMessages.InputSourceTooLarge {
		t.Fatalf("refusal = %+v", refusal)
	}
	if _, err := f.adapter.Start(f.ctx(t), f.request); err == nil {
		t.Fatal("submitted")
	}
	if w := f.wire(); w.uploads+w.creates+len(w.converts) != 0 {
		t.Fatalf("wire = %+v", w)
	}
}
