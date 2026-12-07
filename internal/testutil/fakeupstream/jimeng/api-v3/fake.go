package jimengapiv3

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	_ "golang.org/x/image/webp"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

//go:embed testdata/jimeng-api-v3-*.candidate.json
var sampleFS embed.FS

var sampleFiles = func() []string {
	names, err := fs.Glob(sampleFS, "testdata/jimeng-api-v3-*.candidate.json")
	if err != nil || len(names) == 0 {
		panic("jimeng/api-v3: no committed samples")
	}
	return names
}()

// Prefix is where this version is mounted: the stack's JIMENG_BASE_URL points
// at <fake>/jimeng (Plinth appends api/v3/images/generations).
const Prefix = "/jimeng/api/v3"

// samplePrefix is the path prefix the official API uses; the committed samples
// record it.
const samplePrefix = "/api/v3"

const (
	docsRoot      = "https://docs.volcengine.com/docs/82379/1541523"
	errorDocsRoot = "https://docs.volcengine.com/docs/82379/1299023"
	// docs55Root is the Seedream 5.5 guide and docs55API its parameter page
	// (#819); both are the current official Ark pages, read 2026-12-03.
	docs55Root    = "https://docs.volcengine.com/docs/ark/seedream-5-5?lang=zh"
	docs55API     = "https://docs.volcengine.com/docs/ark/image-generation-api?lang=zh"
	captured      = "2026-10-29"
	docsChecked   = "2026-11-25"
	docs55Checked = "2026-12-03"
)

var endpoints = []fakeupstream.Endpoint{
	{Method: "POST", Path: "/images/generations", Evidence: fakeupstream.EvidenceReal, Sample: "POST /api/v3/images/generations",
		DocURL: docsRoot, CheckedAt: docsChecked,
		Note: "response_format b64_json answers an inline picture, url a signed TOS URL (both real samples); 401 AuthenticationError and 400 MissingParameter are real samples. The picture is a JPEG drawn at the requested size (an explicit WxH, the model's resolution words as squares, 2048x2048 when omitted) and data[].size reports it; the committed samples only ask for 2048x2048, so other sizes are constructed. The documented parameter contract is enforced with constructed 400 InvalidParameter answers that reuse the real envelope (param names the field; the real wording is not recorded, the free probe with size 1024x1024 is planned): size per model (Seedream 4.0 as documented: WxH with 921600 to 16777216 total pixels, or 1K, 2K or 4K; every other model keeps the 4.5 rules, which the current page no longer covers and only a secondary source gives: 3686400 to 16777216 total pixels, or 2K or 4K; both with a ratio of at most 16), response_format (url or b64_json), sequential_image_generation (auto or disabled), max_images (1 to 15, never clamped, only checked for group generation), at most 14 reference images (4.0 and 4.5), reference plus generated pictures at most 15 (the default max_images shrinks to the room left), and every readable reference picture (data URI) at least 15 pixels on each side, ratio at most 16, at most 6000x6000 pixels and 30 MB. The sequential generation fields (sequential_image_generation, sequential_image_generation_options.max_images, usage.generated_images) and the per-picture data[].error follow " + docsRoot + " (checked " + docsChecked + "); a content-policy refusal, the 403/404/408/429/5xx answers and the documented-code channel (" + UpstreamCodeHeader + ", now including the reason-suffixed content-safety, risk-detection, model-access (InvalidEndpointOrModel.ModelIDAccessDisabled), OperationDenied.ServiceOverdue and RequestBurstTooFast codes; 429 codes carry a constructed Retry-After the documents do not confirm) are constructed from " + errorDocsRoot + " (checked " + docsChecked + ") and reuse the real error envelope; on that channel InputTextSensitiveContentDetected, OutputImageSensitiveContentDetected and ModelAccountIpmRateLimitExceeded answer the table's English message (read 2026-12-03), the other codes a constructed generic message. " + GeneratedImagesHeader + " makes a group answer carry fewer pictures than max_images (constructed). Seedream 5.5 (doubao-seedream-5-5-*, #819) follows " + docs55Root + " and " + docs55API + " (checked " + docs55Checked + "): the words 1K, 1.5K and 2K (squares), WxH of 921600 to 8294400 total pixels with a ratio of at most 16, at most 10 reference pictures, no group generation (sequential_image_generation auto answers 400 InvalidParameter; whether the real service refuses or ignores it is not recorded), output_format png (default) or jpeg and background auto, transparent or opaque (transparent with jpeg is refused; a transparent background draws an RGBA PNG), with data[].output_format and data[].background echoed, usage with input_images, generated_images, output_tokens (sum of width x height / 256, rounded down) and an equal total_tokens, safety_identifier echoed, base64 references limited to the lowercase jpeg, png, webp, bmp, tiff, gif, heic and heif (InvalidImageURL.InvalidFormat otherwise, and for an uppercase data: scheme or a data URI without ;base64, or with empty or undecodable data; constructed); stream, layer_decomposition, optimize_prompt_options and watermark are not simulated; the refusal wording is constructed. One real 5.5 sample (2026-12-07, a direct local probe transcribed without the picture bytes, not through the platform task chain) covers a 1024x1024 PNG text-to-image (200: model, created in epoch seconds, data[].size equal to the requested size, output_format png, background opaque, an 8-bit RGB PNG, usage input_images 0, generated_images 1, output_tokens and total_tokens 4096) and two free probes: 5.5 without prompt answers 400 MissingParameter with param \"prompt\" and error.type \"BadRequest\" (the fake answers the recorded body for a 5.5 model; 4.5 keeps the 2026-10-29 sample, param empty), and doubao-seedream-4-5 answers 404 InvalidEndpointOrModel.NotFound with error.type \"Not Found\", an empty param and the message \"The model or endpoint <model> does not exist or you do not have access to it. Request id: [redacted]\" (the 4.5 model has been stopped upstream since 2026-11-24, #930: the fake answers that recorded 404 for a Seedream 4.5 request, text-to-image and image-to-image alike, echoing the requested model name, and checks it before the prompt like the free probe, which sent no prompt; the image-to-image 404 is constructed from the text-to-image probe, since no image-to-image request was probed; VersionWithLegacySeedream45 turns the 404 off and restores the former 4.5 pictures for the tests that keep the 4.5 baseline; a documented-code header and the scenarios answered before the request body is checked (invalid-key, rate-limit, server-error, timeout, insufficient-balance, key-quota) still win over it, while the model-not-found, forbidden, service-unavailable, quota-exceeded, task-failed and lost-response scenarios win over it only for a request that passes the parameter checks: an invalid 4.5 request carrying one of them answers the 400 of those checks). The code channel (InvalidEndpointOrModel.NotFound) and the model-not-found scenario answer the same recorded envelope with the requested model's name in the message (the request body is read first; a body without a model, or no JSON body, names the placeholder model " + unknownModel + "; the message wording for any model other than the sampled 4.5 one, and the placeholder, are constructed from the sample); the other 404 codes keep a constructed generic message. Everything else about 5.5 (image-to-image, other sizes and formats, a transparent background, response_format url, group and error wording, rate limits, moderation) is still constructed. " + UpstreamCodeHeader + ": " + ClosedEndpointCode + " answers the real 400 of 2026-11-29 (error.type \"Bad Request\", param empty; the sample is transcribed from the live regression record of doubao-seedream-4-5, its request id redacted and its request bodies rebuilt; when the service answers it is not known). The header answers it for every model, but no sample records it for Seedream 4.0 or 5.5 (constructed there)" + " " + fakeupstream.RequestMarkNote},
	{Method: "GET", Path: "/files/{name}", Evidence: fakeupstream.EvidenceConstructed, DocURL: docsRoot, CheckedAt: captured,
		Note: "the signed picture host is not part of the API; this route serves the fixed JPEG a response_format=url answer names. An expired URL answers the 403 JSON body the official TOS host returned for a URL past its X-Tos-Expires (observed 2026-10-29 by moving X-Tos-Date into the past)"},
}

