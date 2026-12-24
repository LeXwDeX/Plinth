package catalog_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #946: the three Meshy printability Offerings that moved to the v2 task routes
// (OpenAPI v2, read 2026-12-09). Each must create on /openapi/v2/print/<step>, be
// read on /openapi/v2/tasks/{id}, check the response type and take its results
// from output.*; the analysis and repair reports are read from the task object by
// the Adapter, so they declare no result path of their own for the report.
func TestMeshyPrintOfferingsUseTheV2TaskRoutes(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, endpoint, taskType string
		results                []string
		reports                int
	}{
		{"meshy/processing/analyze-printability", "print/analyze", "print-analyze", nil, 1},
		{"meshy/processing/repair-printability", "print/repair", "print-repair", []string{"output.model_urls.glb"}, 1},
		{"meshy/processing/multi-color-print", "print/multi-color", "print-multi-color", []string{"output.model_urls.3mf"}, 0},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			offering := meshy329Offering(t, product, generation.OfferingID(tc.id))
			if offering.Revision != "2026-12-24.1391.1" {
				t.Fatalf("revision = %s", offering.Revision)
			}
			var options struct {
				Endpoint     string `json:"endpoint"`
				APIVersion   string `json:"api_version"`
				TaskEndpoint string `json:"task_endpoint"`
				TaskType     string `json:"task_type"`
				Inline       struct {
					MediaType string `json:"media_type"`
				} `json:"inline_model_input"`
				ResultAssets []struct {
					Path string `json:"path"`
				} `json:"result_assets"`
				ResultReports []json.RawMessage `json:"result_reports"`
			}
			if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
				t.Fatal(err)
			}
			if options.Endpoint != tc.endpoint || options.APIVersion != "v2" || options.TaskEndpoint != "tasks" || options.TaskType != tc.taskType {
				t.Fatalf("provider_options = %s", offering.ProviderOptions)
			}
			// A GLB goes in as the official data URI (data:model/gltf-binary;base64,...).
			if options.Inline.MediaType != "model/gltf-binary" {
				t.Fatalf("inline media type = %q", options.Inline.MediaType)
			}
			var paths []string
			for _, asset := range options.ResultAssets {
				paths = append(paths, asset.Path)
			}
			if strings.Join(paths, ",") != strings.Join(tc.results, ",") {
				t.Fatalf("result paths = %v, want %v", paths, tc.results)
			}
			if len(options.ResultReports) != tc.reports {
				t.Fatalf("result_reports = %d, want %d", len(options.ResultReports), tc.reports)
			}
		})
	}
}

// The prices did not change with the route: analysis free, repair 10, multi-color
// 10 (Pricing page, read 2026-12-09); only the revision moved.
func TestMeshyPrintOfferingsKeepTheirPrices946(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[generation.OfferingID]string{
		"meshy/processing/analyze-printability": "0",
		"meshy/processing/multi-color-print":    "10",
	} {
		offering := meshy329Offering(t, product, id)
		quote, err := offering.DefaultNativeQuote(nil)
		if err != nil || quote == nil || quote.Unit != "meshy.credit" || quote.TotalAmount != want {
			t.Fatalf("%s quote = %+v, %v; want %s", id, quote, err, want)
		}
	}
	repair := meshy329Offering(t, product, "meshy/processing/repair-printability")
	if repair.Enabled || repair.EstimatedCredits != 10 {
		t.Fatalf("repair stays disabled at 10 estimated credits: enabled=%v credits=%d", repair.Enabled, repair.EstimatedCredits)
	}
}
