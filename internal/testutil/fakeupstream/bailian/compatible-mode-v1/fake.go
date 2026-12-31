package bailiancompatv1

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// Prefix is where this version is mounted: the stack's DASHSCOPE_BASE_URL is
// <fake>/bailian/compatible-mode/v1 (Plinth appends images/generations).
const Prefix = "/bailian/compatible-mode/v1"

const (
	docsAPI     = "https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference"
	docsErrors  = "https://help.aliyun.com/zh/model-studio/error-code"
	docsChecked = "2026-12-31"
)

// Model is the one image model the fake serves.
const Model = "qwen-image-3.5"

// The documented bounds of a request.
const (
	minSizePixels       = 262_144   // 512x512
	maxSizePixels       = 4_194_304 // 2048x2048
	maxSizeRatio        = 8
	maxCount            = 6
	maxSeed             = 2_147_483_647
	maxReferences       = 10
	maxReferenceBytes   = 10_000_000
	maxReferenceEdge    = 8000
	maxReferenceRatio   = 10
	meteredAs2KAbove    = 2_250_000
	defaultAutoSize     = "1024x1024"
	maxRequestBytes     = 192 << 20
	maxKeptReferences   = 256 << 20
	artifactLifeSeconds = 24 * 60 * 60
)

// UpstreamCodeHeader names one documented error the request is answered with, so
// a test can reach a code no X-Fake-Scenario word covers. It wins over the
// scenario; the known values are the keys of documentedErrors.
const UpstreamCodeHeader = "X-Fake-Upstream-Code"

var endpoints = []fakeupstream.Endpoint{
	{Method: "POST", Path: "/images/generations", Evidence: fakeupstream.EvidenceConstructed, DocURL: docsAPI, CheckedAt: docsChecked,
		Note: "Constructed as a whole; no real sample exists. The request fields, their bounds, the answer (created in epoch seconds, data[].url or data[].b64_json, usage with output_width, output_height, input_image_count, input_image_type, output_image_count, output_image_type) and the request ID in the x-request-id response header follow the page. The page documents a 400 for image null or an empty array, a string n, and a side over 8000 pixels; the other bounds are documented as limits only, so that they answer 400, and all wording, is constructed on the documented envelope {error:{message,type,param,code}}. A picture is drawn at the requested size (1024x1024 when size is omitted or auto, constructed: the real model picks one), as an RGBA PNG for force_rgba=true and an opaque PNG otherwise. negative_prompt, mask and stream are refused (the page gives negative_prompt to the 3.0 series only and documents no mask or stream); prompt rewriting has no visible effect. Error codes, their status and message follow " + docsErrors + " (page updated 2026-12-29); where that page gives no status or no error.type, it is constructed. Retry-After on a 429 is constructed. " + fakeupstream.RequestMarkNote},
	{Method: "GET", Path: "/files/{name}", Evidence: fakeupstream.EvidenceConstructed, DocURL: docsAPI, CheckedAt: docsChecked,
		Note: "Stands in for the signed result host, which is not part of the API. The page says a URL works for 24 hours and shows an Expires query; the 403 XML body of an expired URL is constructed in the shape of Alibaba Cloud OSS errors."},
}

type documentedError struct {
	status              int
	code, kind, message string
}

const invalidRequest = "invalid_request_error"

