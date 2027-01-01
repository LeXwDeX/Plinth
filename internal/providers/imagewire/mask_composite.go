package imagewire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"slices"

	xdraw "golang.org/x/image/draw"

	"github.com/LeXwDeX/Plinth/internal/assets/imagefit"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// maskKeptAlpha is the mask alpha from which a pixel is kept; below it the
// pixel is redrawn. The canvas export and the selection preview split there too.
const maskKeptAlpha = 128

// opaqueAlpha is the reference alpha from which content counts as opaque for
// the fill: background removal leaves the inside of a subject a step or two
// short of 255, and white content must not pass for a faint edge there.
const opaqueAlpha = 250

// Where the reference holds content, the backdrop fill spreads through colours
// within a paintedShare-th of the declared tolerance only: the backdrop itself
// is within 2 of 255, while a garment recoloured to white is a few steps off,
// and at the full tolerance the fill would run through all of it. The full
// tolerance is still needed for the halo beside a new outline (#1349); it opens
// up to haloWidth pixels from what the fill opened.
const (
	paintedShare = 3
	haloWidth    = 4
)

// MaskCompositeError says why a masked result was left as the upstream
// answered it. Reason is a fixed word for the server log.
type MaskCompositeError struct {
	Reason string
	Err    error
}

func (e *MaskCompositeError) Error() string { return e.Reason + ": " + e.Err.Error() }
func (e *MaskCompositeError) Unwrap() error { return e.Err }

// MaskCompositor composes the results of one masked edit back onto the first
// reference picture (schema.MaskComposite, #1107). It holds the reference as
// stored, before alpha_flatten, so what the mask keeps is exact.
type MaskCompositor struct {
	base       *image.NRGBA
	kept       []bool // row-major, the size of base
	background color.RGBA
	tolerance  int
	maxPixels  int64
	maxBytes   int64
	covering   image.Point // the legal output size asked for the base: its own, or the one scaled to it
}

// SendsMask reports whether the results of this request are composed: the
// Offering declares mask_composite and the request sends a mask. It reads no
// picture.
func SendsMask(request generation.StartRequest, protocol Protocol) bool {
	var input map[string]any
	if protocol.MaskComposite == nil || json.Unmarshal(request.Input, &input) != nil {
		return false
	}
	_, _, masked := sentPicture(request, input, schema.SemanticMask)
	return masked
}

// NewMaskCompositor reads the reference and the mask of a masked edit. It
// returns nil without an error when the Offering declares no mask_composite or
// the request sends no mask: the results then stay as answered.
func NewMaskCompositor(ctx context.Context, request generation.StartRequest, protocol Protocol, resolver generation.InputAssetResolver) (*MaskCompositor, error) {
	if protocol.MaskComposite == nil {
		return nil, nil
	}
	var input map[string]any
	if err := json.Unmarshal(request.Input, &input); err != nil {
		return nil, &MaskCompositeError{"input_unreadable", err}
	}
	maskParameter, maskAsset, masked := sentPicture(request, input, schema.SemanticMask)
	if !masked {
		return nil, nil
	}
	parameter, asset, ok := sentPicture(request, input, schema.SemanticReferenceImage)
	if !ok || parameter.AlphaFlatten == nil || resolver == nil {
		return nil, &MaskCompositeError{"input_unreadable", errors.New("no flattened reference picture")}
	}
	background, err := imagefit.ParseHexColor(parameter.AlphaFlatten.BackgroundColor)
	if err != nil {
		return nil, &MaskCompositeError{"declaration_invalid", err}
	}
	compositor := &MaskCompositor{
		background: background,
		tolerance:  protocol.MaskComposite.BackgroundTolerance,
		maxPixels:  parameter.AlphaFlatten.MaxPixels,
	}
	for _, output := range request.Offering.Outputs {
		if output.Role == protocol.Response.Role && output.Variant == "" {
			compositor.maxBytes = output.MaxBytes
		}
	}
	data, err := readAsset(ctx, resolver, asset, storedLimit(request.Offering, parameter, input, 0))
	if err != nil {
		return nil, &MaskCompositeError{"input_unreadable", err}
	}
	if compositor.base, err = compositor.decode(data); err != nil {
		return nil, err
	}
	if data, err = readAsset(ctx, resolver, maskAsset, maskParameter); err != nil {
		return nil, &MaskCompositeError{"input_unreadable", err}
	}
	if width, height, ok := maskedOutputSize(request.Offering, compositor.base.Rect.Size()); ok {
		compositor.covering = image.Pt(width, height)
	}
	mask, err := compositor.decode(data)
	if err != nil {
		return nil, err
	}
	if mask.Rect != compositor.base.Rect {
		return nil, sizeMismatch("mask", mask, compositor.base)
	}
	compositor.kept = make([]bool, len(mask.Pix)/4)
	for index := range compositor.kept {
		compositor.kept[index] = mask.Pix[4*index+3] >= maskKeptAlpha
	}
	return compositor, nil
}

