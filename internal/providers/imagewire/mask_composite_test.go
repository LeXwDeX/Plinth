package imagewire_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"testing"

	xdraw "golang.org/x/image/draw"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/imagewire"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1107: a masked edit is composed back onto the reference as stored. The
// pictures below are drawn as text, one character per pixel.

var compositeInk = map[rune]color.NRGBA{
	'.': {R: 9, G: 8, B: 7, A: 0},         // transparent, with a colour under it
	' ': {},                               // content the composition opened: nothing under it
	'r': {R: 200, G: 40, B: 30, A: 255},   // the part of the reference
	'e': {R: 201, G: 3, B: 77, A: 3},      // a soft edge a premultiplied copy would shift
	's': {R: 201, G: 41, B: 33, A: 90},    // a soft edge that shows
	'h': {R: 250, G: 252, B: 255, A: 90},  // a white veil
	'n': {R: 252, G: 252, B: 252, A: 254}, // white content background removal left a step short of opaque
	'w': {R: 255, G: 255, B: 255, A: 255},
	'v': {R: 243, G: 255, B: 250, A: 255}, // off-white at the tolerance of 12
	'g': {R: 242, G: 255, B: 255, A: 255}, // one step past it
	'b': {R: 10, G: 20, B: 220, A: 255},   // what the upstream draws
	'x': {R: 77, G: 77, B: 77, A: 255},    // the upstream straying outside the mask
	'#': {A: 255},                         // mask: keep
	'o': {A: 128},                         // mask: still keep
	'-': {A: 127},                         // mask: redraw
}

func drawn(rows ...string) *image.NRGBA {
	picture := image.NewNRGBA(image.Rect(0, 0, len(rows[0]), len(rows)))
	for y, row := range rows {
		for x, ink := range row {
			picture.SetNRGBA(x, y, compositeInk[ink])
		}
	}
	return picture
}

func pngOf(t *testing.T, picture image.Image) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

type compositeAssets map[generation.AssetID][]byte

func (a compositeAssets) Resolve(context.Context, generation.OwnerID, generation.Offering, json.RawMessage) (map[string][]generation.InputAsset, error) {
	return nil, nil
}

