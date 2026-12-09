package core

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// The v2 Retexture, Remesh, Resize, Convert and UV Unwrap creates (OpenAPI v2
// document https://docs.meshy.ai/api/v2/openapi.yaml, schemas RetextureRequest,
// RemeshRequest, ResizeRequest, ConvertRequest and UVUnwrapRequest, and the
// pages https://docs.meshy.ai/api/v2/{retexture,remesh,resize,convert,uv-unwrap},
// read 2026-12-09, #944). Nothing here was observed from the real service
// (constructed): no real v2 request of any of the five was run, so every rule is
// the document's text and every refusal text is ours. The refusals carry the v2
// error body {type, code, message, doc_url} with documented codes.
//
// What changed from the v1 pages the fake still serves (validate.go):
//
//   - one task route: the task is read on /tasks/{id}, results are under output;
//   - Retexture: texture_model (meshy-7, meshy-n1, meshy-6-lite) is required and
//     replaces ai_model; texture_prompt and texture_image_url replace
//     text_style_prompt and image_style_url, uv_mode replaces enable_original_uv,
//     hd_texture is gone (texture_resolution 4k says the same); exactly one of
//     texture_prompt, texture_image_url and multiview_image_urls is required;
//   - Remesh: resize_height, resize_longest_side, origin_at, auto_size and
//     convert_format_only are removed and answer 400 parameter_unknown even as null
//     or false; the size moves to Resize and the format-only run to Convert;
//   - Resize: auto_size false is the same as omitting it, and origin_at alone moves
//     the origin only; a request with neither a size nor origin_at is a 400;
//   - a field an endpoint does not define is a 400 parameter_unknown (v1 ignored
//     or refused it case by case);
//   - input_task_id and model_url are exclusive, a data URI holds GLB or glTF.
//
// Not modelled: the size limits of the files (400 MB from a URL, 100 MB as a data
// URI, 10,000,000 faces over 100 MB, binary FBX, Draco), meshy-n1's 7,999,999
// faces, whether a v1 task is an accepted input_task_id, the bas-relief 403, the
// task failure model_insufficient_uv of uv_mode preserve, and the price of a
// blend export (the Pricing page was not re-read; the v1 table is used).
//
// The source-task refusals (#1017) read only the direct source, as the pages do:
// SourceTask carries whether that task's mesh is quad (a quad Remesh, a remeshed
// quad generation, a T3 Preview model that is not triangle, and a Retexture,
// Resize or Convert of one, which keep the quads) and whether it was made with
// Meshy T3 Preview. A quad Remesh two links up is not a refusal on its own: the
// Remesh of a Retexture of it is, because that Retexture kept its quads.

// processingV2Fields are the request fields each v2 endpoint defines.
var processingV2Fields = map[string][]string{
	"retexture": {
		"input_task_id", "model_url", "texture_prompt", "texture_image_url", "multiview_image_urls", "texture_model",
		"uv_mode", "enable_pbr", "texture_resolution", "remove_lighting", "target_formats", "thumbnail_resolution",
	},
	"remesh": {
		"input_task_id", "model_url", "topology", "target_polycount", "decimation_mode", "target_formats", "thumbnail_resolution",
	},
	"resize":    {"input_task_id", "model_url", "resize_height", "resize_longest_side", "auto_size", "origin_at"},
	"convert":   {"input_task_id", "model_url", "target_formats"},
	"uv-unwrap": {"input_task_id", "model_url"},
}

var processingV2Names = map[string]string{
	"retexture": "Retexture", "remesh": "Remesh", "resize": "Resize", "convert": "Convert", "uv-unwrap": "UV Unwrap",
}

// v1 fields that moved or went away, with the field to send instead.
var processingV2Moved = map[string]map[string]string{
	"retexture": {
		"ai_model":           "send texture_model (meshy-7, meshy-n1 or meshy-6-lite)",
		"text_style_prompt":  "send texture_prompt",
		"image_style_url":    "send texture_image_url",
		"enable_original_uv": "send uv_mode (auto, preserve or regenerate)",
		"hd_texture":         `send "texture_resolution": "4k"`,
	},
}

var (
	// retextureV2Formats and convertV2Formats are the target_formats enums of the
	// RetextureRequest (six formats) and of the Remesh and Convert requests (seven,
	// blend included).
	retextureV2Formats   = []string{"glb", "obj", "fbx", "stl", "usdz", "3mf"}
	convertV2Formats     = []string{"glb", "obj", "fbx", "stl", "usdz", "blend", "3mf"}
	retextureV2Models    = []string{"meshy-7", "meshy-n1", "meshy-6-lite"}
	retextureV2UVModes   = []string{"auto", "preserve", "regenerate"}
	processingV2Origins  = []string{"bottom", "center"}
	processingV2Previews = []int64{512, 1024}
)

