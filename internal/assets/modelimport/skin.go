package modelimport

import (
	"math"
	"strconv"
)

// Skinned meshes are baked once, at the pose the file stores (every node at its
// default translation, rotation and scale, no animation applied): each vertex
// becomes the weight-normalized blend of its joints' matrices, the platform
// inspector's own rule (internal/modelinspect/pose.go). Reading the stored
// vertices unchanged would only be right when the skeleton's bind matrices
// cancel exactly; a skeleton carrying a 0.01 scale (Mixamo, FBX exports) or an
// axis rotation would otherwise import 100 times too large or turned. The
// inverse bind matrices are consumed here and never written.

type skinPose struct {
	// matrices[j] maps a stored vertex to the skinned node's own space:
	// inverse(world(node)) * world(joint j) * inverseBind(j).
	matrices []mat4
	normals  []mat3
	mirrored bool
}

func (r *reader) skinPose(nodeIndex, skinIndex int) (*skinPose, error) {
	if skinIndex < 0 || skinIndex >= len(r.doc.Skins) {
		return nil, refuse("corrupt", "", nil)
	}
	skin := r.doc.Skins[skinIndex]
	if len(skin.Joints) == 0 {
		return nil, nil
	}
	inverse, ok := r.world[nodeIndex].invert()
	if !ok {
		return nil, refuse("unsupported_transform", "", nil)
	}
	var bind []float32
	if skin.InverseBindMatrices != nil {
		d, err := r.accessor(*skin.InverseBindMatrices)
		if err != nil {
			return nil, err
		}
		if d.comps != 16 || d.count < len(skin.Joints) {
			return nil, refuse("corrupt", "", nil)
		}
		bind = d.values
	}
	pose := &skinPose{matrices: make([]mat4, len(skin.Joints)), normals: make([]mat3, len(skin.Joints))}
	for j, joint := range skin.Joints {
		if joint < 0 || joint >= len(r.world) {
			return nil, refuse("corrupt", "", nil)
		}
		ibm := identity4()
		if bind != nil {
			for k := 0; k < 16; k++ {
				ibm[k] = float64(bind[j*16+k])
			}
		}
		matrix := inverse.mul(r.world[joint]).mul(ibm)
		if !matrix.finite() {
			return nil, refuse("corrupt", "", nil)
		}
		pose.matrices[j] = matrix
		pose.normals[j] = matrix.normalMatrix()
	}
	pose.mirrored = pose.matrices[0].det3() < 0
	return pose, nil
}

func (a mat4) pointF(p [3]float32) [3]float64 {
	x, y, z := float64(p[0]), float64(p[1]), float64(p[2])
	return [3]float64{
		a[0]*x + a[4]*y + a[8]*z + a[12],
		a[1]*x + a[5]*y + a[9]*z + a[13],
		a[2]*x + a[6]*y + a[10]*z + a[14],
	}
}

func (a mat4) linear(v [3]float32) [3]float64 {
	x, y, z := float64(v[0]), float64(v[1]), float64(v[2])
	return [3]float64{a[0]*x + a[4]*y + a[8]*z, a[1]*x + a[5]*y + a[9]*z, a[2]*x + a[6]*y + a[10]*z}
}

// bake replaces the stored vertices of a skinned primitive with the posed
// ones. It reports false when the primitive has no joint and weight data,
// which then keeps its stored vertices (it is placed by its node like any
// rigid mesh).
func (r *reader) bake(out *primitive, p gPrimitive, pose *skinPose) (bool, error) {
	type influence struct {
		joints, weights decoded
	}
	var sets []influence
	for set := 0; ; set++ {
		jointIndex, hasJoints := p.Attributes["JOINTS_"+strconv.Itoa(set)]
		weightIndex, hasWeights := p.Attributes["WEIGHTS_"+strconv.Itoa(set)]
		if !hasJoints || !hasWeights {
			break
		}
		joints, err := r.accessor(jointIndex)
		if err != nil {
			return false, err
		}
		weights, err := r.accessor(weightIndex)
		if err != nil {
			return false, err
		}
		if joints.comps != 4 || weights.comps != 4 || joints.count != len(out.positions) || weights.count != len(out.positions) {
			return false, refuse("corrupt", "", nil)
		}
		sets = append(sets, influence{joints, weights})
		if len(sets) > 8 {
			return false, refuse("limit_work", "", nil)
		}
	}
	if len(sets) == 0 {
		return false, nil
	}
	if err := r.meter.spend(int64(len(out.positions)) * int64(len(sets)) * 4); err != nil {
		return false, err
	}
	for i, position := range out.positions {
		var point, normal, tangent [3]float64
		total := 0.0
		for _, set := range sets {
			for c := 0; c < 4; c++ {
				weight := float64(set.weights.values[i*4+c])
				if !(weight > 0) || math.IsInf(weight, 0) {
					continue
				}
				joint := int(set.joints.values[i*4+c])
				if joint < 0 || joint >= len(pose.matrices) {
					return false, refuse("corrupt", "", nil)
				}
				moved := pose.matrices[joint].pointF(position)
				for k := 0; k < 3; k++ {
					point[k] += moved[k] * weight
				}
				if len(out.normals) > 0 {
					turned := pose.normals[joint].apply([3]float64{float64(out.normals[i][0]), float64(out.normals[i][1]), float64(out.normals[i][2])})
					for k := 0; k < 3; k++ {
						normal[k] += turned[k] * weight
					}
				}
				if len(out.tangents) > 0 {
					turned := pose.matrices[joint].linear([3]float32{out.tangents[i][0], out.tangents[i][1], out.tangents[i][2]})
					for k := 0; k < 3; k++ {
						tangent[k] += turned[k] * weight
					}
				}
				total += weight
			}
		}
		if !(total > 0) {
			// No usable weight: the vertex keeps its stored position.
			continue
		}
		out.positions[i] = [3]float32{float32(point[0] / total), float32(point[1] / total), float32(point[2] / total)}
		if len(out.normals) > 0 {
			out.normals[i] = [3]float32{float32(normal[0]), float32(normal[1]), float32(normal[2])}
		}
		if len(out.tangents) > 0 {
			out.tangents[i] = [4]float32{float32(tangent[0]), float32(tangent[1]), float32(tangent[2]), out.tangents[i][3]}
		}
	}
	for _, position := range out.positions {
		for _, v := range position {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				return false, refuse("corrupt", "", nil)
			}
		}
	}
	return true, nil
}
