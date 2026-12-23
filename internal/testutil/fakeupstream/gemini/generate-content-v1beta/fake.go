package geminigeneratecontentv1beta

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

//go:embed testdata/gemini-generate-content-v1beta-*.candidate.json
var sampleFS embed.FS

var sampleFiles = func() []string {
	names, err := fs.Glob(sampleFS, "testdata/gemini-generate-content-v1beta-*.candidate.json")
	if err != nil || len(names) == 0 {
		panic("gemini/generate-content-v1beta: no committed samples")
	}
	return names
}()

// Prefix is where this version is mounted. A stack's GEMINI_NATIVE_BASE_URL
// points at <fake>/gemini/images (Plinth appends v1beta/models/...), so the
// prefix carries the API version the way the real gateway's root does.
const Prefix = "/gemini/images/v1beta"

// sampleKey is the sanitized key of the committed exchanges: the sanitizer
// keeps no ":" in a path segment, so the model:action segment is {id}.
const sampleKey = "POST /v1beta/models/{id}"

// baseScenario names the two 1K samples the fake's response templates come
// from; the hi-res samples (2K, 4K) carry their own scenario and only witness
// that size cell (their thoughtsTokenCount is not the fixed value).
const (
	baseScenario  = "gemini-generate-content-v1beta-real-probe"
	hiResScenario = "gemini-generate-content-v1beta-real-probe-hi-res"
)

// Model is the only model this fake serves.
const Model = "gemini-nano-banana-3"

const method = "generateContent"

const (
	// docsURL is the official image generation guide: request fields, the
	// pixel table and the price table of gemini-nano-banana-3.
	docsURL = "https://aistudio.google.com/docs/image-generation?generate-content=true"
	// referenceURL is the official REST reference (response fields, FinishReason
	// and BlockReason values).
	referenceURL = "https://aistudio.google.com/api-reference/generate-content"
	// errorsURL is the official error vocabulary page.
	errorsURL = "https://aistudio.google.com/docs/api-errors"
	// docsChecked is the date the three pages were checked.
	docsChecked = "2026-12-10"
)

// OfficialBase names the real upstream the fake is aligned with (its address
// lives only in the stacks' runtime environment, never in the repository).
const OfficialBase = "dev-test Gemini image gateway /v1beta (Google native generateContent)"

// Test-only selectors, same contract as the other Gemini fake: the next
// request answers one documented error code (X-Fake-Error-Code, optional
// X-Fake-Error-Status, 400 when absent), or the API key
// "fake-error-[<status>-]<code>" does so on a stack whose requests cannot
// carry extra headers. The key is the x-goog-api-key header here.
const (
	ErrorCodeHeader   = "X-Fake-Error-Code"
	ErrorStatusHeader = "X-Fake-Error-Status"
	errorKeyPrefix    = fakeupstream.KeyPrefix + "error-"
)

// ResponseBytesHeader and MaxResponseBytes are the shared picture weight
// selector (fakeupstream weight.go): the key form is "fake-response-bytes-<n>".
const (
	ResponseBytesHeader = fakeupstream.PictureBytesHeader
	MaxResponseBytes    = fakeupstream.MaxPictureBytes
)

// maxReferences is the documented limit of reference pictures per prompt
// (the official image guide: up to 14).
const maxReferences = 14

// supportedImageTypes are the inline image MIME types of the official image
// understanding page ("Supported image formats", which the image guide's
// editing section points to; checked docsChecked); any other mimeType
// (image/gif, image/bmp, ...) answers the constructed 400.
var supportedImageTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/webp": true, "image/heic": true, "image/heif": true,
}

// FixedThoughtSignature stands in for the real thoughtSignature: the real one
// is an opaque string of about 230000 to 910000 characters in the real
// answers observed; the sanitizer cannot keep a "signature" key, so the
// committed samples do not hold it and the fake adds it to the picture part
// itself.
const FixedThoughtSignature = "fake-thought-signature"

// FixedCreateTime and the response id are fixed like every fake value.
const fixedCreateTime = "2026-12-10T00:00:00.000000Z"

// imageSizes orders the sizes of the pixel table. The fake draws the first
// three; 8K is documented but beyond the fake's picture bound (see
// pictureSizes and the "8k-not-drawn" register entry).
var imageSizes = []string{"1K", "2K", "4K", "8K"}

