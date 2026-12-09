package fakeupstream

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
)

// The subject of every fake 2D picture (#970, #979).
//
// The fake used to answer one dark rectangle on a white ground. A real chat
// model that looks at it with inspect_image reads a flat block, calls it a
// blank or failed picture and draws again, which inflates the number of 2D
// tasks of a reply and makes the one-task-per-reply behaviour impossible to
// observe. #970 answered with a toy mannequin; the same model then compared it
// with the request ("draw an elephant"), called an unrelated person a
// placeholder and drew again (#979). The picture is therefore one featureless
// solid: a matte sphere lit from the upper left, in a single muted clay tone
// on a soft vertical backdrop, centered with margins, with no limbs, face,
// clothes, ground shadow or text. A sphere names no creature or object that a request
// could contradict, while its shading still reads as a lit volume, not as a
// blank block. It is one complete subject on a plain background that does not
// touch the edge, so it passes the delivery and 3d_input checklists from about
// 1:10 (tall) to about 7:1 (wide), 21:9 and 1:8 included; beyond that the
// subject falls below the 5% share of the 3d_input checklist.
//
// It is drawn from the signed distance of one capsule, so it needs no assets
// and no dependencies, scales to any size and aspect ratio, and is a pure
// function of the PictureSpec: the same spec answers the same bytes. The
// silhouette depends on the size only; a variant changes the clay tone alone,
// so n>1 candidates differ byte for byte while a silhouette comparison of two
// of them agrees. A PNG's rows are rendered, filtered and deflated one at a
// time, so it needs no pixel buffer; a JPEG is rendered a row pair at a time
// into the YCbCr planes the standard encoder takes, its one full-size buffer
// (about 1.5 bytes a pixel).

// The solid is exactly mirror symmetric. The three- and four-view consistency
// check (internal/imageinspect CompareMirror) samples the silhouette onto a
// 64 x 64 grid at the left edge of each cell, which shifts a mirrored copy by
// one cell; the Schema accepts a view only when the unmirrored overlap does not
// beat the mirrored one by more than 0.1, and the fake answers the same picture
// for every view. A narrow figure lost about 0.11 to that shift and needed a
// lopsided detail (the mannequin's right hand, #970); a round, wide silhouette
// loses a few hundredths and passes as it is (internal/threeview
// fake_views_970_test.go).

// figurePart is one shaded capsule (a segment with a radius, in units of the
// solid's diameter measured from its top centre).
type figurePart struct {
	ax, ay, bx, by, radius float64
}

// figureParts is the solid: one sphere. Coordinates are x from the vertical
// axis (right is positive) and y down from the top, both in diameters; the box
// is x -0.5..0.5, y 0..1.
var figureParts = []figurePart{{0, 0.5, 0, 0.5, 0.5}}

// tones are the clay tones of a variant (RGB of the unshaded surface): muted
// mid tones, dark enough that the highlight (1.1 times the tone) stays far from
// the backdrop and bright enough that the shaded side stays far from black, so
// the subject mask is the solid and nothing else.
var tones = [...][3]float64{
	{150, 138, 124},
	{140, 146, 158},
	{150, 124, 118},
	{128, 146, 128},
	{156, 142, 112},
	{134, 126, 150},
	{120, 144, 148},
	{158, 130, 108},
	{142, 150, 120},
	{150, 128, 140},
	{118, 132, 156},
	{152, 150, 138},
	// Sixteen tones cover the largest n of a fake (Seedream 4.0 group
	// generation answers up to 15 pictures under one mark), so no two pictures of
	// one answer repeat the same bytes.
	{136, 120, 112},
	{124, 150, 136},
	{146, 134, 160},
	{160, 148, 124},
}

// toneIndex is the tone of a variant. The variant can come from a request path
// (the Meshy artifact name), so it may be any int. Negating the remainder
// rather than the variant keeps math.MinInt (whose negation is itself) inside
// the table; for every other value it is the same as |variant| % len.
func toneIndex(variant int) int {
	index := variant % len(tones)
	if index < 0 {
		index = -index
	}
	return index
}

var (
	// The backdrop is a soft vertical gradient. Its border colour spread is
	// about 9, far inside the 3d_input limit of 32, and every tone stays far
	// from it.
	backdropTop    = [3]float64{240, 241, 244}
	backdropBottom = [3]float64{226, 228, 233}
	// lightDirection points at the light (towards the viewer, from the upper
	// left), normalised: (-0.45, -0.55, 0.70) / |.|.
	lightX, lightY, lightZ = -0.4511, -0.5514, 0.7018
)

// figureShape is the solid laid out for one picture size and variant.
type figureShape struct {
	width, height int
	scale         float64 // solid diameter in pixels
	centre, top   float64 // pixel x of the axis, pixel y of the solid top
	transparent   bool
	tone          [3]float64
	// parts are the capsules in pixels with the pixel box they can reach.
	parts []pixelPart
}

type pixelPart struct {
	ax, ay, bx, by, radius float64
	x0, x1, y0, y1         int // inclusive, clamped to the picture, one pixel of margin
}

