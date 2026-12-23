package fakeupstream

import "math"

// paint is a part's colour relative to the subject's colour.
type paint struct {
	// scale multiplies the subject's colour; light then mixes in white. A paint
	// with fixed set ignores the subject's colour.
	scale, light float64
	fixed        *[3]float64
}

func (p paint) of(tone [3]float64) [3]float64 {
	if p.fixed != nil {
		return *p.fixed
	}
	var out [3]float64
	for channel := range out {
		out[channel] = tone[channel]*p.scale*(1-p.light) + 225*p.light
	}
	return out
}

func fixedPaint(red, green, blue float64) paint { return paint{fixed: &[3]float64{red, green, blue}} }

var (
	base  = paint{scale: 1}
	dark  = paint{scale: 0.62}
	light = paint{scale: 1, light: 0.45}
	skin  = fixedPaint(214, 168, 138)
	brown = fixedPaint(112, 74, 46)
	metal = fixedPaint(150, 158, 170)
	ink   = fixedPaint(44, 42, 50)
	glass = fixedPaint(120, 160, 184)
	leaf  = fixedPaint(70, 134, 66)
)

// readable keeps a subject colour apart from the backdrop it stands on, so a
// white hat on white is still a subject.
func readable(colour, top, bottom [3]float64) [3]float64 {
	for channel := range colour { // room for the highlight, 1.1 times the tone
		colour[channel] = math.Max(26, math.Min(206, colour[channel]))
	}
	luma := func(c [3]float64) float64 { return 0.299*c[0] + 0.587*c[1] + 0.114*c[2] }
	for range 4 {
		near := math.Min(distance(colour, top), distance(colour, bottom))
		if near >= 80 {
			break
		}
		for channel := range colour {
			if luma(top) > 100 {
				colour[channel] *= 0.8
			} else {
				colour[channel] = colour[channel]*0.6 + 90
			}
		}
	}
	return colour
}

func distance(a, b [3]float64) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}

// variantTone is the subject's colour in the variant-th picture of an answer:
// a little darker each time, so n>1 candidates differ byte for byte.
func variantTone(colour [3]float64, variant int) [3]float64 {
	for channel := range colour {
		colour[channel] *= 1 - 0.018*float64(toneIndex(variant))
	}
	return colour
}

// subjectShape is one thing the fake can draw.
type subjectShape struct {
	// colour is its colour when neither the prompt nor a reference gives one.
	colour [3]uint8
	// anchor is where it sits on a character, as a share of the character's
	// height from the top: the colour of a part drawn from a reference is read
	// there.
	anchor float64
	parts  []figurePart
	// drawView draws it for a view, where a view changes more than the angle.
	drawView func(view string) []figurePart
}

func (shape subjectShape) draw(view string) []figurePart {
	if shape.drawView != nil {
		return shape.drawView(view)
	}
	return shape.parts
}

func limb(ax, ay, bx, by, radius, end float64, p paint) figurePart {
	return figurePart{ax: ax, ay: ay, bx: bx, by: by, radius: radius, end: end, paint: p}
}

func ball(x, y, radius float64, p paint) figurePart { return limb(x, y, x, y, radius, radius, p) }

func poly(p paint, points ...[2]float64) figurePart { return figurePart{points: points, paint: p} }

func rect(x0, y0, x1, y1 float64, p paint) figurePart {
	return poly(p, [2]float64{x0, y0}, [2]float64{x1, y0}, [2]float64{x1, y1}, [2]float64{x0, y1})
}

// spokes is a polygon whose points alternate between two radii (a star), or a
// regular one when they are equal.
func spokes(p paint, points int, outer, inner float64) figurePart {
	corners := make([][2]float64, points)
	for index := range corners {
		radius := outer
		if index%2 == 1 {
			radius = inner
		}
		angle := 2*math.Pi*float64(index)/float64(points) - math.Pi/2
		corners[index] = [2]float64{radius * math.Cos(angle), radius * math.Sin(angle)}
	}
	return poly(p, corners...)
}

// character is a standing figure in an A pose. The front has a face, the back
// has hair where the face was, a side has one eye and its nose ahead.
func character(view string) []figurePart {
	parts := []figurePart{
		limb(-0.10, 0.60, -0.14, 0.92, 0.075, 0.055, dark), limb(0.10, 0.60, 0.14, 0.92, 0.075, 0.055, dark),
		limb(-0.14, 0.955, -0.18, 0.965, 0.045, 0.04, ink), limb(0.14, 0.955, 0.18, 0.965, 0.045, 0.04, ink),
		limb(-0.14, 0.35, -0.29, 0.56, 0.055, 0.045, base), limb(0.14, 0.35, 0.29, 0.56, 0.055, 0.045, base),
		ball(-0.31, 0.595, 0.042, skin), ball(0.31, 0.595, 0.042, skin),
		limb(0, 0.24, 0, 0.32, 0.05, 0.05, skin),
		poly(base, [2]float64{-0.17, 0.30}, [2]float64{0.17, 0.30}, [2]float64{0.14, 0.62}, [2]float64{-0.14, 0.62}),
		rect(-0.147, 0.54, 0.147, 0.575, ink),
	}
	hair := []figurePart{ball(0, 0.135, 0.135, brown)}
	switch view {
	case ViewBack:
		return append(parts, append(hair, limb(-0.05, 0.16, -0.05, 0.27, 0.085, 0.06, brown), limb(0.05, 0.16, 0.05, 0.27, 0.085, 0.06, brown))...)
	case ViewLeft, ViewRight:
		return append(parts, append(hair, ball(-0.03, 0.165, 0.108, skin), ball(-0.09, 0.155, 0.017, ink), ball(-0.145, 0.185, 0.02, skin))...)
	}
	return append(parts, append(hair, ball(0, 0.165, 0.108, skin),
		ball(-0.042, 0.158, 0.015, ink), ball(0.042, 0.158, 0.015, ink), limb(-0.025, 0.215, 0.025, 0.215, 0.007, 0.007, fixedPaint(168, 76, 72)))...)
}