// UpstreamCodeHeader names one documented Ark error code the request should be
// answered with, so tests can reach codes no X-Fake-Scenario word covers. It
// wins over the scenario; an unknown value answers 400 InvalidParameter.
const UpstreamCodeHeader = "X-Fake-Upstream-Code"

// ClosedEndpointCode is the refusal the real service answered both
// text-to-image and image-to-image with on 2026-11-29 (the dev-test live 2D
// regression; samples testdata/jimeng-api-v3-closed-endpoint-*-2026-11-29): HTTP
// 400 {"error":{"code":"InvalidEndpoint.ClosedEndpoint","message":"The request
// targeted an endpoint that is currently closed or temporarily unavailable.
// Request id: <id>","param":"","type":"Bad Request"}}. It is not in the
// official error table, and when the service answers it (account, region,
// model activation) is not known. UpstreamCodeHeader with this code answers the
// recorded body; without the header nothing changes.
const ClosedEndpointCode = "InvalidEndpoint.ClosedEndpoint"

// GeneratedImagesHeader makes a group-generation answer carry fewer pictures
// than max_images, the way the model may stop early (the answer is still 200 and
// usage.generated_images counts the pictures made). Whether the real service
// does this, and how often, is not recorded (the group probe is planned), so the
// behavior is constructed. It never raises the count above what was asked.
const GeneratedImagesHeader = "X-Fake-Generated-Images"

// documentedCodes maps the codes of the official Ark reasoning error table
// (errorDocsRoot, checked docsChecked) to the HTTP status and error.type it
// gives them. The catalog's jimeng-images connection declares the first eight
// and the suffixed, risk-detection and model-access codes at the end; the rest
// are the authentication, refusal, timeout, unavailable and rate-limit answers
// an image request can meet.
var documentedCodes = map[string]struct {
	status int
	kind   string
}{
	"AccountOverdueError":                 {http.StatusForbidden, "Forbidden"},
	"QuotaExceeded":                       {http.StatusTooManyRequests, "TooManyRequests"},
	"SetLimitExceeded":                    {http.StatusTooManyRequests, "TooManyRequests"},
	"InputTextSensitiveContentDetected":   {http.StatusBadRequest, "BadRequest"},
	"InputImageSensitiveContentDetected":  {http.StatusBadRequest, "BadRequest"},
	"OutputTextSensitiveContentDetected":  {http.StatusBadRequest, "BadRequest"},
	"OutputImageSensitiveContentDetected": {http.StatusBadRequest, "BadRequest"},
	"SensitiveContentDetected":            {http.StatusBadRequest, "BadRequest"},
	"AuthenticationError":                 {http.StatusUnauthorized, "Unauthorized"},
	"InvalidParameter":                    {http.StatusBadRequest, "BadRequest"},
	// error.type is "Not Found" (with a space) in the real 404 of 2026-12-07
	// (testdata/jimeng-api-v3-seedream-5-5-*), unlike the table's NotFound.
	"InvalidEndpointOrModel.NotFound": {http.StatusNotFound, "Not Found"},
	"ModelNotOpen":                    {http.StatusNotFound, "NotFound"},
	"RequestTimeout":                  {http.StatusRequestTimeout, "RequestTimeout"},
	"OperationDenied.ServiceNotOpen":  {http.StatusForbidden, "Forbidden"},
	// An overdue account balance; the Catalog reads it like AccountOverdueError.
	"OperationDenied.ServiceOverdue":            {http.StatusForbidden, "Forbidden"},
	"AccessDenied":                              {http.StatusForbidden, "Forbidden"},
	"ServiceConnectionRefused":                  {http.StatusServiceUnavailable, "ServiceUnavailable"},
	"NoAvailableService":                        {http.StatusServiceUnavailable, "ServiceUnavailable"},
	"InternalServiceError":                      {http.StatusInternalServerError, "InternalServerError"},
	"RateLimitExceeded.EndpointRPMExceeded":     {http.StatusTooManyRequests, "TooManyRequests"},
	"RateLimitExceeded.EndpointTPMExceeded":     {http.StatusTooManyRequests, "TooManyRequests"},
	"RateLimitExceeded.EndpointFlexTPMExceeded": {http.StatusTooManyRequests, "TooManyRequests"},
	"AccountRateLimitExceeded":                  {http.StatusTooManyRequests, "TooManyRequests"},
	"ModelAccountRpmRateLimitExceeded":          {http.StatusTooManyRequests, "TooManyRequests"},
	"ServerOverloaded":                          {http.StatusTooManyRequests, "TooManyRequests"},
	// The reason-suffixed content-safety codes, the risk-detection codes and
	// the model-access codes the Catalog's jimeng-images mapping already
	// declares (#487; the official table read 2026-11-24).
	"InputTextSensitiveContentDetected.PolicyViolation":     {http.StatusBadRequest, "BadRequest"},
	"InputTextSensitiveContentDetected.PrivacyInformation":  {http.StatusBadRequest, "BadRequest"},
	"InputImageSensitiveContentDetected.PolicyViolation":    {http.StatusBadRequest, "BadRequest"},
	"InputImageSensitiveContentDetected.PrivacyInformation": {http.StatusBadRequest, "BadRequest"},
	"OutputImageSensitiveContentDetected.PolicyViolation":   {http.StatusBadRequest, "BadRequest"},
	"OutputImageSensitiveContentDetected.DeepFake":          {http.StatusBadRequest, "BadRequest"},
	"InputImageRiskDetection":                               {http.StatusBadRequest, "BadRequest"},
	"OutputImageRiskDetection":                              {http.StatusBadRequest, "BadRequest"},
	// The risk-detection service itself failed (message "Internal error."):
	// the Catalog reads it as a retryable upstream failure.
	"ContentSecurityDetectionError": {http.StatusBadRequest, "BadRequest"},
	// The official table names the model-ID access refusal with its
	// InvalidEndpointOrModel prefix (checked 2026-11-25).
	"InvalidEndpointOrModel.ModelIDAccessDisabled": {http.StatusNotFound, "NotFound"},
	"UnsupportedModel": {http.StatusNotFound, "NotFound"},
	// The 429 family of the official table. RequestBurstTooFast (a sudden
	// request burst tripped the protection) is the newest; the others are the
	// per-account limits an image request can meet (IPM is images per minute).
	"RequestBurstTooFast":                         {http.StatusTooManyRequests, "TooManyRequests"},
	"ModelAccountTpmRateLimitExceeded":            {http.StatusTooManyRequests, "TooManyRequests"},
	"ModelAccountFlexTpmRateLimitExceeded":        {http.StatusTooManyRequests, "TooManyRequests"},
	"APIAccountRpmRateLimitExceeded":              {http.StatusTooManyRequests, "TooManyRequests"},
	"ModelAccountIpmRateLimitExceeded":            {http.StatusTooManyRequests, "TooManyRequests"},
	"ModelAccountTpdRateLimitExceeded":            {http.StatusTooManyRequests, "TooManyRequests"},
	"ModelAccountConcurrentRequestsLimitExceeded": {http.StatusTooManyRequests, "TooManyRequests"},
}

