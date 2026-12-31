package fakeupstream

// faintAlpha is the highest alpha of a faint background pixel, and one clear
// pixel in faintEvery is faint: on a cut-out whose background is two thirds of
// the picture or more, that is 0.1 % to 0.2 % of the pixels. In the eight real
// Gemini answers it was 0.11 % to 1.42 % at 1K and 0.05 % at 4K (#1369). Where
// the pixels lie is constructed.
const (
	faintAlpha = 5
	faintEvery = 600
)

// nearClearRows is a transparent drawing whose background is almost, not
// exactly, clear (PictureSpec.NearClear). Only pixels the drawing left at alpha
// 0 change, and only in alpha, so the subject and its rim stay as drawn.
type nearClearRows struct {
	rowSource
	width, height int
	corner        byte
}

func (r nearClearRows) renderRow(y int, row []byte) {
	r.rowSource.renderRow(y, row)
	for x := range r.width {
		if row[4*x+3] == 0 {
			row[4*x+3] = r.background(x, y)
		}
	}
}

// background is the alpha of a background pixel. It follows from the position
// alone, so the same request answers the same bytes again. The corners are
// fixed, so every picture has the whole observed range there: the highest value
// at the top left, where a check looks first, and a clear one opposite.
func (r nearClearRows) background(x, y int) byte {
	if left, top := x == 0, y == 0; (left || x == r.width-1) && (top || y == r.height-1) {
		switch {
		case left && top:
			return r.corner
		case left:
			return min(r.corner, 3)
		case top:
			return min(r.corner, 1)
		}
		return 0
	}
	hash := positionHash(x, y)
	if hash%faintEvery != 0 {
		return 0
	}
	return byte(1 + hash/faintEvery%faintAlpha)
}

// positionHash scatters pixel positions, the same way every time.
func positionHash(x, y int) uint32 {
	hash := uint32(x)*0x9E3779B1 ^ uint32(y)*0x85EBCA77
	hash ^= hash >> 15
	hash *= 0xC2B2AE3D
	hash ^= hash >> 13
	hash *= 0x27D4EB2F
	return hash ^ hash>>16
}

// hiddenColour is the colour a real Qwen-Image 3.5 cut-out kept under its
// clear background (#1480, one 2048x2048 answer: 90 % of the background pixels
// have exactly this colour, the rest is close to it).
var hiddenColour = [3]byte{165, 57, 209}

// hiddenColourRows is a transparent drawing whose clear background keeps a
// colour (PictureSpec.HiddenColour). In the real answer 61 % of the background
// had alpha 1 and 39 % alpha 0, and the corners had 1, 0, 0 and 2. The shares
// and the corners follow it; where the pixels lie (whole 16-pixel cells, so the
// file stays small) is constructed. The subject and its rim stay as drawn.
type hiddenColourRows struct {
	rowSource
	width, height int
}

func (r hiddenColourRows) renderRow(y int, row []byte) {
	r.rowSource.renderRow(y, row)
	for x := range r.width {
		if row[4*x+3] == 0 {
			copy(row[4*x:], hiddenColour[:])
			row[4*x+3] = r.background(x, y)
		}
	}
}

func (r hiddenColourRows) background(x, y int) byte {
	if left, top := x == 0, y == 0; (left || x == r.width-1) && (top || y == r.height-1) {
		switch {
		case left && top:
			return 1
		case left || top:
			return 0
		}
		return 2
	}
	if positionHash(x/16, y/16)%100 < 61 {
		return 1
	}
	return 0
}