func robot(view string) []figurePart {
	parts := []figurePart{
		rect(-0.16, 0.62, -0.05, 0.96, dark), rect(0.05, 0.62, 0.16, 0.96, dark),
		rect(-0.20, 0.92, -0.03, 1, ink), rect(0.03, 0.92, 0.20, 1, ink),
		limb(-0.22, 0.36, -0.30, 0.62, 0.05, 0.05, dark), limb(0.22, 0.36, 0.30, 0.62, 0.05, 0.05, dark),
		rect(-0.05, 0.2, 0.05, 0.34, ink), rect(-0.22, 0.30, 0.22, 0.66, base), rect(-0.14, 0.03, 0.14, 0.25, light),
		limb(0, 0.04, 0, -0.03, 0.012, 0.012, ink), ball(0, -0.04, 0.025, fixedPaint(200, 60, 52)),
	}
	if view == ViewBack {
		return append(parts, rect(-0.12, 0.36, 0.12, 0.56, dark))
	}
	return append(parts, ball(-0.06, 0.13, 0.028, glass), ball(0.06, 0.13, 0.028, glass), rect(-0.12, 0.38, 0.12, 0.50, glass))
}

// beast is a four-legged animal seen from its left, drawn in its own colour.
func beast(extra ...figurePart) []figurePart {
	parts := []figurePart{
		limb(-0.24, 0.55, -0.25, 0.88, 0.055, 0.045, dark), limb(0.26, 0.55, 0.27, 0.88, 0.055, 0.045, dark),
		limb(-0.16, 0.55, -0.16, 0.90, 0.06, 0.05, base), limb(0.19, 0.55, 0.19, 0.90, 0.06, 0.05, base),
		limb(-0.18, 0.48, 0.20, 0.48, 0.15, 0.145, base),
	}
	return append(parts, extra...)
}

func pet(ears ...figurePart) []figurePart {
	parts := beast(limb(0.30, 0.42, 0.45, 0.20, 0.035, 0.025, base), limb(-0.24, 0.42, -0.32, 0.30, 0.10, 0.11, base))
	parts = append(parts, ears...)
	return append(parts, ball(-0.34, 0.27, 0.14, base), ball(-0.43, 0.32, 0.062, light), ball(-0.485, 0.30, 0.022, ink), ball(-0.38, 0.235, 0.019, ink))
}

