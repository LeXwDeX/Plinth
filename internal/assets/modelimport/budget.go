package modelimport

import (
	"bytes"
	"context"
	"math"
	"strconv"
)

// Budget is what the Schema declares for one conversion beyond the static model
// profile's own limits (provider_options of the import Offering, #1029): the
// converters keep no limit of their own, so a zero field refuses everything it
// bounds. MaxWork bounds the elements a converter visits, so a small hostile
// file cannot cost unbounded CPU (the profile limits bound the size of what
// comes out). The rest are early refusals of a shape that would allocate or
// loop before the work meter notices: MaxTextLine one line of a text model and
// the whole PLY header, MaxFaceVertices one polygon a fan triangulation
// expands, MaxPLYHeaderItems the elements of a PLY header and the properties of
// one element, MaxSkinSets the JOINTS_n/WEIGHTS_n sets of one skinned primitive.
// MaxFBXMemoryPages (#956) is the whole linear memory, in 64 KiB pages, of the
// sandbox that reads an FBX; ufbx's temporary and result allocators get half of
// it each.
type Budget struct {
	MaxWork           int64
	MaxTextLine       int64
	MaxFaceVertices   int64
	MaxPLYHeaderItems int64
	MaxSkinSets       int64
	MaxFBXMemoryPages int64
}

type meter struct {
	ctx    context.Context
	left   int64
	budget Budget
	// imageLeft is the work still allowed for decoding the pixels of embedded
	// textures (#1070) and imagePixels the pixels decoded so far. It is its own
	// allowance of the same declared size as MaxWork, not a share of `left`: a
	// model that is large in geometry would otherwise be refused as too much
	// work because its textures were checked, which it never was before.
	imageLeft   int64
	imagePixels int64
}

func newMeter(ctx context.Context, budget Budget) *meter {
	return &meter{ctx: ctx, left: budget.MaxWork, budget: budget, imageLeft: budget.MaxWork}
}

// spend charges n units. A canceled context is returned as itself so the
// caller reports a cancellation, never a refusal.
func (m *meter) spend(n int64) error {
	if err := m.ctx.Err(); err != nil {
		return err
	}
	if n < 0 || n > m.left {
		return refuse("limit_work", "", nil)
	}
	m.left -= n
	return nil
}

// eachLine calls fn for every line of raw (LF, CRLF or CR ended), charging the
// meter per line. An over-long line is refused, not truncated.
func eachLine(raw []byte, m *meter, fn func(line []byte) error) error {
	for len(raw) > 0 {
		end := bytes.IndexAny(raw, "\r\n")
		var line []byte
		if end < 0 {
			line, raw = raw, nil
		} else {
			line = raw[:end]
			skip := 1
			if raw[end] == '\r' && end+1 < len(raw) && raw[end+1] == '\n' {
				skip = 2
			}
			raw = raw[end+skip:]
		}
		if int64(len(line)) > m.budget.MaxTextLine {
			return refuse("limit_text", "", nil)
		}
		if err := m.spend(1 + int64(len(line))/64); err != nil {
			return err
		}
		if err := fn(line); err != nil {
			return err
		}
	}
	return nil
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\v' || c == '\f' }

// fieldsOf splits line on blanks into dst without allocating per field.
func fieldsOf(line []byte, dst [][]byte) [][]byte {
	dst = dst[:0]
	for i := 0; i < len(line); {
		for i < len(line) && isSpace(line[i]) {
			i++
		}
		start := i
		for i < len(line) && !isSpace(line[i]) {
			i++
		}
		if i > start {
			dst = append(dst, line[start:i])
		}
	}
	return dst
}

// parseNumber reads a finite decimal number; NaN, infinities and values that do
// not fit a float32 are refused so no later stage meets a non-finite vertex.
func parseNumber(token []byte) (float32, bool) {
	value, err := strconv.ParseFloat(string(token), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	narrow := float32(value)
	if math.IsInf(float64(narrow), 0) {
		return 0, false
	}
	return narrow, true
}
