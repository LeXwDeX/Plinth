package geminiimagesv1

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

//go:embed testdata/gemini-images-v1-*.candidate.json
var sampleFS embed.FS

var sampleFiles = func() []string {
	names, err := fs.Glob(sampleFS, "testdata/gemini-images-v1-*.candidate.json")
	if err != nil || len(names) == 0 {
		panic("gemini/images-v1: no committed samples")
	}
	return names
}()

// Prefix is where this version is mounted (<fake>/gemini/images/v1). No Catalog
// Offering reaches it since #1124 (Gemini 3 Pro Image was removed): it is the
// contract fixture of the chat/completions image format, reached by tests that
// declare their own connection (catalogtest.LoadDefaultWithGeminiChatImages).
const Prefix = "/gemini/images/v1"

// samplePrefix is the path prefix the official gateway uses; the committed
// samples record it.
const samplePrefix = "/v1"

const (
	// docsRoot is the gateway vendor's page for this OpenAI-compatible contract
	// (chat completions plus eca_image_config). It is login-gated, so it is a
	// pointer rather than a public reference; see the endpoint Note.
	docsRoot = "https://doc.model-store.ai/ai-gateway/model/api-detail?code=api-chat-completions1"
	// docsChecked is the date the documentation links and the public Gemini API
	// errors page were checked.
	docsChecked = "2026-11-25"
	// errorsURL is the public page the fault answers' error vocabulary follows
	// (moved from ai.google.dev to aistudio.google.com).
	errorsURL = "https://aistudio.google.com/docs/api-errors"
	// imageDocsURL is the public image generation guide the size table follows.
	imageDocsURL = "https://aistudio.google.com/docs/image-generation"
)

// Test-only error selectors. X-Fake-Error-Code makes the next request answer
// one documented upstream error code; X-Fake-Error-Status overrides its HTTP
// status (400 when absent). A stack whose requests cannot carry extra headers
// selects the same pair with the API key "fake-error-[<status>-]<code>".
const (
	ErrorCodeHeader   = "X-Fake-Error-Code"
	ErrorStatusHeader = "X-Fake-Error-Status"
	errorKeyPrefix    = fakeupstream.KeyPrefix + "error-"
)

// Test-only weight selector. X-Fake-Response-Bytes makes the picture of a
// success answer at least that many bytes (padded with a comment segment the
// decoders skip), the way a real 4K answer is several megabytes where the
// fake's flat picture is a few hundred kilobytes; a stack whose requests cannot
// carry extra headers selects it with the API key "fake-response-bytes-<n>".
// The selectors are shared with the other image fakes (fakeupstream weight.go:
// also a noise filler, the prompt marker [[fake:picture-bytes:<n>]] and the
// stack-wide weight, #629). The weight is capped at MaxResponseBytes so a
// request cannot ask the fake for an arbitrary allocation.
const (
	ResponseBytesHeader = fakeupstream.PictureBytesHeader
	MaxResponseBytes    = fakeupstream.MaxPictureBytes
)

// maxReferences is the documented limit of reference pictures per prompt
// (Gemini 3 Pro Image: 14). The Catalog declares the same number.
const maxReferences = 14

// pictureSizes is the output size of each aspect ratio at 1K, 2K and 4K for
// gemini-3-pro-image. The ten ratios and the three uppercase sizes are
// documented (imageDocsURL; "1k" is rejected). The pixel table was checked
// against the official table on 2026-11-25: the page publishes it for Nano
// Banana 2.1 and says 3.1 Flash Image and 3 Pro Image share the same sizes.
// It is still unverified against the gateway until the real 16:9 4K and 3:4
// 1K probes run, so the sizes stay constructed.
var pictureSizes = map[string][3][2]int{
	"1:1":  {{1024, 1024}, {2048, 2048}, {4096, 4096}},
	"2:3":  {{848, 1264}, {1696, 2528}, {3392, 5056}},
	"3:2":  {{1264, 848}, {2528, 1696}, {5056, 3392}},
	"3:4":  {{896, 1200}, {1792, 2400}, {3584, 4800}},
	"4:3":  {{1200, 896}, {2400, 1792}, {4800, 3584}},
	"4:5":  {{928, 1152}, {1856, 2304}, {3712, 4608}},
	"5:4":  {{1152, 928}, {2304, 1856}, {4608, 3712}},
	"9:16": {{768, 1376}, {1536, 2752}, {3072, 5504}},
	"16:9": {{1376, 768}, {2752, 1536}, {5504, 3072}},
	"21:9": {{1584, 672}, {3168, 1344}, {6336, 2688}},
}

