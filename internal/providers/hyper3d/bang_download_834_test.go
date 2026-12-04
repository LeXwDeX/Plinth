package hyper3d_test

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #834: the Bang Offering lets the person choose the material, None included,
// but its download selection used to know only the PBR pack ("_pbr.glb"). A
// None run finished and was billed upstream, whose list holds a single
// "base.glb" (the sample of 2026-10-29), and Plinth then polled ten times and
// failed with "上游未返回声明的模型文件". These tests run the real Adapter with
// the shipped Offerings against the Hyper3D fake from the submission to the
// delivered model bytes, so the whole chain is covered.

// bangRun is what one Bang step delivered through the Adapter.
type bangRun struct {
	observation generation.Observation
	files       []string
	data        []byte
}

// runBang drives one Bang Offering to its final observation and, when it
// completed, reads the claimed model back. offering is passed in so a test can
// vary the declaration; the input is the frozen input the Schema produced.
func (r *routedRodin) runBang(offering generation.Offering, input string, assets map[string][]generation.InputAsset, deps map[string]generation.TaskDependency) bangRun {
	r.t.Helper()
	ctx := context.Background()
	frozen := json.RawMessage(input)
	observation, err := r.port.Start(ctx, generation.StartRequest{
		OwnerID: "owner", TaskID: "bang-task", AttemptID: "bang-attempt", SubmissionKey: "once",
		Offering: offering, Input: frozen, InputAssets: assets, TaskDependencies: deps,
	})
	if err != nil || observation.Job == nil {
		r.t.Fatalf("%s: start = %+v, %v", offering.ID, observation, err)
	}
	job := *observation.Job
	for polls := 0; observation.Phase != generation.UpstreamCompleted; polls++ {
		if polls > 40 || observation.Phase == generation.UpstreamFailed {
			return bangRun{observation: observation}
		}
		observation, err = r.port.Observe(ctx, generation.ObserveRequest{
			TaskID: "bang-task", AttemptID: "bang-attempt", Offering: offering, Input: frozen, Job: job, Opaque: observation.Opaque,
		})
		if err != nil {
			r.t.Fatalf("%s: observe: %v", offering.ID, err)
		}
	}
	run := bangRun{observation: observation}
	for _, claim := range observation.Artifacts {
		run.files = append(run.files, claim.Locator)
		if claim.Role != "model" {
			continue
		}
		body, _, err := r.port.OpenAsset(ctx, generation.OpenAssetRequest{Offering: offering, Claim: claim})
		if err != nil {
			r.t.Fatalf("%s: open the model: %v", offering.ID, err)
		}
		data, readErr := io.ReadAll(body)
		_ = body.Close()
		if readErr != nil || len(data) == 0 {
			r.t.Fatalf("%s: the model has %d bytes: %v", offering.ID, len(data), readErr)
		}
		run.data = data
	}
	return run
}

func (r *routedRodin) catalogOffering(id string) generation.Offering {
	r.t.Helper()
	offering, ok := r.product.Get(generation.OfferingID(id))
	if !ok {
		r.t.Fatalf("missing Offering %s", id)
	}
	return offering
}

func bangLocalAssets() map[string][]generation.InputAsset {
	return map[string][]generation.InputAsset{
		"source_asset":    {{ID: "model-owned", OwnerID: "owner", OriginalFilename: "model.glb", MediaType: "model/gltf-binary"}},
		"reference_image": {{ID: "image-owned", OwnerID: "owner", OriginalFilename: "reference.png", MediaType: "image/png"}},
	}
}

// A local-model Bang run with every material the Offering offers reaches a
// delivered GLB. None lists "base.glb" (real sample, 2026-10-29); PBR lists
// "base_<resolution>_pbr.glb" (real sample, 2026-11-24). The Shaded, All and
// Hybrid names have no official text and no sample: the fake keeps listing the
// PBR pack name for them (constructed, a gap in the register), so this row only
// holds that the declaration and the fake still agree, not that the real names
// are those.
func TestBangLocalModelDeliversForEveryMaterial(t *testing.T) {
	for _, tc := range []struct {
		material string
		wantFile string
	}{
		{"None", "/base.glb"},
		{"PBR", "_pbr.glb"},
		{"Shaded", "_pbr.glb"},
		{"All", "_pbr.glb"},
		{"Hybrid", "_pbr.glb"},
	} {
		t.Run(tc.material, func(t *testing.T) {
			r := newRoutedRodin(t)
			offering := r.catalogOffering("hyper3d/bang/local-model")
			run := r.runBang(offering,
				`{"source_asset":"model-owned","reference_image":"image-owned","material":"`+tc.material+`"}`,
				bangLocalAssets(), nil)
			if run.observation.Phase != generation.UpstreamCompleted {
				t.Fatalf("material %s: the paid run did not deliver: phase %s, failure %+v",
					tc.material, run.observation.Phase, run.observation.Failure)
			}
			if len(run.files) != 1 || !strings.Contains(run.files[0], tc.wantFile) || len(run.data) == 0 {
				t.Fatalf("material %s: claims %v, %d bytes, want the %q pack", tc.material, run.files, len(run.data), tc.wantFile)
			}
		})
	}
}

