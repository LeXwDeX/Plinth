package imagewire_test

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand"
	"testing"

	xdraw "golang.org/x/image/draw"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// The edges a masked edit leaves on a dark ground (#1339, #1352): the upstream
// answers on an opaque white backdrop, so an antialiased edge comes back as an
// opaque mix with white.

var darkGrey = color.NRGBA{R: 60, G: 60, B: 60, A: 255}

// softDisc is a disc with a one-pixel antialiased edge on a transparent ground.
func softDisc(bounds image.Rectangle, centre image.Point, radius float64, ink color.NRGBA) *image.NRGBA {
	picture := image.NewNRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			distance := math.Hypot(float64(x-centre.X), float64(y-centre.Y))
			if cover := min(max(radius+0.5-distance, 0), 1); cover > 0 {
				ink.A = uint8(math.Round(255 * cover))
				picture.SetNRGBA(x, y, ink)
			}
		}
	}
	return picture
}

func laidOn(picture image.Image, ground color.Color) *image.NRGBA {
	flat := image.NewNRGBA(picture.Bounds())
	draw.Draw(flat, flat.Rect, image.NewUniform(ground), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Rect, picture, picture.Bounds().Min, draw.Over)
	return flat
}

// lightEdge counts the selected pixels beside a transparent one that are
// lighter than limit once laid on black.
func lightEdge(picture, mask *image.NRGBA, limit uint8) int {
	onBlack, count := laidOn(picture, color.Black), 0
	for y := 1; y < picture.Rect.Dy()-1; y++ {
		for x := 1; x < picture.Rect.Dx()-1; x++ {
			if mask.NRGBAAt(x, y).A != 0 || picture.NRGBAAt(x, y).A == 0 || darkest(onBlack.NRGBAAt(x, y)) < limit {
				continue
			}
			if picture.NRGBAAt(x-1, y).A == 0 || picture.NRGBAAt(x+1, y).A == 0 ||
				picture.NRGBAAt(x, y-1).A == 0 || picture.NRGBAAt(x, y+1).A == 0 {
				count++
			}
		}
	}
	return count
}

// wantSameOnBackdrop checks that a composition over a transparent selection
// shows what the upstream answered once it lies on the backdrop again.
func wantSameOnBackdrop(t *testing.T, got, answer *image.NRGBA, tolerance int) {
	t.Helper()
	onWhite := laidOn(got, color.White)
	for index, value := range onWhite.Pix {
		if difference := int(value) - int(answer.Pix[index]); difference > tolerance || -difference > tolerance {
			t.Fatalf("pixel %d,%d on the backdrop = %d, want %d", index/4%got.Rect.Dx(), index/4/got.Rect.Dx(), value, answer.Pix[index])
		}
	}
}

// #1339: a dark disc, all selected and answered unchanged. At the reference's
// size its soft edge comes back exactly, also when the answer is a few steps
// off; a covering answer is resampled twice, so there it may only not be light.
func TestMaskCompositeKeepsAnUntouchedSoftEdge(t *testing.T) {
	t.Parallel()
	bounds := image.Rect(0, 0, 2048, 1152)
	base, mask := softDisc(bounds, image.Pt(1024, 576), 300, darkGrey), image.NewNRGBA(bounds)
	for _, drift := range []int{0, 2} {
		answer := laidOn(base, color.White)
		for index := range answer.Pix {
			if index%4 != 3 {
				answer.Pix[index] = uint8(min(max(int(answer.Pix[index])+drift*(index%3-1), 0), 255))
			}
		}
		got := composeCase(t, compositeCase{maxPixels: 20_000_000}, base, mask, answer)
		changed := 0
		for index := 0; index < len(got.Pix); index += 4 {
			if alpha := base.Pix[index+3]; alpha > 0 && alpha < 250 && [4]uint8(got.Pix[index:index+4]) != [4]uint8(base.Pix[index:index+4]) {
				changed++
			}
		}
		if light := lightEdge(got, mask, 100); changed > 0 || light > 0 {
			t.Errorf("drift %d: %d soft pixels changed, %d light ones on the edge", drift, changed, light)
		}
	}
}