// imageSizes orders the three documented image_size values; the upper-case K is
// part of the value.
var imageSizes = []string{"1K", "2K", "4K"}

// FixedReasoning is the fixed reasoning text of every picture response.
const FixedReasoning = "Fake upstream reasoning."

const unauthorizedBody = "unauthorized\n"

var endpoints = []fakeupstream.Endpoint{
	{Method: "POST", Path: "/chat/completions", Evidence: fakeupstream.EvidenceReal, Sample: "POST /v1/chat/completions",
		DocURL: docsRoot, CheckedAt: docsChecked,
		Note: "the gateway's OpenAI-compatible chat completion with modalities [text,image]: the picture comes back as a data URI in choices[0].message.content[].image_url.url. The real text-to-image sample is a JPEG, the image-to-image one a PNG, and the fake answers the same formats at the size eca_image_config names (aspect_ratio among the ten ratios 1:1 2:3 3:2 3:4 4:3 4:5 5:4 9:16 16:9 21:9 and image_size 1K, 2K or 4K with an upper-case K, default 1:1 at 1K; the pixel table of each pair matches the official table of " + imageDocsURL + " (checked " + docsChecked + ") but is constructed for the gateway, see pictureSizes). A value outside those sets answers a constructed 400 invalid_request and more than 14 reference pictures a constructed 416 out_of_range (the official codes of " + errorsURL + "): whether the real gateway refuses or silently ignores them is not recorded (the free probe is planned), so the refusal is a conservative guess to be settled by the real round. " + ResponseBytesHeader + " (or the key fake-response-bytes-<n>) pads the picture to a real 4K weight for response-limit and timeout tests. 400 invalid_text_request and 401 text/plain are real samples. No public official documentation exists for this gateway contract (the vendor page at DocURL is login-gated and redirects to its catalog); the only structural evidence is the committed real gateway samples. The fault answers (quota-exceeded, forbidden and permission-denied as 403 permission_denied, model-not-found, service-unavailable, task-failed as the generation-blocked code prohibited_content at 400, the 402/500 vocabulary and the " + ErrorCodeHeader + "/" + ErrorStatusHeader + " override) are constructed-from-docs from " + errorsURL + " (checked " + docsChecked + ") and the real gateway envelope; none was observed on the gateway. The page gives the generation-blocked codes no HTTP status, so the 400 is the fake's own; content-filtered (a 200 with finish_reason content_filter) is not on the page and cannot be confirmed from the documents" + " " + fakeupstream.RequestMarkNote},
}

// Version is the Gemini image (OpenAI-compatible gateway) /v1 fake.
func Version() fakeupstream.Version {
	return fakeupstream.Version{
		Provider: "gemini", API: "images-v1", Prefix: Prefix, Official: OfficialBase,
		Endpoints: endpoints, Handler: newHandler,
	}
}

type handler struct {
	env *fakeupstream.Env
	// ok is the text-to-image success body, edit the success body of a request
	// that carries a reference picture (it also reports service_tier and the
	// picture's prompt tokens).
	ok, edit map[string]any
	invalid  map[string]any
}

func newHandler(env *fakeupstream.Env) (http.Handler, error) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		return nil, err
	}
	h := &handler{env: env}
	for _, exchange := range samples.Find("POST "+samplePrefix+"/chat/completions", "") {
		if exchange.Response.Body.Encoding != "json" {
			continue
		}
		body, err := fakeupstream.JSONBody(exchange)
		if err != nil {
			return nil, err
		}
		switch exchange.Response.Status {
		case http.StatusOK:
			if strings.Contains(string(exchange.Request.Body.JSON), `"image_url"`) {
				h.edit = body
			} else {
				h.ok = body
			}
		case http.StatusBadRequest:
			h.invalid = body
		}
	}
	if h.ok == nil || h.edit == nil || h.invalid == nil {
		return nil, errors.New("gemini/images-v1 sample lacks a text success, an edit success or a 400 exchange")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /chat/completions", h.complete)
	return mux, nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	raw, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(raw, '\n'))
}

func (h *handler) errorBody(code, message string) map[string]any {
	body := fakeupstream.Clone(h.invalid)
	if object, ok := body["error"].(map[string]any); ok {
		object["code"], object["message"] = code, message
	}
	return body
}

