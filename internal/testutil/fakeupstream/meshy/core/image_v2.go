package core

import (
	"slices"
	"strconv"
	"strings"
)

// The v2 Image to 3D and Multi Image to 3D creates (https://docs.meshy.ai/api/v2/
// image-to-3d and /multi-image-to-3d, read 2026-12-09, #943). Nothing here was
// observed from the real service (constructed): no real v2 request of either
// endpoint was run, so every rule is the page's text and every refusal text is
// ours. The refusals carry the v2 error body {type, code, message, doc_url}
// with the codes the Text to 3D one-call create already uses.
//
// What changed from the v1 pages the fake still serves (core/validate.go):
//
//   - one create per task and a texture_model: a textured request must name
//     texture_model (meshy-7, meshy-n1 or meshy-6-lite; the multi-image page
//     refuses meshy-6-lite as a texture model); should_texture false makes the
//     texture options ignored, never a 400 (the v1 pages answered 400 for the
//     multi-image texture views and the single-image enable_pbr);
//   - model_type is removed (a request that names it is a 400, use ai_model),
//     and so is every other v1 field the page does not define;
//   - image_enhancement and remove_lighting are ignored by the models that
//     cannot use them (no 400);
//   - ai_model: latest (Meshy 7.5), meshy-7.5, meshy-7.1, meshy-6, meshy-6-lite
//     and the alias meshy-standard-latest, plus the Smart Topology models on the
//     single-image page only; meshy-7 is not a geometry model (400);
//   - geometry_resolution: 2k needs meshy-7.5, meshy-7.1 or latest; 4k needs the
//     same on the single-image page and only meshy-7.5 or latest on the
//     multi-image page;
//   - image_urls of the multi-image page takes a top and a bottom view with
//     meshy-7.5 or latest (changelog 2026-12-09, page read 2026-12-24, #1391):
//     there is no new parameter and still at most 4 pictures, front first. The
//     fake cannot see which view a picture is, so it refuses nothing here;
//   - auto_polycount (single image, Smart Topology T2.5 and its alias or
//     meshy-t3-preview) conflicts with target_polycount and with other models.
//
// Not modelled: the low-poly model (add_low_poly validates, but no
// output.low_poly is produced and its credits are not added), multi-view
// thumbnails, save_pre_remeshed_model's pre_remeshed_glb, how many pictures an
// input_task_id source produced, and the meshy-t3-preview price (10 on the
// Pricing page read 2026-12-24; Credits still prices it as a 20-credit mesh, and
// no Offering sends it). meshy-7.5 costs what meshy-7.1 does and 4k geometry
// what 2k does (same page, #1391).

// imageV2Common are the request fields both v2 pages define.
var imageV2Common = []string{
	"input_task_id", "ai_model", "geometry_resolution", "should_texture", "texture_model", "enable_pbr",
	"texture_resolution", "texture_prompt", "texture_image_url", "target_formats", "should_remesh",
	"decimation_mode", "save_pre_remeshed_model", "topology", "target_polycount", "pose_mode",
	"image_enhancement", "remove_lighting", "moderation", "auto_size", "origin_at", "multi_view_thumbnails",
	"thumbnail_resolution", "add_low_poly", "low_poly_detail", "low_poly_target_formats",
}

var (
	imageV2StandardModels = []string{"latest", "meshy-7.5", "meshy-7.1", "meshy-6", "meshy-6-lite", "meshy-standard-latest"}
	imageV2SmartModels    = []string{"meshy-t2.5", "meshy-t2", "meshy-t3-preview", "meshy-smart-topology-latest"}
	imageV2TextureModels  = []string{"meshy-7", "meshy-n1", "meshy-6-lite"}
	// imageV2Newest are the models the geometry_resolution options need.
	imageV2Newest = []string{"latest", "meshy-7.5", "meshy-7.1", "meshy-standard-latest"}
)

