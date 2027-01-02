package imagewire_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"

	xdraw "golang.org/x/image/draw"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/schema"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

func lanternPicture(t *testing.T, name string) *image.NRGBA {
	t.Helper()
	file, err := os.Open("testdata/lantern-" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	decoded, err := png.Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	picture := image.NewNRGBA(decoded.Bounds())
	for y := 0; y < picture.Rect.Dy(); y++ {
		for x := 0; x < picture.Rect.Dx(); x++ {
			picture.Set(x, y, decoded.At(x, y))
		}
	}
	return picture
}

// shippedTolerance is the background_tolerance the GPT Image edit declares.
func shippedTolerance(t *testing.T) int {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("openai/gpt-image-2/image-to-image")
	var protocol schema.ImageProtocol
	if !ok || json.Unmarshal(offering.ProviderOptions, &protocol) != nil || protocol.MaskComposite == nil {
		t.Fatal("the GPT Image edit declares no mask_composite")
	}
	return protocol.MaskComposite.BackgroundTolerance
}

func darkest(pixel color.NRGBA) uint8 { return min(pixel.R, pixel.G, pixel.B) }

// #1349: a crop of the real answer of #1107 (gpt-image-2.6-sunburst, 1024x1024,
// low, opaque): a bag at the edge of a transparent part was replaced by a
// smaller lantern. The model left its white backdrop where the bag had been,
// with a halo 9 to 11 off white along the new outlines.
func TestMaskCompositeOfTheRealAnswerLeavesNoWhitePatch(t *testing.T) {
	base, mask, answer := lanternPicture(t, "reference"), lanternPicture(t, "mask"), lanternPicture(t, "answer")
	got := composeCase(t, compositeCase{tolerance: shippedTolerance(t)}, base, mask, answer)
	onWhite := laidOn(got, color.White)
	opened, drawn, specks, softened := 0, 0, 0, 0
	light := func(x, y int) bool {
		if !(image.Point{X: x, Y: y}).In(got.Rect) {
			return true
		}
		pixel := got.NRGBAAt(x, y)
		return pixel.A < 64 || darkest(pixel) >= 235
	}
	for y := 0; y < got.Rect.Dy(); y++ {
		for x := 0; x < got.Rect.Dx(); x++ {
			pixel, stored, painted := got.NRGBAAt(x, y), base.NRGBAAt(x, y), answer.NRGBAAt(x, y)
			if mask.NRGBAAt(x, y).A != 0 {
				if pixel != stored {
					t.Fatalf("pixel %d,%d outside the selection = %v, want %v", x, y, pixel, stored)
				}
				continue
			}
			switch {
			case darkest(painted) < 200: // the lantern, the belt and their outlines
				drawn++
				// The rim beside the opened backdrop has its alpha back (#1352).
				if pixel.A == 255 && pixel != painted {
					t.Fatalf("pixel %d,%d of the drawing = %v, want %v", x, y, pixel, painted)
				}
				if pixel.A != 255 {
					softened++
				}
				for _, difference := range [3]int{int(onWhite.NRGBAAt(x, y).R) - int(painted.R), int(onWhite.NRGBAAt(x, y).G) - int(painted.G), int(onWhite.NRGBAAt(x, y).B) - int(painted.B)} {
					if difference > 12 || difference < -12 {
						t.Fatalf("pixel %d,%d of the drawing = %v, not %v on the backdrop", x, y, pixel, painted)
					}
				}
			case stored.A == 255 && pixel.A == 0:
				opened++
			case pixel.A >= 64 && light(x-1, y) && light(x+1, y) && light(x, y-1) && light(x, y+1):
				specks++ // white that touches nothing drawn
			}
		}
	}
	if specks > 2 { // one pixel of the halo is 14 off white
		t.Errorf("%d light pixels are left on the transparent backdrop", specks)
	}
	if softened > drawn/50 { // a rim of one pixel, not the drawing
		t.Errorf("%d of %d drawn pixels became half-transparent", softened, drawn)
	}
	if opened < 2000 || drawn < 4000 {
		t.Errorf("%d pixels of the old bag opened, %d drawn: the crop no longer shows the case", opened, drawn)
	}
}

// Content painted over with the backdrop opens in a covering answer too, and
// the smaller drawing left in its place gets no light opaque line around it.
func TestMaskCompositeCoveringSizeOpensPaintedContent(t *testing.T) {
	t.Parallel()
	const width, height = 2048, 1365
	disc := func(bounds image.Rectangle, radius int, ink, ground color.NRGBA) *image.NRGBA {
		picture := image.NewNRGBA(bounds)
		draw.Draw(picture, bounds, image.NewUniform(ground), image.Point{}, draw.Src)
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				if dx, dy := x-1024, y-682; dx*dx+dy*dy < radius*radius {
					picture.SetNRGBA(x, y, ink)
				}
			}
		}
		return picture
	}
	bounds := image.Rect(0, 0, width, height)
	base := disc(bounds, 300, compositeInk['r'], color.NRGBA{})
	flat := disc(bounds, 200, compositeInk['b'], compositeInk['w'])
	answer := image.NewNRGBA(image.Rect(0, 0, 2064, 1376))
	xdraw.BiLinear.Scale(answer, answer.Rect, flat, flat.Rect, xdraw.Src, nil)
	got := composeCase(t, compositeCase{
		maxPixels: 20_000_000,
		sizes:     &schema.ImageSizeConstraint{MinPixels: 655360, MaxPixels: 8294400, MaxEdge: 3840, Multiple: 16, MaxRatio: 3},
	}, base, image.NewNRGBA(bounds), answer)
	left, lost := 0, 0
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			pixel := got.NRGBAAt(x, y)
			switch distance := (x-1024)*(x-1024) + (y-682)*(y-682); {
			case distance > 202*202 && pixel.A != 0, distance >= 200*200 && pixel.A == 255:
				left++
			case distance < 198*198 && pixel != compositeInk['b']:
				lost++
			}
		}
	}
	if left > 0 || lost > 0 {
		t.Fatalf("%d pixels of the old disc stayed, %d of the new one were lost", left, lost)
	}
}