// documentedErrors holds codes of the official error page (docsErrors, checked
// docsChecked). Codes that go by two spellings are both listed. The two keys of
// AllocationQuota carry the two meanings the page gives the same code: a rate
// limit on tokens, and a free quota that is used up.
var documentedErrors = map[string]documentedError{
	"InvalidApiKey":                {http.StatusUnauthorized, "InvalidApiKey", invalidRequest, "Invalid API-key provided."},
	"invalid_api_key":              {http.StatusUnauthorized, "invalid_api_key", invalidRequest, "Incorrect API key provided."},
	"Arrearage":                    {http.StatusBadRequest, "Arrearage", "Arrearage", "Access denied, please make sure your account is in good standing."},
	"PrepaidBillOverdue":           {http.StatusTooManyRequests, "PrepaidBillOverdue", "PrepaidBillOverdue", "The prepaid bill is overdue."},
	"PostpaidBillOverdue":          {http.StatusTooManyRequests, "PostpaidBillOverdue", "PostpaidBillOverdue", "The postpaid bill is overdue."},
	"BudgetLimitExceeded":          {http.StatusTooManyRequests, "BudgetLimitExceeded", "BudgetLimitExceeded", "The budget configured in Budget Management has been exhausted. You will be unable to make further API calls until the budget limit is increased or reset."},
	"AllocationQuota.FreeTierOnly": {http.StatusForbidden, "AllocationQuota.FreeTierOnly", "AllocationQuota.FreeTierOnly", "The free tier of the model has been exhausted. If you wish to continue access the model on a paid basis, please disable the \"use free tier only\" mode in the management console."},
	"CommodityNotPurchased":        {http.StatusTooManyRequests, "CommodityNotPurchased", "CommodityNotPurchased", "Commodity has not purchased yet."},
	"AccessDenied":                 {http.StatusForbidden, "AccessDenied", "AccessDenied", "Access denied by API-Key restrictions."},
	"AccessDenied.Unpurchased":     {http.StatusForbidden, "AccessDenied.Unpurchased", "AccessDenied.Unpurchased", "Access to model denied. Please make sure you are eligible for using the model."},
	"ModelNotFound":                {http.StatusNotFound, "ModelNotFound", invalidRequest, "Model can not be found."},
	"model_not_found":              {http.StatusNotFound, "model_not_found", invalidRequest, "The model " + Model + " does not exist or you do not have access to it."},
	"DataInspectionFailed":         {http.StatusBadRequest, "DataInspectionFailed", "data_inspection_failed", "Output data may contain inappropriate content."},
	"data_inspection_failed":       {http.StatusBadRequest, "data_inspection_failed", "data_inspection_failed", "Input text data may contain inappropriate content."},
	"IPInfringementSuspect":        {http.StatusBadRequest, "IPInfringementSuspect", "IPInfringementSuspect", "Input data is suspected of being involved in IP infringement."},
	"Throttling.RateQuota":         {http.StatusTooManyRequests, "Throttling.RateQuota", "Throttling.RateQuota", "Requests rate limit exceeded, please try again later."},
	"LimitRequests":                {http.StatusTooManyRequests, "LimitRequests", "limit_requests", "You exceeded your current requests list."},
	"limit_requests":               {http.StatusTooManyRequests, "limit_requests", "limit_requests", "You have exceeded your request limit."},
	"Throttling.BurstRate":         {http.StatusTooManyRequests, "Throttling.BurstRate", "limit_burst_rate", "Request rate increased too quickly. To ensure system stability, please adjust your client logic to scale requests more smoothly over time."},
	"Throttling.Concurrency":       {http.StatusTooManyRequests, "Throttling.Concurrency", "Throttling.Concurrency", "Too many concurrent requests."},
	"Throttling.AllocationQuota":   {http.StatusTooManyRequests, "Throttling.AllocationQuota", "insufficient_quota", "Allocated quota exceeded, please increase your quota limit."},
	"insufficient_quota":           {http.StatusTooManyRequests, "insufficient_quota", "insufficient_quota", "You exceeded your current quota, please check your plan and billing details."},
	"free-quota-exhausted":         {http.StatusTooManyRequests, "insufficient_quota", "insufficient_quota", "Free allocated quota exceeded."},
	"InternalError":                {http.StatusInternalServerError, "InternalError", "InternalError", "An internal error has occured, please try again later or contact service support."},
	"ServiceUnavailable":           {http.StatusServiceUnavailable, "ServiceUnavailable", "ServiceUnavailable", "The service is temporarily unavailable, please try again later."},
}

// scenarioErrors names the documented error each failure scenario answers.
var scenarioErrors = map[fakeupstream.Scenario]string{
	fakeupstream.ScenarioInvalidKey:          "invalid_api_key",
	fakeupstream.ScenarioInsufficientBalance: "Arrearage",
	fakeupstream.ScenarioKeyQuota:            "AllocationQuota.FreeTierOnly",
	fakeupstream.ScenarioQuotaExceeded:       "insufficient_quota",
	fakeupstream.ScenarioRateLimit:           "limit_requests",
	fakeupstream.ScenarioForbidden:           "AccessDenied.Unpurchased",
	fakeupstream.ScenarioModelNotFound:       "model_not_found",
	fakeupstream.ScenarioServiceUnavailable:  "ServiceUnavailable",
	fakeupstream.ScenarioServerError:         "InternalError",
	fakeupstream.ScenarioTaskFailed:          "DataInspectionFailed",
}

// Version is the Bailian compatible-mode/v1 fake.
func Version() fakeupstream.Version {
	return fakeupstream.Version{
		Provider: "bailian", API: "compatible-mode-v1", Prefix: Prefix, Official: OfficialBase,
		Endpoints: endpoints, Handler: newHandler,
	}
}