// officialMessages are the English messages the official error table
// (errorDocsRoot, read 2026-12-03) gives these codes, word for word except that
// the request-ID placeholder the table appends to InputTextSensitiveContentDetected
// is left out; the other codes keep a generic message
// because the real wording is not recorded. The IPM code is the one a Seedream
// 5.5 caller meets at 50 images per minute (docs55API: the account-and-model
// limit in images per minute).
var officialMessages = map[string]string{
	"ModelAccountIpmRateLimitExceeded":    "IPM (Images Per Minute) limit of the model is exceeded.",
	"InputTextSensitiveContentDetected":   "The request failed because the input text may contain sensitive information.",
	"OutputImageSensitiveContentDetected": "The request failed because the output image may contain sensitive information.",
}

// unknownModel is the model name the 404 message carries when the request
// names none (or no JSON body at all): the real wording needs a name, and what
// the service says then is not recorded.
const unknownModel = "unknown-model"

// retiredModel reports whether the model is one the real service has stopped:
// Seedream 4.5 (doubao-seedream-4-5-<date>), taken down on 2026-11-24 and
// answering 404 InvalidEndpointOrModel.NotFound since (probe of 2026-12-07).
func retiredModel(model string) bool {
	return strings.Contains(model, "seedream-4-5")
}

// failureAnswer returns how generate answers a scenario that renders its own
// failure instead of a picture once the request passes the parameter checks, or
// nil for any other scenario. It is the one list of those scenarios: generate
// also asks it before the 404 of a retired model, so a valid request that asks
// for one of these failures gets it whatever the model (an invalid one still
// gets the 400 of the parameter checks).
func (h *handler) failureAnswer(scenario fakeupstream.Scenario, model string) func(http.ResponseWriter) {
	switch scenario {
	case fakeupstream.ScenarioLostResponse:
		return fakeupstream.AbortConnection
	case fakeupstream.ScenarioTaskFailed:
		return func(w http.ResponseWriter) {
			writeJSON(w, http.StatusBadRequest, errorBody(h.invalid, "BadRequest", "OutputImageSensitiveContentDetected",
				"the generated image may contain sensitive information and has been blocked"))
		}
	case fakeupstream.ScenarioForbidden, fakeupstream.ScenarioModelNotFound,
		fakeupstream.ScenarioServiceUnavailable, fakeupstream.ScenarioQuotaExceeded:
		return func(w http.ResponseWriter) { h.render(w, scenario, model) }
	}
	return nil
}

// Version is the Jimeng (Volcengine Ark) api/v3 fake. Like the real service it
// answers a Seedream 4.5 request with the recorded 404 (#930).
func Version() fakeupstream.Version {
	return version(false)
}

// VersionWithLegacySeedream45 is Version with the retired Seedream 4.5 still
// drawing pictures, as before #930. Only tests that keep the real 4.5 samples as
// their baseline (the Adapter's group output, JPEG delivery and 4K size paths,
// which Seedream 5.5 does not use) and the replay of the 4.5 alignment profile
// (registry.AlignmentHandler) may use it; the default stack, the smoke run and
// every other test use Version.
func VersionWithLegacySeedream45() fakeupstream.Version {
	return version(true)
}

func version(legacy45 bool) fakeupstream.Version {
	return fakeupstream.Version{
		Provider: "jimeng", API: "api-v3", Prefix: Prefix, Official: OfficialBase,
		Endpoints: endpoints, Handler: func(env *fakeupstream.Env) (http.Handler, error) { return newHandler(env, legacy45) },
	}
}

