package modelimport

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strconv"
	"strings"
)

// Materials, textures and images. A material is rewritten as core glTF
// metallic-roughness with only the slots the static profile takes; whatever
// cannot be kept (an unsupported image format, an extension effect) is dropped
// and raises the appearance notice instead of failing the import.

type xform struct {
	offset   [2]float64
	rotation float64
	scale    [2]float64
}

func (x *xform) apply(uv [2]float32) [2]float32 {
	u, v := float64(uv[0])*x.scale[0], float64(uv[1])*x.scale[1]
	cos, sin := math.Cos(x.rotation), math.Sin(x.rotation)
	return [2]float32{float32(cos*u + sin*v + x.offset[0]), float32(-sin*u + cos*v + x.offset[1])}
}

func (x *xform) key() string {
	if x == nil {
		return ""
	}
	return strconv.FormatFloat(x.offset[0], 'g', -1, 64) + "," + strconv.FormatFloat(x.offset[1], 'g', -1, 64) + "," +
		strconv.FormatFloat(x.rotation, 'g', -1, 64) + "," + strconv.FormatFloat(x.scale[0], 'g', -1, 64) + "," + strconv.FormatFloat(x.scale[1], 'g', -1, 64)
}

const (
	slotBase = iota
	slotMetallicRoughness
	slotNormal
	slotOcclusion
	slotEmissive
	slotCount
)

type slotRef struct {
	present  bool
	texture  int
	texCoord int
	xf       *xform
}

// parsedMaterial is a material before any primitive is known: its scalar
// values and the texture slots it names.
type parsedMaterial struct {
	base                     [4]float64
	metallic, roughness      float64
	emissive                 [3]float64
	normalScale, occStrength float64
	alphaMode                string
	alphaCutoff              float64
	doubleSided              bool
	slots                    [slotCount]slotRef
}

func unit(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, 0), 1)
}

func (r *reader) slotOf(info *gTextureInfo) (slotRef, error) {
	if info == nil || info.Index == nil {
		return slotRef{}, nil
	}
	if *info.Index < 0 || *info.Index >= len(r.doc.Textures) {
		return slotRef{}, refuse("corrupt", "", nil)
	}
	slot := slotRef{present: true, texture: *info.Index}
	if info.TexCoord != nil {
		if *info.TexCoord < 0 || *info.TexCoord > 64 {
			return slotRef{}, refuse("corrupt", "", nil)
		}
		slot.texCoord = *info.TexCoord
	}
	if raw, has := info.Extensions["KHR_texture_transform"]; has {
		var transform struct {
			Offset   []float64 `json:"offset"`
			Rotation float64   `json:"rotation"`
			Scale    []float64 `json:"scale"`
			TexCoord *int      `json:"texCoord"`
		}
		if err := json.Unmarshal(raw, &transform); err != nil || (transform.Offset != nil && len(transform.Offset) != 2) || (transform.Scale != nil && len(transform.Scale) != 2) {
			return slotRef{}, refuse("corrupt", "", err)
		}
		x := &xform{scale: [2]float64{1, 1}, rotation: transform.Rotation}
		if transform.Offset != nil {
			x.offset = [2]float64{transform.Offset[0], transform.Offset[1]}
		}
		if transform.Scale != nil {
			x.scale = [2]float64{transform.Scale[0], transform.Scale[1]}
		}
		for _, v := range []float64{x.offset[0], x.offset[1], x.rotation, x.scale[0], x.scale[1]} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return slotRef{}, refuse("corrupt", "", nil)
			}
		}
		if transform.TexCoord != nil {
			if *transform.TexCoord < 0 || *transform.TexCoord > 64 {
				return slotRef{}, refuse("corrupt", "", nil)
			}
			slot.texCoord = *transform.TexCoord
		}
		if *x != (xform{scale: [2]float64{1, 1}}) {
			slot.xf = x
		}
	}
	return slot, nil
}