// RetextureV2CodedError, RemeshV2CodedError, ResizeV2CodedError,
// ConvertV2CodedError and UVUnwrapV2CodedError are the create validations of the
// five v2 routes: the code and text of a refusal, or "" for a valid request.
func RetextureV2CodedError(request map[string]any) (string, string) {
	if code, message := processingV2Common(request, "retexture"); code != "" {
		return code, message
	}
	if has(request, "multiview_image_urls") || request["multiview_image_urls"] != nil {
		if message := listError(request, "multiview_image_urls", 1, 4); message != "" {
			return "parameter_out_of_range", message
		}
	}
	// texture_model is required: a request without it, or with another value, is a 400.
	if !has(request, "texture_model") {
		return "parameter_missing", "texture_model is required; send meshy-7, meshy-n1 or meshy-6-lite"
	}
	if message := enumError(request, "texture_model", retextureV2Models); message != "" {
		return "parameter_invalid_value", message
	}
	// Exactly one texture input; a prompt of only spaces counts as not sent.
	inputs := 0
	for _, field := range []string{"texture_prompt", "texture_image_url", "multiview_image_urls"} {
		if has(request, field) {
			inputs++
		}
	}
	switch {
	case inputs == 0:
		return "parameter_missing", "send exactly one of texture_prompt, texture_image_url and multiview_image_urls"
	case inputs > 1:
		return "parameters_conflict", "send exactly one of texture_prompt, texture_image_url and multiview_image_urls, not several"
	}
	if message := lengthError(request, "texture_prompt", maxPromptRunes); message != "" {
		return "parameter_out_of_range", message
	}
	// The style picture is an image: a data URI labelled as another type (a
	// model, say) is refused, as model_url refuses a picture (constructed).
	if uri, _ := request["texture_image_url"].(string); strings.HasPrefix(uri, "data:") && !strings.HasPrefix(uri, "data:image/") {
		return "parameter_invalid_value", "texture_image_url must be an image URL or an image data URI (data:image/png;base64,...)"
	}
	if message := ImageRequestError(request); message != "" {
		return "parameter_invalid_value", message
	}
	if message := boolError(request, "enable_pbr"); message != "" {
		return "parameter_invalid_type", message
	}
	if value, present := request["remove_lighting"]; present && value != nil {
		if _, ok := value.(bool); !ok {
			return "parameter_invalid_type", "remove_lighting must be a boolean or null"
		}
	}
	if value, present := request["texture_resolution"]; present && value != nil {
		if message := enumError(request, "texture_resolution", resolutions); message != "" {
			return "parameter_invalid_value", message
		}
	}
	if message := enumError(request, "uv_mode", retextureV2UVModes); message != "" {
		return "parameter_invalid_value", message
	}
	if message := processingV2FormatsError(request, retextureV2Formats); message != "" {
		return "parameter_invalid_value", message
	}
	if message := processingV2PreviewError(request); message != "" {
		return "parameter_invalid_value", message
	}
	texture := stringOf(request, "texture_model")
	resolution := stringOf(request, "texture_resolution")
	high := resolution == "4k" || resolution == "8k"
	if has(request, "multiview_image_urls") && texture == "meshy-6-lite" {
		return "parameters_conflict", "multiview_image_urls needs texture_model meshy-7 or meshy-n1, not meshy-6-lite"
	}
	switch texture {
	case "meshy-n1":
		if has(request, "texture_prompt") {
			return "parameters_conflict", "texture_prompt cannot be sent with texture_model meshy-n1; send images"
		}
		if request["enable_pbr"] == true {
			return "parameters_conflict", "enable_pbr cannot be true with texture_model meshy-n1"
		}
		if high {
			return "parameters_conflict", "texture_resolution " + resolution + " is not available with texture_model meshy-n1"
		}
	case "meshy-6-lite":
		if high {
			return "parameters_conflict", "texture_resolution " + resolution + " is not available with texture_model meshy-6-lite"
		}
	}
	return "", ""
}

// RetextureV2SourceError judges a Retexture against the task it textures: a Meshy
// T3 Preview quad mesh with meshy-n1 is a 400 input_task_unsupported.
func RetextureV2SourceError(request map[string]any, field string, source SourceTask) (string, string) {
	if field == "input_task_id" && stringOf(request, "texture_model") == "meshy-n1" && source.T3Preview && source.Quad {
		return "input_task_unsupported", "texture_model meshy-n1 cannot texture the quad mesh of a Meshy T3 Preview task"
	}
	return "", ""
}

