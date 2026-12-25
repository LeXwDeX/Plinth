package fakeupstream

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/imageinspect"
)

// #979, #1202: the words of a prompt decide what the picture shows.
func TestPromptsResolveToScenes(t *testing.T) {
	red, blue, pink := colourWords[0].rgb, colourWords[5].rgb, colourWords[7].rgb
	for _, tc := range []struct {
		prompt, reference string
		shape, view       string
		colour            *[3]uint8
		keep              bool
	}{
		{prompt: "画一头大象玩水", shape: "elephant"},
		{prompt: "做一个游戏里用的木箱道具", shape: "box"},
		{prompt: "一个游戏角色", shape: shapeCharacter},
		{prompt: "a knight with a sword and a cape", shape: shapeCharacter},
		{prompt: "the knight's sword", shape: "sword"},
		{prompt: "角色的帽子", shape: "hat"},
		{prompt: "a knight isolated on white background, holding a shield", shape: shapeCharacter},
		{prompt: "red hat on a plain blue background", shape: "hat", colour: &red},
		{prompt: "蓝色的长剑，纯红色背景", shape: "sword", colour: &blue},
		{prompt: "Create a clean front view. Use an A-pose, hands open and fingers separated; keep the same hairstyle and clothing.", reference: "x", view: ViewFront, keep: true},
		{prompt: "the hat as a separate part", shape: "hat", reference: "x"},
		{prompt: "粉红色的帽子，品红背景", shape: "hat", colour: &pink},
		{prompt: "hand-painted wooden stool", shape: "stool"},
		{prompt: "只画角色的披风，不要身体、帽子和鞋", reference: "x", shape: "cape"},
		{prompt: "参考图是戴帽子的女孩，单独画出她的靴子", reference: "x", shape: "shoe"},
		{prompt: "Extract only the hair, without the body or a hat", reference: "x", shape: "hair"},
		{prompt: "把帽子改大一点", reference: "x", shape: "hat", keep: true},
		{prompt: "Use the approved front view as the identity anchor. Render a clean left view of that same subject. Change only the viewing angle.", reference: "x", view: ViewLeft, keep: true},
		{prompt: "Image 1 is the approved front view and image 2 is the approved left view. Render one three-quarter perspective view of that same subject.", reference: "x", view: ViewPerspective, keep: true},
		{prompt: "Render a clean back view with no perspective or foreshortening, from the front view.", reference: "x", view: ViewBack, keep: true},
		{prompt: "This view: the subject is seen from behind. Design sheet, back view: same height as the front view.", reference: "x", view: ViewBack, keep: true},
		{prompt: "Create a clean, neutral front view of the single subject", reference: "x", view: ViewFront, keep: true},
		{prompt: "Only the hat from the reference, front view, plain background", reference: "x", shape: "hat", view: ViewFront},
		{prompt: "只画参考图中角色的披风，背面视图", reference: "x", shape: "cape", view: ViewBack},
		{prompt: "Front view; show the hat only as required by the view", reference: "x", view: ViewFront, keep: true},
		{prompt: "Only change the lighting", reference: "x", keep: true},
		{prompt: "just make it brighter", reference: "x", keep: true},
		{prompt: "仅把帽子改成红色", reference: "x", shape: "hat", keep: true},
		{prompt: "只保留角色，去掉背景", reference: "x", shape: shapeCharacter, keep: true},
		{prompt: "just add a red hat", reference: "x", shape: "hat", keep: true},
		{prompt: "去掉背景，只保留主体", reference: "x", keep: true},
		{prompt: "Keep only the subject, remove the background", reference: "x", keep: true},
		{prompt: "只保留画面中的主体", reference: "x", keep: true},
		{prompt: "Extract the main subject from the photo", reference: "x", keep: true},
		{prompt: "单独画出徽章，主体完整居中，纯色底", reference: "x"},
		{prompt: "Only the badge from the reference, single isolated object, plain background", reference: "x"},
		{prompt: "Only the hat of the subject", reference: "x", shape: "hat"},
		{prompt: "Extract the character from the photo", reference: "x", shape: shapeCharacter, keep: true},
		{prompt: "骑士，背面视图", shape: shapeCharacter, view: ViewBack},
		{prompt: "a knight turnaround: front view, left view, back view", shape: shapeCharacter},
	} {
		scene := sceneOf(PictureSpec{Prompt: tc.prompt, Reference: tc.reference})
		if (tc.shape != "" && scene.shape != tc.shape) || scene.view != tc.view || scene.keep != tc.keep || (tc.colour != nil && scene.colour != *tc.colour) {
			t.Errorf("%q resolves to %+v", tc.prompt, scene)
		}
	}
	if scene := sceneOf(PictureSpec{Prompt: "披风，品红背景"}); !scene.hasBackdrop || scene.backdrop != backdropRGB["magenta"] {
		t.Errorf("a magenta backdrop resolves to %+v", scene)
	}
	if scene := sceneOf(PictureSpec{Prompt: "a hat, background: solid #12AB34"}); scene.backdrop != [3]uint8{0x12, 0xab, 0x34} || scene.colour != subjectShapes["hat"].colour {
		t.Errorf("a hex backdrop resolves to %+v", scene)
	}
	// A prompt that names nothing known: an abstract solid of its own.
	seen := map[string]bool{}
	for index := range 24 {
		scene := sceneOf(PictureSpec{Prompt: fmt.Sprintf("第%d碗面条", index)})
		if !slices.Contains(abstractShapes, scene.shape) || scene.caption != "" {
			t.Fatalf("scene = %+v", scene)
		}
		seen[fmt.Sprint(scene.shape, scene.colour)] = true
	}
	if len(seen) < 12 {
		t.Errorf("24 unknown prompts share %d looks", len(seen))
	}
	if got := sceneOf(PictureSpec{Prompt: "draw a tarantula [[fake:picture-bytes=5]]"}).caption; got != "TARANTULA" {
		t.Errorf("caption = %q", got)
	}
	if got := sceneOf(PictureSpec{Prompt: "a tarantula. Do not add captions, view labels or text."}).caption; got != "" {
		t.Errorf("a prompt that forbids text got the caption %q", got)
	}
}

