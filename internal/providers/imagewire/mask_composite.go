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
// Covering): shrinking it to the reference does not distort it.
func (c *MaskCompositor) Compose(result []byte) ([]byte, error) {
	picture, err := c.decode(result)
	if err != nil {
		return nil, err
	}
	if picture.Rect != c.base.Rect {
		if picture.Rect.Size() != c.covering {
			return nil, sizeMismatch("result", picture, c.base)
		}
		picture = shrink(picture, c.base.Rect)
	}
	for index, kept := range c.kept {
		if kept {
			copy(picture.Pix[4*index:4*index+4], c.base.Pix[4*index:4*index+4])
		}
	}
	c.restoreTransparency(picture)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		return nil, &MaskCompositeError{"encode_failed", err}
	}
	if c.maxBytes > 0 && int64(encoded.Len()) > c.maxBytes {
		return nil, &MaskCompositeError{"size_limit", fmt.Errorf("composed picture is %d bytes, over the %d-byte limit", encoded.Len(), c.maxBytes)}
	}
	return encoded.Bytes(), nil
}

// restoreTransparency makes the backdrop transparent again: a redrawn pixel
// whose reference pixel is fully transparent and whose colour is still the
// backdrop's, when such pixels connect it (by its four sides) to the
// transparent area outside the selection or to the picture's edge. New white
// content that is enclosed by the drawing is therefore kept.
//
// The fill works on row runs with an explicit stack and marks a pixel by
// writing the transparent reference pixel over it (backdrop refuses alpha 0),
// so it is linear in the pixels and needs no second bitmap.
func (c *MaskCompositor) restoreTransparency(picture *image.NRGBA) {
	width, height := picture.Rect.Dx(), picture.Rect.Dy()
	var stack []int32
	outside := func(index int) bool { return c.kept[index] && c.base.Pix[4*index+3] == 0 }
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			index := y*width + x
			if !c.backdrop(picture, index) {
				continue
			}
			if x == 0 || y == 0 || x == width-1 || y == height-1 ||
				outside(index-1) || outside(index+1) || outside(index-width) || outside(index+width) {
				stack = append(stack, int32(index))
			}
			for len(stack) > 0 {
				seed := int(stack[len(stack)-1])
				stack = stack[:len(stack)-1]
				if !c.backdrop(picture, seed) {
					continue
				}
				row := seed - seed%width
				left, right := seed, seed
				for left > row && c.backdrop(picture, left-1) {
					left--
				}
				for right < row+width-1 && c.backdrop(picture, right+1) {
					right++
				}
				copy(picture.Pix[4*left:4*right+4], c.base.Pix[4*left:4*right+4])
				for _, offset := range [2]int{-width, width} {
					if row+offset < 0 || row+offset >= width*height {
						continue
					}
					inRun := false
					for next := left + offset; next <= right+offset; next++ {
						if !c.backdrop(picture, next) {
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

// backdrop reports a redrawn pixel that is transparent in the reference and
// still shows the colour the reference was flattened over.
func (c *MaskCompositor) backdrop(picture *image.NRGBA, index int) bool {
	if c.kept[index] || c.base.Pix[4*index+3] != 0 {
		return false
	}
	pixel := picture.Pix[4*index : 4*index+4]
	return pixel[3] != 0 && c.near(pixel[0], c.background.R) && c.near(pixel[1], c.background.G) && c.near(pixel[2], c.background.B)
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
