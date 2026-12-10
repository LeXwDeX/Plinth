package modelimport

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"slices"
	"strconv"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// PLY (ASCII, binary little endian, binary big endian). Conventions, also
// stated in docs/product.md: coordinates are written unchanged (right-handed,
// Y up, one unit = one meter); vertex normals are kept when all three are
// present; vertex colors (red, green, blue and optional alpha) are kept as
// COLOR_0 vertex attributes and are not baked into a texture; texture
// coordinates and a referenced texture file are ignored (single-file rule);
// polygons are cut as a fan from their first corner; every other element
// (edges, materials, user data) is read past and dropped. A header count never
// sizes an allocation on its own: the arrays are reserved for at most the rows
// the rest of the file can hold (backedRows) within the vertex and triangle
// limits (#1030), then filled as the data is read, and the whole file is
// already bounded by the upload size.

func sniffPLY(head []byte, size int64) error {
	if len(head) < 4 {
		return refuse("truncated", "PLY", nil)
	}
	if !bytes.HasPrefix(head, []byte("ply")) || (len(head) > 3 && head[3] != '\n' && head[3] != '\r') {
		return refuse("format_mismatch", "PLY", nil)
	}
	return nil
}

type plyKind struct {
	size   int
	float  bool
	signed bool
}

var plyTypes = map[string]plyKind{
	"char": {1, false, true}, "int8": {1, false, true}, "uchar": {1, false, false}, "uint8": {1, false, false},
	"short": {2, false, true}, "int16": {2, false, true}, "ushort": {2, false, false}, "uint16": {2, false, false},
	"int": {4, false, true}, "int32": {4, false, true}, "uint": {4, false, false}, "uint32": {4, false, false},
	"float": {4, true, true}, "float32": {4, true, true}, "double": {8, true, true}, "float64": {8, true, true},
}

type plyProperty struct {
	name      string
	kind      plyKind
	list      bool
	countKind plyKind
}

type plyElement struct {
	name       string
	count      int64
	properties []plyProperty
}

type plyReader struct {
	data   []byte
	pos    int
	binary bool
	little bool
	meter  *meter
}

func (r *plyReader) token() ([]byte, bool) {
	for r.pos < len(r.data) && (r.data[r.pos] <= ' ') {
		r.pos++
	}
	start := r.pos
	for r.pos < len(r.data) && r.data[r.pos] > ' ' {
		r.pos++
	}
	return r.data[start:r.pos], r.pos > start
}

// value reads one scalar as float64. A binary read that runs past the end is a
// truncated file.
func (r *plyReader) value(kind plyKind) (float64, error) {
	if !r.binary {
		token, ok := r.token()
		if !ok {
			return 0, refuse("corrupt", "", nil)
		}
		number, err := strconv.ParseFloat(string(token), 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, refuse("corrupt", "", nil)
		}
		return number, nil
	}
	if r.pos+kind.size > len(r.data) {
		return 0, refuse("corrupt", "", nil)
	}
	raw := r.data[r.pos : r.pos+kind.size]
	r.pos += kind.size
	var order binary.ByteOrder = binary.BigEndian
	if r.little {
		order = binary.LittleEndian
	}
	switch {
	case kind.float:
		// Binary floats are held to the ASCII rule: a NaN or an infinity is a
		// broken file, not a value to carry into a vertex or a color.
		var number float64
		if kind.size == 4 {
			number = float64(math.Float32frombits(order.Uint32(raw)))
		} else {
			number = math.Float64frombits(order.Uint64(raw))
		}
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, refuse("corrupt", "", nil)
		}
		return number, nil
	case kind.size == 1 && kind.signed:
		return float64(int8(raw[0])), nil
	case kind.size == 1:
		return float64(raw[0]), nil
	case kind.size == 2 && kind.signed:
		return float64(int16(order.Uint16(raw))), nil
	case kind.size == 2:
		return float64(order.Uint16(raw)), nil
	case kind.signed:
		return float64(int32(order.Uint32(raw))), nil
	}
	return float64(order.Uint32(raw)), nil
}

// plyIndexList reports whether a face list property holds the vertex indices.
func plyIndexList(property plyProperty) bool {
	return property.list && (property.name == "vertex_indices" || property.name == "vertex_index")
}

