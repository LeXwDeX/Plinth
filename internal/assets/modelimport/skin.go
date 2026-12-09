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
	// bind maps a stored vertex to the node's own space as if the stored
	// position were already in world space: inverse(world(node)). pose.go uses
	// the stored positions as world positions when a skin cannot be evaluated
	// (no joints, a singular inverse bind matrix, missing or unpaired
	// JOINTS_n/WEIGHTS_n, a joint index outside the skin) and for a vertex
	// without a usable weight; the output node still carries world(node), so
	// the bind matrix cancels it.
	bind         mat4
	bindNormal   mat3
	bindMirrored bool
	// bindOnly marks a skin that cannot be evaluated: every vertex takes the
	// bind pose.
	bindOnly bool
}

func (r *reader) skinPose(nodeIndex, skinIndex int) (*skinPose, error) {
	if skinIndex < 0 || skinIndex >= len(r.doc.Skins) {
		return nil, refuse("corrupt", "", nil)
	}
	skin := r.doc.Skins[skinIndex]
	inverse, ok := r.world[nodeIndex].invert()
	if !ok {
		return nil, refuse("unsupported_transform", "", nil)
	}
	pose := &skinPose{bind: inverse, bindNormal: inverse.normalMatrix(), bindMirrored: inverse.det3() < 0}
	if len(skin.Joints) == 0 {
		pose.bindOnly = true
		return pose, nil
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
	pose.matrices, pose.normals = make([]mat4, len(skin.Joints)), make([]mat3, len(skin.Joints))
	for j, joint := range skin.Joints {
		if joint < 0 || joint >= len(r.world) {
			return nil, refuse("corrupt", "", nil)
		}
		ibm := identity4()
		if bind != nil {
			for k := 0; k < 16; k++ {
				ibm[k] = float64(bind[j*16+k])
			}
			// An inverse bind matrix is by definition invertible; a singular
			// one would collapse the mesh, so the skin falls back to its bind
			// pose as pose.go does.
			if det := ibm.det3(); det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
				pose.bindOnly = true
				return pose, nil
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

// bindVertex places vertex i at its bind pose: the stored position read as a
// world position (pose.go's fallback).
func (pose *skinPose) bindVertex(out *primitive, i int) {
	moved := pose.bind.pointF(out.positions[i])
	out.positions[i] = [3]float32{float32(moved[0]), float32(moved[1]), float32(moved[2])}
	if len(out.normals) > 0 {
		n := out.normals[i]
		turned := pose.bindNormal.apply([3]float64{float64(n[0]), float64(n[1]), float64(n[2])})
		out.normals[i] = [3]float32{float32(turned[0]), float32(turned[1]), float32(turned[2])}
	}
	if len(out.tangents) > 0 {
		t := out.tangents[i]
		turned := pose.bind.linear([3]float32{t[0], t[1], t[2]})
		out.tangents[i] = [4]float32{float32(turned[0]), float32(turned[1]), float32(turned[2]), t[3]}
	}
}

// bindAll places every vertex at its bind pose and reports the winding of
// that placement.
func (pose *skinPose) bindAll(out *primitive) bool {
	for i := range out.positions {
		pose.bindVertex(out, i)
	}
	return pose.bindMirrored
}

// bake replaces the stored vertices of a skinned primitive with the posed
// ones and reports whether the placement mirrors the mesh (its triangles then
// need their winding reversed). A skin that cannot be evaluated for this
// primitive takes the bind pose, as pose.go does.
func (r *reader) bake(out *primitive, p gPrimitive, pose *skinPose) (bool, error) {
	if pose.bindOnly {
		return pose.bindAll(out), nil
	}
	type influence struct {
		joints, weights decoded
	}
	var sets []influence
	for set := 0; ; set++ {
		jointIndex, hasJoints := p.Attributes["JOINTS_"+strconv.Itoa(set)]
		weightIndex, hasWeights := p.Attributes["WEIGHTS_"+strconv.Itoa(set)]
		if !hasJoints && !hasWeights {
			break
		}
		if !hasJoints || !hasWeights || jointIndex < 0 || jointIndex >= len(r.doc.Accessors) {
			return pose.bindAll(out), nil
		}
		if layout := r.doc.Accessors[jointIndex]; layout.Normalized || (layout.ComponentType != 5121 && layout.ComponentType != 5123) {
			return pose.bindAll(out), nil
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
		if int64(len(sets)) > r.meter.budget.MaxSkinSets {
			return false, refuse("limit_work", "", nil)
		}
	}
	if len(sets) == 0 {
		return pose.bindAll(out), nil
	}
	if err := r.meter.spend(int64(len(out.positions)) * int64(len(sets)) * 4); err != nil {
		return false, err
	}
	// Every joint index with a positive weight must name one of the skin's
	// joints; otherwise the skin cannot be evaluated for this primitive.
	for _, set := range sets {
		for k, weight := range set.weights.values {
			if weight > 0 && !math.IsInf(float64(weight), 0) && int(set.joints.values[k]) >= len(pose.matrices) {
				return pose.bindAll(out), nil
			}
		}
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
		if !(total > 0) || math.IsInf(total, 0) {
			// No usable weight: the vertex keeps its stored position as a
			// world position, as pose.go does.
			pose.bindVertex(out, i)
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
	return pose.mirrored, nil
}
