package modelimport

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// The glTF 2.0 document as the importer reads it: only what a static model
// needs, plus the fields whose presence has to be noticed (skins, animations,
// cameras, targets, extensions). Everything else is ignored by decoding.

type gExtensions map[string]json.RawMessage

type gDoc struct {
	Asset              struct{ Version string } `json:"asset"`
	ExtensionsUsed     []string                 `json:"extensionsUsed"`
	ExtensionsRequired []string                 `json:"extensionsRequired"`
	Extensions         gExtensions              `json:"extensions"`
	Scene              *int                     `json:"scene"`
	Scenes             []gScene                 `json:"scenes"`
	Nodes              []gNode                  `json:"nodes"`
	Meshes             []gMesh                  `json:"meshes"`
	Materials          []gMaterial              `json:"materials"`
	Textures           []gTexture               `json:"textures"`
	Images             []gImage                 `json:"images"`
	Samplers           []gSampler               `json:"samplers"`
	Accessors          []gAccessor              `json:"accessors"`
	BufferViews        []gView                  `json:"bufferViews"`
	Buffers            []gBuffer                `json:"buffers"`
	Skins              []gSkin                  `json:"skins"`
	Animations         []json.RawMessage        `json:"animations"`
	Cameras            []json.RawMessage        `json:"cameras"`
}

type gScene struct {
	Nodes      []int       `json:"nodes"`
	Extensions gExtensions `json:"extensions"`
}

type gNode struct {
	Children    []int       `json:"children"`
	Mesh        *int        `json:"mesh"`
	Skin        *int        `json:"skin"`
	Camera      *int        `json:"camera"`
	Matrix      []float64   `json:"matrix"`
	Translation []float64   `json:"translation"`
	Rotation    []float64   `json:"rotation"`
	Scale       []float64   `json:"scale"`
	Weights     []float64   `json:"weights"`
	Extensions  gExtensions `json:"extensions"`
}

type gMesh struct {
	Primitives []gPrimitive `json:"primitives"`
	Weights    []float64    `json:"weights"`
	Extensions gExtensions  `json:"extensions"`
}

type gPrimitive struct {
	Attributes map[string]int   `json:"attributes"`
	Indices    *int             `json:"indices"`
	Material   *int             `json:"material"`
	Mode       *int             `json:"mode"`
	Targets    []map[string]int `json:"targets"`
	Extensions gExtensions      `json:"extensions"`
}

type gTextureInfo struct {
	Index      *int        `json:"index"`
	TexCoord   *int        `json:"texCoord"`
	Scale      *float64    `json:"scale"`
	Strength   *float64    `json:"strength"`
	Extensions gExtensions `json:"extensions"`
}

type gPBR struct {
	BaseColorFactor          []float64     `json:"baseColorFactor"`
	BaseColorTexture         *gTextureInfo `json:"baseColorTexture"`
	MetallicFactor           *float64      `json:"metallicFactor"`
	RoughnessFactor          *float64      `json:"roughnessFactor"`
	MetallicRoughnessTexture *gTextureInfo `json:"metallicRoughnessTexture"`
}

type gMaterial struct {
	PBR              *gPBR         `json:"pbrMetallicRoughness"`
	NormalTexture    *gTextureInfo `json:"normalTexture"`
	OcclusionTexture *gTextureInfo `json:"occlusionTexture"`
	EmissiveTexture  *gTextureInfo `json:"emissiveTexture"`
	EmissiveFactor   []float64     `json:"emissiveFactor"`
	AlphaMode        string        `json:"alphaMode"`
	AlphaCutoff      *float64      `json:"alphaCutoff"`
	DoubleSided      bool          `json:"doubleSided"`
	Extensions       gExtensions   `json:"extensions"`
}

type gTexture struct {
	Source     *int        `json:"source"`
	Sampler    *int        `json:"sampler"`
	Extensions gExtensions `json:"extensions"`
}

type gImage struct {
	URI        string `json:"uri"`
	BufferView *int   `json:"bufferView"`
}

type gSampler struct {
	MagFilter *int `json:"magFilter"`
	MinFilter *int `json:"minFilter"`
	WrapS     *int `json:"wrapS"`
	WrapT     *int `json:"wrapT"`
}

type gSparse struct {
	Count   int `json:"count"`
	Indices struct {
		BufferView    int `json:"bufferView"`
		ByteOffset    int `json:"byteOffset"`
		ComponentType int `json:"componentType"`
	} `json:"indices"`
	Values struct {
		BufferView int `json:"bufferView"`
		ByteOffset int `json:"byteOffset"`
	} `json:"values"`
}

type gAccessor struct {
	BufferView    *int     `json:"bufferView"`
	ByteOffset    int      `json:"byteOffset"`
	ComponentType int      `json:"componentType"`
	Normalized    bool     `json:"normalized"`
	Count         int      `json:"count"`
	Type          string   `json:"type"`
	Sparse        *gSparse `json:"sparse"`
}

type gView struct {
	Buffer     int         `json:"buffer"`
	ByteOffset int         `json:"byteOffset"`
	ByteLength int         `json:"byteLength"`
	ByteStride int         `json:"byteStride"`
	Extensions gExtensions `json:"extensions"`
}

type gBuffer struct {
	URI        string      `json:"uri"`
	ByteLength int         `json:"byteLength"`
	Extensions gExtensions `json:"extensions"`
}

type gSkin struct {
	Joints              []int `json:"joints"`
	InverseBindMatrices *int  `json:"inverseBindMatrices"`
}

const (
	glbJSONChunk = 0x4E4F534A
	glbBINChunk  = 0x004E4942
)

