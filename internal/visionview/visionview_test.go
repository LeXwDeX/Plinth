package visionview

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/imageinspect"
)

func testPicture() image.Image {
	picture := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			picture.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	for y := 30; y < 70; y++ {
		for x := 30; x < 70; x++ {
			picture.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	return picture
}

// A crop keeps the source pixels exactly: the reported rectangle and every
// pixel agree with the original picture, never a scaled copy.
func TestCropRegionKeepsOriginalPixels(t *testing.T) {
	picture := testPicture()
	cropped, rect, err := CropRegion(picture, Region{X: 0.2, Y: 0.2, Width: 0.2, Height: 0.2}, 1<<20, 8)
	if err != nil {
		t.Fatal(err)
	}
	if rect.X != 20 || rect.Y != 20 || rect.Width != 20 || rect.Height != 20 {
		t.Fatalf("rect = %+v", rect)
	}
	if cropped.Bounds().Dx() != 20 || cropped.Bounds().Dy() != 20 {
		t.Fatalf("crop bounds = %v", cropped.Bounds())
	}
	red := color.RGBA{R: 255, A: 255}
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	// The crop starts at (20,20), just outside the red square (30..69).
	if got := color.RGBAModel.Convert(cropped.At(0, 0)).(color.RGBA); got != white {
		t.Fatalf("the edge pixel = %+v; want the original white", got)
	}
	if got := color.RGBAModel.Convert(cropped.At(19, 19)).(color.RGBA); got != red {
		t.Fatalf("the square must stay red at its original pixels: %+v", got)
	}
}

func TestCropRegionRefusesInvalidBoundsAndLimits(t *testing.T) {
	picture := testPicture()
	for name, region := range map[string]Region{
		"outside":  {X: 0.9, Y: 0.1, Width: 0.2, Height: 0.1},
		"empty":    {X: 0.1, Y: 0.1},
		"negative": {X: -0.1, Y: 0.1, Width: 0.2, Height: 0.2},
	} {
		if _, _, err := CropRegion(picture, region, 1<<20, 8); err == nil {
			t.Fatalf("%s region was accepted", name)
		}
	}
	_, _, err := CropRegion(picture, Region{X: 0, Y: 0, Width: 1, Height: 1}, 100, 8)
	var tooLarge *RegionTooLargeError
	if !errors.As(err, &tooLarge) || tooLarge.Maximum != 100 {
		t.Fatalf("too large error = %v", err)
	}
	_, _, err = CropRegion(picture, Region{X: 0.45, Y: 0.45, Width: 0.03, Height: 0.03}, 1<<20, 64)
	var tooSmall *RegionTooSmallError
	if !errors.As(err, &tooSmall) || tooSmall.Minimum != 64 {
		t.Fatalf("too small error = %v", err)
	}
}

// The sheet is one JPEG whose grid holds every tile and whose labels are
// drawn from the declared template.
func TestComposeSheetDrawsAGrid(t *testing.T) {
	tiles := make([]Tile, 6)
	for index := range tiles {
		tiles[index] = Tile{Picture: testPicture(), Label: "[@img" + string(rune('1'+index)) + "]"}
	}
	data, err := ComposeSheet(tiles, SheetOptions{
		Columns: 3, TilePixels: 64, LabelHeight: 12, MaximumTiles: 10,
		MaximumBytes: 1 << 20, JPEGQualities: []int{85, 75},
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(data, 0)
	if err != nil {
		t.Fatalf("the sheet must decode: %v", err)
	}
	// 3 columns and 2 rows: 3*64 + 4*4 wide, 2*(64+12) + 3*4 high.
	if decoded.Bounds().Dx() != 208 || decoded.Bounds().Dy() != 164 {
		t.Fatalf("sheet bounds = %v", decoded.Bounds())
	}
}

// #1480: a cut-out on the sheet shows the sheet's white, not the colour kept
// under its clear pixels, also after ShrinkToTile.
func TestComposeSheetShowsWhiteUnderClearPixels(t *testing.T) {
	cutOut := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for index := 0; index < len(cutOut.Pix); index += 4 {
		copy(cutOut.Pix[index:], []byte{165, 57, 209, byte(index / 4 % 2)})
	}
	data, err := ComposeSheet([]Tile{{Picture: ShrinkToTile(cutOut, 64)}}, SheetOptions{
		Columns: 1, TilePixels: 64, MaximumBytes: 1 << 20, JPEGQualities: []int{90},
	})
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := Decode(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	if red, green, blue, _ := sheet.At(36, 36).RGBA(); min(red, green, blue) < 0xf800 {
		t.Fatalf("a clear pixel shows as %x %x %x, want white", red, green, blue)
	}
}

func TestComposeSheetRefusesOverTheDeclaredBounds(t *testing.T) {
	tiles := []Tile{{Picture: testPicture(), Label: "a"}, {Picture: testPicture(), Label: "b"}}
	if _, err := ComposeSheet(tiles, SheetOptions{Columns: 2, TilePixels: 64, LabelHeight: 12, MaximumTiles: 1}); err == nil {
		t.Fatal("more tiles than maximum_tiles was accepted")
	}
	if _, err := ComposeSheet(tiles, SheetOptions{
		Columns: 2, TilePixels: 64, LabelHeight: 12, MaximumBytes: 10, JPEGQualities: []int{85},
	}); err == nil {
		t.Fatal("a sheet over maximum_bytes was accepted")
	}
}

func TestDecodeDataURIReadsBase64Pictures(t *testing.T) {
	picture := testPicture()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeDataURI("data:image/png;base64,"+base64.StdEncoding.EncodeToString(encoded.Bytes()), 0)
	if err != nil || decoded.Bounds().Dx() != 100 {
		t.Fatalf("decoded = %v err = %v", decoded, err)
	}
	if _, err := DecodeDataURI("not a data uri", 0); err == nil {
		t.Fatal("a non-data URI was accepted")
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

// #1317: a small file claiming too many pixels is refused from its header; a
// picture at the limit still decodes.
func TestDecodeRefusesOversizedPicturesBeforeDecoding(t *testing.T) {
	huge := headerOnlyPNG(50_000, 50_000)
	if _, err := Decode(huge, 100_000_000); !errors.Is(err, imageinspect.ErrTooLarge) {
		t.Fatalf("Decode = %v", err)
	}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(huge)
	if _, err := DecodeDataURI(uri, 100_000_000); !errors.Is(err, imageinspect.ErrTooLarge) {
		t.Fatalf("DecodeDataURI = %v", err)
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	if decoded, err := Decode(encoded.Bytes(), 40*30); err != nil || decoded.Bounds().Dx() != 40 {
		t.Fatalf("picture at the limit: %v, %v", decoded, err)
	}
	if _, err := Decode(encoded.Bytes(), 40*30-1); !errors.Is(err, imageinspect.ErrTooLarge) {
		t.Fatalf("picture over the limit: %v", err)
	}
}

// #1317: the sheet keeps tile-sized copies, never larger than a tile and never
// enlarged.
func TestShrinkToTileBoundsTheKeptPicture(t *testing.T) {
	for name, test := range map[string]struct{ width, height, wantWidth, wantHeight int }{
		"wide":   {400, 200, 64, 32},
		"tall":   {100, 400, 16, 64},
		"narrow": {1000, 1, 64, 1},
		"small":  {40, 30, 40, 30},
	} {
		got := ShrinkToTile(image.NewNRGBA(image.Rect(0, 0, test.width, test.height)), 64).Bounds()
		if got.Dx() != test.wantWidth || got.Dy() != test.wantHeight {
			t.Fatalf("%s: %v", name, got)
		}
	}
}

// #1317: a one-pixel-wide picture within the pixel limit must not take working
// memory in proportion to its length.
func TestShrinkToTileOfAnExtremelyLongPictureStaysSmall(t *testing.T) {
	picture := image.NewGray(image.Rect(0, 0, 1, 2_000_000))
	for index := range picture.Pix {
		picture.Pix[index] = 200
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	shrunk := ShrinkToTile(picture, 64)
	runtime.ReadMemStats(&after)
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 1<<20 {
		t.Fatalf("shrinking allocated %d bytes", allocated)
	}
	if bounds := shrunk.Bounds(); bounds.Dx() != 1 || bounds.Dy() != 64 {
		t.Fatalf("size = %v", bounds)
	}
	if red, _, _, alpha := shrunk.At(0, 32).RGBA(); red>>8 != 200 || alpha != 0xffff {
		t.Fatalf("pixel = %d, alpha %d", red>>8, alpha)
	}
}

// #1317: shrinking first draws the same sheet as scaling the source picture;
// 784 is a width whose rounded ratio used to leave the copy one pixel short.
func TestShrinkToTileKeepsTheSheetPixels(t *testing.T) {
	for _, size := range []image.Point{{X: 784, Y: 300}, {X: 300, Y: 784}, {X: 1000, Y: 700}, {X: 40, Y: 30}} {
		source := image.NewNRGBA(image.Rectangle{Max: size})
		for y := range size.Y {
			for x := range size.X {
				source.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 7), G: uint8(y * 5), B: uint8(x / 9 % 2 * 255), A: 255})
			}
		}
		var sheets [2][]byte
		for index, picture := range []image.Image{source, ShrinkToTile(source, 512)} {
			sheet := image.NewRGBA(image.Rect(0, 0, 512, 512))
			drawScaled(sheet, picture, sheet.Bounds())
			sheets[index] = sheet.Pix
		}
		if !bytes.Equal(sheets[0], sheets[1]) {
			t.Fatalf("%v: the shrunk copy draws other pixels", size)
		}
	}
}
