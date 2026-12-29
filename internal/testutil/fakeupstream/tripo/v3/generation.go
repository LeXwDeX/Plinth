package tripov3

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// The request contract of the three generation endpoints (POST /generation/text-to-model,
// /image-to-model and /multiview-to-model), read from the official pages on
// generationDocsChecked (#541):
//
//   - https://developers.tripo3d.ai/en/docs/generation-text-to-model/standard and /p
//   - https://developers.tripo3d.ai/en/docs/generation-image-to-model/standard and /p
//   - https://developers.tripo3d.ai/en/docs/generation-multiview-to-model/standard and /p
//   - https://developers.tripo3d.ai/en/docs/changelog (the P1/P2 notes)
//   - https://developers.tripo3d.ai/en/docs/error-handling (code 1004)
//
// An H and a P series request share the endpoint; the model names the family. Before
// #541 the fake only required model and prompt/input, so a combination the real API
// refuses (a P1 quad request, a face_limit over the tier's
// ceiling, parts with a texture) looked fine against it.
//
// What the pages state, and what the fake does with it:
//
//   - model: H is v3.5-20261108, v3.1-20260211 or v3.0-20250812; P is P2-20260801 or P1-20260311.
//     v2.5-20250123 is retired: since 2026-12-01 the official API answers it with
//     HTTP 400 and error code 2015, as a model and as a texture_version (the P page
//     and the changelog, checked 2026-12-04, #834). The fake answers 2015 with the
//     error-handling page's text ("The version has been deprecated, please try higher
//     version"), before every other parameter check (a broken body or a missing required
//     field is still answered 1003/1004 first); the text is constructed, the pages do not
//     quote what the retired version gets. Any name no family has is 400/code 1004
//     "invalid model '<name>', allowed values: P1-20260311, P2-20260801,
//     v2.5-20250123, v3.0-20250812, v3.1-20260211" (the five names in byte order), and
//     an absent model is 1004 "model is required, allowed values: ..." with the same
//     list (both captured: 2026-10-29 and the free probes of 2026-11-25, #577,
//     evidence-577-negative-probes). That list is the one of the captures, which
//     predate the retirement; whether the real list dropped v2.5 afterwards is not
//     known, so the fake keeps the captured text. A retired name other than v2.5 is no
//     exception to the 1004: v2.0-20240919 got that same 1004, not the 2015, so the
//     fake keeps no list of retired names beyond v2.5. The other 2015 triggers of the
//     error-handling page stay on the version-deprecated scenario word (fake.go).
//   - texture_quality is fast, standard, detailed or extreme; texture_version is
//     v3.5-20260815 or v3.0-20250812; geometry_quality is standard or detailed;
//     orientation (image and multiview) is default or align_image; texture_alignment is
//     original_image or geometry; export_orientation is +x, -x, -y or +y; compress is
//     geometry. Each is 1004 outside its list. v3.0-20250812 and an omitted
//     texture_version both run as v3.5 on the P series (models/p2 and the 2026-11
//     changelog, checked 2026-12-04; the polls of the 2026-11-25 real round for a
//     request to model v3.0-20250812 without texture_version showed v3.5-20260815 and
//     delight false, poll.go), so texture_quality=fast needs no particular texture
//     version: it is accepted with either (before #834 the fake refused fast with v2.5 as 1004, "texture_quality
//     'fast' requires texture v3.5-20260815; got v2.5-20250123", captured 2026-11-25;
//     that answer is now the 2015 above).
//   - geometry_quality, auto_size, quad, smart_low_poly, generate_parts and compress
//     "require model >= v3.0" (image page); every H model that is left is v3.0 or later.
//   - face_limit ceilings: v3.1 1,500,000 standard or 2,000,000 with
//     geometry_quality=detailed (Ultra); v3.0 1,000,000 or 2,000,000;
//     quad 150,000; smart_low_poly 500-20,000 triangles or 500-10,000 quads. P1 50-20,000;
//     P2 48-50,000, or 48-25,000 with quad. The page names no floor for the H series;
//     the fake only requires a positive integer.
//   - quad is P2 only among the P series ("Sending quad=true with P1 returns 400",
//     changelog); P1 also does not support geometry_quality, smart_low_poly or
//     generate_parts (changelog).
//   - generate_parts needs texture=false and pbr=false; omitting texture counts as true
//     and is 1004 (official; captured 2026-11-25 with texture omitted and pbr=false:
//     "generate_parts is incompatible with texture; set texture=false to generate
//     parts"). The fake accepts an omitted pbr next to texture=false (the page does not
//     say whether the default pbr=true then conflicts) and refuses pbr=true with a
//     message of the same form (constructed).
//   - smart_low_poly=true produces no parts (the standard text page, checked 2026-12-04,
//     #834). The page does not say the pair is refused, so the fake accepts
//     generate_parts together with smart_low_poly, prices it as the pricing page lists
//     each add-on (the bill of the pair is not documented: constructed) and, as it
//     delivers no parts for any request, delivers none for the pair either. Plinth's
//     Schema does not send the pair: forced_when switches smart_low_poly off when
//     generate_parts is on, so nobody is refused for it.
//   - H3.5, v3.5-20261108 (#1459; the three standard pages, the changelog of 2026-12
//     and the pricing page, checked 2026-12-29): face_limit up to 2,000,000, or
//     5,000,000 with geometry_quality=detailed; quad=true and smart_low_poly=true are
//     1004; upscale=true is accepted, and is 1004 for every other model (false is
//     ignored there); generate_parts needs texture=false and pbr=false, and an omitted
//     pbr counts as true. The refusal texts are constructed, and no H3.5 request was
//     ever sent to the real API. S-v1.0-20261209, the texture_version released with it,
//     is not modelled: Plinth does not offer it.
//   - prompt is at most 1024 characters, negative_prompt at most 255 (official).
//
// Constructed, not stated: that the P2 model refuses geometry_quality, smart_low_poly,
// generate_parts and compress (its pages do not list them; P1's changelog line says it
// does not support them, and the task asked for the P series to refuse the H-only
// parameters); the message text of every refusal not named as captured above; and that
// a v2.5 model refuses auto_size and compress with 1004 rather than ignoring them. None
// of that has been requested from the real API.
const generationDocsChecked = "2026-11-24"