// fileState is the picture a response_format=url answer names.
type fileState struct {
	scenario      fakeupstream.Scenario
	expiredIssues int
	spec          fakeupstream.PictureSpec
	weight        fakeupstream.PictureWeight
}

type handler struct {
	env *fakeupstream.Env

	mu       sync.Mutex
	requests int
	files    map[string]fileState
	// kept is the size of the reference pictures files holds.
	kept int
}

func newHandler(env *fakeupstream.Env) (http.Handler, error) {
	h := &handler{env: env, files: map[string]fileState{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /images/generations", h.generate)
	mux.HandleFunc("GET /files/{name}", h.getFile)
	return mux, nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	raw, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func writeError(w http.ResponseWriter, status int, code, kind, message, param string) {
	object := map[string]any{"message": message, "type": kind, "param": nil, "code": code}
	if param != "" {
		object["param"] = param
	}
	writeJSON(w, status, map[string]any{"error": object})
}

func (h *handler) writeDocumented(w http.ResponseWriter, key string) {
	entry, ok := documentedErrors[key]
	if !ok {
		writeError(w, http.StatusBadRequest, "InvalidParameter", invalidRequest, "the fake does not know the documented error "+key, "")
		return
	}
	if entry.status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", h.env.RetryAfterSeconds())
	}
	writeError(w, entry.status, entry.code, entry.kind, entry.message, "")
}

// refusal is a 400 InvalidParameter for one field.
type refusal struct{ param, detail string }

type generationRequest struct {
	fields map[string]json.RawMessage

	prompt         string
	urlAnswer      bool
	width, height  int
	count          int
	references     int
	transparent    bool
	consistentEdit bool
}

// decode reads one field; an absent field keeps the target. A field of the
// wrong JSON type, null included, is refused.
func (request *generationRequest) decode(name, kind string, target any) *refusal {
	raw, given := request.fields[name]
	if !given {
		return nil
	}
	if string(raw) == "null" || json.Unmarshal(raw, target) != nil {
		return &refusal{name, name + " must be " + kind}
	}
	return nil
}

func (request *generationRequest) validate() *refusal {
	if bad := request.decode("prompt", "a string", &request.prompt); bad != nil {
		return bad
	}
	if strings.TrimSpace(request.prompt) == "" {
		return &refusal{"prompt", "Field 'prompt' is required"}
	}
	for _, name := range []string{"negative_prompt", "mask", "stream"} {
		if _, given := request.fields[name]; given {
			return &refusal{name, name + " is not supported by " + Model}
		}
	}
	format, size, mode := "url", "", "agent"
	seed, extend, thinking, watermark := 0, true, true, false
	request.count = 1
	for _, bad := range []*refusal{
		request.decode("response_format", "a string", &format),
		request.decode("size", "a string", &size),
		request.decode("n", "an integer", &request.count),
		request.decode("seed", "an integer", &seed),
		request.decode("prompt_extend", "a boolean", &extend),
		request.decode("prompt_extend_mode", "a string", &mode),
		request.decode("enable_thinking", "a boolean", &thinking),
		request.decode("watermark", "a boolean", &watermark),
		request.decode("force_rgba", "a boolean", &request.transparent),
		request.decode("consistent_edit", "a boolean", &request.consistentEdit),
	} {
		if bad != nil {
			return bad
		}
	}
	switch {
	case format != "url" && format != "b64_json":
		return &refusal{"response_format", "response_format must be url or b64_json"}
	case request.count < 1 || request.count > maxCount:
		return &refusal{"n", fmt.Sprintf("n must be between 1 and %d", maxCount)}
	case format == "b64_json" && request.count != 1:
		return &refusal{"n", "n must be 1 when response_format is b64_json"}
	case seed < 0 || seed > maxSeed:
		return &refusal{"seed", fmt.Sprintf("seed must be between 0 and %d", maxSeed)}
	case mode != "direct" && mode != "agent":
		return &refusal{"prompt_extend_mode", "prompt_extend_mode must be direct or agent"}
	case request.transparent && request.consistentEdit:
		return &refusal{"force_rgba", "force_rgba and consistent_edit are mutually exclusive"}
	}
	request.urlAnswer = format == "url"
	if bad := request.resolveSize(size); bad != nil {
		return bad
	}
	if bad := request.readReferences(); bad != nil {
		return bad
	}
	if request.consistentEdit && request.references == 0 {
		return &refusal{"consistent_edit", "consistent_edit requires image"}
	}
	return nil
}

func (request *generationRequest) resolveSize(size string) *refusal {
	if size == "" || size == "auto" {
		size = defaultAutoSize
	}
	width, height, ok := fakeupstream.ParseSize(size)
	switch {
	case !ok:
		return &refusal{"size", "size must be auto or WIDTHxHEIGHT"}
	case width*height < minSizePixels || width*height > maxSizePixels:
		return &refusal{"size", fmt.Sprintf("the total pixels of %dx%d must be between 512x512 and 2048x2048", width, height)}
	case width > maxSizeRatio*height || height > maxSizeRatio*width:
		return &refusal{"size", fmt.Sprintf("the aspect ratio of %dx%d must be between 1:8 and 8:1", width, height)}
	}
	request.width, request.height = width, height
	return nil
}

func (request *generationRequest) readReferences() *refusal {
	raw, given := request.fields["image"]
	if !given {
		return nil
	}
	var values []string
	var single string
	switch {
	case string(raw) == "null":
		return &refusal{"image", "image must not be null"}
	case json.Unmarshal(raw, &single) == nil:
		values = []string{single}
	case json.Unmarshal(raw, &values) != nil:
		return &refusal{"image", "image must be a string or an array of strings"}
	}
	if len(values) == 0 || len(values) > maxReferences {
		return &refusal{"image", fmt.Sprintf("image must hold 1 to %d images, got %d", maxReferences, len(values))}
	}
	for index, value := range values {
		if detail := request.checkReference(value); detail != "" {
			return &refusal{"image", fmt.Sprintf("image[%d] %s", index, detail)}
		}
	}
	request.references = len(values)
	return nil
}

// checkReference applies the documented limits to one reference picture. A URL
// is not fetched.
func (request *generationRequest) checkReference(value string) string {
	if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return ""
	}
	header, encoded, found := strings.Cut(strings.TrimPrefix(value, "data:image/"), ";base64,")
	if !strings.HasPrefix(value, "data:image/") || !found ||
		!slices.Contains([]string{"jpeg", "jpg", "png", "bmp", "tiff", "webp", "gif"}, header) {
		return "must be an http(s) URL or data:{MIME_type};base64,{base64_data} in a supported format"
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "is not valid base64"
	}
	if len(data) > maxReferenceBytes {
		return "is larger than 10MB"
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	switch {
	case err != nil:
		return "could not be decoded"
	case config.Width > maxReferenceEdge || config.Height > maxReferenceEdge:
		return fmt.Sprintf("is %dx%d: width and height must be between 1 and %d pixels", config.Width, config.Height, maxReferenceEdge)
	case config.Width > maxReferenceRatio*config.Height || config.Height > maxReferenceRatio*config.Width:
		return fmt.Sprintf("is %dx%d: the aspect ratio must not exceed %d:1", config.Width, config.Height, maxReferenceRatio)
	case request.consistentEdit && hasAlpha(data):
		// The page asks for RGB references here and does not say what happens
		// otherwise; the fake refuses so a missing flatten cannot pass unseen.
		return "must be an RGB image when consistent_edit is true"
	}
	return ""
}

// hasAlpha reports whether a picture has any pixel that is not opaque.
func hasAlpha(data []byte) bool {
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	if opaque, ok := picture.(interface{ Opaque() bool }); ok {
		return !opaque.Opaque()
	}
	return false
}

func (h *handler) nextRequestID() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.requests++
	return fmt.Sprintf("fa4e0000-0000-4000-8000-%012d", h.requests)
}

func (h *handler) generate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("x-request-id", h.nextRequestID())
	scenario := fakeupstream.ScenarioOf(r)
	if scenario == fakeupstream.ScenarioInvalidKey || fakeupstream.BearerKey(r) == "" {
		h.writeDocumented(w, "invalid_api_key")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if key := strings.TrimSpace(r.Header.Get(UpstreamCodeHeader)); key != "" {
		h.writeDocumented(w, key)
		return
	}
	if h.env.Intercept(w, r, fakeupstream.PhaseCreate, func(w http.ResponseWriter, _ *http.Request, scenario fakeupstream.Scenario) {
		if key := scenarioErrors[scenario]; key != "" {
			h.writeDocumented(w, key)
			return
		}
		h.writeDocumented(w, "InternalError")
	}) {
		return
	}
	request := generationRequest{fields: map[string]json.RawMessage{}}
	if err == nil && json.Unmarshal(raw, &request.fields) != nil {
		err = errors.New("the request body is not a JSON object")
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "InvalidParameter", invalidRequest, err.Error(), "")
		return
	}
	var model string
	if bad := request.decode("model", "a string", &model); bad != nil || model == "" {
		writeError(w, http.StatusBadRequest, "InvalidParameter", invalidRequest, "Field 'model' is required", "model")
		return
	}
	if model != Model {
		writeError(w, http.StatusNotFound, "model_not_found", invalidRequest,
			"The model "+model+" does not exist or you do not have access to it.", "")
		return
	}
	if bad := request.validate(); bad != nil {
		writeError(w, http.StatusBadRequest, "InvalidParameter", invalidRequest, bad.detail, bad.param)
		return
	}
	switch scenario {
	case fakeupstream.ScenarioLostResponse:
		fakeupstream.AbortConnection(w)
		return
	case fakeupstream.ScenarioTaskFailed, fakeupstream.ScenarioForbidden, fakeupstream.ScenarioModelNotFound,
		fakeupstream.ScenarioServiceUnavailable, fakeupstream.ScenarioQuotaExceeded:
		h.writeDocumented(w, scenarioErrors[scenario])
		return
	}
	h.answer(w, r, scenario, &request)
}