var coveringSizes = &schema.ImageSizeConstraint{MinPixels: 655360, MaxPixels: 8294400, MaxEdge: 3840, Multiple: 16, MaxRatio: 3}

func TestMaskCompositeCoveringSizeKeepsAnUntouchedSoftEdgeDark(t *testing.T) {
	t.Parallel()
	bounds := image.Rect(0, 0, 2048, 1365)
	base, mask := softDisc(bounds, image.Pt(1024, 682), 300, darkGrey), image.NewNRGBA(bounds)
	flat, answer := laidOn(base, color.White), image.NewNRGBA(image.Rect(0, 0, 2064, 1376))
	xdraw.BiLinear.Scale(answer, answer.Rect, flat, flat.Rect, xdraw.Src, nil)
	got := composeCase(t, compositeCase{maxPixels: 20_000_000, sizes: coveringSizes}, base, mask, answer)
	if light := lightEdge(got, mask, 100); light > 0 {
		t.Errorf("%d light pixels on the edge", light)
	}
	for index := 3; index < len(got.Pix); index += 4 {
		if base.Pix[index] == 255 && got.Pix[index] != 255 {
			t.Fatalf("pixel %d,%d of the untouched disc lost opacity", index/4%2048, index/4/2048)
		}
	}
}

// #1352: a dark disc drawn where the reference is transparent gets its
// antialiasing back as alpha, in its own colour.
func TestMaskCompositeGivesANewOutlineItsAlpha(t *testing.T) {
	t.Parallel()
	bounds := image.Rect(0, 0, 400, 400)
	for name, ink := range map[string]color.NRGBA{"grey": darkGrey, "red": compositeInk['r'], "light grey": {R: 200, G: 200, B: 200, A: 255}} {
		want, mask := softDisc(bounds, image.Pt(200, 200), 120, ink), image.NewNRGBA(bounds)
		answer := laidOn(want, color.White)
		got := compose(t, image.NewNRGBA(bounds), mask, answer)
		wantSameOnBackdrop(t, got, answer, 12)
		for y := 0; y < 400; y++ {
			for x := 0; x < 400; x++ {
				pixel, drawn := got.NRGBAAt(x, y), want.NRGBAAt(x, y)
				if drawn.A == 255 && pixel != drawn {
					t.Fatalf("%s: pixel %d,%d inside = %v, want %v", name, x, y, pixel, drawn)
				}
				// An edge pixel within the tolerance of its neighbour's colour or of
				// the backdrop stays as it is or opens.
				if difference := int(pixel.A) - int(drawn.A); difference > 60 || -difference > 60 {
					t.Fatalf("%s: alpha %d,%d = %d, want about %d", name, x, y, pixel.A, drawn.A)
				}
			}
		}
	}
}

// Light content on the opened backdrop is content, not a mix with it: a white
// body in an outline, a light grey one without, a dark line across its edge.
func TestMaskCompositeKeepsLightContentOpaque(t *testing.T) {
	bounds := image.Rect(0, 0, 64, 64)
	mask := image.NewNRGBA(bounds)
	body := func(rim, ink color.NRGBA) *image.NRGBA {
		picture := laidOn(image.NewNRGBA(bounds), color.White)
		draw.Draw(picture, bounds.Inset(12), image.NewUniform(rim), image.Point{}, draw.Src)
		draw.Draw(picture, bounds.Inset(14), image.NewUniform(ink), image.Point{}, draw.Src)
		return picture
	}
	white, grey, pale := compositeInk['w'], color.NRGBA{R: 200, G: 200, B: 200, A: 255}, color.NRGBA{R: 235, G: 235, B: 235, A: 255}
	lined := body(grey, grey)
	draw.Draw(lined, image.Rect(12, 30, 52, 32), image.NewUniform(darkGrey), image.Point{}, draw.Src)
	draw.Draw(lined, image.Rect(30, 13, 31, 51), image.NewUniform(darkGrey), image.Point{}, draw.Src)
	for name, answer := range map[string]*image.NRGBA{
		"white in an outline": body(darkGrey, white), "light grey": body(grey, grey), "pale": body(pale, pale),
		"pale rim": body(pale, grey), "light grey with dark lines": lined,
	} {
		for reference, base := range map[string]*image.NRGBA{
			"clear": image.NewNRGBA(bounds), "soft edge under it": softDisc(bounds, image.Pt(32, 32), 14, darkGrey),
		} {
			got, thin := compose(t, base, mask, answer), 0
			for y := 12; y < 52; y++ {
				for x := 12; x < 52; x++ {
					if got.NRGBAAt(x, y) != answer.NRGBAAt(x, y) {
						thin++
					}
				}
			}
			if thin > 0 {
				t.Errorf("%s, %s: %d pixels of the content changed", name, reference, thin)
			}
		}
	}
}

