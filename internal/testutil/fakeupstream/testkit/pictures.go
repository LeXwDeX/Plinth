package testkit

import (
	"bytes"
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
}