// errorMessages are the documented descriptions of the codes the fake answers
// (errorsURL, checked docsChecked);
// insufficient_quota uses OpenAI's wording because the gateway is
// OpenAI-compatible. Other codes get a fixed message of the fake's own.
var errorMessages = map[string]string{
	"api_error":           "Unexpected server-side error.",
	"cancelled":           "The client cancelled the request before it completed.",
	"deadline_exceeded":   "Request did not finish within its deadline.",
	"insufficient_quota":  "You exceeded your current quota, please check your plan and billing details.",
	"invalid_request":     "The request is malformed or has invalid parameters.",
	"model_not_found":     "The specified model does not exist.",
	"out_of_range":        "A parameter is outside its allowed range.",
	"parameter_unknown":   "The request includes an unrecognized parameter.",
	"payment_required":    "Prepay credit balance is exhausted.",
	"permission_denied":   "Your API key lacks permission for this resource, or your project is restricted or requires verification or billing changes.",
	"prohibited_content":  "The request was blocked for prohibited content.",
	"quota_exceeded":      "You have exceeded your daily quota.",
	"rate_limit_exceeded": "You have exceeded the per-minute or per-second request or token limit.",
	"service_unavailable": "Service temporarily overloaded or down.",
	"too_many_requests":   "Too many requests were made in a short period.",
	"unimplemented":       "The operation or feature is not supported.",
}

func errorMessage(code string) string {
	if message, ok := errorMessages[code]; ok {
		return message
	}
	return "The upstream answered the documented error " + code + "."
}

// quotaExceededBody mirrors the gateway's committed weekly-quota sample
// (internal/providers/httpjson/quota_test.go, gatewayWeeklyQuotaSample): a 429
// whose error.type is quota_exceeded and which carries the quota object. It is
// not a rate limit, so it has no Retry-After. The values are fixed like every
// fake value; the answer itself is constructed and was not observed on the
// gateway.
func quotaExceededBody() map[string]any {
	return map[string]any{"error": map[string]any{
		"code":    "quota_exceeded",
		"message": "Quota exceeded (weekly). Limit: $100.00, used: $101.21. Resets at 2026-11-09T00:00:00Z",
		"quota": map[string]any{
			"dimension":  "weekly",
			"group_name": "API",
			"limit_usd":  100,
			"resets_at":  "2026-11-09T00:00:00Z",
			"scope":      "model_group",
			"used_usd":   101.20632699999999,
		},
		"type": "quota_exceeded",
	}}
}

// render writes a constructed gateway error for the scenarios Intercept
// handles. The codes follow the public Gemini API errors page; the envelope is
// the real 400 sample's.
func (h *handler) render(w http.ResponseWriter, _ *http.Request, scenario fakeupstream.Scenario) {
	status, code := http.StatusInternalServerError, "api_error"
	switch scenario {
	case fakeupstream.ScenarioInsufficientBalance:
		status, code = http.StatusPaymentRequired, "payment_required"
	case fakeupstream.ScenarioKeyQuota:
		status, code = http.StatusPaymentRequired, "insufficient_quota"
	case fakeupstream.ScenarioRateLimit:
		status, code = http.StatusTooManyRequests, "rate_limit_exceeded"
		w.Header().Set("Retry-After", h.env.RetryAfterSeconds())
	}
	writeJSON(w, status, h.errorBody(code, errorMessage(code)))
}