func (a compositeAssets) Open(_ context.Context, asset generation.InputAsset) (io.ReadCloser, error) {
	data, ok := a[asset.ID]
	if !ok {
		return nil, errors.New("no such asset")
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

type compositeCase struct {
	assets     compositeAssets
	input      string
	maxPixels  int64
	maxBytes   int64
	undeclared bool
	tolerance  int
	sizes      *schema.ImageSizeConstraint
}

func (c compositeCase) compositor() (*imagewire.MaskCompositor, error) {
	if c.input == "" {
		c.input = `{"refs":["first","second"],"mask":"mask"}`
	}
	if c.maxPixels == 0 {
		c.maxPixels = 1 << 20
	}
	if c.tolerance == 0 {
		c.tolerance = 12
	}
	protocol := imagewire.Protocol{MaskComposite: &schema.MaskComposite{BackgroundTolerance: c.tolerance}}
	if c.undeclared {
		protocol.MaskComposite = nil
	}
	protocol.Response.Role = "image"
	return imagewire.NewMaskCompositor(context.Background(), generation.StartRequest{
		Input: json.RawMessage(c.input),
		InputAssets: map[string][]generation.InputAsset{
			"refs": {{ID: "first"}, {ID: "second"}}, "mask": {{ID: "mask"}},
		},
		Offering: generation.Offering{
			Parameters: []generation.Parameter{
				{Name: "refs", Type: "asset-array", Semantic: schema.SemanticReferenceImage, MaxBytes: 1 << 20,
					AlphaFlatten: &schema.AlphaFlatten{BackgroundColor: "#ffffff", MaxPixels: c.maxPixels}},
				{Name: "mask", Type: "asset", Semantic: schema.SemanticMask, MaxBytes: 1 << 20},
				{Name: "size", Type: "text", Semantic: schema.SemanticOutputSize, ImageSize: c.sizes},
			},
			Outputs: []generation.AssetRequirement{{Role: "image", MaxBytes: c.maxBytes}},
		},
	}, protocol, c.assets)
}

func compose(t *testing.T, base, mask, result image.Image) *image.NRGBA {
	t.Helper()
	return composeCase(t, compositeCase{}, base, mask, result)
}

func composeCase(t *testing.T, c compositeCase, base, mask, result image.Image) *image.NRGBA {
	t.Helper()
	c.assets = compositeAssets{"first": pngOf(t, base), "second": pngOf(t, drawn("x")), "mask": pngOf(t, mask)}
	compositor, err := c.compositor()
	if err != nil {
		t.Fatal(err)
	}
	composed, err := compositor.Compose(pngOf(t, result))
	if err != nil {
		t.Fatal(err)
	}
	picture, format, err := image.Decode(bytes.NewReader(composed))
	if err != nil || format != "png" {
		t.Fatalf("composed picture: format %q, %v", format, err)
	}
	if opaque, ok := picture.(*image.RGBA); ok { // the PNG encoder drops an all-opaque alpha channel
		return &image.NRGBA{Pix: opaque.Pix, Stride: opaque.Stride, Rect: opaque.Rect}
	}
	return picture.(*image.NRGBA)
}

func wantPicture(t *testing.T, got, want *image.NRGBA) {
	t.Helper()
	if got.Rect != want.Rect {
		t.Fatalf("size %v, want %v", got.Rect, want.Rect)
	}
	for y := 0; y < want.Rect.Dy(); y++ {
		for x := 0; x < want.Rect.Dx(); x++ {
			if got.NRGBAAt(x, y) != want.NRGBAAt(x, y) {
				t.Errorf("pixel %d,%d = %v, want %v", x, y, got.NRGBAAt(x, y), want.NRGBAAt(x, y))
			}
		}
	}
}

func TestMaskCompositeRules(t *testing.T) {
	for name, c := range map[string]struct{ base, mask, result, want []string }{
		"outside the selection every stored pixel is kept, alpha and hidden colour included": {
			base:   []string{".er.", "rrrr", "oooo"},
			mask:   []string{"####", "#--#", "oooo"},
			result: []string{"xxxx", "xbbx", "xxxx"},
			want:   []string{".er.", "rbbr", "oooo"},
		},
		"backdrop connected to the transparent outside becomes transparent": {
			base:   []string{".....", ".....", "..r..", ".....", "....."},
			mask:   []string{"#####", "#---#", "#---#", "#---#", "#####"},
			result: []string{"wwwww", "wwvww", "wvbww", "wwwww", "wwwww"},
			want:   []string{".....", ".....", "..b..", ".....", "....."},
		},
		"backdrop connected to the edge of a fully selected picture becomes transparent": {
			base:   []string{"....", ".rr.", "...."},
			mask:   []string{"----", "----", "----"},
			result: []string{"wwww", "wbbw", "wwww"},
			want:   []string{"....", ".bb.", "...."},
		},
		"white enclosed by the drawing stays white, a diagonal gap does not leak": {
			base:   []string{".......", ".......", ".......", ".......", ".......", "......."},
			mask:   []string{"-------", "-------", "-------", "-------", "-------", "-------"},
			result: []string{"wwwwwww", "wwbbbww", "wbwwwbw", "wbwwwbw", "wwbbbww", "wwwwwww"},
			want:   []string{".......", "..bbb..", ".bwwwb.", ".bwwwb.", "..bbb..", "......."},
		},
		"a colour past the tolerance is content": {
			base:   []string{"...."},
			mask:   []string{"----"},
			result: []string{"vgvw"},
			want:   []string{".g.."},
		},
		"content painted over with the backdrop opens through the transparent outside, its soft edge too": {
			base:   []string{"......", ".esse.", ".srrs.", ".srrr.", "......"},
			mask:   []string{"######", "------", "------", "------", "######"},
			result: []string{"xxxxxx", "wwwwww", "wwvbww", "wwwbww", "xxxxxx"},
			want:   []string{"......", ".e  e.", ".  b .", ".  b .", "......"},
		},
		"content painted over beside kept content opens, the kept content stays": {
			base:   []string{"rrrr.", "rrrr.", "rrrr."},
			mask:   []string{"#----", "#----", "#----"},
			result: []string{"xwwww", "xbbww", "xwwww"},
			want:   []string{"r   .", "rbb .", "r   ."},
		},
		"white painted over content and enclosed by the drawing stays white": {
			base:   []string{".rrrrr.", ".rrrrr.", ".rrrrr."},
			mask:   []string{"-------", "-------", "-------"},
			result: []string{"wbbbbbw", "wbwvwbw", "wbbbbbw"},
			want:   []string{".bbbbb.", ".bwvwb.", ".bbbbb."},
		},
		"what was white in the reference stays white and does not lead further": {
			base:   []string{".wwr", ".vwr"},
			mask:   []string{"----", "----"},
			result: []string{"wwww", "wwvw"},
			want:   []string{".www", ".wvw"},
		},
		"white content a step short of opaque does not lead further either": {
			base:   []string{".nnrrn", ".nnrrn"},
			mask:   []string{"------", "------"},
			result: []string{"wwwwww", "wwwwww"},
			want:   []string{".wwwww", ".wwwww"},
		},
		"pale content the model left alone stays, although it came back within the tolerance": {
			base:   []string{".ggr", ".ggr"},
			mask:   []string{"----", "----"},
			result: []string{"wvvb", "wvvw"},
			want:   []string{".vvb", ".vvw"},
		},
		"a white veil the model left alone keeps its alpha": {
			base:   []string{".hhr."},
			mask:   []string{"-----"},
			result: []string{"wwwbw"},
			want:   []string{".hhb."},
		},
		"content at the picture's edge opens only through a transparent part": {
			base:   []string{".rrr", ".rrr", ".rrr"},
			mask:   []string{"----", "----", "----"},
			result: []string{"wbww", "wbww", "wbww"},
			want:   []string{".bww", ".bww", ".bww"},
		},
		"backdrop touching only opaque kept pixels is not opened": {
			base:   []string{"rrrr", "r..r", "rrrr"},
			mask:   []string{"####", "#--#", "####"},
			result: []string{"xxxx", "xwwx", "xxxx"},
			want:   []string{"rrrr", "rwwr", "rrrr"},
		},
		"an opaque reference": {
			base:   []string{"rrr", "rwr", "rrr"},
			mask:   []string{"###", "---", "---"},
			result: []string{"xxx", "bwb", "wbw"},
			want:   []string{"rrr", "bwb", "wbw"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			wantPicture(t, compose(t, drawn(c.base...), drawn(c.mask...), drawn(c.result...)), drawn(c.want...))
		})
	}
}

// The fill turns corners in every direction: a winding white path is opened to
// its end, the walls and the white behind them are not.
func TestMaskCompositeFollowsAWindingBackdrop(t *testing.T) {
	result := []string{
		"wbbbbbbb",
		"wwwwwwwb",
		"bbbbbbwb",
		"bwwwwbwb",
		"bwbbwbwb",
		"bwbwwwwb",
		"bwbbbbbb",
		"bwwwbwwb",
		"bbbbbbbb",
	}
	want := []string{
		".bbbbbbb",
		".......b",
		"bbbbbb.b",
		"b....b.b",
		"b.bb.b.b",
		"b.b....b",
		"b.bbbbbb",
		"b...bwwb",
		"bbbbbbbb",
	}
	blank, selected := make([]string, len(want)), make([]string, len(want))
	for index := range want {
		blank[index], selected[index] = "........", "--------"
	}
	wantPicture(t, compose(t, drawn(blank...), drawn(selected...), drawn(result...)), drawn(want...))
}

func TestMaskCompositeKeepsAPalettedReferenceExact(t *testing.T) {
	soft := compositeInk['e']
	base := image.NewPaletted(image.Rect(0, 0, 3, 1), color.Palette{compositeInk['.'], soft, compositeInk['r']})
	base.SetColorIndex(1, 0, 1)
	base.SetColorIndex(2, 0, 2)
	got := compose(t, base, drawn("##-"), drawn("xxb"))
	if got.NRGBAAt(1, 0) != soft || got.NRGBAAt(0, 0).A != 0 || got.NRGBAAt(2, 0) != compositeInk['b'] {
		t.Fatalf("composed %v %v %v", got.NRGBAAt(0, 0), got.NRGBAAt(1, 0), got.NRGBAAt(2, 0))
	}
}

// Only a declared Offering and a request that carries a mask are composed.
func TestMaskCompositeLeavesOtherRequestsAlone(t *testing.T) {
	for name, c := range map[string]compositeCase{
		"no declaration": {undeclared: true},
		"no mask":        {input: `{"refs":["first"]}`},
	} {
		if compositor, err := c.compositor(); compositor != nil || err != nil {
			t.Errorf("%s: compositor %v, error %v", name, compositor, err)
		}
	}
}

func TestMaskCompositeRefusals(t *testing.T) {
	picture := pngOf(t, drawn("rr", ".."))
	mask := pngOf(t, drawn("##", "--"))
	wide := pngOf(t, drawn("rrrr", "...."))
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, drawn("rrr"), nil); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		compositeCase
		result []byte
		reason string
	}{
		"result of another size": {compositeCase{assets: compositeAssets{"first": picture, "mask": mask}}, wide, "size_mismatch"},
		"mask of another size":   {compositeCase{assets: compositeAssets{"first": picture, "mask": wide}}, picture, "size_mismatch"},
		"unreadable result":      {compositeCase{assets: compositeAssets{"first": picture, "mask": mask}}, []byte("not a picture"), "decode_failed"},
		"unreadable reference":   {compositeCase{assets: compositeAssets{"first": []byte("no"), "mask": mask}}, picture, "decode_failed"},
		"missing reference":      {compositeCase{assets: compositeAssets{"mask": mask}}, picture, "input_unreadable"},
		"missing mask":           {compositeCase{assets: compositeAssets{"first": picture}}, picture, "input_unreadable"},
		"result over the pixels": {compositeCase{assets: compositeAssets{"first": picture, "mask": mask}, maxPixels: 4}, wide, "pixel_limit"},
		"reference over them":    {compositeCase{assets: compositeAssets{"first": wide, "mask": wide}, maxPixels: 4}, picture, "pixel_limit"},
		"output over max_bytes":  {compositeCase{assets: compositeAssets{"first": picture, "mask": mask}, maxBytes: 10}, picture, "size_limit"},
		"a JPEG of another size": {compositeCase{assets: compositeAssets{"first": picture, "mask": mask}}, photo.Bytes(), "size_mismatch"},
	} {
		compositor, err := c.compositor()
		if err == nil {
			_, err = compositor.Compose(c.result)
		}
		var refused *imagewire.MaskCompositeError
		if !errors.As(err, &refused) || refused.Reason != c.reason {
			t.Errorf("%s: %v, want reason %s", name, err, c.reason)
		}
	}
}

