package core

import (
	"encoding/json"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
)

// The v2 Rigging, Animation and Text to Motion creates (OpenAPI v2 document
// https://docs.meshy.ai/api/v2/openapi.yaml, schemas RiggingRequest,
// AnimationRequest, TextToMotionRequest, RigOutput, AnimateOutput and
// TextToMotionOutput, and the pages https://docs.meshy.ai/api/v2/{rigging,
// animation,text-to-motion}.md and https://docs.meshy.ai/api/pricing.md, read
// 2026-12-09, #945). Nothing here was observed from the real service
// (constructed): no real v2 request of any of the three was run, so every rule
// is the document's text and every refusal text is ours. The refusals carry the
// v2 error body {type, code, message, doc_url} with documented codes.
//
// What changed from the v1 pages the fake still serves (openapi-v1/fake.go,
// validate.go):
//
//   - one task route: the task is read on /tasks/{id} and its results are under
//     output (types rig, animate and text-to-motion);
//   - Rigging: skeleton_template defaults to mixamo, v1's default was meshyrig;
//     texture_image_url is gone (a 400 parameter_unknown, "Send nothing"); the
//     files are in meters; a model with no humanoid fails the task with
//     model_not_riggable (v1 answered a 422 at create); an input_task_id that
//     does not exist is a 400 input_task_not_found, a source without a preview
//     image (Convert, or Resize without auto_size) a 404 input_task_unsupported,
//     and a source over 380,000 triangles a 400 at create (the v1 API accepted
//     it and failed the task, observed 2026-10-29);
//   - Animation: rig_task_id is a Rigging task; exactly one of action_id (0 to
//     32767), action_ids (1 to 10, no repeats) and motion_task_id; none is a 400
//     "action_id is required"; post_process fills the matching output field;
//   - Text to Motion: the request is the v1 request; the output holds motion_url,
//     motion_format (fbx for prime, bvh for swift), duration_ms and mode.
//
// Not modelled: the animation library (an action_id the library does not list is
// not refused; the rig_type check uses the ids of the v1 library of 2026-11-25),
// "This animation is no longer available" for some biped rigs, the 3-day
// expiry of a motion task's clip (404), the Video to Motion task as a
// motion_task_id, size limits of a model_url (400 MB from a URL, 100 MB as a
// data URI) and its triangle count, the 403 of a bas-relief input, the 422 of an
// input task whose model is not a valid GLB, and the moderation 403 of a Text to
// Motion prompt.

var motionV2Fields = map[string][]string{
	"rigging":        {"input_task_id", "model_url", "animation_type", "height_meters", "skeleton_template", "include_fingers"},
	"animations":     {"rig_task_id", "action_id", "action_ids", "motion_task_id", "post_process"},
	"text-to-motion": {"prompt", "duration", "mode"},
}

var motionV2Names = map[string]string{"rigging": "Rigging", "animations": "Animation", "text-to-motion": "Text to Motion"}

// RigSkeletonTemplates are the skeleton_template values of RiggingRequest;
// mixamo is the v2 default (v1's was meshyrig).
var RigSkeletonTemplates = []string{
	"meshyrig", "mixamo", "ue5_mannequin", "max_biped", "unity_humanoid", "maya_human_ik",
	"blender_rigify_basic_human", "cc5_hd_neutral_base", "daz_genesis9",
}

// maxActionID is the largest action_id of AnimationRequest.
const maxActionID = 32767

// RiggingSourceRefusals and AnimationSourceRefusals are the source problems the
// pages state with a code: Rigging answers 400 for an unknown or unfinished
// input_task_id (RiggingRequest.input_task_id); Animation answers 404 for an
// unknown rig, 400 input_task_not_ready for a rig that has not succeeded and 400
// input_task_unsupported for another task type (AnimationRequest.rig_task_id).
// The page gives no codes for motion_task_id, which is read like the rig.
var (
	RiggingSourceRefusals = map[string]SourceRefusals{"input_task_id": {
		NotFound: SourceRefusal{Status: 400, Code: "input_task_not_found"},
		NotReady: SourceRefusal{Status: 400, Code: "input_task_not_ready"},
	}}
	AnimationSourceRefusals = map[string]SourceRefusals{
		"rig_task_id": {
			NotFound:  SourceRefusal{Status: 404, Code: "input_task_not_found"},
			WrongType: SourceRefusal{Status: 400, Code: "input_task_unsupported"},
			NotReady:  SourceRefusal{Status: 400, Code: "input_task_not_ready"},
		},
		"motion_task_id": {
			NotFound:  SourceRefusal{Status: 404, Code: "input_task_not_found"},
			WrongType: SourceRefusal{Status: 400, Code: "input_task_unsupported"},
			NotReady:  SourceRefusal{Status: 400, Code: "input_task_not_ready"},
		},
	}
)