// Every word names a drawable shape, and every drawing is one complete subject
// that passes the 3d_input checklist and is not taken for another one.
func TestEveryShapeIsUsableAndDistinct(t *testing.T) {
	for _, entry := range subjectWords {
		if _, ok := subjectShapes[entry.shape]; !ok {
			t.Errorf("no drawing for %q", entry.shape)
		}
	}
	names := slices.Sorted(maps.Keys(subjectShapes))
	drawn := map[string][]byte{}
	for _, name := range names {
		for _, view := range []string{ViewFront, ViewLeft, ViewBack, ViewRight, ViewPerspective} {
			for _, size := range [][2]int{{160, 160}, {228, 128}, {128, 228}} {
				colour := floats(subjectShapes[name].colour)
				data, err := encodePNGRows(newFigureShape(PictureSpec{Width: size[0], Height: size[1]}, pictureScene{shape: name, view: view}, &colour), size[0], size[1])
				if err != nil {
					t.Fatal(err)
				}
				report, err := imageinspect.Inspect(data, imageinspect.Limits{})
				if err != nil {
					t.Fatal(err)
				}
				if checks := report.Review(imageinspect.Checklist{RequirePlainBackground: true, MaxBackgroundSpread: 32,
					MinSubjectRatio: 0.05, MaxSubjectRatio: 0.95, RequireEdgeClear: true, MaxComponents: 1}); imageinspect.Failed(checks) {
					t.Errorf("%s %s %v: %+v", name, view, size, report)
				}
				if view == ViewFront && size[0] == size[1] {
					drawn[name] = data
				}
			}
		}
	}
	for index, first := range names {
		for _, second := range names[index+1:] {
			one, _ := imageinspect.Decode(drawn[first], imageinspect.Limits{})
			two, _ := imageinspect.Decode(drawn[second], imageinspect.Limits{})
			if got := imageinspect.CompareSubjects(one, two, 32, 64); got.SilhouetteIOU > 0.9 && got.BBoxAspectDelta < 0.1 && got.DominantColorDistance < 40 {
				t.Errorf("%s and %s look alike: %+v", first, second, got)
			}
		}
	}
}