// backedRows is how many rows of an element the rest of the file can hold at
// most: every row takes at least one byte per scalar (the size of its type in a
// binary file, a digit and a separator in a text one) and one per list count.
// indexItems is the fewest items counted in the face's index list: a row that
// adds a triangle holds three, so a reservation of one triangle per row is
// backed by the bytes of three indices, not by an empty list's count alone.
// With indexItems set, an element without an index list backs no rows.
func (r *plyReader) backedRows(element plyElement, indexItems int) int64 {
	var smallest int64
	indexed := false
	for _, property := range element.properties {
		items := 0
		if indexItems > 0 && plyIndexList(property) {
			items, indexed = indexItems, true
		}
		switch {
		case !r.binary && property.list:
			smallest += int64(2 * (1 + items))
		case !r.binary:
			smallest += 2
		case property.list:
			smallest += int64(property.countKind.size + items*property.kind.size)
		default:
			smallest += int64(property.kind.size)
		}
	}
	if smallest == 0 || (indexItems > 0 && !indexed) {
		return 0
	}
	return int64(max(len(r.data)-r.pos, 0)+1) / smallest
}

// plyHeaderEnd finds the line that is exactly "end_header" (blanks around it
// and the line break, LF, CRLF or CR, are allowed). A comment, an obj_info or a
// texture file name that merely contains the text does not end the header. It
// returns the offset where that line starts and the offset where the data
// starts, or -1 when the header never ends. Only the occurrences of the text
// are examined, so a file of nothing but line breaks costs one search, not one
// step per line.
func plyHeaderEnd(raw []byte) (lineStart, dataStart int) {
	return plyHeaderEndWithin(raw, len(raw))
}

// plyHeaderEndSlack is the room past the header length limit that the search
// for the "end_header" line may use: the text itself, the blanks around it and
// its line break. An "end_header" line that starts within the limit but is
// padded with more blanks than that (before the text or after it), in a file
// longer than the window, is refused as over the limit (limit_work) rather
// than searched further: the search stays bounded.
const plyHeaderEndSlack = 256

// plyHeaderEndWithin is plyHeaderEnd looking only at the first window bytes of
// raw, so a header length limit bounds how much of the file is searched. A
// match whose line break the window cuts off is not taken as the header end.
func plyHeaderEndWithin(raw []byte, window int) (lineStart, dataStart int) {
	cut := window < len(raw)
	if cut {
		raw = raw[:max(window, 0)]
	}
	marker := []byte("end_header")
	for from := 0; from < len(raw); {
		found := bytes.Index(raw[from:], marker)
		if found < 0 {
			return -1, -1
		}
		at := from + found
		start := at
		for start > 0 && isSpace(raw[start-1]) {
			start--
		}
		stop := at + len(marker)
		for stop < len(raw) && isSpace(raw[stop]) {
			stop++
		}
		// The end of a cut window says nothing about what follows it.
		ended := stop == len(raw) && !cut
		if stop < len(raw) && (raw[stop] == '\n' || raw[stop] == '\r') {
			ended = !cut || raw[stop] == '\n' || stop+1 < len(raw)
		}
		if (start == 0 || raw[start-1] == '\n' || raw[start-1] == '\r') && ended {
			next := stop
			if next < len(raw) {
				// CRLF is one line break.
				if raw[next] == '\r' && next+1 < len(raw) && raw[next+1] == '\n' {
					next++
				}
				next++
			}
			return start, next
		}
		from = at + 1
	}
	return -1, -1
}