const (
	// modelH35 is H3.5 (#1459), released 2026-12.
	modelH35 = "v3.5-20261108"
	// textureV25 is retired: the official API answers HTTP 400, code 2015, for it
	// as a model and as a texture_version since 2026-12-01 (#834), and as the
	// model of POST /models/texture (#837).
	textureV25 = "v2.5-20250123"
	textureV35 = "v3.5-20260815"
	// versionDeprecated is the error-handling page's text of code 2015.
	versionDeprecated = "The version has been deprecated, please try higher version"
)

var (
	generationModelsH = []string{modelH35, "v3.1-20260211", "v3.0-20250812"}
	generationModelsP = []string{"P2-20260801", "P1-20260311"}
	// capturedModels is the list of the captured 1004 answers (allowedModels).
	capturedModels = []string{"P1-20260311", "P2-20260801", textureV25, "v3.0-20250812", "v3.1-20260211"}

	textureQualities   = []string{"fast", "standard", "detailed", "extreme"}
	textureVersions    = []string{textureV35, "v3.0-20250812"}
	geometryQualities  = []string{"standard", "detailed"}
	orientations       = []string{"default", "align_image"}
	textureAlignments  = []string{"original_image", "geometry"}
	exportOrientations = []string{"+x", "-x", "-y", "+y"}
	compressModes      = []string{"geometry"}
)

// refusal is one answer of the create envelope: 400 with a business code.
type refusal struct {
	code    int
	message string
}

func invalid(format string, args ...any) *refusal {
	return &refusal{code: 1004, message: fmt.Sprintf(format, args...)}
}

// isGenerationPath reports one of the three endpoints this file checks.
func isGenerationPath(path string) bool {
	switch path {
	case "/generation/text-to-model", "/generation/image-to-model", "/generation/multiview-to-model":
		return true
	}
	return false
}

// modelFamily classifies a model name: "h", "p" or "" for a name no family has.
func modelFamily(model string) string {
	switch {
	case slices.Contains(generationModelsH, model):
		return "h"
	case slices.Contains(generationModelsP, model):
		return "p"
	}
	return ""
}

// allowedModels is the model list of the real 1004 answers: every name both
// families then had, in byte order, the order the official API lists them in. It is the
// list of the captures of 2026-10-29 and 2026-11-25 (#577), which still named
// v2.5-20250123, so the retired name stays in the text; whether the list changed
// with the retirement of 2026-12-01 is not known (#834), nor whether it names H3.5
// since its release (#1459).
func allowedModels() string {
	return strings.Join(capturedModels, ", ")
}

// missingModel is the real answer to a generation request without a model.
func missingModel() *refusal {
	return invalid("model is required, allowed values: %s", allowedModels())
}

// optionalChoice checks an optional string field against its list. A field that is
// absent is fine.
func optionalChoice(body map[string]any, name string, allowed []string) *refusal {
	raw, present := body[name]
	if !present {
		return nil
	}
	text, ok := raw.(string)
	if !ok || !slices.Contains(allowed, text) {
		return invalid("%s must be one of %s", name, strings.Join(allowed, ", "))
	}
	return nil
}

// optionalBool checks an optional boolean field.
func optionalBool(body map[string]any, name string) *refusal {
	if raw, present := body[name]; present {
		if _, ok := raw.(bool); !ok {
			return invalid("%s must be a boolean", name)
		}
	}
	return nil
}

// optionalInteger checks an optional integer field and returns its value.
func optionalInteger(body map[string]any, name string) (value int64, present bool, problem *refusal) {
	raw, exists := body[name]
	if !exists {
		return 0, false, nil
	}
	number, ok := raw.(json.Number)
	if !ok {
		return 0, true, invalid("%s must be an integer", name)
	}
	parsed, err := number.Int64()
	if err != nil {
		return 0, true, invalid("%s must be an integer", name)
	}
	return parsed, true, nil
}

