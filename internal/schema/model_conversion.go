package schema

import (
	"fmt"
	"sort"
)

// ModelInputLimits is the Product Schema resource contract shared by uploaded
// static models and frozen local container conversions.
type ModelInputLimits struct {
	MaxBytes            int64 `json:"max_bytes"`
	MaxJSONBytes        int64 `json:"max_json_bytes"`
	MaxDepth            int64 `json:"max_depth"`
	MaxElements         int64 `json:"max_elements"`
	MaxVertices         int64 `json:"max_vertices"`
	MaxTriangles        int64 `json:"max_triangles"`
	MaxNodes            int64 `json:"max_nodes"`
	MaxWork             int64 `json:"max_work"`
	MaxImagePixels      int64 `json:"max_image_pixels"`
	MaxTotalImagePixels int64 `json:"max_total_image_pixels"`
}

const (
	ModelConversionGLBToGLTF = "glb-to-gltf"
	ModelConversionGLTFToGLB = "gltf-to-glb"
	// ModelConversionGLBToGLTFPackage converts a GLB that a successful platform
	// Task produced into a ZIP of model.gltf, model.bin and image files. Its
	// source is a Task model output only, under the generated model profile.
	ModelConversionGLBToGLTFPackage = "glb-to-gltf-package"
	// ModelConversionImportToGLB turns a person's own import-source upload into
	// a static GLB Task result (#949). Its source formats are a closed registry
	// inside the adapter; the first entry, .glb, re-validates the upload under
	// the upload profile and emits the same bytes.
	ModelConversionImportToGLB = "import-to-glb"
)

// ModelConversionOptions is the closed local-model protocol. Source and output
// byte limits remain on the Offering parameter and required output slot.
// Catalog expands the referenced profile into ProfileLimits before the Offering
// is frozen; authored declarations must not supply their own ProfileLimits.
type ModelConversionOptions struct {
	Direction       string `json:"direction"`
	ProfileID       string `json:"profile_id"`
	ProfileRevision string `json:"profile_revision"`
	MaxWork         int64  `json:"max_work"`
	// MaxConcurrent bounds package conversions (and their read-only checks)
	// running at once per Offering, so peak memory stays a declared multiple
	// of one source. Required for the package direction only.
	MaxConcurrent int64 `json:"max_concurrent,omitempty"`
	// The four import limits (#1029) bound what a hostile text or glTF file can
	// make an import converter allocate or loop over before MaxWork notices.
	// They are declared for the import direction only and each must lie in its
	// importLimitRanges entry; Go keeps no default of its own.
	//
	// MaxTextLineBytes bounds one line of a text model (OBJ, ASCII STL, PLY)
	// and the whole PLY header; MaxFaceVertices one polygon a fan
	// triangulation expands; MaxPLYHeaderItems the elements of a PLY header and
	// the properties of one element; MaxSkinSets the JOINTS_n/WEIGHTS_n sets of
	// one skinned primitive.
	MaxTextLineBytes  int64 `json:"max_text_line_bytes,omitempty"`
	MaxFaceVertices   int64 `json:"max_face_vertices,omitempty"`
	MaxPLYHeaderItems int64 `json:"max_ply_header_items,omitempty"`
	MaxSkinSets       int64 `json:"max_skin_sets,omitempty"`
	// MaxFBXMemoryPages (#956) is the linear memory, in 64 KiB pages, the FBX
	// reader may use for one conversion: the whole ceiling of its sandbox. Half
	// of it is the budget of each of ufbx's temporary and result allocators; the
	// whole ceiling is what keeps a few KiB of compressed data from growing
	// without bound. Declared for the import direction
	// only, inside importLimitRanges; Go keeps no default.
	MaxFBXMemoryPages int64             `json:"max_fbx_memory_pages,omitempty"`
	ProfileLimits     *ModelInputLimits `json:"profile_limits,omitempty"`
}

// ImportLimitRange is the closed interval Catalog accepts for one import limit.
type ImportLimitRange struct{ Min, Max int64 }

// importLimitRanges are the safe intervals of the import limits (the four of
// #1029 and the FBX memory ceiling of #956), keyed by
// their provider_options name. They bound what an operator may declare, not
// what a person may import. The floor keeps a limit from refusing the common
// files: four corners take the quads modeling tools export, sixteen header
// items take a PLY vertex with position, normal, color with alpha and UV
// (twelve properties, as Blender's PLY export writes them) with room to spare.
// It does not promise that every model passes (a large n-gon or a long PLY
// header can still be over a value near the floor). The ceiling keeps a
// mistaken value from removing the protection. The text line ceiling
// is 1 MiB because the converters split one line into a slice of fields (one
// 24-byte header per two bytes of line), so a hostile line costs about twelve
// times its length before any limit on what it says: a 1 MiB line allocates
// about 62 MiB in all, a 16 MiB one about 1.1 GiB per conversion slot.
var importLimitRanges = map[string]ImportLimitRange{
	"max_text_line_bytes":  {Min: 1 << 10, Max: 1 << 20},
	"max_face_vertices":    {Min: 4, Max: 1 << 20},
	"max_ply_header_items": {Min: 16, Max: 4096},
	"max_skin_sets":        {Min: 1, Max: 64},
	// The ceiling is what the FBX reader's WASM module itself declares as its
	// maximum (2 GiB; fbx.MaxMemoryPages, a test keeps the two equal): a larger
	// value could never apply. The floor (128 MiB) takes the small files tools
	// export; a 100 MiB file needs about 15,000 pages.
	"max_fbx_memory_pages": {Min: 2048, Max: 32768},
}

// ImportLimitRangeOf returns a copy of the range of one import limit.
func ImportLimitRangeOf(name string) ImportLimitRange { return importLimitRanges[name] }

// ValidateImportLimits checks the import limits of a declaration: the import
// direction declares every one inside its range, every other direction none.
func (o ModelConversionOptions) ValidateImportLimits() error {
	declared := map[string]int64{
		"max_text_line_bytes":  o.MaxTextLineBytes,
		"max_face_vertices":    o.MaxFaceVertices,
		"max_ply_header_items": o.MaxPLYHeaderItems,
		"max_skin_sets":        o.MaxSkinSets,
		"max_fbx_memory_pages": o.MaxFBXMemoryPages,
	}
	names := make([]string, 0, len(declared))
	for name := range declared {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		value, bounds := declared[name], importLimitRanges[name]
		if o.Direction != ModelConversionImportToGLB {
			if value != 0 {
				return fmt.Errorf("%s is only valid for the %s direction", name, ModelConversionImportToGLB)
			}
			continue
		}
		if value < bounds.Min || value > bounds.Max {
			return fmt.Errorf("%s must be declared between %d and %d", name, bounds.Min, bounds.Max)
		}
	}
	return nil
}