func RemeshV2CodedError(request map[string]any) (string, string) {
	if code, message := processingV2Common(request, "remesh"); code != "" {
		return code, message
	}
	if message := enumError(request, "topology", []string{"triangle", "quad"}); message != "" {
		return "parameter_invalid_value", message
	}
	if value, present := request["target_polycount"]; present {
		count, ok := integerOf(value)
		if !ok {
			return "parameter_invalid_type", "target_polycount must be an integer"
		}
		if count < targetFloor || count > standardTargetCeiling {
			return "parameter_out_of_range", "target_polycount must be between " + strconv.Itoa(targetFloor) + " and " + strconv.Itoa(standardTargetCeiling)
		}
	}
	if value, present := request["decimation_mode"]; present {
		mode, ok := integerOf(value)
		if !ok || mode < 1 || mode > 4 {
			return "parameter_out_of_range", "decimation_mode must be an integer from 1 to 4"
		}
	}
	if message := processingV2FormatsError(request, convertV2Formats); message != "" {
		return "parameter_invalid_value", message
	}
	if message := processingV2PreviewError(request); message != "" {
		return "parameter_invalid_value", message
	}
	return "", ""
}

// RemeshV2SourceError judges a Remesh against the task it rebuilds, by the text
// of RemeshRequest.input_task_id and nothing wider: a task made with Meshy T3
// Preview (any topology) and a Retexture task that kept its quads are a 400
// input_task_unsupported. A Remesh of a quad Remesh, of a Retexture of a
// triangle mesh or of a Retexture of a model_url file is accepted (#1017).
func RemeshV2SourceError(_ map[string]any, field string, source SourceTask) (string, string) {
	if field != "input_task_id" {
		return "", ""
	}
	if source.T3Preview {
		return "input_task_unsupported", "a task made with Meshy T3 Preview cannot be remeshed"
	}
	if source.Type == "retexture" && source.Quad {
		return "input_task_unsupported", "a Retexture task that kept its quads cannot be remeshed"
	}
	return "", ""
}

func ResizeV2CodedError(request map[string]any) (string, string) {
	if code, message := processingV2Common(request, "resize"); code != "" {
		return code, message
	}
	sizes := 0
	for _, field := range []string{"resize_height", "resize_longest_side"} {
		value, present := request[field]
		if !present {
			continue
		}
		number, isNumber := value.(json.Number)
		size, err := number.Float64()
		if !isNumber || err != nil {
			return "parameter_invalid_type", field + " must be a number"
		}
		if size <= 0 {
			return "parameter_out_of_range", field + " must be greater than 0"
		}
		sizes++
	}
	if message := boolError(request, "auto_size"); message != "" {
		return "parameter_invalid_type", message
	}
	// "false is the same as omitting it".
	if request["auto_size"] == true {
		sizes++
	}
	if message := enumError(request, "origin_at", processingV2Origins); message != "" {
		return "parameter_invalid_value", message
	}
	switch {
	case sizes > 1:
		return "parameters_conflict", "send at most one of resize_height, resize_longest_side and auto_size"
	case sizes == 0 && !has(request, "origin_at"):
		return "parameter_missing", "send one of resize_height, resize_longest_side and auto_size, or origin_at alone"
	}
	return "", ""
}

func ConvertV2CodedError(request map[string]any) (string, string) {
	if code, message := processingV2Common(request, "convert"); code != "" {
		return code, message
	}
	// target_formats is required with at least one format.
	list, isList := request["target_formats"].([]any)
	if request["target_formats"] == nil || (isList && len(list) == 0) {
		return "parameter_missing", "target_formats is required; list at least one of " + strings.Join(convertV2Formats, ", ")
	}
	if message := processingV2FormatsError(request, convertV2Formats); message != "" {
		return "parameter_invalid_value", message
	}
	return "", ""
}

func UVUnwrapV2CodedError(request map[string]any) (string, string) {
	if code, message := processingV2Common(request, "uv-unwrap"); code != "" {
		return code, message
	}
	if modelURL, ok := request["model_url"].(string); ok && strings.TrimSpace(modelURL) != "" && !strings.HasPrefix(modelURL, "data:") {
		// "A public http(s) URL whose path ends in .glb"; any other format goes
		// through Convert to GLB first.
		parsed, err := url.Parse(modelURL)
		if err != nil || !strings.HasSuffix(strings.ToLower(parsed.Path), ".glb") {
			return "parameter_invalid_value", "model_url must be a GLB file (a URL whose path ends in .glb); run Convert to GLB first for another format"
		}
	}
	return "", ""
}

