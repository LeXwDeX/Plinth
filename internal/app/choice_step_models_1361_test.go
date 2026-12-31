package app

import (
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1361: a direction-card option names the model of its step in the words of
// the shipped tool's own argument: the values of its model argument, or the
// Offering IDs of a processing tool's services, with or without a service
// argument (#1376). Any other tool takes none.
func TestChoiceStepModelsFollowTheShippedToolArguments1361(t *testing.T) {
	t.Parallel()
	defaults, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	models := choiceStepModels(defaults.Application().Chat.Tools,
		func() []generation.Offering { return defaults.List("") },
		func(id generation.OfferingID) bool { return id != "meshy/meshy-t2.5/image-to-3d" })
	for _, tc := range []struct {
		tool, capability string
		with, without    []string
	}{
		{"refine_image", "image-to-image", []string{"nano-banana-3", "doubao-seedream-5-5-261028"}, []string{"meshy-7.5"}},
		{"refine_image", "text-to-image", []string{"nano-banana-3", "doubao-seedream-5-5-261028"}, nil},
		// A disabled Offering, one that is not available now and one the tool
		// excludes are not offered.
		{"create_model_3d_from_image", "image-to-3d", []string{"meshy-7.5", "tripo-p2"},
			[]string{"meshy-7", "meshy-t2.5", "meshy-7.5-multiview", "tripo-smartsegment-image"}},
		{"create_model_3d_from_image", "text-to-3d", []string{"meshy-7.5"}, []string{"tripo-p2"}},
		{"retexture_model", "retexture", []string{"meshy/processing/retexture", "tripo/processing/texture"}, []string{"meshy-processing"}},
		{"process_model", "remesh", []string{"meshy/processing/remesh"}, []string{"meshy/processing/rigging"}},
		{"convert_model_format", "format-conversion", []string{"meshy/processing/convert", "local/static-glb/to-gltf"},
			// Disabled, and one that takes only uploads: the tool never runs it.
			[]string{"tripo/tripo-v3.1/format-conversion", "tripo/format-conversion/uploaded-glb-to-stl"}},
	} {
		got := models(tc.tool, tc.capability)
		for _, want := range tc.with {
			if !slices.Contains(got, want) {
				t.Errorf("%s/%s lacks %s: %v", tc.tool, tc.capability, want, got)
			}
		}
		for _, unwanted := range tc.without {
			if slices.Contains(got, unwanted) {
				t.Errorf("%s/%s offers %s: %v", tc.tool, tc.capability, unwanted, got)
			}
		}
	}
	for _, tool := range []string{"plan_model_processing", "create_gaussian_splat", "no_such_tool"} {
		if got := models(tool, "format-conversion"); len(got) != 0 {
			t.Errorf("%s takes models: %v", tool, got)
		}
	}
}

// #1376: a processing tool of a Catalog from before the service argument runs
// the first service that takes the model, whatever the option names, so an
// option names none. Format conversion routes by its format argument and does.
func TestChoiceStepModelsNeedAWayToRunTheNamedService_1376(t *testing.T) {
	t.Parallel()
	defaults, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for name, takes := range map[string]bool{"retexture_model": false, "convert_model_format": true} {
		tools := slices.Clone(defaults.Application().Chat.Tools)
		index := slices.IndexFunc(tools, func(tool catalog.ChatToolSchema) bool { return tool.Name == name })
		processing := *tools[index].Processing
		processing.Choice = nil
		tools[index].Processing = &processing
		models := choiceStepModels(tools, func() []generation.Offering { return defaults.List("") },
			func(generation.OfferingID) bool { return true })
		if got := models(name, string(tools[index].Capability)); (len(got) > 0) != takes {
			t.Errorf("%s without a service argument takes %v", name, got)
		}
	}
}

// #1361: a Catalog from before model_choices limits the tool's models with the
// enum it writes by hand, by model ID or Offering ID. An option names only
// those, as long as they can run the step now; an argument without an enum
// takes any model that can.
func TestChoiceStepModelsKeepAHandwrittenEnum1361(t *testing.T) {
	t.Parallel()
	defaults, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	modelsOf := func(model string) []string {
		tool := catalog.ChatToolSchema{Name: "make", ModelArgument: "model",
			Parameters: []byte(`{"type":"object","properties":{"model":` + model + `}}`)}
		tool.Execution.Capabilities = []generation.Capability{"image-to-3d", "text-to-3d"}
		return choiceStepModels([]catalog.ChatToolSchema{tool}, func() []generation.Offering { return defaults.List("") },
			func(id generation.OfferingID) bool { return id != "meshy/meshy-t2.5/image-to-3d" })("make", "image-to-3d")
	}
	// meshy-t2.5 is not available now and the last one is another capability's.
	got := modelsOf(`{"type":"string","enum":["tripo-p2","meshy/meshy-7.5/image-to-3d","meshy-t2.5","meshy/meshy-7.5/text-to-3d"]}`)
	if want := []string{"tripo-p2", "meshy/meshy-7.5/image-to-3d"}; !slices.Equal(got, want) {
		t.Errorf("models = %v, want %v", got, want)
	}
	if got := modelsOf(`{"type":"string"}`); !slices.Contains(got, "meshy-7.5") || !slices.Contains(got, "tripo-p2") {
		t.Errorf("models without an enum = %v", got)
	}
}
