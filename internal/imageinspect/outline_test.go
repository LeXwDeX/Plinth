package imageinspect

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

var (
	outlineBackdrop = color.NRGBA{R: 225, G: 225, B: 225, A: 255}
	// outlinePale is under 32 from the backdrop (distance about 23) and over 16.
	outlinePale = color.NRGBA{R: 212, G: 212, B: 210, A: 255}
	outlineGold = color.NRGBA{R: 200, G: 160, B: 60, A: 255}
)

func outlinePNG(t *testing.T, picture *image.NRGBA) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

// measureOutline is the reading the three-view check compares when no view fell
// back: MeasureOutline's report and appearance.
func measureOutline(data []byte, limits Limits, options AppearanceOptions) (Report, Appearance, error) {
	reading, err := MeasureOutline(data, limits, options)
	return reading.Report, reading.Appearance, err
}

// paleStatue is a pale body with a gold plate on a light backdrop; the body
// covers x 20..60 and y 10..70 of a 80x80 picture.
func paleStatue() *image.NRGBA {
	return subjectPicture(80, 80, func(x, y int) color.NRGBA {
		switch {
		case x >= 30 && x < 50 && y >= 30 && y < 50:
			return outlineGold
		case x >= 20 && x < 60 && y >= 10 && y < 70:
			return outlinePale
		}
		return outlineBackdrop
	})
}

func TestOutlineSegmentsHoldsAPaleSubjectWhereSubjectSegmentsLosesIt(t *testing.T) {
	picture := paleStatue()
	plain := SubjectSegments(picture, 32)
	if plain.Pixels != 20*20 {
		t.Fatalf("SubjectSegments should see only the gold plate, got %d pixels", plain.Pixels)
	}
	outline := OutlineSegments(picture, 16)
	if want := 40 * 60; outline.Pixels != want {
		t.Fatalf("outline pixels = %d, want the whole body %d", outline.Pixels, want)
	}
	if outline.Box != [4]int{20, 10, 59, 69} || !outline.HasSubject {
		t.Fatalf("outline box = %v", outline.Box)
	}
	if outline.Ratio != float64(40*60)/float64(80*80) {
		t.Fatalf("outline ratio = %v", outline.Ratio)
	}
}

// Background that the edge fill cannot reach is subject: a hole in a ring of
// contrast colour, and a gap between a figure's arm and body.
func TestOutlineSegmentsCountsEnclosedBackgroundAsSubject(t *testing.T) {
	ring := subjectPicture(40, 40, func(x, y int) color.NRGBA {
		inside := x >= 10 && x < 30 && y >= 10 && y < 30
		hole := x >= 15 && x < 25 && y >= 15 && y < 25
		if inside && !hole {
			return outlineGold
		}
		return outlineBackdrop
	})
	if plain := SubjectSegments(ring, 32); plain.Mask[20*40+20] {
		t.Fatal("SubjectSegments should leave the hole as background")
	}
	outline := OutlineSegments(ring, 16)
	if !outline.Mask[20*40+20] || outline.Pixels != 20*20 {
		t.Fatalf("the hole must be subject: pixels = %d", outline.Pixels)
	}
	if outline.Mask[2*40+2] {
		t.Fatal("the corner backdrop must stay background")
	}
}

// A subject that reaches the picture edge stays subject there: only border
// pixels that look like the backdrop start the fill.
func TestOutlineSegmentsKeepsASubjectThatTouchesTheEdge(t *testing.T) {
	picture := subjectPicture(100, 100, func(x, y int) color.NRGBA {
		if x < 14 && y >= 40 && y < 60 {
			return outlineGold
		}
		return outlineBackdrop
	})
	outline := OutlineSegments(picture, 16)
	if outline.Pixels != 14*20 || outline.Box != [4]int{0, 40, 13, 59} {
		t.Fatalf("pixels = %d, box = %v", outline.Pixels, outline.Box)
	}
	report, _, err := measureOutline(outlinePNG(t, picture), Limits{}, AppearanceOptions{SubjectThreshold: 32, OutlineThreshold: 16})
	if err != nil {
		t.Fatal(err)
	}
	if !report.TouchesEdge {
		t.Fatal("a subject that touches the edge must still be reported as touching it")
	}
}

