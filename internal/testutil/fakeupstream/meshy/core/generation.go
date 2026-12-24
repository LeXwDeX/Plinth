package core

import (
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"strconv"
	"strings"
)

// The remesh options of a 3D generation request (should_remesh, topology,
// target_polycount, decimation_mode) as the Text to 3D and Image to 3D pages
// (https://docs.meshy.ai/en/api/text-to-3d and .../image-to-3d, read 2026-11-12,
// #276) document them. Before that reading the fake took any value, so a game
// request with a face count outside the model's range, or quads from a Smart
// Topology model, looked fine against it.
//
//   - should_remesh is a boolean; the options below apply only when it is true
//     (the page says "for the highest-quality 3D model, send false"). A Smart
//     Topology model ignores it: no remesh runs.
//   - topology is quad ("a quad-dominant mesh") or triangle ("a decimated
//     triangle mesh", the default). Smart Topology output is triangle-only, so
//     quad with meshy-t2 or meshy-t2.5 answers 400.
//   - target_polycount is an integer, "the number of faces to aim for": 100 to
//     300000 for a remeshed standard model, 100 to 15000 for meshy-t2 and 100 to
//     30000 for meshy-t2.5 (which needs no should_remesh); out of range answers
//     400. How a quad counts is not stated, so the fake does not decide it.
//   - decimation_mode is 1 to 4 (ultra, high, medium, low) and replaces
//     target_polycount.
//
// What the pages do not say is not invented: whether quad topology works with 4K
// or 8K textures, and whether the texture of a remeshed task is generated on the
// remeshed mesh (Text to 3D remeshes in the preview and textures in the refine,
// Image to 3D does both in one task), are not modelled. The refusal text is the
// real {message} envelope with a constructed message; none of these refusals has
// been requested from the real API.

// The Smart Topology models and the target_polycount ceiling of each; a model
// type of smart-topology without an ai_model is meshy-t2.5, the page's default.
var smartTopologyCeilings = map[string]int64{"meshy-t2": 15000, "meshy-t2.5": 30000}

const (
	defaultSmartTopologyModel = "meshy-t2.5"
	standardTargetCeiling     = 300000
	targetFloor               = 100
)

// The official image bounds of Image to 3D and Multi Image to 3D
// (docs.meshy.ai/en/api/image-to-3d and .../multi-image-to-3d, read
// 2026-11-22): each side at least 32 px and at most 178,956,970 pixels in
// total. A picture outside them is refused before the task is created.
const (
	minImageSide   = 32
	maxImagePixels = 178956970
)

// ImageRequestError returns what is wrong with the data URI images of an
// image-to-3d or multi-image-to-3d request, or "". Every list the request may
// carry is checked, texture_image_urls included: the Multi Image page gives
// each of its texture views the bounds of the single texture picture
// (docs.meshy.ai/en/api/multi-image-to-3d, read 2026-11-23). Only data URIs
// are checked: the platform inlines the pictures, and a remote URL is the
// upstream's to fetch. The refusal text is constructed (no real rejection was
// captured).
func ImageRequestError(request map[string]any) string {
	values := make([]any, 0, 1)
	if value, ok := request["image_url"].(string); ok {
		values = append(values, value)
	}
	// The single-picture fields of the style, texture and reference inputs
	// carry the same 20 MB and 32 px bounds (Retexture, Multi Image to 3D and
	// Image to Image pages, read 2026-11-24).
	for _, field := range []string{"image_style_url", "texture_image_url"} {
		if value, ok := request[field].(string); ok {
			values = append(values, value)
		}
	}
	for _, field := range []string{"image_urls", "texture_image_urls", "multiview_image_urls", "reference_image_urls"} {
		if list, ok := request[field].([]any); ok {
			values = append(values, list...)
		}
	}
	for _, value := range values {
		uri, _ := value.(string)
		if message := imageDataURIError(uri); message != "" {
			return message
		}
	}
	return ""
}

