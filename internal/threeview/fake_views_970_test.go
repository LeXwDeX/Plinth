package threeview

import (
	"context"
	"fmt"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #970: the fake 2D upstreams answer every view of a three- or four-view group
// with the same subject (a request mark tells the pictures apart, the pixels
// are the same). The first sample picture failed the mirror orientation check
// of the shipped Schema, because its silhouette sampled onto the 64 x 64 grid
// no longer overlapped its own mirror image well enough; the Agent then drew
// the views again and again. This runs the production consistency decision over
// the fake pictures of front, left, back and right, for every purpose.
func TestFakeUpstreamViewsPassTheConsistencyChecks(t *testing.T) {
	schema := defaultThreeViewSchema(t)
	for _, purpose := range schema.Purposes {
		for _, size := range [][2]int{{1024, 1024}, {1360, 2048}, {1536, 1024}} {
			t.Run(fmt.Sprintf("%s %dx%d", purpose.ID, size[0], size[1]), func(t *testing.T) {
				keys := []string{"front", "left", "back", "right"}
				pictures := map[generation.AssetID][]byte{}
				run := skillrun.Run{RecipeID: purpose.RecipeID}
				for _, key := range keys {
					file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: size[0], Height: size[1],
						Mark: fakeupstream.RequestMark([]byte(key))})
					if err != nil {
						t.Fatal(err)
					}
					asset := generation.AssetID(key + "-output")
					pictures[asset] = file.Data
					step := skillrun.Step{Spec: skillrun.StepSpec{Key: key}, Phase: skillrun.OutputReady,
						Review: skillrun.Accepted, OutputAssetID: asset}
					if key != "front" {
						step.Spec.SourceStepKey, step.Spec.IncludeSourceAsset = "front", true
					}
					run.Steps = append(run.Steps, step)
				}
				service := &Service{schema: schema, assets: checkAssets{pictures: pictures}}
				for _, step := range run.Steps {
					checks, err := service.viewChecks(context.Background(), "owner", run, step)
					if err != nil {
						t.Fatal(err)
					}
					if len(checks) == 0 {
						t.Fatalf("view %s: no checks ran", step.Spec.Key)
					}
					if failed := failedNames(checks); len(failed) > 0 {
						t.Fatalf("view %s fails the consistency checks %v: %+v", step.Spec.Key, failed, checks)
					}
				}
			})
		}
	}
}
