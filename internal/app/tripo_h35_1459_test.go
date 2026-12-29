package app

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1459: the three Tripo H3.5 Offerings from submission to delivery, with the
// shipped Catalog and Tripo adapter against the fake (constructed from the
// official pages; no real H3.5 task was run). The request names the H3.5 model,
// carries none of the parameters H3.5 refuses, and all six formats arrive.
func TestTripoH35IsDeliveredFromSubmissionToDelivery1459(t *testing.T) {
	for _, tc := range []struct {
		name       string
		offering   generation.OfferingID
		capability generation.Capability
		endpoint   string
		images     int
	}{
		{"text", "tripo/tripo-h3.5/text-to-3d", generation.TextTo3D, "/generation/text-to-model", 0},
		{"image", "tripo/tripo-h3.5/image-to-3d", generation.ImageTo3D, "/generation/image-to-model", 1},
		{"multiview", "tripo/tripo-h3.5-multiview/image-to-3d", generation.ImageTo3D, "/generation/multiview-to-model", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness, _, log, inputs := fakeStackHarnessWithInputs(t, func(origin string) map[string]string {
				return map[string]string{"tripo_base_url": origin + "/tripo/v3", "tripo_api_key": fakeUpstreamKeyPrefix + "h35-1459"}
			}, tc.endpoint)
			fields := map[string]any{"authorize_extra_credits": true}
			if tc.images == 0 {
				fields["prompt"] = "a lantern"
			} else {
				ids := []string{}
				for index := range tc.images {
					asset, err := inputs.Upload(context.Background(), "owner-acme",
						bytes.NewReader(multiviewPicture(t, uint8(40+60*index))), "image/png", 1<<26)
					if err != nil {
						t.Fatal(err)
					}
					ids = append(ids, string(asset.ID))
				}
				fields["reference_assets"], fields["upscale"] = ids, true
			}
			input, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			accepted := submitStep(t, harness, tc.capability, tc.offering, string(input), "h35-1459-"+tc.name, nil)
			task := harness.driveMixedPostSuccess(t, "owner-acme", harness.runUntilTerminal(t, "owner-acme", accepted.TaskID).ID)
			if task.State != generation.TaskSucceeded {
				t.Fatalf("state = %s, failure = %#v", task.State, task.Failure)
			}
			requests := log.bodies(tc.endpoint)
			if len(requests) != 1 {
				t.Fatalf("generation requests = %v, want one", requests)
			}
			request := requests[0]
			if request["model"] != "v3.5-20261108" || request["texture_version"] != "v3.5-20260815" {
				t.Errorf("model = %v, texture_version = %v", request["model"], request["texture_version"])
			}
			for _, name := range []string{"quad", "smart_low_poly"} {
				if _, present := request[name]; present {
					t.Errorf("the request carries %s, which H3.5 does not take", name)
				}
			}
			if upscale, present := request["upscale"]; present != (tc.images > 0) || present && upscale != true {
				t.Errorf("upscale = %v (present %v)", upscale, present)
			}
			converted := 0
			for _, asset := range task.Assets {
				if asset.Role == "converted_model" && asset.StorageKey != "" {
					converted++
				}
			}
			if converted != 6 {
				t.Errorf("delivered formats = %d, want 6: %+v", converted, task.Assets)
			}
		})
	}
}
