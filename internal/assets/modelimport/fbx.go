package modelimport

import (
	"bytes"
	"context"
	"errors"
	"image"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assets/local/fbx"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// FBX (#956). The reader is ufbx compiled to WASI and run in wazero
// (internal/assets/local/fbx): it parses the binary or ASCII file in a sandbox
// with no files, sockets or clock, bakes every mesh at the pose stored in the
// file (a skinned mesh through its skin, evaluated once; animation keys are
// never read), converts to glTF space (right-handed, +Y up) and to metres by
// the unit the file declares (a default file stores centimetres, so it is
// scaled by 0.01), and returns welded triangle primitives per material with
// embedded PNG/JPEG textures. Bones, skin weights, animation and blend shapes
// are counted and dropped; an external texture path is never followed.
//
// This file only packs that result as the canonical static model and maps the
// reader's verdicts to the Schema's reasons. It is not isolation_fbx.go of the
// asset layer, which checks the structure of a delivered binary FBX and never
// extracts geometry.

const (
	// fbxBinaryMagic opens a binary FBX; the 4-byte version follows the 2 bytes
	// after it, so a header is 27 bytes.
	fbxBinaryMagic  = "Kaydara FBX Binary  \x00"
	fbxBinaryHeader = 27
)

// sniffFBX is the cheap upload-time check of both encodings: the binary magic
// with a whole header, or NUL-free text that opens with the FBX project comment
// or its header node. The reader judges the rest.
func sniffFBX(head []byte, size int64) error {
	if len(head) == 0 || size == 0 {
		return refuse("truncated", "", nil)
	}
	if bytes.HasPrefix(head, []byte(fbxBinaryMagic)) {
		if size < fbxBinaryHeader || len(head) < fbxBinaryHeader {
			return refuse("truncated", "", nil)
		}
		return nil
	}
	if len(head) < len(fbxBinaryMagic) && bytes.HasPrefix([]byte(fbxBinaryMagic), head) {
		return refuse("truncated", "", nil)
	}
	text := bytes.TrimLeft(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf")), " \t\r\n")
	if bytes.IndexByte(head, 0) >= 0 {
		return refuse("format_mismatch", "", nil)
	}
	if !bytes.HasPrefix(text, []byte("; FBX")) && !bytes.Contains(head, []byte("FBXHeaderExtension:")) {
		return refuse("format_mismatch", "", nil)
	}
	return nil
}

// convertFBX reads the FBX in the sandbox under the Schema's memory ceiling and
// the static model profile's limits, then writes the static GLB. Cancelling ctx
// stops the sandbox; the declared memory ceiling and the context deadline bound
// the reader, MaxWork bounds the packing.
func convertFBX(ctx context.Context, raw []byte, policy modelinput.Policy, budget Budget) (Result, error) {
	if err := policy.Validate(); err != nil {
		return Result{}, RefusalOf(err)
	}
	m := newMeter(ctx, budget)
	if err := m.spend(1); err != nil {
		return Result{}, err
	}
	if budget.MaxFBXMemoryPages <= 0 {
		return Result{}, refuse("limit_work", "", nil)
	}
	pages := min(budget.MaxFBXMemoryPages, int64(fbx.MaxMemoryPages))
	extracted, err := fbx.Extract(ctx, raw, fbx.Limits{
		// The source already fit the Offering's size limit before it was read.
		MaxInputBytes: uint64(len(raw)),
		// What the reader hands back is about the size of the GLB made of it, so
		// the profile's byte and triangle limits bound it before it is built.
		MaxOutputBytes: uint64(policy.Limits.MaxBytes),
		MaxTriangles:   uint64(policy.Limits.MaxTriangles),
		// ufbx's temporary and result allocators each get half of the ceiling;
		// the linear-memory ceiling (MemoryPages) is what bounds the sandbox as
		// a whole, since the input and output buffers live there too.
		MaxUfbxBytes: uint64(pages) * 65536 / 2,
		MemoryPages:  uint32(pages),
	})
	if err != nil {
		return Result{}, fbxFailure(err)
	}
	if extracted.Flags&fbx.FlagNoGeometry != 0 || len(extracted.Primitives) == 0 {
		return Result{}, refuse("no_geometry", "", nil)
	}
	model, notices, err := fbxModel(extracted, m, policy.Limits)
	if err != nil {
		return Result{}, err
	}
	return finishModel(ctx, model, policy, Result{Notices: notices})
}

// fbxModel packs the reader's result as the canonical static model: one node,
// one mesh with a primitive per material. Only materials and textures a
// primitive uses are written. A textured material on a primitive without
// texture coordinates is written without its texture, since glTF could not
// place it.
func fbxModel(extracted *fbx.Result, m *meter, limits modelinput.Limits) (*outModel, []string, error) {
	raised := map[string]bool{}
	if extracted.Flags&(fbx.FlagHasSkin|fbx.FlagHasAnimation) != 0 || extracted.Bones > 0 || extracted.AnimStacks > 0 {
		raised[NoticeIgnoredMotion] = true
	}
	// Blend shapes are morph targets: the GLB route and the Schema text name
	// them under the ignored-features notice, not under skeletons and animation.
	if extracted.Flags&fbx.FlagHasBlendShapes != 0 {
		raised[NoticeIgnoredFeatures] = true
	}
	if extracted.Flags&fbx.FlagDroppedTexture != 0 {
		raised[NoticeExternalIgnored] = true
	}
	model := &outModel{}
	type materialKey struct {
		source   int
		textured bool
	}
	materials := map[materialKey]int{}
	textures := map[int]int{}
	// The reader only matched the PNG/JPEG signature. As on the GLB route
	// (gmaterial.go imageOut), an embedded image whose header cannot be read
	// drops the texture with a notice instead of failing the whole import.
	// The same goes for pixel data that is damaged behind a readable header
	// (#1070): the texture is decoded once, metered, and dropped when it fails.
	readable := map[int]bool{}
	var decodeFailure error
	textureReadable := func(index int) bool {
		if ok, seen := readable[index]; seen {
			return ok
		}
		embedded := extracted.Textures[index]
		config, format, err := image.DecodeConfig(bytes.NewReader(embedded.Data))
		ok := err == nil && config.Width > 0 && config.Height > 0 &&
			(format == "png" && embedded.MIME == "image/png" || format == "jpeg" && embedded.MIME == "image/jpeg")
		if ok {
			var cancel error
			if ok, cancel = m.textureDecodes(embedded.Data, config, format, limits); cancel != nil {
				decodeFailure = cancel
			}
		}
		readable[index] = ok
		return ok
	}
	simplified := false
	materialFor := func(index int, hasUV bool) int {
		source := extracted.Materials[index]
		hasTexture := source.Texture >= 0
		textured := hasTexture && hasUV && textureReadable(int(source.Texture))
		if hasTexture && !textured {
			simplified = true
		}
		key := materialKey{index, textured}
		if written, ok := materials[key]; ok {
			return written
		}
		out := newMaterial()
		// FBX shading is matte diffuse; glTF's default is a metal.
		out.metallic, out.roughness = 0, 1
		for axis := 0; axis < 4; axis++ {
			out.base[axis] = min(max(float64(source.BaseColor[axis]), 0), 1)
		}
		if textured {
			// The flat DiffuseColor an exporter writes next to a texture (a
			// default 0.8 grey) is replaced by the texture in FBX; glTF would
			// multiply the two, so the factor is white.
			out.base[0], out.base[1], out.base[2] = 1, 1, 1
			written, ok := textures[int(source.Texture)]
			if !ok {
				image := extracted.Textures[source.Texture]
				model.images = append(model.images, outImage{mime: image.MIME, data: image.Data})
				model.textures = append(model.textures, outTexture{source: len(model.images) - 1, sampler: -1})
				written = len(model.textures) - 1
				textures[int(source.Texture)] = written
			}
			out.baseTex = &texRef{texture: written}
		}
		model.materials = append(model.materials, out)
		materials[key] = len(model.materials) - 1
		return len(model.materials) - 1
	}
	mesh := outMesh{}
	for i := range extracted.Primitives {
		source := extracted.Primitives[i]
		// Each primitive's flat arrays are released as it is copied, so the
		// reader's result and the model never both hold all of them.
		extracted.Primitives[i] = fbx.Primitive{}
		count := len(source.Positions) / 3
		if err := m.spend(int64(count) + int64(len(source.Indices))); err != nil {
			return nil, nil, err
		}
		p := primitive{positions: make([][3]float32, count), indices: source.Indices}
		for k := range p.positions {
			p.positions[k] = [3]float32{source.Positions[3*k], source.Positions[3*k+1], source.Positions[3*k+2]}
		}
		if len(source.Normals) == 3*count {
			normals := make([][3]float32, count)
			for k := range normals {
				normals[k] = [3]float32{source.Normals[3*k], source.Normals[3*k+1], source.Normals[3*k+2]}
			}
			if unitNormals(normals) {
				p.normals = normals
			}
		}
		if len(source.UVs) == 2*count && count > 0 {
			uvs := make([][2]float32, count)
			for k := range uvs {
				uvs[k] = [2]float32{source.UVs[2*k], source.UVs[2*k+1]}
			}
			p.uvs = [][][2]float32{uvs}
		}
		p.material = materialFor(int(source.Material), len(p.uvs) > 0)
		if decodeFailure != nil {
			// Only a canceled context ends a texture check with an error.
			return nil, nil, decodeFailure
		}
		mesh.primitives = append(mesh.primitives, p)
	}
	if simplified {
		raised[NoticeSimplifiedAppearance] = true
	}
	// Reported in the Schema's order, as the GLB route does.
	var notices []string
	for _, code := range schemaNoticeOrder() {
		if raised[code] {
			notices = append(notices, code)
		}
	}
	node := identityNode()
	node.mesh = 0
	model.nodes, model.roots, model.meshes = []outNode{node}, []int{0}, []outMesh{mesh}
	return model, notices, nil
}

// fbxFailure turns what the sandbox reports into a Refusal the Schema words.
// The module's own message is never shown to a person (it is the cause, kept
// for logs). A cancellation stays a cancellation.
func fbxFailure(err error) error {
	if isCanceled(err) {
		return err
	}
	var failure *fbx.Error
	switch {
	case errors.As(err, &failure):
		switch failure.Status {
		case fbx.StatusInvalid:
			return refuse("corrupt", "", err)
		case fbx.StatusUnsupported:
			return refuse("fbx_version", "", err)
		case fbx.StatusBudget:
			return refuse(fbxBudgetReason(failure.Message), "", err)
		case fbx.StatusInternal:
			// An invariant of the converter broke on this file: it is not a
			// model the platform can make, and retrying the same bytes will not help.
			return refuse("output_invalid", "", err)
		}
		// A bad request is our own protocol failing, not the file.
		return refuse("unavailable", "", err)
	case errors.Is(err, fbx.ErrFault):
		return refuse("corrupt", "", err)
	}
	return refuse("unavailable", "", err)
}

// fbxBudgetReason names which declared budget the module's budget status was.
// The messages are fixed text of the pinned module (and ufbx's own for memory
// and depth); a message that is none of the known ones is the work budget.
func fbxBudgetReason(message string) string {
	text := strings.ToLower(message)
	switch {
	case strings.Contains(text, "memory"):
		return "limit_work"
	case strings.Contains(text, "triangle"), strings.Contains(text, "output"):
		return "limit_geometry"
	case strings.Contains(text, "input"):
		return "limit_size"
	case strings.Contains(text, "depth"):
		return "limit_nodes"
	}
	return "limit_work"
}
