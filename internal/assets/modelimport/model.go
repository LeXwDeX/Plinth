package modelimport

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"strconv"
)

// The canonical static model every converter produces and the one writer turns
// into a GLB. Writing one fixed layout is what lets the result pass
// static-glb-v1 whatever the source did: one buffer, one bufferView per
// accessor (no shared strides), float attributes, recomputed bounds, unit
// normals, triangle lists only, no extensions, no names the profile refuses.

type primitive struct {
	positions [][3]float32
	normals   [][3]float32 // empty when the source had none
	tangents  [][4]float32
	uvs       [][][2]float32
	colors    [][][4]float32
	// colorAlpha[i] says colors[i] is RGBA; false writes VEC3.
	colorAlpha []bool
	// indices is the triangle list; nil means positions already are one.
	indices  []uint32
	material int // -1: none
}

type outMesh struct{ primitives []primitive }

type outNode struct {
	name        string
	mesh        int // -1: none
	children    []int
	translation [3]float64
	rotation    [4]float64 // x y z w
	scale       [3]float64
}

type texRef struct{ texture, texCoord int }

type outMaterial struct {
	name                     string
	base                     [4]float64
	metallic, roughness      float64
	baseTex, mrTex           *texRef
	normalTex, occlusionTex  *texRef
	emissiveTex              *texRef
	normalScale, occStrength float64
	emissive                 [3]float64
	alphaMode                string
	alphaCutoff              float64
	doubleSided              bool
}

func newMaterial() outMaterial {
	return outMaterial{base: [4]float64{1, 1, 1, 1}, metallic: 1, roughness: 1, normalScale: 1, occStrength: 1, alphaMode: "OPAQUE", alphaCutoff: 0.5}
}

type outTexture struct{ source, sampler int }
type outSampler struct{ mag, min, wrapS, wrapT int }
type outImage struct {
	mime string
	data []byte
}

type outModel struct {
	nodes     []outNode
	roots     []int
	meshes    []outMesh
	materials []outMaterial
	textures  []outTexture
	samplers  []outSampler
	images    []outImage
}

func identityNode() outNode {
	return outNode{mesh: -1, rotation: [4]float64{0, 0, 0, 1}, scale: [3]float64{1, 1, 1}}
}

// singleMeshModel is what the text and mesh formats produce: one node holding
// one primitive.
func singleMeshModel(p primitive) *outModel {
	node := identityNode()
	node.mesh = 0
	return &outModel{nodes: []outNode{node}, roots: []int{0}, meshes: []outMesh{{primitives: []primitive{p}}}}
}

type glbWriter struct {
	bin       bytes.Buffer
	views     []any
	accessors []any
}

func (w *glbWriter) align() {
	for w.bin.Len()%4 != 0 {
		w.bin.WriteByte(0)
	}
}

// view appends data as its own bufferView and returns the view index.
func (w *glbWriter) view(data []byte, target int) int {
	w.align()
	entry := map[string]any{"buffer": 0, "byteOffset": w.bin.Len(), "byteLength": len(data)}
	if target != 0 {
		entry["target"] = target
	}
	w.bin.Write(data)
	w.views = append(w.views, entry)
	return len(w.views) - 1
}

func (w *glbWriter) accessor(view, componentType, count int, kind string, min, max []float64) int {
	entry := map[string]any{"bufferView": view, "componentType": componentType, "count": count, "type": kind}
	if min != nil {
		entry["min"], entry["max"] = min, max
	}
	w.accessors = append(w.accessors, entry)
	return len(w.accessors) - 1
}

func floatBytes(values []float32) []byte {
	out := make([]byte, 4*len(values))
	for i, v := range values {
		binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(v))
	}
	return out
}

func (w *glbWriter) floats(values []float32, count int, kind string) int {
	return w.accessor(w.view(floatBytes(values), 34962), 5126, count, kind, nil, nil)
}

