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

// How a fake 2D picture is drawn (#970, #979, #1202).
//
// The fake used to answer one dark rectangle on a white ground, then a toy
// mannequin, then one clay sphere for every request. A real chat model compares
// the picture with the request, so each of them was judged a placeholder and
// drawn again. The subject now follows the request (subject.go): a simple solid
// of the thing the prompt names (subject_shapes.go), or the reference picture's
// own subject (reference.go). A PictureSpec without a prompt and a reference
// still draws the neutral clay sphere (figureParts).
//
// Every subject is one complete, connected thing on a plain soft backdrop that
// does not touch the edge, so it passes the delivery and 3d_input checklists.
// It is drawn from signed distances of tapered capsules and polygons painted
// one over the other, so it needs no assets and no dependencies, scales to any
// size and aspect ratio, and is a pure function of the PictureSpec: the same
// spec answers the same bytes. A variant changes the tone alone, never the
// silhouette. A PNG's rows are rendered, filtered and deflated one at a time,
// so it needs no pixel buffer; a JPEG is rendered a row pair at a time into the
// YCbCr planes the standard encoder takes, its one full-size buffer (about 1.5
// bytes a pixel).

// The clay sphere is exactly mirror symmetric. The three- and four-view consistency
// check (internal/imageinspect CompareMirror) samples the silhouette onto a
// 64 x 64 grid at the left edge of each cell, which shifts a mirrored copy by
// one cell; the Schema accepts a view only when the unmirrored overlap does not
// beat the mirrored one by more than 0.1, and the sphere is the same picture
// for every view. A narrow figure lost about 0.11 to that shift and needed a
// lopsided detail (the mannequin's right hand, #970); a round, wide silhouette
// loses a few hundredths and passes as it is (internal/threeview
// fake_views_970_test.go).

// figurePart is one shaded solid of a subject: a capsule from a to b whose
// radius runs from radius to end, or, with points, a filled polygon with a
// bevelled rim. Coordinates are in the subject's own units, x to the right and
// y down; the subject is scaled to the picture by its box.
type figurePart struct {
	ax, ay, bx, by, radius, end float64
	points                      [][2]float64
	paint                       paint
}

// figureParts is the clay sphere, one diameter wide.
var figureParts = []figurePart{{ax: 0, ay: 0.5, bx: 0, by: 0.5, radius: 0.5, end: 0.5, paint: base}}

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

// rowSource renders a picture one pixel row at a time.
type rowSource interface {
	// bytesPerPixel is 3 (RGB) or 4 (RGBA, for a transparent background).
	bytesPerPixel() int
	// renderRow draws pixel row y into row, which holds width*bytesPerPixel
	// bytes.
	renderRow(y int, row []byte)
}

// figureShape is a subject laid out for one picture.
type figureShape struct {
	canvas
	parts []pixelPart
	// lit is the side the light comes from: 1 as declared, -1 mirrored.
	lit float64
	// dim darkens a side view, so a ball too looks different from its side.
	dim float64
	// flat draws every part in the one colour, without light or bevels.
	flat   bool
	active []*pixelPart
	mark   *caption
}

type pixelPart struct {
	ax, ay, bx, by, radius, end float64
	points                      [][2]float64
	bevel                       float64
	colour                      [3]float64
	x0, x1, y0, y1              int // inclusive, clamped to the picture, one pixel of margin
}

// canvas is the picture around a subject: its size and its backdrop.
type canvas struct {
	width, height int
	transparent   bool
	top, bottom   [3]float64
}

func newCanvas(spec PictureSpec, scene pictureScene) canvas {
	out := canvas{width: spec.Width, height: spec.Height, transparent: spec.Transparent, top: backdropTop, bottom: backdropBottom}
	if scene.hasBackdrop {
		out.top = floats(scene.backdrop)
		out.bottom = out.top
	}
	return out
}

func floats(rgb [3]uint8) [3]float64 {
	return [3]float64{float64(rgb[0]), float64(rgb[1]), float64(rgb[2])}
}

// newFigureShape lays parts out in the picture. base is the subject's colour,
// or nil for the clay tone of the variant.
func newFigureShape(spec PictureSpec, scene pictureScene, base *[3]float64) *figureShape {
	return layOut(spec, scene, base, false)
}

