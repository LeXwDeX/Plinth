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

	xdraw "golang.org/x/image/draw"

	"github.com/LeXwDeX/Plinth/internal/assets/imagefit"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// maskKeptAlpha is the mask alpha from which a pixel is kept; below it the
// pixel is redrawn. The canvas export and the selection preview split there too.
const maskKeptAlpha = 128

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
	covering   image.Point // the legal output size asked for a base whose own size is not legal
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
	data, err := readAsset(ctx, resolver, asset, parameter)
	if err != nil {
		return nil, &MaskCompositeError{"input_unreadable", err}
	}
	if compositor.base, err = compositor.decode(data); err != nil {
		return nil, err
	}
	if data, err = readAsset(ctx, resolver, maskAsset, maskParameter); err != nil {
		return nil, &MaskCompositeError{"input_unreadable", err}
	}
	for _, output := range request.Offering.Parameters {
		if output.Semantic == schema.SemanticOutputSize && output.ImageSize != nil {
			if width, height, ok := output.ImageSize.Covering(int64(compositor.base.Rect.Dx()), int64(compositor.base.Rect.Dy())); ok {
				compositor.covering = image.Pt(int(width), int(height))
			}
		}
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
// size covering a reference the model cannot draw at (ImageSizeConstraint
// Covering): shrinking it to the reference does not distort it. Its backdrop is
// made transparent before it is shrunk: afterwards the edge of the drawing is
// blended with the backdrop and would stay as a light opaque outline.
func (c *MaskCompositor) Compose(result []byte) ([]byte, error) {
	picture, err := c.decode(result)
	if err != nil {
		return nil, err
	}
	shrunk := picture.Rect != c.base.Rect
	if shrunk && picture.Rect.Size() != c.covering {
		return nil, sizeMismatch("result", picture, c.base)
	}
	c.restoreTransparency(picture)
	if shrunk {
		picture = shrink(picture, c.base.Rect)
	}
	for index, kept := range c.kept {
		pixel, stored := picture.Pix[4*index:4*index+4], c.base.Pix[4*index:4*index+4]
		switch {
		case kept || pixel[3] == 0 && stored[3] == 0:
			copy(pixel, stored)
		case shrunk && stored[3] != 0:
			// Only what was fully transparent opens; the rest is as drawn, on the backdrop.
			c.flatten(pixel)
		}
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
	fillClosed  = iota // the reference is not fully transparent here
	fillOpen           // redrawn, transparent in the reference
	fillOutside        // kept, transparent in the reference
)

// restoreTransparency makes the backdrop transparent again: a redrawn pixel
// whose reference pixel is fully transparent and whose colour is still the
// backdrop's, when such pixels connect it (by its four sides) to the
// transparent area outside the selection or to the picture's edge. New white
// content that is enclosed by the drawing is therefore kept. A picture of the
// covering size reads the reference pixel under each pixel's centre. The
// backdrop outside the selection is cleared too: shrinking such a picture
// blends it into the selection's edge, which would keep a light line.
//
// The fill works on row runs with an explicit stack and marks a pixel by
// clearing it (backdrop refuses alpha 0), so it is linear in the pixels.
func (c *MaskCompositor) restoreTransparency(picture *image.NRGBA) {
	width, height := picture.Rect.Dx(), picture.Rect.Dy()
	cells := c.fillCells(width, height)
	coloured := func(index int) bool {
		pixel := picture.Pix[4*index : 4*index+4]
		return pixel[3] != 0 &&
			c.near(pixel[0], c.background.R) && c.near(pixel[1], c.background.G) && c.near(pixel[2], c.background.B)
	}
	backdrop := func(index int) bool { return cells[index] == fillOpen && coloured(index) }
	var stack []int32
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			index := y*width + x
			if cells[index] == fillOutside && coloured(index) {
				clear(picture.Pix[4*index : 4*index+4])
			}
			if !backdrop(index) {
				continue
			}
			if x == 0 || y == 0 || x == width-1 || y == height-1 ||
				cells[index-1] == fillOutside || cells[index+1] == fillOutside ||
				cells[index-width] == fillOutside || cells[index+width] == fillOutside {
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
}

// fillCells classifies the pixels of a width×height result for the fill.
func (c *MaskCompositor) fillCells(width, height int) []uint8 {
	baseWidth, baseHeight := c.base.Rect.Dx(), c.base.Rect.Dy()
	cells := make([]uint8, width*height)
	for y := 0; y < height; y++ {
		row := (2*y + 1) * baseHeight / (2 * height) * baseWidth
		for x := 0; x < width; x++ {
			under := row + (2*x+1)*baseWidth/(2*width)
			switch {
			case c.base.Pix[4*under+3] != 0:
			case c.kept[under]:
				cells[y*width+x] = fillOutside
			default:
				cells[y*width+x] = fillOpen
			}
		}
	}
	return cells
}

// flatten lays a pixel over the backdrop colour.
func (c *MaskCompositor) flatten(pixel []uint8) {
	alpha := int(pixel[3])
	for channel, under := range [3]uint8{c.background.R, c.background.G, c.background.B} {
		pixel[channel] = uint8((int(pixel[channel])*alpha + int(under)*(255-alpha) + 127) / 255)
	}
	pixel[3] = 255
}

func (c *MaskCompositor) near(value, background uint8) bool {
	difference := int(value) - int(background)
	return difference <= c.tolerance && -difference <= c.tolerance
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

// shrink scales a covering result to the reference's size. The two differ by a
// few pixels as a rule, where the cheap sampler is enough; a board far below the
// model's smallest size needs one that averages, which costs little there.
func shrink(picture *image.NRGBA, bounds image.Rectangle) *image.NRGBA {
	var scaler xdraw.Interpolator = xdraw.ApproxBiLinear
	if picture.Rect.Dx() > 2*bounds.Dx() {
		scaler = xdraw.BiLinear
	}
	out := image.NewRGBA(bounds)
	scaler.Scale(out, bounds, picture, picture.Rect, xdraw.Src, nil)
	return exactNRGBA(out)
}

func sizeMismatch(name string, picture, base *image.NRGBA) error {
	return &MaskCompositeError{"size_mismatch", fmt.Errorf("%s is %dx%d, the reference picture is %dx%d",
		name, picture.Rect.Dx(), picture.Rect.Dy(), base.Rect.Dx(), base.Rect.Dy())}
}