func (w *glbWriter) primitive(p primitive) map[string]any {
	attributes := map[string]any{}
	count := len(p.positions)
	flat := make([]float32, 0, 3*count)
	minimum := [3]float32{float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(1))}
	maximum := [3]float32{float32(math.Inf(-1)), float32(math.Inf(-1)), float32(math.Inf(-1))}
	for _, v := range p.positions {
		for axis := 0; axis < 3; axis++ {
			flat = append(flat, v[axis])
			minimum[axis] = min(minimum[axis], v[axis])
			maximum[axis] = max(maximum[axis], v[axis])
		}
	}
	lo := []float64{float64(minimum[0]), float64(minimum[1]), float64(minimum[2])}
	hi := []float64{float64(maximum[0]), float64(maximum[1]), float64(maximum[2])}
	attributes["POSITION"] = w.accessor(w.view(floatBytes(flat), 34962), 5126, count, "VEC3", lo, hi)
	if len(p.normals) == count {
		flat = flat[:0]
		for _, v := range p.normals {
			flat = append(flat, v[0], v[1], v[2])
		}
		attributes["NORMAL"] = w.floats(flat, count, "VEC3")
	}
	if len(p.tangents) == count {
		flat = flat[:0]
		for _, v := range p.tangents {
			flat = append(flat, v[0], v[1], v[2], v[3])
		}
		attributes["TANGENT"] = w.floats(flat, count, "VEC4")
	}
	for set, uv := range p.uvs {
		flat = flat[:0]
		for _, v := range uv {
			flat = append(flat, v[0], v[1])
		}
		attributes["TEXCOORD_"+strconv.Itoa(set)] = w.floats(flat, count, "VEC2")
	}
	for set, color := range p.colors {
		flat = flat[:0]
		kind, width := "VEC3", 3
		if p.colorAlpha[set] {
			kind, width = "VEC4", 4
		}
		for _, v := range color {
			flat = append(flat, v[:width]...)
		}
		attributes["COLOR_"+strconv.Itoa(set)] = w.floats(flat, count, kind)
	}
	out := map[string]any{"attributes": attributes, "mode": 4}
	if p.indices != nil {
		var highest uint32
		for _, index := range p.indices {
			highest = max(highest, index)
		}
		var data []byte
		componentType := 5125
		if highest < 65535 {
			componentType = 5123
			data = make([]byte, 2*len(p.indices))
			for i, index := range p.indices {
				binary.LittleEndian.PutUint16(data[2*i:], uint16(index))
			}
		} else {
			data = make([]byte, 4*len(p.indices))
			for i, index := range p.indices {
				binary.LittleEndian.PutUint32(data[4*i:], index)
			}
		}
		out["indices"] = w.accessor(w.view(data, 34963), componentType, len(p.indices), "SCALAR", nil, nil)
	}
	if p.material >= 0 {
		out["material"] = p.material
	}
	return out
}

func textureInfo(ref *texRef, extra map[string]any) map[string]any {
	out := map[string]any{"index": ref.texture}
	if ref.texCoord != 0 {
		out["texCoord"] = ref.texCoord
	}
	for key, value := range extra {
		out[key] = value
	}
	return out
}

func (m outMaterial) document() map[string]any {
	pbr := map[string]any{}
	if m.base != [4]float64{1, 1, 1, 1} {
		pbr["baseColorFactor"] = m.base[:]
	}
	if m.metallic != 1 {
		pbr["metallicFactor"] = m.metallic
	}
	if m.roughness != 1 {
		pbr["roughnessFactor"] = m.roughness
	}
	if m.baseTex != nil {
		pbr["baseColorTexture"] = textureInfo(m.baseTex, nil)
	}
	if m.mrTex != nil {
		pbr["metallicRoughnessTexture"] = textureInfo(m.mrTex, nil)
	}
	out := map[string]any{}
	if len(pbr) > 0 {
		out["pbrMetallicRoughness"] = pbr
	}
	if m.normalTex != nil {
		var extra map[string]any
		if m.normalScale != 1 {
			extra = map[string]any{"scale": m.normalScale}
		}
		out["normalTexture"] = textureInfo(m.normalTex, extra)
	}
	if m.occlusionTex != nil {
		var extra map[string]any
		if m.occStrength != 1 {
			extra = map[string]any{"strength": m.occStrength}
		}
		out["occlusionTexture"] = textureInfo(m.occlusionTex, extra)
	}
	if m.emissiveTex != nil {
		out["emissiveTexture"] = textureInfo(m.emissiveTex, nil)
	}
	if m.emissive != [3]float64{} {
		out["emissiveFactor"] = m.emissive[:]
	}
	if m.alphaMode != "OPAQUE" {
		out["alphaMode"] = m.alphaMode
		if m.alphaMode == "MASK" && m.alphaCutoff != 0.5 {
			out["alphaCutoff"] = m.alphaCutoff
		}
	}
	if m.doubleSided {
		out["doubleSided"] = true
	}
	return out
}