var subjectShapes = map[string]subjectShape{
	shapeCharacter: {colour: [3]uint8{58, 104, 176}, anchor: 0.45, drawView: character},
	shapeRobot:     {colour: [3]uint8{96, 132, 168}, anchor: 0.45, drawView: robot},
	"hat": {colour: [3]uint8{118, 66, 158}, anchor: 0.04, parts: []figurePart{
		limb(-0.42, 0.62, 0.42, 0.62, 0.085, 0.085, dark),
		poly(base, [2]float64{-0.27, 0.62}, [2]float64{-0.22, 0.16}, [2]float64{-0.10, 0.10}, [2]float64{0, 0.14}, [2]float64{0.10, 0.10}, [2]float64{0.22, 0.16}, [2]float64{0.27, 0.62}),
		rect(-0.267, 0.48, 0.267, 0.60, light)}},
	"helmet": {colour: [3]uint8{120, 132, 150}, anchor: 0.05, parts: []figurePart{
		ball(0, 0.42, 0.36, base), rect(-0.36, 0.42, 0.36, 0.84, base), rect(-0.29, 0.40, 0.29, 0.50, ink), rect(-0.045, 0.40, 0.045, 0.84, ink), limb(0, 0.02, 0, 0.24, 0.05, 0.03, fixedPaint(188, 52, 48))}},
	"hair": {colour: [3]uint8{124, 78, 44}, anchor: 0.05, parts: []figurePart{
		limb(-0.24, 0.30, -0.36, 0.88, 0.14, 0.05, dark), limb(0.24, 0.30, 0.36, 0.88, 0.14, 0.05, dark), ball(0, 0.32, 0.32, base),
		limb(-0.05, 0.08, -0.26, 0.52, 0.09, 0.03, base), limb(-0.02, 0.08, -0.09, 0.54, 0.09, 0.03, base), limb(0.02, 0.08, 0.09, 0.54, 0.09, 0.03, base), limb(0.05, 0.08, 0.26, 0.52, 0.09, 0.03, base)}},
	"head": {colour: [3]uint8{122, 78, 46}, anchor: 0.05, parts: []figurePart{
		limb(0, 0.78, 0, 0.98, 0.11, 0.13, skin), ball(0, 0.38, 0.38, base), limb(0, 0.46, 0, 0.60, 0.31, 0.23, skin),
		ball(-0.12, 0.46, 0.042, ink), ball(0.12, 0.46, 0.042, ink), ball(0, 0.57, 0.03, fixedPaint(190, 140, 112)), limb(-0.07, 0.69, 0.07, 0.69, 0.017, 0.017, fixedPaint(168, 76, 72))}},
	"mask": {colour: [3]uint8{186, 60, 56}, anchor: 0.12, parts: []figurePart{
		poly(base, [2]float64{-0.36, 0.05}, [2]float64{0, 0}, [2]float64{0.36, 0.05}, [2]float64{0.34, 0.50}, [2]float64{0.14, 0.86}, [2]float64{-0.14, 0.86}, [2]float64{-0.34, 0.50}),
		limb(-0.22, 0.34, -0.10, 0.37, 0.05, 0.05, ink), limb(0.22, 0.34, 0.10, 0.37, 0.05, 0.05, ink), limb(-0.10, 0.66, 0.10, 0.66, 0.03, 0.03, ink)}},
	"glasses": {colour: [3]uint8{52, 54, 66}, anchor: 0.14, parts: []figurePart{
		limb(-0.50, 0.12, -0.40, 0.20, 0.035, 0.035, base), limb(0.50, 0.12, 0.40, 0.20, 0.035, 0.035, base), limb(-0.12, 0.2, 0.12, 0.2, 0.035, 0.035, base),
		ball(-0.26, 0.26, 0.20, base), ball(0.26, 0.26, 0.20, base), ball(-0.26, 0.26, 0.15, glass), ball(0.26, 0.26, 0.15, glass)}},
	"top": {colour: [3]uint8{54, 116, 176}, anchor: 0.42, parts: []figurePart{
		limb(-0.24, 0.16, -0.48, 0.60, 0.11, 0.08, dark), limb(0.24, 0.16, 0.48, 0.60, 0.11, 0.08, dark),
		poly(base, [2]float64{-0.30, 0.06}, [2]float64{-0.10, 0}, [2]float64{0, 0.08}, [2]float64{0.10, 0}, [2]float64{0.30, 0.06}, [2]float64{0.28, 0.82}, [2]float64{-0.28, 0.82}),
		rect(-0.012, 0.09, 0.012, 0.82, ink), ball(0.05, 0.26, 0.02, light), ball(0.05, 0.44, 0.02, light), ball(0.05, 0.62, 0.02, light)}},
	"dress": {colour: [3]uint8{200, 78, 122}, anchor: 0.55, parts: []figurePart{
		limb(-0.16, 0.12, -0.28, 0.26, 0.07, 0.055, dark), limb(0.16, 0.12, 0.28, 0.26, 0.07, 0.055, dark),
		poly(base, [2]float64{-0.17, 0.04}, [2]float64{0.17, 0.04}, [2]float64{0.13, 0.40}, [2]float64{0.42, 0.98}, [2]float64{-0.42, 0.98}, [2]float64{-0.13, 0.40}),
		rect(-0.135, 0.36, 0.135, 0.43, light)}},
	"pants": {colour: [3]uint8{58, 78, 128}, anchor: 0.74, parts: []figurePart{
		poly(base, [2]float64{-0.24, 0}, [2]float64{0.24, 0}, [2]float64{0.33, 0.98}, [2]float64{0.08, 0.98}, [2]float64{0, 0.36}, [2]float64{-0.08, 0.98}, [2]float64{-0.33, 0.98}),
		rect(-0.243, 0, 0.243, 0.08, dark), rect(-0.012, 0.08, 0.012, 0.30, ink)}},
	"shoe": {colour: [3]uint8{188, 62, 48}, anchor: 0.97, parts: []figurePart{
		limb(-0.36, 0.50, 0.20, 0.46, 0.13, 0.15, base),
		poly(base, [2]float64{0, 0.06}, [2]float64{0.35, 0.06}, [2]float64{0.35, 0.56}, [2]float64{-0.24, 0.56}, [2]float64{-0.24, 0.40}, [2]float64{-0.02, 0.32}),
		limb(-0.46, 0.63, 0.34, 0.63, 0.05, 0.05, fixedPaint(178, 174, 166)), limb(-0.14, 0.32, -0.06, 0.42, 0.018, 0.018, light), limb(-0.06, 0.26, 0.03, 0.35, 0.018, 0.018, light), rect(0, 0.06, 0.35, 0.14, dark)}},
	"glove": {colour: [3]uint8{168, 112, 58}, anchor: 0.60, parts: []figurePart{
		limb(-0.17, 0.44, -0.22, 0.14, 0.065, 0.055, base), limb(-0.05, 0.40, -0.07, 0.06, 0.065, 0.055, base), limb(0.07, 0.40, 0.08, 0.08, 0.065, 0.055, base), limb(0.18, 0.44, 0.22, 0.18, 0.06, 0.05, base),
		limb(-0.18, 0.62, -0.38, 0.42, 0.075, 0.06, base), limb(0, 0.50, 0, 0.62, 0.23, 0.20, base), rect(-0.22, 0.76, 0.22, 0.98, dark)}},
	"arm": {colour: [3]uint8{72, 130, 122}, anchor: 0.45, parts: []figurePart{
		limb(-0.10, 0.12, 0.02, 0.50, 0.13, 0.10, base), limb(0.02, 0.50, 0.22, 0.80, 0.10, 0.08, base), limb(0.23, 0.82, 0.27, 0.88, 0.085, 0.085, dark), ball(0.33, 0.96, 0.08, skin)}},
	"cape": {colour: [3]uint8{172, 38, 52}, anchor: 0.50, parts: []figurePart{
		poly(base, [2]float64{-0.17, 0.02}, [2]float64{0.17, 0.02}, [2]float64{0.42, 0.96}, [2]float64{0.21, 0.88}, [2]float64{0, 0.98}, [2]float64{-0.21, 0.88}, [2]float64{-0.42, 0.96}),
		limb(-0.07, 0.10, -0.19, 0.84, 0.018, 0.03, dark), limb(0.07, 0.10, 0.19, 0.84, 0.018, 0.03, dark), limb(-0.15, 0.05, 0.15, 0.05, 0.05, 0.05, light), ball(0, 0.06, 0.05, fixedPaint(206, 164, 56))}},
	"belt": {colour: [3]uint8{122, 76, 42}, anchor: 0.55, parts: []figurePart{
		limb(-0.52, 0.18, 0, 0.28, 0.11, 0.11, base), limb(0, 0.28, 0.52, 0.18, 0.11, 0.11, base), rect(-0.16, 0.12, 0.16, 0.44, fixedPaint(206, 164, 56)), rect(-0.09, 0.19, 0.09, 0.37, dark), rect(-0.10, 0.265, 0.13, 0.295, metal)}},
	"bag": {colour: [3]uint8{84, 128, 72}, anchor: 0.45, parts: []figurePart{
		limb(-0.08, 0.07, 0.08, 0.07, 0.06, 0.06, dark), limb(-0.20, 0.28, 0.20, 0.28, 0.20, 0.20, base), rect(-0.40, 0.28, 0.40, 0.94, base),
		rect(-0.26, 0.56, 0.26, 0.88, dark), limb(-0.30, 0.44, 0.30, 0.44, 0.02, 0.02, ink), rect(-0.05, 0.52, 0.05, 0.66, fixedPaint(206, 164, 56))}},
	"sword": {colour: [3]uint8{136, 158, 186}, anchor: 0.55, parts: []figurePart{
		poly(base, [2]float64{0.62, -0.62}, [2]float64{0.58, -0.40}, [2]float64{-0.06, 0.24}, [2]float64{-0.24, 0.06}, [2]float64{0.40, -0.58}),
		limb(-0.12, 0.12, 0.50, -0.50, 0.018, 0.012, light), limb(-0.18, 0.18, -0.40, 0.40, 0.05, 0.05, brown), limb(-0.34, -0.02, 0.02, 0.34, 0.055, 0.055, fixedPaint(196, 152, 48)), ball(-0.43, 0.43, 0.075, fixedPaint(196, 152, 48))}},
	"shield": {colour: [3]uint8{44, 92, 164}, anchor: 0.50, parts: []figurePart{
		poly(metal, [2]float64{-0.38, 0.06}, [2]float64{0, 0}, [2]float64{0.38, 0.06}, [2]float64{0.36, 0.52}, [2]float64{0, 0.98}, [2]float64{-0.36, 0.52}),
		poly(base, [2]float64{-0.31, 0.12}, [2]float64{0, 0.07}, [2]float64{0.31, 0.12}, [2]float64{0.29, 0.49}, [2]float64{0, 0.87}, [2]float64{-0.29, 0.49}),
		rect(-0.045, 0.14, 0.045, 0.74, light), rect(-0.24, 0.32, 0.24, 0.41, light)}},
	"staff": {colour: [3]uint8{98, 70, 180}, anchor: 0.50, parts: []figurePart{
		limb(-0.40, 0.92, 0.22, 0.24, 0.07, 0.07, brown), limb(0.16, 0.30, 0.14, 0.10, 0.05, 0.03, fixedPaint(196, 152, 48)), limb(0.18, 0.30, 0.42, 0.28, 0.05, 0.03, fixedPaint(196, 152, 48)), ball(0.32, 0.13, 0.17, base), ball(0.27, 0.08, 0.04, light)}},
	"gun": {colour: [3]uint8{84, 92, 106}, anchor: 0.55, parts: []figurePart{
		poly(brown, [2]float64{0.10, 0.28}, [2]float64{0.34, 0.28}, [2]float64{0.46, 0.76}, [2]float64{0.22, 0.76}), rect(-0.52, 0.06, 0.40, 0.32, base), rect(-0.62, 0.12, -0.50, 0.24, ink), limb(0.02, 0.32, 0.08, 0.42, 0.03, 0.025, ink), rect(-0.40, 0.02, -0.34, 0.08, ink), rect(-0.30, 0.13, 0.28, 0.17, light)}},
	"bow": {colour: [3]uint8{138, 86, 44}, anchor: 0.50, parts: []figurePart{
		limb(0.20, 0, -0.10, 0.22, 0.06, 0.075, base), limb(-0.10, 0.22, -0.18, 0.50, 0.075, 0.09, base), limb(-0.18, 0.50, -0.10, 0.78, 0.09, 0.075, base), limb(-0.10, 0.78, 0.20, 1, 0.075, 0.06, base),
		limb(-0.18, 0.42, -0.18, 0.58, 0.105, 0.105, dark), limb(-0.44, 0.50, 0.44, 0.50, 0.025, 0.025, metal), poly(metal, [2]float64{-0.58, 0.50}, [2]float64{-0.42, 0.42}, [2]float64{-0.42, 0.58})}},
	"axe": {colour: [3]uint8{122, 134, 150}, anchor: 0.50, parts: []figurePart{
		limb(0.10, 0.04, 0.10, 0.98, 0.05, 0.055, brown), poly(base, [2]float64{0.18, 0.10}, [2]float64{0.18, 0.34}, [2]float64{-0.10, 0.36}, [2]float64{-0.36, 0.54}, [2]float64{-0.42, 0.22}, [2]float64{-0.36, -0.06}, [2]float64{-0.10, 0.08})}},
	"hammer": {colour: [3]uint8{112, 120, 136}, anchor: 0.50, parts: []figurePart{
		limb(0, 0.20, 0, 0.98, 0.055, 0.06, brown), rect(-0.34, 0.02, 0.34, 0.34, base), rect(-0.38, 0, -0.28, 0.36, dark), rect(0.28, 0, 0.38, 0.36, dark)}},
	"wings": {colour: [3]uint8{136, 158, 192}, anchor: 0.40, parts: []figurePart{
		limb(0, 0.42, 0, 0.60, 0.07, 0.05, dark), poly(base, [2]float64{-0.03, 0.4}, [2]float64{-0.22, 0.1}, [2]float64{-0.58, 0}, [2]float64{-0.52, 0.22}, [2]float64{-0.56, 0.34}, [2]float64{-0.44, 0.44}, [2]float64{-0.44, 0.58}, [2]float64{-0.3, 0.6}, [2]float64{-0.26, 0.74}, [2]float64{-0.03, 0.62}),
		poly(base, [2]float64{0.03, 0.4}, [2]float64{0.22, 0.1}, [2]float64{0.58, 0}, [2]float64{0.52, 0.22}, [2]float64{0.56, 0.34}, [2]float64{0.44, 0.44}, [2]float64{0.44, 0.58}, [2]float64{0.3, 0.6}, [2]float64{0.26, 0.74}, [2]float64{0.03, 0.62}),
		limb(-0.10, 0.42, -0.46, 0.14, 0.02, 0.02, dark), limb(0.10, 0.42, 0.46, 0.14, 0.02, 0.02, dark), limb(-0.10, 0.52, -0.38, 0.42, 0.02, 0.02, dark), limb(0.10, 0.52, 0.38, 0.42, 0.02, 0.02, dark)}},
	"tail": {colour: [3]uint8{206, 118, 52}, anchor: 0.60, parts: []figurePart{
		limb(-0.32, 0.90, 0.08, 0.80, 0.06, 0.12, base), limb(0.08, 0.80, 0.22, 0.42, 0.12, 0.15, base), limb(0.22, 0.42, 0.04, 0.12, 0.15, 0.05, light)}},
	"box": {colour: [3]uint8{168, 118, 66}, anchor: 0.50, parts: []figurePart{
		poly(light, [2]float64{-0.42, 0.24}, [2]float64{0, 0.04}, [2]float64{0.42, 0.24}, [2]float64{0, 0.46}),
		poly(base, [2]float64{-0.42, 0.24}, [2]float64{0, 0.46}, [2]float64{0, 0.98}, [2]float64{-0.42, 0.74}),
		poly(dark, [2]float64{0.42, 0.24}, [2]float64{0, 0.46}, [2]float64{0, 0.98}, [2]float64{0.42, 0.74}),
		limb(-0.38, 0.48, -0.04, 0.68, 0.014, 0.014, ink), limb(0.38, 0.48, 0.04, 0.68, 0.014, 0.014, ink)}},
	"stool": {colour: [3]uint8{170, 118, 66}, anchor: 0.50, parts: []figurePart{
		limb(-0.24, 0.30, -0.34, 0.94, 0.05, 0.045, dark), limb(0.24, 0.30, 0.34, 0.94, 0.05, 0.045, dark), limb(0, 0.32, 0, 0.98, 0.05, 0.045, dark), limb(-0.32, 0.22, 0.32, 0.22, 0.10, 0.10, base)}},
	"chair": {colour: [3]uint8{176, 104, 58}, anchor: 0.50, parts: []figurePart{
		rect(-0.30, 0.55, -0.21, 1, dark), rect(0.21, 0.55, 0.30, 1, dark), rect(-0.28, 0, 0.28, 0.56, base), rect(-0.20, 0.09, 0.20, 0.42, light), rect(-0.35, 0.50, 0.35, 0.66, base)}},
	"elephant": {colour: [3]uint8{124, 138, 156}, anchor: 0.50, parts: []figurePart{
		limb(0.46, 0.42, 0.53, 0.66, 0.022, 0.018, dark), limb(-0.12, 0.60, -0.12, 0.88, 0.075, 0.07, dark), limb(0.34, 0.60, 0.35, 0.88, 0.075, 0.07, dark),
		limb(0, 0.60, 0, 0.90, 0.085, 0.08, base), limb(0.23, 0.60, 0.23, 0.90, 0.085, 0.08, base), limb(-0.02, 0.44, 0.24, 0.46, 0.22, 0.23, base),
		ball(-0.30, 0.34, 0.18, base), limb(-0.42, 0.40, -0.50, 0.66, 0.085, 0.06, base), limb(-0.50, 0.66, -0.60, 0.80, 0.06, 0.045, base),
		limb(-0.36, 0.48, -0.46, 0.56, 0.03, 0.015, fixedPaint(206, 196, 176)), limb(-0.16, 0.28, -0.14, 0.40, 0.15, 0.13, dark), ball(-0.38, 0.29, 0.02, ink)}},
	"cat": {colour: [3]uint8{214, 134, 56}, anchor: 0.50, parts: pet(
		poly(base, [2]float64{-0.45, 0.19}, [2]float64{-0.44, 0.02}, [2]float64{-0.33, 0.14}), poly(base, [2]float64{-0.33, 0.14}, [2]float64{-0.23, 0.02}, [2]float64{-0.21, 0.20}))},
	"dog": {colour: [3]uint8{150, 100, 58}, anchor: 0.50, parts: append(pet(), limb(-0.27, 0.19, -0.20, 0.38, 0.05, 0.065, dark))},
	"beast": {colour: [3]uint8{146, 92, 60}, anchor: 0.50, parts: beast(
		limb(0.33, 0.46, 0.44, 0.74, 0.04, 0.05, dark), limb(-0.24, 0.42, -0.36, 0.16, 0.11, 0.085, base), limb(-0.20, 0.32, -0.31, 0.06, 0.05, 0.05, dark),
		limb(-0.37, 0.14, -0.54, 0.26, 0.09, 0.06, base), limb(-0.33, 0.08, -0.32, 0.0, 0.03, 0.015, base), ball(-0.42, 0.13, 0.018, ink))},
	"bird": {colour: [3]uint8{58, 134, 196}, anchor: 0.50, parts: []figurePart{
		limb(0.02, 0.66, 0.02, 0.90, 0.02, 0.02, fixedPaint(214, 140, 44)), limb(0.12, 0.66, 0.12, 0.90, 0.02, 0.02, fixedPaint(214, 140, 44)),
		poly(dark, [2]float64{0.26, 0.42}, [2]float64{0.62, 0.30}, [2]float64{0.58, 0.50}, [2]float64{0.26, 0.62}), limb(-0.04, 0.48, 0.16, 0.50, 0.21, 0.18, base), poly(fixedPaint(222, 146, 44), [2]float64{-0.34, 0.18}, [2]float64{-0.52, 0.27}, [2]float64{-0.34, 0.32}),
		ball(-0.22, 0.24, 0.16, base), ball(-0.27, 0.21, 0.025, ink), limb(0, 0.44, 0.24, 0.54, 0.10, 0.05, dark)}},
	"fish": {colour: [3]uint8{230, 128, 54}, anchor: 0.50, parts: []figurePart{
		poly(dark, [2]float64{0.24, 0.30}, [2]float64{0.56, 0.06}, [2]float64{0.50, 0.30}, [2]float64{0.56, 0.54}), poly(dark, [2]float64{-0.14, 0.14}, [2]float64{0.08, -0.06}, [2]float64{0.16, 0.16}),
		limb(-0.18, 0.30, 0.20, 0.30, 0.22, 0.09, base), ball(-0.26, 0.24, 0.035, ink), limb(-0.04, 0.34, 0.08, 0.36, 0.06, 0.03, light)}},
	"car": {colour: [3]uint8{200, 44, 44}, anchor: 0.50, parts: []figurePart{
		poly(base, [2]float64{-0.26, 0.26}, [2]float64{-0.14, 0.04}, [2]float64{0.20, 0.04}, [2]float64{0.34, 0.26}), poly(glass, [2]float64{-0.19, 0.25}, [2]float64{-0.11, 0.09}, [2]float64{0.02, 0.09}, [2]float64{0.02, 0.25}), poly(glass, [2]float64{0.06, 0.25}, [2]float64{0.06, 0.09}, [2]float64{0.17, 0.09}, [2]float64{0.26, 0.25}),
		limb(-0.46, 0.35, 0.46, 0.35, 0.115, 0.115, base), ball(-0.30, 0.46, 0.115, ink), ball(0.30, 0.46, 0.115, ink), ball(-0.30, 0.46, 0.05, metal), ball(0.30, 0.46, 0.05, metal)}},
	"house": {colour: [3]uint8{196, 160, 108}, anchor: 0.50, parts: []figurePart{
		rect(0.18, 0.06, 0.29, 0.34, brown), rect(-0.36, 0.40, 0.36, 0.98, base), poly(fixedPaint(170, 62, 50), [2]float64{-0.46, 0.44}, [2]float64{0, 0.02}, [2]float64{0.46, 0.44}), rect(-0.09, 0.64, 0.09, 0.98, brown), rect(-0.29, 0.56, -0.15, 0.72, glass), rect(0.15, 0.56, 0.29, 0.72, glass)}},
	"tree": {colour: [3]uint8{64, 138, 66}, anchor: 0.50, parts: []figurePart{
		limb(0, 0.60, 0, 0.94, 0.07, 0.09, brown), ball(-0.20, 0.44, 0.19, dark), ball(0.20, 0.44, 0.19, dark), ball(0, 0.28, 0.27, base), ball(0, 0.48, 0.18, base)}},
	"flower": {colour: [3]uint8{216, 84, 128}, anchor: 0.50, parts: []figurePart{
		limb(0, 0.40, 0, 0.98, 0.032, 0.032, leaf), limb(0, 0.80, 0.22, 0.66, 0.035, 0.05, leaf), ball(0, 0.12, 0.13, base), ball(0.19, 0.26, 0.13, base), ball(0.12, 0.47, 0.13, base), ball(-0.12, 0.47, 0.13, base), ball(-0.19, 0.26, 0.13, base), ball(0, 0.32, 0.12, fixedPaint(224, 176, 52))}},
	"cup": {colour: [3]uint8{70, 142, 156}, anchor: 0.50, parts: []figurePart{
		limb(0.26, 0.42, 0.42, 0.44, 0.12, 0.13, dark), poly(base, [2]float64{-0.36, 0.12}, [2]float64{0.36, 0.12}, [2]float64{0.29, 0.92}, [2]float64{-0.29, 0.92}), limb(-0.30, 0.12, 0.30, 0.12, 0.06, 0.06, light), limb(-0.27, 0.12, 0.27, 0.12, 0.03, 0.03, brown)}},
	"bottle": {colour: [3]uint8{60, 160, 112}, anchor: 0.50, parts: []figurePart{
		rect(-0.09, 0.10, 0.09, 0.44, light), limb(-0.03, 0.05, 0.03, 0.05, 0.08, 0.08, brown), ball(0, 0.66, 0.31, base), limb(-0.14, 0.54, -0.18, 0.66, 0.04, 0.03, light)}},
	"book": {colour: [3]uint8{128, 48, 60}, anchor: 0.50, parts: []figurePart{
		rect(-0.30, 0.06, 0.36, 0.96, fixedPaint(198, 188, 164)), rect(-0.36, 0, 0.30, 0.90, base), rect(-0.36, 0, -0.26, 0.90, dark), rect(-0.16, 0.18, 0.20, 0.32, fixedPaint(206, 164, 56))}},
	"lamp": {colour: [3]uint8{222, 176, 72}, anchor: 0.50, parts: []figurePart{
		limb(0, 0.40, 0, 0.90, 0.035, 0.035, metal), limb(-0.18, 0.94, 0.18, 0.94, 0.05, 0.05, ink), poly(base, [2]float64{-0.19, 0.02}, [2]float64{0.19, 0.02}, [2]float64{0.36, 0.48}, [2]float64{-0.36, 0.48})}},
	"apple": {colour: [3]uint8{198, 40, 44}, anchor: 0.50, parts: []figurePart{
		limb(0, 0.24, 0.05, 0.03, 0.025, 0.02, brown), limb(0.06, 0.13, 0.22, 0.06, 0.02, 0.05, leaf), limb(-0.14, 0.44, -0.08, 0.66, 0.24, 0.20, base), limb(0.14, 0.44, 0.08, 0.66, 0.24, 0.20, base)}},
	"ball":    {colour: [3]uint8{66, 122, 190}, anchor: 0.50, parts: []figurePart{ball(0, 0.5, 0.5, base)}},
	"star":    {colour: [3]uint8{220, 174, 48}, anchor: 0.50, parts: []figurePart{spokes(base, 10, 0.5, 0.26)}},
	"hexagon": {colour: [3]uint8{96, 134, 176}, anchor: 0.50, parts: []figurePart{spokes(base, 6, 0.5, 0.5)}},
	"gem": {colour: [3]uint8{70, 176, 196}, anchor: 0.50, parts: []figurePart{
		poly(base, [2]float64{-0.26, 0.06}, [2]float64{0.26, 0.06}, [2]float64{0.46, 0.32}, [2]float64{0, 0.92}, [2]float64{-0.46, 0.32}), poly(light, [2]float64{-0.12, 0.32}, [2]float64{0.12, 0.32}, [2]float64{0, 0.90}), poly(dark, [2]float64{0.12, 0.32}, [2]float64{0.45, 0.32}, [2]float64{0.01, 0.90})}},
	"heart": {colour: [3]uint8{212, 58, 82}, anchor: 0.50, parts: []figurePart{
		poly(base, [2]float64{-0.445, 0.36}, [2]float64{0, 0.20}, [2]float64{0.445, 0.36}, [2]float64{0, 0.92}), ball(-0.22, 0.25, 0.25, base), ball(0.22, 0.25, 0.25, base)}},
	"cone": {colour: [3]uint8{226, 124, 48}, anchor: 0.50, parts: []figurePart{
		limb(-0.30, 0.86, 0.30, 0.86, 0.09, 0.09, dark), poly(base, [2]float64{-0.07, 0.02}, [2]float64{0.07, 0.02}, [2]float64{0.34, 0.86}, [2]float64{-0.34, 0.86})}},
	"capsule": {colour: [3]uint8{136, 96, 186}, anchor: 0.50, parts: []figurePart{limb(-0.20, 0.62, 0.20, 0.34, 0.24, 0.24, base)}},
	"cross": {colour: [3]uint8{76, 156, 124}, anchor: 0.50, parts: []figurePart{
		rect(-0.17, 0, 0.17, 1, base), rect(-0.5, 0.33, 0.5, 0.67, base)}},
}