func (r *reader) parseMaterial(index int) (*parsedMaterial, error) {
	if cached, ok := r.parsed[index]; ok {
		return cached, nil
	}
	if index < 0 || index >= len(r.doc.Materials) {
		return nil, refuse("corrupt", "", nil)
	}
	source := r.doc.Materials[index]
	if err := r.noteExtensions(true, source.Extensions); err != nil {
		return nil, err
	}
	m := &parsedMaterial{base: [4]float64{1, 1, 1, 1}, metallic: 1, roughness: 1, normalScale: 1, occStrength: 1, alphaMode: "OPAQUE", alphaCutoff: 0.5, doubleSided: source.DoubleSided}
	var err error
	if source.PBR != nil {
		if len(source.PBR.BaseColorFactor) == 4 {
			for i, v := range source.PBR.BaseColorFactor {
				m.base[i] = unit(v)
			}
		} else if len(source.PBR.BaseColorFactor) != 0 {
			return nil, refuse("corrupt", "", nil)
		}
		if source.PBR.MetallicFactor != nil {
			m.metallic = unit(*source.PBR.MetallicFactor)
		}
		if source.PBR.RoughnessFactor != nil {
			m.roughness = unit(*source.PBR.RoughnessFactor)
		}
		if m.slots[slotBase], err = r.slotOf(source.PBR.BaseColorTexture); err != nil {
			return nil, err
		}
		if m.slots[slotMetallicRoughness], err = r.slotOf(source.PBR.MetallicRoughnessTexture); err != nil {
			return nil, err
		}
	}
	if raw, has := source.Extensions["KHR_materials_pbrSpecularGlossiness"]; has {
		var sg struct {
			DiffuseFactor    []float64     `json:"diffuseFactor"`
			DiffuseTexture   *gTextureInfo `json:"diffuseTexture"`
			GlossinessFactor *float64      `json:"glossinessFactor"`
		}
		if err := json.Unmarshal(raw, &sg); err != nil {
			return nil, refuse("corrupt", "", err)
		}
		// Diffuse color is what the person sees as the model's color; the
		// specular response cannot be expressed in metallic-roughness, so the
		// surface becomes a dielectric whose roughness follows the glossiness.
		m.base, m.metallic, m.roughness = [4]float64{1, 1, 1, 1}, 0, 1
		if len(sg.DiffuseFactor) == 4 {
			for i, v := range sg.DiffuseFactor {
				m.base[i] = unit(v)
			}
		}
		if sg.GlossinessFactor != nil {
			m.roughness = 1 - unit(*sg.GlossinessFactor)
		} else {
			m.roughness = 0
		}
		if m.slots[slotBase], err = r.slotOf(sg.DiffuseTexture); err != nil {
			return nil, err
		}
		m.slots[slotMetallicRoughness] = slotRef{}
		r.notice(NoticeSimplifiedAppearance)
	}
	if m.slots[slotNormal], err = r.slotOf(source.NormalTexture); err != nil {
		return nil, err
	}
	if source.NormalTexture != nil && source.NormalTexture.Scale != nil && !math.IsNaN(*source.NormalTexture.Scale) && !math.IsInf(*source.NormalTexture.Scale, 0) {
		m.normalScale = *source.NormalTexture.Scale
	}
	if m.slots[slotOcclusion], err = r.slotOf(source.OcclusionTexture); err != nil {
		return nil, err
	}
	if source.OcclusionTexture != nil && source.OcclusionTexture.Strength != nil {
		m.occStrength = unit(*source.OcclusionTexture.Strength)
	}
	if m.slots[slotEmissive], err = r.slotOf(source.EmissiveTexture); err != nil {
		return nil, err
	}
	if len(source.EmissiveFactor) == 3 {
		for i, v := range source.EmissiveFactor {
			m.emissive[i] = v
		}
	} else if len(source.EmissiveFactor) != 0 {
		return nil, refuse("corrupt", "", nil)
	}
	if raw, has := source.Extensions["KHR_materials_emissive_strength"]; has {
		var strength struct {
			EmissiveStrength *float64 `json:"emissiveStrength"`
		}
		if err := json.Unmarshal(raw, &strength); err != nil {
			return nil, refuse("corrupt", "", err)
		}
		if strength.EmissiveStrength != nil && *strength.EmissiveStrength > 1 {
			for i := range m.emissive {
				m.emissive[i] *= *strength.EmissiveStrength
			}
		}
	}
	for i, v := range m.emissive {
		clamped := unit(v)
		if clamped != v && !math.IsNaN(v) {
			// The profile holds emissive colors in [0, 1]: a brighter glow is
			// reduced, which the appearance notice says.
			r.notice(NoticeSimplifiedAppearance)
		}
		m.emissive[i] = clamped
	}
	switch source.AlphaMode {
	case "MASK", "BLEND":
		m.alphaMode = source.AlphaMode
	}
	if source.AlphaCutoff != nil && *source.AlphaCutoff >= 0 && !math.IsNaN(*source.AlphaCutoff) && !math.IsInf(*source.AlphaCutoff, 0) {
		m.alphaCutoff = *source.AlphaCutoff
	}
	r.parsed[index] = m
	return m, nil
}