// A reference the model cannot draw at is asked for at the smallest legal size
// covering it; that answer, and no other size of the shape, is shrunk to it.
func TestMaskCompositeShrinksTheCoveringSize(t *testing.T) {
	base := drawn("..rr", "..rr", "..rr", "..rr")
	compositor, err := compositeCase{
		assets: compositeAssets{"first": pngOf(t, base), "mask": pngOf(t, drawn("#---", "#---", "#---", "####"))},
		sizes:  &schema.ImageSizeConstraint{MinPixels: 60, MaxPixels: 4096, MaxEdge: 64, Multiple: 8, MaxRatio: 3},
	}.compositor()
	if err != nil {
		t.Fatal(err)
	}
	// 8x8 covers 4x4. The backdrop is left at the top, blue is drawn below it.
	answer := drawn("wwwwbbbb", "wwwwbbbb", "bbbbbbbb", "bbbbbbbb", "bbbbbbbb", "bbbbbbbb", "xxxxxxxx", "xxxxxxxx")
	composed, err := compositor.Compose(pngOf(t, answer))
	if err != nil {
		t.Fatal(err)
	}
	picture, err := png.Decode(bytes.NewReader(composed))
	if err != nil {
		t.Fatal(err)
	}
	wantPicture(t, picture.(*image.NRGBA), drawn("..bb", ".bbb", ".bbb", "..rr"))
	_, err = compositor.Compose(pngOf(t, image.NewNRGBA(image.Rect(0, 0, 16, 16))))
	var refused *imagewire.MaskCompositeError
	if !errors.As(err, &refused) || refused.Reason != "size_mismatch" {
		t.Fatalf("a larger size of the shape: %v, want size_mismatch", err)
	}
}