// optionalText checks an optional string field against a length in characters.
func optionalText(body map[string]any, name string, limit int) *refusal {
	raw, present := body[name]
	if !present {
		return nil
	}
	text, ok := raw.(string)
	if !ok {
		return invalid("%s must be a string", name)
	}
	if utf8.RuneCountInString(text) > limit {
		return invalid("%s must be at most %d characters", name, limit)
	}
	return nil
}

// flag reads a boolean field, def when it is absent.
func flag(body map[string]any, name string, def bool) bool {
	if value, ok := body[name].(bool); ok {
		return value
	}
	return def
}

// generationRequestError returns what is wrong with a generation request body, or
// nil. The body was decoded with UseNumber.
func generationRequestError(body map[string]any) *refusal {
	model, _ := body["model"].(string)
	// The retired v2.5 is answered 2015 as a model and as a texture version, before
	// any other check (#834; constructed, the page does not quote the text).
	if version, _ := body["texture_version"].(string); model == textureV25 || version == textureV25 {
		return &refusal{code: 2015, message: versionDeprecated}
	}
	family := modelFamily(model)
	if family == "" {
		return invalid("invalid model '%s', allowed values: %s", model, allowedModels())
	}
	isP := family == "p"

	if problem := optionalText(body, "prompt", 1024); problem != nil {
		return problem
	}
	if problem := optionalText(body, "negative_prompt", 255); problem != nil {
		return problem
	}
	for name, allowed := range map[string][]string{
		"texture_quality": textureQualities, "texture_version": textureVersions, "geometry_quality": geometryQualities,
		"orientation": orientations, "texture_alignment": textureAlignments, "export_orientation": exportOrientations,
		"compress": compressModes,
	} {
		if problem := optionalChoice(body, name, allowed); problem != nil {
			return problem
		}
	}
	for _, name := range []string{
		"texture", "pbr", "auto_size", "quad", "smart_low_poly", "generate_parts", "export_uv", "delight", "enable_image_autofix", "upscale",
	} {
		if problem := optionalBool(body, name); problem != nil {
			return problem
		}
	}
	for _, name := range []string{"model_seed", "image_seed", "texture_seed"} {
		if _, _, problem := optionalInteger(body, name); problem != nil {
			return problem
		}
	}
	faces, hasFaces, problem := optionalInteger(body, "face_limit")
	if problem != nil {
		return problem
	}

	quad := flag(body, "quad", false)
	smart := flag(body, "smart_low_poly", false)

	// H3.5 alone takes upscale=true, and neither quad nor smart_low_poly (#1459).
	if flag(body, "upscale", false) && model != modelH35 {
		return invalid("upscale is only supported by %s", modelH35)
	}
	if model == modelH35 && quad {
		return invalid("quad is not supported by %s", modelH35)
	}
	if model == modelH35 && smart {
		return invalid("smart_low_poly is not supported by %s", modelH35)
	}

	// The H-only parameters of the P series and the v3.0-or-later parameters of H2.5.
	if isP {
		if model == "P1-20260311" && quad {
			return invalid("quad is only supported by P2-20260801")
		}
		for _, name := range []string{"geometry_quality", "smart_low_poly", "generate_parts", "compress"} {
			if _, present := body[name]; present {
				return invalid("%s is not supported by the P series", name)
			}
		}
	}

	if flag(body, "generate_parts", false) {
		if flag(body, "texture", true) {
			return invalid("generate_parts is incompatible with texture; set texture=false to generate parts")
		}
		// The H3.5 pages count an omitted pbr as true here (#1459).
		if flag(body, "pbr", model == modelH35) {
			return invalid("generate_parts is incompatible with pbr; set pbr=false to generate parts")
		}
	}

	if hasFaces {
		detailed := body["geometry_quality"] == "detailed"
		low, high := faceLimitRange(model, isP, quad, smart, detailed)
		if faces < low || faces > high {
			return invalid("face_limit must be between %d and %d for this request, got %d", low, high, faces)
		}
	}
	return nil
}

// faceLimitRange is the face_limit range the pages list for a model and its options.
// detailed is geometry_quality=detailed (Ultra), which lifts the ceiling of
// H3.1 and H3.0 to 2,000,000 and that of H3.5 to 5,000,000.
func faceLimitRange(model string, isP, quad, smart, detailed bool) (low, high int64) {
	if isP {
		if model == "P1-20260311" {
			return 50, 20000
		}
		if quad {
			return 48, 25000
		}
		return 48, 50000
	}
	if model == modelH35 {
		if detailed {
			return 1, 5000000
		}
		return 1, 2000000
	}
	switch {
	case smart && quad:
		return 500, 10000
	case smart:
		return 500, 20000
	case quad:
		return 1, 150000
	case detailed:
		return 1, 2000000
	case strings.HasPrefix(model, "v3.1"):
		return 1, 1500000
	}
	return 1, 1000000
}