// sentPicture is the first picture of the parameter with this semantic, when
// the request sends it.
func sentPicture(request generation.StartRequest, input map[string]any, semantic schema.ParameterSemantic) (generation.Parameter, generation.InputAsset, bool) {
	for _, p := range request.Offering.Parameters {
		if p.Semantic != semantic || (p.Type != "asset" && p.Type != "asset-array") {
			continue
		}
		assets := request.InputAssets[p.Name]
		if _, exists := input[p.Name]; exists && len(assets) > 0 && !generation.ParameterOmitted(p, input) {
			return p, assets[0], true
		}
	}
	return generation.Parameter{}, generation.InputAsset{}, false
}

// Compose returns the PNG of one upstream result composed onto the reference.
// A result it cannot compose (another size, unreadable, over the pixel bound or
// the output's max_bytes) is refused. The one size that is scaled is the legal
// size asked for a reference the model cannot draw at (schema.MaskedOutputSize):
// scaling it to the reference does not distort it. Its backdrop is made
// transparent before it is scaled: afterwards the edge of the drawing is
// blended with the backdrop and would stay as a light opaque outline. The soft
// edges themselves are handled in mask_composite_edges.go (#1339, #1352).
func (c *MaskCompositor) Compose(result []byte) ([]byte, error) {
	picture, err := c.decode(result)
	if err != nil {
		return nil, err
	}
	resized := picture.Rect != c.base.Rect
	if resized && picture.Rect.Size() != c.covering {
		return nil, sizeMismatch("result", picture, c.base)
	}
	answered := &image.NRGBA{Pix: slices.Clone(picture.Pix), Stride: picture.Stride, Rect: picture.Rect}
	c.softenEdges(picture, c.restoreTransparency(picture))
	var solid []bool
	if resized {
		solid = c.solidContent(picture)
		picture, answered = scale(picture, c.base.Rect), scale(answered, c.base.Rect)
	}
	untouched := c.untouchedEdges(picture, answered)
	for index, kept := range c.kept {
		pixel, stored := picture.Pix[4*index:4*index+4], c.base.Pix[4*index:4*index+4]
		switch {
		case kept || pixel[3] == 0 && stored[3] < opaqueAlpha && c.blank(stored):
			copy(pixel, stored)
		case resized && solid[index]:
			pixel[3] = 255 // its own colour: laid on the backdrop it would be a light line
		}
	}
	for _, index := range untouched {
		copy(picture.Pix[4*index:4*index+4], c.base.Pix[4*index:4*index+4])
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		return nil, &MaskCompositeError{"encode_failed", err}
	}
	if c.maxBytes > 0 && int64(encoded.Len()) > c.maxBytes {
		return nil, &MaskCompositeError{"size_limit", fmt.Errorf("composed picture is %d bytes, over the %d-byte limit", encoded.Len(), c.maxBytes)}
	}
	return encoded.Bytes(), nil
}