// fileState is what a response_format=url answer remembers about its picture.
type fileState struct {
	scenario      fakeupstream.Scenario
	expiredIssues int
	// width, height and variant are the picture the URL names, weight the
	// byte count a test asked for (#629).
	width, height, variant int
	weight                 fakeupstream.PictureWeight
	format                 string
	transparent            bool
	// mark tells this request's picture apart from another request's
	// (fakeupstream.RequestMark).
	mark string
}

type handler struct {
	env     *fakeupstream.Env
	ok      map[string]any
	url     map[string]any
	invalid map[string]any
	denied  map[string]any
	// closed is the recorded 400 InvalidEndpoint.ClosedEndpoint answer
	// (ClosedEndpointCode).
	closed map[string]any
	// ok55 and missing55 are the real Seedream 5.5 answers of 2026-12-07
	// (testdata/jimeng-api-v3-seedream-5-5-*): the 200 of a 1024x1024 PNG
	// text-to-image and the 400 MissingParameter of a request without prompt
	// (param "prompt", type "BadRequest"). The 4.5 samples keep serving the
	// other models.
	ok55, missing55 map[string]any
	// notFound is the real 404 InvalidEndpointOrModel.NotFound of the stopped
	// Seedream 4.5 (2026-12-07, same file); its message names notFoundModel, the
	// model the sampled request sent, which notFoundBody swaps for the requested
	// one.
	notFound      map[string]any
	notFoundModel string
	// legacy45 answers Seedream 4.5 requests with a picture again, as the fake
	// did before the model was retired (VersionWithLegacySeedream45).
	legacy45 bool

	mu    sync.Mutex
	files map[string]fileState
}

func newHandler(env *fakeupstream.Env, legacy45 bool) (http.Handler, error) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		return nil, err
	}
	h := &handler{env: env, files: map[string]fileState{}, legacy45: legacy45}
	for _, exchange := range samples.Find("POST "+samplePrefix+"/images/generations", "") {
		body, err := fakeupstream.JSONBody(exchange)
		if err != nil {
			return nil, err
		}
		if limitsFor(sampleModel(exchange.Request.Body.JSON)).v55 {
			// Only the inline 200 and the MissingParameter 400 are bound, so a
			// later 5.5 sample (a URL answer, another refusal) cannot silently
			// replace these templates; a second inline 200 or MissingParameter
			// 400 is refused rather than chosen by file order.
			object, _ := body["error"].(map[string]any)
			switch {
			case exchange.Response.Status == http.StatusOK && !strings.Contains(string(exchange.Response.Body.JSON), `"url"`):
				if h.ok55 != nil {
					return nil, errors.New("jimeng/api-v3 samples hold more than one inline Seedream 5.5 200; choose the template explicitly")
				}
				h.ok55 = body
			case exchange.Response.Status == http.StatusBadRequest && object != nil && object["code"] == "MissingParameter":
				if h.missing55 != nil {
					return nil, errors.New("jimeng/api-v3 samples hold more than one Seedream 5.5 MissingParameter 400; choose the template explicitly")
				}
				h.missing55 = body
			}
			continue
		}
		switch exchange.Response.Status {
		case http.StatusNotFound:
			// Only the stopped 4.5 model has a 404 sample; a second one is
			// refused rather than chosen by file order.
			if h.notFound != nil {
				return nil, errors.New("jimeng/api-v3 samples hold more than one 404; choose the template explicitly")
			}
			h.notFound, h.notFoundModel = body, sampleModel(exchange.Request.Body.JSON)
		case http.StatusOK:
			if strings.Contains(string(exchange.Response.Body.JSON), `"url"`) {
				h.url = body
			} else {
				h.ok = body
			}
		case http.StatusBadRequest:
			if object, _ := body["error"].(map[string]any); object != nil && object["code"] == ClosedEndpointCode {
				h.closed = body
			} else {
				h.invalid = body
			}
		case http.StatusUnauthorized:
			h.denied = body
		}
	}
	if h.ok == nil || h.url == nil || h.invalid == nil || h.denied == nil || h.closed == nil || h.ok55 == nil || h.missing55 == nil || h.notFound == nil {
		return nil, errors.New("jimeng/api-v3 sample lacks an inline, a URL, a 400, a 401, a 404, the closed-endpoint or a Seedream 5.5 200 or 400 exchange")
	}
	if object, _ := h.notFound["error"].(map[string]any); h.notFoundModel == "" || object == nil ||
		!strings.Contains(fmt.Sprint(object["message"]), h.notFoundModel) {
		return nil, errors.New("jimeng/api-v3 404 sample does not name the requested model in its message")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /images/generations", h.generate)
	mux.HandleFunc("GET /files/{name}", h.getFile)
	return mux, nil
}

// sampleModel is the "model" a sampled request body names ("" when it names
// none).
func sampleModel(raw json.RawMessage) string {
	var body struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(raw, &body)
	return body.Model
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	raw, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(raw, '\n'))
}

// errorBody clones the real error envelope with another code and message.
func errorBody(template map[string]any, kind, code, message string) map[string]any {
	body := fakeupstream.Clone(template)
	if object, ok := body["error"].(map[string]any); ok {
		object["code"], object["message"], object["type"] = code, message, kind
	}
	return body
}

// notFoundBody is the recorded 404 InvalidEndpointOrModel.NotFound with the
// requested model in its message ("unknown-model" when the request names none).
func (h *handler) notFoundBody(model string) map[string]any {
	body := fakeupstream.Clone(h.notFound)
	if model = strings.TrimSpace(model); model == "" {
		model = unknownModel
	}
	if object, ok := body["error"].(map[string]any); ok {
		object["message"] = strings.ReplaceAll(fmt.Sprint(object["message"]), h.notFoundModel, model)
	}
	return body
}