// sizeTokens is the output token count of one picture per size (the official
// table of docsURL).
var sizeTokens = [4]int{1120, 1680, 3780, 11340}

// pictureSizes is the official pixel table of gemini-nano-banana-3 (docsURL,
// "Nano Banana 3" tab, checked docsChecked): every aspect ratio at 1K, 2K, 4K
// and 8K. The gateway was observed for 1:1 at 1K (1024x1024) and 4K
// (4096x4096, text-to-image and image-to-image), 16:9 at 1K (1344x756) and 4K
// (5440x3060), and 3:4 at 2K (1752x2336) and 4K (3504x4672); the rest follows
// the page.
var pictureSizes = map[string][4][2]int{
	"1:1":  {{1024, 1024}, {2048, 2048}, {4096, 4096}, {8192, 8192}},
	"1:4":  {{512, 2048}, {1024, 4096}, {2048, 8192}, {4096, 16384}},
	"1:8":  {{352, 2816}, {704, 5632}, {1408, 11264}, {2816, 22528}},
	"2:3":  {{832, 1248}, {1664, 2496}, {3328, 4992}, {6656, 9984}},
	"3:2":  {{1248, 832}, {2496, 1664}, {4992, 3328}, {9984, 6656}},
	"3:4":  {{864, 1152}, {1752, 2336}, {3504, 4672}, {7008, 9344}},
	"4:1":  {{2048, 512}, {4096, 1024}, {8192, 2048}, {16384, 4096}},
	"4:3":  {{1152, 864}, {2336, 1752}, {4672, 3504}, {9344, 7008}},
	"4:5":  {{895, 1120}, {1817, 2272}, {3634, 4544}, {7268, 9088}},
	"5:4":  {{1120, 895}, {2272, 1817}, {4544, 3634}, {9088, 7268}},
	"8:1":  {{2816, 352}, {5632, 704}, {11264, 1408}, {22528, 2816}},
	"9:16": {{756, 1344}, {1530, 2720}, {3060, 5440}, {6120, 10880}},
	"16:9": {{1344, 756}, {2720, 1530}, {5440, 3060}, {10880, 6120}},
	"21:9": {{1493, 640}, {3061, 1312}, {6122, 2624}, {12244, 5248}},
}