// What a pixel of the result is to the backdrop fill, by its reference pixel.
const (
	fillClosed  = iota // opaque in the reference, and the backdrop's own colour or left as it was: it stays
	fillOpen           // redrawn, transparent in the reference
	fillFaint          // redrawn, too faint in the reference to show on the backdrop: Compose writes it back
	fillPainted        // redrawn, the reference holds content here
	fillOutside        // kept and transparent in the reference, or opened by the fill
	fillKept           // kept, the reference holds content here
)

// restoreTransparency makes the backdrop transparent again: a redrawn pixel
// whose colour is the backdrop's although its reference pixel was transparent or
// held content (the model removed or shrank it, #1349), when such pixels connect
// it (by its four sides) to the transparent area outside the selection or to a
// transparent part of the picture's edge. White that is enclosed by the drawing
// is therefore kept, and so is all of it on a reference without transparency.
// Over content the fill is stricter about the colour, see paintedShare. A
// picture of the covering size reads the reference pixel under each pixel's
// centre. The backdrop outside the selection is cleared too: shrinking such a
// picture blends it into the selection's edge, which would keep a light line.
//
// The fill works on row runs with an explicit stack and marks a pixel by
// clearing it (backdrop refuses alpha 0), so it is linear in the pixels.
// It returns the cells for softenEdges, with what it opened as fillOutside.
func (c *MaskCompositor) restoreTransparency(picture *image.NRGBA) []uint8 {
	width, height := picture.Rect.Dx(), picture.Rect.Dy()
	cells := c.fillCells(picture)
	coloured := func(index, tolerance int) bool {
		pixel := picture.Pix[4*index : 4*index+4]
		return pixel[3] != 0 && within(pixel[0], c.background.R, tolerance) &&
			within(pixel[1], c.background.G, tolerance) && within(pixel[2], c.background.B, tolerance)
	}
	backdrop := func(index int) bool {
		switch cells[index] {
		case fillOpen, fillFaint:
			return coloured(index, c.tolerance)
		case fillPainted:
			return coloured(index, c.tolerance/paintedShare)
		}
		return false
	}
	var stack []int32
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			index := y*width + x
			if (cells[index] == fillOutside || cells[index] == fillKept) && coloured(index, c.tolerance) {
				clear(picture.Pix[4*index : 4*index+4])
			}
			if !backdrop(index) {
				continue
			}
			edge := x == 0 || y == 0 || x == width-1 || y == height-1
			if edge && cells[index] == fillOpen ||
				x > 0 && cells[index-1] == fillOutside || x < width-1 && cells[index+1] == fillOutside ||
				y > 0 && cells[index-width] == fillOutside || y < height-1 && cells[index+width] == fillOutside {
				stack = append(stack, int32(index))
			}
			for len(stack) > 0 {
				seed := int(stack[len(stack)-1])
				stack = stack[:len(stack)-1]
				if !backdrop(seed) {
					continue
				}
				row := seed - seed%width
				left, right := seed, seed
				for left > row && backdrop(left-1) {
					left--
				}
				for right < row+width-1 && backdrop(right+1) {
					right++
				}
				clear(picture.Pix[4*left : 4*right+4])
				for index := left; index <= right; index++ {
					cells[index] = fillOutside
				}
				for _, offset := range [2]int{-width, width} {
					if row+offset < 0 || row+offset >= width*height {
						continue
					}
					inRun := false
					for next := left + offset; next <= right+offset; next++ {
						if !backdrop(next) {
							inRun = false
						} else if !inRun {
							inRun = true
							stack = append(stack, int32(next))
						}
					}
				}
			}
		}
	}

	halo := func(index int) bool {
		return (cells[index] == fillOpen || cells[index] == fillFaint || cells[index] == fillPainted) && coloured(index, c.tolerance)
	}
	beside := func(index int) []int {
		sides := make([]int, 0, 4)
		if index%width > 0 {
			sides = append(sides, index-1)
		}
		if index%width < width-1 {
			sides = append(sides, index+1)
		}
		if index >= width {
			sides = append(sides, index-width)
		}
		if index < width*(height-1) {
			sides = append(sides, index+width)
		}
		return sides
	}
	var rim []int
	for index := range cells {
		if halo(index) && slices.ContainsFunc(beside(index), func(side int) bool { return cells[side] == fillOutside }) {
			rim = append(rim, index)
		}
	}
	open := func(index int) {
		cells[index] = fillOutside
		clear(picture.Pix[4*index : 4*index+4])
	}
	for _, index := range rim {
		open(index)
	}
	for step := 1; step < haloWidth; step++ {
		var next []int
		for _, index := range rim {
			for _, side := range beside(index) {
				if halo(side) {
					open(side)
					next = append(next, side)
				}
			}
		}
		rim = next
	}
	return cells
}

