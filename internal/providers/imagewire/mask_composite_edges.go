package imagewire

import (
	"image"
	"slices"
)

// edgeContrast is how many background_tolerances the inside of a drawing has to
// differ from the backdrop, in one channel, before a pixel on its rim is read as
// a mix of the two. Against pale content a light rim hardly shows, and a few
// steps of generation noise would turn into a lot of transparency.
const edgeContrast = 4

// ring is the eight neighbours in order around a pixel, so that index ±1 is the
// next one round and index 4 further the opposite one.
var ring = [8]image.Point{{X: 1}, {X: 1, Y: 1}, {Y: 1}, {X: -1, Y: 1}, {X: -1}, {X: -1, Y: -1}, {Y: -1}, {X: 1, Y: -1}}

// softenEdges gives the antialiased rim of a drawing its alpha back (#1352): the
// upstream mixed it with the backdrop, which shows as a light line on a dark
// ground. Only the pixels that touch what restoreTransparency left transparent
// by a side are looked at, and only where the drawing's colour next to them,
// away from the transparent side, leaves no doubt (see unmix). Laid on the
// backdrop the picture looks the same as before. cells is the fill's result.
func (c *MaskCompositor) softenEdges(picture *image.NRGBA, cells []uint8) {
	width, height := picture.Rect.Dx(), picture.Rect.Dy()
	type softened struct {
		index int
		pixel [4]uint8
	}
	var edge []softened // applied at the end: a pixel is compared with what was answered
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			index := y*width + x
			if cells[index] != fillOpen && cells[index] != fillFaint && cells[index] != fillPainted {
				continue
			}
			if !(x > 0 && cells[index-1] == fillOutside || x < width-1 && cells[index+1] == fillOutside ||
				y > 0 && cells[index-width] == fillOutside || y < height-1 && cells[index+width] == fillOutside) {
				continue
			}
			if pixel, ok := c.unmix(picture, x, y); ok {
				edge = append(edge, softened{index, pixel})
			}
		}
	}
	for _, soft := range edge {
		copy(picture.Pix[4*soft.index:], soft.pixel[:])
	}
}

// unmix splits a rim pixel into the drawing's colour and an alpha, so that laid
// on the backdrop it is the same colour again. The drawing's colour is the
// middle one, by contrast, of the three neighbours facing away from the
// transparent side: a line of another colour that ends at the rim does not
// count. It reports false, and the pixel stays opaque, when there is no inside
// (a thin line), the inside is too close to the backdrop, or the pixel has the
// inside's own colour or one that is no mix of the two.
func (c *MaskCompositor) unmix(picture *image.NRGBA, x, y int) ([4]uint8, bool) {
	at := func(offset image.Point) []uint8 {
		beside := image.Pt(x, y).Add(offset)
		if !beside.In(picture.Rect) {
			return nil
		}
		start := picture.PixOffset(beside.X, beside.Y)
		return picture.Pix[start : start+4]
	}
	var inward image.Point
	for _, offset := range ring {
		if beside := at(offset); beside != nil && beside[3] == 0 {
			inward = inward.Sub(offset)
		}
	}
	if inward == (image.Point{}) {
		return [4]uint8{}, false
	}
	facing, best := 0, 0
	for direction, offset := range ring {
		along := (inward.X*offset.X + inward.Y*offset.Y) * (7 - direction%2*2) // 5/7: a diagonal is longer by the root of 2
		if along > best {
			facing, best = direction, along
		}
	}
	ground := [3]int{int(c.background.R), int(c.background.G), int(c.background.B)}
	contrast := func(colour []uint8) int {
		most := 0
		for channel, value := range ground {
			most = max(most, value-int(colour[channel]), int(colour[channel])-value)
		}
		return most
	}
	inside := make([][]uint8, 0, 3)
	for _, turn := range [3]int{7, 0, 1} {
		if beside := at(ring[(facing+turn)%8]); beside != nil && beside[3] != 0 {
			inside = append(inside, beside)
		}
	}
	if len(inside) == 0 {
		return [4]uint8{}, false
	}
	slices.SortFunc(inside, func(a, b []uint8) int { return contrast(a) - contrast(b) })
	drawing, pixel := inside[(len(inside)-1)/2], at(image.Point{})
	if contrast(drawing) < edgeContrast*c.tolerance ||
		c.near(pixel[0], drawing[0]) && c.near(pixel[1], drawing[1]) && c.near(pixel[2], drawing[2]) {
		return [4]uint8{}, false
	}
	// The share of the drawing is the pixel's place on the line between the two colours.
	along, length := 0, 0
	for channel, value := range ground {
		span := int(drawing[channel]) - value
		along += (int(pixel[channel]) - value) * span
		length += span * span
	}
	if along <= 0 || along >= length {
		return [4]uint8{}, false
	}
	alpha := max((255*along+length/2)/length, 1)
	out := [4]uint8{3: uint8(alpha)}
	for channel, value := range ground {
		mixed := value + (int(drawing[channel])-value)*along/length
		if !within(pixel[channel], uint8(mixed), c.tolerance) {
			return [4]uint8{}, false
		}
		out[channel] = uint8(min(max(value+(int(pixel[channel])-value)*255/alpha, 0), 255))
	}
	return out, true
}