// textureOut maps an input texture to an output texture index. ok is false
// when the texture cannot be kept (its image is not PNG or JPEG, lives in an
// external file, or only exists as an extension format).
func (r *reader) textureOut(index int) (out int, ok bool, err error) {
	if cached, seen := r.textures[index]; seen {
		return cached, cached >= 0, nil
	}
	texture := r.doc.Textures[index]
	if err := r.noteExtensions(true, texture.Extensions); err != nil {
		return 0, false, err
	}
	result := -1
	defer func() {
		if err == nil {
			r.textures[index] = result
		}
	}()
	if texture.Source == nil {
		// Only a basisu, webp or avif image: nothing the profile can hold.
		r.notice(NoticeSimplifiedAppearance)
		return -1, false, nil
	}
	image, keep, err := r.imageOut(*texture.Source)
	if err != nil {
		return 0, false, err
	}
	if !keep {
		return -1, false, nil
	}
	sampler := -1
	if texture.Sampler != nil {
		if *texture.Sampler < 0 || *texture.Sampler >= len(r.doc.Samplers) {
			return 0, false, refuse("corrupt", "", nil)
		}
		sampler = r.samplerOut(*texture.Sampler)
	}
	key := [2]int{image, sampler}
	if existing, found := r.textureKeys[key]; found {
		result = existing
		return existing, true, nil
	}
	r.model.textures = append(r.model.textures, outTexture{source: image, sampler: sampler})
	result = len(r.model.textures) - 1
	r.textureKeys[key] = result
	return result, true, nil
}

func (r *reader) samplerOut(index int) int {
	if existing, found := r.samplers[index]; found {
		return existing
	}
	source := r.doc.Samplers[index]
	pick := func(value *int, allowed func(int) bool) int {
		if value != nil && allowed(*value) {
			return *value
		}
		return 0
	}
	sampler := outSampler{
		mag:   pick(source.MagFilter, func(v int) bool { return v == 9728 || v == 9729 }),
		min:   pick(source.MinFilter, func(v int) bool { return v == 9728 || v == 9729 || v >= 9984 && v <= 9987 }),
		wrapS: pick(source.WrapS, func(v int) bool { return v == 33071 || v == 33648 || v == 10497 }),
		wrapT: pick(source.WrapT, func(v int) bool { return v == 33071 || v == 33648 || v == 10497 }),
	}
	r.model.samplers = append(r.model.samplers, sampler)
	r.samplers[index] = len(r.model.samplers) - 1
	return r.samplers[index]
}

