package modelimport

import (
	"bytes"
	"context"
	"strconv"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// OBJ. Conventions, also stated in docs/product.md: coordinates are written
// unchanged (right-handed, Y up, one unit = one meter, so a Z-up export lies
// down until it is rotated in the stage); the texture coordinate's V is
// flipped to glTF's top-left origin; polygons are cut as a fan from their first
// corner, which is right for convex faces; groups, objects, smoothing groups
// and materials are ignored and every face becomes one primitive. The .mtl
// file and its textures are never read (single-file rule), so the model comes
// in untextured and the notice says so. A `v x y z r g b` vertex color is kept
// as COLOR_0. Normals and texture coordinates are kept only when every face
// corner has one; a face missing one drops that attribute for the whole file.

func sniffOBJ(head []byte, size int64) error {
	if bytes.IndexByte(head, 0) >= 0 {
		return refuse("format_mismatch", "OBJ", nil)
	}
	return nil
}

type objCorner [3]int32

func convertOBJ(ctx context.Context, raw []byte, policy modelinput.Policy, budget Budget) (Result, error) {
	m := newMeter(ctx, budget)
	limits := policy.Limits
	var (
		positions [][3]float32
		colors    [][3]float32
		hasColor  bool
		uvs       [][2]float32
		normals   [][3]float32
		fields    [][]byte
		face      []uint32
		external  bool
		corners   = map[objCorner]uint32{}
		keys      []objCorner
		indices   []uint32
		faceUV    = true
		faceN     = true
		triangles int64
	)
	numbers := func(tokens [][]byte, out []float32) bool {
		for i := range out {
			v, ok := parseNumber(tokens[i])
			if !ok {
				return false
			}
			out[i] = v
		}
		return true
	}
	resolve := func(token []byte, count int) (int32, error) {
		if len(token) == 0 {
			return 0, nil
		}
		value, err := strconv.ParseInt(string(token), 10, 32)
		if err != nil || value == 0 {
			return 0, refuse("corrupt", "", nil)
		}
		if value < 0 {
			value += int64(count) + 1
		}
		if value < 1 || value > int64(count) {
			return 0, refuse("corrupt", "", nil)
		}
		return int32(value), nil
	}
	err := eachLine(raw, m, func(line []byte) error {
		fields = fieldsOf(line, fields)
		if len(fields) == 0 || fields[0][0] == '#' {
			return nil
		}
		switch string(fields[0]) {
		case "v":
			if len(fields) < 4 {
				return refuse("corrupt", "", nil)
			}
			if int64(len(positions)) >= limits.MaxVertices {
				return refuse("limit_geometry", "", nil)
			}
			var p [3]float32
			if !numbers(fields[1:], p[:]) {
				return refuse("corrupt", "", nil)
			}
			color := [3]float32{1, 1, 1}
			if len(fields) == 7 {
				if !numbers(fields[4:], color[:]) {
					return refuse("corrupt", "", nil)
				}
				for i, c := range color {
					color[i] = min(max(c, 0), 1)
				}
				if !hasColor {
					// The vertices before the first colored one are white;
					// a file with no colors never pays for the array (#1030).
					hasColor = true
					colors = make([][3]float32, len(positions), cap(positions))
					for i := range colors {
						colors[i] = [3]float32{1, 1, 1}
					}
				}
			}
			positions = append(positions, p)
			if hasColor {
				colors = append(colors, color)
			}
		case "vt":
			// "vt u [v [w]]": v is optional and defaults to 0.
			if len(fields) < 2 {
				return refuse("corrupt", "", nil)
			}
			if int64(len(uvs)) >= limits.MaxVertices {
				return refuse("limit_geometry", "", nil)
			}
			var t [2]float32
			if !numbers(fields[1:min(len(fields), 3)], t[:min(len(fields)-1, 2)]) {
				return refuse("corrupt", "", nil)
			}
			uvs = append(uvs, [2]float32{t[0], 1 - t[1]})
		case "vn":
			if len(fields) < 4 {
				return refuse("corrupt", "", nil)
			}
			if int64(len(normals)) >= limits.MaxVertices {
				return refuse("limit_geometry", "", nil)
			}
			var n [3]float32
			if !numbers(fields[1:], n[:]) {
				return refuse("corrupt", "", nil)
			}
			normals = append(normals, n)
		case "f":
			count := len(fields) - 1
			if count < 3 {
				return refuse("corrupt", "", nil)
			}
			if int64(count) > m.budget.MaxFaceVertices {
				return refuse("limit_text", "", nil)
			}
			if err := m.spend(int64(count)); err != nil {
				return err
			}
			triangles += int64(count - 2)
			if triangles > limits.MaxTriangles {
				return refuse("limit_geometry", "", nil)
			}
			face = face[:0]
			for i := 0; i < count; i++ {
				// "v", "v/t", "v//n" or "v/t/n": split in place, no slice per corner.
				rest := fields[1+i]
				var corner objCorner
				for part := 0; ; part++ {
					if part == 3 {
						return refuse("corrupt", "", nil)
					}
					token, tail, more := bytes.Cut(rest, []byte("/"))
					limit := len(positions)
					if part == 1 {
						limit = len(uvs)
					} else if part == 2 {
						limit = len(normals)
					}
					index, err := resolve(token, limit)
					if err != nil {
						return err
					}
					corner[part] = index
					if !more {
						break
					}
					rest = tail
				}
				if corner[0] == 0 {
					return refuse("corrupt", "", nil)
				}
				if corner[1] == 0 {
					faceUV = false
				}
				if corner[2] == 0 {
					faceN = false
				}
				index, known := corners[corner]
				if !known {
					if int64(len(keys)) >= limits.MaxVertices {
						return refuse("limit_geometry", "", nil)
					}
					index = uint32(len(keys))
					corners[corner] = index
					keys = append(keys, corner)
				}
				face = append(face, index)
			}
			for i := 1; i+1 < count; i++ {
				indices = append(indices, face[0], face[i], face[i+1])
			}
		case "mtllib", "usemtl":
			external = true
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	if len(indices) == 0 {
		return Result{}, refuse("no_geometry", "", nil)
	}
	// The weld table is not needed once the corners are numbered.
	corners = nil
	prim := primitive{positions: make([][3]float32, len(keys)), indices: indices, material: -1}
	var vertexColors [][4]float32
	if hasColor {
		vertexColors = make([][4]float32, len(keys))
	}
	if faceUV {
		prim.uvs = [][][2]float32{make([][2]float32, len(keys))}
	}
	if faceN {
		prim.normals = make([][3]float32, len(keys))
	}
	for i, key := range keys {
		prim.positions[i] = positions[key[0]-1]
		if hasColor {
			c := colors[key[0]-1]
			vertexColors[i] = [4]float32{c[0], c[1], c[2], 1}
		}
		if faceUV {
			prim.uvs[0][i] = uvs[key[1]-1]
		}
		if faceN {
			prim.normals[i] = normals[key[2]-1]
		}
	}
	if hasColor {
		prim.colors, prim.colorAlpha = [][][4]float32{vertexColors}, []bool{false}
	}
	if faceN && !unitNormals(prim.normals) {
		prim.normals = nil
	}
	var result Result
	if external {
		result.Notices = append(result.Notices, NoticeExternalIgnored)
	}
	return finishMesh(ctx, prim, policy, result)
}