// motionV2Unknown is the parameter_unknown refusal of a field the endpoint does
// not define ("A create request with a top-level parameter the endpoint doesn't
// define ... returns 400 with code parameter_unknown", OpenAPI v2 description).
func motionV2Unknown(request map[string]any, endpoint string) (string, string) {
	names := make([]string, 0, len(request))
	for name := range request {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if slices.Contains(motionV2Fields[endpoint], name) {
			continue
		}
		message := `Unknown parameter "` + name + `" for ` + motionV2Names[endpoint] + "."
		if endpoint == "rigging" && name == "texture_image_url" {
			message += " It has no replacement on v2: send nothing, Meshy uses the textures of model_url or the input task."
		} else {
			message += " Remove it."
		}
		return "parameter_unknown", message
	}
	return "", ""
}

// RiggingV2CodedError is the create validation of POST /v2/rigging.
func RiggingV2CodedError(request map[string]any) (string, string) {
	if code, message := motionV2Unknown(request, "rigging"); code != "" {
		return code, message
	}
	task, model := has(request, "input_task_id"), has(request, "model_url")
	switch {
	case task && model:
		return "parameters_conflict", "send input_task_id or model_url, not both"
	case !task && !model:
		return "parameter_missing", "either input_task_id or model_url is required"
	}
	if model {
		if message := riggingV2ModelURLError(stringOf(request, "model_url")); message != "" {
			return "parameter_invalid_value", message
		}
	}
	if message := enumError(request, "animation_type", []string{"biped", "quadruped"}); message != "" {
		return "parameter_invalid_value", message
	}
	if value, present := request["height_meters"]; present && value != nil {
		number, isNumber := value.(json.Number)
		height, err := number.Float64()
		switch {
		case !isNumber || err != nil:
			return "parameter_invalid_type", "height_meters must be a number"
		case height < 0:
			return "parameter_out_of_range", "height_meters must not be negative"
		}
	}
	if has(request, "skeleton_template") {
		if message := enumError(request, "skeleton_template", RigSkeletonTemplates); message != "" {
			return "parameter_invalid_value", message
		}
	}
	if value, present := request["include_fingers"]; present && value != nil {
		if _, ok := value.(bool); !ok {
			return "parameter_invalid_type", "include_fingers must be a boolean"
		}
	}
	// "A quadruped rig takes no skeleton_template or include_fingers set to true
	// (each returns 400 parameters_conflict)".
	if stringOf(request, "animation_type") == "quadruped" {
		if has(request, "skeleton_template") {
			return "parameters_conflict", "skeleton_template works only with a biped rig"
		}
		if request["include_fingers"] == true {
			return "parameters_conflict", "include_fingers works only with a biped rig"
		}
	}
	return "", ""
}

// riggingV2ModelURLError checks model_url: "a public URL whose path ends in
// .glb, or a data URI of a GLB file". The document names no media type for the
// data URI of a Rigging, so only its form is checked.
func riggingV2ModelURLError(modelURL string) string {
	const wanted = "model_url must be a public URL whose path ends in .glb, or a base64 data URI of a GLB file"
	if strings.HasPrefix(modelURL, "data:") {
		if header, _, found := strings.Cut(modelURL, ","); !found || !strings.HasSuffix(header, ";base64") {
			return wanted
		}
		return ""
	}
	parsed, err := url.Parse(modelURL)
	if err != nil || strings.ToLower(path.Ext(parsed.Path)) != ".glb" {
		return wanted
	}
	return ""
}