// newFlatShape is the drawing of a part in the manner of a flat reference: its
// silhouette in the one colour, which only changes when it would vanish into
// the backdrop. The part on the right is the mirror image of the left one.
func newFlatShape(spec PictureSpec, scene pictureScene, colour [3]float64) *figureShape {
	return layOut(spec, scene, &colour, true)
}

func layOut(spec PictureSpec, scene pictureScene, base *[3]float64, flat bool) *figureShape {
	shape := &figureShape{canvas: newCanvas(spec, scene), lit: 1, dim: 1, flat: flat}
	parts := figureParts
	tone := tones[toneIndex(spec.Variant)]
	// The clay sphere is 70% of the height, or 80% of the width where that is
	// smaller (pictures narrower than 7:8); a drawn thing is a little larger.
	tall, wide := 0.70, 0.80
	if base != nil {
		parts = subjectShapes[scene.shape].draw(scene.view)
		tone = *base
		if !flat || (!shape.transparent && math.Min(distance(tone, shape.top), distance(tone, shape.bottom)) < 40) {
			tone = readable(tone, shape.top, shape.bottom)
		}
		tone = variantTone(tone, spec.Variant)
		tall, wide = 0.78, 0.84
	}
	squeeze, mirror := viewTransform(scene.view)
	mirror = mirror || (flat && scene.side == ViewRight)
	parts = squeezed(parts, squeeze)
	x0, y0, x1, y1 := partsBox(parts)
	scale := math.Min(tall*float64(shape.height)/(y1-y0), wide*float64(shape.width)/(x1-x0))
	across := scale
	if mirror {
		across, shape.lit = -scale, -1
	}
	if squeeze < 1 {
		shape.dim = 0.9
	}
	centreX, centreY := float64(shape.width)/2, float64(shape.height)/2
	middleX, middleY := (x0+x1)/2, (y0+y1)/2
	atX := func(x float64) float64 { return centreX + (x-middleX)*across }
	atY := func(y float64) float64 { return centreY + (y-middleY)*scale }
	for _, part := range parts {
		pixel := pixelPart{
			ax: atX(part.ax), ay: atY(part.ay), bx: atX(part.bx), by: atY(part.by),
			radius: part.radius * scale, end: part.end * scale,
			bevel:  0.045 * scale * math.Max(x1-x0, y1-y0),
			colour: part.paint.of(tone),
		}
		left, right := math.Min(pixel.ax-pixel.radius, pixel.bx-pixel.end), math.Max(pixel.ax+pixel.radius, pixel.bx+pixel.end)
		upper, lower := math.Min(pixel.ay-pixel.radius, pixel.by-pixel.end), math.Max(pixel.ay+pixel.radius, pixel.by+pixel.end)
		if len(part.points) > 0 {
			left, right, upper, lower = math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
			for _, point := range part.points {
				x, y := atX(point[0]), atY(point[1])
				pixel.points = append(pixel.points, [2]float64{x, y})
				left, right, upper, lower = math.Min(left, x), math.Max(right, x), math.Min(upper, y), math.Max(lower, y)
			}
		}
		pixel.x0, pixel.x1 = max(0, int(math.Floor(left-1))), min(shape.width-1, int(math.Ceil(right+1)))
		pixel.y0, pixel.y1 = max(0, int(math.Floor(upper-1))), min(shape.height-1, int(math.Ceil(lower+1)))
		if flat {
			pixel.colour = tone
		} else if scene.hasBackdrop {
			// The backdrop the prompt names may be the colour of one part (the
			// metal rim of a shield on grey), which would then vanish into it.
			pixel.colour = readable(pixel.colour, shape.top, shape.bottom)
		}
		shape.parts = append(shape.parts, pixel)
	}
	if scene.caption != "" && !flat {
		shape.mark = newCaption(scene.caption, shape.canvas, tone, 0.42*scale*(x1-x0))
	}
	return shape
}