// A thin line has no inside to compare with, or hardly one: it keeps showing
// what was answered and never disappears.
func TestMaskCompositeKeepsThinLines(t *testing.T) {
	t.Parallel()
	bounds := image.Rect(0, 0, 200, 200)
	for _, width := range []float64{1, 1.5, 2, 3} {
		for _, slope := range []float64{0, 0.3, 1} {
			line := image.NewNRGBA(bounds)
			for y := 20; y < 180; y++ {
				for x := 20; x < 180; x++ {
					distance := math.Abs(float64(y)-60-slope*float64(x-20)) / math.Hypot(1, slope)
					ink := darkGrey
					ink.A = uint8(255 * min(max(width/2+0.5-distance, 0), 1))
					line.SetNRGBA(x, y, ink)
				}
			}
			answer := laidOn(line, color.White)
			got := compose(t, image.NewNRGBA(bounds), image.NewNRGBA(bounds), answer)
			wantSameOnBackdrop(t, got, answer, 12)
			for index := 0; index < len(line.Pix); index += 4 {
				if drawn := line.Pix[index+3]; int(got.Pix[index+3]) < int(drawn)-30 {
					t.Fatalf("width %v, slope %v: alpha %d where the line has %d", width, slope, got.Pix[index+3], drawn)
				}
			}
		}
	}
}

// A soft edge under a new drawing is not mistaken for an untouched one where
// its colour happens to be the drawing's: that would be a hole in it.
func TestMaskCompositeWritesNoOldEdgeIntoANewDrawing(t *testing.T) {
	t.Parallel()
	bounds := image.Rect(0, 0, 200, 200)
	base := softDisc(bounds, image.Pt(100, 100), 40, darkGrey)
	for level := 100; level <= 240; level += 5 {
		ink := color.NRGBA{R: uint8(level), G: uint8(level), B: uint8(level), A: 255}
		answer := laidOn(softDisc(bounds, image.Pt(100, 100), 80, ink), color.White)
		got := compose(t, base, image.NewNRGBA(bounds), answer)
		for y := 50; y < 150; y++ {
			for x := 50; x < 150; x++ {
				if got.NRGBAAt(x, y) != ink {
					t.Fatalf("level %d: pixel %d,%d = %v", level, x, y, got.NRGBAAt(x, y))
				}
			}
		}
	}
}

// A wide shadow meets a pale drawing's colour in a whole band: covered by the
// drawing it stays covered, left alone it comes back exactly.
func TestMaskCompositeOfAWideShadow(t *testing.T) {
	bounds := image.Rect(0, 0, 200, 200)
	shadow := image.NewNRGBA(bounds)
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			if distance := math.Hypot(float64(x-100), float64(y-100)); distance < 60 {
				shadow.SetNRGBA(x, y, color.NRGBA{A: uint8(102 * (1 - distance/60))})
			}
		}
	}
	mask := image.NewNRGBA(bounds)
	for _, level := range []uint8{170, 200, 220, 235, 240} {
		ink := color.NRGBA{R: level, G: level, B: level, A: 255}
		got := compose(t, shadow, mask, laidOn(softDisc(bounds, image.Pt(100, 100), 80, ink), color.White))
		for y := 45; y < 155; y++ {
			for x := 45; x < 155; x++ {
				if got.NRGBAAt(x, y) != ink {
					t.Fatalf("level %d: pixel %d,%d = %v", level, x, y, got.NRGBAAt(x, y))
				}
			}
		}
	}
	got := compose(t, shadow, mask, laidOn(shadow, color.White))
	for index := 0; index < len(got.Pix); index += 4 {
		if stored := shadow.Pix[index : index+4]; stored[3] > 0 && [4]uint8(got.Pix[index:index+4]) != [4]uint8(stored) {
			t.Fatalf("pixel %d,%d of the shadow = %v, want %v", index/4%200, index/4/200, got.Pix[index:index+4], stored)
		}
	}
}