// fillCells classifies the pixels of a result for the fill. Pale content the
// model left alone comes back a few steps off, which can bring it within the
// tolerance of the backdrop: that is no removal, so it does not open.
func (c *MaskCompositor) fillCells(picture *image.NRGBA) []uint8 {
	width, height := picture.Rect.Dx(), picture.Rect.Dy()
	baseWidth, baseHeight := c.base.Rect.Dx(), c.base.Rect.Dy()
	cells := make([]uint8, width*height)
	for y := 0; y < height; y++ {
		row := (2*y + 1) * baseHeight / (2 * height) * baseWidth
		for x := 0; x < width; x++ {
			under := row + (2*x+1)*baseWidth/(2*width)
			stored, answered := c.base.Pix[4*under:4*under+4], picture.Pix[4*(y*width+x):4*(y*width+x)+4]
			switch {
			case stored[3] == 0 && c.kept[under]:
				cells[y*width+x] = fillOutside
			case stored[3] == 0:
				cells[y*width+x] = fillOpen
			case stored[3] >= opaqueAlpha && (c.blank(stored) ||
				c.near(answered[0], stored[0]) && c.near(answered[1], stored[1]) && c.near(answered[2], stored[2])):
			case c.kept[under]:
				cells[y*width+x] = fillKept
			case c.blank(stored):
				cells[y*width+x] = fillFaint
			default:
				cells[y*width+x] = fillPainted
			}
		}
	}
	return cells
}

// solidContent says which reference pixels stay opaque when a filled covering
// picture is shrunk, although shrinking makes its edges soft: content of the
// reference that still has a pixel at its centre. Beside content the fill
// opened, the edge is that of a new drawing and stays soft, as it does on what
// was transparent. What is half-transparent in the reference counts as
// transparent here: it opens around a part the model left alone too, whose own
// edge has to stay opaque, and a drawing over a veil gets a soft one.
func (c *MaskCompositor) solidContent(picture *image.NRGBA) []bool {
	width, height := picture.Rect.Dx(), picture.Rect.Dy()
	baseWidth, baseHeight := c.base.Rect.Dx(), c.base.Rect.Dy()
	solid, opened := make([]bool, len(c.kept)), make([]bool, len(c.kept))
	for y := 0; y < baseHeight; y++ {
		row := (2*y + 1) * height / (2 * baseHeight) * width
		for x := 0; x < baseWidth; x++ {
			index := y*baseWidth + x
			if !c.kept[index] && c.base.Pix[4*index+3] >= opaqueAlpha {
				solid[index] = picture.Pix[4*(row+(2*x+1)*width/(2*baseWidth))+3] != 0
				opened[index] = !solid[index]
			}
		}
	}
	for index, open := range opened {
		if !open {
			continue
		}
		x, y := index%baseWidth, index/baseWidth
		for besideY := max(y-1, 0); besideY <= min(y+1, baseHeight-1); besideY++ {
			for besideX := max(x-1, 0); besideX <= min(x+1, baseWidth-1); besideX++ {
				solid[besideY*baseWidth+besideX] = false
			}
		}
	}
	return solid
}