// Content recoloured to white with no outline is a few steps off the backdrop:
// it stays, but for the rim taken for the halo of an outline. A white veil of
// the reference is not taken for such content and keeps its alpha throughout.
func TestMaskCompositeKeepsContentRecolouredToWhite(t *testing.T) {
	const side, inset, rim = 64, 12, 4
	block := func(ink, ground color.NRGBA) *image.NRGBA {
		picture := image.NewNRGBA(image.Rect(0, 0, side, side))
		draw.Draw(picture, picture.Rect, image.NewUniform(ground), image.Point{}, draw.Src)
		draw.Draw(picture, picture.Rect.Inset(inset), image.NewUniform(ink), image.Point{}, draw.Src)
		return picture
	}
	white, offWhite := compositeInk['w'], color.NRGBA{R: 247, G: 247, B: 247, A: 255}
	mask := image.NewNRGBA(image.Rect(0, 0, side, side))
	base, veil := block(compositeInk['r'], color.NRGBA{}), color.NRGBA{R: 235, G: 235, B: 235, A: 102}
	got := composeCase(t, compositeCase{tolerance: shippedTolerance(t)}, base, mask, block(offWhite, white))
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			switch at := image.Pt(x, y); {
			case at.In(got.Rect.Inset(inset + rim)):
				if got.NRGBAAt(x, y) != offWhite {
					t.Fatalf("pixel %d,%d of the white content = %v, want it kept", x, y, got.NRGBAAt(x, y))
				}
			case !at.In(got.Rect.Inset(inset)) && got.NRGBAAt(x, y).A != 0:
				t.Fatalf("pixel %d,%d of the backdrop = %v, want it transparent", x, y, got.NRGBAAt(x, y))
			}
		}
	}
	got = composeCase(t, compositeCase{tolerance: shippedTolerance(t)}, block(veil, color.NRGBA{}), mask, block(offWhite, white))
	if centre := got.NRGBAAt(side/2, side/2); centre != veil {
		t.Fatalf("the veil = %v, want %v", centre, veil)
	}
}

// A covering answer that changed nothing keeps the part opaque to its last
// pixel, also when a faint edge, which the composition writes back, runs around
// it: only content that was painted over makes the edge beside it soft.
func TestMaskCompositeCoveringSizeKeepsAPartWithAFaintEdgeOpaque(t *testing.T) {
	t.Parallel()
	const width, height, radius = 2048, 1365, 300
	for _, ink := range []color.NRGBA{compositeInk['r'], {R: 250, G: 250, B: 250, A: 255}} {
		base, flat := image.NewNRGBA(image.Rect(0, 0, width, height)), image.NewNRGBA(image.Rect(0, 0, width, height))
		draw.Draw(flat, flat.Rect, image.White, image.Point{}, draw.Src)
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				switch distance := (x-1024)*(x-1024) + (y-682)*(y-682); {
				case distance < radius*radius:
					base.SetNRGBA(x, y, ink)
					flat.SetNRGBA(x, y, ink)
				case distance < (radius+1)*(radius+1):
					base.SetNRGBA(x, y, color.NRGBA{R: ink.R, G: ink.G, B: ink.B, A: 10})
				}
			}
		}
		answer := image.NewNRGBA(image.Rect(0, 0, 2064, 1376))
		xdraw.BiLinear.Scale(answer, answer.Rect, flat, flat.Rect, xdraw.Src, nil)
		got := composeCase(t, compositeCase{
			maxPixels: 20_000_000,
			sizes:     &schema.ImageSizeConstraint{MinPixels: 655360, MaxPixels: 8294400, MaxEdge: 3840, Multiple: 16, MaxRatio: 3},
		}, base, image.NewNRGBA(base.Rect), answer)
		faded := 0
		for index := 3; index < len(got.Pix); index += 4 {
			if base.Pix[index] == 255 && got.Pix[index] != 255 {
				faded++
			}
		}
		if faded > 0 {
			t.Errorf("%v: %d opaque pixels of the untouched part lost opacity", ink, faded)
		}
	}
}

