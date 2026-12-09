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

var endpoints = []fakeupstream.Endpoint{
	{Method: "POST", Path: "/text-to-3d", Evidence: fakeupstream.EvidenceReal, Sample: "POST /openapi/v2/text-to-3d",
		DocURL: docsRoot + "text-to-3d", CheckedAt: captured,
		Note: "the create is checked as the page read on 2026-11-24 documents it (#542): a preview needs a prompt of at most 800 characters, a refine a preview_task_id that names a succeeded preview of the account (anything else is a 400, not a 404), geometry_resolution 2k needs meshy-7.1, latest or meshy-7 and 4k needs meshy-7.1 or latest, and the model, mode and format enums are enforced; a refine carries no ai_model (the Adapter sends none) yet any model name passes, since the real refine of 2026-11-20 sent meshy-7.1 and was accepted; consumed_credits follows the Pricing page (a preview 20 or 5, plus 5 for 2k or 4k geometry; a refine 10, or 15 at 8k) and the real prices of 2026-11-20, 2026-11-22 and 2026-11-24 (t2.5 preview 5, its 2k refine 10) are asserted; the refine texture conflicts of the page read on 2026-11-25 (#579) answer 400 when the refine names an ai_model: texture_resolution 4k or 8k (or hd_texture true) outside meshy-6, meshy-7, latest and meshy-7.1 (accepted as observed, not tightened), enable_pbr true, a texture_prompt or remove_lighting true with meshy-n1, and remove_lighting with meshy-6-lite; the refusal texts are constructed. preview and refine are one route; the task type follows mode; the forbidden scenario answers the documented 403 {message} envelope (constructed from docs, checked " + docsChecked + "). The 2026-11-20 window shows the create answering the whole queued task object (status PENDING, the task's own id and result, expires_at/started_at/finished_at null, preceding_tasks) with the accepted request echoed under input, which the fake reproduces; the 2026-10-29 sample answered only {result}. Since the v2 OpenAPI read on 2026-12-04 (#835, constructed: no real one-call request was run) a request without mode is a one-call task (type text-to-3d) that makes the textured model, so the create answers the unified task object plus result with Location and Retry-After headers; texture_model is required unless should_texture is false, a field the page does not define answers 400 parameter_unknown, texture_prompt with texture_image_url answers 400 parameters_conflict, ai_model meshy-7 answers 400, the texture-model conflicts of the page (meshy-6-lite with 4k or 8k, meshy-n1 with texture_prompt, PBR, 4k or 8k, or with meshy-6 and no texture_image_url) answer 400, and the refusals carry the v2 error body {type, code, message, doc_url}; a request with mode keeps the two-step rules above and the legacy {message} envelope"},
	{Method: "POST", Path: "/image-to-3d", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "image-to-3d", CheckedAt: imageV2Checked,
		Note: "the v2 Image to 3D create (OpenAPI v2 page read 2026-12-09, #943), constructed: no real v2 request was run. It answers 202 with the unified task object (PENDING, input echoing the request, output null, consumed_credits, no result alias) and Location (the task URL on /tasks/{id}) and Retry-After; the task is read and deleted on /tasks/{id} only. Refusals carry the v2 body {type, code, message, doc_url}: a field the page does not define answers 400 parameter_unknown (model_type is removed in v2), image_url or input_task_id is required (input_task_id names a succeeded text-to-image or image-to-image task of the account; an unknown or non-matching id answers 404), ai_model is one of latest, meshy-7.5, meshy-7.1, meshy-6, meshy-6-lite, meshy-standard-latest or a Smart Topology model (meshy-7 is not a geometry model and answers 400), 2k and 4k geometry need meshy-7.5, meshy-7.1 or latest, texture_model (meshy-7, meshy-n1, meshy-6-lite) is required unless should_texture is false (then every texture option is ignored), texture_prompt with texture_image_url conflicts, meshy-n1 refuses PBR, a texture prompt, 4k and 8k and a remeshed quad mesh, 4k and 8k need meshy-7, Smart Topology models refuse quad and 2k and 4k geometry and take target_polycount up to their ceiling, auto_polycount conflicts with target_polycount and with every model but meshy-t2.5 (and its alias) and meshy-t3-preview, the low-poly options are validated but no low-poly model is produced; the refusal texts are constructed. consumed_credits is the v1 Pricing table (the page states that the texture model does not change the price; 4k geometry, meshy-7.5 and the low-poly add-on are not priced from a source). The poll bodies are templated from the real v1 image-to-3d captures (their result fields match the page's output)"},
	{Method: "POST", Path: "/multi-image-to-3d", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "multi-image-to-3d", CheckedAt: imageV2Checked,
		Note: "the v2 Multi Image to 3D create (OpenAPI v2 page read 2026-12-09, #943), constructed like the single-image route above and answering the same task object. Differences the page states: image_urls takes 1 to 4 pictures (more answers 400) or an input_task_id of a succeeded text-to-image or image-to-image task (which wins; an unknown or non-matching id answers 404), Smart Topology models and meshy-7 are refused, 2k geometry needs meshy-7.5, meshy-7.1 or latest and 4k needs meshy-7.5 or latest (meshy-7.1 takes no 4k), meshy-6-lite is refused as a texture model, at most one of texture_prompt, texture_image_url and texture_image_urls may be sent (texture_image_urls takes 1 to 4 pictures), and the fake keeps its test-only record of the picture order (#752) on this route. Every request field and refusal text is constructed from the page"},
	{Method: "GET", Path: "/text-to-3d/{id}", Evidence: fakeupstream.EvidenceReal, Sample: "GET /openapi/v2/text-to-3d/{id}",
		DocURL: docsRoot + "text-to-3d", CheckedAt: captured,
		Note: "IN_PROGRESS and SUCCEEDED polls are real for both types; since the 2026-11-20 capture the object adds input (the request as sent), expires_at null and an output object with model_urls/seed/texture_urls/thumbnail_url, and the 1.9 real round of 2026-11-24 (#568, a meshy-t2.5 Smart Topology preview of 15000 faces, 5 credits, and its 2k PBR refine, 10 credits) is the newest. The resolution keys follow the request, not the template: a preview repeats a 2k or 4k geometry_resolution with ultra_mode true (2026-11-20, 2026-11-22) and a t2.5 preview, which names none, carries neither; a refine repeats texture_resolution with hd_texture true only for a 4k or 8k texture (8k on 2026-11-22; the 2k refines of 2026-11-20 and 2026-11-24 carried neither). PENDING is constructed from the field docs and the observed poll (started_at/finished_at 0, preceding_tasks while queued; the create object has them null instead); FAILED is constructed from the in-progress structure (a failed one carries the task_error object and expires_at null); CANCELED is constructed (task-canceled scenario); texture_urls follow the request's enable_pbr in a refine, and a preview keeps the captured normal map when enable_pbr was asked for"},
	{Method: "DELETE", Path: "/text-to-3d/{id}", Evidence: fakeupstream.EvidenceReal, Sample: "DELETE /openapi/v2/text-to-3d/{id}",
		DocURL: docsRoot + "text-to-3d", CheckedAt: captured},
	{Method: "GET", Path: "/tasks/{id}", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: docsRootV2 + "text-to-3d", CheckedAt: v2Checked,
		Note: "the unified task route of the v2 OpenAPI (read 2026-12-04, #835), no real sample: every v2 task is read here, whatever endpoint created it. The object always carries the thirteen keys id, type, status, progress, created_at, started_at, finished_at, expires_at, preceding_tasks, consumed_credits, task_error, input and output (a value that does not exist yet is null); input is the request as sent, output is null until the task succeeds and then holds the kind's results (model_urls, thumbnail_url, alpha_thumbnail_url, texture_urls with all six maps per item, seed); expires_at is always null for the three Text to 3D types; a failed task carries all four task_error keys; the errors are {type, code, message, doc_url} (401 api_key_missing or api_key_invalid, 404 task_not_found with the id in quotes). A task the fake has no v2 body for (one made on the v1 routes) answers 404"},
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
		Kinds: []core.Kind{textTo3D, imageTo3D, multiImageTo3D}, Store: core.SharedStore(env), ContentTypes: ContentTypes,
		Shape: core.ShapeV2TextTo3D, TasksRoute: true,
		TemplateSamples: templates, TemplatePrefix: "/openapi/v1", TemplateTypes: []string{"image-to-3d", "multi-image-to-3d"},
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