func newFigureShape(spec PictureSpec) *figureShape {
	width, height := spec.Width, spec.Height
	// The diameter is 70% of the height, or 80% of the width where that is
	// smaller (pictures narrower than 7:8), so the solid keeps a margin to
	// every edge.
	scale := math.Min(0.70*float64(height), 0.80*float64(width))
	shape := &figureShape{
		width: width, height: height, scale: scale, transparent: spec.Transparent,
		centre: float64(width) / 2, top: (float64(height) - scale) / 2,
	}
	shape.tone = tones[toneIndex(spec.Variant)]
	for _, part := range figureParts {
		pixel := pixelPart{
			ax: shape.centre + part.ax*scale, ay: shape.top + part.ay*scale,
			bx: shape.centre + part.bx*scale, by: shape.top + part.by*scale,
			radius: part.radius * scale,
		}
		reach := pixel.radius + 1
		pixel.x0 = max(0, int(math.Floor(math.Min(pixel.ax, pixel.bx)-reach)))
		pixel.x1 = min(width-1, int(math.Ceil(math.Max(pixel.ax, pixel.bx)+reach)))
		pixel.y0 = max(0, int(math.Floor(math.Min(pixel.ay, pixel.by)-reach)))
		pixel.y1 = min(height-1, int(math.Ceil(math.Max(pixel.ay, pixel.by)+reach)))
		shape.parts = append(shape.parts, pixel)
	}
	return shape
}

// backdrop is the background colour of pixel row y.
func (shape *figureShape) backdrop(y int) [3]float64 {
	t := 0.0
	if shape.height > 1 {
		t = float64(y) / float64(shape.height-1)
	}
	var out [3]float64
	for channel := range out {
		out[channel] = math.Round(backdropTop[channel] + (backdropBottom[channel]-backdropTop[channel])*t)
	}
	return out
}

// bytesPerPixel is 3 (RGB) or 4 (RGBA, for a transparent background).
func (shape *figureShape) bytesPerPixel() int {
	if shape.transparent {
		return 4
	}
	return 3
}

// renderRow draws pixel row y into row, which holds width*bytesPerPixel bytes.
func (shape *figureShape) renderRow(y int, row []byte, active []pixelPart) []pixelPart {
	bpp := shape.bytesPerPixel()
	backdrop := shape.backdrop(y)
	for x := 0; x < shape.width; x++ {
		pixel := row[x*bpp : x*bpp+bpp]
		if shape.transparent {
			pixel[0], pixel[1], pixel[2], pixel[3] = 255, 255, 255, 0
		} else {
			pixel[0], pixel[1], pixel[2] = byte(backdrop[0]), byte(backdrop[1]), byte(backdrop[2])
		}
	}
	active = active[:0]
	from, to := shape.width, -1
	for _, part := range shape.parts {
		if y >= part.y0 && y <= part.y1 {
			active = append(active, part)
			from, to = min(from, part.x0), max(to, part.x1)
		}
	}
	py := float64(y) + 0.5
	for x := from; x <= to; x++ {
		px := float64(x) + 0.5
		best := math.Inf(1)
		var owner *pixelPart
		var ratioX, ratioY, ratioZ float64
		for index := range active {
			part := &active[index]
			if x < part.x0 || x > part.x1 {
				continue
			}
			abx, aby := part.bx-part.ax, part.by-part.ay
			t := 0.0
			if length := abx*abx + aby*aby; length > 0 {
				t = math.Max(0, math.Min(1, ((px-part.ax)*abx+(py-part.ay)*aby)/length))
			}
			dx, dy := px-(part.ax+abx*t), py-(part.ay+aby*t)
			distance := math.Sqrt(dx*dx + dy*dy)
			if signed := distance - part.radius; signed < best {
				best, owner = signed, part
				// The surface normal of the round solid at this pixel: the
				// sideways component grows to the rim, the rest faces us.
				if distance > 0 {
					k := math.Min(distance/part.radius, 1)
					ratioX, ratioY = dx/distance*k, dy/distance*k
					ratioZ = math.Sqrt(1 - k*k)
				} else {
					ratioX, ratioY, ratioZ = 0, 0, 1
				}
			}
		}
		if owner == nil {
			continue
		}
		coverage := math.Max(0, math.Min(1, 0.5-best))
		if coverage == 0 {
			continue
		}
		light := math.Max(0, ratioX*lightX+ratioY*lightY+ratioZ*lightZ)
		shade := 0.42 + 0.68*light
		base := shape.tone
		var lit [3]float64
		for channel := range lit {
			lit[channel] = math.Min(255, base[channel]*shade)
		}
		pixel := row[x*bpp : x*bpp+bpp]
		if shape.transparent {
			pixel[0], pixel[1], pixel[2] = byte(math.Round(lit[0])), byte(math.Round(lit[1])), byte(math.Round(lit[2]))
			pixel[3] = byte(math.Round(coverage * 255))
			continue
		}
		for channel := range lit {
			pixel[channel] = byte(math.Round(lit[channel]*coverage + backdrop[channel]*(1-coverage)))
		}
	}
	return active
}

