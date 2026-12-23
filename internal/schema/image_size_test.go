package schema

import (
	"math"
	"testing"
)

// #1107: every canvas the ratio picker makes (long edge 2048) has a covering
// size, legal and never below the canvas, that shrinks to exactly the canvas.
func TestCoveringSizeShrinksToThePicture(t *testing.T) {
	gpt := ImageSizeConstraint{MinPixels: 655360, MaxPixels: 8294400, MaxEdge: 3840, Multiple: 16, MaxRatio: 3}
	for _, ratio := range [][2]float64{{1, 1}, {2, 3}, {3, 2}, {3, 4}, {4, 3}, {4, 5}, {5, 4}, {9, 16}, {16, 9}, {21, 9}} {
		width, height := int64(2048), int64(math.Round(2048*ratio[1]/ratio[0]))
		if ratio[0] < ratio[1] {
			width, height = int64(math.Round(2048*ratio[0]/ratio[1])), 2048
		}
		w, h, ok := gpt.Covering(width, height)
		if !ok || gpt.Check(w, h) != nil || w < width || h < height {
			t.Errorf("%dx%d is covered by %dx%d (%v)", width, height, w, h, ok)
			continue
		}
		scale := 2048 / float64(max(w, h))
		if int64(math.Round(float64(w)*scale)) != width || int64(math.Round(float64(h)*scale)) != height {
			t.Errorf("%dx%d does not shrink to %dx%d", w, h, width, height)
		}
	}
	for _, size := range [][2]int64{{0, 10}, {4096, 4096}, {2048, 512}} {
		if w, h, ok := gpt.Covering(size[0], size[1]); ok {
			t.Errorf("%v is covered by %dx%d, want none", size, w, h)
		}
	}
}
