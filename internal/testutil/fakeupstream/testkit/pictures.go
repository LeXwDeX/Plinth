package testkit

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// AssertPicturesFollowTheRequest holds a 2D fake to #979: the pixels, not only
// a mark, follow the request. draw sends one request over the wire (reference
// is nil for text to image) and returns the picture it delivers.
func AssertPicturesFollowTheRequest(t *testing.T, draw func(prompt string, reference []byte) []byte) {
	t.Helper()
	compare := func(first, second []byte) imageinspect.SubjectComparison {
		t.Helper()
		one, err := imageinspect.Decode(first, imageinspect.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		two, err := imageinspect.Decode(second, imageinspect.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		return imageinspect.CompareSubjects(one, two, 32, 64)
	}
	differ := func(name string, first, second []byte) {
		t.Helper()
		if got := compare(first, second); got.SilhouetteIOU > 0.8 {
			t.Errorf("%s look alike: %+v", name, got)
		}
	}
	hat := draw("一顶帽子", nil)
	if !bytes.Equal(hat, draw("一顶帽子", nil)) {
		t.Error("the same request answered different bytes")
	}
	differ("a hat and a sword", hat, draw("一把剑", nil))

	source, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: 512, Height: 512, Prompt: "a green knight, front view"})
	if err != nil {
		t.Fatal(err)
	}
	edited := draw("keep the character, clean up the lines", source.Data)
	if got := compare(source.Data, edited); got.SilhouetteIOU < 0.85 || got.DominantColorDistance > 30 {
		t.Errorf("an edit lost the outline or the colours of its reference: %+v", got)
	}
	partHat, partShoe := draw("只画参考图中角色的帽子，纯色底，不要身体", source.Data), draw("只画参考图中角色的靴子，纯色底，不要身体", source.Data)
	differ("two parts of one reference", partHat, partShoe)
	differ("a part and its reference", partShoe, source.Data)

	// #1316: a part of a flat picture is its own area of it.
	flat := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	fill := func(area image.Rectangle, c color.NRGBA) {
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				flat.SetNRGBA(x, y, c)
			}
		}
	}
	fill(flat.Rect, color.NRGBA{250, 250, 250, 255})
	fill(image.Rect(200, 60, 312, 160), color.NRGBA{232, 190, 160, 255}) // head
	fill(image.Rect(190, 170, 322, 340), color.NRGBA{40, 90, 160, 255})  // torso
	fill(image.Rect(205, 340, 307, 470), color.NRGBA{70, 70, 90, 255})   // legs
	fill(image.Rect(110, 170, 140, 420), color.NRGBA{150, 30, 40, 255})  // something held
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, flat); err != nil {
		t.Fatal(err)
	}
	picture, err := imageinspect.Decode(draw("只画参考图中角色的上衣，保持扁平色块画风", encoded.Bytes()), imageinspect.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	centre := picture.Bounds().Min.Add(picture.Bounds().Size().Div(2))
	red, green, blue, _ := picture.At(centre.X, centre.Y).RGBA()
	for index, pair := range [][2]int{{int(red >> 8), 40}, {int(green >> 8), 90}, {int(blue >> 8), 160}} {
		if away := pair[0] - pair[1]; away < -6 || away > 6 {
			t.Errorf("the torso of a flat picture has channel %d at %d, want %d", index, pair[0], pair[1])
		}
	}
}