// figurePNGAt draws the picture as a PNG, a row at a time. Every row is
// filtered with the cheaper of Sub and Up (PNG filters 1 and 2), which turns
// the smooth backdrop and shading into a stream of near-zero bytes.
func figurePNGAt(spec PictureSpec) ([]byte, error) {
	width, height := spec.Width, spec.Height
	if width < 1 || height < 1 || width > MaxPictureEdge || height > MaxPictureEdge {
		return nil, fmt.Errorf("fakeupstream: picture size %dx%d is outside 1..%d per side", width, height, MaxPictureEdge)
	}
	shape := newFigureShape(spec)
	bpp := shape.bytesPerPixel()
	rowLength := width * bpp
	var compressed bytes.Buffer
	deflater, err := zlib.NewWriterLevel(&compressed, zlib.BestSpeed)
	if err != nil {
		return nil, err
	}
	current, previous := make([]byte, rowLength), make([]byte, rowLength)
	sub, up := make([]byte, 1+rowLength), make([]byte, 1+rowLength)
	sub[0], up[0] = 1, 2
	var active []pixelPart
	for y := 0; y < height; y++ {
		active = shape.renderRow(y, current, active)
		subCost, upCost := 0, 0
		for index := 0; index < rowLength; index++ {
			left := byte(0)
			if index >= bpp {
				left = current[index-bpp]
			}
			subByte, upByte := current[index]-left, current[index]-previous[index]
			sub[1+index], up[1+index] = subByte, upByte
			subCost += filterCost(subByte)
			upCost += filterCost(upByte)
		}
		row := sub
		if upCost < subCost {
			row = up
		}
		if _, err := deflater.Write(row); err != nil {
			return nil, err
		}
		current, previous = previous, current
	}
	if err := deflater.Close(); err != nil {
		return nil, err
	}
	colorType := byte(2) // truecolor
	if spec.Transparent {
		colorType = 6 // truecolor with alpha
	}
	header := make([]byte, 13)
	binary.BigEndian.PutUint32(header[0:], uint32(width))
	binary.BigEndian.PutUint32(header[4:], uint32(height))
	header[8], header[9] = 8, colorType // 8 bits per sample; compression, filter, interlace stay 0
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	writePNGChunk(&out, "IHDR", header)
	writePNGChunk(&out, "IDAT", compressed.Bytes())
	writePNGChunk(&out, "IEND", nil)
	return out.Bytes(), nil
}

// filterCost is the usual PNG heuristic: a filtered byte counts as its
// distance from zero, read as a signed value.
func filterCost(value byte) int {
	if value > 127 {
		return 256 - int(value)
	}
	return int(value)
}

// figureJPEGAt draws the picture as a JPEG. Chroma is the mean of each 2x2
// block, as a 4:2:0 encoder expects, so a pair of rows is rendered at a time.
func figureJPEGAt(spec PictureSpec) ([]byte, error) {
	width, height := spec.Width, spec.Height
	if width < 1 || height < 1 || width > MaxPictureEdge || height > MaxPictureEdge {
		return nil, fmt.Errorf("fakeupstream: picture size %dx%d is outside 1..%d per side", width, height, MaxPictureEdge)
	}
	spec.Transparent = false
	shape := newFigureShape(spec)
	picture := image.NewYCbCr(image.Rect(0, 0, width, height), image.YCbCrSubsampleRatio420)
	rows := [2][]byte{make([]byte, width*3), make([]byte, width*3)}
	chromaWidth := (width + 1) / 2
	cbSum, crSum, samples := make([]int, chromaWidth), make([]int, chromaWidth), make([]int, chromaWidth)
	var active []pixelPart
	for y := 0; y < height; y += 2 {
		count := min(2, height-y)
		for index := range cbSum {
			cbSum[index], crSum[index], samples[index] = 0, 0, 0
		}
		for offset := 0; offset < count; offset++ {
			active = shape.renderRow(y+offset, rows[offset], active)
			lumaRow := picture.Y[(y+offset)*picture.YStride : (y+offset)*picture.YStride+width]
			for x := 0; x < width; x++ {
				luma, cb, cr := color.RGBToYCbCr(rows[offset][3*x], rows[offset][3*x+1], rows[offset][3*x+2])
				lumaRow[x] = luma
				cbSum[x/2] += int(cb)
				crSum[x/2] += int(cr)
				samples[x/2]++
			}
		}
		cbRow := picture.Cb[(y/2)*picture.CStride : (y/2)*picture.CStride+chromaWidth]
		crRow := picture.Cr[(y/2)*picture.CStride : (y/2)*picture.CStride+chromaWidth]
		for x := range cbRow {
			cbRow[x] = byte((cbSum[x] + samples[x]/2) / samples[x])
			crRow[x] = byte((crSum[x] + samples[x]/2) / samples[x])
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, picture, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