// ImageTo3DV2CodedError is the create validation of the v2 Image to 3D (multi
// false) and Multi Image to 3D (multi true) routes: the code and text of a
// refusal, or "" for a valid request.
func ImageTo3DV2CodedError(request map[string]any, multi bool) (string, string) {
	known := append(slices.Clone(imageV2Common), "image_url")
	if multi {
		known = append(slices.Clone(imageV2Common), "image_urls", "texture_image_urls")
	} else {
		known = append(known, "auto_polycount")
	}
	for name := range request {
		if name == "model_type" {
			return "parameter_unknown", "model_type was removed in v2; send ai_model"
		}
		if !slices.Contains(known, name) {
			return "parameter_unknown", "Unknown parameter \"" + name + "\" for " + imageV2Name(multi) + ". Remove it."
		}
	}
	// The picture source: input_task_id wins when both are sent.
	field := "image_url"
	if multi {
		field = "image_urls"
	}
	if !has(request, field) && !has(request, "input_task_id") {
		return "parameter_missing", "either " + field + " or input_task_id is required"
	}
	if multi {
		if message := listError(request, "image_urls", 1, 4); message != "" {
			return "parameter_out_of_range", message
		}
		if message := listError(request, "texture_image_urls", 1, 4); message != "" {
			return "parameter_out_of_range", message
		}
	}
	if message := ImageRequestError(request); message != "" {
		return "parameter_invalid_value", message
	}
	if message := boolError(request, "should_texture", "enable_pbr", "should_remesh", "save_pre_remeshed_model",
		"image_enhancement", "remove_lighting", "moderation", "auto_size", "multi_view_thumbnails", "add_low_poly", "auto_polycount"); message != "" {
		return "parameter_invalid_type", message
	}
	if message := lengthError(request, "texture_prompt", maxPromptRunes); message != "" {
		return "parameter_out_of_range", message
	}
	if value, present := request["pose_mode"]; present {
		if text, ok := value.(string); !ok || (text != "a-pose" && text != "t-pose") {
			return "parameter_invalid_value", "pose_mode must be a-pose or t-pose; leave it out for no pose"
		}
	}
	for _, check := range []string{
		enumError(request, "geometry_resolution", []string{"standard", "2k", "4k"}),
		enumError(request, "texture_resolution", resolutions),
		enumError(request, "topology", []string{"quad", "triangle"}),
		enumError(request, "origin_at", []string{"bottom", "center"}),
		targetFormatsError(request),
		thumbnailResolutionError(request),
	} {
		if check != "" {
			return "parameter_invalid_value", check
		}
	}
	if code, message := imageV2ModelError(request, multi); code != "" {
		return code, message
	}
	if code, message := imageV2TextureError(request, multi); code != "" {
		return code, message
	}
	if code, message := imageV2RemeshError(request, multi); code != "" {
		return code, message
	}
	return imageV2LowPolyError(request)
}

func imageV2Name(multi bool) string {
	if multi {
		return "Multi Image to 3D"
	}
	return "Image to 3D"
}

// imageV2Model is the model a request runs on with the alias and the newest
// name folded: absent ai_model is latest.
func imageV2Model(request map[string]any) string {
	switch model := stringOf(request, "ai_model"); model {
	case "":
		return "latest"
	case "meshy-standard-latest", "meshy-7.5":
		return "latest"
	case "meshy-smart-topology-latest":
		return defaultSmartTopologyModel
	default:
		return model
	}
}

func imageV2IsSmart(request map[string]any) bool {
	return slices.Contains(imageV2SmartModels, stringOf(request, "ai_model"))
}