// squeezed is the drawing made narrower; a ball only gets smaller.
func squeezed(parts []figurePart, squeeze float64) []figurePart {
	if squeeze == 1 {
		return parts
	}
	out := make([]figurePart, len(parts))
	for index, part := range parts {
		part.ax, part.bx = part.ax*squeeze, part.bx*squeeze
		part.radius, part.end = part.radius*math.Sqrt(squeeze), part.end*math.Sqrt(squeeze)
		points := make([][2]float64, len(part.points))
		for corner, point := range part.points {
			points[corner] = [2]float64{point[0] * squeeze, point[1]}
		}
		part.points = points
		out[index] = part
	}
	return out
}

// viewTransform is how a view changes a drawing: the sides are narrower, and
// the back and the right are the mirror image of the front and the left, which
// is what the mirror checks of a view set expect of opposite views.
func viewTransform(view string) (squeeze float64, mirror bool) {
	switch view {
	case ViewLeft:
		return 0.66, false
	case ViewRight:
		return 0.66, true
	case ViewBack:
		return 1, true
	}
	return 1, false
}

func partsBox(parts []figurePart) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	reach := func(x, y, radius float64) {
		x0, x1 = math.Min(x0, x-radius), math.Max(x1, x+radius)
		y0, y1 = math.Min(y0, y-radius), math.Max(y1, y+radius)
	}
	for _, part := range parts {
		if len(part.points) > 0 {
			for _, point := range part.points {
				reach(point[0], point[1], 0)
			}
			continue
		}
		reach(part.ax, part.ay, part.radius)
		reach(part.bx, part.by, part.end)
	}
	return x0, y0, x1, y1
}

// backdrop is the background colour of pixel row y.
func (c *canvas) backdrop(y int) [3]float64 {
	t := 0.0
	if c.height > 1 {
		t = float64(y) / float64(c.height-1)
	}
	var out [3]float64
	for channel := range out {
		out[channel] = math.Round(c.top[channel] + (c.bottom[channel]-c.top[channel])*t)
	}
	return out
}

func (c *canvas) bytesPerPixel() int {
	if c.transparent {
		return 4
	}
	return 3
}

// clearRow fills row with the backdrop, or with nothing.
func (c *canvas) clearRow(y int, row []byte) {
	first := []byte{255, 255, 255, 0}
	if !c.transparent {
		backdrop := c.backdrop(y)
		first = []byte{byte(backdrop[0]), byte(backdrop[1]), byte(backdrop[2])}
	}
	for filled := copy(row, first); filled < len(row); filled *= 2 {
		copy(row[filled:], row[:filled])
	}
}

// blend paints colour over one pixel of row with the given coverage.
func (c *canvas) blend(row []byte, x int, colour [3]float64, coverage float64) {
	if !c.transparent {
		pixel := row[3*x : 3*x+3]
		for channel := range colour {
			pixel[channel] = byte(math.Round(math.Min(255, colour[channel])*coverage + float64(pixel[channel])*(1-coverage)))
		}
		return
	}
	pixel := row[4*x : 4*x+4]
	under := float64(pixel[3]) / 255
	over := coverage + under*(1-coverage)
	for channel := range colour {
		pixel[channel] = byte(math.Round((math.Min(255, colour[channel])*coverage + float64(pixel[channel])*under*(1-coverage)) / over))
	}
	pixel[3] = byte(math.Round(over * 255))
}

func (shape *figureShape) renderRow(y int, row []byte) {
	shape.clearRow(y, row)
	shape.active = shape.active[:0]
	for index := range shape.parts {
		if part := &shape.parts[index]; y >= part.y0 && y <= part.y1 {
			shape.active = append(shape.active, part)
		}
	}
	py := float64(y) + 0.5
	for _, part := range shape.active {
		for x := part.x0; x <= part.x1; x++ {
			signed, normalX, normalY, normalZ := part.sample(float64(x)+0.5, py)
			coverage := math.Max(0, math.Min(1, 0.5-signed))
			if coverage == 0 {
				continue
			}
			if shape.flat {
				shape.blend(row, x, part.colour, coverage)
				continue
			}
			light := math.Max(0, normalX*lightX*shape.lit+normalY*lightY+normalZ*lightZ)
			shade := (0.42 + 0.68*light) * shape.dim
			shape.blend(row, x, [3]float64{part.colour[0] * shade, part.colour[1] * shade, part.colour[2] * shade}, coverage)
		}
	}
	shape.mark.renderRow(&shape.canvas, y, row)
}