func parsePLYHeader(raw []byte, budget Budget) ([]plyElement, plyReader, bool, error) {
	var reader plyReader
	var elements []plyElement
	external := false
	// The header length limit also bounds the search for its end: only the
	// first MaxTextLine bytes (and the slack for the line itself) are looked
	// at, never the whole file (#1128).
	window := len(raw)
	if budget.MaxTextLine < int64(window) {
		window = int(max(budget.MaxTextLine, 0)) + plyHeaderEndSlack
	}
	end, body := plyHeaderEndWithin(raw, window)
	// A header over a Schema limit (its length, its elements, the properties
	// of one element) is refused as over a limit, not as damaged: the limits
	// are adjustable (#1029), so a well-formed file can be over them. When the
	// window ended before the file did, the header end is not within the limit.
	if end < 0 {
		if window < len(raw) {
			return nil, reader, false, refuse("limit_work", "", nil)
		}
		return nil, reader, false, refuse("corrupt", "", nil)
	}
	if int64(end) > budget.MaxTextLine {
		return nil, reader, false, refuse("limit_work", "", nil)
	}
	var fields [][]byte
	formatSeen := false
	lineNumber := 0
	for _, line := range bytes.FieldsFunc(raw[:end], func(r rune) bool { return r == '\n' || r == '\r' }) {
		lineNumber++
		fields = fieldsOf(line, fields)
		if len(fields) == 0 {
			continue
		}
		switch string(fields[0]) {
		case "ply":
		case "format":
			if len(fields) < 2 {
				return nil, reader, false, refuse("corrupt", "", nil)
			}
			switch string(fields[1]) {
			case "ascii":
			case "binary_little_endian":
				reader.binary, reader.little = true, true
			case "binary_big_endian":
				reader.binary = true
			default:
				return nil, reader, false, refuse("format_mismatch", "PLY", nil)
			}
			formatSeen = true
		case "comment":
			if len(fields) > 1 && bytes.EqualFold(fields[1], []byte("TextureFile")) {
				external = true
			}
		case "obj_info":
		case "element":
			if len(fields) != 3 {
				return nil, reader, false, refuse("corrupt", "", nil)
			}
			if int64(len(elements)) >= budget.MaxPLYHeaderItems {
				return nil, reader, false, refuse("limit_work", "", nil)
			}
			count, err := strconv.ParseInt(string(fields[2]), 10, 64)
			if err != nil || count < 0 || count > math.MaxInt32 {
				return nil, reader, false, refuse("corrupt", "", nil)
			}
			elements = append(elements, plyElement{name: string(fields[1]), count: count})
		case "property":
			if len(elements) == 0 {
				return nil, reader, false, refuse("corrupt", "", nil)
			}
			element := &elements[len(elements)-1]
			if int64(len(element.properties)) >= budget.MaxPLYHeaderItems {
				return nil, reader, false, refuse("limit_work", "", nil)
			}
			if len(fields) == 5 && string(fields[1]) == "list" {
				count, countKnown := plyTypes[string(fields[2])]
				item, itemKnown := plyTypes[string(fields[3])]
				if !countKnown || !itemKnown || count.float {
					return nil, reader, false, refuse("corrupt", "", nil)
				}
				element.properties = append(element.properties, plyProperty{name: string(fields[4]), kind: item, list: true, countKind: count})
			} else if len(fields) == 3 {
				kind, known := plyTypes[string(fields[1])]
				if !known {
					return nil, reader, false, refuse("corrupt", "", nil)
				}
				element.properties = append(element.properties, plyProperty{name: string(fields[2]), kind: kind})
			} else {
				return nil, reader, false, refuse("corrupt", "", nil)
			}
		default:
			if lineNumber > 1 {
				return nil, reader, false, refuse("corrupt", "", nil)
			}
		}
	}
	if !formatSeen {
		return nil, reader, false, refuse("corrupt", "", nil)
	}
	reader.data, reader.pos = raw, body
	return elements, reader, external, nil
}