func (h *handler) answer(w http.ResponseWriter, r *http.Request, scenario fakeupstream.Scenario, request *generationRequest) {
	reference := fakeupstream.FirstReference(request.fields["image"])
	references, _ := json.Marshal(request.fields["image"])
	spec := fakeupstream.PictureSpec{
		Format: "png", Width: request.width, Height: request.height, Transparent: request.transparent,
		Prompt: request.prompt, Reference: reference,
		Mark: fakeupstream.RequestMark([]byte(Model), []byte(request.prompt), references),
	}
	weight := h.env.PictureWeightOf(r, request.prompt, request.width, request.height)
	data := make([]any, 0, maxCount)
	for index := range request.count {
		spec.Variant = index
		if request.urlAnswer {
			id := h.keep(fileState{scenario: scenario, expiredIssues: fakeupstream.ExpiredIssues(r), spec: spec, weight: weight})
			data = append(data, map[string]any{"url": h.env.SignArtifactURL(
				fmt.Sprintf("%s%s/files/%s.png?Expires=%d", h.env.ArtifactOriginFor(r), Prefix, id, time.Now().Unix()+artifactLifeSeconds),
				scenario, h.env.IssueArtifactURLs(id))})
			continue
		}
		file, err := fakeupstream.WeightedPicture(spec, weight)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if scenario == fakeupstream.ScenarioArtifactCorrupt {
			file.Data = fakeupstream.Corrupt(file.Data)
		}
		data = append(data, map[string]any{"b64_json": base64.StdEncoding.EncodeToString(file.Data)})
	}
	tier := "1k"
	if request.width*request.height > meteredAs2KAbove {
		tier = "2k"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"created": time.Now().Unix(),
		"data":    data,
		"usage": map[string]any{
			"output_width": request.width, "output_height": request.height,
			"input_image_count": request.references, "input_image_type": "qima_input_" + tier,
			"output_image_count": request.count, "output_image_type": "qima_output_" + tier,
		},
	})
}