// TextureImageListError is the documented conflict of the Multi Image page
// (https://docs.meshy.ai/en/api/multi-image-to-3d, read 2026-11-23): the
// texture views guide a texture the request must still generate, so sending
// them with should_texture false answers 400.
func TextureImageListError(request map[string]any) string {
	if _, ok := request["texture_image_urls"].([]any); !ok {
		return ""
	}
	if textured, present := request["should_texture"].(bool); present && !textured {
		return "texture_image_urls cannot be sent with should_texture: false"
	}
	return ""
}

func imageDataURIError(uri string) string {
	const prefix = "data:"
	if !strings.HasPrefix(uri, prefix) {
		return ""
	}
	comma := strings.IndexByte(uri, ',')
	if comma < 0 || !strings.Contains(uri[:comma], ";base64") {
		return "image_url must be a base64 data URI"
	}
	raw, err := base64.StdEncoding.DecodeString(uri[comma+1:])
	if err != nil {
		return "image_url must be a base64 data URI"
	}
	config, _, err := image.DecodeConfig(strings.NewReader(string(raw)))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return "image_url must be a PNG or JPEG image"
	}
	if config.Width < minImageSide || config.Height < minImageSide {
		return "each image side must be at least 32 pixels"
	}
	if int64(config.Width)*int64(config.Height) > maxImagePixels {
		return "an image must not exceed 178956970 pixels"
	}
	return ""
}

// TextTo3DRequestError is the Text to 3D create validation. Two stage rules
// are documented (https://docs.meshy.ai/en/api/text-to-3d, read 2026-11-23):
// geometry_resolution "applies only to preview tasks. A refine with this
// parameter returns 400", and texture_resolution "applies only to refine
// tasks. A preview with this parameter returns 400". enable_pbr,
// texture_prompt and texture_image_url are documented on the refine request
// only, but neither the page nor the OpenAPI spec says a preview carrying them
// is refused, so the fake does not invent a refusal for them (#487; before that
// it answered 400, contrary to the review's reading of the page). pose_mode is
// optional and "leave it out for no pose", so an explicit empty string is
// refused rather than sent. The rest of the page's 400 list (read 2026-11-24)
// is in validate.go: a preview without prompt, a refine without
// preview_task_id, the model and geometry_resolution combinations and the
// enums; the source of a refine must be a succeeded preview (Kind.SourceTypes).
func TextTo3DRequestError(request map[string]any) string {
	if message := GenerationRequestError(request); message != "" {
		return message
	}
	if value, present := request["pose_mode"]; present {
		if text, ok := value.(string); !ok || strings.TrimSpace(text) == "" {
			return "pose_mode must be a-pose or t-pose; leave it out for no pose"
		}
	}
	if message := enumError(request, "mode", []string{"preview", "refine"}); message != "" {
		return message
	}
	if message := textTo3DCommonError(request); message != "" {
		return message
	}
	if mode, _ := request["mode"].(string); mode != "refine" {
		if has(request, "texture_resolution") {
			return "texture_resolution is only valid for a refine task"
		}
		return textTo3DPreviewError(request)
	}
	if has(request, "geometry_resolution") {
		return "geometry_resolution is only valid for a preview task"
	}
	return textTo3DRefineError(request)
}

