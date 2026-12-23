package fakeupstream

import (
	"math"
	"slices"
)

// One part taken out of a flat reference (#1316).
//
// A real chat model that splits a flat colour-block picture compares each part
// with the original. The shaded solids of subject_shapes.go are another art
// style, so it rightly rejected every one of them, and nothing after the first
// drawing could be sampled. A reference made of flat colours therefore gives
// its own pixels for the part the prompt names, and a flat silhouette in its own
// colours when the part cannot be told for sure. Everything is read from the
// areas of one colour and where they lie on a standing figure; a shaded picture
// or a photograph is no flat reference and keeps the shaded solids. This is
// constructed and stands for no real model's segmentation.

const (
	// maxFlatColours is how many colours a flat reference may be made of, and
	// flatTolerance how far a pixel may be from the one it belongs to.
	maxFlatColours = 12
	flatTolerance  = 10
	// minFlatShare is the share of the subject those colours must cover, and
	// minExactShare the share within flatNoise of them (what a JPEG adds). Shading
	// runs through all the values between two colours, so it fails the second.
	minFlatShare  = 0.9
	flatNoise     = 4
	minExactShare = 0.85
	// minAreaShare is the share of the subject an area must have to be a part.
	minAreaShare = 0.003
	// namedColourReach is how far an area may be from the colour a prompt names,
	// and namedColourGap how much farther the next colour must be.
	namedColourReach = 75
	namedColourGap   = 15
)

// flatArea is one connected area of one colour. Its box is inclusive, in pixels
// of the reference; centreX runs from -0.5 to 0.5 over the subject's width and
// centreY from 0 to 1 over its height.
type flatArea struct {
	label, size      int
	colour           [3]float64
	x0, y0, x1, y1   int
	centreX, centreY float64
}

func (a *flatArea) width() int  { return a.x1 - a.x0 + 1 }
func (a *flatArea) height() int { return a.y1 - a.y0 + 1 }

// elongation is the longer side of the box over the shorter one.
func (a *flatArea) elongation() float64 {
	return float64(max(a.width(), a.height())) / float64(min(a.width(), a.height()))
}

// flatReference is a reference made of a few flat colours.
type flatReference struct {
	*referenceSubject
	palette [][3]float64
	// labels names the area of each pixel: its number from 1, 0 outside all.
	labels []int
	areas  []*flatArea
	// all also holds the areas too small to be a part of their own (an eye).
	all []*flatArea
}

// flatReferenceOf reads a reference and its subject as a flat picture; nil when
// it is none.
func flatReferenceOf(reference string, subject *referenceSubject) *flatReference {
	if subject.whole {
		return nil
	}
	// cutOut takes a hard edge between two colours of the rim for a mixed pixel.
	// A pixel that is one of the flat colours is no mixture, so it is read, and
	// kept, as the picture has it.
	source := decodeRaster([]byte(reference), maxReferenceSide)
	out := &flatReference{referenceSubject: subject}
	belongs := make([]int, subject.width*subject.height) // palette index from 1
	total, covered, exact := 0, 0, 0
	for index := range belongs {
		if subject.pix[4*index+3] == 0 {
			copy(source.pix[4*index:], []byte{0, 0, 0, 0})
		}
		if source.pix[4*index+3] >= 128 {
			total++
		}
	}
	for len(out.palette) < maxFlatColours {
		// The mean of the most common bin of the pixels no colour has yet.
		var counts [4096]int
		var sums [4096][3]float64
		best := 0
		for index, owner := range belongs {
			pixel := source.pix[4*index : 4*index+4]
			if owner != 0 || pixel[3] < 128 {
				continue
			}
			bin := int(pixel[0]>>4)<<8 | int(pixel[1]>>4)<<4 | int(pixel[2]>>4)
			counts[bin]++
			for channel := range sums[bin] {
				sums[bin][channel] += float64(pixel[channel])
			}
			if counts[bin] > counts[best] {
				best = bin
			}
		}
		if float64(counts[best]) < minAreaShare*float64(total) || counts[best] == 0 {
			break
		}
		colour := sums[best]
		for channel := range colour {
			colour[channel] /= float64(counts[best])
		}
		out.palette = append(out.palette, colour)
		for index, owner := range belongs {
			pixel := source.pix[4*index : 4*index+4]
			if owner != 0 || pixel[3] < 128 {
				continue
			}
			if away := distance(colour, [3]float64{float64(pixel[0]), float64(pixel[1]), float64(pixel[2])}); away <= flatTolerance {
				belongs[index] = len(out.palette)
				covered++
				if away <= flatNoise {
					exact++
				}
			}
		}
	}
	if total == 0 || float64(covered) < minFlatShare*float64(total) || float64(exact) < minExactShare*float64(total) {
		return nil
	}
	for index, owner := range belongs {
		if owner != 0 {
			copy(subject.pix[4*index:], source.pix[4*index:4*index+4])
		}
	}
	out.findAreas(belongs, total)
	return out
}

