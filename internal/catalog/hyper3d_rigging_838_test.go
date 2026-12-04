package catalog_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// Rodin Rigging (#838, first batch): rigging of a native Rodin Gen-2.5 task as a
// GLB with a skeleton and no animation. Its Schema declares the source, the two
// Agent-only parameters and the fixed 0.5-credit price; nothing else of the
// official page (custom skeletons, engine skeletons, upload, animation) is offered.
func TestRodinRiggingOfferingDeclaration(t *testing.T) {
	product := shippedProduct(t)
	offering, ok := product.Get("hyper3d/rigging/rodin-task")
	if !ok || !offering.Enabled {
		t.Fatal("hyper3d/rigging/rodin-task is missing or disabled")
	}
	if offering.Capability != generation.Rigging || offering.ProviderID != "hyper3d" || offering.AdapterKey != "hyper3d.rodin.v1" || offering.Domain != "processing" {
		t.Fatalf("offering = %s / %s / %s / %s", offering.Capability, offering.ProviderID, offering.AdapterKey, offering.Domain)
	}
	var options struct {
		Endpoint         string            `json:"endpoint"`
		ObserveEndpoint  string            `json:"observe_endpoint"`
		DownloadEndpoint string            `json:"download_endpoint"`
		RequestTemplate  map[string]string `json:"request_template"`
	}
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	if options.Endpoint != "rigging" || options.ObserveEndpoint != "status" || options.DownloadEndpoint != "download" ||
		len(options.RequestTemplate) != 1 || options.RequestTemplate["geometry_file_format"] != "glb" {
		t.Fatalf("provider options = %+v", options)
	}

	// Only these parameters: no uploaded model or image, no custom skeleton, no
	// engine skeleton, no animation.
	names := []string{}
	for _, parameter := range offering.Parameters {
		names = append(names, parameter.Name)
	}
	if !slices.Equal(names, []string{"source_task", "bone_template", "skinning_method"}) {
		t.Fatalf("parameters = %v", names)
	}

	source := sourceTaskParameter(t, offering)
	if source.WireName != "asset_id" || !source.Required || !source.SameProvider || !source.SameSession || source.TaskSourceKind != schema.TaskSourceUpstreamJob ||
		!slices.Equal(source.TaskCapabilities, []generation.Capability{generation.TextTo3D, generation.ImageTo3D}) ||
		!slices.Equal(source.TaskOfferings, []generation.OfferingID{"hyper3d/rodin-gen-2.5/text-to-3d", "hyper3d/rodin-gen-2.5/image-to-3d"}) {
		t.Fatalf("source_task = %+v", source)
	}
	for _, refused := range []generation.OfferingID{"hyper3d/texture/local-model", "hyper3d/bang/rodin-task", "hyper3d/bang/local-model", "hyper3d/rigging/rodin-task"} {
		if slices.Contains(source.TaskOfferings, refused) {
			t.Errorf("source_task accepts %s", refused)
		}
	}
	if source.TaskSourceAlternative == "" {
		t.Error("a refused source gets no route to take instead")
	}

	// Agent-controllable, never opened to the person (advised, read-only on the
	// panel).
	for name, values := range map[string][]string{
		"bone_template":   {"auto", "human", "quadruped", "bird", "dragon", "kaiju"},
		"skinning_method": {"shell", "core"},
	} {
		var parameter generation.Parameter
		for _, candidate := range offering.Parameters {
			if candidate.Name == name {
				parameter = candidate
			}
		}
		got := []string{}
		for _, option := range parameter.Options {
			got = append(got, option.Value)
		}
		if parameter.Type != "select" || !slices.Equal(got, values) || parameter.AdjustmentPolicy != "advised" || parameter.AdjustmentReason == "" ||
			parameter.Presentation == nil || parameter.Presentation.Surface != schema.SurfaceReadOnly || parameter.Fixed || parameter.Required ||
			offering.UserParameterAllowed(parameter) || !offering.AgentParameterAllowed(parameter) {
			t.Errorf("%s = %+v", name, parameter)
		}
		if string(parameter.Default) != `"`+values[0]+`"` {
			t.Errorf("%s default = %s", name, parameter.Default)
		}
	}

	// One required skeleton GLB.
	if len(offering.Outputs) != 1 {
		t.Fatalf("outputs = %+v", offering.Outputs)
	}
	output := offering.Outputs[0]
	if output.Role != "model" || output.Variant != "glb" || output.Delivery != generation.AssetDeliveryRequired || output.Fidelity != "skeleton" ||
		output.Minimum == nil || *output.Minimum != 1 || !slices.Equal(output.MediaTypes, []string{"model/gltf-binary"}) {
		t.Fatalf("output = %+v", output)
	}
}

// The price is 0.5 Hyper3D credits whatever the template or the skinning method
// (the official page: 0.5 per submission, nothing else adds to it).
func TestRodinRiggingPriceIsFixed(t *testing.T) {
	offering, ok := shippedProduct(t).Get("hyper3d/rigging/rodin-task")
	if !ok {
		t.Fatal("offering missing")
	}
	if offering.NativePricing == nil || offering.NativePricing.Unit != "hyper3d.credit" || offering.NativePricing.BaseAmount != "0.5" ||
		len(offering.NativePricing.Components) != 0 || offering.NativePricing.Selection != nil || offering.NativePricing.ConsentParameter != "" {
		t.Fatalf("native pricing = %+v", offering.NativePricing)
	}
	for _, input := range []string{
		`{"source_task":"t"}`,
		`{"source_task":"t","bone_template":"quadruped","skinning_method":"core"}`,
	} {
		quote, err := offering.EvaluateNativeQuote(json.RawMessage(input))
		if err != nil || quote.TotalAmount != "0.5" || quote.ExtraAmount != "0" {
			t.Errorf("%s: quote %+v err %v", input, quote, err)
		}
	}
}