var endpoints = []fakeupstream.Endpoint{
	{Method: "POST", Path: "/models/{model}", Evidence: fakeupstream.EvidenceReal, Sample: sampleKey,
		DocURL: docsURL, CheckedAt: docsChecked,
		Note: "POST /v1beta/models/gemini-nano-banana-3:generateContent (the {model} segment is the model and the :generateContent suffix, one path segment; the sanitizer keeps no ':' in a path, so the samples record it as {id}). Auth is the x-goog-api-key header (a missing key answers the gateway's 401 text/plain, copied from the chat/completions route of the same gateway: not observed on this route). The picture is a JPEG in candidates[0].content.parts[].inlineData.data (base64) with mimeType image/jpeg, drawn at the size of the official pixel table of " + docsURL + " for imageConfig.aspectRatio (the fourteen ratios 1:1 1:4 1:8 2:3 3:2 3:4 4:1 4:3 4:5 5:4 8:1 9:16 16:9 21:9) and imageConfig.imageSize (1K, 2K, 4K with an upper-case K; default 1:1 at 1K); the real cells are 1:1 at 1K (1024x1024) and 4K (4096x4096), 16:9 at 4K (5440x3060), 3:4 at 2K (1752x2336) and 4K (3504x4672), the 16:9 1K image-to-image (1344x756) and the 1:1 4K image-to-image (4096x4096) (the sizes were read from the picture headers, media bytes are not kept in the samples; the 2K and 4K answers had one picture part and no thought part), the other cells are constructed from the page, 8K is documented but beyond the fake's picture bound and answers a fake-only 400. The part also carries a short fixed thoughtSignature (the real one is about 230000 to 910000 characters and the sanitizer cannot keep a signature key), usageMetadata follows the real sample (image tokens per size from the official price table, the reference picture counted 1120 tokens as in the two real image-to-image samples, thoughtsTokenCount fixed from the samples) and modelVersion echoes the model. Reference pictures are inlineData parts {mimeType, data} (base64); more than 14, a missing mimeType or data, a mimeType outside image/png, image/jpeg, image/webp, image/heic and image/heif, a data that is not base64, a ratio or size outside the sets, a lower-case size ('1k') or responseModalities without IMAGE answer a constructed 400 invalid_request (whether the gateway refuses or ignores them is not recorded). Another model answers a constructed 404 model_not_found, another method a 404 not_found. The error vocabulary (invalid_request, permission_denied, not_found, model_not_found, quota_exceeded, rate_limit_exceeded, api_error, service_unavailable, deadline_exceeded) and statuses follow " + errorsURL + " (checked " + docsChecked + "), the envelope is {error:{code,message}} of that page; none was observed on the gateway's native route. The two picture-less 200 answers follow the REST reference " + referenceURL + ": finishReason IMAGE_SAFETY on a candidate without content (content-filtered scenario) and promptFeedback.blockReason PROHIBITED_CONTENT without candidates (task-failed scenario). Thought parts (part.thought) are not returned: the official guide says the model may return up to two interim images, the gateway's default is not recorded. imageConfig.background (BACKGROUND_UNSPECIFIED, AUTO, TRANSPARENT, OPAQUE) and responseFormat.image.mimeType (IMAGE_PNG, IMAGE_JPEG) choose the picture (#1150): TRANSPARENT answers an RGBA PNG for text-to-image and for a request with reference pictures, as two real answers of the gateway did on 2026-12-11 and eight on 2026-12-23 (recorded in the Issues, no committed sample); its background is almost clear (#1369: a few pixels of alpha 1 to 5, corners 0 to 5 at 1K and 0 to 1 at 4K), TRANSPARENT with IMAGE_JPEG answers 400 with the text the gateway gave, another value a 400. " + ResponseBytesHeader + " (or the key fake-response-bytes-<n>) pads the picture to a real weight. " + fakeupstream.RequestMarkNote},
}

// Version is the Gemini native generateContent /v1beta fake.
func Version() fakeupstream.Version {
	return fakeupstream.Version{
		Provider: "gemini", API: "generate-content-v1beta", Prefix: Prefix, Official: OfficialBase,
		Endpoints: endpoints, Handler: newHandler,
	}
}

type handler struct {
	env *fakeupstream.Env
	// ok is the text-to-image success body, edit the success body of a request
	// that carries a reference picture (its usage reports the picture's tokens).
	ok, edit map[string]any
}

func newHandler(env *fakeupstream.Env) (http.Handler, error) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		return nil, err
	}
	h := &handler{env: env}
	for _, exchange := range samples.Find(sampleKey, "") {
		if exchange.Metadata.Scenario != baseScenario ||
			exchange.Response.Status != http.StatusOK || exchange.Response.Body.Encoding != "json" {
			continue
		}
		body, err := fakeupstream.JSONBody(exchange)
		if err != nil {
			return nil, err
		}
		if strings.Contains(string(exchange.Request.Body.JSON), `"inlineData"`) {
			h.edit = body
		} else {
			h.ok = body
		}
	}
	if h.ok == nil || h.edit == nil {
		return nil, errors.New("gemini/generate-content-v1beta sample lacks a text success or an edit success")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /models/{action}", h.generate)
	return mux, nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	raw, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(raw, '\n'))
}

// errorBody is the error envelope of the official errors page: {error:{code,message}}.
func errorBody(code, message string) map[string]any {
	return map[string]any{"error": map[string]any{"code": code, "message": message}}
}

// errorStatuses is the HTTP status of each code of the official errors page
// (errorsURL), plus the two gateway codes the Catalog's error_mapping reads as
// a used-up balance (payment_required, insufficient_quota).
var errorStatuses = map[string]int{
	"invalid_request": 400, "failed_precondition": 400, "parameter_unknown": 400, "prohibited_content": 400,
	"payment_required": 402, "insufficient_quota": 402, "permission_denied": 403, "not_found": 404, "model_not_found": 404,
	"quota_exceeded": 429, "rate_limit_exceeded": 429, "too_many_requests": 429, "api_error": 500,
	"service_unavailable": 503, "deadline_exceeded": 504,
}

