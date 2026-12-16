package imageinspect

// Outline subject of the three-view appearance comparison. SubjectSegments
// picks every pixel that differs from the border colour, so a subject that is
// close to its background in colour (a pale statue on a light grey backdrop)
// comes out as a scatter of pieces with holes, while the same figure's high
// contrast accessories stay whole. Two views of one subject then have
// silhouettes that cannot be compared. The outline reading used here asks a
// different question: which pixels can the background reach from the picture
// edge? Everything it cannot reach is subject, holes included. SubjectSegments
// itself is unchanged and stays the measure of the 3D input gate, the subject
// mask report and CompareSubjects.

import (
	"image"
)

// OutlineSegments reduces one picture to its subject by outline. A picture with
// any transparency uses alpha exactly as SubjectSegments does. Otherwise the
// mean border colour is the background, the background is flood filled from
// every border pixel that is within threshold of it through 4-connected pixels
// that are also within threshold, and every pixel the fill did not reach is
// subject. A subject that touches the picture edge is still subject there: only
// border pixels that look like the background start the fill.
func OutlineSegments(picture *image.NRGBA, threshold float64) Subject {
	width, height := picture.Bounds().Dx(), picture.Bounds().Dy()
	if width <= 0 || height <= 0 || hasTransparency(picture) {
		return SubjectSegments(picture, threshold)
	}
	background, _ := borderBackground(picture)
	return subjectFromMask(picture, outlineMask(picture, background, threshold))
}

// hasTransparency reports whether any pixel is not fully opaque, the test that
// makes SubjectSegments read alpha.
func hasTransparency(picture *image.NRGBA) bool {
	width, height := picture.Bounds().Dx(), picture.Bounds().Dy()
	for y := 0; y < height; y++ {
		row := picture.Pix[y*picture.Stride:]
		for x := 0; x < width; x++ {
			if row[4*x+3] < 255 {
				return true
			}
		}
	}
	return false
}