// render answers a failure scenario; model is the model the request names.
func (h *handler) render(w http.ResponseWriter, scenario fakeupstream.Scenario, model string) {
	status, kind, code, message := http.StatusInternalServerError, "InternalServerError", "InternalServiceError", "internal service error"
	switch scenario {
	case fakeupstream.ScenarioInsufficientBalance:
		status, kind, code, message = http.StatusForbidden, "Forbidden", "AccountOverdueError", "the account is in arrears; recharge it before calling the service"
	case fakeupstream.ScenarioKeyQuota:
		status, kind, code, message = http.StatusTooManyRequests, "TooManyRequests", "QuotaExceeded", "the API key quota is exhausted"
	case fakeupstream.ScenarioQuotaExceeded:
		status, kind, code, message = http.StatusTooManyRequests, "TooManyRequests", "SetLimitExceeded", "the account has reached its set usage limit"
	case fakeupstream.ScenarioRateLimit:
		status, kind, code, message = http.StatusTooManyRequests, "TooManyRequests", "RateLimitExceeded.EndpointRPMExceeded", "the request rate limit is exceeded"
		w.Header().Set("Retry-After", h.env.RetryAfterSeconds())
	case fakeupstream.ScenarioForbidden:
		status, kind, code, message = http.StatusForbidden, "Forbidden", "AccessDenied", "the request is denied access to the requested resource"
	case fakeupstream.ScenarioModelNotFound:
		writeJSON(w, http.StatusNotFound, h.notFoundBody(model))
		return
	case fakeupstream.ScenarioServiceUnavailable:
		status, kind, code, message = http.StatusServiceUnavailable, "ServiceUnavailable", "NoAvailableService", "no available service"
	}
	writeJSON(w, status, errorBody(h.invalid, kind, code, message))
}

// renderDocumentedCode answers one code of the official error table with the
// status and type the table gives it.
func (h *handler) renderDocumentedCode(w http.ResponseWriter, code, model string) {
	entry, ok := documentedCodes[code]
	if !ok {
		writeJSON(w, http.StatusBadRequest, errorBody(h.invalid, "BadRequest", "InvalidParameter",
			"the fake does not know the documented upstream code "+code))
		return
	}
	// A rate-limit answer tells the caller when to come back, like the
	// rate-limit scenario does. The exhausted-quota codes are not rate limits:
	// waiting does not help, so they carry no Retry-After. The header itself is
	// constructed (the official table names none).
	if entry.status == http.StatusTooManyRequests && code != "QuotaExceeded" && code != "SetLimitExceeded" {
		w.Header().Set("Retry-After", h.env.RetryAfterSeconds())
	}
	if code == "InvalidEndpointOrModel.NotFound" {
		writeJSON(w, entry.status, h.notFoundBody(model))
		return
	}
	message := "the documented upstream error " + code
	if official, ok := officialMessages[code]; ok {
		message = official
	}
	writeJSON(w, entry.status, errorBody(h.invalid, entry.kind, code, message))
}

type generationRequest struct {
	Model                            string          `json:"model"`
	Prompt                           string          `json:"prompt"`
	ResponseFormat                   string          `json:"response_format"`
	Size                             string          `json:"size"`
	Image                            json.RawMessage `json:"image"`
	OutputFormat                     string          `json:"output_format"`
	Background                       string          `json:"background"`
	SafetyIdentifier                 string          `json:"safety_identifier"`
	SequentialImageGeneration        string          `json:"sequential_image_generation"`
	SequentialImageGenerationOptions struct {
		MaxImages *int `json:"max_images"`
	} `json:"sequential_image_generation_options"`
}

const (
	// defaultMaxImages and maxImagesLimit are the documented default and upper
	// bound of sequential_image_generation_options.max_images (range [1, 15]).
	defaultMaxImages = 15
	maxImagesLimit   = 15
	// Reference pictures plus generated pictures total at most 15; the limit of
	// reference pictures alone depends on the model (modelLimits).
	maxTotalImages = 15
	// The documented upper bounds of a WxH size, shared by Seedream 4.0 and
	// 4.5: total pixels at most 16777216 (4096x4096) and an aspect ratio
	// between 1/16 and 16. The lower bound and the resolution words depend on
	// the model (modelLimits); the model picks the aspect ratio of a word
	// itself, which the fake draws as a square.
	maxSizePixels = 16_777_216
	maxSizeRatio  = 16
	defaultSize   = "2048x2048"
	// The documented bounds of a reference picture: each side above 14 pixels,
	// aspect ratio 1/16 to 16, at most 6000x6000 pixels, at most 30 MB.
	minReferenceSide = 15
	maxReferencePix  = 36_000_000
	maxReferenceSize = 30_000_000
)

// referenceFormats55 are the picture formats the Seedream 5.5 page lists for
// reference images (docs55API, checked docs55Checked).
var referenceFormats55 = []string{"jpeg", "png", "webp", "bmp", "tiff", "gif", "heic", "heif"}

// refusal is a constructed 400 InvalidParameter for a value the documented
// contract rejects. The real answer's wording for these is not recorded (the
// free probe with size 1024x1024 is planned); the envelope is the real 400's.
//
// code, when set, names a documented code of the error table instead of
// InvalidParameter (message is then the table's wording, and no param).
type refusal struct{ param, detail, code, message string }

// modelLimits are the size and reference rules that differ between the
// Seedream models the Catalog registers. The official page (docsRoot, checked
// docsChecked) gives Seedream 4.0 the words 1K, 2K and 4K, a WxH of at least
// 921600 pixels (1280x720) and at most 14 reference pictures. The page no
// longer covers 4.5: its rules (the words 2K and 4K, at least 3686400 pixels,
// that is 2560x1440, and 14 reference pictures) come from a secondary source
// only, and they stay the fake's rules for every model that is not 4.0.
//
// Seedream 5.5 (#819) follows the current official pages: the words 1K, 1.5K
// and 2K (no 4K), a WxH of 921600 to 8294400 total pixels (2880x2880, 3840x2160
// for 16:9), at most 10 reference pictures, no group generation (the fields are
// 4.0 only), and the new output_format (png by default, or jpeg) and background
// (auto, transparent or opaque) fields.
type modelLimits struct {
	// words maps each resolution word to the side of the square the fake draws.
	words              map[string]int
	wordList           string
	minSizePixels      int
	maxSizePixels      int
	maxReferenceImages int
	// v55 marks the Seedream 5.5 rules: no group generation, the output_format
	// and background fields, and a PNG answer by default.
	v55 bool
}

