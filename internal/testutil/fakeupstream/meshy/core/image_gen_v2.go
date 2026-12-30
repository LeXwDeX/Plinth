package core

import (
	"slices"
	"strings"
)

// The v2 Text to Image and Image to Image creates (https://docs.meshy.ai/api/v2/
// text-to-image and /image-to-image, with the OpenAPI v2 TextToImageRequest and
// ImageToImageRequest schemas, read 2026-12-09, #947; nano-banana-3 read
// 2026-12-30, #1471). Nothing here was observed
// from the real service (constructed): no real v2 request of either endpoint
// was run, so every rule is the page's text and every refusal text is ours
// unless it is quoted. The refusals carry the v2 error body {type, code,
// message, doc_url}.
//
// What changed from the v1 pages the v1 fake still serves (TextToImageRequestError):
//
//   - ai_model and prompt are required (parameter_missing);
//   - remove_background is removed: a request that names it is a 400
//     parameter_unknown ("A request with remove_background returns 400"), and
//     background (transparent, the default, or opaque) takes its place, so a
//     request that says nothing about the background gets it removed;
//   - generate_multi_view true makes every view transparent: aspect_ratio cannot
//     be sent with it (the page's text "aspect_ratio cannot be set when
//     generate_multi_view is true") and background opaque cannot either ("background
//     cannot be opaque when generate_multi_view is true"), both parameters_conflict
//     (the page names the 400 and the text; the code is ours);
//   - 3:2 and 2:3 are for the GPT Image models only (a nano-banana model answers
//     400, parameters_conflict is our code);
//   - image-to-image takes 1 to 5 reference_image_urls or an input_task_id of a
//     succeeded text-to-image or image-to-image task, which wins; pose_mode is a
//     text-to-image field only, so image-to-image answers parameter_unknown for it.
//
// The account is on Pro unless the plan-too-low scenario is injected: then what
// the page says needs Pro answers 402 plan_upgrade_required (ImageGenV2NeedsPro).
//
// Not modelled: the free plan, which refuses most creates, the moderation refusals, the retention window of input_task_id
// (input_task_expired), and a failed background removal (the task still
// succeeds with the original image).

var (
	textToImageV2Fields  = []string{"ai_model", "prompt", "aspect_ratio", "background", "generate_multi_view", "pose_mode"}
	imageToImageV2Fields = []string{"ai_model", "prompt", "aspect_ratio", "background", "generate_multi_view", "reference_image_urls", "input_task_id"}
)

// ImageGenV2CodedError is the create validation of the v2 Text to Image (edit
// false) and Image to Image (edit true) routes: the code and text of a refusal,
// or "" for a valid request.
func ImageGenV2CodedError(request map[string]any, edit bool) (string, string) {
	known, name := textToImageV2Fields, "Text to Image"
	if edit {
		known, name = imageToImageV2Fields, "Image to Image"
	}
	for field := range request {
		if field == "remove_background" {
			return "parameter_unknown", "remove_background was removed in v2; send background transparent or opaque"
		}
		if !slices.Contains(known, field) {
			return "parameter_unknown", "Unknown parameter \"" + field + "\" for " + name + ". Remove it."
		}
	}
	for _, field := range []string{"ai_model", "prompt"} {
		value, present := request[field]
		if !present || value == nil {
			return "parameter_missing", field + " is required"
		}
		if _, ok := value.(string); !ok {
			return "parameter_invalid_type", field + " must be a string"
		}
	}
	if message := enumError(request, "ai_model", imageModels); message != "" {
		return "parameter_invalid_value", message
	}
	if strings.TrimSpace(stringOf(request, "prompt")) == "" {
		return "parameter_invalid_value", "prompt must not be empty or only whitespace"
	}
	if value, present := request["generate_multi_view"]; present && value != nil {
		if _, ok := value.(bool); !ok {
			return "parameter_invalid_type", "generate_multi_view must be a boolean"
		}
	}
	for _, field := range []string{"aspect_ratio", "background", "pose_mode"} {
		if value, present := request[field]; present {
			if _, ok := value.(string); !ok {
				return "parameter_invalid_type", field + " must be a string"
			}
		}
	}
	for _, check := range []string{
		enumError(request, "aspect_ratio", aspectRatios),
		enumError(request, "background", []string{"transparent", "opaque"}),
		enumError(request, "pose_mode", []string{"a-pose", "t-pose"}),
	} {
		if check != "" {
			return "parameter_invalid_value", check
		}
	}
	multiView := request["generate_multi_view"] == true
	if multiView && has(request, "aspect_ratio") {
		return "parameters_conflict", "aspect_ratio cannot be set when generate_multi_view is true"
	}
	if multiView && stringOf(request, "background") == "opaque" {
		return "parameters_conflict", "background cannot be opaque when generate_multi_view is true"
	}
	if ratio := stringOf(request, "aspect_ratio"); (ratio == "3:2" || ratio == "2:3") && isNanoBanana(stringOf(request, "ai_model")) {
		return "parameters_conflict", "aspect_ratio " + ratio + " is for the GPT Image models only, not " + stringOf(request, "ai_model")
	}
	if !edit {
		return "", ""
	}
	// The picture source: input_task_id wins when both are sent, and then the
	// reference pictures are not read. A source of the wrong JSON type is a
	// type error, not a range error, and is never taken as a usable source.
	if value, present := request["input_task_id"]; present && value != nil {
		if _, ok := value.(string); !ok {
			return "parameter_invalid_type", "input_task_id must be a string"
		}
	}
	if value, present := request["reference_image_urls"]; present && value != nil {
		if _, ok := value.([]any); !ok {
			return "parameter_invalid_type", "reference_image_urls must be an array"
		}
	}
	if list, ok := request["reference_image_urls"].([]any); ok && len(list) == 0 {
		return "parameter_out_of_range", "reference_image_urls must hold 1 to 5 items"
	}
	if !has(request, "reference_image_urls") && !has(request, "input_task_id") {
		return "parameter_missing", "Either reference_image_urls or input_task_id must be provided"
	}
	if has(request, "input_task_id") {
		return "", ""
	}
	if message := listError(request, "reference_image_urls", 1, 5); message != "" {
		return "parameter_out_of_range", message
	}
	if message := ImageRequestError(request); message != "" {
		return "input_file_invalid", message
	}
	return "", ""
}

// ImageGenV2NeedsPro reports whether the Text to Image page (read 2026-12-22)
// says a request needs a Pro plan: nano-banana-pro, or pose_mode with
// nano-banana. The page names no plan for the other models with a pose
// (nano-banana-2 among them), so they are not refused here (#1194), and the
// Changelog says nano-banana-3 needs no Pro plan (2026-12-17, #1471).
func ImageGenV2NeedsPro(request map[string]any) bool {
	model := stringOf(request, "ai_model")
	return model == "nano-banana-pro" || model == "nano-banana" && has(request, "pose_mode")
}