// findAreas joins the neighbouring pixels of one colour.
func (f *flatReference) findAreas(belongs []int, total int) {
	f.labels = make([]int, len(belongs))
	var stack []int
	for start, owner := range belongs {
		if owner == 0 || f.labels[start] != 0 {
			continue
		}
		area := &flatArea{label: len(f.all) + 1, colour: f.palette[owner-1], x0: f.width, y0: f.height}
		sumX, sumY := 0, 0
		visit := func(index int) {
			if belongs[index] == owner && f.labels[index] == 0 {
				f.labels[index] = area.label
				stack = append(stack, index)
			}
		}
		visit(start)
		for len(stack) > 0 {
			index := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := index%f.width, index/f.width
			area.size++
			sumX, sumY = sumX+x, sumY+y
			area.x0, area.y0, area.x1, area.y1 = min(area.x0, x), min(area.y0, y), max(area.x1, x), max(area.y1, y)
			if x > 0 {
				visit(index - 1)
			}
			if x < f.width-1 {
				visit(index + 1)
			}
			if y > 0 {
				visit(index - f.width)
			}
			if y < f.height-1 {
				visit(index + f.width)
			}
		}
		area.centreX = (float64(sumX)/float64(area.size)-float64(f.x0))/float64(f.x1-f.x0+1) - 0.5
		area.centreY = (float64(sumY)/float64(area.size) - float64(f.y0)) / float64(f.y1-f.y0+1)
		f.all = append(f.all, area)
		if float64(area.size) >= minAreaShare*float64(total) {
			f.areas = append(f.areas, area)
		}
	}
}

// largest is the largest area that fits, or nil.
func (f *flatReference) largest(fits func(*flatArea) bool) *flatArea {
	var best *flatArea
	for _, area := range f.areas {
		if fits(area) && (best == nil || area.size > best.size) {
			best = area
		}
	}
	return best
}

// figure finds the parts of a standing figure by where its areas lie. A part it
// does not find is missing from the map.
func (f *flatReference) figure() map[string][]*flatArea {
	found := map[string][]*flatArea{}
	taken := map[*flatArea]bool{}
	take := func(shape string, areas ...*flatArea) {
		for _, area := range areas {
			if area != nil {
				found[shape] = append(found[shape], area)
				taken[area] = true
			}
		}
	}
	central := func(area *flatArea, reach float64) bool { return math.Abs(area.centreX) <= reach }

	torso := f.largest(func(area *flatArea) bool { return central(area, 0.15) && area.centreY > 0.28 && area.centreY < 0.65 })
	if torso == nil {
		return found
	}
	take("top", torso)
	// The two largest areas above the torso are the head and the hair; the hair
	// reaches higher, or sits higher when both start at one height.
	above := func(area *flatArea) bool { return !taken[area] && central(area, 0.2) && area.centreY < 0.3 }
	head := f.largest(above)
	hair := f.largest(func(area *flatArea) bool { return above(area) && area != head })
	if head != nil && hair != nil {
		lead := float64(hair.y0-head.y0) / float64(f.y1-f.y0+1)
		if lead > 0.03 || (lead > -0.03 && hair.centreY > head.centreY) {
			head, hair = hair, head
		}
	}
	take("head", head)
	take("hair", hair)
	if hair != nil {
		// A round face in front can cut the hair in two.
		for _, area := range f.areas {
			if above(area) && distance(area.colour, hair.colour) <= flatTolerance {
				take("hair", area)
			}
		}
	}
	// An arm hangs right beside the torso; what is farther out is held or worn.
	reach := max(2, (f.x1-f.x0+1)*3/100)
	for _, left := range []bool{true, false} {
		take("arm", f.largest(func(area *flatArea) bool {
			gap := area.x0 - torso.x1 - 1
			if left {
				gap = torso.x0 - area.x1 - 1
			}
			return !taken[area] && (area.centreX < 0) == left && gap >= -reach && gap <= reach &&
				area.centreY > 0.25 && area.centreY < 0.7 && area.height() > area.width()
		}))
	}
	low := func(area *flatArea) bool {
		return !taken[area] && central(area, 0.3) && area.y0 >= torso.y0+torso.height()/2
	}
	for _, area := range f.areas {
		if low(area) && float64(area.y0-f.y0) >= 0.85*float64(f.y1-f.y0+1) {
			take("shoe", area)
		}
	}
	if first := f.largest(low); first != nil {
		take("pants", first)
		take("pants", f.largest(func(area *flatArea) bool {
			return low(area) && distance(area.colour, first.colour) <= 2*flatTolerance && (area.centreX < 0) != (first.centreX < 0) &&
				2*area.size > first.size
		}))
	}
	return found
}

// besideShapes are the things a figure holds or wears at its side: a side alone
// can name one of them.
var besideShapes = []string{"sword", "staff", "gun", "bow", "axe", "hammer", "shield", "bag", "cape", "wings"}

