package threeview

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// #826: a pale subject on a light backdrop. The body is only slightly darker
// than the backdrop (under subject_threshold), so a rule that keeps the pixels
// far from the backdrop sees only the gold plate, the stand and the props, and
// the front and the back of one statue differ by how much gold each shows.
// The scene is synthetic; no real picture is involved.
var (
	paleBackdrop = color.NRGBA{R: 225, G: 225, B: 225, A: 255}
	paleBody     = color.NRGBA{R: 212, G: 212, B: 210, A: 255}
	paleStand    = color.NRGBA{R: 150, G: 148, B: 145, A: 255}
	paleGold     = color.NRGBA{R: 200, G: 160, B: 60, A: 255}
	paleBlue     = color.NRGBA{R: 50, G: 80, B: 200, A: 255}
	paleSteel    = color.NRGBA{R: 80, G: 80, B: 90, A: 255}
	paleFur      = color.NRGBA{R: 120, G: 60, B: 30, A: 255}
)

const sceneWidth, sceneHeight = 200, 240

type statueScene struct {
	// plate is the large gold plate on the chest (the front view shows it); the
	// back view shows a small clasp instead.
	plate bool
	// props are the floating sword on one side and the pet on the other.
	props bool
	// propsMirrored puts the props on the other side of the picture.
	propsMirrored bool
	gold          color.NRGBA
	// toBottomEdge lets the stand run off the bottom of the picture.
	toBottomEdge bool
	// backdrop paints the picture row by row instead of the plain backdrop, and
	// body replaces the pale body: a scene whose backdrop is not one colour.
	backdrop func(y int) color.NRGBA
	body     *color.NRGBA
}

func (scene statueScene) picture() *image.NRGBA {
	picture := image.NewNRGBA(image.Rect(0, 0, sceneWidth, sceneHeight))
	fill := func(x0, y0, x1, y1 int, fill color.NRGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				picture.SetNRGBA(x, y, fill)
			}
		}
	}
	// side maps a left-to-right range of the front view onto this view.
	side := func(x0, x1 int) (int, int) {
		if scene.propsMirrored {
			return sceneWidth - x1, sceneWidth - x0
		}
		return x0, x1
	}
	fill(0, 0, sceneWidth, sceneHeight, paleBackdrop)
	if scene.backdrop != nil {
		for y := 0; y < sceneHeight; y++ {
			fill(0, y, sceneWidth, y+1, scene.backdrop(y))
		}
	}
	body := paleBody
	if scene.body != nil {
		body = *scene.body
	}
	fill(70, 40, 130, 200, body)
	fill(85, 15, 115, 40, body)
	standBottom := 220
	if scene.toBottomEdge {
		standBottom = sceneHeight
	}
	fill(60, 200, 140, standBottom, paleStand)
	if scene.plate {
		fill(70, 50, 130, 130, scene.gold)
	} else {
		fill(90, 60, 110, 80, scene.gold)
	}
	if scene.props {
		x0, x1 := side(140, 152)
		fill(x0, 80, x1, 170, paleSteel)
		x0, x1 = side(20, 48)
		fill(x0, 170, x1, 215, paleFur)
	}
	return picture
}

func scenePNG(t *testing.T, picture *image.NRGBA) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func defaultThreeViewSchema(t *testing.T) catalog.ChatThreeViewSchema {
	t.Helper()
	loaded, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	return loaded.Application().Chat.ThreeView
}

func frontBackRun() skillrun.Run {
	return skillrun.Run{RecipeID: "image-three-view", Steps: []skillrun.Step{
		{Spec: skillrun.StepSpec{Key: "front"}, Phase: skillrun.OutputReady, Review: skillrun.Accepted,
			OutputAssetID: "front-output"},
		{Spec: skillrun.StepSpec{Key: "back", SourceStepKey: "front", IncludeSourceAsset: true},
			Phase: skillrun.OutputReady, OutputAssetID: "back-output"},
	}}
}

func backChecks(t *testing.T, schema catalog.ChatThreeViewSchema, front, back *image.NRGBA) []viewCheck {
	t.Helper()
	service := &Service{schema: schema, assets: checkAssets{pictures: map[generation.AssetID][]byte{
		"front-output": scenePNG(t, front), "back-output": scenePNG(t, back),
	}}}
	run := frontBackRun()
	checks, err := service.viewChecks(context.Background(), "owner", run, run.Steps[1])
	if err != nil {
		t.Fatal(err)
	}
	return checks
}

func failedNames(checks []viewCheck) map[string]bool {
	failed := map[string]bool{}
	for _, check := range checks {
		if check.Status == imageinspect.StatusFail {
			failed[check.Name] = true
		}
	}
	return failed
}

func frontScene() statueScene {
	return statueScene{plate: true, props: true, gold: paleGold}
}