// The pixel bound is read from the header (#1317): this file declares 40000 x
// 40000 pixels and holds none, so decoding it would report a broken file.
func TestMaskCompositeChecksThePixelBoundBeforeDecoding(t *testing.T) {
	huge := pngOf(t, drawn("r"))
	copy(huge[16:24], []byte{0, 0, 0x9c, 0x40, 0, 0, 0x9c, 0x40})
	// DecodeConfig checks the header's CRC.
	binary.BigEndian.PutUint32(huge[29:33], crc32.ChecksumIEEE(huge[12:29]))
	compositor, err := compositeCase{assets: compositeAssets{
		"first": pngOf(t, drawn("r")), "mask": pngOf(t, drawn("-")),
	}}.compositor()
	if err != nil {
		t.Fatal(err)
	}
	_, err = compositor.Compose(huge)
	var refused *imagewire.MaskCompositeError
	if !errors.As(err, &refused) || refused.Reason != "pixel_limit" {
		t.Fatalf("got %v, want pixel_limit", err)
	}
}

// A full-size answer with one large backdrop is composed; the benchmark is the
// time and memory figure for the largest output size GPT Image can be asked for.
func BenchmarkMaskCompositeLargest(b *testing.B) {
	const side = 2880
	encode := func(at func(x, y int) color.NRGBA) []byte {
		picture := image.NewNRGBA(image.Rect(0, 0, side, side))
		for y := 0; y < side; y++ {
			for x := 0; x < side; x++ {
				picture.SetNRGBA(x, y, at(x, y))
			}
		}
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, picture); err != nil {
			b.Fatal(err)
		}
		return encoded.Bytes()
	}
	compositor, err := compositeCase{maxPixels: 20_000_000, assets: compositeAssets{
		"first": encode(func(int, int) color.NRGBA { return color.NRGBA{} }),
		"mask":  encode(func(int, int) color.NRGBA { return color.NRGBA{} }),
	}}.compositor()
	if err != nil {
		b.Fatal(err)
	}
	result := encode(func(x, y int) color.NRGBA {
		if x%7 == 3 && y%5 != 0 {
			return compositeInk['b']
		}
		return compositeInk['w']
	})
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := compositor.Compose(result); err != nil {
			b.Fatal(err)
		}
	}
}

