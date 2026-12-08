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

// The subject of every fake 2D picture (#970).
//
// The fake used to answer one dark rectangle on a white ground. A real chat
// model that looks at it with inspect_image reads a flat block, calls it a
// blank or failed picture and draws again, which inflates the number of 2D
// tasks of a reply and makes the one-task-per-reply behaviour impossible to
// observe. The picture is now a small studio shot of a toy mannequin: a soft
// vertical backdrop and one shaded, front-facing figure in an A-pose, centered
// with margins, with limbs apart, no ground shadow and no text, so the same
// picture also passes the 3d_input checklist (plain background, one complete
// subject that does not touch the edge) at the usual aspect ratios (21:9 to
// 1:8); wider than about 3.5:1 or taller than about 1:8 the subject falls below
// the 5% share of that checklist.
//
// It is drawn from signed distances of a few capsules, so it needs no assets
// and no dependencies, scales to any size and aspect ratio, and is a pure
// function of the PictureSpec: the same spec answers the same bytes. The
// silhouette depends on the size only; a variant changes the clothes colours
// alone, so n>1 candidates differ byte for byte while a silhouette comparison
// of two of them agrees. A PNG's rows are rendered, filtered and deflated one
// at a time, so it needs no pixel buffer; a JPEG is rendered a row pair at a
// time into the YCbCr planes the standard encoder takes, its one full-size
// buffer (about 1.5 bytes a pixel).

// The figure is mirror symmetric except for one detail: the right hand sits
// 0.009 figure heights further out. The three- and four-view consistency check
// (internal/imageinspect CompareMirror) crops the silhouette to its box and
// samples it onto a 64 x 64 grid at the left edge of each cell, so even an
// exactly symmetric silhouette overlaps its own mirror image by only about 0.89
// (a one-cell shift); the Schema accepts a view only when the unmirrored overlap
// does not beat the mirrored one by more than 0.1, and the fake answers the
// same picture for every view. Widening the right side by half a cell of that
// grid puts the sample points symmetric about the axis, and the mirrored
// overlap reaches 0.99 at every size (internal/threeview/fake_views_970_test.go).

// figurePart is one shaded capsule (a segment with a radius, in units of the
// figure height measured from the figure's top centre) and the material it is
// made of.
type figurePart struct {
	ax, ay, bx, by, radius float64
	material               int
}

const (
	materialSkin = iota
	materialShirt
	materialPants
	materialShoes
	materialCount
)

// figureParts is the mannequin: head, neck, torso, hips, and per side an upper
// arm, a forearm, a hand, an upper leg, a lower leg and a foot. Coordinates are
// x from the vertical axis (right is positive) and y down from the top, both in
// figure heights; the box is x -0.294..0.303 (the right hand's 0.009, see
// above), y 0.005..0.99.
var figureParts = func() []figurePart {
	parts := []figurePart{
		{0, 0.090, 0, 0.090, 0.085, materialSkin},  // head
		{0, 0.165, 0, 0.195, 0.040, materialSkin},  // neck
		{0, 0.255, 0, 0.400, 0.125, materialShirt}, // torso
		{0, 0.440, 0, 0.470, 0.110, materialPants}, // hips
	}
	for _, side := range []float64{-1, 1} {
		parts = append(parts,
			figurePart{side * 0.125, 0.225, side * 0.195, 0.335, 0.048, materialShirt},                                  // upper arm
			figurePart{side * 0.195, 0.335, side * 0.245, 0.440, 0.042, materialSkin},                                   // forearm
			figurePart{side*0.250 + (side+1)/2*0.009, 0.465, side*0.250 + (side+1)/2*0.009, 0.465, 0.044, materialSkin}, // hand
			figurePart{side * 0.068, 0.480, side * 0.078, 0.690, 0.062, materialPants},                                  // upper leg
			figurePart{side * 0.078, 0.690, side * 0.086, 0.900, 0.054, materialPants},                                  // lower leg
			figurePart{side * 0.092, 0.950, side * 0.140, 0.950, 0.040, materialShoes},                                  // foot
		)
	}
	return parts
}()

