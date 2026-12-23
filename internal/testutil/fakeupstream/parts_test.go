package fakeupstream

import (
	"bytes"
	"math"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/imageinspect"
)

type block struct {
	x0, y0, x1, y1 float64
	disc           bool
	rgb            [3]uint8
}

// flatPicture paints blocks (the first one that holds a pixel wins) on a plain
// ground.
func flatPicture(t *testing.T, format string, width, height int, ground [3]uint8, blocks []block) string {
	t.Helper()
	rows := &blockRows{width: width, ground: ground, blocks: blocks}
	encode := encodePNGRows
	if format == "jpeg" {
		encode = encodeJPEGRows
	}
	data, err := encode(rows, width, height)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

type blockRows struct {
	width  int
	ground [3]uint8
	blocks []block
}

func (b *blockRows) bytesPerPixel() int { return 3 }

func (b *blockRows) renderRow(y int, row []byte) {
	for x := range b.width {
		rgb := b.ground
		for _, part := range b.blocks {
			px, py := float64(x)+0.5, float64(y)+0.5
			inside := px >= part.x0 && px < part.x1 && py >= part.y0 && py < part.y1
			if part.disc {
				dx, dy := (2*px-part.x0-part.x1)/(part.x1-part.x0), (2*py-part.y0-part.y1)/(part.y1-part.y0)
				inside = dx*dx+dy*dy < 1
			}
			if inside {
				rgb = part.rgb
				break
			}
		}
		copy(row[3*x:], rgb[:])
	}
}

var (
	skinRGB, hairRGB  = [3]uint8{232, 190, 160}, [3]uint8{60, 40, 30}
	shirtRGB, legRGB  = [3]uint8{40, 90, 160}, [3]uint8{70, 70, 90}
	greyRGB, redRGB   = [3]uint8{180, 180, 190}, [3]uint8{150, 30, 40}
	flatFigure        = []block{{201, 55, 311, 165, true, skinRGB}, {190, 55, 322, 95, false, hairRGB}, {195, 170, 317, 340, false, shirtRGB}, {140, 175, 195, 330, false, skinRGB}, {317, 175, 372, 330, false, skinRGB}, {205, 340, 250, 470, false, legRGB}, {262, 340, 307, 470, false, legRGB}, {392, 90, 412, 400, false, greyRGB}, {110, 170, 140, 420, false, redRGB}}
	greenRGB, goldRGB = [3]uint8{60, 150, 80}, [3]uint8{230, 180, 60}
	// Another figure: other colours, sizes and ground, long hair around the face
	// with eyes, shoes, one sword.
	otherFigure = []block{{180, 130, 195, 150, true, [3]uint8{20, 20, 30}}, {225, 130, 240, 150, true, [3]uint8{20, 20, 30}}, {165, 90, 255, 190, true, [3]uint8{250, 214, 190}}, {150, 60, 270, 230, true, goldRGB}, {160, 230, 260, 420, false, greenRGB}, {130, 235, 160, 400, false, [3]uint8{250, 214, 190}}, {260, 235, 290, 400, false, [3]uint8{250, 214, 190}},
		{165, 420, 205, 580, false, hairRGB}, {215, 420, 255, 580, false, hairRGB}, {155, 580, 205, 610, false, redRGB}, {215, 580, 265, 610, false, redRGB}, {320, 200, 335, 520, false, greyRGB}}
)

func subjectColours(t *testing.T, data []byte) (*referenceSubject, [][3]float64) {
	t.Helper()
	subject := referenceSubjectOf(string(data))
	if subject == nil || subject.whole {
		t.Fatal("the part is no subject on a plain ground")
	}
	return subject, subject.commonColours(subject.y0, subject.y1)
}

// #1316: a part of a flat picture is that part, in its colour and proportions.
func TestAFlatReferenceGivesItsOwnParts(t *testing.T) {
	ground := [3]uint8{250, 250, 250}
	first := flatPicture(t, "png", 512, 512, ground, flatFigure)
	jpeg := flatPicture(t, "jpeg", 512, 512, ground, flatFigure)
	second := flatPicture(t, "png", 420, 660, [3]uint8{210, 226, 240}, otherFigure)
	for _, tc := range []struct {
		reference, prompt string
		colour            [3]uint8
		aspect            float64 // width over height
	}{
		{first, "只画参考图中角色的头发，保持扁平色块画风，其他部件都不画", hairRGB, 132.0 / 40},
		{first, "Only the head of the character in @img1, a plain circle, same flat art style, no text", skinRGB, 1},
		{first, "单独画出躯干（蓝色矩形），纯色底", shirtRGB, 122.0 / 170},
		{first, "Only the left arm of the character, flat colour block", skinRGB, 55.0 / 155},
		{first, "只画右臂，肤色竖条，不要身体", skinRGB, 55.0 / 155},
		{first, "拆件：左腿，深灰蓝竖条", legRGB, 45.0 / 130},
		{first, "Only the right leg from the reference", legRGB, 45.0 / 130},
		{first, "Only the pants of the character", legRGB, 102.0 / 130},
		{first, "Only the dark red vertical bar at the left of the character, flat style", redRGB, 30.0 / 250},
		{first, "只画角色左侧的暗红色长条", redRGB, 30.0 / 250},
		{first, "只画浅灰色长条，扁平矢量风", greyRGB, 20.0 / 310},
		{first, "Only the weapon of the character in @img1", greyRGB, 20.0 / 310},
		{first, "单独画出画面左侧的刀", redRGB, 30.0 / 250},
		{first, "Only the blade coloured #961e28", redRGB, 30.0 / 250},
		{first, "Only the dark red rectangle to the left of the torso", redRGB, 30.0 / 250},
		{first, "只画躯干左侧的暗红色长条", redRGB, 30.0 / 250},
		{first, "只画左臂外侧的暗红色长条", redRGB, 30.0 / 250},
		{first, "只画身体右侧的手臂", skinRGB, 55.0 / 155},
		{first, "只画头顶的深棕色横条", hairRGB, 132.0 / 40},
		{first, "Only the head and hair of the character", skinRGB, 132.0 / 110},
		{first, "只画头发和头部", skinRGB, 132.0 / 110},
		{first, "Only the left arm, keep the right proportions", skinRGB, 55.0 / 155},
		{first, "只画左臂，左右边缘保持笔直", skinRGB, 55.0 / 155},
		{jpeg, "只画参考图中角色的头发", hairRGB, 132.0 / 40},
		{jpeg, "Only the left arm of the character", skinRGB, 55.0 / 155},
		{second, "Only the hair of the girl", goldRGB, 120.0 / 170},
		{second, "只画她的上衣", greenRGB, 100.0 / 190},
		{second, "Only the left boot", redRGB, 50.0 / 30},
		{second, "只画角色的长剑", greyRGB, 15.0 / 320},
	} {
		for _, transparent := range []bool{false, true} {
			spec := PictureSpec{Format: "png", Width: 640, Height: 640, Prompt: tc.prompt, Reference: tc.reference, Transparent: transparent}
			file, err := Picture(spec)
			if err != nil {
				t.Fatal(err)
			}
			subject, colours := subjectColours(t, file.Data)
			if away := distance(colours[0], floats(tc.colour)); away > 8 {
				t.Errorf("%q (transparent %v) is %v, want %v", tc.prompt, transparent, colours[0], tc.colour)
			}
			aspect := float64(subject.x1-subject.x0+1) / float64(subject.y1-subject.y0+1)
			if math.Abs(aspect/tc.aspect-1) > 0.12 {
				t.Errorf("%q (transparent %v) is %.2f wide for its height, want %.2f", tc.prompt, transparent, aspect, tc.aspect)
			}
			report, err := imageinspect.Inspect(file.Data, imageinspect.Limits{})
			if err != nil || report.HasAlpha != transparent {
				t.Errorf("%q: transparent %v answered %+v %v", tc.prompt, transparent, report, err)
			}
			if again, _ := drawPicture(drawnKeyOf(spec), tc.reference); !bytes.Equal(again.Data, file.Data) {
				t.Errorf("%q is not stable", tc.prompt)
			}
		}
	}
}

// An edge the part shares with another part stays straight.
func TestAPartKeepsItsStraightEdges(t *testing.T) {
	reference := flatPicture(t, "png", 512, 512, [3]uint8{250, 250, 250}, flatFigure)
	subject := referenceSubjectOf(reference)
	torso := flatReferenceOf(reference, subject).partOf(sceneOf(PictureSpec{Prompt: "Only the torso", Reference: reference}))
	if torso.x0 != 195 || torso.x1 != 316 || torso.y0 != 170 || torso.y1 != 339 {
		t.Fatalf("the torso is at %d,%d..%d,%d", torso.x0, torso.y0, torso.x1, torso.y1)
	}
	for y := torso.y0; y <= torso.y1; y++ {
		for x := torso.x0; x <= torso.x1; x++ {
			if torso.at(x, y)[3] != 255 || torso.colour(x, y) != floats(shirtRGB) {
				t.Fatalf("the torso has a hole at %d,%d", x, y)
			}
		}
	}
}

// The face keeps its eyes, and only them; the hair around the face has none.
func TestAPartKeepsWhatLiesInsideIt(t *testing.T) {
	reference := flatPicture(t, "png", 420, 660, [3]uint8{210, 226, 240}, otherFigure)
	count := func(prompt string) (eyes, gold int) {
		file, err := Picture(PictureSpec{Format: "png", Width: 640, Height: 640, Prompt: prompt, Reference: reference, Transparent: true})
		if err != nil {
			t.Fatal(err)
		}
		subject, _ := subjectColours(t, file.Data)
		for y := subject.y0; y <= subject.y1; y++ {
			for x := subject.x0; x <= subject.x1; x++ {
				if colour := subject.colour(x, y); subject.at(x, y)[3] > 200 && distance(colour, [3]float64{20, 20, 30}) < 20 {
					eyes++
				} else if subject.at(x, y)[3] > 200 && distance(colour, floats(goldRGB)) < 20 {
					gold++
				}
			}
		}
		return eyes, gold
	}
	if eyes, gold := count("Only the face of the girl"); eyes == 0 || gold > 0 {
		t.Errorf("the face has %d eye and %d hair pixels", eyes, gold)
	}
	if eyes, gold := count("Only the hair of the girl"); eyes > 0 || gold == 0 {
		t.Errorf("the hair has %d eye and %d hair pixels", eyes, gold)
	}
}

// A part the reference does not surely show is a flat silhouette in one of the
// reference's colours, and different parts stay different.
func TestAPartThatCannotBeTakenIsAFlatDrawing(t *testing.T) {
	reference := flatPicture(t, "png", 512, 512, [3]uint8{250, 250, 250}, flatFigure)
	pictures := map[string][]byte{}
	for _, prompt := range []string{"只画角色的帽子", "Only the cape of the character", "只画角色的腰带", "只画红色的盾牌和帽子", "Only the shoes", "单独画出徽章", "单独画出流苏"} {
		file, err := Picture(PictureSpec{Format: "png", Width: 512, Height: 512, Prompt: prompt, Reference: reference, Transparent: true})
		if err != nil {
			t.Fatal(err)
		}
		subject, colours := subjectColours(t, file.Data)
		if len(colours) != 1 {
			t.Errorf("%q has %d colours: %v", prompt, len(colours), colours)
		}
		best := math.Inf(1)
		for _, part := range flatFigure {
			best = math.Min(best, distance(colours[0], floats(part.rgb)))
		}
		if best > 8 || subject.x0 == 0 {
			t.Errorf("%q is %v, no colour of the reference", prompt, colours[0])
		}
		for other, data := range pictures {
			if bytes.Equal(data, file.Data) {
				t.Errorf("%q and %q are one picture", prompt, other)
			}
		}
		pictures[prompt] = file.Data
	}
	// A word on the part would be a second thing to reject.
	subject := referenceSubjectOf(reference)
	scene := sceneOf(PictureSpec{Prompt: "Only the round emblem, flat", Reference: reference})
	if shape := rowsOf(PictureSpec{Width: 512, Height: 512}, scene, reference).(*figureShape); subject == nil || scene.caption == "" || !shape.flat || shape.mark != nil {
		t.Errorf("a flat drawing carries the word %q", scene.caption)
	}
	left, _ := Picture(PictureSpec{Format: "png", Width: 300, Height: 300, Prompt: "Only the left arm", Reference: flatPicture(t, "png", 200, 200, [3]uint8{255, 255, 255}, []block{{60, 60, 140, 140, false, redRGB}})})
	right, _ := Picture(PictureSpec{Format: "png", Width: 300, Height: 300, Prompt: "Only the right arm", Reference: flatPicture(t, "png", 200, 200, [3]uint8{255, 255, 255}, []block{{60, 60, 140, 140, false, redRGB}})})
	if bytes.Equal(left.Data, right.Data) {
		t.Error("a drawn left arm and right arm are one picture")
	}
}

// Requests that ask for no part, views and references that are not flat do not
// go through any of this.
func TestOnlyPartsOfFlatReferencesAreTaken(t *testing.T) {
	flat := flatPicture(t, "png", 512, 512, [3]uint8{250, 250, 250}, flatFigure)
	for _, tc := range []struct {
		prompt, view string
		part         bool
	}{
		{"只画角色的头发", "", true},
		{"只画角色的头发，正面视图", "", true},
		{"只画角色的头发，背面视图", "", false},
		{"只画角色的头发", ViewFront, false},
		{"把头发改成红色", "", false},
		{"Extract the character from the photo", "", false},
		{"只保留红色的角色", "", false},
		{"Extract a grey line drawing of the character", "", false},
		{"单独画出角色的红色版本", "", false},
		{"Use the approved front view as the identity anchor. Render a clean left view of that same subject.", "", false},
	} {
		if scene := sceneOf(PictureSpec{Prompt: tc.prompt, View: tc.view, Reference: flat}); scene.part != tc.part || (tc.part && scene.keep) {
			t.Errorf("%q (view %q) resolves to %+v", tc.prompt, tc.view, scene)
		}
	}
	if sceneOf(PictureSpec{Prompt: "只画角色的头发"}).part {
		t.Error("a prompt without a reference asks for a part of it")
	}
	for shape := range subjectShapes {
		if shape == "hexagon" {
			continue // one plain polygon with a narrow bevel is nearly flat
		}
		file, err := encodePNGRows(newFigureShape(PictureSpec{Width: 512, Height: 512}, pictureScene{shape: shape}, &[3]float64{60, 120, 180}), 512, 512)
		if err != nil {
			t.Fatal(err)
		}
		if subject := referenceSubjectOf(string(file)); flatReferenceOf(string(file), subject) != nil {
			t.Errorf("the shaded %s counts as a flat picture", shape)
		}
	}
}