// roundShadow is a black shadow that fades from peak to nothing at radius.
func roundShadow(bounds image.Rectangle, centre image.Point, peak, radius float64) *image.NRGBA {
	shadow := image.NewNRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if distance := math.Hypot(float64(x-centre.X), float64(y-centre.Y)); distance < radius {
				shadow.SetNRGBA(x, y, color.NRGBA{A: uint8(peak * (1 - distance/radius))})
			}
		}
	}
	return shadow
}

// shifted moves every pixel by offset and up to noise more, all channels alike.
func shifted(picture *image.NRGBA, offset, noise int) *image.NRGBA {
	random := rand.New(rand.NewSource(1))
	for index := 0; index < len(picture.Pix); index += 4 {
		step := offset + random.Intn(2*noise+1) - noise
		for channel := range 3 {
			picture.Pix[index+channel] = uint8(min(max(int(picture.Pix[index+channel])+step, 0), 255))
		}
	}
	return picture
}

// A pale card over a part of a shadow has no hole where the colours meet, the
// steep shadow and the slow one, whether all is selected or the card alone.
func TestMaskCompositeOfACardOverAPartOfAShadow(t *testing.T) {
	t.Parallel()
	bounds := image.Rect(0, 0, 500, 500)
	card := image.Rect(250, 20, 480, 480)
	alone := laidOn(image.NewNRGBA(bounds), color.Black)
	draw.Draw(alone, card, image.Transparent, image.Point{}, draw.Src)
	for name, shadow := range map[string]*image.NRGBA{
		"steep": roundShadow(bounds, image.Pt(250, 250), 102, 60),
		"slow":  roundShadow(bounds, image.Pt(250, 250), 102, 240),
		"faint": roundShadow(bounds, image.Pt(250, 250), 40, 200),
	} {
		for _, level := range []uint8{170, 190, 210, 230, 238} {
			for _, noise := range []int{0, 2} {
				answer := laidOn(shadow, color.White)
				draw.Draw(answer, card, image.NewUniform(color.NRGBA{R: level, G: level, B: level, A: 255}), image.Point{}, draw.Src)
				shifted(answer, 0, noise)
				for selection, mask := range map[string]*image.NRGBA{"all": image.NewNRGBA(bounds), "card": alone} {
					got, holes := compose(t, shadow, mask, answer), 0
					for y := card.Min.Y + 2; y < card.Max.Y-2; y++ {
						for x := card.Min.X + 2; x < card.Max.X-2; x++ {
							if got.NRGBAAt(x, y) != answer.NRGBAAt(x, y) {
								holes++
							}
						}
					}
					if holes > 0 {
						t.Errorf("%s shadow, level %d, noise %d, %s selected: %d pixels of the card changed", name, level, noise, selection, holes)
					}
				}
			}
		}
	}
}

