package fakeupstream

import (
	"bytes"
	"image"
	"image/color"
	_ "image/jpeg" // reference pictures arrive as JPEG
	_ "image/png"  // and PNG
	"math"
)

// Pictures made from another picture (#979): an image-to-image answer keeps the
// reference's colours and outline, and a matte keeps its subject and drops its
// plain background. Everything is measured on decoded pixels; nothing here is
// more than a flood fill, so a photographic background stays (constructed).

// maxReferenceSide bounds the longest side a reference is worked on at for an
// image-to-image answer, which is scaled to the requested size anyway.
const maxReferenceSide = 1024

// raster is a decoded picture with straight alpha.
type raster struct {
	width, height int
	pix           []byte
}

func (r *raster) at(x, y int) []byte { return r.pix[4*(y*r.width+x) : 4*(y*r.width+x)+4] }

func (r *raster) colour(x, y int) [3]float64 {
	pixel := r.at(x, y)
	return [3]float64{float64(pixel[0]), float64(pixel[1]), float64(pixel[2])}
}

// decodeRaster decodes a PNG or JPEG scaled down to at most maxSide on its
// longest side; nil when it cannot be decoded or is larger than
// MaxPicturePixels.
func decodeRaster(data []byte, maxSide int) *raster {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > MaxPicturePixels {
		return nil
	}
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	bounds := picture.Bounds()
	out := &raster{width: bounds.Dx(), height: bounds.Dy()}
	step := 1.0
	if longest := max(out.width, out.height); longest > maxSide {
		step = float64(longest) / float64(maxSide)
		out.width, out.height = max(1, int(float64(out.width)/step)), max(1, int(float64(out.height)/step))
	}
	out.pix = make([]byte, 4*out.width*out.height)
	// A faint background pixel (#1369, nearclear.go) reads as clear: painted
	// along with the subject, it would add up with every edit of a cut-out and
	// leave specks on an opaque answer. Its hidden colour stays, as that of a
	// clear pixel does: cutOut compares the border by it.
	stored := pixelReader(picture)
	read := func(x, y int) color.NRGBA {
		c := stored(x, y)
		if c.A <= faintAlpha {
			c.A = 0
		}
		return c
	}
	for y := 0; y < out.height; y++ {
		for x := 0; x < out.width; x++ {
			pixel := out.at(x, y)
			if step == 1 {
				c := read(bounds.Min.X+x, bounds.Min.Y+y)
				pixel[0], pixel[1], pixel[2], pixel[3] = c.R, c.G, c.B, c.A
				continue
			}
			// The mean of four taps, weighted by alpha, is enough to shrink by.
			var sum [3]float64
			alpha := 0.0
			for tap := range 4 {
				c := read(bounds.Min.X+min(bounds.Dx()-1, int((float64(x)+0.25+0.5*float64(tap&1))*step)),
					bounds.Min.Y+min(bounds.Dy()-1, int((float64(y)+0.25+0.5*float64(tap>>1))*step)))
				weight := float64(c.A)
				sum[0], sum[1], sum[2], alpha = sum[0]+weight*float64(c.R), sum[1]+weight*float64(c.G), sum[2]+weight*float64(c.B), alpha+weight
			}
			if alpha > 0 {
				pixel[0], pixel[1], pixel[2] = uint8(sum[0]/alpha+0.5), uint8(sum[1]/alpha+0.5), uint8(sum[2]/alpha+0.5)
			}
			pixel[3] = uint8(alpha/4 + 0.5)
		}
	}
	return out
}

// pixelReader reads single pixels without the interface conversions of
// image.Image.At where the decoded type allows it.
func pixelReader(picture image.Image) func(x, y int) color.NRGBA {
	switch source := picture.(type) {
	case *image.NRGBA:
		return source.NRGBAAt
	case *image.RGBA:
		return func(x, y int) color.NRGBA {
			c := source.RGBAAt(x, y)
			if c.A == 255 {
				return color.NRGBA(c)
			}
			return color.NRGBAModel.Convert(c).(color.NRGBA)
		}
	case *image.YCbCr:
		return func(x, y int) color.NRGBA {
			c := source.YCbCrAt(x, y)
			red, green, blue := color.YCbCrToRGB(c.Y, c.Cb, c.Cr)
			return color.NRGBA{R: red, G: green, B: blue, A: 255}
		}
	}
	return func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(picture.At(x, y)).(color.NRGBA) }
}

// plainBorderSpread is the RMS colour distance of the border pixels from their
// mean up to which a background counts as plain.
const plainBorderSpread = 40

