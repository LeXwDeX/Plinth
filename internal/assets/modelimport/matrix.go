package modelimport

import "math"

// mat4 is a column-major 4x4 matrix, glTF's layout: element [c*4+r].
type mat4 [16]float64

func identity4() mat4 { return mat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1} }

func (a mat4) mul(b mat4) mat4 {
	var out mat4
	for c := 0; c < 4; c++ {
		for r := 0; r < 4; r++ {
			var sum float64
			for k := 0; k < 4; k++ {
				sum += a[k*4+r] * b[c*4+k]
			}
			out[c*4+r] = sum
		}
	}
	return out
}

func (a mat4) point(p [3]float32) [3]float32 {
	x, y, z := float64(p[0]), float64(p[1]), float64(p[2])
	return [3]float32{
		float32(a[0]*x + a[4]*y + a[8]*z + a[12]),
		float32(a[1]*x + a[5]*y + a[9]*z + a[13]),
		float32(a[2]*x + a[6]*y + a[10]*z + a[14]),
	}
}

func (a mat4) finite() bool {
	for _, v := range a {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// det3 is the determinant of the linear part; a negative value mirrors the
// mesh and reverses its winding.
func (a mat4) det3() float64 {
	return a[0]*(a[5]*a[10]-a[9]*a[6]) - a[4]*(a[1]*a[10]-a[9]*a[2]) + a[8]*(a[1]*a[6]-a[5]*a[2])
}

// mat3 is the linear part used for normals.
type mat3 [9]float64

// normalMatrix is the inverse transpose of the linear part, so a normal stays
// perpendicular to the surface under non-uniform scale.
func (a mat4) normalMatrix() mat3 {
	det := a.det3()
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return mat3{a[0], a[1], a[2], a[4], a[5], a[6], a[8], a[9], a[10]}
	}
	inv := 1 / det
	// Cofactors of the 3x3 (column-major), already the inverse transpose.
	return mat3{
		(a[5]*a[10] - a[9]*a[6]) * inv, (a[8]*a[6] - a[4]*a[10]) * inv, (a[4]*a[9] - a[8]*a[5]) * inv,
		(a[9]*a[2] - a[1]*a[10]) * inv, (a[0]*a[10] - a[8]*a[2]) * inv, (a[8]*a[1] - a[0]*a[9]) * inv,
		(a[1]*a[6] - a[5]*a[2]) * inv, (a[4]*a[2] - a[0]*a[6]) * inv, (a[0]*a[5] - a[4]*a[1]) * inv,
	}
}

func (n mat3) apply(v [3]float64) [3]float64 {
	return [3]float64{
		n[0]*v[0] + n[3]*v[1] + n[6]*v[2],
		n[1]*v[0] + n[4]*v[1] + n[7]*v[2],
		n[2]*v[0] + n[5]*v[1] + n[8]*v[2],
	}
}

// invert returns the inverse of an affine matrix (last row 0 0 0 1).
func (a mat4) invert() (mat4, bool) {
	det := a.det3()
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return mat4{}, false
	}
	n := a.normalMatrix()
	// inverse linear part = transpose of the normal matrix.
	l := mat3{n[0], n[3], n[6], n[1], n[4], n[7], n[2], n[5], n[8]}
	t := l.apply([3]float64{a[12], a[13], a[14]})
	out := mat4{l[0], l[1], l[2], 0, l[3], l[4], l[5], 0, l[6], l[7], l[8], 0, -t[0], -t[1], -t[2], 1}
	return out, out.finite()
}

// fromTRS builds translation * rotation * scale; the quaternion is normalized
// first, and a zero quaternion is the identity.
func fromTRS(t [3]float64, q [4]float64, s [3]float64) mat4 {
	q = normalizeQuat(q)
	x, y, z, w := q[0], q[1], q[2], q[3]
	return mat4{
		(1 - 2*(y*y+z*z)) * s[0], (2 * (x*y + z*w)) * s[0], (2 * (x*z - y*w)) * s[0], 0,
		(2 * (x*y - z*w)) * s[1], (1 - 2*(x*x+z*z)) * s[1], (2 * (y*z + x*w)) * s[1], 0,
		(2 * (x*z + y*w)) * s[2], (2 * (y*z - x*w)) * s[2], (1 - 2*(x*x+y*y)) * s[2], 0,
		t[0], t[1], t[2], 1,
	}
}