// A card a few steps off an even half-transparent pane, or off the dark end of a
// straight shadow, has no hole either: what lies beyond the card, untouched, does
// not speak for it. The pane itself comes back beside it.
func TestMaskCompositeOfACardOnAnEvenPane(t *testing.T) {
	t.Parallel()
	bounds := image.Rect(0, 0, 400, 400)
	pane, straight := image.NewNRGBA(bounds), image.NewNRGBA(bounds)
	for y := 100; y < 300; y++ {
		for x := 40; x < 360; x++ {
			pane.SetNRGBA(x, y, color.NRGBA{A: 60}) // 195 on white
			straight.SetNRGBA(x, y, color.NRGBA{A: uint8(102 * (300 - y) / 200)})
		}
	}
	card := image.Rect(150, 60, 330, 340)
	for name, test := range map[string]struct {
		base   *image.NRGBA
		levels []uint8
	}{"pane": {pane, []uint8{185, 187, 203, 205}}, "straight shadow": {straight, []uint8{140, 145}}} {
		for _, level := range test.levels {
			for _, noise := range []int{0, 1} {
				answer := laidOn(test.base, color.White)
				draw.Draw(answer, card, image.NewUniform(color.NRGBA{R: level, G: level, B: level, A: 255}), image.Point{}, draw.Src)
				shifted(answer, 0, noise)
				got, holes := compose(t, test.base, image.NewNRGBA(bounds), answer), 0
				for y := card.Min.Y + 2; y < card.Max.Y-2; y++ {
					for x := card.Min.X + 2; x < card.Max.X-2; x++ {
						if got.NRGBAAt(x, y) != answer.NRGBAAt(x, y) {
							holes++
						}
					}
				}
				if holes > 0 {
					t.Errorf("%s, level %d, noise %d: %d pixels of the card changed", name, level, noise, holes)
				}
				if beside := got.NRGBAAt(60, 200); beside != test.base.NRGBAAt(60, 200) {
					t.Errorf("%s, level %d, noise %d: %v beside the card, want the stored pixel", name, level, noise, beside)
				}
				light, stored := 0, 0
				for y := 100; y < 300; y++ {
					for x := 40; x < 360; x++ {
						if !image.Pt(x, y).In(card) && test.base.NRGBAAt(x, y).A > 0 {
							stored++
							if got.NRGBAAt(x, y).A == 255 {
								light++
							}
						}
					}
				}
				if light > stored/20 {
					t.Errorf("%s, level %d, noise %d: %d of %d pixels beside the card stayed opaque", name, level, noise, light, stored)
				}
			}
		}
	}
}

// A narrow bar along the course of a slow shadow has no see-through stretch where
// the two colours meet: the untouched shadow on both sides does not speak for it.
// What may be left is where the shadow under the bar is no more than a few steps off.
func TestMaskCompositeOfABarAcrossAShadow(t *testing.T) {
	t.Parallel()
	bounds := image.Rect(0, 0, 400, 400)
	shadow := image.NewNRGBA(bounds)
	for y := 100; y < 300; y++ {
		for x := 40; x < 360; x++ {
			shadow.SetNRGBA(x, y, color.NRGBA{A: uint8(20 + (x-40)/3)})
		}
	}
	for _, thickness := range []int{4, 8, 12, 16} {
		bar := image.Rect(60, 200-thickness/2, 340, 200+thickness/2)
		for _, level := range []uint8{150, 170, 190, 210} {
			for _, noise := range []int{0, 2} {
				answer := laidOn(shadow, color.White)
				draw.Draw(answer, bar, image.NewUniform(color.NRGBA{R: level, G: level, B: level, A: 255}), image.Point{}, draw.Src)
				shifted(answer, 0, noise)
				got, holes := compose(t, shadow, image.NewNRGBA(bounds), answer), 0
				for y := bar.Min.Y; y < bar.Max.Y; y++ {
					for x := bar.Min.X; x < bar.Max.X; x++ {
						if got.NRGBAAt(x, y).A != 255 {
							holes++
						}
					}
				}
				if holes > 8*thickness {
					t.Errorf("thickness %d, level %d, noise %d: %d pixels of the bar are see-through", thickness, level, noise, holes)
				}
			}
		}
	}
}

// A shadow left alone comes back although the answer is lighter or noisy.
func TestMaskCompositeKeepsAShadowThatCameBackOff(t *testing.T) {
	t.Parallel()
	bounds := image.Rect(0, 0, 500, 500)
	for _, radius := range []float64{60, 240} {
		shadow := roundShadow(bounds, image.Pt(250, 250), 102, radius)
		for _, off := range [][2]int{{1, 0}, {2, 0}, {3, 0}, {-2, 0}, {0, 1}, {0, 2}, {1, 1}} {
			got, lost := compose(t, shadow, image.NewNRGBA(bounds), shifted(laidOn(shadow, color.White), off[0], off[1])), 0
			for index := 0; index < len(got.Pix); index += 4 {
				if shadow.Pix[index+3] > 0 && [4]uint8(got.Pix[index:index+4]) != [4]uint8(shadow.Pix[index:index+4]) {
					lost++
				}
			}
			if lost > 0 {
				t.Errorf("radius %v, offset %d, noise %d: %d pixels of the shadow changed", radius, off[0], off[1], lost)
			}
		}
	}
}

