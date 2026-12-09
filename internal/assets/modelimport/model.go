package modelimport

import (
	"encoding/binary"
	"encoding/json"
	"errors"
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

// glbWriter lays the BIN chunk out before it writes a byte of it (#1030): the
// first step only records where every bufferView sits and how its bytes are
// made, so the exact size of the file is known before anything of that size is
// allocated; the second step allocates the finished GLB once and writes every
// view straight into it. Nothing is staged in a growing buffer, copied per
// attribute or copied again when the chunks are framed.
type glbWriter struct {
	size      int
	sections  []glbSection
	views     []any
	accessors []any
}

type glbSection struct {
	offset, length int
	write          func(dst []byte)
}

func (w *glbWriter) align() { w.size = (w.size + 3) &^ 3 }

// view reserves length bytes as their own bufferView and returns the view
// index; write fills exactly those bytes (already zero) once the file exists.
func (w *glbWriter) view(length, target int, write func(dst []byte)) int {
	w.align()
	entry := map[string]any{"buffer": 0, "byteOffset": w.size, "byteLength": length}
	if target != 0 {
		entry["target"] = target
	}
	w.sections = append(w.sections, glbSection{offset: w.size, length: length, write: write})
	w.size += length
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

func putFloat(dst []byte, v float32) { binary.LittleEndian.PutUint32(dst, math.Float32bits(v)) }

// floats reserves a float attribute whose elements are width floats each, which
// write puts at dst[offset:] one element at a time.
func (w *glbWriter) floats(count, width int, kind string, element func(dst []byte, i int)) int {
	view := w.view(4*width*count, 34962, func(dst []byte) {
		for i := 0; i < count; i++ {
			element(dst[4*width*i:], i)
		}
	})
	return w.accessor(view, 5126, count, kind, nil, nil)
}

func (w *glbWriter) primitive(p primitive) map[string]any {
	attributes := map[string]any{}
	count := len(p.positions)
	minimum := [3]float32{float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(1))}
	maximum := [3]float32{float32(math.Inf(-1)), float32(math.Inf(-1)), float32(math.Inf(-1))}
	for _, v := range p.positions {
		for axis := 0; axis < 3; axis++ {
			minimum[axis] = min(minimum[axis], v[axis])
			maximum[axis] = max(maximum[axis], v[axis])
		}
	}
	lo := []float64{float64(minimum[0]), float64(minimum[1]), float64(minimum[2])}
	hi := []float64{float64(maximum[0]), float64(maximum[1]), float64(maximum[2])}
	positions := w.view(12*count, 34962, func(dst []byte) {
		for i, v := range p.positions {
			putFloat(dst[12*i:], v[0])
			putFloat(dst[12*i+4:], v[1])
			putFloat(dst[12*i+8:], v[2])
		}
	})
	attributes["POSITION"] = w.accessor(positions, 5126, count, "VEC3", lo, hi)
	if len(p.normals) == count {
		attributes["NORMAL"] = w.floats(count, 3, "VEC3", func(dst []byte, i int) {
			v := p.normals[i]
			putFloat(dst, v[0])
			putFloat(dst[4:], v[1])
			putFloat(dst[8:], v[2])
		})
	}
	if len(p.tangents) == count {
		attributes["TANGENT"] = w.floats(count, 4, "VEC4", func(dst []byte, i int) {
			v := p.tangents[i]
			putFloat(dst, v[0])
			putFloat(dst[4:], v[1])
			putFloat(dst[8:], v[2])
			putFloat(dst[12:], v[3])
		})
	}
	for set, uv := range p.uvs {
		attributes["TEXCOORD_"+strconv.Itoa(set)] = w.floats(count, 2, "VEC2", func(dst []byte, i int) {
			putFloat(dst, uv[i][0])
			putFloat(dst[4:], uv[i][1])
		})
	}
	for set, color := range p.colors {
		kind, width := "VEC3", 3
		if p.colorAlpha[set] {
			kind, width = "VEC4", 4
		}
		attributes["COLOR_"+strconv.Itoa(set)] = w.floats(count, width, kind, func(dst []byte, i int) {
			for axis := 0; axis < width; axis++ {
				putFloat(dst[4*axis:], color[i][axis])
			}
		})
	}
	out := map[string]any{"attributes": attributes, "mode": 4}
	if p.indices != nil {
		var highest uint32
		for _, index := range p.indices {
			highest = max(highest, index)
		}
		componentType, width := 5125, 4
		if highest < 65535 {
			componentType, width = 5123, 2
		}
		view := w.view(width*len(p.indices), 34963, func(dst []byte) {
			if width == 2 {
				for i, index := range p.indices {
					binary.LittleEndian.PutUint16(dst[2*i:], uint16(index))
				}
				return
			}
			for i, index := range p.indices {
				binary.LittleEndian.PutUint32(dst[4*i:], index)
			}
		})
		out["indices"] = w.accessor(view, componentType, len(p.indices), "SCALAR", nil, nil)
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

// errOutputTooLarge: the GLB the model makes would be over the byte limit it was
// asked to respect. It is reported before any of the file is allocated.
var errOutputTooLarge = errors.New("modelimport: the converted model is over the byte limit")

// errAttributeLength: a texture coordinate or color set does not have one
// element per position (reported as output_invalid).
var errAttributeLength = errors.New("modelimport: an attribute set does not match the vertex count")

// glb writes the model as one GLB of at most maxBytes. The output depends only
// on the model, so a repeated import of the same bytes gives the same result
// bytes. The exact size is known from the layout alone: a model whose file
// would be over maxBytes is refused before the file (the largest allocation of
// a conversion) is made, and a model within it is written once, in place.
func (m *outModel) glb(maxBytes int64) ([]byte, error) {
	w := &glbWriter{}
	meshes := make([]any, len(m.meshes))
	for i, mesh := range m.meshes {
		primitives := make([]any, len(mesh.primitives))
		for j, p := range mesh.primitives {
			// The writer fills count elements of every set in place: a set of
			// another length is a converter fault, refused rather than read
			// past its end.
			for _, uv := range p.uvs {
				if len(uv) != len(p.positions) {
					return nil, errAttributeLength
				}
			}
			for _, color := range p.colors {
				if len(color) != len(p.positions) {
					return nil, errAttributeLength
				}
			}
			if len(p.colorAlpha) < len(p.colors) {
				return nil, errAttributeLength
			}
			primitives[j] = w.primitive(p)
		}
		meshes[i] = map[string]any{"primitives": primitives}
	}
	images := make([]any, len(m.images))
	for i, image := range m.images {
		data := image.data
		images[i] = map[string]any{"bufferView": w.view(len(data), 0, func(dst []byte) { copy(dst, data) }), "mimeType": image.mime}
	}
	w.align()
	document := map[string]any{
		"asset":       map[string]any{"version": "2.0", "generator": "Plinth import"},
		"scene":       0,
		"scenes":      []any{map[string]any{"nodes": m.roots}},
		"meshes":      meshes,
		"bufferViews": w.views,
		"accessors":   w.accessors,
		"buffers":     []any{map[string]any{"byteLength": w.size}},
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
	jsonLength := (len(encoded) + 3) &^ 3
	total := int64(28) + int64(jsonLength) + int64(w.size)
	if total > maxBytes || total > math.MaxUint32 {
		return nil, errOutputTooLarge
	}
	out := make([]byte, total)
	copy(out, "glTF")
	binary.LittleEndian.PutUint32(out[4:], 2)
	binary.LittleEndian.PutUint32(out[8:], uint32(total))
	binary.LittleEndian.PutUint32(out[12:], uint32(jsonLength))
	copy(out[16:], "JSON")
	copy(out[20:], encoded)
	for i := 20 + len(encoded); i < 20+jsonLength; i++ {
		out[i] = ' '
	}
	binHeader := 20 + jsonLength
	binary.LittleEndian.PutUint32(out[binHeader:], uint32(w.size))
	copy(out[binHeader+4:], "BIN\x00")
	bin := out[binHeader+8:]
	for _, section := range w.sections {
		section.write(bin[section.offset : section.offset+section.length])
	}
	return out, nil
}