// imageOut copies an image the profile can hold. The bytes are never
// re-encoded; the format is the one the bytes really are, whatever mimeType
// said. A file the importer cannot read (external, broken header or pixels,
// another format) drops the texture only.
func (r *reader) imageOut(index int) (int, bool, error) {
	if cached, seen := r.images[index]; seen {
		return cached, cached >= 0, nil
	}
	if index < 0 || index >= len(r.doc.Images) {
		return 0, false, refuse("corrupt", "", nil)
	}
	source := r.doc.Images[index]
	var data []byte
	switch {
	case source.BufferView != nil:
		view, err := r.view(*source.BufferView)
		if err != nil {
			return 0, false, err
		}
		data = view.data
	case source.URI != "":
		decodedData, embedded, err := decodeDataURI(source.URI, r.policy.Limits.MaxBytes, r.meter)
		if err != nil {
			return 0, false, err
		}
		if !embedded {
			r.notice(NoticeExternalIgnored)
			r.images[index] = -1
			return -1, false, nil
		}
		data = decodedData
	default:
		return 0, false, refuse("corrupt", "", nil)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") || config.Width <= 0 || config.Height <= 0 {
		r.notice(NoticeSimplifiedAppearance)
		r.images[index] = -1
		return -1, false, nil
	}
	// A header that reads is not a picture that decodes (#1070): damaged pixel
	// data drops the texture with the same notice instead of failing the import.
	decodes, err := r.meter.textureDecodes(data, config, format, r.policy.Limits)
	if err != nil {
		return 0, false, err
	}
	if !decodes {
		r.notice(NoticeSimplifiedAppearance)
		r.images[index] = -1
		return -1, false, nil
	}
	mime := "image/png"
	if format == "jpeg" {
		mime = "image/jpeg"
	}
	r.model.images = append(r.model.images, outImage{mime: mime, data: data})
	r.images[index] = len(r.model.images) - 1
	return r.images[index], true, nil
}

// uvSource says where an output TEXCOORD set comes from: an input set and an
// optional KHR_texture_transform baked into the coordinates.
type uvSource struct {
	set int
	xf  *xform
}

type materialPlan struct {
	material int
	uvs      []uvSource
}

// materialFor returns the output material for an input material as seen by a
// primitive that carries the TEXCOORD sets in has. A texture whose set is
// missing is dropped for that primitive (the profile requires the set), which
// is why the output material depends on the active slots as well.
func (r *reader) materialFor(index int, has func(set int) bool) (materialPlan, error) {
	if index < 0 {
		return materialPlan{material: -1}, nil
	}
	parsed, err := r.parseMaterial(index)
	if err != nil {
		return materialPlan{}, err
	}
	var active [slotCount]bool
	var textures [slotCount]int
	var key strings.Builder
	key.WriteString(strconv.Itoa(index))
	for slot := 0; slot < slotCount; slot++ {
		ref := parsed.slots[slot]
		if !ref.present {
			continue
		}
		// The set is checked first: a texture this primitive cannot use must
		// not put its image into the result (its bytes and pixels would still
		// count against the profile, and nothing would reference them).
		if !has(ref.texCoord) {
			r.notice(NoticeSimplifiedAppearance)
			continue
		}
		out, ok, err := r.textureOut(ref.texture)
		if err != nil {
			return materialPlan{}, err
		}
		if !ok {
			continue
		}
		active[slot], textures[slot] = true, out
		key.WriteString("|" + strconv.Itoa(slot))
	}
	if cached, found := r.plans[key.String()]; found {
		return cached, nil
	}
	material := newMaterial()
	material.base, material.metallic, material.roughness = parsed.base, parsed.metallic, parsed.roughness
	material.emissive, material.normalScale, material.occStrength = parsed.emissive, parsed.normalScale, parsed.occStrength
	material.alphaMode, material.alphaCutoff, material.doubleSided = parsed.alphaMode, parsed.alphaCutoff, parsed.doubleSided
	plan := materialPlan{}
	groups := map[string]int{}
	for slot := 0; slot < slotCount; slot++ {
		if !active[slot] {
			continue
		}
		ref := parsed.slots[slot]
		groupKey := strconv.Itoa(ref.texCoord) + ":" + ref.xf.key()
		group, found := groups[groupKey]
		if !found {
			group = len(plan.uvs)
			groups[groupKey] = group
			plan.uvs = append(plan.uvs, uvSource{set: ref.texCoord, xf: ref.xf})
		}
		out := &texRef{texture: textures[slot], texCoord: group}
		switch slot {
		case slotBase:
			material.baseTex = out
		case slotMetallicRoughness:
			material.mrTex = out
		case slotNormal:
			material.normalTex = out
		case slotOcclusion:
			material.occlusionTex = out
		case slotEmissive:
			material.emissiveTex = out
		}
	}
	r.model.materials = append(r.model.materials, material)
	plan.material = len(r.model.materials) - 1
	r.plans[key.String()] = plan
	return plan, nil
}