func normalizeQuat(q [4]float64) [4]float64 {
	length := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])
	if !(length > 1e-12) || math.IsInf(length, 0) {
		return [4]float64{0, 0, 0, 1}
	}
	return [4]float64{q[0] / length, q[1] / length, q[2] / length, q[3] / length}
}

// decompose splits an affine matrix into translation, rotation and scale. It
// reports false for a matrix with shear or perspective, which the static
// profile cannot express as a node transform.
func (a mat4) decompose() (t [3]float64, q [4]float64, s [3]float64, ok bool) {
	if a[3] != 0 || a[7] != 0 || a[11] != 0 || a[15] != 1 || !a.finite() {
		return t, q, s, false
	}
	t = [3]float64{a[12], a[13], a[14]}
	cols := [3][3]float64{{a[0], a[1], a[2]}, {a[4], a[5], a[6]}, {a[8], a[9], a[10]}}
	for i := range cols {
		s[i] = math.Sqrt(cols[i][0]*cols[i][0] + cols[i][1]*cols[i][1] + cols[i][2]*cols[i][2])
	}
	for i := 0; i < 3; i++ {
		for j := i + 1; j < 3; j++ {
			dot := cols[i][0]*cols[j][0] + cols[i][1]*cols[j][1] + cols[i][2]*cols[j][2]
			if s[i] > 0 && s[j] > 0 && math.Abs(dot) > 1e-4*s[i]*s[j] {
				return t, q, s, false
			}
		}
	}
	if a.det3() < 0 {
		s[0] = -s[0]
	}
	zero := []int{}
	for i := range cols {
		if s[i] == 0 {
			zero = append(zero, i)
			continue
		}
		for k := 0; k < 3; k++ {
			cols[i][k] /= s[i]
		}
	}
	// A zero-scale axis has no direction of its own, but the other axes still
	// carry the rotation: complete the basis so a flattened node keeps its
	// orientation (the zero scale collapses the filled axis again).
	cross := func(a, b [3]float64) [3]float64 {
		return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
	}
	switch len(zero) {
	case 3:
		return t, [4]float64{0, 0, 0, 1}, s, true
	case 2:
		kept := 3 - zero[0] - zero[1]
		a := cols[kept]
		// Any unit vector perpendicular to the kept axis.
		helper := [3]float64{1, 0, 0}
		if math.Abs(a[0]) > 0.9 {
			helper = [3]float64{0, 1, 0}
		}
		b := cross(a, helper)
		length := math.Sqrt(b[0]*b[0] + b[1]*b[1] + b[2]*b[2])
		b = [3]float64{b[0] / length, b[1] / length, b[2] / length}
		next, last := (kept+1)%3, (kept+2)%3
		cols[next], cols[last] = b, cross(a, b)
	case 1:
		missing := zero[0]
		cols[missing] = cross(cols[(missing+1)%3], cols[(missing+2)%3])
	}
	// Rotation matrix R with columns cols[0..2]; standard quaternion extraction.
	r00, r10, r20 := cols[0][0], cols[0][1], cols[0][2]
	r01, r11, r21 := cols[1][0], cols[1][1], cols[1][2]
	r02, r12, r22 := cols[2][0], cols[2][1], cols[2][2]
	trace := r00 + r11 + r22
	switch {
	case trace > 0:
		k := math.Sqrt(trace+1) * 2
		q = [4]float64{(r21 - r12) / k, (r02 - r20) / k, (r10 - r01) / k, 0.25 * k}
	case r00 > r11 && r00 > r22:
		k := math.Sqrt(1+r00-r11-r22) * 2
		q = [4]float64{0.25 * k, (r01 + r10) / k, (r02 + r20) / k, (r21 - r12) / k}
	case r11 > r22:
		k := math.Sqrt(1+r11-r00-r22) * 2
		q = [4]float64{(r01 + r10) / k, 0.25 * k, (r12 + r21) / k, (r02 - r20) / k}
	default:
		k := math.Sqrt(1+r22-r00-r11) * 2
		q = [4]float64{(r02 + r20) / k, (r12 + r21) / k, 0.25 * k, (r10 - r01) / k}
	}
	return t, normalizeQuat(q), s, true
}
