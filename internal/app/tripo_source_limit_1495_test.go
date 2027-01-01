package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
)

// uncheckedGateway is the kernel without its read-only check, so a plan is
// created as it is when the source of a step is not known yet.
type uncheckedGateway struct{ processing.Gateway }

func limitPlans(t *testing.T, stack processingStack, gateway processing.Gateway) (*processing.Service, *recoveryPlanStore) {
	t.Helper()
	store := &recoveryPlanStore{Repository: stack.harness.repository}
	plans, err := processing.New(store, recoveryCatalog{stack.catalog}, gateway, nil)
	if err != nil {
		t.Fatal(err)
	}
	return plans.WithGrants(&executiongrant.Service{Grants: stack.harness.repository, Prepared: stack.harness.repository}), store
}

func limitSource(t *testing.T, stack processingStack) generation.Task {
	t.Helper()
	// The plan service judges the source job's retention by the real clock.
	stack.harness.clock.Advance(time.Since(stack.harness.clock.Now()))
	source := submitStep(t, stack.harness, generation.TextTo3D, "tripo/tripo-v3.1-full/text-to-3d",
		`{"prompt":"a dense robot","authorize_extra_credits":true,"output_formats":["GLTF"]}`, "source", map[string]string{"output_formats": "only the GLB is processed"})
	task := stack.harness.runUntilTerminal(t, "owner-acme", source.TaskID)
	if task.State != generation.TaskSucceeded {
		t.Fatalf("source: %s %+v", task.State, task.Failure)
	}
	return task
}

// #1495 through the kernel and the plan service: a source over the declared limit is
// refused before any grant exists and without one request to the fake.
func TestTripoSourceOverTheLimitIsRefusedBeforeAnythingIsPaid1495(t *testing.T) {
	small := strings.ReplaceAll(string(catalog.DefaultDocument()), `"max_bytes": 150000000`, `"max_bytes": 100`)
	smallFile := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(smallFile, []byte(small), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, file, scenario, offering string
		capability                     generation.Capability
		input                          map[string]any
		want                           []string
	}{
		{"dense rig", "", "dense-model", "tripo/processing/rigging-v3", generation.Rigging, nil, []string{"121032", "100000", "没有扣积分", "Meshy 绑骨", "重新生成"}},
		{"dense older rig", "", "dense-model", "tripo/processing/rigging", generation.Rigging, nil, []string{"121032", "100000", "没有扣积分"}},
		{"large texture", smallFile, "", "tripo/processing/texture", generation.Retexture, map[string]any{"prompt": "brass"}, []string{"没有扣积分", "重新生成"}},
		{"large rig check", smallFile, "", "tripo/processing/rig-check", "rig-check", nil, []string{"没有扣积分"}},
		{"large segment", smallFile, "", "tripo/geometry/segment", "mesh-segmentation", nil, []string{"没有扣积分"}},
		{"large decimate", smallFile, "", "tripo/geometry/decimate-triangle", generation.Remesh, map[string]any{"face_limit": 1000}, []string{"没有扣积分"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			stack := newProcessingStackOf(t, 0, test.file)
			if test.scenario != "" {
				stack.scenarioOn("generation/text-to-model", test.scenario)
			}
			source := limitSource(t, stack)
			ctx, before := context.Background(), stack.posts.Load()
			offering, _ := stack.catalog.Get(generation.OfferingID(test.offering))
			input := map[string]any{}
			for name, value := range test.input {
				input[name] = value
			}
			for _, parameter := range offering.Parameters {
				if parameter.Name == "authorize_extra_credits" {
					input[parameter.Name] = true
				}
			}
			stepInput, _ := json.Marshal(input)
			input["source_task"] = source.ID
			direct, _ := json.Marshal(input)

			expect := func(err error) {
				t.Helper()
				refusal := generation.UserFacingError(err)
				if refusal == nil || !errors.Is(err, generation.ErrSourceOverLimit) {
					t.Fatalf("not refused for the limit: %v", err)
				}
				for _, want := range test.want {
					if !strings.Contains(refusal.Detail, want) {
						t.Errorf("detail %q lacks %q", refusal.Detail, want)
					}
				}
			}
			_, err := stack.harness.module.PrepareInput(ctx, generation.PrepareInputCommand{OwnerID: "owner-acme", SessionID: "acme-session",
				Capability: test.capability, OfferingID: offering.ID, Input: direct})
			expect(err)

			create := processing.CreateCommand{OwnerID: "owner-acme", SessionID: "acme-session", SourceTaskID: source.ID,
				SourceAssetID: assetOf(source, "model", "").ID, IdempotencyKey: "limit-plan-key-000001",
				Steps: []processing.StepRequest{{OfferingID: offering.ID, ExpectedOfferingRevision: offering.Revision, Input: stepInput}}}
			if test.capability != "rig-check" { // a report is not a plan step
				plans, _ := limitPlans(t, stack, stack.harness.module)
				_, err = plans.Create(ctx, create)
				if !errors.Is(err, processing.ErrInvalid) {
					t.Fatalf("plan refusal = %v", err)
				}
				expect(err)

				// The same step reached by a plan that could not know it ends there.
				late, store := limitPlans(t, stack, uncheckedGateway{stack.harness.module})
				plan, err := late.Create(ctx, create)
				if err != nil {
					t.Fatal(err)
				}
				run, cancel := context.WithTimeout(ctx, 3*time.Minute) // wide: -race on a saturated runner
				defer cancel()
				store.cancel = cancel
				if err := late.Run(run); err != nil || run.Err() != context.Canceled {
					t.Fatalf("no saved plan change: %v, %v", err, run.Err())
				}
				got, err := late.Get(ctx, "owner-acme", plan.ID)
				if err != nil || got.State != processing.Failed || got.Failure != processing.ReasonSourceOverLimit || got.Steps[0].TaskID != "" || got.Steps[0].AuthorizationRef != "" {
					t.Fatalf("plan = %+v, %v", got, err)
				}
			}
			if after := stack.posts.Load(); after != before {
				t.Fatalf("%d requests reached the fake", after-before)
			}
		})
	}
}