func convertPLY(ctx context.Context, raw []byte, policy modelinput.Policy, budget Budget) (Result, error) {
	elements, r, external, err := parsePLYHeader(raw, budget)
	if err != nil {
		return Result{}, err
	}
	r.meter = newMeter(ctx, budget)
	limits := policy.Limits
	var positions, normals [][3]float32
	var colors [][4]float32
	colorAlpha := false
	var indices []uint32
	triangles := int64(0)
	var face []uint32
	var values []float64
	for _, element := range elements {
		role := map[string]int{}
		for i, property := range element.properties {
			if !property.list {
				role[property.name] = i
			}
		}
		isVertex := element.name == "vertex"
		isFace := element.name == "face"
		xi, hasX := role["x"]
		yi, hasY := role["y"]
		zi, hasZ := role["z"]
		if isVertex && !(hasX && hasY && hasZ) {
			return Result{}, refuse("corrupt", "", nil)
		}
		nxi, hasN := role["nx"]
		nyi, okY := role["ny"]
		nzi, okZ := role["nz"]
		hasN = hasN && okY && okZ
		ri, hasR := role["red"]
		gi, okG := role["green"]
		bi, okB := role["blue"]
		hasR = hasR && okG && okB
		ai, hasA := role["alpha"]
		if isVertex {
			colorAlpha = hasR && hasA
		}
		// The rows the file can still hold bound what is reserved: a header
		// count alone never sizes an allocation, but the bytes behind it do,
		// so the arrays are made once instead of grown by doubling (#1030).
		// Faces are reserved at one triangle each, counted only over the rows
		// whose bytes can hold three indices: polygons cut into more triangles
		// still grow the index array past the reservation.
		switch {
		case isVertex:
			rows := min(element.count, r.backedRows(element, 0))
			rows = min(rows, max(limits.MaxVertices-int64(len(positions)), 0))
			positions = slices.Grow(positions, int(rows))
			if hasN {
				normals = slices.Grow(normals, int(rows))
			}
			if hasR {
				colors = slices.Grow(colors, int(rows))
			}
		case isFace:
			rows := min(element.count, r.backedRows(element, 3))
			indices = slices.Grow(indices, int(3*min(rows, max(limits.MaxTriangles-triangles, 0))))
		}
		for row := int64(0); row < element.count; row++ {
			if row%256 == 0 {
				if err := r.meter.spend(256 * int64(1+len(element.properties))); err != nil {
					return Result{}, err
				}
			}
			if isVertex && int64(len(positions)) >= limits.MaxVertices {
				return Result{}, refuse("limit_geometry", "", nil)
			}
			values = values[:0]
			face = face[:0]
			for _, property := range element.properties {
				if property.list {
					n, err := r.value(property.countKind)
					if err != nil {
						return Result{}, err
					}
					if n < 0 || n != math.Trunc(n) {
						return Result{}, refuse("corrupt", "", nil)
					}
					if n > float64(budget.MaxFaceVertices) {
						return Result{}, refuse("limit_text", "", nil)
					}
					keep := isFace && plyIndexList(property)
					for i := 0; i < int(n); i++ {
						v, err := r.value(property.kind)
						if err != nil {
							return Result{}, err
						}
						if keep {
							if v < 0 || v != math.Trunc(v) || v >= float64(limits.MaxVertices) {
								return Result{}, refuse("corrupt", "", nil)
							}
							face = append(face, uint32(v))
						}
					}
					values = append(values, 0)
					continue
				}
				v, err := r.value(property.kind)
				if err != nil {
					return Result{}, err
				}
				values = append(values, v)
			}
			switch {
			case isVertex:
				p := [3]float32{float32(values[xi]), float32(values[yi]), float32(values[zi])}
				for _, c := range p {
					if math.IsInf(float64(c), 0) {
						return Result{}, refuse("corrupt", "", nil)
					}
				}
				positions = append(positions, p)
				if hasN {
					normals = append(normals, [3]float32{float32(values[nxi]), float32(values[nyi]), float32(values[nzi])})
				}
				if hasR {
					scale := func(i int) float32 {
						kind := element.properties[i].kind
						v := values[i]
						switch {
						case kind.float:
						case kind.size == 2:
							v /= 65535
						case kind.size == 4:
							v /= 4294967295
						default:
							v /= 255
						}
						return float32(min(max(v, 0), 1))
					}
					c := [4]float32{scale(ri), scale(gi), scale(bi), 1}
					if hasA {
						c[3] = scale(ai)
					}
					colors = append(colors, c)
				}
			case isFace:
				if len(face) >= 3 {
					triangles += int64(len(face) - 2)
					if triangles > limits.MaxTriangles {
						return Result{}, refuse("limit_geometry", "", nil)
					}
					for i := 1; i+1 < len(face); i++ {
						indices = append(indices, face[0], face[i], face[i+1])
					}
				}
			}
		}
	}
	if len(indices) == 0 || len(positions) == 0 {
		return Result{}, refuse("no_geometry", "", nil)
	}
	for _, index := range indices {
		if int(index) >= len(positions) {
			return Result{}, refuse("corrupt", "", nil)
		}
	}
	prim := primitive{positions: positions, indices: indices, material: -1}
	if len(normals) == len(positions) && unitNormals(normals) {
		prim.normals = normals
	}
	if len(colors) == len(positions) {
		prim.colors, prim.colorAlpha = [][][4]float32{colors}, []bool{colorAlpha}
	}
	var result Result
	if external {
		result.Notices = append(result.Notices, NoticeExternalIgnored)
	}
	return finishMesh(ctx, prim, policy, result)
}