// UVUnwrapV2SourceError judges a UV Unwrap against the task it unwraps: the quad
// mesh of a Meshy T3 Preview task would be triangulated, so it is a 400.
func UVUnwrapV2SourceError(_ map[string]any, field string, source SourceTask) (string, string) {
	if field == "input_task_id" && source.T3Preview && source.Quad {
		return "input_task_unsupported", "UV Unwrap would triangulate the quad mesh of a Meshy T3 Preview task"
	}
	return "", ""
}

// processingV2Common is the part of every create the five requests share: the
// fields the endpoint defines, and exactly one of input_task_id and model_url.
func processingV2Common(request map[string]any, endpoint string) (string, string) {
	known := processingV2Fields[endpoint]
	names := make([]string, 0, len(request))
	for name := range request {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if slices.Contains(known, name) {
			continue
		}
		if endpoint == "remesh" && slices.Contains([]string{"resize_height", "resize_longest_side", "origin_at", "auto_size", "convert_format_only"}, name) {
			return "parameter_unknown", name + " is not supported on v2 remesh. Use /openapi/v2/convert or /openapi/v2/resize instead."
		}
		message := `Unknown parameter "` + name + `" for ` + processingV2Names[endpoint] + "."
		if hint := processingV2Moved[endpoint][name]; hint != "" {
			message += " " + hint + "."
		} else {
			message += " Remove it."
		}
		return "parameter_unknown", message
	}
	task, model := has(request, "input_task_id"), has(request, "model_url")
	switch {
	case task && model:
		return "parameters_conflict", "send input_task_id or model_url, not both"
	case !task && !model:
		return "parameter_missing", "either input_task_id or model_url is required"
	}
	if model {
		if message := processingV2ModelURLError(request); message != "" {
			return "parameter_invalid_value", message
		}
	}
	return "", ""
}

// processingV2ModelURLError checks a data URI model_url: the document says it
// must hold a GLB or glTF file in the form data:model/gltf-binary;base64,... and
// does not say whether the media type token is judged, so the fake takes the
// official token, the octet-stream Plinth sent before #944 and glTF's own, and
// refuses any other type (a picture, say) as not a model. A URL is not fetched.
func processingV2ModelURLError(request map[string]any) string {
	modelURL, _ := request["model_url"].(string)
	if !strings.HasPrefix(modelURL, "data:") {
		return ""
	}
	header, payload, found := strings.Cut(modelURL, ",")
	if !found || !strings.HasSuffix(header, ";base64") {
		return "model_url must be a base64 data URI (data:model/gltf-binary;base64,...)"
	}
	if _, err := base64.StdEncoding.DecodeString(payload); err != nil {
		return "model_url must be a base64 data URI (data:model/gltf-binary;base64,...)"
	}
	switch strings.TrimPrefix(strings.TrimSuffix(header, ";base64"), "data:") {
	case "model/gltf-binary", "model/gltf+json", "application/octet-stream":
		return ""
	}
	return "a model_url data URI must hold a GLB or glTF file (data:model/gltf-binary;base64,...)"
}

// processingV2FormatsError checks target_formats against an enum; a null or empty
// list is the default (["glb"]).
func processingV2FormatsError(request map[string]any, allowed []string) string {
	value, present := request["target_formats"]
	if !present || value == nil {
		return ""
	}
	list, ok := value.([]any)
	if !ok {
		return "target_formats must be an array"
	}
	for _, item := range list {
		if text, ok := item.(string); !ok || !slices.Contains(allowed, text) {
			return "target_formats must only list " + strings.Join(allowed, ", ")
		}
	}
	return ""
}

// processingV2PreviewError checks thumbnail_resolution: 512 or 1024.
func processingV2PreviewError(request map[string]any) string {
	value, present := request["thumbnail_resolution"]
	if !present {
		return ""
	}
	if size, ok := integerOf(value); ok && slices.Contains(processingV2Previews, size) {
		return ""
	}
	return "thumbnail_resolution must be 512 or 1024"
}

// MeshOutputV2Extra is the part of a Convert or Resize output that depends on the
// request: texture_urls lists the input task's texture maps and is empty for a
// model_url (MeshOutput, read 2026-12-09).
func MeshOutputV2Extra(request map[string]any) map[string]any {
	if has(request, "input_task_id") {
		return nil
	}
	return map[string]any{"texture_urls": []any{}}
}
