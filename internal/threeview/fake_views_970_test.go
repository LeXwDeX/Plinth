package threeview

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #970: the views the fake 2D upstreams answer pass the checks of a three- or
// four-view group, and since #979 no two of them show the same pixels. The first sample picture failed the mirror orientation check
// of the shipped Schema, because its silhouette sampled onto the 64 x 64 grid
// no longer overlapped its own mirror image well enough; the Agent then drew
// the views again and again. This runs the production consistency decision over
// the fake pictures of front, left, back, right and perspective, for every purpose. The perspective
// picture has another silhouette height, which only the Schema lets pass (#1429).
func TestFakeUpstreamViewsPassTheConsistencyChecks(t *testing.T) {
	t.Parallel()
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	schema := loaded.Application().Chat.ThreeView
	recipes := map[string]map[string]string{}
	for _, recipe := range loaded.Application().Chat.Skills.Recipes {
		recipes[recipe.ID] = map[string]string{}
		for _, step := range recipe.Steps {
			recipes[recipe.ID][step.Key] = step.PromptTemplate
		}
	}
	// The views are drawn the way the shipped recipes ask for them (#979): the
	// front from an original picture, every other view from the front. "" is the
	// answer to a request with neither prompt nor reference.
	for _, original := range []string{"", "a knight in green armor", "画一头大象", "a red car, white background", "银色长剑", plainRectangle, photograph} {
		sizes := [][2]int{{1024, 1024}, {1360, 2048}, {1536, 1024}}
		if original != "" {
			sizes = [][2]int{{512, 512}, {680, 1024}, {768, 512}}
		}
		for _, purpose := range schema.Purposes {
			for _, size := range sizes {
				for _, subject := range schema.SubjectTypes {
					if subject.ID != schema.SubjectTypes[0].ID && (original == "" || size != sizes[0]) {
						continue // the kind of subject changes only the prompt, not the framing
					}
					t.Run(fmt.Sprintf("%s %s %s %dx%d", original, purpose.ID, subject.ID, size[0], size[1]), func(t *testing.T) {
						t.Parallel()
						keys := []string{"front", "left", "back", "right", "perspective"}
						pictures := map[generation.AssetID][]byte{}
						run := skillrun.Run{RecipeID: purpose.RecipeID}
						var source fakeupstream.File
						if original == plainRectangle {
							source.Data = rectanglePicture(t)
						} else if original == photograph {
							source.Data = photographPicture(t)
						} else if original != "" {
							var err error
							if source, err = fakeupstream.Picture(fakeupstream.PictureSpec{Format: "jpeg", Width: 1024, Height: 1024, Prompt: original}); err != nil {
								t.Fatal(err)
							}
						}
						for _, key := range keys {
							spec := fakeupstream.PictureSpec{Format: "png", Width: size[0], Height: size[1], Mark: fakeupstream.RequestMark([]byte(key))}
							if original != "" {
								spec.Prompt = strings.NewReplacer("{subject_front_constraints}", subject.FrontConstraints,
									"{subject_view_constraints}", subject.ViewConstraints,
									"{subject_perspective_constraints}", subject.PerspectiveConstraints).Replace(recipes[purpose.RecipeID][key])
								spec.Reference = string(source.Data)
								if strings.Contains(spec.Prompt, "{subject") {
									t.Fatalf("a constraint of %s is not filled in: %s", purpose.RecipeID, spec.Prompt)
								}
								if spec.Prompt == "" {
									t.Fatalf("recipe %s has no prompt for %s", purpose.RecipeID, key)
								}
							}
							file, err := fakeupstream.Picture(spec)
							if err != nil {
								t.Fatal(err)
							}
							if key == "front" {
								source = file
							}
							asset := generation.AssetID(key + "-output")
							for other, data := range pictures {
								if original != "" && samePixels(t, data, file.Data) {
									t.Fatalf("%s shows the pixels of %s", asset, other)
								}
							}
							pictures[asset] = file.Data
							step := skillrun.Step{Spec: skillrun.StepSpec{Key: key}, Phase: skillrun.OutputReady,
								Review: skillrun.Accepted, OutputAssetID: asset}
							if key != "front" {
								step.Spec.SourceStepKey, step.Spec.IncludeSourceAsset = "front", true
							}
							run.Steps = append(run.Steps, step)
						}
						if original == plainRectangle || original == "a knight in green armor" {
							// Tall enough for its height to show the difference: the same picture
							// in a view whose height is compared is refused.
							service := &Service{schema: schema, assets: checkAssets{pictures: pictures}}
							asLeft := run.Steps[4]
							asLeft.Spec.Key = "left"
							checks, err := service.viewChecks(context.Background(), "owner", run, asLeft)
							if err != nil {
								t.Fatal(err)
							}
							if !failedNames(checks)["silhouette_height_delta"] {
								t.Errorf("the perspective picture has the front's height: %+v", checks)
							}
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
	}
}

// plainRectangle is an uploaded picture of one flat rectangle, the reference
// scripts/smoke/smoke-fake-stack.py makes its views from.
const plainRectangle = "a plain rectangle"

func rectanglePicture(t *testing.T) []byte {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, 96, 192))
	draw.Draw(picture, picture.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(picture, image.Rect(32, 24, 64, 168), image.NewUniform(color.NRGBA{R: 52, G: 58, B: 70, A: 255}), image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// photograph is an uploaded picture with no plain background: a striped thing in
// front of a sky and a meadow.
const photograph = "a photograph"

func photographPicture(t *testing.T) []byte {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for y := range 200 {
		for x := range 200 {
			grain := uint8((x*7 + y*13) % 23)
			colour := color.NRGBA{R: 120 + grain, G: 170 + grain, B: 220, A: 255}
			if y >= 90 {
				colour = color.NRGBA{R: 70 + grain, G: 120 + grain, B: 50 + grain, A: 255}
			}
			if x >= 70 && x < 130 && y >= 40 && y < 170 {
				colour = []color.NRGBA{{R: 200, G: 40, B: 40, A: 255}, {R: 40, G: 60, B: 200, A: 255}}[(x-70)/30]
			}
			picture.SetNRGBA(x, y, colour)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func samePixels(t *testing.T, first, second []byte) bool {
	t.Helper()
	one, err := imageinspect.Decode(first, imageinspect.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	two, err := imageinspect.Decode(second, imageinspect.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(one.Pix, two.Pix)
}
