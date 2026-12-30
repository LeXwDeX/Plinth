package meshyopenapiv2

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

//go:embed testdata/meshy-openapi-v2*.candidate.json
var sampleFS embed.FS

// sampleFiles are the committed candidates; the glob keeps a re-capture in. The
// engine templates from the newest sample of each key.
var sampleFiles = func() []string {
	names, err := fs.Glob(sampleFS, "testdata/meshy-openapi-v2*.candidate.json")
	if err != nil || len(names) == 0 {
		panic("meshy/openapi-v2: no committed samples")
	}
	return names
}()

// Prefix is where this version is mounted. The Meshy adapter appends
// openapi/v2/<endpoint> to meshy_base_url, so a stack points meshy_base_url at
// <fake>/meshy.
const Prefix = "/meshy/openapi/v2"

// samplePrefix is the path prefix the official API uses; the committed samples
// record it.
const samplePrefix = "/openapi/v2"

const (
	docsRoot = "https://docs.meshy.ai/en/api/"
	// captured is the date the real samples were taken from the official API.
	captured = "2026-10-29"
	// docsChecked is the date the constructed fault answers were checked
	// against the official documentation.
	docsChecked = "2026-11-08"
	// docsRootV2 and v2Checked are the v2 documentation root and the date the
	// one-call request and the unified task route were read (#835).
	docsRootV2 = "https://docs.meshy.ai/api/v2/"
	v2Checked  = "2026-12-04"
	// imageV2Checked is the date the v2 Image to 3D and Multi Image to 3D pages
	// were read (#943).
	imageV2Checked = "2026-12-09"
	// processingV2Checked is the date the v2 Retexture, Remesh, Resize, Convert
	// and UV Unwrap pages and OpenAPI schemas were read (#944).
	processingV2Checked = "2026-12-09"
	// imageGenV2Checked is the date the v2 Text to Image and Image to Image pages
	// and OpenAPI schemas were read (#947); on this date the two pages were
	// read again for nano-banana-3 (#1471).
	imageGenV2Checked = "2026-12-30"
	// motionV2Checked is the date the v2 Rigging, Animation and Text to Motion
	// pages and OpenAPI schemas were read (#945).
	motionV2Checked = "2026-12-09"
	// printV2Checked is the date the v2 Analyze Printability, Repair Printability
	// and Multi-Color Print pages, the OpenAPI schemas and the Pricing page were
	// read (#946).
	printV2Checked = "2026-12-09"
)

// textTo3D is the route of this version. Without mode it makes the textured
// model in one call (type text-to-3d, the template of the textured refine);
// with mode the legacy two-step flow stays: preview, a mesh-only task, then
// refine. The OBJ MTL and texture_urls follow whether the task is textured.
var textTo3D = core.Kind{
	Path: "/text-to-3d", Type: "text-to-3d-preview", Real: true,
	TypeOf: func(request map[string]any) string {
		switch mode, _ := request["mode"].(string); mode {
		case "refine":
			return "text-to-3d-refine"
		case "preview":
			return "text-to-3d-preview"
		}
		return "text-to-3d"
	},
	TemplateOf: func(request map[string]any) string {
		if mode, _ := request["mode"].(string); mode == "preview" || (mode == "" && request["should_texture"] == false) {
			return "text-to-3d-preview"
		}
		return "text-to-3d-refine"
	},
	Sources: []string{"preview_task_id"},
	// A refine takes a succeeded preview of this account, and every other
	// answer is a 400 ("invalid, not yours, or not ready").
	SourceTypes:          map[string][]string{"preview_task_id": {"text-to-3d-preview"}},
	SourceNotFoundStatus: http.StatusBadRequest,
	Textured: func(request map[string]any) bool {
		mode, _ := request["mode"].(string)
		return mode == "refine" || (mode == "" && request["should_texture"] != false)
	},
	// The one-call fields and codes (core/generation.go), then the remesh
	// options of the preview and the stage-specific fields of the two-step
	// flow, as the Text to 3D page documents them.
	ValidateCoded: core.TextTo3DV2CodedError,
	Validate:      core.TextTo3DV2Error,
	// A preview repeats a 2k or 4k geometry_resolution (2026-11-20, 2026-11-22);
	// a refine sends none, so its object keeps the template's (none).
	EchoResolution: true,
	// The task object of the unified route (GET and DELETE /tasks/{id}).
	OutputKeys: []string{"model_urls", "thumbnail_url", "alpha_thumbnail_url", "texture_urls", "seed"},
}

// v1SamplesName is the name the v1 fake registers its committed samples under
// (meshy/openapi-v1 SamplesName); v2 cannot import that package.
const v1SamplesName = "meshy-openapi-v1"