// outfits are the shirt and pants colours of a variant; skin and shoes stay.
var outfits = [...][2][3]float64{
	{{46, 134, 171}, {58, 66, 90}},
	{{200, 70, 60}, {60, 64, 72}},
	{{84, 160, 92}, {92, 70, 50}},
	{{220, 160, 50}, {50, 80, 130}},
	{{140, 90, 170}, {50, 50, 60}},
	{{60, 150, 150}, {120, 60, 60}},
	{{230, 120, 60}, {70, 90, 70}},
	{{90, 110, 200}, {80, 80, 80}},
	{{180, 60, 120}, {40, 60, 90}},
	{{100, 170, 60}, {70, 50, 100}},
	{{210, 190, 70}, {90, 60, 60}},
	{{70, 170, 200}, {110, 70, 40}},
	// Sixteen outfits cover the largest n of a fake (Seedream 4.0 group
	// generation answers up to 15 pictures under one mark), so no two pictures of
	// one answer repeat the same bytes.
	{{190, 100, 40}, {40, 70, 60}},
	{{120, 60, 160}, {100, 90, 60}},
	{{40, 120, 90}, {90, 50, 80}},
	{{200, 80, 140}, {60, 90, 110}},
}

// outfitIndex is the outfit of a variant. The variant can come from a request
// path (the Meshy artifact name), so it may be any int. Negating the remainder
// rather than the variant keeps math.MinInt (whose negation is itself) inside
// the table; for every other value it is the same as |variant| % len.
func outfitIndex(variant int) int {
	index := variant % len(outfits)
	if index < 0 {
		index = -index
	}
	return index
}

var (
	skinColour  = [3]float64{224, 176, 128}
	shoesColour = [3]float64{58, 52, 50}
	// The backdrop is a soft vertical gradient. Its border colour spread is
	// about 9, far inside the 3d_input limit of 32, and every material stays far
	// from it, so the subject mask is the mannequin and nothing else.
	backdropTop    = [3]float64{240, 241, 244}
	backdropBottom = [3]float64{226, 228, 233}
	// lightDirection points at the light (towards the viewer, from the upper
	// left), normalised: (-0.45, -0.55, 0.70) / |.|.
	lightX, lightY, lightZ = -0.4511, -0.5514, 0.7018
)

// figureShape is the mannequin laid out for one picture size and variant.
type figureShape struct {
	width, height int
	scale         float64 // figure height in pixels
	centre, top   float64 // pixel x of the axis, pixel y of the figure top
	transparent   bool
	colours       [materialCount][3]float64
	// parts are the capsules in pixels with the pixel box they can reach.
	parts []pixelPart
}

type pixelPart struct {
	ax, ay, bx, by, radius float64
	material               int
	x0, x1, y0, y1         int // inclusive, clamped to the picture, one pixel of margin
}

func newFigureShape(spec PictureSpec) *figureShape {
	width, height := spec.Width, spec.Height
	// The figure is 80% of the height, or narrower pictures give way to the
	// width so the arms keep a margin.
	scale := math.Min(0.80*float64(height), 1.25*float64(width))
	shape := &figureShape{
		width: width, height: height, scale: scale, transparent: spec.Transparent,
		centre: float64(width) / 2, top: (float64(height) - scale) / 2,
	}
	outfit := outfits[outfitIndex(spec.Variant)]
	shape.colours[materialSkin] = skinColour
	shape.colours[materialShirt] = outfit[0]
	shape.colours[materialPants] = outfit[1]
	shape.colours[materialShoes] = shoesColour
	for _, part := range figureParts {
		pixel := pixelPart{
			ax: shape.centre + part.ax*scale, ay: shape.top + part.ay*scale,
			bx: shape.centre + part.bx*scale, by: shape.top + part.by*scale,
			radius: part.radius * scale, material: part.material,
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
				// The surface normal of the round limb at this pixel: the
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
		base := shape.colours[owner.material]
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