// A drawing over a white veil of the reference is a new one: in a covering
// answer its edge stays soft, not a light opaque line on the veil.
func TestMaskCompositeCoveringSizeLeavesNoLightLineOnAVeil(t *testing.T) {
	t.Parallel()
	const width, height, radius = 2048, 1365, 200
	base, flat := image.NewNRGBA(image.Rect(0, 0, width, height)), image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(base, image.Rect(500, 200, 1500, 1200), image.NewUniform(compositeInk['h']), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Rect, image.White, image.Point{}, draw.Src)
	inside := func(x, y, radius int) bool { return (x-1024)*(x-1024)+(y-682)*(y-682) < radius*radius }
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if inside(x, y, radius) {
				flat.SetNRGBA(x, y, compositeInk['b'])
			}
		}
	}
	answer := image.NewNRGBA(image.Rect(0, 0, 2064, 1376))
	xdraw.BiLinear.Scale(answer, answer.Rect, flat, flat.Rect, xdraw.Src, nil)
	got := composeCase(t, compositeCase{
		maxPixels: 20_000_000,
		sizes:     &schema.ImageSizeConstraint{MinPixels: 655360, MaxPixels: 8294400, MaxEdge: 3840, Multiple: 16, MaxRatio: 3},
	}, base, image.NewNRGBA(base.Rect), answer)
	light, lost := 0, 0
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			switch pixel := got.NRGBAAt(x, y); {
			case pixel.A == 255 && darkest(pixel) > 100:
				light++
			case inside(x, y, radius-2) && pixel != compositeInk['b']:
				lost++
			}
		}
	}
	if light > 0 || lost > 0 {
		t.Fatalf("%d light opaque pixels around the drawing, %d pixels of it lost", light, lost)
	}
}

// #1369: the background of a real Gemini cut-out has a few pixels of alpha 1 to
// 5. As the reference of a masked edit it opens the backdrop like an exactly
// clear one: the results differ only where the reference itself is faint.
func TestMaskCompositeOfANearClearReference(t *testing.T) {
	t.Parallel()
	const side = 512
	draws := func(prompt string, nearClear uint8) *image.NRGBA {
		file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: side, Height: side, Prompt: prompt, Transparent: true, NearClear: nearClear})
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := png.Decode(bytes.NewReader(file.Data))
		if err != nil {
			t.Fatal(err)
		}
		return decoded.(*image.NRGBA)
	}
	clear, near := draws("a red helmet", 0), draws("a red helmet", 5)
	answer := image.NewNRGBA(clear.Rect)
	draw.Draw(answer, answer.Rect, image.White, image.Point{}, draw.Src)
	draw.Draw(answer, answer.Rect, draws("a blue sword", 0), image.Point{}, draw.Over)
	for name, selection := range map[string]image.Rectangle{"all": clear.Rect, "inside": clear.Rect.Inset(90), "left half": image.Rect(0, 0, side/2, side)} {
		mask := image.NewNRGBA(clear.Rect)
		draw.Draw(mask, mask.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(mask, selection, image.Transparent, image.Point{}, draw.Src)
		c := compositeCase{tolerance: shippedTolerance(t)}
		want, got := composeCase(t, c, clear, mask, answer), composeCase(t, c, near, mask, answer)
		faint := 0
		for y := range side {
			for x := range side {
				stored := near.NRGBAAt(x, y)
				if stored != clear.NRGBAAt(x, y) && got.NRGBAAt(x, y) == stored {
					faint++
				} else if got.NRGBAAt(x, y) != want.NRGBAAt(x, y) {
					t.Fatalf("%s: pixel %d,%d = %v, want %v", name, x, y, got.NRGBAAt(x, y), want.NRGBAAt(x, y))
				}
			}
		}
		if faint == 0 {
			t.Errorf("%s: the reference has no faint pixel", name)
		}
	}
}
