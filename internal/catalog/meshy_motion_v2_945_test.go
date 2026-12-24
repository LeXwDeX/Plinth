package catalog_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #945: Rigging, Animation and Text to Motion moved to the v2 task routes
// (OpenAPI v2, read 2026-12-09). Each must create on /openapi/v2/<endpoint>, be
// read on /openapi/v2/tasks/{id}, check the response type and take its results
// from output.*.
func TestMeshyMotionOfferingsUseTheV2TaskRoutes(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, endpoint, taskType string
		results                []string
	}{
		{"meshy/processing/rigging", "rigging", "rig", []string{"output"}},
		{"meshy/processing/animation", "animations", "animate", []string{"output"}},
		{"meshy/prime/text-to-motion", "text-to-motion", "text-to-motion", []string{"output.motion_url"}},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			offering := meshy329Offering(t, product, generation.OfferingID(tc.id))
			wantRevision := "2026-12-09.945.1"
			if tc.endpoint == "rigging" { // Meshy 7.5 sources (#1391)
				wantRevision = "2026-12-24.1391.1"
			}
			if offering.Revision != wantRevision {
				t.Fatalf("revision = %s", offering.Revision)
			}
			var options struct {
				Endpoint     string `json:"endpoint"`
				APIVersion   string `json:"api_version"`
				TaskEndpoint string `json:"task_endpoint"`
				TaskType     string `json:"task_type"`
				Inline       *struct {
					MediaType string `json:"media_type"`
				} `json:"inline_model_input"`
				ResultAssets []struct {
					Path string `json:"path"`
				} `json:"result_assets"`
			}
			if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
				t.Fatal(err)
			}
			if options.Endpoint != tc.endpoint || options.APIVersion != "v2" || options.TaskEndpoint != "tasks" || options.TaskType != tc.taskType {
				t.Fatalf("provider_options = %s", offering.ProviderOptions)
			}
			var paths []string
			for _, asset := range options.ResultAssets {
				paths = append(paths, asset.Path)
			}
			if strings.Join(paths, ",") != strings.Join(tc.results, ",") {
				t.Fatalf("result paths = %v, want %v", paths, tc.results)
			}
			// Only the Rigging takes a model: a GLB goes in as the official data URI.
			if tc.endpoint == "rigging" && (options.Inline == nil || options.Inline.MediaType != "model/gltf-binary") {
				t.Fatalf("inline media type = %+v", options.Inline)
			}
		})
	}
}

// The Rigging's skeleton template keeps the Schema default meshyrig, the skeleton
// the Offering chose on v1, and is always sent: v2's own default is mixamo.
func TestMeshyRiggingNeverLeavesTheSkeletonTemplateToTheUpstreamDefault945(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	rigging := meshy329Offering(t, product, "meshy/processing/rigging")
	template, ok := meshy329Parameter(rigging, "skeleton_template")
	if !ok || string(template.Default) != `"meshyrig"` || len(template.OmitWhen) != 0 {
		t.Fatalf("skeleton_template = %+v", template)
	}
	// The deprecated texture reference image is not declared at all (#460).
	if _, declared := meshy329Parameter(rigging, "texture_image_url"); declared {
		t.Fatal("texture_image_url is declared")
	}
	fingers, _ := meshy329Parameter(rigging, "include_fingers")
	if len(fingers.OmitWhen) == 0 {
		t.Fatal("include_fingers false is the upstream default on both versions and stays off the wire")
	}
}