// errorMessages are the official descriptions of those codes.
var errorMessages = map[string]string{
	"invalid_request":     "The request payload is malformed or contains invalid parameters.",
	"failed_precondition": "The request cannot be processed because a prerequisite is not met (for example, disabled billing).",
	"parameter_unknown":   "The request includes an unrecognized parameter.",
	"prohibited_content":  "The request was blocked for prohibited content.",
	"payment_required":    "Prepay credit balance is exhausted.",
	"insufficient_quota":  "You exceeded your current quota, please check your plan and billing details.",
	"permission_denied":   "Your API key lacks permission for this resource, or your project is restricted or requires verification or billing changes.",
	"not_found":           "The requested resource was not found.",
	"model_not_found":     "The requested model was not found.",
	"quota_exceeded":      "You have exceeded your daily quota.",
	"rate_limit_exceeded": "You have exceeded the per-minute or per-second request or token limit.",
	"too_many_requests":   "You have made too many requests in a short period of time.",
	"api_error":           "An unexpected error occurred on the server.",
	"service_unavailable": "The service is temporarily overloaded or down.",
	"deadline_exceeded":   "The request didn't finish within the deadline.",
}

func answerError(w http.ResponseWriter, code string) {
	status := errorStatuses[code]
	if status == 0 {
		status = http.StatusBadRequest
	}
	message, ok := errorMessages[code]
	if !ok {
		message = "The upstream answered the documented error " + code + "."
	}
	writeJSON(w, status, errorBody(code, message))
}

// apiKey is the x-goog-api-key header, the key of this API.
func apiKey(r *http.Request) string { return strings.TrimSpace(r.Header.Get("x-goog-api-key")) }

// scenarioOf is fakeupstream.ScenarioOf for a key that arrives in the
// x-goog-api-key header instead of a bearer header.
func scenarioOf(r *http.Request) fakeupstream.Scenario {
	if value := strings.TrimSpace(r.Header.Get(fakeupstream.ScenarioHeader)); value != "" {
		for _, scenario := range fakeupstream.Scenarios {
			if string(scenario) == value {
				return scenario
			}
		}
		return fakeupstream.ScenarioNone
	}
	return fakeupstream.ScenarioFromKey(apiKey(r))
}

// requestedError reads the test-only error selector.
func requestedError(r *http.Request) (code string, status int, ok bool) {
	if code = strings.TrimSpace(r.Header.Get(ErrorCodeHeader)); code != "" {
		return code, errorStatus(r.Header.Get(ErrorStatusHeader)), true
	}
	rest, found := strings.CutPrefix(apiKey(r), errorKeyPrefix)
	if !found || rest == "" {
		return "", 0, false
	}
	if len(rest) > 4 && rest[3] == '-' {
		if parsed, err := strconv.Atoi(rest[:3]); err == nil && parsed >= 400 && parsed <= 599 {
			return rest[4:], parsed, true
		}
	}
	return rest, http.StatusBadRequest, true
}

func errorStatus(raw string) int {
	if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed >= 400 && parsed <= 599 {
		return parsed
	}
	return http.StatusBadRequest
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, "unauthorized\n")
}

type part struct {
	Text       *string `json:"text"`
	InlineData *struct {
		MimeType string `json:"mimeType"`
		Data     string `json:"data"`
	} `json:"inlineData"`
}

type generateRequest struct {
	Contents []struct {
		Role  string `json:"role"`
		Parts []part `json:"parts"`
	} `json:"contents"`
	GenerationConfig struct {
		ResponseModalities []string                   `json:"responseModalities"`
		ImageConfig        map[string]json.RawMessage `json:"imageConfig"`
		ResponseFormat     struct {
			Image struct {
				MimeType *string `json:"mimeType"`
			} `json:"image"`
		} `json:"responseFormat"`
	} `json:"generationConfig"`
}

// cornerAlpha is the highest corner alpha of a TRANSPARENT answer per size: 0 to
// 5 at 1K and 0 to 1 at 4K in the eight real pictures of 2026-12-23 (#1369). 2K
// was not observed and takes the 1K value; 8K is never drawn.
var cornerAlpha = [4]uint8{5, 5, 1, 1}