// imageSources are the task types an Image to 3D or Multi Image to 3D
// input_task_id may name: a succeeded Text to Image or Image to Image task (the
// v2 pages, read 2026-12-09; "Unknown or non-matching ID returns 404").
var imageSources = map[string][]string{"input_task_id": {"text-to-image", "image-to-image"}}

// imageOutputKeys are the keys of the Image to 3D output of the v2 pages:
// model_urls, thumbnail_url, thumbnail_urls (null unless multi_view_thumbnails)
// and texture_urls; a Smart Topology task adds target_polycount (OutputExtra).
var imageOutputKeys = []string{"model_urls", "thumbnail_url", "thumbnail_urls", "texture_urls"}

// imageTo3D and multiImageTo3D are the v2 image generation routes (#943). The
// task is read and deleted on /tasks/{id} only, errors carry the v2 body, and
// with no committed v2 capture the poll bodies are templated from the v1
// captures of the same types (Config.TemplateSamples).
var imageTo3D = core.Kind{
	Path: "/image-to-3d", Type: "image-to-3d", Sources: []string{"input_task_id"}, SourceTypes: imageSources,
	Textured:       func(request map[string]any) bool { return request["should_texture"] != false },
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: imageOutputKeys, OutputExtra: core.ImageTo3DV2OutputExtra,
	ValidateCoded: func(request map[string]any) (string, string) { return core.ImageTo3DV2CodedError(request, false) },
}

var multiImageTo3D = core.Kind{
	Path: "/multi-image-to-3d", Type: "multi-image-to-3d", Sources: []string{"input_task_id"}, SourceTypes: imageSources,
	Textured:       func(request map[string]any) bool { return request["should_texture"] != false },
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: imageOutputKeys, RecordImages: "image_urls",
	ValidateCoded: func(request map[string]any) (string, string) { return core.ImageTo3DV2CodedError(request, true) },
}

// The v2 processing routes (#944). Like the image routes they are read and
// deleted on /tasks/{id} only and answer the v2 error body; their poll bodies
// are templated from the v1 captures of the same types. The output keys follow
// the page schemas: Retexture and Remesh deliver Model3DOutput (model_urls,
// thumbnail_url, texture_urls), Convert and Resize MeshOutput (no thumbnail) and
// UV Unwrap ModelWithThumbnailOutput (no texture_urls).
var (
	modelOutputKeys     = []string{"model_urls", "thumbnail_url", "texture_urls"}
	meshOutputKeys      = []string{"model_urls", "texture_urls"}
	thumbnailOutputKeys = []string{"model_urls", "thumbnail_url"}
	processingSources   = []string{"input_task_id"}
)

var retexture = core.Kind{
	Path: "/retexture", Type: "retexture", Sources: processingSources, Textured: func(map[string]any) bool { return true },
	Need:           [][]string{{"input_task_id", "model_url"}},
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: modelOutputKeys,
	ValidateCoded: core.RetextureV2CodedError, ValidateSourceCoded: core.RetextureV2SourceError,
}

var remesh = core.Kind{
	Path: "/remesh", Type: "remesh", Sources: processingSources, Need: [][]string{{"input_task_id", "model_url"}},
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: modelOutputKeys,
	ValidateCoded: core.RemeshV2CodedError, ValidateSourceCoded: core.RemeshV2SourceError,
}

var resize = core.Kind{
	Path: "/resize", Type: "resize", Sources: processingSources, Need: [][]string{{"input_task_id", "model_url"}},
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: meshOutputKeys, OutputExtra: core.MeshOutputV2Extra,
	ValidateCoded: core.ResizeV2CodedError,
}

var convert = core.Kind{
	Path: "/convert", Type: "convert", Sources: processingSources, Need: [][]string{{"input_task_id", "model_url"}},
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: meshOutputKeys, OutputExtra: core.MeshOutputV2Extra,
	ValidateCoded: core.ConvertV2CodedError,
}

var uvUnwrap = core.Kind{
	Path: "/uv-unwrap", Type: "uv-unwrap", Sources: processingSources, Need: [][]string{{"input_task_id", "model_url"}},
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: thumbnailOutputKeys,
	ValidateCoded: core.UVUnwrapV2CodedError, ValidateSourceCoded: core.UVUnwrapV2SourceError,
}

// The v2 picture routes (#947). Like the other v2 routes they are read and deleted
// on /tasks/{id} only and answer the v2 error body; the poll bodies are templated
// from the v1 captures of the same types, and the output holds image_urls.
var imageOutputURLs = []string{"image_urls"}

var textToImage = core.Kind{
	Path: "/text-to-image", Type: "text-to-image", TasksRouteOnly: true, CodedErrors: true, OutputKeys: imageOutputURLs,
	ValidateCoded:   func(request map[string]any) (string, string) { return core.ImageGenV2CodedError(request, false) },
	NeedsHigherPlan: core.ImageGenV2NeedsPro,
}