var (
	seedream40Limits = modelLimits{
		words: map[string]int{"1K": 1024, "2K": 2048, "4K": 4096}, wordList: "1K, 2K, 4K",
		minSizePixels: 921_600, maxSizePixels: maxSizePixels, maxReferenceImages: 14,
	}
	seedream45Limits = modelLimits{
		words: map[string]int{"2K": 2048, "4K": 4096}, wordList: "2K, 4K",
		minSizePixels: 3_686_400, maxSizePixels: maxSizePixels, maxReferenceImages: 14,
	}
	seedream55Limits = modelLimits{
		words: map[string]int{"1K": 1024, "1.5K": 1536, "2K": 2048}, wordList: "1K, 1.5K, 2K",
		minSizePixels: 921_600, maxSizePixels: 8_294_400, maxReferenceImages: 10, v55: true,
	}
)

// limitsFor picks the rules of the requested model: Seedream 4.0 and 5.5 by
// their model IDs (doubao-seedream-4-0-<date>, doubao-seedream-5-5-<date>), the
// 4.5 rules for every other model.
func limitsFor(model string) modelLimits {
	switch {
	case strings.Contains(model, "seedream-4-0"):
		return seedream40Limits
	case strings.Contains(model, "seedream-5-5"):
		return seedream55Limits
	}
	return seedream45Limits
}

// resolveSize turns the size parameter into the pixel size of the picture: an
// explicit WxH, a resolution word of the model (a square) or the documented
// default.
func (limits modelLimits) resolveSize(value string) (width, height int, bad *refusal) {
	value = strings.TrimSpace(value)
	if value == "" {
		width, height, _ = fakeupstream.ParseSize(defaultSize)
		return width, height, nil
	}
	if side, ok := limits.words[value]; ok {
		return side, side, nil
	}
	width, height, ok := fakeupstream.ParseSize(value)
	switch {
	case !ok:
		return 0, 0, &refusal{param: "size", detail: "size must be one of " + limits.wordList + " or WIDTHxHEIGHT in pixels"}
	case width*height < limits.minSizePixels || width*height > limits.maxSizePixels:
		return 0, 0, &refusal{param: "size", detail: fmt.Sprintf("the total pixels of %dx%d must be between %d and %d", width, height, limits.minSizePixels, limits.maxSizePixels)}
	case width > maxSizeRatio*height || height > maxSizeRatio*width:
		return 0, 0, &refusal{param: "size", detail: fmt.Sprintf("the aspect ratio of %dx%d must be between 1/%d and %d", width, height, maxSizeRatio, maxSizeRatio)}
	}
	return width, height, nil
}

// referenceImages reads the image parameter (a string or an array of strings)
// and applies the documented limits to every reference picture it can read.
// A URL is not fetched; a data URI is decoded far enough to read its size. A
// picture whose format the fake cannot read is accepted as it is.
func referenceImages(raw json.RawMessage, maxReferenceImages int, strictFormats bool) (count int, bad *refusal) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return 0, nil
	}
	var values []string
	var single string
	switch {
	case json.Unmarshal(raw, &values) == nil:
	case json.Unmarshal(raw, &single) == nil:
		values = []string{single}
	default:
		return 0, &refusal{param: "image", detail: "image must be a string or an array of strings"}
	}
	if len(values) > maxReferenceImages {
		return 0, &refusal{param: "image", detail: fmt.Sprintf("at most %d reference images are accepted, got %d", maxReferenceImages, len(values))}
	}
	for index, value := range values {
		if bad := checkReferenceImage(index, value, strictFormats); bad != nil {
			return 0, bad
		}
	}
	return len(values), nil
}

func checkReferenceImage(index int, value string, strictFormats bool) *refusal {
	label := fmt.Sprintf("image[%d]", index)
	// Seedream 5.5 documents the data URI as data:image/<format>;base64,...
	// with a lowercase format among jpeg, png, webp, bmp, tiff, gif, heic and
	// heif. The table gives InvalidImageURL.InvalidFormat to a base64 image that
	// is malformed or in an unsupported format; the refusal for an uppercase
	// scheme or format, an unlisted format, a missing ;base64, marker, empty or
	// undecodable data is constructed from it.
	invalidFormat := &refusal{code: "InvalidImageURL.InvalidFormat", message: "Invalid base64 image url"}
	switch {
	case strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://"):
		return nil
	case !strings.HasPrefix(value, "data:image/"):
		if strictFormats && strings.HasPrefix(strings.ToLower(value), "data:") {
			return invalidFormat
		}
		return &refusal{param: "image", detail: label + " must be an http(s) URL or a data:image/<format>;base64,<data> URI"}
	}
	header, encoded, found := strings.Cut(strings.TrimPrefix(value, "data:image/"), ";base64,")
	if strictFormats && (!found || !slices.Contains(referenceFormats55, header)) {
		return invalidFormat
	}
	if !found {
		return &refusal{param: "image", detail: label + " must be a base64 data URI"}
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || (strictFormats && len(data) == 0) {
		if strictFormats {
			return invalidFormat
		}
		return &refusal{param: "image", detail: label + " is not valid base64"}
	}
	if len(data) > maxReferenceSize {
		return &refusal{param: "image", detail: fmt.Sprintf("%s is larger than %d bytes", label, maxReferenceSize)}
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil // a format the fake cannot read: bmp, tiff, heic...
		}
		return &refusal{param: "image", detail: label + " could not be decoded"}
	}
	switch {
	case config.Width < minReferenceSide || config.Height < minReferenceSide:
		return &refusal{param: "image", detail: fmt.Sprintf("%s is %dx%d: each side must be greater than 14 pixels", label, config.Width, config.Height)}
	case config.Width > maxSizeRatio*config.Height || config.Height > maxSizeRatio*config.Width:
		return &refusal{param: "image", detail: fmt.Sprintf("%s is %dx%d: the aspect ratio must be between 1/16 and 16", label, config.Width, config.Height)}
	case config.Width*config.Height > maxReferencePix:
		return &refusal{param: "image", detail: fmt.Sprintf("%s is %dx%d: at most %d pixels are accepted", label, config.Width, config.Height, maxReferencePix)}
	}
	return nil
}