func (n outNode) document() map[string]any {
	out := map[string]any{}
	if n.mesh >= 0 {
		out["mesh"] = n.mesh
	}
	if len(n.children) > 0 {
		out["children"] = n.children
	}
	if n.translation != [3]float64{} {
		out["translation"] = n.translation[:]
	}
	if n.rotation != [4]float64{0, 0, 0, 1} {
		out["rotation"] = n.rotation[:]
	}
	if n.scale != [3]float64{1, 1, 1} {
		out["scale"] = n.scale[:]
	}
	return out
}

// glb writes the model as one GLB. The output depends only on the model, so a
// repeated import of the same bytes gives the same result bytes.
func (m *outModel) glb() ([]byte, error) {
	w := &glbWriter{}
	meshes := make([]any, len(m.meshes))
	for i, mesh := range m.meshes {
		primitives := make([]any, len(mesh.primitives))
		for j, p := range mesh.primitives {
			primitives[j] = w.primitive(p)
		}
		meshes[i] = map[string]any{"primitives": primitives}
	}
	images := make([]any, len(m.images))
	for i, image := range m.images {
		images[i] = map[string]any{"bufferView": w.view(image.data, 0), "mimeType": image.mime}
	}
	w.align()
	document := map[string]any{
		"asset":       map[string]any{"version": "2.0", "generator": "Plinth import"},
		"scene":       0,
		"scenes":      []any{map[string]any{"nodes": m.roots}},
		"meshes":      meshes,
		"bufferViews": w.views,
		"accessors":   w.accessors,
		"buffers":     []any{map[string]any{"byteLength": w.bin.Len()}},
	}
	nodes := make([]any, len(m.nodes))
	for i, node := range m.nodes {
		nodes[i] = node.document()
	}
	document["nodes"] = nodes
	if len(images) > 0 {
		document["images"] = images
	}
	if len(m.textures) > 0 {
		textures := make([]any, len(m.textures))
		for i, texture := range m.textures {
			entry := map[string]any{"source": texture.source}
			if texture.sampler >= 0 {
				entry["sampler"] = texture.sampler
			}
			textures[i] = entry
		}
		document["textures"] = textures
	}
	if len(m.samplers) > 0 {
		samplers := make([]any, len(m.samplers))
		for i, sampler := range m.samplers {
			entry := map[string]any{}
			for key, value := range map[string]int{"magFilter": sampler.mag, "minFilter": sampler.min, "wrapS": sampler.wrapS, "wrapT": sampler.wrapT} {
				if value != 0 {
					entry[key] = value
				}
			}
			samplers[i] = entry
		}
		document["samplers"] = samplers
	}
	if len(m.materials) > 0 {
		materials := make([]any, len(m.materials))
		for i, material := range m.materials {
			materials[i] = material.document()
		}
		document["materials"] = materials
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		return nil, err
	}
	return frameGLB(encoded, w.bin.Bytes()), nil
}

func frameGLB(document, bin []byte) []byte {
	document = append([]byte(nil), document...)
	for len(document)%4 != 0 {
		document = append(document, ' ')
	}
	bin = append([]byte(nil), bin...)
	for len(bin)%4 != 0 {
		bin = append(bin, 0)
	}
	out := make([]byte, 12, 28+len(document)+len(bin))
	copy(out, "glTF")
	binary.LittleEndian.PutUint32(out[4:], 2)
	binary.LittleEndian.PutUint32(out[8:], uint32(28+len(document)+len(bin)))
	chunk := func(kind string, body []byte) {
		var header [8]byte
		binary.LittleEndian.PutUint32(header[:], uint32(len(body)))
		copy(header[4:], kind)
		out = append(out, header[:]...)
		out = append(out, body...)
	}
	chunk("JSON", document)
	chunk("BIN\x00", bin)
	return out
}