// splitGLB returns the JSON and optional BIN chunk of a GLB. The caller has
// already sniffed the header; every chunk is bounds-checked again here.
func splitGLB(raw []byte) (document, bin []byte, err error) {
	if len(raw) < 20 {
		return nil, nil, refuse("truncated", "GLB", nil)
	}
	for offset := 12; offset < len(raw); {
		if offset+8 > len(raw) {
			return nil, nil, refuse("corrupt", "", nil)
		}
		length := int(binary.LittleEndian.Uint32(raw[offset:]))
		kind := binary.LittleEndian.Uint32(raw[offset+4:])
		start := offset + 8
		if length < 0 || length > len(raw)-start {
			return nil, nil, refuse("corrupt", "", nil)
		}
		body := raw[start : start+length]
		switch kind {
		case glbJSONChunk:
			if document == nil {
				document = body
			}
		case glbBINChunk:
			if bin == nil {
				bin = body
			}
		}
		offset = start + length
		// A chunk is padded to 4 bytes; tolerate a missing final pad only.
		if rest := len(raw) - offset; rest > 0 && rest < 8 {
			return nil, nil, refuse("corrupt", "", nil)
		}
	}
	if document == nil {
		return nil, nil, refuse("corrupt", "", nil)
	}
	return document, bin, nil
}

// prescanJSON bounds the structure of a JSON text before it is decoded into
// typed values, so a small hostile file cannot make the decoder allocate
// without bound: structural tokens (opening brackets and commas outside
// strings) are counted against the profile's element limit and nesting
// against the parser ceiling.
func prescanJSON(raw []byte, maxElements, maxDepth int64) error {
	var elements, depth int64
	inString, escaped := false, false
	for _, c := range raw {
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
			elements++
			if depth > maxDepth {
				return refuse("limit_work", "", nil)
			}
		case '}', ']':
			depth--
		case ',':
			elements++
		}
		if elements > maxElements {
			return refuse("limit_work", "", nil)
		}
	}
	return nil
}

// decodeDataURI returns the bytes of a base64 data URI. Anything else (an
// external reference) is reported as not embedded.
func decodeDataURI(uri string, limit int64, m *meter) (data []byte, embedded bool, err error) {
	if len(uri) < 5 || !strings.EqualFold(uri[:5], "data:") {
		return nil, false, nil
	}
	comma := strings.IndexByte(uri, ',')
	if comma < 0 || !strings.HasSuffix(strings.ToLower(uri[:comma]), ";base64") {
		return nil, true, refuse("corrupt", "", nil)
	}
	payload := uri[comma+1:]
	if int64(base64.StdEncoding.DecodedLen(len(payload))) > limit {
		return nil, true, refuse("limit_size", "", nil)
	}
	if err := m.spend(int64(len(payload)) / 16); err != nil {
		return nil, true, err
	}
	data, decodeErr := base64.StdEncoding.DecodeString(payload)
	if decodeErr != nil {
		return nil, true, refuse("corrupt", "", decodeErr)
	}
	return data, true, nil
}

// loadDocument decodes the JSON chunk and resolves its buffers. Only a GLB
// BIN chunk and base64 data URIs are readable: an external URI is never
// followed (single-file rule).
func loadDocument(document, bin []byte, glb bool, policy modelinput.Policy, m *meter) (*gDoc, [][]byte, error) {
	ceilings, _ := modelinput.Ceilings(policy.ProfileID, policy.Revision)
	if !glb {
		// A .gltf carries its buffers inside the JSON, so the text is as large
		// as the file; the structure is still bounded below.
		if int64(len(document)) > policy.Limits.MaxBytes {
			return nil, nil, refuse("limit_size", "", nil)
		}
	} else if int64(len(document)) > ceilings.MaxJSONBytes {
		return nil, nil, refuse("limit_size", "", nil)
	}
	if err := prescanJSON(document, policy.Limits.MaxElements, ceilings.MaxDepth); err != nil {
		return nil, nil, err
	}
	var doc gDoc
	decoder := json.NewDecoder(bytes.NewReader(document))
	if err := decoder.Decode(&doc); err != nil {
		return nil, nil, refuse("corrupt", "", err)
	}
	if decoder.More() {
		return nil, nil, refuse("corrupt", "", nil)
	}
	if doc.Asset.Version != "2.0" {
		label := "glTF"
		if glb {
			label = "GLB"
		}
		return nil, nil, refuse("version", label, nil)
	}
	if err := checkRequired(&doc); err != nil {
		return nil, nil, err
	}
	buffers := make([][]byte, len(doc.Buffers))
	for i, buffer := range doc.Buffers {
		switch {
		case buffer.URI == "" && glb && i == 0:
			if bin == nil {
				return nil, nil, refuse("corrupt", "", nil)
			}
			buffers[i] = bin
		case buffer.URI == "":
			// A compression extension's fallback buffer has no bytes of its
			// own (EXT_meshopt_compression "fallback": true): the file can only
			// be read through the compression, so it is refused by that name.
			for name := range buffer.Extensions {
				if rule, known := knownExtensions[name]; known && rule.action == extReject {
					return nil, nil, refuse(rule.reason, "", nil)
				}
			}
			return nil, nil, refuse("corrupt", "", nil)
		default:
			data, embedded, err := decodeDataURI(buffer.URI, policy.Limits.MaxBytes, m)
			if err != nil {
				return nil, nil, err
			}
			if embedded {
				buffers[i] = data
			}
			// A buffer that is not embedded stays nil: only a view that reads
			// it is an error (external_buffer), so an unused one is harmless.
		}
		if buffers[i] != nil && int64(buffer.ByteLength) > int64(len(buffers[i])) {
			return nil, nil, refuse("corrupt", "", nil)
		}
	}
	return &doc, buffers, nil
}
