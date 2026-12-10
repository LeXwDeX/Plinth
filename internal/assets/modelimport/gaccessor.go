package modelimport

import (
	"encoding/binary"
	"math"
)

// accessor reading: one decode path into float32 for every attribute, index,
// joint, weight and matrix, so KHR_mesh_quantization (normalized and integer
// positions, texture coordinates) and sparse accessors need no second path.

type componentKind struct {
	width  int
	signed bool
	float  bool
}

func componentOf(code int) (componentKind, bool) {
	switch code {
	case 5120:
		return componentKind{1, true, false}, true
	case 5121:
		return componentKind{1, false, false}, true
	case 5122:
		return componentKind{2, true, false}, true
	case 5123:
		return componentKind{2, false, false}, true
	case 5125:
		return componentKind{4, false, false}, true
	case 5126:
		return componentKind{4, true, true}, true
	}
	return componentKind{}, false
}

func componentCount(kind string) int {
	switch kind {
	case "SCALAR":
		return 1
	case "VEC2":
		return 2
	case "VEC3":
		return 3
	case "VEC4", "MAT2":
		return 4
	case "MAT3":
		return 9
	case "MAT4":
		return 16
	}
	return 0
}

func decodeComponent(b []byte, kind componentKind, normalized bool) float32 {
	switch {
	case kind.float:
		return math.Float32frombits(binary.LittleEndian.Uint32(b))
	case kind.width == 1 && kind.signed:
		v := float32(int8(b[0]))
		if normalized {
			return max(v/127, -1)
		}
		return v
	case kind.width == 1:
		v := float32(b[0])
		if normalized {
			return v / 255
		}
		return v
	case kind.width == 2 && kind.signed:
		v := float32(int16(binary.LittleEndian.Uint16(b)))
		if normalized {
			return max(v/32767, -1)
		}
		return v
	case kind.width == 2:
		v := float32(binary.LittleEndian.Uint16(b))
		if normalized {
			return v / 65535
		}
		return v
	}
	return float32(binary.LittleEndian.Uint32(b))
}

type viewSlice struct {
	data   []byte
	stride int
}

// view returns the bytes of a bufferView and its stride (0: tightly packed).
func (r *reader) view(index int) (viewSlice, error) {
	if index < 0 || index >= len(r.doc.BufferViews) {
		return viewSlice{}, refuse("corrupt", "", nil)
	}
	view := r.doc.BufferViews[index]
	for name, rule := range knownExtensions {
		if _, present := view.Extensions[name]; present && rule.action == extReject {
			return viewSlice{}, refuse(rule.reason, "", nil)
		}
	}
	if view.Buffer < 0 || view.Buffer >= len(r.buffers) || view.ByteOffset < 0 || view.ByteLength <= 0 || view.ByteStride < 0 {
		return viewSlice{}, refuse("corrupt", "", nil)
	}
	buffer := r.buffers[view.Buffer]
	if buffer == nil {
		return viewSlice{}, refuse("external_buffer", "", nil)
	}
	// The file's numbers are 64-bit: compare by subtraction, never by sum.
	if view.ByteOffset > len(buffer) || view.ByteLength > len(buffer)-view.ByteOffset {
		return viewSlice{}, refuse("corrupt", "", nil)
	}
	return viewSlice{data: buffer[view.ByteOffset : view.ByteOffset+view.ByteLength], stride: view.ByteStride}, nil
}

// spans reports whether count elements of element bytes, the first at offset
// and each stride bytes after the previous one, lie inside size bytes. The
// numbers come from the file as 64-bit integers, so no sum or product of them
// is formed: each step is a subtraction or a division of values already known
// to be in range, which cannot overflow.
func spans(size, offset, count, stride, element int) bool {
	if size < 0 || offset < 0 || count <= 0 || stride <= 0 || element <= 0 || offset > size || element > size-offset {
		return false
	}
	room := size - offset - element // bytes left after the first element
	return count-1 <= room/stride
}

// decoded is one accessor as float32 values, components per element.
type decoded struct {
	values []float32
	count  int
	comps  int
}