// caption is a short word painted on an abstract solid.
type caption struct {
	text      string
	left, top float64
	cell      float64
	colour    [3]float64
}

// newCaption centres text in the picture, at most width pixels wide; nil when
// it would be too small to read.
func newCaption(text string, c canvas, tone [3]float64, width float64) *caption {
	columns := float64(6*len(text) - 1)
	cell := math.Min(width/columns, float64(c.height)*0.10/7)
	if cell < 1.5 {
		return nil
	}
	colour := [3]float64{246, 246, 242}
	if distance(tone, colour) < 200 {
		colour = [3]float64{30, 30, 36}
	}
	return &caption{text: text, cell: cell, colour: colour,
		left: (float64(c.width) - columns*cell) / 2, top: float64(c.height)/2 - 3.5*cell}
}

func (word *caption) renderRow(c *canvas, y int, row []byte) {
	if word == nil {
		return
	}
	line := int(math.Floor((float64(y) + 0.5 - word.top) / word.cell))
	if line < 0 || line > 6 {
		return
	}
	for x := max(0, int(word.left)); x < c.width; x++ {
		column := int(math.Floor((float64(x) + 0.5 - word.left) / word.cell))
		if column < 0 {
			continue
		}
		if column >= 6*len(word.text) {
			return
		}
		if letter := word.text[column/6]; column%6 < 5 && letter >= 'A' && letter <= 'Z' && glyphs[letter-'A'][column%6]>>line&1 == 1 {
			c.blend(row, x, word.colour, 1)
		}
	}
}