// riggingFingersQuadV2 is the refusal of include_fingers for a quad-topology
// source model; the text is the one the v1 API gave (observed 2026-11-12, #294),
// the code is the page's (RiggingRequest and the Rigging page: "include_fingers:
// true with quad topology (code input_task_unsupported)").
const riggingFingersQuadV2 = "include_fingers is not available for a quad-topology model. Set include_fingers to false"

// RiggingV2SourceStatus judges a Rigging against the task it rigs, by the text
// of RiggingRequest.input_task_id: a task without a preview image, such as
// Convert, or Resize without auto_size, is a 404 input_task_unsupported; more
// than 380,000 triangles is a 400 (the code is constructed, the page names the
// limit in the message only); finger bones for a quad mesh are a 400
// input_task_unsupported.
func RiggingV2SourceStatus(request map[string]any, field string, source SourceTask) (int, string, string) {
	if field != "input_task_id" {
		return 0, "", ""
	}
	if source.Type == "convert" || (source.Type == "resize" && source.Request["auto_size"] != true) {
		return 404, "input_task_unsupported", "The input task has no preview image (a Convert task, or a Resize task without auto_size). Rig the task it came from, or send model_url."
	}
	if source.Faces > MaxRigFaces {
		return 400, "input_task_unsupported", "The model has " + strconv.Itoa(source.Faces) + " triangles, more than the 380,000 Rigging allows. Run Remesh with a target_polycount of 300000 or less (150000 or less with quad topology) first."
	}
	if request["include_fingers"] == true && source.Quad {
		return 400, "input_task_unsupported", riggingFingersQuadV2
	}
	return 0, "", ""
}

// AnimationV2CodedError is the create validation of POST /v2/animations:
// "Send rig_task_id and exactly one of action_id, action_ids or motion_task_id.
// Sending more than one returns 400; sending none returns 400 `action_id is
// required`" (AnimationRequest).
func AnimationV2CodedError(request map[string]any) (string, string) {
	if code, message := motionV2Unknown(request, "animations"); code != "" {
		return code, message
	}
	chosen := 0
	for _, field := range []string{"action_id", "action_ids", "motion_task_id"} {
		if has(request, field) {
			chosen++
		}
	}
	switch {
	case chosen > 1:
		return "parameters_conflict", "send exactly one of action_id, action_ids and motion_task_id"
	case chosen == 0:
		return "parameter_missing", "action_id is required"
	}
	if has(request, "action_id") {
		if code, message := actionIDV2Error("action_id", request["action_id"]); code != "" {
			return code, message
		}
	}
	if has(request, "action_ids") {
		list, ok := request["action_ids"].([]any)
		if !ok {
			return "parameter_invalid_type", "action_ids must be an array of integers"
		}
		if len(list) > 10 {
			return "parameter_out_of_range", "action_ids must hold 1 to 10 animations"
		}
		seen := map[string]bool{}
		for _, item := range list {
			if code, message := actionIDV2Error("action_ids", item); code != "" {
				return code, message
			}
			id := item.(json.Number).String()
			if seen[id] {
				return "parameter_invalid_value", "action_ids must not repeat an animation"
			}
			seen[id] = true
		}
	}
	if process, present := request["post_process"]; present && process != nil {
		object, ok := process.(map[string]any)
		if !ok {
			return "parameter_invalid_type", "post_process must be an object or null"
		}
		if message := enumError(object, "operation_type", []string{"change_fps", "fbx2usdz", "extract_armature"}); message != "" {
			return "parameter_invalid_value", "post_process." + message
		}
		// fps is 24, 25, 30 or 60 (default 30) and "The frame rate for change_fps".
		if value, present := object["fps"]; present && value != nil {
			number, isNumber := value.(json.Number)
			if !isNumber || !slices.Contains([]string{"24", "25", "30", "60"}, number.String()) {
				return "parameter_invalid_value", "post_process.fps must be one of 24, 25, 30, 60"
			}
		}
	}
	return "", ""
}

func actionIDV2Error(field string, value any) (string, string) {
	id, ok := integerOf(value)
	if !ok {
		return "parameter_invalid_type", field + " must hold integers"
	}
	if id < 0 || id > maxActionID {
		return "parameter_out_of_range", field + " must be between 0 and " + strconv.Itoa(maxActionID)
	}
	return "", ""
}