// transparentNeedsPNG is the text the real gateway answered (400) to
// TRANSPARENT with IMAGE_JPEG (#1150, 2026-12-11).
const transparentNeedsPNG = "Transparent image generation requires output MIME type 'image/png' when output MIME type is set."

// output reads imageConfig.background and responseFormat.image.mimeType: the
// picture format, whether its background is transparent, or a refusal.
// TRANSPARENT answers an RGBA PNG (PNG is also its default) and refuses JPEG;
// AUTO and OPAQUE answer an opaque picture, a JPEG unless PNG is asked for.
func (r generateRequest) output() (format string, transparent bool, refusal string) {
	format = "jpeg"
	named := r.GenerationConfig.ResponseFormat.Image.MimeType
	if named != nil {
		switch *named {
		case "IMAGE_PNG":
			format = "png"
		case "IMAGE_JPEG":
		default:
			return "", false, "Invalid value at 'generation_config.response_format.image.mime_type': '" + *named + "'."
		}
	}
	raw, present := r.GenerationConfig.ImageConfig["background"]
	if !present || string(raw) == "null" {
		return format, false, ""
	}
	var background string
	_ = json.Unmarshal(raw, &background)
	switch background {
	case "BACKGROUND_UNSPECIFIED", "AUTO", "OPAQUE":
		return format, false, ""
	case "TRANSPARENT":
		if named != nil && format != "png" {
			return "", false, transparentNeedsPNG
		}
		return "png", true, ""
	}
	return "", false, "Invalid value at 'generation_config.image_config.background': " + string(raw) + "."
}

func (r generateRequest) references() (count int, invalid string) {
	for _, content := range r.Contents {
		for _, p := range content.Parts {
			if p.InlineData == nil {
				continue
			}
			count++
			if p.InlineData.MimeType == "" || p.InlineData.Data == "" {
				return count, "inlineData needs a mimeType and data"
			}
			if !supportedImageTypes[strings.ToLower(strings.TrimSpace(p.InlineData.MimeType))] {
				return count, "Unsupported MIME type for inlineData: " + p.InlineData.MimeType + " (supported image types are image/png, image/jpeg, image/webp, image/heic and image/heif)."
			}
			if _, err := base64.StdEncoding.DecodeString(p.InlineData.Data); err != nil {
				return count, "inlineData.data is not valid base64"
			}
		}
	}
	return count, ""
}

// firstReference is the bytes of the first inlineData part, or "".
func (r generateRequest) firstReference() string {
	for _, content := range r.Contents {
		for _, p := range content.Parts {
			if p.InlineData != nil {
				data, _ := base64.StdEncoding.DecodeString(p.InlineData.Data)
				return string(data)
			}
		}
	}
	return ""
}

func (r generateRequest) promptText() string {
	var text strings.Builder
	for _, content := range r.Contents {
		for _, p := range content.Parts {
			if p.Text != nil {
				text.WriteString(*p.Text)
				text.WriteByte('\n')
			}
		}
	}
	return text.String()
}

// imageConfig reads imageConfig: the aspect ratio and size index it names
// ("1:1" and "1K" when it names none, the official defaults), or the refusal
// of a value outside the sets of the official page (constructed: whether the
// gateway refuses or ignores them is not recorded).
func (r generateRequest) imageConfig() (aspect string, sizeIndex int, refusal string) {
	aspect, sizeIndex = "1:1", 0
	read := func(name string) (string, bool, string) {
		raw, present := r.GenerationConfig.ImageConfig[name]
		if !present || string(raw) == "null" {
			return "", false, ""
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return "", true, "Invalid value at 'generationConfig.imageConfig." + name + "': expected a string."
		}
		return value, true, ""
	}
	ratio, present, bad := read("aspectRatio")
	if bad != "" {
		return "", 0, bad
	}
	if present {
		if _, known := pictureSizes[ratio]; !known {
			return "", 0, "Invalid value '" + ratio + "' at 'generationConfig.imageConfig.aspectRatio': supported values are 1:1, 1:4, 1:8, 2:3, 3:2, 3:4, 4:1, 4:3, 4:5, 5:4, 8:1, 9:16, 16:9 and 21:9."
		}
		aspect = ratio
	}
	size, present, bad := read("imageSize")
	if bad != "" {
		return "", 0, bad
	}
	if present {
		sizeIndex = -1
		for index, known := range imageSizes {
			if known == size {
				sizeIndex = index
			}
		}
		if sizeIndex < 0 {
			return "", 0, "Invalid value '" + size + "' at 'generationConfig.imageConfig.imageSize': supported values are 1K, 2K, 4K and 8K (the K is upper-case)."
		}
	}
	return aspect, sizeIndex, ""
}