// glyphs are the capitals of a 5 x 7 dot font: a byte is a column, its lowest
// bit the top dot.
var glyphs = [26][5]byte{
	{0x7E, 0x11, 0x11, 0x11, 0x7E}, {0x7F, 0x49, 0x49, 0x49, 0x36}, {0x3E, 0x41, 0x41, 0x41, 0x22}, {0x7F, 0x41, 0x41, 0x22, 0x1C},
	{0x7F, 0x49, 0x49, 0x49, 0x41}, {0x7F, 0x09, 0x09, 0x09, 0x01}, {0x3E, 0x41, 0x49, 0x49, 0x7A}, {0x7F, 0x08, 0x08, 0x08, 0x7F},
	{0x00, 0x41, 0x7F, 0x41, 0x00}, {0x20, 0x40, 0x41, 0x3F, 0x01}, {0x7F, 0x08, 0x14, 0x22, 0x41}, {0x7F, 0x40, 0x40, 0x40, 0x40},
	{0x7F, 0x02, 0x0C, 0x02, 0x7F}, {0x7F, 0x04, 0x08, 0x10, 0x7F}, {0x3E, 0x41, 0x41, 0x41, 0x3E}, {0x7F, 0x09, 0x09, 0x09, 0x06},
	{0x3E, 0x41, 0x51, 0x21, 0x5E}, {0x7F, 0x09, 0x19, 0x29, 0x46}, {0x46, 0x49, 0x49, 0x49, 0x31}, {0x01, 0x01, 0x7F, 0x01, 0x01},
	{0x3F, 0x40, 0x40, 0x40, 0x3F}, {0x1F, 0x20, 0x40, 0x20, 0x1F}, {0x3F, 0x40, 0x38, 0x40, 0x3F}, {0x63, 0x14, 0x08, 0x14, 0x63},
	{0x07, 0x08, 0x70, 0x08, 0x07}, {0x61, 0x51, 0x49, 0x45, 0x43},
}