// cutOut clears the plain background of r: the pixels of the border's colour
// that connect to the border. It reports false, and leaves r as it is, when the
// background is not plain or nothing would remain. A picture that already has a
// transparent border is left as it is and reports true. An area of the
// background colour that the subject encloses stays, because it cannot be told
// from a white shirt.
func (r *raster) cutOut() bool {
	width, height := r.width, r.height
	border := make([]int, 0, 2*(width+height))
	for x := 0; x < width; x++ {
		border = append(border, x, (height-1)*width+x)
	}
	for y := 0; y < height; y++ {
		border = append(border, y*width, y*width+width-1)
	}
	var mean [3]float64
	clear := 0
	for _, index := range border {
		if r.pix[4*index+3] < 16 {
			clear++
		}
		for channel := range mean {
			mean[channel] += float64(r.pix[4*index+channel]) / float64(len(border))
		}
	}
	if clear > len(border)/2 {
		return true
	}
	away := func(index int) float64 {
		red, green, blue := float64(r.pix[4*index])-mean[0], float64(r.pix[4*index+1])-mean[1], float64(r.pix[4*index+2])-mean[2]
		return red*red + green*green + blue*blue
	}
	squares := 0.0
	for _, index := range border {
		squares += away(index)
	}
	spread := math.Sqrt(squares / float64(len(border)))
	if spread > plainBorderSpread {
		return false
	}
	limit := math.Max(24, 2.5*spread)
	limit *= limit
	cleared := make([]bool, width*height)
	removed := 0
	stack := border[:0:0]
	visit := func(index int) {
		if !cleared[index] && away(index) <= limit {
			cleared[index] = true
			removed++
			stack = append(stack, index)
		}
	}
	for _, index := range border {
		visit(index)
	}
	for len(stack) > 0 {
		index := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		x, y := index%width, index/width
		if x > 0 {
			visit(index - 1)
		}
		if x < width-1 {
			visit(index + 1)
		}
		if y > 0 {
			visit(index - width)
		}
		if y < height-1 {
			visit(index + width)
		}
	}
	if left := width*height - removed; left < width*height/200 {
		return false
	}
	r.softenRim(cleared, away)
	for index, gone := range cleared {
		if gone {
			copy(r.pix[4*index:], []byte{0, 0, 0, 0})
		}
	}
	return true
}

// softenRim turns the mixed pixels next to the cleared background into the
// subject's own colour with partial alpha, so no fringe of the background is
// left.
func (r *raster) softenRim(cleared []bool, away func(int) float64) {
	type rim struct {
		index, from int
		alpha       byte
	}
	var found []rim
	for y := 0; y < r.height; y++ {
		for x := 0; x < r.width; x++ {
			index := y*r.width + x
			if cleared[index] || !r.touches(cleared, x, y) {
				continue
			}
			solid, most := index, away(index)
			for ny := max(0, y-2); ny <= min(r.height-1, y+2); ny++ {
				for nx := max(0, x-2); nx <= min(r.width-1, x+2); nx++ {
					if next := ny*r.width + nx; !cleared[next] && away(next) > most {
						solid, most = next, away(next)
					}
				}
			}
			if share := math.Sqrt(away(index) / most); share < 0.97 {
				found = append(found, rim{index, solid, byte(math.Max(16, math.Round(255*share)))})
			}
		}
	}
	colours := make([][3]byte, len(found))
	for at, pixel := range found {
		copy(colours[at][:], r.pix[4*pixel.from:4*pixel.from+3])
	}
	for at, pixel := range found {
		copy(r.pix[4*pixel.index:], colours[at][:])
		r.pix[4*pixel.index+3] = min(r.pix[4*pixel.index+3], pixel.alpha)
	}
}

// touches reports whether one of the eight neighbours of a pixel is marked.
func (r *raster) touches(marked []bool, x, y int) bool {
	for ny := max(0, y-1); ny <= min(r.height-1, y+1); ny++ {
		for nx := max(0, x-1); nx <= min(r.width-1, x+1); nx++ {
			if marked[ny*r.width+nx] {
				return true
			}
		}
	}
	return false
}

// keepCentre clears everything but an ellipse in the middle, with a soft rim:
// the matte of a picture whose background cannot be told from its subject.
func (r *raster) keepCentre() {
	radiusX, radiusY := math.Max(1, 0.38*float64(r.width)), math.Max(1, 0.38*float64(r.height))
	for y := 0; y < r.height; y++ {
		for x := 0; x < r.width; x++ {
			dx, dy := (float64(x)+0.5-float64(r.width)/2)/radiusX, (float64(y)+0.5-float64(r.height)/2)/radiusY
			coverage := math.Max(0, math.Min(1, 0.5-(math.Sqrt(dx*dx+dy*dy)-1)*math.Min(radiusX, radiusY)))
			pixel := r.at(x, y)
			if pixel[3] = byte(math.Round(float64(pixel[3]) * coverage)); pixel[3] == 0 {
				pixel[0], pixel[1], pixel[2] = 0, 0, 0
			}
		}
	}
}