func correctBackScene() statueScene {
	return statueScene{props: true, propsMirrored: true, gold: paleGold}
}

// The scene is built so the old rule rejects a correct back view: this pins the
// failure the Issue reports, with the production measurements.
func TestThePlainDistanceRuleRejectsACorrectBackOfAPaleSubject(t *testing.T) {
	schema := defaultThreeViewSchema(t)
	options := imageinspect.AppearanceOptions{
		SubjectThreshold: schema.Consistency.Appearance.SubjectThreshold,
		PaletteColours:   schema.Consistency.Appearance.Palette.Colours, PaletteMinShare: schema.Consistency.Appearance.Palette.MinShare,
		PaletteMergeDistance: schema.Consistency.Appearance.Palette.MergeDistance,
		PartMinShare:         schema.Consistency.Appearance.Parts.MinShare,
		NormalizedSide:       schema.Consistency.Appearance.Mirror.NormalizedSide,
	}
	limits := imageinspect.Limits{}
	frontData, backData := scenePNG(t, frontScene().picture()), scenePNG(t, correctBackScene().picture())
	frontReport, err := imageinspect.Inspect(frontData, limits)
	if err != nil {
		t.Fatal(err)
	}
	backReport, err := imageinspect.Inspect(backData, limits)
	if err != nil {
		t.Fatal(err)
	}
	failed := map[string]bool{}
	for _, check := range imageinspect.Compare(frontReport, backReport, imageinspect.Consistency{
		MaxSubjectRatioDelta: schema.Consistency.MaxSubjectRatioDelta, MaxBBoxHeightDelta: schema.Consistency.MaxBBoxHeightDelta}) {
		if check.Status == imageinspect.StatusFail {
			failed[check.Name] = true
		}
	}
	frontPicture, err := imageinspect.Decode(frontData, limits)
	if err != nil {
		t.Fatal(err)
	}
	backPicture, err := imageinspect.Decode(backData, limits)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range imageinspect.CompareMirror(imageinspect.MeasureAppearance(frontPicture, options),
		imageinspect.MeasureAppearance(backPicture, options), imageinspect.MirrorLimits{MinOverlap: 0.5, MaxOrientationMargin: 0.1}) {
		if check.Status == imageinspect.StatusFail {
			failed[check.Name] = true
		}
	}
	if !failed["subject_size_delta"] || !failed["mirror_overlap"] {
		t.Fatalf("the old rule no longer rejects the pale scene (failed: %v); the scene does not reproduce #826", failed)
	}
}

func TestACorrectBackOfAPaleSubjectPassesTheOutlineRule(t *testing.T) {
	checks := backChecks(t, defaultThreeViewSchema(t), frontScene().picture(), correctBackScene().picture())
	if failed := failedNames(checks); len(failed) != 0 {
		t.Fatalf("a correct back view was rejected: %v (%+v)", failed, checks)
	}
	names := map[string]bool{}
	for _, check := range checks {
		names[check.Name] = true
	}
	for _, name := range []string{"subject_size_delta", "silhouette_height_delta", "edge", "palette_distance",
		"part_count_delta", "mirror_overlap", "mirror_orientation"} {
		if !names[name] {
			t.Errorf("the check %s did not run", name)
		}
	}
}

func TestViewsThatDisagreeAreStillRejectedByTheOutlineRule(t *testing.T) {
	for _, test := range []struct {
		name string
		back func() statueScene
		want string
	}{
		{"left and right swapped", func() statueScene {
			scene := correctBackScene()
			scene.propsMirrored = false
			return scene
		}, "mirror_orientation"},
		{"the props are missing", func() statueScene {
			scene := correctBackScene()
			scene.props = false
			return scene
		}, "part_count_delta"},
		{"the colour changed", func() statueScene {
			scene := correctBackScene()
			scene.gold = paleBlue
			return scene
		}, "palette_distance"},
		{"the subject is cropped by the edge", func() statueScene {
			scene := correctBackScene()
			scene.toBottomEdge = true
			return scene
		}, "edge"},
	} {
		t.Run(test.name, func(t *testing.T) {
			checks := backChecks(t, defaultThreeViewSchema(t), frontScene().picture(), test.back().picture())
			if failed := failedNames(checks); !failed[test.want] {
				t.Fatalf("expected %s to fail, failed: %v (%+v)", test.want, failed, checks)
			}
		})
	}
}

// A schema that does not declare silhouette_threshold keeps the measure of
// subject_threshold: the pale body is then as invisible as before.
func TestWithoutASilhouetteThresholdTheSubjectThresholdIsTheFillDistance(t *testing.T) {
	schema := defaultThreeViewSchema(t)
	schema.Consistency.Appearance.SilhouetteThreshold = 0
	checks := backChecks(t, schema, frontScene().picture(), correctBackScene().picture())
	if failed := failedNames(checks); !failed["subject_size_delta"] {
		t.Fatalf("with no silhouette_threshold the fill distance should be subject_threshold; failed: %v", failed)
	}
}