// A None run needs no reference image (the page's rule, fake rejectBangInput):
// sent without one, it still completes and delivers the base pack.
func TestBangLocalModelNoneNeedsNoReferenceImage(t *testing.T) {
	r := newRoutedRodin(t)
	offering := r.catalogOffering("hyper3d/bang/local-model")
	assets := map[string][]generation.InputAsset{"source_asset": bangLocalAssets()["source_asset"]}
	run := r.runBang(offering, `{"source_asset":"model-owned","material":"None"}`, assets, nil)
	if run.observation.Phase != generation.UpstreamCompleted || len(run.data) == 0 ||
		len(run.files) != 1 || !strings.HasSuffix(run.files[0], "/base.glb") {
		t.Fatalf("a None run without a reference image: phase %s, claims %v, failure %+v",
			run.observation.Phase, run.files, run.observation.Failure)
	}
}

// The Rodin-source Offering exposes no material parameter and sends the PBR
// template, so a person cannot reach None there. Its run still delivers the PBR
// pack. The asset_id source mode is driven with material None as well, on a copy
// whose template says None and whose download selection is the local model's,
// to hold that the selection follows the sent material in this input mode too.
func TestBangRodinTaskSourceDeliversPBRAndFollowsATemplateMaterial(t *testing.T) {
	rodinTask := func(r *routedRodin) (generation.Offering, map[string]generation.TaskDependency) {
		source := r.catalogOffering("hyper3d/rodin-gen-2.5/text-to-3d")
		_, frozen, err := r.product.Normalize(source.Capability, source.ID, rodinInputJSON(r.t, string(source.ID), nil))
		if err != nil {
			r.t.Fatal(err)
		}
		ctx := context.Background()
		start, err := r.port.Start(ctx, generation.StartRequest{
			OwnerID: "owner", TaskID: "task", AttemptID: "attempt", SubmissionKey: "source-once", Offering: source, Input: frozen,
		})
		if err != nil || start.Job == nil {
			r.t.Fatalf("source start = %+v, %v", start, err)
		}
		observation := start
		for polls := 0; observation.Phase != generation.UpstreamCompleted; polls++ {
			if polls > 40 {
				r.t.Fatalf("the source task never completed; last phase %s", observation.Phase)
			}
			observation, err = r.port.Observe(ctx, generation.ObserveRequest{
				TaskID: "task", AttemptID: "attempt", Offering: source, Input: frozen, Job: *start.Job, Opaque: observation.Opaque,
			})
			if err != nil {
				r.t.Fatal(err)
			}
		}
		return r.catalogOffering("hyper3d/bang/rodin-task"), map[string]generation.TaskDependency{"source_task": {
			TaskID: "task", ProviderID: "hyper3d", Capability: source.Capability, OfferingID: source.ID,
			UpstreamJob: *start.Job,
		}}
	}

	t.Run("shipped Offering", func(t *testing.T) {
		r := newRoutedRodin(t)
		offering, deps := rodinTask(r)
		for _, parameter := range offering.Parameters {
			if parameter.Name == "material" {
				t.Fatal("the Rodin-source Offering exposes material; its download selection must then follow it")
			}
		}
		run := r.runBang(offering, `{"source_task":"task"}`, nil, deps)
		if run.observation.Phase != generation.UpstreamCompleted || len(run.files) != 1 || !strings.Contains(run.files[0], "_pbr.glb") {
			t.Fatalf("PBR asset_id run: phase %s, claims %v, failure %+v", run.observation.Phase, run.files, run.observation.Failure)
		}
	})

	t.Run("template material None", func(t *testing.T) {
		r := newRoutedRodin(t)
		offering, deps := rodinTask(r)
		local := r.catalogOffering("hyper3d/bang/local-model")
		var task, localOptions map[string]json.RawMessage
		if err := json.Unmarshal(offering.ProviderOptions, &task); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(local.ProviderOptions, &localOptions); err != nil {
			t.Fatal(err)
		}
		var template map[string]any
		if err := json.Unmarshal(task["request_template"], &template); err != nil {
			t.Fatal(err)
		}
		template["material"] = "None"
		task["request_template"], _ = json.Marshal(template)
		task["download_files"] = localOptions["download_files"]
		offering.ProviderOptions, _ = json.Marshal(task)
		run := r.runBang(offering, `{"source_task":"task"}`, nil, deps)
		if run.observation.Phase != generation.UpstreamCompleted || len(run.files) != 1 || !strings.HasSuffix(run.files[0], "/base.glb") {
			t.Fatalf("None asset_id run: phase %s, claims %v, failure %+v", run.observation.Phase, run.files, run.observation.Failure)
		}
	})
}