func (r *raster) bytesPerPixel() int { return 4 }

func (r *raster) renderRow(y int, row []byte) { copy(row, r.pix[4*y*r.width:4*(y+1)*r.width]) }

// Matte is a picture with its plain background removed, an RGBA PNG at most
// maxSide on its longest side: the subject keeps its colours and gets a clean
// edge. It reports false when data is not a PNG or JPEG the fake can decode.
func Matte(data []byte, maxSide int) ([]byte, bool) {
	picture := decodeRaster(data, maxSide)
	if picture == nil {
		return nil, false
	}
	if !picture.cutOut() {
		picture.keepCentre()
	}
	encoded, err := encodePNGRows(picture, picture.width, picture.height)
	return encoded, err == nil
}

// referenceSubject is the subject of a reference picture.
type referenceSubject struct {
	*raster
	// x0..y1 is the subject's inclusive box; the whole picture when the
	// background is not plain.
	x0, y0, x1, y1 int
	whole          bool
}

// referenceSubjectOf decodes a reference and finds its subject; nil when the
// fake cannot decode it.
func referenceSubjectOf(reference string) *referenceSubject {
	picture := decodeRaster([]byte(reference), maxReferenceSide)
	if picture == nil {
		return nil
	}
	subject := &referenceSubject{raster: picture, x1: picture.width - 1, y1: picture.height - 1}
	if !picture.cutOut() {
		subject.whole = true
		return subject
	}
	return subject.boxed()
}