// A backdrop that is two tones or a gradient is not one colour: the fill that
// starts from the mean border colour never reaches the far end of it, and a rule
// that took the unreached part for subject would reject every correct view, as
// the plain distance rule never did. The figure here has strong colours, so the
// distance rule reads it fully; the outline rule must not do worse.
func TestAnUnevenBackdropDoesNotRejectACorrectBack(t *testing.T) {
	blue := color.NRGBA{R: 50, G: 70, B: 150, A: 255}
	for _, test := range []struct {
		name     string
		backdrop func(y int) color.NRGBA
	}{
		{"two tones", func(y int) color.NRGBA {
			if y < sceneHeight/2 {
				return color.NRGBA{R: 225, G: 225, B: 225, A: 255}
			}
			return color.NRGBA{R: 201, G: 201, B: 201, A: 255}
		}},
		{"vertical gradient", func(y int) color.NRGBA {
			value := uint8(234 - 22*y/(sceneHeight-1))
			return color.NRGBA{R: value, G: value, B: value, A: 255}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			front, back := frontScene(), correctBackScene()
			front.backdrop, back.backdrop = test.backdrop, test.backdrop
			front.body, back.body = &blue, &blue
			checks := backChecks(t, defaultThreeViewSchema(t), front.picture(), back.picture())
			if failed := failedNames(checks); len(failed) != 0 {
				t.Fatalf("a correct back view was rejected on an uneven backdrop: %v (%+v)", failed, checks)
			}
			// The front must also be accepted: it is the reference.
			service := &Service{schema: defaultThreeViewSchema(t), assets: checkAssets{pictures: map[generation.AssetID][]byte{
				"front-output": scenePNG(t, front.picture())}}}
			run := frontBackRun()
			frontChecks, err := service.viewChecks(context.Background(), "owner", run, run.Steps[0])
			if err != nil {
				t.Fatal(err)
			}
			if failed := failedNames(frontChecks); len(failed) != 0 {
				t.Fatalf("the front view was rejected on an uneven backdrop: %v (%+v)", failed, frontChecks)
			}
		})
	}
}

// One view on a plain backdrop keeps its outline while the other, on a two-tone
// backdrop, falls back to the distance rule. Compared across the two rules the
// pale body would count in one view and not in the other, and a correct back
// would be rejected where both views read by the distance rule pass: the two
// views are compared by the distance rule then.
func TestAViewThatFellBackIsComparedByTheSameRule(t *testing.T) {
	twoTones := func(y int) color.NRGBA {
		if y < sceneHeight/2 {
			return color.NRGBA{R: 225, G: 225, B: 225, A: 255}
		}
		return color.NRGBA{R: 201, G: 201, B: 201, A: 255}
	}
	plainFront := statueScene{props: true, gold: paleGold}
	plainBack := statueScene{props: true, propsMirrored: true, gold: paleGold}
	unevenFront, unevenBack := plainFront, plainBack
	unevenFront.backdrop, unevenBack.backdrop = twoTones, twoTones
	for _, test := range []struct {
		name        string
		front, back statueScene
	}{
		{"the back fell back", plainFront, unevenBack},
		{"the front fell back", unevenFront, plainBack},
	} {
		t.Run(test.name, func(t *testing.T) {
			checks := backChecks(t, defaultThreeViewSchema(t), test.front.picture(), test.back.picture())
			if failed := failedNames(checks); len(failed) != 0 {
				t.Fatalf("a correct back view was rejected across two rules: %v (%+v)", failed, checks)
			}
		})
	}
	// The scene is one where the outline matters: read by outline on both
	// plain backdrops the pale body is counted.
	limits := imageinspect.Limits{}
	options := imageinspect.AppearanceOptions{SubjectThreshold: 32, OutlineThreshold: 16}
	plain, err := imageinspect.MeasureOutline(scenePNG(t, plainBack.picture()), limits, options)
	if err != nil {
		t.Fatal(err)
	}
	uneven, err := imageinspect.MeasureOutline(scenePNG(t, unevenBack.picture()), limits, options)
	if err != nil {
		t.Fatal(err)
	}
	if plain.FellBack || !uneven.FellBack || plain.Report.SubjectRatio-uneven.Report.SubjectRatio < 0.08 {
		t.Fatalf("the scene no longer mixes the two rules: plain %v %v, uneven %v %v",
			plain.FellBack, plain.Report.SubjectRatio, uneven.FellBack, uneven.Report.SubjectRatio)
	}
}
