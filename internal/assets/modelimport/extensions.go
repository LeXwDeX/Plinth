package modelimport

import "strings"

// Notice codes of a successful import (messages task.notice.<code>); the list
// is schema.ImportNotices.
const (
	NoticeIgnoredMotion        = "import_ignored_motion"
	NoticeIgnoredFeatures      = "import_ignored_features"
	NoticeSimplifiedAppearance = "import_simplified_appearance"
	NoticeExternalIgnored      = "import_external_ignored"
)

// extAction is what the importer does with a glTF extension.
type extAction int

const (
	// extConvert: the importer reads the extension and writes its meaning in
	// core glTF (quantized data, a texture transform, specular-glossiness).
	extConvert extAction = iota
	// extStrip: the extension is dropped; the static core model stays.
	extStrip
	// extReject: the model cannot be read without it (compression).
	extReject
)

type extRule struct {
	action extAction
	// notice is the notice the loss of this extension raises, "" for none.
	notice string
	// reason names the refusal of an extReject extension.
	reason string
}

// knownExtensions is the closed table of glTF extensions the importer has an
// explicit rule for. An extension that is not listed is stripped when optional
// (with the features or appearance notice, by where it sat) and refused by name
// when the file lists it in extensionsRequired. Nothing is stripped by a
// descriptive guess such as "looks like appearance".
var knownExtensions = map[string]extRule{
	"KHR_mesh_quantization":               {extConvert, "", ""},
	"KHR_texture_transform":               {extConvert, "", ""},
	"KHR_materials_pbrSpecularGlossiness": {extConvert, NoticeSimplifiedAppearance, ""},
	"KHR_materials_emissive_strength":     {extConvert, "", ""},
	// The importer never decodes these images: the texture keeps its PNG or
	// JPEG fallback (textures[].source) or is dropped with the appearance
	// notice (textureOut), so the extension itself is stripped.
	"KHR_texture_basisu":                 {extStrip, "", ""},
	"EXT_texture_webp":                   {extStrip, "", ""},
	"EXT_texture_avif":                   {extStrip, "", ""},
	"KHR_materials_unlit":                {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_clearcoat":            {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_sheen":                {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_transmission":         {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_volume":               {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_ior":                  {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_specular":             {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_iridescence":          {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_anisotropy":           {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_dispersion":           {extStrip, NoticeSimplifiedAppearance, ""},
	"KHR_materials_diffuse_transmission": {extStrip, NoticeSimplifiedAppearance, ""},
	"EXT_mesh_gpu_instancing":            {extStrip, NoticeIgnoredFeatures, ""},
	"KHR_lights_punctual":                {extStrip, NoticeIgnoredFeatures, ""},
	"KHR_materials_variants":             {extStrip, "", ""},
	"KHR_animation_pointer":              {extStrip, "", ""},
	"KHR_xmp_json_ld":                    {extStrip, "", ""},
	"KHR_draco_mesh_compression":         {extReject, "", "draco"},
	"EXT_meshopt_compression":            {extReject, "", "meshopt"},
	"KHR_meshopt_compression":            {extReject, "", "meshopt"},
}

// extensionArg makes an extension name safe to put into a message: names are
// letters, digits and underscores in the registry, and anything else in a
// hostile file is cut so the text can carry nothing but a name.
func extensionArg(name string) string {
	var out strings.Builder
	for _, c := range name {
		if out.Len() >= 48 {
			break
		}
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' {
			out.WriteRune(c)
		}
	}
	return out.String()
}

// ExtensionRules lists the names the importer has a rule for, for tests that
// keep this table and the documentation in step.
func ExtensionRules() []string {
	names := make([]string, 0, len(knownExtensions))
	for name := range knownExtensions {
		names = append(names, name)
	}
	return names
}