// boxed sets the box to the opaque pixels; nil when there are none.
func (s *referenceSubject) boxed() *referenceSubject {
	picture := s.raster
	x0, y0, x1, y1 := picture.width, picture.height, -1, -1
	for y := 0; y < picture.height; y++ {
		for x := 0; x < picture.width; x++ {
			if picture.at(x, y)[3] >= 128 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	if x1 < 0 {
		return nil // fully transparent
	}
	s.x0, s.y0, s.x1, s.y1 = x0, y0, x1, y1
	return s
}

// colourAt is the most common colour of the subject in a band around anchor,
// a share of its height from the top.
func (s *referenceSubject) colourAt(anchor float64) [3]float64 {
	height := s.y1 - s.y0 + 1
	middle, reach := s.y0+int(anchor*float64(height)), max(1, height/24)
	return s.commonColours(max(s.y0, min(middle, s.y1)-reach), min(s.y1, max(middle, s.y0)+reach))[0]
}

// commonColours are the means of the most common colour bins of rows from..to,
// the most common first: at most maxBandColours, each on at least a twelfth of
// the rows' pixels, and never none.
func (s *referenceSubject) commonColours(from, to int) [][3]float64 {
	var counts [4096]int
	var sums [4096][3]float64
	total := 0
	for y := from; y <= to; y++ {
		for x := s.x0; x <= s.x1; x++ {
			pixel := s.at(x, y)
			if pixel[3] < 128 {
				continue
			}
			bin := int(pixel[0]>>4)<<8 | int(pixel[1]>>4)<<4 | int(pixel[2]>>4)
			counts[bin]++
			for channel := range sums[bin] {
				sums[bin][channel] += float64(pixel[channel])
			}
			total++
		}
	}
	if total == 0 {
		return [][3]float64{{128, 128, 128}}
	}
	var out [][3]float64
	for len(out) < maxBandColours {
		best := 0
		for bin, count := range counts {
			if count > counts[best] {
				best = bin
			}
		}
		if counts[best] == 0 || (len(out) > 0 && counts[best]*12 < total) {
			break
		}
		for channel := range sums[best] {
			sums[best][channel] /= float64(counts[best])
		}
		out = append(out, sums[best])
		counts[best] = 0
	}
	return out
}

// nearest is the colour of a non-empty list that is closest to colour.
func nearest(colours [][3]float64, colour [3]float64) [3]float64 {
	best := colours[0]
	for _, candidate := range colours[1:] {
		if distance(candidate, colour) < distance(best, colour) {
			best = candidate
		}
	}
	return best
}

// referenceShape paints a reference's subject into a picture of another size.
type referenceShape struct {
	canvas
	subject *referenceSubject
	view    string
	// left and upper are the picture position of the subject's box, stepX and
	// stepY the reference pixels per picture pixel.
	left, upper, stepX, stepY float64
	mirror                    bool
	tone                      float64
	bands                     [][][3]float64
}

const (
	// backBands is how many bands of a few flat colours the back view has.
	backBands = 48
	// perspectiveSize makes the perspective view of a reference smaller: its
	// outline has another height than the front's, as a real three-quarter view
	// of a long subject has (#1429).
	perspectiveSize = 0.75
	// maxBandColours is how many colours one of them keeps.
	maxBandColours = 4
)

func newReferenceShape(spec PictureSpec, scene pictureScene, subject *referenceSubject) *referenceShape {
	shape := &referenceShape{canvas: newCanvas(spec, scene), subject: subject, view: scene.view, tone: 1 - 0.018*float64(spec.Variant)}
	boxWidth, boxHeight := float64(subject.x1-subject.x0+1), float64(subject.y1-subject.y0+1)
	width, height := float64(spec.Width), float64(spec.Height)
	squeeze, mirror := viewTransform(scene.view)
	shape.mirror = mirror
	if subject.whole {
		// A picture with no plain background is scaled to cover the new one.
		scale := math.Max(width/boxWidth, height/boxHeight)
		shape.stepX, shape.stepY = 1/scale, 1/scale
		shape.left, shape.upper = (width-boxWidth*scale)/2, (height-boxHeight*scale)/2
		return shape
	}
	// The subject keeps its share of the picture's height, inside margins, so
	// the views made from one front view all have its height.
	tall := math.Max(0.35, math.Min(0.84, boxHeight/float64(subject.height))) * height
	scale := math.Min(tall/boxHeight, 0.86*width/boxWidth)
	if scene.view == ViewPerspective {
		scale *= perspectiveSize
	}
	shape.stepX, shape.stepY = 1/(scale*squeeze), 1/scale
	shape.left, shape.upper = (width-boxWidth*scale*squeeze)/2, (height-boxHeight*scale)/2
	if scene.view == ViewBack {
		// No detail of the front shows from behind: each band of the outline keeps
		// only its most common colours, where they are, so the palette stays and
		// the eyes and the mouth go.
		for band := range backBands {
			from := subject.y0 + band*int(boxHeight)/backBands
			shape.bands = append(shape.bands, subject.commonColours(from, min(subject.y1, from+int(boxHeight)/backBands)))
		}
	}
	return shape
}

func (shape *referenceShape) renderRow(y int, row []byte) {
	shape.clearRow(y, row)
	subject := shape.subject
	sourceY := (float64(y)+0.5-shape.upper)*shape.stepY - 0.5
	span := float64(subject.x1 - subject.x0 + 1)
	if sourceY < -1 || sourceY > float64(subject.y1-subject.y0)+1 {
		return
	}
	for x := max(0, int(shape.left-1)); x < shape.width; x++ {
		sourceX := (float64(x)+0.5-shape.left)*shape.stepX - 0.5
		if sourceX > span {
			break
		}
		across := 2*(sourceX+0.5)/span - 1 // -1 at the left rim, 1 at the right
		if shape.mirror {
			sourceX = span - 1 - sourceX
		}
		colour, alpha := subject.sample(float64(subject.x0)+sourceX, float64(subject.y0)+sourceY)
		if alpha <= 0 {
			continue
		}
		shade := shape.tone
		switch shape.view {
		case ViewBack:
			colour = nearest(shape.bands[max(0, min(backBands-1, int(sourceY*backBands/float64(subject.y1-subject.y0+1))))], colour)
			shade *= 1 + 0.10*across
		case ViewLeft, ViewPerspective:
			shade *= 1 - 0.14*across
		case ViewRight:
			shade *= 1 + 0.14*across
		}
		shape.blend(row, x, [3]float64{colour[0] * shade, colour[1] * shade, colour[2] * shade}, alpha)
	}
}

// sample is the bilinear colour and alpha (0..1) of the picture at x, y.
func (r *raster) sample(x, y float64) (colour [3]float64, alpha float64) {
	floorX, floorY := int(math.Floor(x)), int(math.Floor(y))
	shareX, shareY := x-float64(floorX), y-float64(floorY)
	for corner := range 4 {
		cornerX, cornerY := floorX+corner&1, floorY+corner>>1
		weight := (1 - shareX)
		if corner&1 == 1 {
			weight = shareX
		}
		if corner>>1 == 1 {
			weight *= shareY
		} else {
			weight *= 1 - shareY
		}
		if weight == 0 || cornerX < 0 || cornerY < 0 || cornerX >= r.width || cornerY >= r.height {
			continue
		}
		pixel := r.at(cornerX, cornerY)
		weight *= float64(pixel[3]) / 255
		alpha += weight
		for channel := range colour {
			colour[channel] += weight * float64(pixel[channel])
		}
	}
	if alpha > 0 {
		for channel := range colour {
			colour[channel] /= alpha
		}
	}
	return colour, alpha
}
