package app

import (
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1361: a direction-card option names the model of its step in the words of
// the shipped tool's own argument: the values of its model argument, or the
// Offering IDs of its service argument. A tool with neither takes none.
func TestChoiceStepModelsFollowTheShippedToolArguments1361(t *testing.T) {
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
		{"refine_image", "image-to-image", []string{"nano-banana-pro", "doubao-seedream-5-5-261028"}, []string{"meshy-7.1"}},
		{"refine_image", "text-to-image", []string{"nano-banana-pro", "doubao-seedream-5-5-261028"}, nil},
		// A disabled Offering, one that is not available now and one the tool
		// excludes are not offered.
		{"create_model_3d_from_image", "image-to-3d", []string{"meshy-7.1", "tripo-p2"},
			[]string{"meshy-7", "meshy-t2.5", "meshy-7.1-multiview", "tripo-smartsegment-image"}},
		{"create_model_3d_from_image", "text-to-3d", []string{"meshy-7.1"}, []string{"tripo-p2"}},
		{"retexture_model", "retexture", []string{"meshy/processing/retexture", "tripo/processing/texture"}, []string{"meshy-processing"}},
		{"process_model", "remesh", []string{"meshy/processing/remesh"}, []string{"meshy/processing/rigging"}},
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
	for _, tool := range []string{"convert_model_format", "create_gaussian_splat", "no_such_tool"} {
		if got := models(tool, "format-conversion"); len(got) != 0 {
			t.Errorf("%s takes models: %v", tool, got)
		}
	}
}