// imageV2ModelError judges ai_model and geometry_resolution.
func imageV2ModelError(request map[string]any, multi bool) (string, string) {
	allowed := slices.Clone(imageV2StandardModels)
	if !multi {
		allowed = append(allowed, imageV2SmartModels...)
	}
	if has(request, "ai_model") {
		model := stringOf(request, "ai_model")
		switch {
		case model == "meshy-7":
			return "parameter_invalid_value", "ai_model meshy-7 is not a geometry model on this endpoint (deprecated, refused from 2026-12-31); send meshy-7.1"
		case !slices.Contains(allowed, model):
			if multi && slices.Contains(imageV2SmartModels, model) {
				return "parameter_invalid_value", "Smart Topology models are not available for Multi Image to 3D"
			}
			return "parameter_invalid_value", "ai_model must be one of " + strings.Join(allowed, ", ")
		}
	}
	resolution := stringOf(request, "geometry_resolution")
	newest := imageV2Newest
	if multi && resolution == "4k" {
		newest = []string{"latest", "meshy-7.5", "meshy-standard-latest"}
	}
	if (resolution == "2k" || resolution == "4k") && (imageV2IsSmart(request) || !slices.Contains(newest, effectiveAIModel(request))) {
		return "parameters_conflict", "geometry_resolution " + resolution + " needs ai_model " + strings.Join(newest, ", ") + ", not " + effectiveAIModel(request)
	}
	return "", ""
}

// effectiveAIModel is the ai_model as sent, "latest" when absent.
func effectiveAIModel(request map[string]any) string {
	if model := stringOf(request, "ai_model"); model != "" {
		return model
	}
	return "latest"
}

// imageV2TextureError judges texture_model and the options it supports (the
// page's option table: meshy-7 PBR, prompt and up to 8K; meshy-n1 a 2K base
// color from reference images only, no quad mesh; meshy-6-lite 2K with PBR and
// prompt).
func imageV2TextureError(request map[string]any, multi bool) (string, string) {
	// should_texture false: texture_model and every texture option are ignored.
	if request["should_texture"] == false {
		return "", ""
	}
	if has(request, "texture_model") {
		allowed := imageV2TextureModels
		if multi {
			allowed = []string{"meshy-7", "meshy-n1"}
		}
		if message := enumError(request, "texture_model", allowed); message != "" {
			return "parameter_invalid_value", message
		}
	}
	texture := stringOf(request, "texture_model")
	if texture == "" {
		return "parameter_missing", "texture_model is required for a textured task; send should_texture false for the mesh only"
	}
	prompts := 0
	for _, field := range []string{"texture_prompt", "texture_image_url", "texture_image_urls"} {
		if has(request, field) {
			prompts++
		}
	}
	if prompts > 1 {
		return "parameters_conflict", "send at most one of texture_prompt, texture_image_url and texture_image_urls"
	}
	resolution := stringOf(request, "texture_resolution")
	high := resolution == "4k" || resolution == "8k"
	if high && texture != "meshy-7" {
		return "parameters_conflict", "texture_resolution " + resolution + " needs texture_model meshy-7, not " + texture
	}
	if texture == "meshy-n1" {
		if request["enable_pbr"] == true {
			return "parameters_conflict", "enable_pbr cannot be true with texture_model meshy-n1"
		}
		if has(request, "texture_prompt") {
			return "parameters_conflict", "texture_prompt cannot be sent with texture_model meshy-n1"
		}
	}
	if model := imageV2Model(request); model == "meshy-t3-preview" && texture == "meshy-n1" && stringOf(request, "topology") != "triangle" {
		return "parameters_conflict", "texture_model meshy-n1 with meshy-t3-preview needs topology triangle"
	}
	return "", ""
}

// imageV2Remeshed reports a request whose mesh is remeshed: should_remesh true
// (a Smart Topology model ignores it) or a meshy-6-lite model that did not ask
// for false.
func imageV2Remeshed(request map[string]any) bool {
	if imageV2IsSmart(request) {
		return false
	}
	if request["should_remesh"] == true {
		return true
	}
	return stringOf(request, "ai_model") == "meshy-6-lite" && request["should_remesh"] != false
}