// sample is the signed distance of a pixel to the part (negative inside) and
// the surface normal there.
func (part *pixelPart) sample(px, py float64) (signed, normalX, normalY, normalZ float64) {
	if len(part.points) > 0 {
		return part.samplePolygon(px, py)
	}
	abx, aby := part.bx-part.ax, part.by-part.ay
	t := 0.0
	if length := abx*abx + aby*aby; length > 0 {
		t = math.Max(0, math.Min(1, ((px-part.ax)*abx+(py-part.ay)*aby)/length))
	}
	radius := part.radius + (part.end-part.radius)*t
	dx, dy := px-(part.ax+abx*t), py-(part.ay+aby*t)
	distance := math.Sqrt(dx*dx + dy*dy)
	if distance == 0 {
		return -radius, 0, 0, 1
	}
	// The normal of the round solid: the sideways component grows to the rim,
	// the rest faces us.
	k := math.Min(distance/radius, 1)
	return distance - radius, dx / distance * k, dy / distance * k, math.Sqrt(1 - k*k)
}

func (part *pixelPart) samplePolygon(px, py float64) (signed, normalX, normalY, normalZ float64) {
	best := math.Inf(1)
	var towardsX, towardsY float64
	inside := false
	previous := part.points[len(part.points)-1]
	for _, point := range part.points {
		ex, ey := point[0]-previous[0], point[1]-previous[1]
		wx, wy := px-previous[0], py-previous[1]
		t := math.Max(0, math.Min(1, (wx*ex+wy*ey)/(ex*ex+ey*ey)))
		dx, dy := ex*t-wx, ey*t-wy
		if square := dx*dx + dy*dy; square < best {
			best, towardsX, towardsY = square, dx, dy
		}
		if (point[1] > py) != (previous[1] > py) && px < (previous[0]-point[0])*(py-point[1])/(previous[1]-point[1])+point[0] {
			inside = !inside
		}
		previous = point
	}
	distance := math.Sqrt(best)
	if !inside {
		return distance, 0, 0, 1
	}
	if distance == 0 || distance >= part.bevel {
		return -distance, 0, 0, 1
	}
	// The bevel leans outward, towards the nearest edge.
	k := 0.75 * (1 - distance/part.bevel)
	return -distance, towardsX / distance * k, towardsY / distance * k, math.Sqrt(1 - k*k)
}

// encodePNGRows writes the picture as a PNG, a row at a time. Every row is
// filtered with the cheaper of Sub and Up (PNG filters 1 and 2), which turns
// the smooth backdrop and shading into a stream of near-zero bytes.
func encodePNGRows(shape rowSource, width, height int) ([]byte, error) {
	if width < 1 || height < 1 || width > MaxPictureEdge || height > MaxPictureEdge {
		return nil, fmt.Errorf("fakeupstream: picture size %dx%d is outside 1..%d per side", width, height, MaxPictureEdge)
	}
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
	for y := 0; y < height; y++ {
		shape.renderRow(y, current)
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
	if bpp == 4 {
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

// encodeJPEGRows writes an RGB picture as a JPEG. Chroma is the mean of each 2x2
// block, as a 4:2:0 encoder expects, so a pair of rows is rendered at a time.
func encodeJPEGRows(shape rowSource, width, height int) ([]byte, error) {
	if width < 1 || height < 1 || width > MaxPictureEdge || height > MaxPictureEdge {
		return nil, fmt.Errorf("fakeupstream: picture size %dx%d is outside 1..%d per side", width, height, MaxPictureEdge)
	}
	picture := image.NewYCbCr(image.Rect(0, 0, width, height), image.YCbCrSubsampleRatio420)
	rows := [2][]byte{make([]byte, width*3), make([]byte, width*3)}
	chromaWidth := (width + 1) / 2
	cbSum, crSum, samples := make([]int, chromaWidth), make([]int, chromaWidth), make([]int, chromaWidth)
	for y := 0; y < height; y += 2 {
		count := min(2, height-y)
		for index := range cbSum {
			cbSum[index], crSum[index], samples[index] = 0, 0, 0
		}
		for offset := 0; offset < count; offset++ {
			shape.renderRow(y+offset, rows[offset])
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
