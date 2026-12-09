package modelimport

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// STL (binary and ASCII). Conventions, also stated in docs/product.md: the
// coordinates are written unchanged (the file is read as right-handed, Y up,
// one unit = one meter, so a Z-up CAD export lies down until it is rotated in
// the stage); the facet normals are ignored and left out, so a viewer shades
// the faces flat, which is what STL means; there is no color or texture.
// Vertices that share a position are welded so the result is a connected mesh.

const stlBinaryHeader = 84

func sniffSTL(head []byte, size int64) error {
	text := bytes.TrimLeft(head, "\xef\xbb\xbf \t\r\n")
	if len(text) >= 5 && bytes.EqualFold(text[:5], []byte("solid")) && !bytes.Contains(head, []byte{0}) {
		return nil
	}
	if size < stlBinaryHeader || len(head) < stlBinaryHeader {
		return refuse("truncated", "STL", nil)
	}
	count := int64(binary.LittleEndian.Uint32(head[80:84]))
	if stlBinaryHeader+50*count != size {
		return refuse("length", "STL", nil)
	}
	return nil
}

func convertSTL(ctx context.Context, raw []byte, policy modelinput.Policy, budget Budget) (Result, error) {
	m := newMeter(ctx, budget)
	var weld weldedPositions
	var err error
	if len(raw) >= stlBinaryHeader && stlBinaryHeader+50*int64(binary.LittleEndian.Uint32(raw[80:84])) == int64(len(raw)) {
		err = readBinarySTL(raw, policy, m, &weld)
	} else {
		err = readASCIISTL(raw, policy, m, &weld)
	}
	if err != nil {
		return Result{}, err
	}
	return finishMesh(ctx, primitive{positions: weld.positions, indices: weld.indices, material: -1}, policy, Result{})
}

// weldedPositions merges equal positions. Its table counts toward the vertex
// limit, so a hostile file cannot grow it past the profile's own bound.
type weldedPositions struct {
	positions [][3]float32
	indices   []uint32
	seen      map[[3]float32]uint32
}

func (w *weldedPositions) add(p [3]float32, policy modelinput.Policy) error {
	if w.seen == nil {
		w.seen = map[[3]float32]uint32{}
	}
	index, known := w.seen[p]
	if !known {
		if int64(len(w.positions)) >= policy.Limits.MaxVertices {
			return refuse("limit_geometry", "", nil)
		}
		index = uint32(len(w.positions))
		w.seen[p] = index
		w.positions = append(w.positions, p)
	}
	w.indices = append(w.indices, index)
	return nil
}

func readBinarySTL(raw []byte, policy modelinput.Policy, m *meter, weld *weldedPositions) error {
	count := int64(binary.LittleEndian.Uint32(raw[80:84]))
	if count == 0 {
		return refuse("no_geometry", "", nil)
	}
	if count > policy.Limits.MaxTriangles {
		return refuse("limit_geometry", "", nil)
	}
	weld.indices = make([]uint32, 0, 3*count)
	for i := int64(0); i < count; i++ {
		if i%1024 == 0 {
			if err := m.spend(1024 * 4); err != nil {
				return err
			}
		}
		facet := raw[stlBinaryHeader+50*i:]
		for vertex := 0; vertex < 3; vertex++ {
			var p [3]float32
			for axis := 0; axis < 3; axis++ {
				v := math.Float32frombits(binary.LittleEndian.Uint32(facet[12+12*vertex+4*axis:]))
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
					return refuse("corrupt", "", nil)
				}
				p[axis] = v
			}
			if err := weld.add(p, policy); err != nil {
				return err
			}
		}
	}
	return nil
}

func readASCIISTL(raw []byte, policy modelinput.Policy, m *meter, weld *weldedPositions) error {
	var fields [][]byte
	pending := 0
	var corner [3]float32
	triangles := int64(0)
	err := eachLine(raw, m, func(line []byte) error {
		fields = fieldsOf(line, fields)
		if len(fields) == 0 || !bytes.EqualFold(fields[0], []byte("vertex")) {
			return nil
		}
		if len(fields) != 4 {
			return refuse("corrupt", "", nil)
		}
		for axis := 0; axis < 3; axis++ {
			v, ok := parseNumber(fields[1+axis])
			if !ok {
				return refuse("corrupt", "", nil)
			}
			corner[axis] = v
		}
		if err := weld.add(corner, policy); err != nil {
			return err
		}
		pending++
		if pending == 3 {
			pending = 0
			triangles++
			if triangles > policy.Limits.MaxTriangles {
				return refuse("limit_geometry", "", nil)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if pending != 0 {
		return refuse("corrupt", "", nil)
	}
	if triangles == 0 {
		return refuse("no_geometry", "", nil)
	}
	return nil
}