// imageV2RemeshError judges the remesh options and auto_polycount.
func imageV2RemeshError(request map[string]any, multi bool) (string, string) {
	if value, present := request["decimation_mode"]; present {
		mode, ok := integerOf(value)
		if !ok || mode < 1 || mode > 4 {
			return "parameter_out_of_range", "decimation_mode must be an integer from 1 to 4"
		}
	}
	model := stringOf(request, "ai_model")
	smart := imageV2IsSmart(request)
	if smart && stringOf(request, "topology") == "quad" && model != "meshy-t3-preview" {
		return "parameters_conflict", "Smart Topology output is triangle-only; topology quad is not supported with " + model
	}
	if stringOf(request, "texture_model") == "meshy-n1" && request["should_texture"] != false &&
		stringOf(request, "topology") == "quad" && imageV2Remeshed(request) {
		return "parameters_conflict", "topology quad is not supported with texture_model meshy-n1 on a remeshed model"
	}
	if request["auto_polycount"] == true {
		autoModel := model == "meshy-t2.5" || model == "meshy-smart-topology-latest" || model == "meshy-t3-preview"
		if !autoModel || has(request, "target_polycount") {
			return "parameters_conflict", "auto_polycount needs ai_model meshy-t2.5 (or its alias) or meshy-t3-preview and no target_polycount"
		}
	}
	if value, present := request["target_polycount"]; present {
		count, ok := integerOf(value)
		if !ok {
			return "parameter_invalid_type", "target_polycount must be an integer"
		}
		floor, ceiling := int64(targetFloor), int64(standardTargetCeiling)
		checked := imageV2Remeshed(request)
		switch {
		case model == "meshy-t3-preview":
			checked = true
			ceiling = 30000
			if stringOf(request, "topology") == "quad" {
				ceiling = 15000
			}
		case smart:
			checked = true
			ceiling = smartTopologyCeilings[imageV2Model(request)]
		}
		if checked && (count < floor || count > ceiling) {
			return "parameter_out_of_range", "target_polycount must be between " + strconv.FormatInt(floor, 10) + " and " + strconv.FormatInt(ceiling, 10)
		}
	}
	return "", ""
}

// imageV2LowPolyError judges the low-poly options (validated only; the model
// itself is not produced).
func imageV2LowPolyError(request map[string]any) (string, string) {
	adding := request["add_low_poly"] == true
	if adding {
		if model := stringOf(request, "ai_model"); model != "" && model != "meshy-7.5" && model != "latest" && model != "meshy-standard-latest" {
			return "parameters_conflict", "add_low_poly requires ai_model \"meshy-7.5\""
		}
		if request["should_texture"] != false {
			if texture := stringOf(request, "texture_model"); texture != "" && texture != "meshy-7" {
				return "parameters_conflict", "add_low_poly needs texture_model meshy-7 for a textured request"
			}
		}
	}
	if has(request, "low_poly_detail") {
		if message := enumError(request, "low_poly_detail", []string{"high", "low"}); message != "" {
			return "parameter_invalid_value", message
		}
		if !adding {
			return "parameters_conflict", "low_poly_detail needs add_low_poly true"
		}
	}
	if value, present := request["low_poly_target_formats"]; present {
		list, ok := value.([]any)
		if !ok {
			return "parameter_invalid_type", "low_poly_target_formats must be an array"
		}
		for _, item := range list {
			if text, ok := item.(string); !ok || !slices.Contains([]string{"glb", "fbx", "usdz"}, text) {
				return "parameter_invalid_value", "low_poly_target_formats must only list glb, fbx, usdz"
			}
		}
		if len(list) > 0 && !adding {
			return "parameters_conflict", "low_poly_target_formats needs add_low_poly true"
		}
	}
	return "", ""
}

// ImageTo3DV2OutputExtra is the part of a successful Image to 3D output that
// depends on the request: target_polycount is present for a Smart Topology
// task only (the page's output table).
func ImageTo3DV2OutputExtra(request map[string]any) map[string]any {
	if !imageV2IsSmart(request) {
		return nil
	}
	count, ok := integerOf(request["target_polycount"])
	if !ok {
		count = 15000
		if stringOf(request, "ai_model") == "meshy-t2" {
			count = 4000
		}
	}
	return map[string]any{"target_polycount": count}
}