// GenerationRequestError returns what is wrong with the remesh options of a 3D
// generation request body, or "". The body was decoded with UseNumber.
func GenerationRequestError(request map[string]any) string {
	if value, present := request["pose_mode"]; present {
		if text, ok := value.(string); !ok || strings.TrimSpace(text) == "" {
			return "pose_mode must be a-pose or t-pose; leave it out for no pose"
		}
	}
	aiModel, _ := request["ai_model"].(string)
	modelType, _ := request["model_type"].(string)
	_, smartModel := smartTopologyCeilings[aiModel]
	smart := modelType == "smart-topology" || smartModel
	if smart && !smartModel {
		aiModel = defaultSmartTopologyModel
	}
	if value, present := request["should_remesh"]; present {
		if _, ok := value.(bool); !ok {
			return "should_remesh must be a boolean"
		}
	}
	remeshes := !smart && request["should_remesh"] == true
	if value, present := request["topology"]; present {
		topology, _ := value.(string)
		if !slices.Contains([]string{"quad", "triangle"}, topology) {
			return "topology must be quad or triangle"
		}
		if smart && topology == "quad" {
			return "Smart Topology output is triangle-only; topology quad is not supported with " + aiModel
		}
	}
	if value, present := request["decimation_mode"]; present {
		mode, ok := integerOf(value)
		if !ok || mode < 1 || mode > 4 {
			return "decimation_mode must be an integer from 1 to 4"
		}
	}
	if value, present := request["target_polycount"]; present {
		count, ok := integerOf(value)
		if !ok {
			return "target_polycount must be an integer"
		}
		ceiling := int64(standardTargetCeiling)
		if smart {
			ceiling = smartTopologyCeilings[aiModel]
		}
		if (smart || remeshes) && (count < targetFloor || count > ceiling) {
			return "target_polycount must be between " + strconv.Itoa(targetFloor) + " and " + strconv.FormatInt(ceiling, 10)
		}
	}
	return ""
}

func integerOf(value any) (int64, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	parsed, err := number.Int64()
	return parsed, err == nil
}

// The v2 one-call Text to 3D create (https://docs.meshy.ai/api/v2 OpenAPI,
// TextTo3DRequest, read 2026-12-04; meshy-7.5 added from the page read
// 2026-12-24, #1391). Without mode one request makes the textured model; with
// mode the legacy two-step rules above apply and the one-call fields are
// ignored. Every refusal answers the v2 error body with its code;
// the codes are the documented ones, the texts are constructed (none of these
// refusals has been requested from the real API).

// textTo3DFields are the parameters the v2 Text to 3D request defines; a
// one-call request with any other top-level parameter is a 400
// parameter_unknown (a request with mode ignores it).
var textTo3DFields = []string{
	"should_texture", "texture_model", "mode", "prompt", "preview_task_id", "ai_model", "model_type",
	"geometry_resolution", "should_remesh", "topology", "decimation_mode", "target_polycount", "pose_mode",
	"texture_prompt", "texture_image_url", "enable_pbr", "texture_resolution", "remove_lighting",
	"target_formats", "alpha_thumbnail", "thumbnail_resolution", "moderation", "auto_size", "origin_at",
}

var (
	oneCallModels        = []string{"latest", "meshy-7.5", "meshy-7.1", "meshy-6", "meshy-6-lite", "meshy-t2.5", "meshy-t2", "meshy-standard-latest", "meshy-smart-topology-latest"}
	oneCallTextureModels = []string{"meshy-7", "meshy-n1", "meshy-6-lite"}
)