// validate55 applies the Seedream 5.5 rules that 4.0 and 4.5 do not have
// (#819, constructed from docs55API checked docs55Checked): output_format is
// png or jpeg, background is auto, transparent or opaque, a transparent
// background cannot be a jpeg, and group generation is not supported (the page
// gives sequential_image_generation to 4.0 only). How the real service words
// these refusals, or whether it ignores the group fields, is not recorded.
func (request generationRequest) validate55() *refusal {
	switch request.OutputFormat {
	case "", "png", "jpeg":
	default:
		return &refusal{param: "output_format", detail: "output_format must be png or jpeg"}
	}
	switch request.Background {
	case "", "auto", "opaque", "transparent":
	default:
		return &refusal{param: "background", detail: "background must be auto, transparent or opaque"}
	}
	if request.Background == "transparent" && request.OutputFormat == "jpeg" {
		return &refusal{param: "background", detail: "background transparent needs output_format png"}
	}
	if request.SequentialImageGeneration == "auto" {
		return &refusal{param: "sequential_image_generation", detail: "sequential_image_generation is not supported by this model"}
	}
	return nil
}

// pictureFormat is the format of the picture a request gets: Seedream 5.5
// answers PNG unless output_format asks for jpeg, the other models JPEG.
func (request generationRequest) pictureFormat() string {
	if limitsFor(request.Model).v55 && request.OutputFormat != "jpeg" {
		return "png"
	}
	return "jpeg"
}

// validate applies the documented parameter contract and returns the pixel
// size to draw, the number of pictures to answer and the number of reference
// pictures the request carries.
func (request generationRequest) validate() (width, height, count, references int, bad *refusal) {
	if request.ResponseFormat != "" && request.ResponseFormat != "url" && request.ResponseFormat != "b64_json" {
		return 0, 0, 0, 0, &refusal{param: "response_format", detail: "response_format must be url or b64_json"}
	}
	if mode := request.SequentialImageGeneration; mode != "" && mode != "auto" && mode != "disabled" {
		return 0, 0, 0, 0, &refusal{param: "sequential_image_generation", detail: "sequential_image_generation must be auto or disabled"}
	}
	limits := limitsFor(request.Model)
	if limits.v55 {
		if bad := request.validate55(); bad != nil {
			return 0, 0, 0, 0, bad
		}
	}
	width, height, bad = limits.resolveSize(request.Size)
	if bad != nil {
		return 0, 0, 0, 0, bad
	}
	references, bad = referenceImages(request.Image, limits.maxReferenceImages, limits.v55)
	if bad != nil {
		return 0, 0, 0, 0, bad
	}
	if request.SequentialImageGeneration != "auto" {
		return width, height, 1, references, nil
	}
	// max_images only applies to group generation; the documented default
	// (15) leaves room for the reference pictures, which count against the
	// total of 15.
	count = min(defaultMaxImages, maxTotalImages-references)
	if explicit := request.SequentialImageGenerationOptions.MaxImages; explicit != nil {
		if *explicit < 1 || *explicit > maxImagesLimit {
			return 0, 0, 0, 0, &refusal{param: "sequential_image_generation_options.max_images", detail: fmt.Sprintf("max_images must be between 1 and %d", maxImagesLimit)}
		}
		if references+*explicit > maxTotalImages {
			return 0, 0, 0, 0, &refusal{param: "sequential_image_generation_options.max_images", detail: fmt.Sprintf("%d reference images plus %d generated images exceed the total of %d", references, *explicit, maxTotalImages)}
		}
		count = *explicit
	}
	return width, height, count, references, nil
}

