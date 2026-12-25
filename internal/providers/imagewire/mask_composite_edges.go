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

// clearCourse is the sum of squares, of the three channels added up, from which
// follows can tell the course of a shadow from the noise of an answer: a grey one
// that varies by ten steps squared over nine pixels. farthestStep is how far
// apart it takes these pixels before the reference counts as even.
const (
	clearCourse  = 9 * 9 * 10
	farthestStep = 64
)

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
// inside's own colour or one that is no mix of the two. A pixel answered with an
// alpha of its own keeps that: the colour under it was not mixed with the backdrop.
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
	if pixel[3] < opaqueAlpha || contrast(drawing) < edgeContrast*c.tolerance ||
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
// eight neighbours all look, on the backdrop, as the reference does on it, that
// the answer follows the reference around it (see follows), and that such pixels
// connect it to something transparent. The colour alone is not enough: somewhere
// on an old edge or shadow under a new drawing the two meet by chance, and
// writing that back would put a hole in the drawing. The pixels of an untouched
// shadow that border on something the model changed are listed last, from their
// listed neighbours. answered is the result before the backdrop was opened.
func (c *MaskCompositor) untouchedEdges(picture, answered *image.NRGBA) []int {
	width, height := c.base.Rect.Dx(), c.base.Rect.Dy()
	soft := func(index int) bool {
		alpha := c.base.Pix[4*index+3]
		return !c.kept[index] && alpha != 0 && alpha < opaqueAlpha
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
		strays // the same colour, but the answer does not follow the reference
	)
	var known []uint8
	var colours []colourPair
	different := func(index int) bool {
		if known[index] == 0 {
			known[index] = same
			if !c.kept[index] && !c.alike(answered, index, c.tolerance) {
				known[index] = differs
			}
		}
		return known[index] == differs
	}
	var untouched []int
	add := func(index int) {
		if known[index] = strays; c.follows(answered, colours, index) {
			known[index] = listed
			untouched = append(untouched, index)
		}
	}
	list := func(index int) bool {
		if soft(index) && !different(index) && known[index] == same && !around(index, different) {
			add(index)
		}
		return false // look at every neighbour
	}
	for index := range c.kept {
		if !soft(index) || !around(index, seeThrough) {
			continue
		}
		if known == nil {
			known, colours = make([]uint8, len(c.kept)), c.colourPairs(answered)
		}
		next := len(untouched)
		for list(index); next < len(untouched); next++ {
			around(untouched[next], list)
		}
	}
	for _, index := range untouched[:len(untouched):len(untouched)] {
		around(index, func(beside int) bool {
			if soft(beside) && known[beside] == same {
				add(beside)
			}
			return false
		})
	}
	return untouched
}

// alike reports a pixel answered in the colour the reference shows on the backdrop.
// One answered transparent is not, whatever colour is left under it.
func (c *MaskCompositor) alike(answered *image.NRGBA, index, tolerance int) bool {
	if answered.Pix[4*index+3] < opaqueAlpha {
		return false
	}
	seen, stored := answered.Pix[4*index:4*index+3], c.onBackdrop(c.base.Pix[4*index:4*index+4])
	return within(seen[0], stored[0], tolerance) && within(seen[1], stored[1], tolerance) && within(seen[2], stored[2], tolerance)
}

// colourPair is the three channels of a pixel added up, plus one, in the
// reference on the backdrop and in the answer. Only seen is set where the two are
// not alike, and neither where the pixel is kept.
type colourPair struct{ stored, seen uint16 }

func (c *MaskCompositor) colourPairs(answered *image.NRGBA) []colourPair {
	pairs := make([]colourPair, len(c.kept))
	for index, kept := range c.kept {
		if kept {
			continue
		}
		if !c.alike(answered, index, c.tolerance) {
			pairs[index].seen = 1
			continue
		}
		stored, seen := c.onBackdrop(c.base.Pix[4*index:4*index+4]), answered.Pix[4*index:4*index+3]
		pairs[index] = colourPair{
			1 + uint16(stored[0]) + uint16(stored[1]) + uint16(stored[2]),
			1 + uint16(seen[0]) + uint16(seen[1]) + uint16(seen[2]),
		}
	}
	return pairs
}