// An object recoloured on its shadow keeps no light ring: every shadow pixel
// beside it is the stored one.
func TestMaskCompositeOfARecolouredObjectOnItsShadow(t *testing.T) {
	bounds := image.Rect(0, 0, 200, 200)
	object := func(ink color.NRGBA) *image.NRGBA {
		picture := roundShadow(bounds, image.Pt(100, 100), 102, 60)
		draw.Draw(picture, bounds, softDisc(bounds, image.Pt(100, 100), 25, ink), image.Point{}, draw.Over)
		return picture
	}
	base := object(color.NRGBA{R: 200, A: 255})
	got := compose(t, base, image.NewNRGBA(bounds), laidOn(object(color.NRGBA{B: 200, A: 255}), color.White))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			if math.Hypot(float64(x-100), float64(y-100)) >= 25.5 && got.NRGBAAt(x, y) != base.NRGBAAt(x, y) {
				t.Fatalf("pixel %d,%d of the shadow = %v, want %v", x, y, got.NRGBAAt(x, y), base.NRGBAAt(x, y))
			}
		}
	}
}

// An answer with transparency of its own, although an opaque one is asked for,
// keeps it: the colour left under a transparent pixel is neither the rim of a
// drawing nor an untouched shadow.
func TestMaskCompositeKeepsTheTransparencyOfAnAnswer(t *testing.T) {
	bounds := image.Rect(0, 0, 200, 200)
	mask := laidOn(image.NewNRGBA(bounds), color.Black)
	draw.Draw(mask, bounds.Inset(9), image.Transparent, image.Point{}, draw.Src)
	block := bounds.Inset(80)
	for name, base := range map[string]*image.NRGBA{
		"clear": image.NewNRGBA(bounds), "shadow": roundShadow(bounds, image.Pt(100, 100), 102, 60),
	} {
		for _, left := range []color.Color{color.White, color.NRGBA{R: 128, G: 128, B: 128, A: 255}} {
			answer := laidOn(base, left)
			for index := 3; index < len(answer.Pix); index += 4 {
				answer.Pix[index] = 0
			}
			draw.Draw(answer, block, image.NewUniform(darkGrey), image.Point{}, draw.Src)
			got := compose(t, base, mask, answer)
			for y := 9; y < 191; y++ {
				for x := 9; x < 191; x++ {
					pixel, stored := got.NRGBAAt(x, y), base.NRGBAAt(x, y)
					if image.Pt(x, y).In(block) {
						if pixel != darkGrey {
							t.Fatalf("%s: pixel %d,%d of the drawing = %v", name, x, y, pixel)
						}
					} else if pixel.A != 0 && (pixel != stored || stored.A > 12) { // too faint to show on the backdrop: written back
						t.Fatalf("%s: pixel %d,%d, answered transparent, = %v", name, x, y, pixel)
					}
				}
			}
		}
	}
}

// Without transparency in the reference nothing becomes transparent, edges
// against a white ground included.
func TestMaskCompositeLeavesAnOpaqueReferenceAsAnswered(t *testing.T) {
	bounds := image.Rect(0, 0, 200, 200)
	answer := laidOn(softDisc(bounds, image.Pt(100, 100), 60, darkGrey), color.White)
	wantPicture(t, compose(t, laidOn(image.NewNRGBA(bounds), color.White), image.NewNRGBA(bounds), answer), answer)
}

// The crop of a real answer (see TestMaskCompositeOfTheRealAnswerLeavesNoWhitePatch).
func TestMaskCompositeOfTheRealAnswerHasNoLightOutline(t *testing.T) {
	base, mask, answer := lanternPicture(t, "reference"), lanternPicture(t, "mask"), lanternPicture(t, "answer")
	got := composeCase(t, compositeCase{tolerance: shippedTolerance(t)}, base, mask, answer)
	if light := lightEdge(got, mask, 100); light > 0 {
		t.Errorf("%d light pixels along the outlines", light)
	}
}