// requestedError reads the test-only error selector: the X-Fake-Error-Code
// header (with an optional X-Fake-Error-Status) or the API key
// "fake-error-[<status>-]<code>". It is answered like a fault, right after
// authentication.
func requestedError(r *http.Request) (code string, status int, ok bool) {
	if code = strings.TrimSpace(r.Header.Get(ErrorCodeHeader)); code != "" {
		return code, errorStatus(r.Header.Get(ErrorStatusHeader)), true
	}
	rest, found := strings.CutPrefix(fakeupstream.BearerKey(r), errorKeyPrefix)
	if !found || rest == "" {
		return "", 0, false
	}
	if len(rest) > 4 && rest[3] == '-' && isDigits(rest[:3]) {
		if parsed, err := strconv.Atoi(rest[:3]); err == nil && parsed >= 400 && parsed <= 599 && rest[4:] != "" {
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

func isDigits(value string) bool {
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return value != ""
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, unauthorizedBody)
}

type completionRequest struct {
	Model    string            `json:"model"`
	Messages []json.RawMessage `json:"messages"`
	// ImageConfig is the gateway's eca_image_config object; it stays raw so a
	// value of the wrong type is refused instead of read as empty.
	ImageConfig map[string]json.RawMessage `json:"eca_image_config"`
}

// referenceCount counts the picture parts (type image_url) of every message.
func (r completionRequest) referenceCount() int {
	count := 0
	for _, raw := range r.Messages {
		var message struct {
			Content []struct {
				Type string `json:"type"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &message) != nil {
			continue // a plain-text content string carries no picture
		}
		for _, part := range message.Content {
			if part.Type == "image_url" {
				count++
			}
		}
	}
	return count
}

// firstReference is the bytes of the first picture part that is a data URI, or
// "" (a remote address is not fetched).
func (r completionRequest) firstReference() string {
	for _, raw := range r.Messages {
		var message struct {
			Content []struct {
				Type     string `json:"type"`
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &message) != nil {
			continue
		}
		for _, part := range message.Content {
			if part.Type != "image_url" {
				continue
			}
			if data, ok := fakeupstream.DecodeDataURI(part.ImageURL.URL); ok {
				return string(data)
			}
		}
	}
	return ""
}

// imageConfig reads eca_image_config: the aspect ratio and size the request
// asks for ("1:1" and "1K" when it asks for none, the documented defaults), or
// the refusal of a value outside the documented sets.
//
// Whether the real gateway refuses such a value or silently ignores it is not
// recorded (the free probe with aspect_ratio 7:1 is planned, matrix I18), so
// the refusal and its wording are constructed; the codes are the official
// invalid_request (400) and out_of_range (416) of errorsURL, which the
// Catalog's error_mapping reads as invalid input.
func (r completionRequest) imageConfig() (aspect string, sizeIndex int, bad *refusal) {
	aspect, sizeIndex = "1:1", 0
	read := func(name string) (string, bool, *refusal) {
		raw, present := r.ImageConfig[name]
		if !present || string(raw) == "null" {
			return "", false, nil
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return "", true, &refusal{http.StatusBadRequest, "invalid_request", "Invalid value at 'eca_image_config." + name + "': expected a string.", name}
		}
		return value, true, nil
	}
	ratio, present, bad := read("aspect_ratio")
	if bad != nil {
		return "", 0, bad
	}
	if present {
		if _, known := pictureSizes[ratio]; !known {
			return "", 0, &refusal{http.StatusBadRequest, "invalid_request", "Invalid value '" + ratio + "' at 'eca_image_config.aspect_ratio': supported values are 1:1, 2:3, 3:2, 3:4, 4:3, 4:5, 5:4, 9:16, 16:9 and 21:9.", "aspect_ratio"}
		}
		aspect = ratio
	}
	size, present, bad := read("image_size")
	if bad != nil {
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
			return "", 0, &refusal{http.StatusBadRequest, "invalid_request", "Invalid value '" + size + "' at 'eca_image_config.image_size': supported values are 1K, 2K and 4K (the K is upper-case).", "image_size"}
		}
	}
	return aspect, sizeIndex, nil
}

// refusal is a constructed gateway error for a value the documented contract
// rejects: 400 invalid_request for a value outside a set, 416 out_of_range for
// a count beyond its limit.
type refusal struct {
	status               int
	code, message, param string
}

// promptText is the text of every message (a plain string content or the text
// parts), where a prompt marker may appear.
func (r completionRequest) promptText() string {
	var text strings.Builder
	for _, raw := range r.Messages {
		var plain struct {
			Content string `json:"content"`
		}
		if json.Unmarshal(raw, &plain) == nil {
			text.WriteString(plain.Content)
			text.WriteByte('\n')
			continue
		}
		var parts struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &parts) != nil {
			continue
		}
		for _, part := range parts.Content {
			if part.Type == "text" {
				text.WriteString(part.Text)
				text.WriteByte('\n')
			}
		}
	}
	return text.String()
}

// hasReference reports whether a message carries a picture part.
func (r completionRequest) hasReference() bool {
	for _, message := range r.Messages {
		if strings.Contains(string(message), `"image_url"`) {
			return true
		}
	}
	return false
}

func (h *handler) complete(w http.ResponseWriter, r *http.Request) {
	if fakeupstream.BearerKey(r) == "" || fakeupstream.ScenarioOf(r) == fakeupstream.ScenarioInvalidKey {
		unauthorized(w)
		return
	}
	if code, status, ok := requestedError(r); ok {
		writeJSON(w, status, h.errorBody(code, errorMessage(code)))
		return
	}
	if h.env.Intercept(w, r, fakeupstream.PhaseCreate, h.render) {
		return
	}
	var request completionRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&request); err != nil || len(request.Messages) == 0 || strings.TrimSpace(request.Model) == "" {
		writeJSON(w, http.StatusBadRequest, h.invalid)
		return
	}
	aspect, sizeIndex, bad := request.imageConfig()
	if bad == nil && request.referenceCount() > maxReferences {
		bad = &refusal{http.StatusRequestedRangeNotSatisfiable, "out_of_range", fmt.Sprintf("Too many reference images: at most %d are accepted, got %d.", maxReferences, request.referenceCount()), "messages"}
	}
	if bad != nil {
		writeJSON(w, bad.status, h.errorBody(bad.code, bad.message))
		return
	}
	scenario := fakeupstream.ScenarioOf(r)
	switch scenario {
	case fakeupstream.ScenarioQuotaExceeded:
		writeJSON(w, http.StatusTooManyRequests, quotaExceededBody())
		return
	case fakeupstream.ScenarioForbidden, fakeupstream.ScenarioPermissionDenied:
		// The official 403 code is permission_denied; the page has no forbidden.
		writeJSON(w, http.StatusForbidden, h.errorBody("permission_denied", errorMessage("permission_denied")))
		return
	case fakeupstream.ScenarioModelNotFound:
		writeJSON(w, http.StatusNotFound, h.errorBody("model_not_found", errorMessage("model_not_found")))
		return
	case fakeupstream.ScenarioServiceUnavailable:
		writeJSON(w, http.StatusServiceUnavailable, h.errorBody("service_unavailable", errorMessage("service_unavailable")))
		return
	case fakeupstream.ScenarioLostResponse:
		fakeupstream.AbortConnection(w)
		return
	case fakeupstream.ScenarioTaskFailed:
		// prohibited_content is the official generation-blocked code (the page
		// has no content_policy_violation, OpenAI's word). The page gives the
		// blocked codes no HTTP status; 400 is the fake's own.
		writeJSON(w, http.StatusBadRequest, h.errorBody("prohibited_content", errorMessage("prohibited_content")))
		return
	}
	template := h.ok
	if request.hasReference() {
		template = h.edit
	}
	body := fakeupstream.Clone(template)
	body["model"] = request.Model
	message, hasMessage := fakeupstream.DigMap(body, "choices", 0, "message")
	if hasMessage {
		message["reasoning_content"] = FixedReasoning
	}
	// A filtered answer is a successful completion without a picture: the
	// gateway reports it in finish_reason (OpenAI vocabulary) instead of an
	// error status (#139). The official errors page does not mention
	// finish_reason content_filter, so the documents cannot confirm it.
	if scenario == fakeupstream.ScenarioContentFiltered {
		if choice, ok := fakeupstream.DigMap(body, "choices", 0); ok {
			choice["finish_reason"] = "content_filter"
		}
		if hasMessage {
			message["content"] = []any{}
		}
		writeJSON(w, http.StatusOK, body)
		return
	}
	// The picture is drawn at the size the aspect ratio and image_size name. The
	// recorded text-to-image answer is a JPEG and the image-to-image one a PNG,
	// so the fake answers the same formats.
	dimensions := pictureSizes[aspect][sizeIndex]
	format := "jpeg"
	if request.hasReference() {
		format = "png"
	}
	weight := h.env.PictureWeightOf(r, request.promptText(), dimensions[0], dimensions[1])
	// Different requests answer different bytes, the same request the same
	// bytes again: the mark (fakeupstream.RequestMark) is the model and the
	// compacted messages (prompt and reference pictures); the aspect ratio and
	// size already change the drawn picture.
	messages, _ := json.Marshal(request.Messages)
	file, err := fakeupstream.WeightedPicture(fakeupstream.PictureSpec{Format: format, Width: dimensions[0], Height: dimensions[1],
		Prompt: request.promptText(), Reference: request.firstReference(),
		Mark: fakeupstream.RequestMark([]byte(request.Model), messages)}, weight)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := file.Data
	if scenario == fakeupstream.ScenarioArtifactCorrupt {
		data = fakeupstream.Corrupt(data)
	}
	if hasMessage {
		if content, ok := message["content"].([]any); ok && len(content) > 0 {
			if part, ok := content[0].(map[string]any); ok {
				if image, ok := part["image_url"].(map[string]any); ok {
					image["url"] = "data:" + file.MediaType + ";base64," + base64.StdEncoding.EncodeToString(data)
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, body)
}