// follows reports that the answer varies as the reference does around a pixel:
// a flat drawing over a shadow crosses its colour, an untouched shadow, a little
// lighter or noisy, runs along with it. It is the slope of the one on the other
// in each of the four quarters around the pixel, so that beside the edge of a
// drawing one of them holds the drawing alone. All that can tell have to follow:
// in doubt the answer stays, as a light spot is better than a hole. No straight
// line from the pixel may show it flat either (see flatAlong). Where the
// reference is even all around, the colour has to be closer instead. shift is how
// much lighter the answer is than the reference right here, the pixel and its
// neighbours taken together.
func (c *MaskCompositor) follows(answered *image.NRGBA, colours []colourPair, index int) bool {
	x, y := index%c.base.Rect.Dx(), index/c.base.Rect.Dx()
	shift, count := 0, 0
	for besideY := max(y-1, 0); besideY <= min(y+1, c.base.Rect.Dy()-1); besideY++ {
		for besideX := max(x-1, 0); besideX <= min(x+1, c.base.Rect.Dx()-1); besideX++ {
			if pair := colours[besideY*c.base.Rect.Dx()+besideX]; pair.stored != 0 {
				shift += int(pair.seen) - int(pair.stored)
				count++
			}
		}
	}
	shift /= max(count, 1)
	told := false
	for _, turn := range [4]image.Point{{X: 1, Y: 1}, {X: -1, Y: 1}, {X: 1, Y: -1}, {X: -1, Y: -1}} {
		follows, clear := c.quarterFollows(colours, index, shift, turn)
		if clear && !follows {
			return false
		}
		told = told || clear
	}
	if !told {
		return c.alike(answered, index, c.tolerance/paintedShare)
	}
	for _, turn := range ring {
		if c.flatAlong(colours, index, turn) {
			return false
		}
	}
	return true
}

// quarterFollows compares nine pixels to one side, those of another colour left
// out: as close to the pixel as the reference varies enough to tell, wider where
// a shadow is slow. The answer has to rise by a third of the reference. Where
// something of another colour cuts that short, less of a course has to do, and
// the answer has to rise by two thirds of it: a drawing a few steps off the
// shadow would else pass for an even part of it. It does not follow either where a
// third of the pixels are off by another shift than the one here: the wide steps
// reach past a drawing, and what they find there would speak for the drawing.
// Where there is no shift here to speak of, half a tolerance in all, it is the
// other way round: the pixel shows the reference and a drawing further off is
// what strays, so that says nothing about the pixel.
func (c *MaskCompositor) quarterFollows(colours []colourPair, index, shift int, turn image.Point) (follows, clear bool) {
	var faintFollows, faint, cut bool
	shifted := 2*shift > c.tolerance || -2*shift > c.tolerance
	width, height := c.base.Rect.Dx(), c.base.Rect.Dy()
	x, y := index%width, index/width
	for step := 1; step <= farthestStep; step *= 2 {
		var count, astray, sumStored, sumSeen, both, square int
		for down := 0; down <= 2; down++ {
			besideY := y + down*step*turn.Y
			if besideY < 0 || besideY >= height {
				break
			}
			for across := 0; across <= 2; across++ {
				besideX := x + across*step*turn.X
				if besideX < 0 || besideX >= width {
					break
				}
				pair := colours[besideY*width+besideX]
				if pair.stored == 0 {
					cut = cut || pair.seen != 0
					continue
				}
				stored, seen := int(pair.stored), int(pair.seen)
				count++
				if off := seen - stored - shift; shifted && (2*off > 3*c.tolerance || -2*off > 3*c.tolerance) { // half a tolerance a channel
					astray++
				}
				sumStored += stored
				sumSeen += seen
				both += stored * seen
				square += stored * stored
			}
		}
		// Both times count, to stay with integers.
		both, square = both*count-sumStored*sumSeen, square*count-sumStored*sumStored
		if square >= max(clearCourse*count, 1) {
			return 3*both > square && 3*astray < count, true
		}
		if square >= max(clearCourse/8*count, 1) {
			faintFollows, faint = 3*both > 2*square && 3*astray < count, true
		}
	}
	return faintFollows, faint && cut
}

// flatAlong reports that the answer hardly varies on a straight line of three
// pixels where the reference does. The wide steps of a quarter reach over a bar
// drawn across a shadow, and the untouched shadow on both sides of it would
// speak for the bar; the line along the bar holds the bar alone. Less than a
// fifth of the reference's rise is flat: noise of two steps does not come near.
func (c *MaskCompositor) flatAlong(colours []colourPair, index int, turn image.Point) bool {
	width, height := c.base.Rect.Dx(), c.base.Rect.Dy()
	x, y := index%width, index/width
	for step := 1; step <= farthestStep; step *= 2 {
		var count, sumStored, sumSeen, both, square int
		for along := 0; along <= 2; along++ {
			besideX, besideY := x+along*step*turn.X, y+along*step*turn.Y
			if besideX < 0 || besideX >= width || besideY < 0 || besideY >= height {
				break
			}
			pair := colours[besideY*width+besideX]
			if pair.stored == 0 {
				break
			}
			stored, seen := int(pair.stored), int(pair.seen)
			count++
			sumStored += stored
			sumSeen += seen
			both += stored * seen
			square += stored * stored
		}
		if count < 2 {
			return false
		}
		// Both times count, to stay with integers.
		both, square = both*count-sumStored*sumSeen, square*count-sumStored*sumStored
		if square >= clearCourse/2*count {
			return 5*both <= square
		}
	}
	return false
}
