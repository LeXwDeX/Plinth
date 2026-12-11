package modelimport

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// A texture whose header reads but whose pixel data is damaged (a PNG with a
// truncated IDAT, a JPEG cut off inside a scan) must not fail the whole import
// (#1070): the person asked for a model, and a flat colour is what a texture
// that cannot be read leaves, exactly as for a header that cannot be read. Both
// routes (GLB/glTF and FBX) call textureDecodes once per unique embedded image
// after the header check and keep the image only when it says so.

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// textureDecodes decodes the pixels of an embedded PNG or JPEG whose header
// (config, format) already read, and reports whether they decode to the size the
// header declared. The decode is metered like the product check's own (two units
// per pixel, against the Schema's max_work) and bounded by the profile's pixel
// ceilings, which apply before any pixel is allocated. An image over a ceiling,
// or one the meter cannot afford, is not judged here: it is kept, and the
// product check refuses it with its own reason (limit_texture, limit_work) as it
// always has, so this step only turns failures into notices and never adds a
// refusal. The only error is a canceled context.
func (m *meter) textureDecodes(data []byte, config image.Config, format string, limits modelinput.Limits) (bool, error) {
	if err := m.ctx.Err(); err != nil {
		return false, err
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width) > limits.MaxImagePixels/int64(config.Height) {
		return true, nil
	}
	pixels := int64(config.Width) * int64(config.Height)
	if pixels > limits.MaxTotalImagePixels-m.imagePixels || 2*pixels > m.imageLeft {
		return true, nil
	}
	m.imageLeft -= 2 * pixels
	m.imagePixels += pixels
	decoded, decodedFormat, err := image.Decode(contextReader{m.ctx, bytes.NewReader(data)})
	if cancel := m.ctx.Err(); cancel != nil {
		return false, cancel
	}
	if err != nil || decodedFormat != format || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		return false, nil
	}
	return true, nil
}