// A backdrop of the colour of one part does not swallow that part. Brown is left
// out: it is a shaded orange or yellow, so the shadow side of thin parts in
// those colours still meets it.
func TestShapesStayWholeOnEveryBackdrop(t *testing.T) {
	for name, shape := range subjectShapes {
		for _, entry := range colourWords {
			if entry.words[0] == "brown" {
				continue
			}
			rgb := entry.rgb
			if pure, ok := backdropRGB[entry.words[0]]; ok {
				rgb = pure
			}
			colour := floats(shape.colour)
			data, err := encodePNGRows(newFigureShape(PictureSpec{Width: 160, Height: 160}, pictureScene{shape: name, backdrop: rgb, hasBackdrop: true}, &colour), 160, 160)
			if err != nil {
				t.Fatal(err)
			}
			report, err := imageinspect.Inspect(data, imageinspect.Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if checks := report.Review(imageinspect.Checklist{RequirePlainBackground: true, MaxBackgroundSpread: 32,
				MinSubjectRatio: 0.05, MaxSubjectRatio: 0.95, RequireEdgeClear: true, MaxComponents: 1}); imageinspect.Failed(checks) {
				t.Errorf("%s on %s: %+v", name, entry.words[0], report)
			}
		}
	}
}

// The n pictures of one answer differ, also when they repaint a reference.
func TestVariantsOfADrawnSubjectDiffer(t *testing.T) {
	source, err := Picture(PictureSpec{Format: "png", Width: 128, Height: 128, Prompt: "a red knight"})
	if err != nil {
		t.Fatal(err)
	}
	for _, reference := range []string{"", string(source.Data)} {
		for _, format := range []string{"png", "jpeg"} {
			seen := map[string]bool{}
			for variant := range 15 {
				file, err := Picture(PictureSpec{Format: format, Width: 256, Height: 192, Prompt: "a red knight", Reference: reference, Variant: variant})
				if err != nil {
					t.Fatal(err)
				}
				seen[string(file.Data)] = true
			}
			if len(seen) != 15 {
				t.Errorf("%s, reference %v: %d different pictures of 15", format, reference != "", len(seen))
			}
		}
	}
}

// A transparent answer made from a reference has no background, and a
// reference that is not a plain picture still gives one.
func TestReferencesOfEveryKindAreDrawn(t *testing.T) {
	source, _ := Picture(PictureSpec{Format: "jpeg", Width: 200, Height: 300, Prompt: "a blue robot"})
	noisy := &raster{width: 90, height: 60, pix: make([]byte, 4*90*60)}
	for index := range noisy.pix {
		noisy.pix[index] = byte(index * 7919 >> 3)
		if index%4 == 3 {
			noisy.pix[index] = 255
		}
	}
	scene, err := encodePNGRows(noisy, 90, 60)
	if err != nil {
		t.Fatal(err)
	}
	for name, reference := range map[string]string{"jpeg": string(source.Data), "no plain background": string(scene), "not a picture": "AAA"} {
		for _, transparent := range []bool{false, true} {
			file, err := Picture(PictureSpec{Format: "png", Width: 320, Height: 240, Prompt: "clean it up", Reference: reference, Transparent: transparent})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			report, err := imageinspect.Inspect(file.Data, imageinspect.Limits{})
			if err != nil || report.Width != 320 || report.Height != 240 || report.SubjectRatio == 0 {
				t.Errorf("%s: %+v %v", name, report, err)
			}
			if name == "jpeg" && transparent != report.HasAlpha {
				t.Errorf("transparent %v answered alpha %v", transparent, report.HasAlpha)
			}
		}
	}
}

// Every view of a reference without a plain background is one subject on a plain
// backdrop, and no two of them are the same picture.
func TestViewsOfAPhotographAreUsable(t *testing.T) {
	photo := &raster{width: 90, height: 60, pix: make([]byte, 4*90*60)}
	for index := range photo.pix {
		photo.pix[index] = byte(index * 7919 >> 3)
		if index%4 == 3 {
			photo.pix[index] = 255
		}
	}
	reference, err := encodePNGRows(photo, 90, 60)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, view := range []string{ViewFront, ViewLeft, ViewBack, ViewRight, ViewPerspective} {
		file, err := Picture(PictureSpec{Format: "png", Width: 320, Height: 240, Prompt: view + " view", Reference: string(reference)})
		if err != nil {
			t.Fatal(err)
		}
		report, err := imageinspect.Inspect(file.Data, imageinspect.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		if checks := report.Review(imageinspect.Checklist{RequirePlainBackground: true, MaxBackgroundSpread: 32,
			MinSubjectRatio: 0.05, MaxSubjectRatio: 0.95, RequireEdgeClear: true}); imageinspect.Failed(checks) {
			t.Errorf("%s: %+v", view, report)
		}
		seen[string(file.Data)] = true
	}
	if len(seen) != 5 {
		t.Errorf("%d different views of 5", len(seen))
	}
}

// The matte keeps the subject's own pixels and drops the plain background; a
// matte of a matte is the same picture.
func TestMatteIsStable(t *testing.T) {
	source, _ := Picture(PictureSpec{Format: "png", Width: 300, Height: 300, Prompt: "a green car, magenta background"})
	first, ok := Matte(source.Data, 4096)
	if !ok {
		t.Fatal("no matte")
	}
	again, _ := Matte(first, 4096)
	if !bytes.Equal(first, again) {
		t.Error("the matte of a matte changed")
	}
	if small, _ := Matte(source.Data, 100); !bytes.Contains(small[:33], []byte{0, 0, 0, 100, 0, 0, 0, 100}) {
		t.Error("maxSide does not bound the matte")
	}
	if _, ok := Matte([]byte("nothing"), 4096); ok {
		t.Error("a file that is no picture has a matte")
	}
}

// #1369: a clear pixel keeps its hidden colour when a picture is read. A dark
// part that covers most of the border, on clear pixels that hide white (as the
// fake's own cut-outs do), is no plain background and is not cut away.
func TestDarkPartAtTheBorderIsNotCutAway(t *testing.T) {
	part := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := range 256 {
		for x := range 256 {
			switch { // set one by one: draw.Draw drops the colour of a clear pixel
			case x >= 180:
				part.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 0})
			case x >= 60 && x < 120 && y >= 60 && y < 120:
				part.SetNRGBA(x, y, color.NRGBA{128, 128, 128, 255})
			default:
				part.SetNRGBA(x, y, color.NRGBA{20, 20, 20, 255})
			}
		}
	}
	for _, alpha := range []uint8{0, faintAlpha} {
		part.SetNRGBA(255, 0, color.NRGBA{255, 255, 255, alpha})
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, part); err != nil {
			t.Fatal(err)
		}
		if subject := referenceSubjectOf(encoded.String()); subject == nil || !subject.whole {
			t.Errorf("corner alpha %d: the dark part was taken for a plain background", alpha)
		}
	}
}

// Prompts are unbounded, so the cache of drawn pictures is not keyed by them
// alone: it starts over at its byte bound.
func TestDrawnPictureCacheIsBounded(t *testing.T) {
	for index := range 40 {
		if _, err := Picture(PictureSpec{Format: "png", Width: 64, Height: 64 + index, Prompt: "a cat"}); err != nil {
			t.Fatal(err)
		}
	}
	pictureCache.Lock()
	defer pictureCache.Unlock()
	total := 0
	for _, file := range pictureCache.files {
		total += len(file.Data)
	}
	if total != pictureCache.total || total > maxDrawnCacheBytes {
		t.Fatalf("cache holds %d bytes and counts %d", total, pictureCache.total)
	}
}