// The Image to Image input_task_id answers 404 input_task_not_found for an unknown
// task and 400 for another task type or a task that has not succeeded (the page).
var imageToImage = core.Kind{
	Path: "/image-to-image", Type: "image-to-image", Sources: []string{"input_task_id"}, SourceTypes: imageSources,
	InputTaskCodes: true, TasksRouteOnly: true, CodedErrors: true, OutputKeys: imageOutputURLs,
	ValidateCoded:   func(request map[string]any) (string, string) { return core.ImageGenV2CodedError(request, true) },
	NeedsHigherPlan: core.ImageGenV2NeedsPro,
}

// The v2 Rigging, Animation and Text to Motion routes (#945). Read and deleted on
// /tasks/{id} only, with the v2 error body; their output is the object the v1 poll
// body keeps under result, templated from the v1 captures of the same types
// (core.Kind.ResultOutput, "result" is only the marker OutputKeys needs).
var (
	resultOutputKeys = []string{"result"}
)

var rigging = core.Kind{
	Path: "/rigging", Type: "rig", Sources: processingSources, Need: [][]string{{"input_task_id", "model_url"}}, Fidelity: "skeleton",
	TasksRouteOnly: true, CodedErrors: true, ResultOutput: true, OutputKeys: resultOutputKeys,
	ValidateCoded: core.RiggingV2CodedError, ValidateSourceStatus: core.RiggingV2SourceStatus, SourceRefusals: core.RiggingSourceRefusals,
}

var animations = core.Kind{
	Path: "/animations", Type: "animate", Sources: []string{"rig_task_id", "motion_task_id"}, Need: [][]string{{"rig_task_id"}}, Fidelity: "animation",
	SourceTypes:    map[string][]string{"rig_task_id": {"rig"}, "motion_task_id": {"text-to-motion"}},
	TasksRouteOnly: true, CodedErrors: true, ResultOutput: true, OutputKeys: resultOutputKeys,
	ValidateCoded: core.AnimationV2CodedError, ValidateSourceCoded: core.AnimationV2SourceError, SourceRefusals: core.AnimationSourceRefusals,
}

var textToMotion = core.Kind{
	Path: "/text-to-motion", Type: "text-to-motion", Fidelity: "animation",
	TasksRouteOnly: true, CodedErrors: true, ResultOutput: true, OutputKeys: resultOutputKeys,
	ValidateCoded: core.TextToMotionV2CodedError,
}

// The v2 print routes (#946). Like the processing routes they are read and
// deleted on /tasks/{id} only and answer the v2 error body. The analysis and the
// multi-color print template their poll bodies from the real v1 captures of the
// same types; the repair has no capture of its own on any version and takes the
// UV Unwrap body (a model and its thumbnail) for its output. The output keys
// follow the page schemas: PrintAnalyzeOutput has the verdict only (no files),
// ModelOnlyOutput of the multi-color print holds model_urls (3mf) and no
// thumbnail, PrintRepairOutput model_urls, thumbnail_url and print_repair_report.
var printAnalyze = core.Kind{
	Path: "/print/analyze", Type: "print-analyze", Sources: processingSources, Need: [][]string{{"input_task_id", "model_url"}},
	SourceTypes:    map[string][]string{"input_task_id": core.PrintAnalyzeV2Sources},
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: []string{"printability"},
	ValidateCoded: core.PrintAnalyzeV2CodedError, PatchTask: core.PatchPrintAnalyzeV2,
}

var printRepair = core.Kind{
	Path: "/print/repair", Type: "print-repair", Sources: processingSources, Need: [][]string{{"input_task_id", "model_url"}},
	TypeOf:         func(map[string]any) string { return "print-repair" },
	TemplateOf:     func(map[string]any) string { return "uv-unwrap" },
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: []string{"model_urls", "thumbnail_url", "print_repair_report"},
	ValidateCoded: core.PrintRepairV2CodedError, ValidateSourceCoded: core.PrintRepairV2SourceError,
	PatchTask: core.PatchPrintRepairV2, TaskFields: core.PrintRepairV2TaskFields,
}

var printMultiColor = core.Kind{
	Path: "/print/multi-color", Type: "print-multi-color", Sources: processingSources, Need: [][]string{{"input_task_id", "model_url"}},
	TasksRouteOnly: true, CodedErrors: true, OutputKeys: []string{"model_urls"},
	ValidateCoded: core.PrintMultiColorV2CodedError,
}