// TextTo3DV2CodedError is the one-call validation: it returns the error code and
// text of a refusal, or "" for a valid request or one that names mode (which
// TextTo3DV2Error judges).
func TextTo3DV2CodedError(request map[string]any) (string, string) {
	if has(request, "mode") {
		return "", ""
	}
	for name := range request {
		if !slices.Contains(textTo3DFields, name) {
			return "parameter_unknown", "Unknown parameter \"" + name + "\" for Text to 3D. Remove it."
		}
	}
	if prompt, _ := request["prompt"].(string); strings.TrimSpace(prompt) == "" {
		return "parameter_missing", "prompt is required for a one-call Text to 3D task"
	}
	if message := lengthError(request, "prompt", maxPromptRunes); message != "" {
		return "parameter_out_of_range", message
	}
	if message := lengthError(request, "texture_prompt", maxPromptRunes); message != "" {
		return "parameter_out_of_range", message
	}
	if message := boolError(request, "should_texture", "enable_pbr", "auto_size", "alpha_thumbnail", "moderation", "remove_lighting"); message != "" {
		return "parameter_invalid_type", message
	}
	if message := enumError(request, "ai_model", oneCallModels); message != "" {
		if stringOf(request, "ai_model") == "meshy-7" {
			return "parameter_invalid_value", "ai_model meshy-7 is not available for a one-call task; send meshy-7.1"
		}
		return "parameter_invalid_value", message
	}
	for _, check := range []string{
		enumError(request, "model_type", []string{"standard", "smart-topology"}),
		enumError(request, "origin_at", []string{"bottom", "center"}),
		enumError(request, "texture_resolution", resolutions),
		targetFormatsError(request),
		thumbnailResolutionError(request),
	} {
		if check != "" {
			return "parameter_invalid_value", check
		}
	}
	textured := request["should_texture"] != false
	if textured {
		if !has(request, "texture_model") {
			return "parameter_missing", "texture_model is required for a textured one-call task; send should_texture false for the mesh only"
		}
		if message := enumError(request, "texture_model", oneCallTextureModels); message != "" {
			return "parameter_invalid_value", message
		}
		if has(request, "texture_prompt") && has(request, "texture_image_url") {
			return "parameters_conflict", "send texture_prompt or texture_image_url, not both"
		}
		if message := oneCallTextureError(request); message != "" {
			return "parameters_conflict", message
		}
	}
	// The generation rules shared with the preview: the model and resolution
	// pairs and the remesh options. The two aliases of the official models are
	// judged as the models they stand for.
	judged := make(map[string]any, len(request))
	for key, value := range request {
		judged[key] = value
	}
	switch stringOf(request, "ai_model") {
	case "meshy-standard-latest":
		judged["ai_model"] = "latest"
	case "meshy-smart-topology-latest":
		judged["ai_model"] = defaultSmartTopologyModel
	}
	if message := geometryResolutionError(judged); message != "" {
		return "parameters_conflict", message
	}
	if message := GenerationRequestError(judged); message != "" {
		if strings.HasPrefix(message, "target_polycount must be between") {
			return "parameter_out_of_range", message
		}
		return "parameter_invalid_value", message
	}
	return "", ""
}

func thumbnailResolutionError(request map[string]any) string {
	value, present := request["thumbnail_resolution"]
	if !present {
		return ""
	}
	if size, ok := integerOf(value); !ok || (size != 512 && size != 1024) {
		return "thumbnail_resolution must be 512 or 1024"
	}
	return ""
}

// oneCallTextureError holds the texture-model conflicts of the page's
// texture_model and texture_resolution text: meshy-6-lite makes a 2K texture
// only; meshy-n1 makes a 2K base color texture from reference images, so
// texture_prompt, enable_pbr true and 4k or 8k return 400, and with meshy-6 or
// meshy-6-lite as ai_model it needs texture_image_url.
func oneCallTextureError(request map[string]any) string {
	texture := stringOf(request, "texture_model")
	resolution := stringOf(request, "texture_resolution")
	high := resolution == "4k" || resolution == "8k"
	switch texture {
	case "meshy-6-lite":
		if high {
			return "texture_resolution " + resolution + " is not available with texture_model meshy-6-lite"
		}
		if request["remove_lighting"] != nil {
			return "remove_lighting is not available with texture_model meshy-6-lite"
		}
	case "meshy-n1":
		if has(request, "texture_prompt") {
			return "texture_prompt is not available with texture_model meshy-n1"
		}
		if request["enable_pbr"] == true || high {
			return "enable_pbr and a 4k or 8k texture are not available with texture_model meshy-n1"
		}
		if model := stringOf(request, "ai_model"); (model == "meshy-6" || model == "meshy-6-lite") && !has(request, "texture_image_url") {
			return "texture_model meshy-n1 with ai_model " + model + " needs texture_image_url"
		}
	}
	return ""
}

// TextTo3DV2Error is the legacy two-step validation of a request that names
// mode; a one-call request is judged by TextTo3DV2CodedError.
func TextTo3DV2Error(request map[string]any) string {
	if !has(request, "mode") {
		return ""
	}
	return TextTo3DRequestError(request)
}