func (h *handler) generate(w http.ResponseWriter, r *http.Request) {
	scenario := scenarioOf(r)
	if apiKey(r) == "" || scenario == fakeupstream.ScenarioInvalidKey {
		unauthorized(w)
		return
	}
	if code, status, ok := requestedError(r); ok {
		message, known := errorMessages[code]
		if !known {
			message = "The upstream answered the documented error " + code + "."
		}
		writeJSON(w, status, errorBody(code, message))
		return
	}
	switch scenario {
	case fakeupstream.ScenarioInsufficientBalance:
		answerError(w, "payment_required")
		return
	case fakeupstream.ScenarioKeyQuota:
		answerError(w, "insufficient_quota")
		return
	case fakeupstream.ScenarioRateLimit:
		if h.env.StillFails(r, scenario) {
			w.Header().Set("Retry-After", h.env.RetryAfterSeconds())
			answerError(w, "rate_limit_exceeded")
			return
		}
	case fakeupstream.ScenarioServerError:
		if h.env.StillFails(r, scenario) {
			answerError(w, "api_error")
			return
		}
	case fakeupstream.ScenarioTimeout:
		if h.env.StillFails(r, scenario) {
			h.env.Hold(r)
			fakeupstream.AbortConnection(w)
			return
		}
	case fakeupstream.ScenarioQuotaExceeded:
		answerError(w, "quota_exceeded")
		return
	case fakeupstream.ScenarioForbidden, fakeupstream.ScenarioPermissionDenied:
		answerError(w, "permission_denied")
		return
	case fakeupstream.ScenarioModelNotFound:
		answerError(w, "model_not_found")
		return
	case fakeupstream.ScenarioServiceUnavailable:
		answerError(w, "service_unavailable")
		return
	case fakeupstream.ScenarioLostResponse:
		fakeupstream.AbortConnection(w)
		return
	}
	model, action, _ := strings.Cut(r.PathValue("action"), ":")
	if action != method || model != Model {
		// The real answer names the model as "models/<name>"; only this model
		// and method are served. An unknown model is the documented
		// model_not_found (404, errorsURL); another method on this model is the
		// plain not_found.
		code := "not_found"
		if model != Model {
			code = "model_not_found"
		}
		writeJSON(w, http.StatusNotFound, errorBody(code, "models/"+model+" is not found for API version v1beta, or is not supported for "+action+"."))
		return
	}
	var request generateRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(&request); err != nil || len(request.Contents) == 0 {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_request", "GenerateContentRequest.contents: contents is not specified"))
		return
	}
	if modalities := request.GenerationConfig.ResponseModalities; len(modalities) > 0 && !containsFold(modalities, "IMAGE") {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_request", "The requested response modalities do not include IMAGE: this model answers pictures."))
		return
	}
	aspect, sizeIndex, refusal := request.imageConfig()
	format, transparent, badOutput := request.output()
	if refusal == "" {
		refusal = badOutput
	}
	references, invalid := request.references()
	switch {
	case refusal != "":
	case invalid != "":
		refusal = invalid
	case references > maxReferences:
		refusal = fmt.Sprintf("Too many reference images: at most %d are accepted, got %d.", maxReferences, references)
	}
	dimensions := pictureSizes[aspect][sizeIndex]
	if refusal == "" && int64(dimensions[0])*int64(dimensions[1]) > fakeupstream.MaxPicturePixels {
		refusal = "Fake upstream: imageSize " + imageSizes[sizeIndex] + " is documented but the fake draws no picture beyond " + strconv.Itoa(fakeupstream.MaxPicturePixels) + " pixels."
	}
	if refusal != "" {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_request", refusal))
		return
	}
	switch scenario {
	case fakeupstream.ScenarioContentFiltered:
		// A candidate that stopped for IMAGE_SAFETY carries no content.
		body := h.answer(references > 0)
		if candidate, ok := fakeupstream.DigMap(body, "candidates", 0); ok {
			candidate["finishReason"] = "IMAGE_SAFETY"
			delete(candidate, "content")
		}
		writeJSON(w, http.StatusOK, body)
		return
	case fakeupstream.ScenarioTaskFailed:
		// A blocked prompt has no candidate at all.
		body := h.answer(references > 0)
		delete(body, "candidates")
		body["promptFeedback"] = map[string]any{"blockReason": "PROHIBITED_CONTENT"}
		writeJSON(w, http.StatusOK, body)
		return
	}
	// Different requests answer different bytes, the same request the same
	// bytes again: the mark is the model and the compacted contents (prompt and
	// reference pictures); the ratio and size already change the picture.
	contents, _ := json.Marshal(request.Contents)
	weight := h.env.PictureWeightOf(r, request.promptText(), dimensions[0], dimensions[1])
	// The background of a real TRANSPARENT answer is not exactly clear (#1369).
	var nearClear uint8
	if transparent {
		nearClear = cornerAlpha[sizeIndex]
	}
	file, err := fakeupstream.WeightedPicture(fakeupstream.PictureSpec{Format: format, Transparent: transparent, NearClear: nearClear, Width: dimensions[0], Height: dimensions[1],
		Prompt: request.promptText(), Reference: request.firstReference(),
		Mark: fakeupstream.RequestMark([]byte(Model), contents)}, weight)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := file.Data
	if scenario == fakeupstream.ScenarioArtifactCorrupt {
		data = fakeupstream.Corrupt(data)
	}
	body := h.answer(references > 0)
	if p, ok := fakeupstream.DigMap(body, "candidates", 0, "content", "parts", 0); ok {
		inline, _ := p["inlineData"].(map[string]any)
		inline["data"] = base64.StdEncoding.EncodeToString(data)
		inline["mimeType"] = file.MediaType
		p["thoughtSignature"] = FixedThoughtSignature
	}
	body["responseId"] = "fake-" + fakeupstream.RequestMark([]byte(Model), contents)
	h.fillUsage(body, request, references, sizeIndex)
	writeJSON(w, http.StatusOK, body)
}