// A covering answer that changed nothing leaves no opaque outline around the
// part: its edge was blended with the backdrop when the model scaled it, so
// shrinking it first would keep that blend as a light opaque line.
func TestMaskCompositeCoveringSizeLeavesNoLightOutline(t *testing.T) {
	t.Parallel()
	const width, height = 2048, 1365
	part, white := compositeInk['r'], compositeInk['w']
	base, flat := image.NewNRGBA(image.Rect(0, 0, width, height)), image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			flat.SetNRGBA(x, y, white)
			if dx, dy := x-1024, y-682; dx*dx+dy*dy < 300*300 {
				base.SetNRGBA(x, y, part)
				flat.SetNRGBA(x, y, part)
			}
		}
	}
	answer := image.NewNRGBA(image.Rect(0, 0, 2064, 1376))
	xdraw.BiLinear.Scale(answer, answer.Rect, flat, flat.Rect, xdraw.Src, nil)
	compositor, err := compositeCase{
		maxPixels: 20_000_000,
		assets:    compositeAssets{"first": pngOf(t, base), "mask": pngOf(t, image.NewNRGBA(base.Rect))},
		sizes:     &schema.ImageSizeConstraint{MinPixels: 655360, MaxPixels: 8294400, MaxEdge: 3840, Multiple: 16, MaxRatio: 3},
	}.compositor()
	if err != nil {
		t.Fatal(err)
	}
	composed, err := compositor.Compose(pngOf(t, answer))
	if err != nil {
		t.Fatal(err)
	}
	picture, err := png.Decode(bytes.NewReader(composed))
	if err != nil {
		t.Fatal(err)
	}
	outline, holes := 0, 0
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			got := picture.(*image.NRGBA).NRGBAAt(x, y)
			if base.NRGBAAt(x, y).A != 0 {
				if got.A != 255 {
					holes++
				}
			} else if got.A == 255 {
				outline++
			}
		}
	}
	if outline > 0 || holes > 0 {
		t.Fatalf("%d transparent pixels became opaque, %d pixels of the part became transparent", outline, holes)
	}
}

// Backdrop outside the selection must not bleed into its edge when a covering
// answer is shrunk: an all-backdrop answer gives the transparent board back.
func TestMaskCompositeCoveringSizeLeavesNoLineAlongTheSelection(t *testing.T) {
	t.Parallel()
	const width, height = 2048, 878
	mask := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if x < 512 || x >= 1536 || y < 219 || y >= 658 {
				mask.SetNRGBA(x, y, compositeInk['#'])
			}
		}
	}
	answer := image.NewNRGBA(image.Rect(0, 0, 2128, 912))
	draw.Draw(answer, answer.Rect, image.White, image.Point{}, draw.Src)
	compositor, err := compositeCase{
		maxPixels: 20_000_000,
		assets:    compositeAssets{"first": pngOf(t, image.NewNRGBA(mask.Rect)), "mask": pngOf(t, mask)},
		sizes:     &schema.ImageSizeConstraint{MinPixels: 655360, MaxPixels: 8294400, MaxEdge: 3840, Multiple: 16, MaxRatio: 3},
	}.compositor()
	if err != nil {
		t.Fatal(err)
	}
	composed, err := compositor.Compose(pngOf(t, answer))
	if err != nil {
		t.Fatal(err)
	}
	picture, err := png.Decode(bytes.NewReader(composed))
	if err != nil {
		t.Fatal(err)
	}
	left := 0
	for index, value := range picture.(*image.NRGBA).Pix {
		if index%4 == 3 && value != 0 {
			left++
		}
	}
	if left > 0 {
		t.Fatalf("%d pixels of the backdrop stayed visible", left)
	}
}