var endpoints = []fakeupstream.Endpoint{
	{Method: "POST", Path: "/text-to-3d", Evidence: fakeupstream.EvidenceReal, Sample: "POST /openapi/v2/text-to-3d",
		DocURL: docsRoot + "text-to-3d", CheckedAt: captured,
		Note: "the create is checked as the page read on 2026-11-24 documents it (#542): a preview needs a prompt of at most 800 characters, a refine a preview_task_id that names a succeeded preview of the account (anything else is a 400, not a 404), geometry_resolution 2k needs meshy-7.5, meshy-7.1, latest or meshy-7 and 4k needs meshy-7.5, meshy-7.1 or latest, and the model, mode and format enums are enforced; a refine carries no ai_model (the Adapter sends none) yet any model name passes, since the real refine of 2026-11-20 sent meshy-7.1 and was accepted; consumed_credits follows the Pricing page (a preview 20 or 5, plus 5 for 2k or 4k geometry; a refine 10, or 15 at 8k) and the real prices of 2026-11-20, 2026-11-22 and 2026-11-24 (t2.5 preview 5, its 2k refine 10) are asserted; the refine texture conflicts of the page read on 2026-11-25 (#579) answer 400 when the refine names an ai_model: texture_resolution 4k or 8k (or hd_texture true) outside meshy-6, meshy-7, latest and meshy-7.1 (accepted as observed, not tightened), enable_pbr true, a texture_prompt or remove_lighting true with meshy-n1, and remove_lighting with meshy-6-lite; the refusal texts are constructed. preview and refine are one route; the task type follows mode; the forbidden scenario answers the documented 403 {message} envelope (constructed from docs, checked " + docsChecked + "). The 2026-11-20 window shows the create answering the whole queued task object (status PENDING, the task's own id and result, expires_at/started_at/finished_at null, preceding_tasks) with the accepted request echoed under input, which the fake reproduces; the 2026-10-29 sample answered only {result}. Since the v2 OpenAPI read on 2026-12-04 (#835, constructed: no real one-call request was run) a request without mode is a one-call task (type text-to-3d) that makes the textured model, so the create answers the unified task object plus result with Location and Retry-After headers; texture_model is required unless should_texture is false, a field the page does not define answers 400 parameter_unknown, texture_prompt with texture_image_url answers 400 parameters_conflict, ai_model meshy-7 answers 400, the texture-model conflicts of the page (meshy-6-lite with 4k or 8k, meshy-n1 with texture_prompt, PBR, 4k or 8k, or with meshy-6 and no texture_image_url) answer 400, and the refusals carry the v2 error body {type, code, message, doc_url}; a request with mode keeps the two-step rules above and the legacy {message} envelope"},
	{Method: "POST", Path: "/image-to-3d", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "image-to-3d", CheckedAt: imageV2Checked,
		Note: "the v2 Image to 3D create (OpenAPI v2 page read 2026-12-09, #943), constructed: no real v2 request was run. It answers 202 with the unified task object (PENDING, input echoing the request, output null, consumed_credits, no result alias) and Location (the task URL on /tasks/{id}) and Retry-After; the task is read and deleted on /tasks/{id} only. Refusals carry the v2 body {type, code, message, doc_url}: a field the page does not define answers 400 parameter_unknown (model_type is removed in v2), image_url or input_task_id is required (input_task_id names a succeeded text-to-image or image-to-image task of the account; an unknown or non-matching id answers 404), ai_model is one of latest, meshy-7.5, meshy-7.1, meshy-6, meshy-6-lite, meshy-standard-latest or a Smart Topology model (meshy-7 is not a geometry model and answers 400), 2k and 4k geometry need meshy-7.5, meshy-7.1 or latest, texture_model (meshy-7, meshy-n1, meshy-6-lite) is required unless should_texture is false (then every texture option is ignored), texture_prompt with texture_image_url conflicts, meshy-n1 refuses PBR, a texture prompt, 4k and 8k and a remeshed quad mesh, 4k and 8k need meshy-7, Smart Topology models refuse quad and 2k and 4k geometry and take target_polycount up to their ceiling, auto_polycount conflicts with target_polycount and with every model but meshy-t2.5 (and its alias) and meshy-t3-preview, the low-poly options are validated but no low-poly model is produced; the refusal texts are constructed. consumed_credits is the v1 Pricing table (the page states that the texture model does not change the price; the Pricing page read 2026-12-24 (#1391) prices meshy-7.5 as meshy-7.1 and 4k geometry as 2k, both as here; the 10-credit low-poly add-on is not charged). The poll bodies are templated from the real v1 image-to-3d captures (their result fields match the page's output)"},
	{Method: "POST", Path: "/multi-image-to-3d", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "multi-image-to-3d", CheckedAt: imageV2Checked,
		Note: "the v2 Multi Image to 3D create (OpenAPI v2 page read 2026-12-09, #943), constructed like the single-image route above and answering the same task object. Differences the page states: image_urls takes 1 to 4 pictures (more answers 400; with meshy-7.5 or latest one may be a top or bottom view, with no new parameter, page read 2026-12-24, #1391) or an input_task_id of a succeeded text-to-image or image-to-image task (which wins; an unknown or non-matching id answers 404), Smart Topology models and meshy-7 are refused, 2k geometry needs meshy-7.5, meshy-7.1 or latest and 4k needs meshy-7.5 or latest (meshy-7.1 takes no 4k), meshy-6-lite is refused as a texture model, at most one of texture_prompt, texture_image_url and texture_image_urls may be sent (texture_image_urls takes 1 to 4 pictures), and the fake keeps its test-only record of the picture order (#752) on this route. Every request field and refusal text is constructed from the page"},
	{Method: "POST", Path: "/retexture", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "retexture", CheckedAt: processingV2Checked,
		Note: "the v2 Retexture create (OpenAPI v2 RetextureRequest read 2026-12-09, #944), constructed: no real v2 request was run. It answers 202 with the unified task object and the task is read on /tasks/{id} only. texture_model (meshy-7, meshy-n1, meshy-6-lite) is required and replaces ai_model; texture_prompt and texture_image_url replace text_style_prompt and image_style_url; exactly one of texture_prompt, texture_image_url and multiview_image_urls (1 to 4 pictures) is required; uv_mode (auto, preserve, regenerate) replaces enable_original_uv; hd_texture is gone (texture_resolution 4k says the same); target_formats takes the six formats without blend (default glb); a v1 field answers 400 parameter_unknown with the field to send instead; meshy-n1 refuses a texture prompt, PBR, 4k and 8k, and meshy-6-lite refuses 4k, 8k and views; a meshy-n1 retexture of a Meshy T3 Preview quad task answers 400 input_task_unsupported. consumed_credits is the v1 table (10, or 15 at 8k). The refusal texts are constructed"},
	{Method: "POST", Path: "/remesh", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "remesh", CheckedAt: processingV2Checked,
		Note: "the v2 Remesh create (OpenAPI v2 RemeshRequest read 2026-12-09, #944), constructed. resize_height, resize_longest_side, origin_at, auto_size and convert_format_only are removed and answer 400 parameter_unknown even as null or false (the message points to Convert and Resize); topology defaults to triangle, target_polycount is 100 to 300000, decimation_mode 1 to 4, target_formats takes seven formats (blend included); the direct source only (nothing is traced past it): a task made with Meshy T3 Preview, and a Retexture task that kept its quads (the Retexture of a quad Remesh, of a remeshed quad generation, or of another quad-keeping Retexture), answer 400 input_task_unsupported (#1017). consumed_credits 5"},
	{Method: "POST", Path: "/resize", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "resize", CheckedAt: processingV2Checked,
		Note: "the v2 Resize create (OpenAPI v2 ResizeRequest read 2026-12-09, #944), constructed. Exactly one of resize_height, resize_longest_side and auto_size (false is the same as omitting it), or origin_at alone; any other request answers 400. The output has model_urls and texture_urls and no thumbnail_url; texture_urls is empty for a model_url source. consumed_credits 1"},
	{Method: "POST", Path: "/convert", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "convert", CheckedAt: processingV2Checked,
		Note: "the v2 Convert create (OpenAPI v2 ConvertRequest read 2026-12-09, #944), constructed. target_formats is required with at least one of the seven formats (blend included); the output has model_urls and texture_urls and no thumbnail_url. consumed_credits 1"},
	{Method: "POST", Path: "/uv-unwrap", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "uv-unwrap", CheckedAt: processingV2Checked,
		Note: "the v2 UV Unwrap create (OpenAPI v2 UVUnwrapRequest read 2026-12-09, #944), constructed. A GLB only (a model_url whose path ends in .glb or a data URI; any other format goes through Convert first); the output has model_urls (glb) and thumbnail_url and no texture_urls; a mesh over 40000 faces and the quad mesh of a Meshy T3 Preview task answer 400 input_task_unsupported (the code is constructed; the page names the limit in the message only). consumed_credits 5"},
	{Method: "POST", Path: "/text-to-image", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "text-to-image", CheckedAt: imageGenV2Checked,
		Note: "the v2 Text to Image create (OpenAPI v2 TextToImageRequest and the page read 2026-12-09, #947; nano-banana-3 read 2026-12-30, #1471), constructed: no real v2 request was run. It answers 202 with the unified task object (PENDING, input echoing the request, output null, consumed_credits, no result alias) and Location and Retry-After; the task is read and deleted on /tasks/{id} only and its output is image_urls. ai_model and prompt are required (parameter_missing), ai_model is one of the eleven names of the page (any other value answers 400 parameter_invalid_value), remove_background is removed (400 parameter_unknown, the page: a request with it returns 400) and background (transparent, the default, or opaque) replaces it, so a request that names no background gets it removed: the fake draws the subject on a transparent PNG unless background is opaque (a multi-view picture is always transparent); generate_multi_view true answers one image_urls entry per view (three) and conflicts with aspect_ratio and with background opaque (400 parameters_conflict, the texts are the page's), 3:2 and 2:3 conflict with a nano-banana model (the page: 400; parameters_conflict is our code), a nano-banana model with pose_mode always draws 3:4 whatever aspect_ratio says (the page). The account is on Pro; under the plan-too-low scenario nano-banana-pro, and nano-banana with pose_mode, answer 402 permission_denied / plan_upgrade_required (Errors page read 2026-12-22, #1194; the message is ours). Not modelled: the free plan, moderation refusals and a failed background removal (the task still succeeds with the original image). consumed_credits is the Pricing page (read 2026-12-09): nano-banana 3, nano-banana-2 6, nano-banana-2-lite 3, nano-banana-2-1 4, nano-banana-pro 9, a GPT Image model 9. The poll bodies are templated from the real v1 text-to-image captures; every refusal code and text is constructed except where quoted"},
	{Method: "POST", Path: "/image-to-image", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "image-to-image", CheckedAt: imageGenV2Checked,
		Note: "the v2 Image to Image create (OpenAPI v2 ImageToImageRequest and the page read 2026-12-09, #947; nano-banana-3 read 2026-12-30, #1471), constructed like the text route above and answering the same task object. reference_image_urls takes 1 to 5 pictures (an empty list or more than five answers 400 parameter_out_of_range; the pixel bounds of an inlined picture answer 400 input_file_invalid) or an input_task_id of a succeeded text-to-image or image-to-image task, which wins when both are sent and whose pictures (up to three of a multi-view task) become the references; a reference_image_urls that is not a list or an input_task_id that is not a string answers 400 parameter_invalid_type and is never taken as a source; neither answers 400 parameter_missing (the page's text), an unknown task answers 404 input_task_not_found and another task type or a task that has not succeeded answers 400 (input_task_unsupported, input_task_not_ready: the codes are the Errors page's, the statuses the Image to Image page's). pose_mode is a text-to-image field, so it answers parameter_unknown here. consumed_credits as the text route, with 12 for a GPT Image model (Pricing page). Under the plan-too-low scenario nano-banana-pro answers 402 plan_upgrade_required as on the text route (#1194). Not modelled: input_task_expired after the retention window"},
	{Method: "POST", Path: "/rigging", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "rigging", CheckedAt: motionV2Checked,
		Note: "the v2 Rigging create (OpenAPI v2 RiggingRequest and RigOutput read 2026-12-09, #945), constructed: no real v2 request was run. It answers 202 with the unified task object (type rig) and the task is read on /tasks/{id} only; output holds rigged_character_glb_url, rigged_character_fbx_url and basic_animations (walking and running clips). skeleton_template defaults to mixamo on v2 (v1: meshyrig) and the files are in meters; texture_image_url is gone (400 parameter_unknown); input_task_id or model_url (a URL ending in .glb or a data URI), animation_type biped or quadruped (a quadruped rig takes no skeleton_template and no include_fingers true, 400 parameters_conflict), height_meters not negative, include_fingers refused for a quad-topology source (400 input_task_unsupported); an unknown or unfinished input_task_id is a 400 input_task_not_found or input_task_not_ready, a source without a preview image (Convert, or Resize without auto_size) a 404 input_task_unsupported, and a source over 380000 triangles a 400 at create (the code is constructed; the v1 API accepted such a source and failed the task, observed 2026-10-29); the rig-non-humanoid scenario ends the task FAILED with the task_error code model_not_riggable instead of the v1 422. consumed_credits 5. The refusal texts are constructed"},
	{Method: "POST", Path: "/animations", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "animation", CheckedAt: motionV2Checked,
		Note: "the v2 Animation create (OpenAPI v2 AnimationRequest and AnimateOutput read 2026-12-09, #945), constructed. rig_task_id names a succeeded rig task (an unknown id is a 404 input_task_not_found, another task type a 400 input_task_unsupported, an unfinished rig a 400 input_task_not_ready) and exactly one of action_id (0 to 32767), action_ids (1 to 10, no repeats) and motion_task_id (a text-to-motion task, a biped rig only) must be sent: more than one is a 400 parameters_conflict and none a 400 parameter_missing with the message action_id is required; an action whose library rig_type is not the rig's is a 400 (the v1 library ids of 2026-11-25; an id the library does not list is not refused); post_process (change_fps with fps 24, 25, 30 or 60, fbx2usdz, extract_armature) fills processed_animation_fps_fbx_url, processed_usdz_url or processed_armature_fbx_url, which are null otherwise. output holds animation_glb_url and animation_fbx_url. consumed_credits 3 per action. The refusal texts are constructed; the codes of the rig-type and quadruped-motion refusals are constructed (the page gives none)"},
	{Method: "POST", Path: "/text-to-motion", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "text-to-motion", CheckedAt: motionV2Checked,
		Note: "the v2 Text to Motion create (OpenAPI v2 TextToMotionRequest and TextToMotionOutput read 2026-12-09, #945), constructed. The request is the v1 request: prompt (1 to 400 characters, spaces only is a 400), duration (2 to 10 in steps of 0.5, the document's message), mode prime (default, an FBX clip, 10 credits) or swift (a BVH clip, 3 credits); the task is read on /tasks/{id} and output holds motion_url, motion_format, duration_ms (the requested duration) and mode. The poll body is templated from the v1 capture (a prime clip, 2026-11-24); the swift clip and its BVH file are constructed. The moderation 403 of a prompt is not modelled"},
	{Method: "POST", Path: "/print/analyze", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "analyze-printability", CheckedAt: printV2Checked,
		Note: "the v2 Analyze Printability create (OpenAPI v2 PrintAnalyzeRequest and the page read 2026-12-09, #946), constructed: no real v2 request was run. It answers 202 with the unified task object (PENDING, consumed_credits 0) and the analysis is read on /tasks/{id} as output.printability, without the _version key the v1 body carried at the top level. input_task_id or model_url, not both; a task source is a succeeded text-to-3d (preview, refine or one-call), image-to-3d, multi-image-to-3d, retexture, remesh or print-repair task of the account, any other type answers 404; a model_url URL path ends in .glb, .stl, .obj, .fbx or .gltf, a data URI is data:model/gltf-binary or data:model/gltf+json; printer_type fdm, sla or full_color (default fdm; walls 1.0, 0.8 and 2.0 mm); intended_print_height_mm or intended_print_longest_side_mm (1 to 1000, null allowed, not both; a height needs a GLB), echoed as output.printability.intended_print (default 150 mm tall, a task or GLB measured at once, other formats 150 mm on the longest side with no dimensions_mm). The verdict, metrics and thin_walls are the real v1 sample's (templated). The file-size limits, the bas-relief 403, a cached analysis answering SUCCEEDED at the create, the Remesh-of-an-upload refusal and the page's Meshy 6 or newer rule for the source model (the OpenAPI text says Meshy 5.3) are not modelled"},
	{Method: "POST", Path: "/print/repair", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "repair-printability", CheckedAt: printV2Checked,
		Note: "the v2 Repair Printability create (OpenAPI v2 PrintRepairRequest, PrintRepairOutput and the page read 2026-12-09, #946), constructed: no real request of it exists on any version (the v1 fake never served it). The request takes what Analyze takes plus thumbnail_resolution (512 or 1024); input_task_id is a succeeded task with a GLB model: a Multi-Color Print task (a 3MF only) and an analysis of a file other than a GLB or an OBJ answer 400 input_task_unsupported (the code is constructed), an analysis of a task or a GLB or OBJ file works. The task object carries intended_print at the top level from the create response on, and output holds model_urls (glb), thumbnail_url and print_repair_report; the fake always answers the topology route with the thin-wall share before and after (0.1 %, taken from the v1 analysis sample), never the thin_wall route. consumed_credits 10 (Pricing page, read 2026-12-09). The poll body is templated from the UV Unwrap capture. The repair removes textures (page text); the fake's model file is one fixed fixture"},
	{Method: "POST", Path: "/print/multi-color", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "multi-color-print", CheckedAt: printV2Checked,
		Note: "the v2 Multi-Color Print create (OpenAPI v2 PrintMultiColorRequest, ModelOnlyOutput and the page read 2026-12-09, #946), constructed. input_task_id or model_url (a path ending in .glb or .fbx, or a GLB data URI; a glTF data URI answers 400), not both; max_colors 1 to 16, style realistic or cartoon, max_depth 3 to 6 (0 is the same as omitting it), printer_brand one of nine; a field the page does not define answers 400 parameter_unknown. The output holds model_urls with a 3mf key and no thumbnail_url; the poll body is templated from the real v1 capture. consumed_credits 10. The colour check of the model (400 or a model_missing_texture task failure) is not modelled"},
	{Method: "GET", Path: "/text-to-3d/{id}", Evidence: fakeupstream.EvidenceReal, Sample: "GET /openapi/v2/text-to-3d/{id}",
		DocURL: docsRoot + "text-to-3d", CheckedAt: captured,
		Note: "IN_PROGRESS and SUCCEEDED polls are real for both types; since the 2026-11-20 capture the object adds input (the request as sent), expires_at null and an output object with model_urls/seed/texture_urls/thumbnail_url, and the 1.9 real round of 2026-11-24 (#568, a meshy-t2.5 Smart Topology preview of 15000 faces, 5 credits, and its 2k PBR refine, 10 credits) is the newest. The resolution keys follow the request, not the template: a preview repeats a 2k or 4k geometry_resolution with ultra_mode true (2026-11-20, 2026-11-22) and a t2.5 preview, which names none, carries neither; a refine repeats texture_resolution with hd_texture true only for a 4k or 8k texture (8k on 2026-11-22; the 2k refines of 2026-11-20 and 2026-11-24 carried neither). PENDING is constructed from the field docs and the observed poll (started_at/finished_at 0, preceding_tasks while queued; the create object has them null instead); FAILED is constructed from the in-progress structure (a failed one carries the task_error object and expires_at null); CANCELED is constructed (task-canceled scenario); texture_urls follow the request's enable_pbr in a refine, and a preview keeps the captured normal map when enable_pbr was asked for"},
	{Method: "DELETE", Path: "/text-to-3d/{id}", Evidence: fakeupstream.EvidenceReal, Sample: "DELETE /openapi/v2/text-to-3d/{id}",
		DocURL: docsRoot + "text-to-3d", CheckedAt: captured},
	{Method: "GET", Path: "/tasks/{id}", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "text-to-3d", CheckedAt: v2Checked,
		Note: "the unified task route of the v2 OpenAPI (read 2026-12-04, #835), no real sample: every v2 task is read here, whatever endpoint created it. The object always carries the thirteen keys id, type, status, progress, created_at, started_at, finished_at, expires_at, preceding_tasks, consumed_credits, task_error, input and output (a value that does not exist yet is null); input is the request as sent (a model or picture sent as a data URI comes back shortened to data:...;base64,[omitted ~N], TaskBase.input, #946), output is null until the task succeeds and then holds the kind's results (model_urls, thumbnail_url, alpha_thumbnail_url, texture_urls with all six maps per item, seed); expires_at is always null for the three Text to 3D types; a failed task carries all four task_error keys; the errors are {type, code, message, doc_url} (401 api_key_missing or api_key_invalid, 404 task_not_found with the id in quotes). A task the fake has no v2 body for (one made on the v1 routes) answers 404"},
	{Method: "DELETE", Path: "/tasks/{id}", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "text-to-3d", CheckedAt: v2Checked,
		Note: "deletes a finished or queued task with an empty 200 (read 2026-12-04, #835); an IN_PROGRESS task answers 409 task_in_progress; afterwards the task answers 404 task_not_found on every read route"},
	{Method: "GET", Path: "/assets/{task_id}/{name}", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRoot + "text-to-3d", CheckedAt: captured,
		Note: "the official CDN host is not part of the API; this route serves the fixed files the task's model_urls and thumbnail_url name. The content types of the six Catalog formats follow the v1 alignment's CDN observations and the Meshy adapter's notes (the v2 run requested glb only)"},
}