// outlineMask is the subject mask of a picture without alpha: true for every
// pixel the background fill cannot reach.
func outlineMask(picture *image.NRGBA, background [3]float64, threshold float64) []bool {
	width, height := picture.Bounds().Dx(), picture.Bounds().Dy()
	limit := threshold * threshold
	near := func(x, y int) bool {
		offset := y*picture.Stride + x*4
		return colourDistance(picture.Pix[offset:offset+3], background) <= limit
	}
	reached := make([]bool, width*height)
	stack := make([]int32, 0, 1024)
	push := func(x, y int) {
		index := y*width + x
		if reached[index] || !near(x, y) {
			return
		}
		reached[index] = true
		stack = append(stack, int32(index))
	}
	for x := 0; x < width; x++ {
		push(x, 0)
		push(x, height-1)
	}
	for y := 1; y < height-1; y++ {
		push(0, y)
		push(width-1, y)
	}
	for len(stack) > 0 {
		at := int(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		x, y := at%width, at/width
		if x > 0 {
			push(x-1, y)
		}
		if x < width-1 {
			push(x+1, y)
		}
		if y > 0 {
			push(x, y-1)
		}
		if y < height-1 {
			push(x, y+1)
		}
	}
	mask := reached
	for index := range mask {
		mask[index] = !mask[index]
	}
	return mask
}

// subjectFromMask gathers the facts of a Subject (box, count, ratio, mean
// colour) from a finished mask.
func subjectFromMask(picture *image.NRGBA, mask []bool) Subject {
	width, height := picture.Bounds().Dx(), picture.Bounds().Dy()
	subject := Subject{Width: width, Height: height, Mask: mask, Box: [4]int{0, 0, -1, -1}}
	var sum [3]float64
	x0, y0, x1, y1 := width, height, -1, -1
	for y := 0; y < height; y++ {
		row := picture.Pix[y*picture.Stride:]
		for x := 0; x < width; x++ {
			if !mask[y*width+x] {
				continue
			}
			subject.Pixels++
			sum[0] += float64(row[4*x])
			sum[1] += float64(row[4*x+1])
			sum[2] += float64(row[4*x+2])
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		}
	}
	if subject.Pixels > 0 {
		subject.HasSubject = true
		subject.Box = [4]int{x0, y0, x1, y1}
		subject.Mean = [3]float64{sum[0] / float64(subject.Pixels), sum[1] / float64(subject.Pixels), sum[2] / float64(subject.Pixels)}
		subject.Ratio = float64(subject.Pixels) / float64(width*height)
	}
	return subject
}

// OutlineReading is one picture read for the three-view consistency check.
// Report and Appearance are the outline reading; DistanceReport and
// DistanceAppearance are the same picture read as Inspect and MeasureAppearance
// read it, before the outline existed. FellBack says the outline could not be
// trusted for this picture (outlineAbsorbsBackdrop): Report and Appearance are
// then the distance readings too. Two views compared with each other must be
// read by one rule, so a caller comparing a view that fell back with one that
// did not compares both distance readings.
type OutlineReading struct {
	Report             Report
	Appearance         Appearance
	DistanceReport     Report
	DistanceAppearance Appearance
	FellBack           bool
}

// MeasureOutline decodes one picture once and reads it by outline: the geometry
// Report whose subject facts (ratio, box, edge contact, components) follow the
// outline mask, and the Appearance whose ratio, parts and silhouette follow the
// same mask. It exists for the three-view consistency check, which compares
// views of one subject and so needs both views' subjects judged by the same
// rule; the 3D input gate and every other caller keep Inspect and
// MeasureAppearance.
//
// The outline assumes one backdrop colour. When it plainly absorbed a backdrop
// that is a gradient or two tones (outlineAbsorbsBackdrop), the picture is read
// by the distance rule instead. A deviation confined to a stretch of the border
// (a corner vignette, border noise) does not trigger this and is still read as
// subject; docs/architecture/07-generation-processing.md lists it as a known
// limitation.
//
// The palette is the one measurement that does not follow the outline. A pale
// subject's outline holds many pixels that are close to the backdrop in colour,
// and whether such a pixel reaches the palette's minimum share varies from view
// to view; a colour that comes and goes would read as a colour change. The
// palette therefore stays on the pixels that stand out from the background by
// options.SubjectThreshold (inside the outline), as MeasureAppearance reads it.
func MeasureOutline(data []byte, limits Limits, options AppearanceOptions) (OutlineReading, error) {
	picture, format, err := decodeNRGBA(data, limits)
	if err != nil {
		return OutlineReading{}, err
	}
	threshold := options.OutlineThreshold
	if threshold <= 0 {
		threshold = options.SubjectThreshold
	}
	// One fill per picture: the report reads the same mask the appearance does.
	outline := OutlineSegments(picture, threshold)
	distance := SubjectSegments(picture, options.SubjectThreshold)
	// The picture as it was read before the outline existed: the geometry
	// report by Inspect's own rule (nil outline), the appearance by
	// SubjectThreshold.
	reading := OutlineReading{
		DistanceReport:     inspectDecoded(picture, format, Requirements{}, nil),
		DistanceAppearance: measureAppearance(picture, distance, distance, options),
	}
	if outlineAbsorbsBackdrop(picture.Bounds().Dx(), picture.Bounds().Dy(), outline.Mask, distance.Mask) {
		// The backdrop is not one colour, so the fill left part of it
		// standing and the outline read it as subject.
		reading.Report, reading.Appearance, reading.FellBack = reading.DistanceReport, reading.DistanceAppearance, true
		return reading, nil
	}
	reading.Report = inspectDecoded(picture, format, Requirements{}, outline.Mask)
	// No pixel standing out by SubjectThreshold leaves the palette empty, so
	// CompareAppearance skips it rather than set this view's pale outline
	// pixels against another view's high-contrast ones.
	colour := intersectSubjects(picture, outline, distance)
	reading.Appearance = measureAppearance(picture, outline, colour, options)
	return reading, nil
}

// outlineBackdropShare is the share of one picture side that the outline may
// claim as subject while the distance rule calls it background. The mean border
// colour stands for the backdrop because most of every side is backdrop, so an
// outline that takes most of a side for subject has been fooled by a backdrop
// that is not one colour (a gradient, or two tones), whose far end lies more
// than the fill distance from the mean and is never reached. A pale subject
// cropped by the edge claims only the stretch it covers; one that fills most
// of a side is read by the distance rule too, as before the outline existed.
const outlineBackdropShare = 0.5

// outlineAbsorbsBackdrop reports whether, on any one of the four sides, more
// than outlineBackdropShare of the pixels are subject by outline and background
// by distance. A subject that the distance rule also sees at the edge does not
// count, so a genuinely cropped subject keeps its outline reading.
func outlineAbsorbsBackdrop(width, height int, outline, distance []bool) bool {
	if width <= 0 || height <= 0 || len(outline) != width*height || len(distance) != len(outline) {
		return false
	}
	side := func(count int, index func(at int) int) bool {
		absorbed := 0
		for at := 0; at < count; at++ {
			if i := index(at); outline[i] && !distance[i] {
				absorbed++
			}
		}
		return float64(absorbed) > outlineBackdropShare*float64(count)
	}
	return side(width, func(at int) int { return at }) ||
		side(width, func(at int) int { return (height-1)*width + at }) ||
		side(height, func(at int) int { return at * width }) ||
		side(height, func(at int) int { return at*width + width - 1 })
}

// intersectSubjects is the subject of the pixels both subjects hold.
func intersectSubjects(picture *image.NRGBA, first, second Subject) Subject {
	mask := make([]bool, len(first.Mask))
	for index := range mask {
		mask[index] = first.Mask[index] && second.Mask[index]
	}
	return subjectFromMask(picture, mask)
}
