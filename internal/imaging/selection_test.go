package imaging_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/imaging"
)

func pngBytes(t *testing.T, picture image.Image) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func solid(width, height int, pixel color.NRGBA) *image.NRGBA {
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			picture.SetNRGBA(x, y, pixel)
		}
	}
	return picture
}

func decodeNRGBA(t *testing.T, data []byte) *image.NRGBA {
	t.Helper()
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	bounds := decoded.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			out.SetNRGBA(x, y, color.NRGBAModel.Convert(decoded.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA))
		}
	}
	return out
}

// #244: the preview dims the kept region and tints the selected one.
func TestRenderSelectionPreviewDimsKeptAndTintsSelected(t *testing.T) {
	picture := solid(10, 10, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	mask := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			if x < 5 {
				continue // transparent: selected
			}
			mask.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	encoded, err := imaging.RenderSelectionPreview(pngBytes(t, picture), pngBytes(t, mask), imageinspect.Limits{}, imaging.SelectionPreviewStyle{
		MaxPixels: 1000, DimOpacity: 0.5, TintColor: "#0000ff", TintOpacity: 0.5, BackgroundColor: "#ffffff",
	})
	if err != nil {
		t.Fatal(err)
	}
	preview := decodeNRGBA(t, encoded)
	kept := preview.NRGBAAt(8, 5)
	if kept.R != 100 || kept.G != 50 || kept.B != 25 || kept.A != 255 {
		t.Fatalf("kept pixel = %+v", kept)
	}
	selected := preview.NRGBAAt(2, 5)
	if selected.R != 100 || selected.G != 50 || selected.B != 153 || selected.A != 255 {
		t.Fatalf("selected pixel = %+v", selected)
	}
}

// #244: an oversized snapshot is downscaled to the Schema bound; a mask of a
// different size is scaled with it.
func TestRenderSelectionPreviewRespectsThePixelBound(t *testing.T) {
	picture := solid(100, 100, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	mask := image.NewNRGBA(image.Rect(0, 0, 50, 50))
	for y := 0; y < 50; y++ {
		for x := 0; x < 50; x++ {
			if x < 25 {
				continue
			}
			mask.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	encoded, err := imaging.RenderSelectionPreview(pngBytes(t, picture), pngBytes(t, mask), imageinspect.Limits{}, imaging.SelectionPreviewStyle{
		MaxPixels: 2500, DimOpacity: 0.5, TintColor: "#ff8a00", TintOpacity: 0.5, BackgroundColor: "#ffffff",
	})
	if err != nil {
		t.Fatal(err)
	}
	preview := decodeNRGBA(t, encoded)
	if preview.Bounds().Dx()*preview.Bounds().Dy() > 2500 {
		t.Fatalf("preview size = %v", preview.Bounds())
	}
	if _, err := imaging.RenderSelectionPreview(pngBytes(t, picture), []byte("not a picture"),
		imageinspect.Limits{}, imaging.SelectionPreviewStyle{}); err == nil {
		t.Fatal("unreadable mask composed")
	}
}

// headerOnlyPNG is a small file whose valid header claims width x height
// pixels and which has no pixel data: decoding it always fails, so a refusal
// that names the pixel limit proves the pixels were never decoded.
func headerOnlyPNG(width, height uint32) []byte {
	chunk := append([]byte("IHDR"), make([]byte, 13)...)
	binary.BigEndian.PutUint32(chunk[4:], width)
	binary.BigEndian.PutUint32(chunk[8:], height)
	chunk[12], chunk[13] = 8, 6
	data := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13)
	data = append(data, chunk...)
	return binary.BigEndian.AppendUint32(data, crc32.ChecksumIEEE(chunk))
}

// #1317: an oversized picture or mask is refused from its header. The output
// bound (style.MaxPixels) is not an input bound.
func TestRenderSelectionPreviewRefusesOversizedInputsBeforeDecoding(t *testing.T) {
	limits := imageinspect.Limits{MaxBytes: 1 << 20, MaxPixels: 40_000_000}
	style := imaging.SelectionPreviewStyle{MaxPixels: 2500, TintColor: "#ff8a00", BackgroundColor: "#ffffff"}
	small := pngBytes(t, solid(100, 100, color.NRGBA{R: 200, A: 255}))
	huge := headerOnlyPNG(50_000, 50_000)
	if _, err := imaging.RenderSelectionPreview(huge, small, limits, style); !errors.Is(err, imageinspect.ErrTooLarge) {
		t.Fatalf("oversized picture: %v", err)
	}
	if _, err := imaging.RenderSelectionPreview(small, huge, limits, style); !errors.Is(err, imageinspect.ErrTooLarge) {
		t.Fatalf("oversized mask: %v", err)
	}
	if _, err := imaging.RenderSelectionPreview(small, small, limits, style); err != nil {
		t.Fatalf("a picture over the output bound only: %v", err)
	}
	// A 4K picture stays within the shipped limit.
	if _, err := imageinspect.Config(headerOnlyPNG(3840, 2160), limits); err != nil {
		t.Fatalf("4K header: %v", err)
	}
}

// #1480: a real transparent picture keeps a colour under its clear pixels
// (Qwen-Image 3.5: purple at alpha 0 and 1). The opaque preview shows the
// declared background there, at the picture's own size and scaled down.
func TestRenderSelectionPreviewCompositesClearPixels(t *testing.T) {
	picture := solid(40, 40, color.NRGBA{R: 165, G: 57, B: 209, A: 1})
	for y := range 40 {
		for x := range 20 {
			picture.SetNRGBA(x, y, color.NRGBA{R: 165, G: 57, B: 209})
		}
	}
	mask := solid(40, 40, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	for _, pixels := range []int64{1600, 100} {
		encoded, err := imaging.RenderSelectionPreview(pngBytes(t, picture), pngBytes(t, mask), imageinspect.Limits{},
			imaging.SelectionPreviewStyle{MaxPixels: pixels, TintColor: "#0000ff", BackgroundColor: "#ffffff"})
		if err != nil {
			t.Fatal(err)
		}
		preview := decodeNRGBA(t, encoded)
		for index := 0; index < len(preview.Pix); index += 4 {
			if got := preview.Pix[index : index+4]; min(got[0], got[1], got[2]) < 253 || got[3] != 255 {
				t.Fatalf("%d pixels: a clear pixel shows as %v, want white", pixels, got)
			}
		}
	}
}