// untouchedEdges lists the redrawn pixels, half-transparent in the reference,
// that the model left alone (#1339): Compose writes the stored pixel back in
// place of its mix with the backdrop. Left alone means that the pixel and its
// eight neighbours all look, on the backdrop, as the reference does on it, and
// that such pixels connect it to something transparent. One pixel is not enough:
// somewhere on an old edge or shadow under a new drawing the two colours meet by
// chance, and writing that back would put a hole in the drawing.
func (c *MaskCompositor) untouchedEdges(picture *image.NRGBA) []int {
	width, height := c.base.Rect.Dx(), c.base.Rect.Dy()
	soft := func(index int) bool {
		alpha := c.base.Pix[4*index+3]
		return !c.kept[index] && alpha != 0 && alpha < opaqueAlpha && picture.Pix[4*index+3] != 0
	}
	around := func(index int, accept func(int) bool) bool {
		x, y := index%width, index/width
		for besideY := max(y-1, 0); besideY <= min(y+1, height-1); besideY++ {
			for besideX := max(x-1, 0); besideX <= min(x+1, width-1); besideX++ {
				if beside := besideY*width + besideX; beside != index && accept(beside) {
					return true
				}
			}
		}
		return false
	}
	seeThrough := func(index int) bool {
		if c.kept[index] {
			return c.base.Pix[4*index+3] < opaqueAlpha
		}
		return picture.Pix[4*index+3] == 0
	}
	const ( // what is known of a pixel, each compared once
		same = 1 + iota
		differs
		listed
	)
	var known []uint8
	different := func(index int) bool {
		if known[index] == 0 {
			known[index] = same
			if !c.kept[index] {
				answered, stored := c.onBackdrop(picture.Pix[4*index:4*index+4]), c.onBackdrop(c.base.Pix[4*index:4*index+4])
				if !c.near(answered[0], stored[0]) || !c.near(answered[1], stored[1]) || !c.near(answered[2], stored[2]) {
					known[index] = differs
				}
			}
		}
		return known[index] == differs
	}
	var untouched []int
	list := func(index int) bool {
		if soft(index) && known[index] != listed && !different(index) && !around(index, different) {
			known[index] = listed
			untouched = append(untouched, index)
		}
		return false // look at every neighbour
	}
	for index := range c.kept {
		if !soft(index) || !around(index, seeThrough) {
			continue
		}
		if known == nil {
			known = make([]uint8, len(c.kept))
		}
		next := len(untouched)
		for list(index); next < len(untouched); next++ {
			around(untouched[next], list)
		}
	}
	return untouched
}
