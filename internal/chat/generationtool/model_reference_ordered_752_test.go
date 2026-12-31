package generationtool_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// orderedReferenceTask is a finished Meshy multiview result of three pictures.
// declared says whether its frozen Offering carries the multiview declaration
// (#752) or is a historical snapshot that only names the multi-image endpoint.
func orderedReferenceTask(t *testing.T, declared bool) generation.Task {
	t.Helper()
	task := referenceTask("task-a", "owner-a", "session-a", reviewModelGLB(t, 1, 1))
	task.Offering = generation.Offering{
		ID: "meshy/meshy-7.5-multiview/image-to-3d", ProviderID: "meshy", ProviderName: "Meshy", ModelName: "Meshy 7.5 多视图",
		Capability: generation.ImageTo3D, ReferenceSelectionPolicy: "preserve",
		Parameters: []generation.Parameter{
			{Name: "reference_assets", Type: "asset-array", Semantic: generation.SemanticReferenceImage, MinItems: 1, MaxItems: 4},
		},
		ProviderOptions: json.RawMessage(`{"endpoint":"multi-image-to-3d"}`),
	}
	if declared {
		task.Offering.Multiview = &schema.MultiviewDeclaration{Mode: schema.MultiviewOrdered, Views: []schema.MultiviewView{
			{Value: "front", Label: "正面"}, {Value: "left", Label: "左侧"}, {Value: "back", Label: "背面"}, {Value: "right", Label: "右侧"},
		}}
	}
	task.Input = json.RawMessage(`{"reference_assets":["ref-front","ref-other-1","ref-other-2"]}`)
	return task
}

// #752 P3: an ordered step's frozen pictures after the front have no view of
// their own, so the automatic pairing compares only the front picture; it does
// not fall back to the default view for the others. A historical snapshot
// keeps pairing every picture as before.
func TestCompareModelReferencePairsOnlyTheFrontOfAnOrderedStep(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		declared bool
		want     []string
	}{
		{"declared ordered Offering", true, []string{"ref-front"}},
		{"historical snapshot", false, []string{"ref-front", "ref-other-1", "ref-other-2"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			task := orderedReferenceTask(t, test.declared)
			glb := reviewModelGLB(t, 1, 1)
			gateway := newReviewGateway(task)
			assets := newReviewAssets(map[generation.AssetID][]byte{"task-a-glb": glb})
			pictures := &reviewPictures{pictures: map[string][]byte{
				"ref-front": referencePNG(t, 32, 32), "ref-other-1": referencePNG(t, 32, 32), "ref-other-2": referencePNG(t, 32, 32),
			}}
			executor := referenceExecutor(t, gateway, assets, pictures, newReviewSelfCheckStore(), nil)
			result, err := executor.CompareModelReference(context.Background(),
				reviewCommand("compare_model_reference", `{"model":"task-a"}`))
			if err != nil || result.Error != "" {
				t.Fatalf("result = %+v err = %v", result, err)
			}
			if !reflect.DeepEqual(pictures.opened, test.want) {
				t.Fatalf("compared pictures = %v, want %v", pictures.opened, test.want)
			}
		})
	}
}