// Version is the Meshy OpenAPI v2 fake.
func Version() fakeupstream.Version {
	return fakeupstream.Version{
		Provider: "meshy", API: "openapi-v2", Prefix: Prefix, Official: OfficialBase,
		Endpoints: endpoints, Handler: newHandler,
	}
}

func newHandler(env *fakeupstream.Env) (http.Handler, error) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		return nil, err
	}
	// The v2 image routes have no capture of their own: their poll bodies come
	// from the v1 captures of the same task types (#943).
	templates, err := core.TemplateSamples(v1SamplesName)
	if err != nil {
		return nil, err
	}
	return core.New(core.Config{
		Env: env, Samples: samples, SamplePrefix: samplePrefix, Prefix: Prefix,
		Kinds: []core.Kind{textTo3D, imageTo3D, multiImageTo3D, retexture, remesh, resize, convert, uvUnwrap, textToImage, imageToImage, rigging, animations, textToMotion, printAnalyze, printRepair, printMultiColor}, Store: core.SharedStore(env), ContentTypes: ContentTypes,
		Shape: core.ShapeV2TextTo3D, TasksRoute: true,
		TemplateSamples: templates, TemplatePrefix: "/openapi/v1", TemplateTypes: []string{"image-to-3d", "multi-image-to-3d", "retexture", "remesh", "resize", "convert", "uv-unwrap", "text-to-image", "image-to-image", "rig", "animate", "text-to-motion", "print-analyze", "print-multi-color"},
	})
}

// ContentTypes are the content types the official asset CDN serves, by file
// extension. The 2026-11-20 window requested every format the Catalog needs
// and confirmed glb, png, fbx, stl, 3mf, obj, mtl and usdz as below.
var ContentTypes = map[string]string{
	".glb": "model/gltf-binary", ".png": "image/png", ".fbx": "application/octet-stream",
	".stl": "model/stl", ".3mf": "model/3mf", ".obj": "model/obj",
	".mtl": "text/plain", ".usdz": "application/octet-stream",
}