// accessor decodes accessor index. A missing bufferView is zeros (plus the
// sparse overlay), as glTF defines.
func (r *reader) accessor(index int) (decoded, error) {
	if index < 0 || index >= len(r.doc.Accessors) {
		return decoded{}, refuse("corrupt", "", nil)
	}
	acc := r.doc.Accessors[index]
	kind, known := componentOf(acc.ComponentType)
	comps := componentCount(acc.Type)
	if !known || comps == 0 || acc.Count <= 0 || acc.ByteOffset < 0 {
		return decoded{}, refuse("corrupt", "", nil)
	}
	if comps > 4 && !(kind.float && (comps == 16 || comps == 9)) {
		return decoded{}, refuse("corrupt", "", nil)
	}
	if acc.Normalized && kind.float {
		return decoded{}, refuse("corrupt", "", nil)
	}
	if int64(acc.Count) > r.elementCap {
		return decoded{}, refuse("limit_geometry", "", nil)
	}
	element := kind.width * comps
	// The count is checked against the bytes that back it before anything is
	// allocated: a few hundred bytes of JSON must not size a large slice.
	var view viewSlice
	stride := element
	if acc.BufferView != nil {
		var err error
		if view, err = r.view(*acc.BufferView); err != nil {
			return decoded{}, err
		}
		if view.stride != 0 {
			stride = view.stride
		}
		if stride < element || kind.width > 1 && (stride%kind.width != 0 || acc.ByteOffset%kind.width != 0) {
			return decoded{}, refuse("corrupt", "", nil)
		}
		if !spans(len(view.data), acc.ByteOffset, acc.Count, stride, element) {
			return decoded{}, refuse("corrupt", "", nil)
		}
	} else if int64(acc.Count)*int64(comps) > 4*r.policy.Limits.MaxVertices {
		// Without a bufferView the values are zeros (plus a sparse overlay):
		// nothing in the file backs the count, so it is bounded by what a
		// static model can hold (a VEC4 per vertex at most).
		return decoded{}, refuse("limit_geometry", "", nil)
	}
	if err := r.meter.spend(int64(acc.Count) * int64(comps)); err != nil {
		return decoded{}, err
	}
	out := decoded{values: make([]float32, acc.Count*comps), count: acc.Count, comps: comps}
	if acc.BufferView != nil {
		for i := 0; i < acc.Count; i++ {
			base := acc.ByteOffset + i*stride
			for j := 0; j < comps; j++ {
				out.values[i*comps+j] = decodeComponent(view.data[base+j*kind.width:], kind, acc.Normalized)
			}
		}
	}
	if acc.Sparse != nil {
		if err := r.applySparse(&out, acc, kind); err != nil {
			return decoded{}, err
		}
	}
	for _, v := range out.values {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return decoded{}, refuse("corrupt", "", nil)
		}
	}
	return out, nil
}

func (r *reader) applySparse(out *decoded, acc gAccessor, kind componentKind) error {
	sparse := acc.Sparse
	if sparse.Count <= 0 || sparse.Count > acc.Count || sparse.Indices.ByteOffset < 0 || sparse.Values.ByteOffset < 0 {
		return refuse("corrupt", "", nil)
	}
	indexKind, ok := componentOf(sparse.Indices.ComponentType)
	if !ok || indexKind.float || indexKind.signed {
		return refuse("corrupt", "", nil)
	}
	indices, err := r.view(sparse.Indices.BufferView)
	if err != nil {
		return err
	}
	values, err := r.view(sparse.Values.BufferView)
	if err != nil {
		return err
	}
	element := kind.width * out.comps
	if !spans(len(indices.data), sparse.Indices.ByteOffset, sparse.Count, indexKind.width, indexKind.width) ||
		!spans(len(values.data), sparse.Values.ByteOffset, sparse.Count, element, element) {
		return refuse("corrupt", "", nil)
	}
	if err := r.meter.spend(int64(sparse.Count) * int64(out.comps)); err != nil {
		return err
	}
	for i := 0; i < sparse.Count; i++ {
		raw := indices.data[sparse.Indices.ByteOffset+i*indexKind.width:]
		var target int64
		switch indexKind.width {
		case 1:
			target = int64(raw[0])
		case 2:
			target = int64(binary.LittleEndian.Uint16(raw))
		default:
			target = int64(binary.LittleEndian.Uint32(raw))
		}
		if target >= int64(acc.Count) {
			return refuse("corrupt", "", nil)
		}
		for j := 0; j < out.comps; j++ {
			out.values[int(target)*out.comps+j] = decodeComponent(values.data[sparse.Values.ByteOffset+i*element+j*kind.width:], kind, acc.Normalized)
		}
	}
	return nil
}

// triples, quads and pairs reshape a decoded accessor of the right width.
func (d decoded) vec3() ([][3]float32, error) {
	if d.comps != 3 {
		return nil, refuse("corrupt", "", nil)
	}
	out := make([][3]float32, d.count)
	for i := range out {
		out[i] = [3]float32{d.values[3*i], d.values[3*i+1], d.values[3*i+2]}
	}
	return out, nil
}

func (d decoded) vec2() ([][2]float32, error) {
	if d.comps != 2 {
		return nil, refuse("corrupt", "", nil)
	}
	out := make([][2]float32, d.count)
	for i := range out {
		out[i] = [2]float32{d.values[2*i], d.values[2*i+1]}
	}
	return out, nil
}

func (d decoded) vec4() ([][4]float32, error) {
	if d.comps != 4 {
		return nil, refuse("corrupt", "", nil)
	}
	out := make([][4]float32, d.count)
	for i := range out {
		out[i] = [4]float32{d.values[4*i], d.values[4*i+1], d.values[4*i+2], d.values[4*i+3]}
	}
	return out, nil
}

// scalars reads an index accessor: SCALAR, non-negative integers that fit.
func (d decoded) scalars() ([]uint32, error) {
	if d.comps != 1 {
		return nil, refuse("corrupt", "", nil)
	}
	out := make([]uint32, d.count)
	for i, v := range d.values {
		if v < 0 || v >= 1<<31 || v != float32(math.Trunc(float64(v))) {
			return nil, refuse("corrupt", "", nil)
		}
		out[i] = uint32(v)
	}
	return out, nil
}