// areasOf are the areas of the part a scene asks for; none when they cannot be
// told for sure.
func (f *flatReference) areasOf(scene pictureScene) []*flatArea {
	onSide := func(areas []*flatArea) []*flatArea {
		return slices.DeleteFunc(slices.Clone(areas), func(area *flatArea) bool {
			return scene.side != "" && (area.centreX < 0) != (scene.side == ViewLeft)
		})
	}
	figure := f.figure()
	if scene.known {
		switch scene.shape {
		case "arm", "pants", "shoe":
			if areas := figure[scene.shape]; scene.side == "" || len(areas) > 1 {
				return onSide(areas)
			}
			return nil
		case "hair", "head", "top":
			return slices.Concat(figure[scene.shape], figure[scene.also])
		}
	}
	// Anything else is an area no part of the figure claims, told by its colour
	// or its side; a prompt that only says "the blue rectangle" may mean any.
	free := slices.DeleteFunc(slices.Clone(f.areas), func(area *flatArea) bool {
		for _, claimed := range figure {
			if slices.Contains(claimed, area) {
				return true
			}
		}
		return false
	})
	if scene.named {
		if areas := byColour(onSide(free), scene.wanted); len(areas) > 0 || scene.known {
			return sole(areas)
		}
		areas := byColour(onSide(f.areas), scene.wanted)
		for _, claimed := range figure {
			// Hair cut in two by the face, or both legs, are one part.
			if len(areas) > 1 && !slices.ContainsFunc(areas, func(area *flatArea) bool { return !slices.Contains(claimed, area) }) {
				return areas
			}
		}
		return sole(areas)
	}
	if !scene.known || !slices.Contains(besideShapes, scene.shape) {
		return nil
	}
	if scene.side != "" {
		return sole(onSide(free))
	}
	if scene.shape == "sword" || scene.shape == "staff" {
		slices.SortStableFunc(free, func(a, b *flatArea) int {
			return int(math.Copysign(1, b.elongation()-a.elongation()))
		})
		if len(free) > 0 && free[0].elongation() >= 4 && (len(free) == 1 || free[0].elongation() >= 1.5*free[1].elongation()) {
			return free[:1]
		}
	}
	return nil
}

func sole(areas []*flatArea) []*flatArea {
	if len(areas) != 1 {
		return nil
	}
	return areas
}

// byColour are the areas nearest to a named colour.
func byColour(areas []*flatArea, rgb [3]uint8) []*flatArea {
	nearest := math.Inf(1)
	for _, area := range areas {
		nearest = math.Min(nearest, distance(area.colour, floats(rgb)))
	}
	if nearest > namedColourReach {
		return nil
	}
	return slices.DeleteFunc(areas, func(area *flatArea) bool { return distance(area.colour, floats(rgb)) > nearest+namedColourGap })
}

// holderOf is the smallest area with inner well inside its box, or nil: the
// eyes are in the box of long hair too, but they are the face's.
func (f *flatReference) holderOf(inner *flatArea) *flatArea {
	var best *flatArea
	for _, area := range f.areas {
		if 6*inner.size < area.size && inner.x0 > area.x0 && inner.x1 < area.x1 && inner.y0 > area.y0 && inner.y1 < area.y1 &&
			(best == nil || area.size < best.size) {
			best = area
		}
	}
	return best
}

// partOf is the part of the reference a scene asks for, its own pixels on
// nothing; nil when it cannot be told for sure.
func (f *flatReference) partOf(scene pictureScene) *referenceSubject {
	areas := f.areasOf(scene)
	if len(areas) == 0 {
		return nil
	}
	wanted := map[int]bool{}
	for _, area := range areas {
		wanted[area.label] = true
		// What lies inside the part belongs to it: the eyes of a face, a button.
		for _, inner := range f.all {
			for holder := f.holderOf(inner); holder != nil; holder = f.holderOf(holder) {
				if holder == area {
					wanted[inner.label] = true
				}
			}
		}
	}
	marked := make([]bool, len(f.labels))
	for index, label := range f.labels {
		marked[index] = wanted[label]
	}
	part := &raster{width: f.width, height: f.height, pix: slices.Clone(f.pix)}
	for y := 0; y < f.height; y++ {
		for x := 0; x < f.width; x++ {
			index := y*f.width + x
			// A mixed pixel of the rim belongs to no area; it stays with the part it
			// touches, so an outline keeps its soft edge.
			if !marked[index] && (f.labels[index] != 0 || !f.touches(marked, x, y)) {
				copy(part.pix[4*index:], []byte{0, 0, 0, 0})
			}
		}
	}
	return (&referenceSubject{raster: part}).boxed()
}

// colourOf is the colour of a part that is drawn because the reference does not
// give it: the reference's colour nearest to the named one, the one found where
// the part sits, or any of them for a thing nothing is known of.
func (f *flatReference) colourOf(scene pictureScene) [3]float64 {
	if scene.named {
		if colour := nearest(f.palette, floats(scene.wanted)); distance(colour, floats(scene.wanted)) <= namedColourReach {
			return colour
		}
		return floats(scene.wanted)
	}
	if scene.known {
		return nearest(f.palette, f.colourAt(subjectShapes[scene.shape].anchor))
	}
	return f.palette[int(scene.tint)%len(f.palette)]
}