// keep remembers a picture for its signed URL. Past maxKeptReferences the earlier
// files lose their reference picture and are drawn from their prompt alone.
func (h *handler) keep(state fileState) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.kept += len(state.spec.Reference); h.kept > maxKeptReferences {
		for id, file := range h.files {
			file.spec.Reference = ""
			h.files[id] = file
		}
		h.kept = len(state.spec.Reference)
	}
	id := fmt.Sprintf("fake-image-%d", len(h.files)+1)
	h.files[id] = state
	return id
}

func (h *handler) getFile(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	state, known := h.files[strings.TrimSuffix(r.PathValue("name"), ".png")]
	h.mu.Unlock()
	if !known || state.scenario == fakeupstream.ScenarioArtifactNotFound {
		http.NotFound(w, r)
		return
	}
	if fakeupstream.ArtifactURLExpired(r, state.scenario, state.expiredIssues) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>AccessDenied</Code><Message>Request has expired.</Message></Error>`)
		return
	}
	file, err := fakeupstream.WeightedPicture(state.spec, state.weight)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if state.scenario == fakeupstream.ScenarioArtifactCorrupt {
		file.Data = fakeupstream.Corrupt(file.Data)
	}
	w.Header().Set("Content-Type", file.MediaType)
	w.Header().Set("Content-Length", fmt.Sprint(len(file.Data)))
	_, _ = w.Write(file.Data)
}