func (h *handler) generate(w http.ResponseWriter, r *http.Request) {
	scenario := fakeupstream.ScenarioOf(r)
	if scenario == fakeupstream.ScenarioInvalidKey {
		writeJSON(w, http.StatusUnauthorized, h.denied)
		return
	}
	if fakeupstream.BearerKey(r) == "" {
		writeJSON(w, http.StatusUnauthorized, h.denied)
		return
	}
	// The body is read first: the 404 messages name the requested model. A body
	// that is not JSON answers like one without a model (the 400 below, or the
	// placeholder model name on the 404 paths); a JSON body with a field of the
	// wrong type still reports the fields that did decode, model included.
	var request generationRequest
	err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&request)
	if code := strings.TrimSpace(r.Header.Get(UpstreamCodeHeader)); code == ClosedEndpointCode {
		// The recorded answer as it is (its request id is the sample's
		// placeholder): HTTP 400, error.type "Bad Request" with a space.
		writeJSON(w, http.StatusBadRequest, fakeupstream.Clone(h.closed))
		return
	} else if code != "" {
		h.renderDocumentedCode(w, code, request.Model)
		return
	}
	if h.env.Intercept(w, r, fakeupstream.PhaseCreate, func(w http.ResponseWriter, _ *http.Request, scenario fakeupstream.Scenario) {
		h.render(w, scenario, request.Model)
	}) {
		return
	}
	failure := h.failureAnswer(scenario, request.Model)
	if !h.legacy45 && retiredModel(request.Model) && failure == nil {
		// The stopped Seedream 4.5 (#930). The real probe sent no prompt and still
		// got the 404, so the model is checked before the prompt. A test that
		// asks for another failure keeps it once the request passes the
		// parameter checks below (an invalid one gets their 400).
		writeJSON(w, http.StatusNotFound, h.notFoundBody(request.Model))
		return
	}
	if err != nil || strings.TrimSpace(request.Prompt) == "" {
		if err == nil && limitsFor(request.Model).v55 {
			// The real 5.5 names the missing field (param "prompt").
			writeJSON(w, http.StatusBadRequest, fakeupstream.Clone(h.missing55))
			return
		}
		writeJSON(w, http.StatusBadRequest, h.invalid)
		return
	}
	width, height, count, references, bad := request.validate()
	if bad != nil {
		code, message := "InvalidParameter", "The parameter `"+bad.param+"` specified in the request is not valid: "+bad.detail
		if bad.code != "" {
			code, message = bad.code, bad.message
		}
		refused := errorBody(h.invalid, "BadRequest", code, message)
		if object, ok := refused["error"].(map[string]any); ok && bad.param != "" {
			object["param"] = bad.param
		}
		writeJSON(w, http.StatusBadRequest, refused)
		return
	}
	if failure != nil {
		failure(w)
		return
	}
	template, v55 := h.ok, limitsFor(request.Model).v55
	if v55 {
		template = h.ok55
	}
	if request.ResponseFormat == "url" {
		template = h.url
	}
	body := fakeupstream.Clone(template)
	if v55 {
		// created is epoch seconds (the sample's placeholder), unlike the
		// millisecond-scale placeholder of the 4.5 samples.
		body["created"] = h.ok55["created"]
	}
	if request.Model != "" {
		body["model"] = request.Model
	}
	list, ok := body["data"].([]any)
	if !ok || len(list) == 0 {
		writeJSON(w, http.StatusOK, body)
		return
	}
	prototype, ok := list[0].(map[string]any)
	if !ok {
		writeJSON(w, http.StatusOK, body)
		return
	}
	// ScenarioPartialImages fails one picture of a sequential answer; a request
	// for fewer than two pictures still answers them whole. The slice capacity
	// is the documented maximum, never the request value, so the allocation
	// cannot scale with user input (CodeQL go/overflowing-allocation).
	if request.SequentialImageGeneration == "auto" {
		if limit, err := strconv.Atoi(strings.TrimSpace(r.Header.Get(GeneratedImagesHeader))); err == nil && limit >= 1 {
			count = min(count, limit)
		}
	}
	items := make([]any, 0, maxImagesLimit)
	generated := 0
	weight := h.env.PictureWeightOf(r, request.Prompt, width, height)
	format := request.pictureFormat()
	transparent := limitsFor(request.Model).v55 && request.Background == "transparent"
	// Different requests answer different bytes, the same request the same
	// bytes again: the mark is the content the picture is made from (model,
	// prompt and the compacted reference pictures), so key order, spacing and
	// response_format (inline or URL) do not change it.
	referenceBytes, _ := json.Marshal(request.Image)
	mark := fakeupstream.RequestMark([]byte(request.Model), []byte(request.Prompt), referenceBytes)
	for index := 0; index < count; index++ {
		if scenario == fakeupstream.ScenarioPartialImages && index == 1 {
			// The per-picture error of a partly failed sequential request is
			// documented (code and message only) but not observed; the other
			// pictures keep the real sample's shape.
			items = append(items, map[string]any{"error": map[string]any{
				"code":    "OutputImageSensitiveContentDetected",
				"message": "the generated image may contain sensitive information and has been blocked",
			}})
			continue
		}
		item := fakeupstream.Clone(prototype)
		// The answer reports the size that was drawn (the 2K and 4K words are
		// resolved to pixels, as the real service does).
		item["size"] = fmt.Sprintf("%dx%d", width, height)
		if limitsFor(request.Model).v55 {
			// Seedream 5.5 reports the format and the background it drew (the
			// background is "transparent" or "opaque", never "auto").
			item["output_format"] = format
			item["background"] = "opaque"
			if transparent {
				item["background"] = "transparent"
			}
		}
		if request.ResponseFormat == "url" {
			h.mu.Lock()
			id := fmt.Sprintf("fake-image-%d", len(h.files)+1)
			h.files[id] = fileState{scenario: scenario, expiredIssues: fakeupstream.ExpiredIssues(r), width: width, height: height, variant: index, weight: weight, format: format, transparent: transparent, mark: mark}
			h.mu.Unlock()
			item["url"] = h.env.SignArtifactURL(
				h.env.ArtifactOriginFor(r)+Prefix+"/files/"+id+"."+format+"?X-Tos-Expires=86400", scenario, h.env.IssueArtifactURLs(id))
		} else {
			file, err := fakeupstream.WeightedPicture(fakeupstream.PictureSpec{Format: format, Width: width, Height: height, Variant: index, Transparent: transparent, Mark: mark}, weight)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			data := file.Data
			if scenario == fakeupstream.ScenarioArtifactCorrupt {
				data = fakeupstream.Corrupt(data)
			}
			item["b64_json"] = base64.StdEncoding.EncodeToString(data)
		}
		items = append(items, item)
		generated++
	}
	body["data"] = items
	if limitsFor(request.Model).v55 {
		// The 5.5 page: usage counts input_images, generated_images (only the
		// pictures that were made), output_tokens = sum(width x height) / 256
		// rounded down, and total_tokens equal to it (input tokens are not
		// counted); safety_identifier is echoed back when the request has one.
		tokens := generated * width * height / 256
		body["usage"] = map[string]any{
			"input_images": references, "generated_images": generated,
			"output_tokens": tokens, "total_tokens": tokens,
		}
		if request.SafetyIdentifier != "" {
			body["safety_identifier"] = request.SafetyIdentifier
		}
	} else if request.SequentialImageGeneration == "auto" {
		if usage, ok := body["usage"].(map[string]any); ok {
			usage["generated_images"] = generated
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// expiredBody is the body the official TOS host answered for a signed URL past
// its lifetime (403, observed 2026-10-29); the identifiers are fixed.
const expiredBody = `{"Code":"AccessDenied","RequestId":"fake-request","HostId":"fake-host","Message":"Request has expired","EC":"0002-00000032","ExpiresSeconds":86400,"Expires":"2026-01-02T00:00:00Z","ServerTime":"2026-01-03T00:00:00Z"}`

func (h *handler) getFile(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(strings.TrimSuffix(r.PathValue("name"), ".jpeg"), ".png")
	h.mu.Lock()
	state, known := h.files[id]
	h.mu.Unlock()
	scenario := state.scenario
	if !known || scenario == fakeupstream.ScenarioArtifactNotFound {
		http.NotFound(w, r)
		return
	}
	if fakeupstream.ArtifactURLExpired(r, scenario, state.expiredIssues) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, expiredBody)
		return
	}
	file, err := fakeupstream.WeightedPicture(fakeupstream.PictureSpec{Format: state.format, Width: state.width, Height: state.height, Variant: state.variant, Transparent: state.transparent, Mark: state.mark}, state.weight)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := file.Data
	if scenario == fakeupstream.ScenarioArtifactCorrupt {
		data = fakeupstream.Corrupt(data)
	}
	w.Header().Set("Content-Type", file.MediaType)
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	_, _ = w.Write(data)
}