// blank reports a reference pixel that is the backdrop's colour once laid on it,
// as the upstream saw it: a transparent one, a faint edge, or white itself.
func (c *MaskCompositor) blank(stored []uint8) bool {
	seen := c.onBackdrop(stored)
	return c.near(seen[0], c.background.R) && c.near(seen[1], c.background.G) && c.near(seen[2], c.background.B)
}

// onBackdrop is the colour of a pixel once laid on the backdrop.
func (c *MaskCompositor) onBackdrop(pixel []uint8) [3]uint8 {
	alpha := int(pixel[3])
	over := func(value, under uint8) uint8 {
		return uint8((int(value)*alpha + int(under)*(255-alpha) + 127) / 255)
	}
	return [3]uint8{over(pixel[0], c.background.R), over(pixel[1], c.background.G), over(pixel[2], c.background.B)}
}

func (c *MaskCompositor) near(value, background uint8) bool {
	return within(value, background, c.tolerance)
}

func within(value, background uint8, tolerance int) bool {
	difference := int(value) - int(background)
	return difference <= tolerance && -difference <= tolerance
}

// decode reads a picture whose header is within the pixel bound (#1317) into
// tightly packed 8-bit NRGBA at the origin.
func (c *MaskCompositor) decode(data []byte) (*image.NRGBA, error) {
	if _, err := imageinspect.Config(data, imageinspect.Limits{MaxPixels: c.maxPixels}); err != nil {
		reason := "decode_failed"
		if errors.Is(err, imageinspect.ErrTooLarge) {
			reason = "pixel_limit"
		}
		return nil, &MaskCompositeError{reason, err}
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, &MaskCompositeError{"decode_failed", err}
	}
	return exactNRGBA(decoded), nil
}

// exactNRGBA converts a decoded picture without the premultiplied round trip
// of draw.Draw, which shifts the colour of half-transparent pixels and drops
// the colour under fully transparent ones: kept pixels have to stay equal. A
// 16-bit picture keeps its high bytes.
func exactNRGBA(decoded image.Image) *image.NRGBA {
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if source, ok := decoded.(*image.NRGBA); ok && bounds.Min == (image.Point{}) && source.Stride == 4*width {
		return source
	}
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	if source, ok := decoded.(interface{ Opaque() bool }); ok && source.Opaque() {
		draw.Draw(out, out.Rect, decoded, bounds.Min, draw.Src) // exact without alpha
		return out
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			pixel := decoded.At(bounds.Min.X+x, bounds.Min.Y+y)
			if deep, ok := pixel.(color.NRGBA64); ok {
				pixel = color.NRGBA{R: uint8(deep.R >> 8), G: uint8(deep.G >> 8), B: uint8(deep.B >> 8), A: uint8(deep.A >> 8)}
			}
			out.SetNRGBA(x, y, color.NRGBAModel.Convert(pixel).(color.NRGBA))
		}
	}
	return out
}

// scale brings a result of the size asked for to the reference's size. The two
// differ by a few pixels as a rule, where the cheap sampler is enough; a board
// far below the model's smallest size needs one that averages, which costs little
// there, and one above its largest size a sharper one (#1483).
func scale(picture *image.NRGBA, bounds image.Rectangle) *image.NRGBA {
	var scaler xdraw.Interpolator = xdraw.ApproxBiLinear
	switch {
	case picture.Rect.Dx() > 2*bounds.Dx():
		scaler = xdraw.BiLinear
	case picture.Rect.Dx() < bounds.Dx():
		scaler = xdraw.CatmullRom
	}
	out := image.NewRGBA(bounds)
	scaler.Scale(out, bounds, picture, picture.Rect, xdraw.Src, nil)
	return exactNRGBA(out)
}

func sizeMismatch(name string, picture, base *image.NRGBA) error {
	return &MaskCompositeError{"size_mismatch", fmt.Errorf("%s is %dx%d, the reference picture is %dx%d",
		name, picture.Rect.Dx(), picture.Rect.Dy(), base.Rect.Dx(), base.Rect.Dy())}
}
