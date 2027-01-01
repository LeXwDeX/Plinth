package bailiancompatv1

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// maskedEdit is an edit whose second reference is the mask of the first and
// whose prompt says so (#1483): white is redrawn, black is kept.
type maskedEdit struct{ source, mask image.Image }

// readMaskedEdit recognises such an edit, as one real sample was followed
// (2026-12-31, not committed). The real service checks nothing: with a mask of
// another size, with alpha or with other colours, or a prompt that does not
// name it, it answers 200 as for any two references, so this returns nil.
func readMaskedEdit(request *generationRequest) *maskedEdit {
	if prompt := strings.ToLower(request.prompt); !strings.Contains(prompt, "蒙版") && !strings.Contains(prompt, "mask") {
		return nil
	}
	var values []string
	if json.Unmarshal(request.fields["image"], &values) != nil || len(values) < 2 {
		return nil
	}
	source, mask := decodeDataURI(values[0]), decodeDataURI(values[1])
	if source == nil || mask == nil || source.Bounds().Size() != mask.Bounds().Size() || !blackAndWhite(mask) {
		return nil
	}
	return &maskedEdit{source: source, mask: mask}
}

func decodeDataURI(value string) image.Image {
	_, encoded, _ := strings.Cut(value, ";base64,")
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil
	}
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return picture
}

// blackAndWhite reports whether a picture is opaque and holds black and white
// and nothing else.
func blackAndWhite(picture image.Image) bool {
	bounds := picture.Bounds()
	black, white := false, false
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			switch red, green, blue, alpha := picture.At(x, y).RGBA(); {
			case alpha != 0xffff || red != green || green != blue || red != 0 && red != 0xffff:
				return false
			case red == 0:
				black = true
			default:
				white = true
			}
		}
	}
	return black && white
}

// draw answers the first picture at the output size: the white area is painted
// with a gradient, and everything else comes back redrawn, at most 2 of 255
// away per channel, as the real model changes it a little. Both are constructed.
func (edit *maskedEdit) draw(width, height, variant int) ([]byte, error) {
	bounds := image.Rect(0, 0, width, height)
	out, mask := image.NewRGBA(bounds), image.NewRGBA(bounds)
	xdraw.ApproxBiLinear.Scale(out, bounds, edit.source, edit.source.Bounds(), xdraw.Src, nil)
	xdraw.NearestNeighbor.Scale(mask, bounds, edit.mask, edit.mask.Bounds(), xdraw.Src, nil)
	for y := range height {
		for x := range width {
			if mask.RGBAAt(x, y).R != 0 {
				out.SetRGBA(x, y, color.RGBA{R: 220, G: uint8(60 + (x+y+40*variant)%120), B: 40, A: 255})
				continue
			}
			pixel := out.RGBAAt(x, y)
			drift := func(value uint8) uint8 {
				if value >= 128 {
					return value - uint8(1+(x+y)%2)
				}
				return value + uint8(1+(x+y)%2)
			}
			out.SetRGBA(x, y, color.RGBA{R: drift(pixel.R), G: drift(pixel.G), B: drift(pixel.B), A: 255})
		}
	}
	var encoded bytes.Buffer
	err := png.Encode(&encoded, out)
	return encoded.Bytes(), err
}

// picture draws the answer of a spec: a masked edit when it is one.
func (edit *maskedEdit) picture(spec fakeupstream.PictureSpec, weight fakeupstream.PictureWeight) (fakeupstream.File, error) {
	if edit == nil {
		return fakeupstream.WeightedPicture(spec, weight)
	}
	data, err := edit.draw(spec.Width, spec.Height, spec.Variant)
	if err != nil {
		return fakeupstream.File{}, err
	}
	file := fakeupstream.MarkFile(fakeupstream.File{MediaType: "image/png", Data: data}, spec.Mark)
	if weight.Bytes > len(file.Data) {
		file = fakeupstream.PadFileWith(file, weight.Bytes, weight.Filler)
	}
	return file, nil
}