func containsFold(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(value, want) {
			return true
		}
	}
	return false
}

// answer is a copy of the matching success template with the fixed envelope
// values (the samples hold placeholders for them).
func (h *handler) answer(edit bool) map[string]any {
	template := h.ok
	if edit {
		template = h.edit
	}
	body := fakeupstream.Clone(template)
	body["createTime"] = fixedCreateTime
	body["modelVersion"] = Model
	body["responseId"] = "fake-response"
	return body
}

// fillUsage sets the token counts: the picture's output tokens per size (the
// official price table), the prompt's text tokens (one per four characters)
// and the reference pictures (1120 each, as in the one real image-to-image
// sample); thoughtsTokenCount stays the sample's value.
func (h *handler) fillUsage(body map[string]any, request generateRequest, references, sizeIndex int) {
	usage, ok := fakeupstream.DigMap(body, "usageMetadata")
	if !ok {
		return
	}
	out := sizeTokens[sizeIndex]
	text := (len(request.promptText()) + 3) / 4
	if text < 1 {
		text = 1
	}
	prompt := text + references*sizeTokens[0]
	set := func(path []any, key string, value int) {
		if object, ok := fakeupstream.DigMap(usage, path...); ok {
			object[key] = value
		}
	}
	usage["candidatesTokenCount"] = out
	set([]any{"candidatesTokensDetails", 0}, "tokenCount", out)
	usage["promptTokenCount"] = prompt
	if details, ok := usage["promptTokensDetails"].([]any); ok {
		for _, item := range details {
			entry, _ := item.(map[string]any)
			switch entry["modality"] {
			case "TEXT":
				entry["tokenCount"] = text
			case "IMAGE":
				entry["tokenCount"] = references * sizeTokens[0]
			}
		}
	}
	thoughts := 0
	if number, ok := usage["thoughtsTokenCount"].(json.Number); ok {
		thoughts64, _ := number.Int64()
		thoughts = int(thoughts64)
	}
	usage["totalTokenCount"] = prompt + out + thoughts
}