// AnimationV2SourceError judges an Animation against the rig it animates: "The
// animation's rig_type must match the rig; another returns 400" and "The rig
// must be a biped" for a motion_task_id. The codes are constructed (the page
// gives none); the rig's kind is the animation_type of its Rigging request.
func AnimationV2SourceError(request map[string]any, field string, source SourceTask) (string, string) {
	if field != "rig_task_id" {
		return "", ""
	}
	rigType := stringOf(source.Request, "animation_type")
	if rigType == "" {
		rigType = "biped"
	}
	if has(request, "motion_task_id") && rigType == "quadruped" {
		return "parameters_conflict", "motion_task_id needs a biped rig; the rig_task_id task is a quadruped rig"
	}
	if message := actionRigTypeError(request, rigType); message != "" {
		return "parameter_invalid_value", message
	}
	return "", ""
}

// TextToMotionV2CodedError is the create validation of POST /v2/text-to-motion
// (TextToMotionRequest): the messages of the three 400s are the document's.
func TextToMotionV2CodedError(request map[string]any) (string, string) {
	if code, message := motionV2Unknown(request, "text-to-motion"); code != "" {
		return code, message
	}
	prompt, present := request["prompt"]
	text, isText := prompt.(string)
	switch {
	case !present || prompt == nil:
		return "parameter_missing", "prompt is required"
	case !isText:
		return "parameter_invalid_type", "prompt must be a string"
	case strings.TrimSpace(text) == "":
		return "parameter_invalid_value", "prompt must not be empty"
	}
	if message := lengthError(request, "prompt", 400); message != "" {
		return "parameter_out_of_range", message
	}
	duration, present := request["duration"]
	if !present || duration == nil {
		return "parameter_missing", "duration is required"
	}
	const durationText = "duration must be between 2 and 10 seconds in 0.5 second steps"
	number, isNumber := duration.(json.Number)
	seconds, err := number.Float64()
	if !isNumber || err != nil {
		return "parameter_invalid_type", durationText
	}
	if seconds < 2 || seconds > 10 || seconds*2 != float64(int64(seconds*2)) {
		return "parameter_out_of_range", durationText
	}
	if has(request, "mode") {
		if message := enumError(request, "mode", []string{"prime", "swift"}); message != "" {
			return "parameter_invalid_value", message
		}
	}
	return "", ""
}

// shapeResultOutput fits the success body a v2 rig, animate or text-to-motion
// task is templated from (the v1 capture) to what the request asked for: an
// Animation's post_process makes the matching file (processed_usdz_url,
// processed_armature_fbx_url or processed_animation_fps_fbx_url, null
// otherwise), and a Text to Motion reports the requested duration and mode, with
// a BVH clip for swift (AnimateOutput and TextToMotionOutput, read 2026-12-09).
func (e *engine) shapeResultOutput(t *task, body map[string]any) {
	result, _ := body["result"].(map[string]any)
	if result == nil {
		return
	}
	switch t.typ {
	case "animate":
		process, _ := t.request["post_process"].(map[string]any)
		file := map[string]string{
			"change_fps":       "processed_animation_fps_fbx_url",
			"fbx2usdz":         "processed_usdz_url",
			"extract_armature": "processed_armature_fbx_url",
		}[stringOf(process, "operation_type")]
		for _, key := range []string{"processed_animation_fps_fbx_url", "processed_usdz_url", "processed_armature_fbx_url"} {
			result[key] = ""
		}
		if file != "" {
			extension := ".fbx"
			if file == "processed_usdz_url" {
				extension = ".usdz"
			}
			result[file] = "https://example.test/processed" + extension
		}
	case "text-to-motion":
		mode := stringOf(t.request, "mode")
		if mode == "" {
			mode = "prime"
		}
		format, extension := "fbx", ".fbx"
		if mode == "swift" {
			format, extension = "bvh", ".bvh"
		}
		result["mode"], result["motion_format"], result["motion_url"] = mode, format, "https://example.test/motion"+extension
		if number, ok := t.request["duration"].(json.Number); ok {
			if seconds, err := number.Float64(); err == nil {
				result["duration_ms"] = json.Number(strconv.FormatInt(int64(seconds*1000), 10))
			}
		}
	}
}