func TestOutlineSegmentsReadsAlphaLikeSubjectSegments(t *testing.T) {
	picture := subjectPicture(40, 40, func(x, y int) color.NRGBA {
		if x >= 10 && x < 30 && y >= 5 && y < 35 {
			return color.NRGBA{R: 212, G: 212, B: 210, A: 255}
		}
		return color.NRGBA{A: 0}
	})
	plain, outline := SubjectSegments(picture, 32), OutlineSegments(picture, 16)
	if outline.Pixels != plain.Pixels || outline.Box != plain.Box || outline.Pixels != 20*30 {
		t.Fatalf("alpha pictures must read as before: outline %d %v, plain %d %v", outline.Pixels, outline.Box, plain.Pixels, plain.Box)
	}
	for index := range plain.Mask {
		if plain.Mask[index] != outline.Mask[index] {
			t.Fatalf("alpha masks differ at %d", index)
		}
	}
}

// On a high-contrast subject the two readings agree, so the three-view check
// only changes where the plain distance rule was wrong.
func TestMeasureOutlineAgreesWithTheDistanceRuleOnAHighContrastSubject(t *testing.T) {
	picture := paintLook(lookWidth, lookHeight, lookCharacter(skinTone, coatBlue))
	data := outlinePNG(t, picture)
	options := lookOptions
	options.OutlineThreshold = 16
	report, look, err := measureOutline(data, Limits{}, options)
	if err != nil {
		t.Fatal(err)
	}
	baseReport, err := Inspect(data, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	baseLook := MeasureAppearance(picture, lookOptions)
	if report.SubjectRatio != baseReport.SubjectRatio || report.SubjectBBox != baseReport.SubjectBBox ||
		report.ComponentCount != baseReport.ComponentCount || report.TouchesEdge != baseReport.TouchesEdge {
		t.Fatalf("report differs: %+v vs %+v", report, baseReport)
	}
	if look.Parts != baseLook.Parts || look.Ratio != baseLook.Ratio || len(look.Palette) != len(baseLook.Palette) {
		t.Fatalf("appearance differs: %+v vs %+v", look, baseLook)
	}
	for index := range look.Silhouette {
		if look.Silhouette[index] != baseLook.Silhouette[index] {
			t.Fatalf("silhouette differs at %d", index)
		}
	}
}

// The palette reads the pixels that stand out from the backdrop by
// SubjectThreshold, so the pale body does not enter it.
func TestMeasureOutlinePaletteStaysOnTheColourPixels(t *testing.T) {
	data := outlinePNG(t, paleStatue())
	options := AppearanceOptions{SubjectThreshold: 32, OutlineThreshold: 16, PaletteColours: 6, PaletteMinShare: 0.03,
		PaletteMergeDistance: 48, PartMinShare: 0.01, NormalizedSide: 16}
	report, look, err := measureOutline(data, Limits{}, options)
	if err != nil {
		t.Fatal(err)
	}
	if report.SubjectRatio != float64(40*60)/float64(80*80) || look.Ratio != report.SubjectRatio {
		t.Fatalf("report ratio %v, appearance ratio %v", report.SubjectRatio, look.Ratio)
	}
	if len(look.Palette) != 1 || look.Palette[0].Share != 1 || look.Parts != 1 || look.Side != 16 {
		t.Fatalf("appearance = %+v", look)
	}
	if colour := look.Palette[0].RGB; colour != [3]float64{200, 160, 60} {
		t.Fatalf("palette colour = %v", colour)
	}
}

// A subject with no pixel standing out by SubjectThreshold keeps its outline
// but has no palette, so the palette comparison is skipped instead of reading
// pale outline pixels against another view's high-contrast ones.
func TestMeasureOutlineLeavesThePaletteEmptyWithoutColourPixels(t *testing.T) {
	data := outlinePNG(t, subjectPicture(80, 80, func(x, y int) color.NRGBA {
		if x >= 20 && x < 60 && y >= 10 && y < 70 {
			return outlinePale
		}
		return outlineBackdrop
	}))
	options := AppearanceOptions{SubjectThreshold: 32, OutlineThreshold: 16, PaletteColours: 6, PaletteMinShare: 0.03,
		PaletteMergeDistance: 48, PartMinShare: 0.01, NormalizedSide: 16}
	_, look, err := measureOutline(data, Limits{}, options)
	if err != nil {
		t.Fatal(err)
	}
	if !look.HasSubject || look.Ratio != float64(40*60)/float64(80*80) || len(look.Palette) != 0 {
		t.Fatalf("appearance = %+v", look)
	}
	dark := Appearance{HasSubject: true, Palette: []PaletteColour{{RGB: [3]float64{20, 20, 20}, Share: 1}}}
	for _, check := range CompareAppearance(look, dark, AppearanceLimits{MaxPaletteDistance: 0.1}) {
		if check.Name == CheckPaletteDistance {
			t.Fatalf("palette compared without colour pixels: %+v", check)
		}
	}
}

func TestMeasureOutlineFallsBackToTheSubjectThreshold(t *testing.T) {
	data := outlinePNG(t, paleStatue())
	options := AppearanceOptions{SubjectThreshold: 32, PaletteColours: 6, PaletteMinShare: 0.03,
		PaletteMergeDistance: 48, PartMinShare: 0.01}
	fallback, _, err := measureOutline(data, Limits{}, options)
	if err != nil {
		t.Fatal(err)
	}
	options.OutlineThreshold = 32
	explicit, _, err := measureOutline(data, Limits{}, options)
	if err != nil {
		t.Fatal(err)
	}
	if fallback.SubjectRatio != explicit.SubjectRatio {
		t.Fatalf("fallback ratio %v != explicit %v", fallback.SubjectRatio, explicit.SubjectRatio)
	}
	// At 32 the pale body is backdrop that the fill passes through.
	if fallback.SubjectRatio >= float64(40*60)/float64(80*80) {
		t.Fatalf("the pale body must not be subject at a fill distance of 32: %v", fallback.SubjectRatio)
	}
}

func TestMeasureOutlineRefusesWhatInspectRefuses(t *testing.T) {
	if _, _, err := measureOutline([]byte("not a picture"), Limits{}, AppearanceOptions{SubjectThreshold: 32}); err == nil {
		t.Fatal("expected a decode error")
	}
	data := outlinePNG(t, paleStatue())
	if _, _, err := measureOutline(data, Limits{MaxPixels: 10}, AppearanceOptions{SubjectThreshold: 32}); err == nil {
		t.Fatal("expected the pixel limit to apply")
	}
}

// backdropOptions are the production-like measurements of the three-view check.
var backdropOptions = AppearanceOptions{SubjectThreshold: 32, OutlineThreshold: 16, PaletteColours: 6, PaletteMinShare: 0.03,
	PaletteMergeDistance: 48, PartMinShare: 0.01, NormalizedSide: 16}

// backdropFigure paints a gold figure (x 70..129, y 70..119) on a 200x200
// backdrop given row by row.
func backdropFigure(backdrop func(y int) color.NRGBA) *image.NRGBA {
	return subjectPicture(200, 200, func(x, y int) color.NRGBA {
		if x >= 70 && x < 130 && y >= 70 && y < 120 {
			return color.NRGBA{R: 200, G: 120, B: 60, A: 255}
		}
		return backdrop(y)
	})
}

// A backdrop that is not one colour must not be read as subject: the distance
// rule sees only the figure there, and the outline reading falls back to it.
func TestMeasureOutlineFallsBackToTheDistanceRuleOnAnUnevenBackdrop(t *testing.T) {
	for _, test := range []struct {
		name     string
		backdrop func(y int) color.NRGBA
	}{
		// Border spread 20.8: each half is 12 per channel from the mean.
		{"two tones", func(y int) color.NRGBA {
			if y < 100 {
				return color.NRGBA{R: 225, G: 225, B: 225, A: 255}
			}
			return color.NRGBA{R: 201, G: 201, B: 201, A: 255}
		}},
		// 234 to 212 over the height.
		{"vertical gradient", func(y int) color.NRGBA {
			value := uint8(234 - 22*y/199)
			return color.NRGBA{R: value, G: value, B: value, A: 255}
		}},
		// A slight gradient: only the top and bottom rows pass the fill distance.
		{"slight gradient", func(y int) color.NRGBA {
			value := uint8(232 - 19*y/199)
			return color.NRGBA{R: value, G: value, B: value, A: 255}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			picture := backdropFigure(test.backdrop)
			if plain := OutlineSegments(picture, 16); plain.Box != [4]int{0, 0, 199, 199} {
				t.Fatalf("the picture no longer fools the plain outline (ratio %v, box %v)", plain.Ratio, plain.Box)
			}
			wantReport, err := Inspect(outlinePNG(t, picture), Limits{})
			if err != nil {
				t.Fatal(err)
			}
			reading, err := MeasureOutline(outlinePNG(t, picture), Limits{}, backdropOptions)
			if err != nil {
				t.Fatal(err)
			}
			if !reading.FellBack {
				t.Fatal("the reading must say it fell back, so a compared view is read by the same rule")
			}
			report, look := reading.Report, reading.Appearance
			wantLook := MeasureAppearance(picture, backdropOptions)
			if report.TouchesEdge || report.SubjectRatio != wantReport.SubjectRatio || report.SubjectBBox != wantReport.SubjectBBox ||
				report.ComponentCount != wantReport.ComponentCount {
				t.Fatalf("report %+v, the distance rule reads %+v", report, wantReport)
			}
			if look.Ratio != wantLook.Ratio || look.Parts != wantLook.Parts || len(look.Palette) != len(wantLook.Palette) {
				t.Fatalf("appearance %+v, the distance rule reads %+v", look, wantLook)
			}
		})
	}
}

// A pale subject cropped by the picture edge keeps its outline: it claims only
// the stretch of the edge it covers, so it is still reported as touching.
func TestMeasureOutlineKeepsACroppedPaleSubject(t *testing.T) {
	picture := subjectPicture(80, 80, func(x, y int) color.NRGBA {
		switch {
		case x >= 30 && x < 50 && y >= 30 && y < 50:
			return outlineGold
		case x >= 20 && x < 60 && y >= 10:
			return outlinePale
		}
		return outlineBackdrop
	})
	if plain, err := Inspect(outlinePNG(t, picture), Limits{}); err != nil || plain.TouchesEdge {
		t.Fatalf("the distance rule must miss this crop for the test to mean anything: %+v, %v", plain, err)
	}
	reading, err := MeasureOutline(outlinePNG(t, picture), Limits{}, backdropOptions)
	if err != nil {
		t.Fatal(err)
	}
	if report := reading.Report; reading.FellBack || !report.TouchesEdge || report.SubjectRatio != float64(40*70)/float64(80*80) {
		t.Fatalf("the cropped pale subject must stay read by outline (fell back %v): %+v", reading.FellBack, report)
	}
}

// A pale subject cropped so that it covers most of one side is read by the
// distance rule, as before the outline existed: the rule cannot tell it from a
// backdrop the fill did not reach.
func TestMeasureOutlineFallsBackOnAPaleSubjectAcrossMostOfASide(t *testing.T) {
	picture := subjectPicture(80, 80, func(x, y int) color.NRGBA {
		switch {
		case x >= 30 && x < 50 && y >= 30 && y < 50:
			return outlineGold
		case x >= 10 && x < 70 && y >= 10:
			return outlinePale
		}
		return outlineBackdrop
	})
	reading, err := MeasureOutline(outlinePNG(t, picture), Limits{}, backdropOptions)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Inspect(outlinePNG(t, picture), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if !reading.FellBack || reading.Report.SubjectRatio != want.SubjectRatio || reading.Report.TouchesEdge != want.TouchesEdge {
		t.Fatalf("fell back %v, report %+v, the distance rule reads %+v", reading.FellBack, reading.Report, want)
	}
}

// The distance reading is the picture as Inspect and MeasureAppearance read it,
// whatever the outline found: Inspect's own 32 for the report and
// SubjectThreshold for the appearance.
func TestMeasureOutlineKeepsTheDistanceReading(t *testing.T) {
	// The grey band is about 40 from the backdrop: subject at 32, backdrop at 48,
	// so a reading on the wrong threshold differs.
	picture := subjectPicture(80, 80, func(x, y int) color.NRGBA {
		switch {
		case x >= 30 && x < 50 && y >= 20 && y < 30:
			return outlineGold
		case x >= 30 && x < 50 && y >= 40 && y < 60:
			return color.NRGBA{R: 202, G: 202, B: 202, A: 255}
		case x >= 20 && x < 60 && y >= 10 && y < 70:
			return outlinePale
		}
		return outlineBackdrop
	})
	data := outlinePNG(t, picture)
	options := backdropOptions
	options.SubjectThreshold = 48
	reading, err := MeasureOutline(data, Limits{}, options)
	if err != nil {
		t.Fatal(err)
	}
	if reading.FellBack {
		t.Fatal("a pale statue on a plain backdrop must keep its outline")
	}
	want, err := Inspect(data, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	got := reading.DistanceReport
	if got.SubjectRatio != want.SubjectRatio || got.SubjectBBox != want.SubjectBBox || got.TouchesEdge != want.TouchesEdge ||
		got.ComponentCount != want.ComponentCount {
		t.Fatalf("distance report %+v, Inspect reads %+v", got, want)
	}
	wantLook, look := MeasureAppearance(picture, options), reading.DistanceAppearance
	if look.Ratio != wantLook.Ratio || look.Parts != wantLook.Parts || len(look.Palette) != len(wantLook.Palette) {
		t.Fatalf("distance appearance %+v, MeasureAppearance reads %+v", look, wantLook)
	}
	for index := range look.Silhouette {
		if look.Silhouette[index] != wantLook.Silhouette[index] {
			t.Fatalf("silhouette differs at %d", index)
		}
	}
	if reading.Report.SubjectRatio == got.SubjectRatio || got.SubjectRatio == look.Ratio {
		t.Fatalf("the picture no longer tells the readings apart: outline %v, report %v, appearance %v",
			reading.Report.SubjectRatio, got.SubjectRatio, look.Ratio)
	}
}

// A cropped subject that the distance rule sees as well keeps touching.
func TestMeasureOutlineKeepsAHighContrastCropOnAnUnevenBackdrop(t *testing.T) {
	picture := subjectPicture(200, 200, func(x, y int) color.NRGBA {
		if x >= 70 && x < 130 && y >= 120 {
			return color.NRGBA{R: 200, G: 120, B: 60, A: 255}
		}
		if y < 100 {
			return color.NRGBA{R: 225, G: 225, B: 225, A: 255}
		}
		return color.NRGBA{R: 201, G: 201, B: 201, A: 255}
	})
	report, _, err := measureOutline(outlinePNG(t, picture), Limits{}, backdropOptions)
	if err != nil {
		t.Fatal(err)
	}
	if !report.TouchesEdge {
		t.Fatalf("a subject cropped by the edge must still touch it: %+v", report)
	}
}
