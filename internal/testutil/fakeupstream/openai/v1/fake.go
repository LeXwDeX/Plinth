package openaiv1

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/wirefixture"
)

//go:embed testdata/openai-v1*.candidate.json
var sampleFS embed.FS

// sampleFiles are the committed candidates, one per capture of the gateway; the
// newest sample of a route and answer kind is the template, so a re-capture
// changes what the fake answers.
var sampleFiles = func() []string {
	names, err := fs.Glob(sampleFS, "testdata/openai-v1*.candidate.json")
	if err != nil || len(names) == 0 {
		panic("openai/v1: no committed samples")
	}
	return names
}()

// Prefix is where this version is mounted.
const Prefix = "/openai/v1"

// samplePrefix is the path prefix the official API uses; the committed
// sample records it.
const samplePrefix = "/v1"

const (
	// FixedReply and FixedReasoning are the fixed contents of every text
	// completion.
	FixedReply     = "Fake upstream reply."
	FixedReasoning = "Fake upstream reasoning."
	// unauthorizedBody is the gateway's plain-text 401 (a real sample).
	unauthorizedBody = "unauthorized\n"
)

// StreamErrorMarker in the last message of a streaming request makes the fake
// answer HTTP 200 and then end the started stream with an error frame instead
// of a completion chunk, as the official 200 description allows. The shared
// scenario table has no stream-error word, so, like the tool marker, this is a
// fake-only request convention.
const StreamErrorMarker = "[[fake:stream-error]]"

// StreamCutMarker in the last message of a streaming request makes the fake
// answer HTTP 200, stream the opening role chunk and the first part of the
// reply, and then end the response cleanly without a finish_reason and without
// [DONE]: a stream a proxy or the upstream closed before its last chunk (#509).
// The official stream ends every choice with a chunk that carries its
// finish_reason and the stream with data: [DONE]; this one has neither, so a
// client cannot tell it apart from a complete answer by the transport alone.
// A fake-only request convention, like StreamErrorMarker.
const StreamCutMarker = "[[fake:stream-cut]]"

// StreamPlainMarker in the last message of a streaming request makes the fake
// answer HTTP 200 with the non-streamed completion object (application/json)
// instead of an SSE stream, as a gateway that ignores stream=true does (#509).
// A fake-only request convention.
const StreamPlainMarker = "[[fake:stream-plain]]"

// StreamCutPart is the part of FixedReply a cut stream sends before it ends.
const StreamCutPart = "Fake upstream"

// ToolMarkerPrefix triggers a tool call: a request that offers tools and whose
// last message is a user message containing [[fake:tool:NAME {json args}]] is
// answered with a call of the tool NAME. The JSON object is scanned by balanced
// braces, so nested steps/contingencies/parameters work (#251); the arguments
// are replaced with {} when they are not valid JSON. Every other request is
// answered with the fixed text; a request whose last message is a tool result
// always is.
//
// The arguments are the call's arguments, verbatim: the fake fills in nothing and
// drops nothing. That is what makes a real model's imperfect shape reachable
// (#416): a marker that leaves out an optional parameter (the `model` of a
// generation tool, which the platform chooses and no tool schema declares) is
// answered with a call that has no such key, and a value the model typed loosely
// keeps the JSON type it was written with. A scenario that wants the shape a real
// model sent writes it in the marker; nothing here repairs it into a "perfect"
// call.
const ToolMarkerPrefix = "[[fake:tool:"

// ScriptMarkerPrefix starts a scripted multi-round answer:
// [[fake:script:toolA {...}|toolB {...}|done]]. The fake reads the last user
// message and answers with the step at the number of assistant messages with
// tool_calls that follow that user message (0-based): a tool step becomes one
// call, while done or an index past the end becomes the fixed text. A script
// marker takes precedence over [[fake:tool:...]] markers in the same message,
// and the last script marker wins. Steps follow the single-marker argument
// rules: the JSON object is read by balanced braces and invalid JSON becomes
// {}. A step naming a tool the request does not offer answers fixed text.
const ScriptMarkerPrefix = "[[fake:script:"

// SystemContainsMarkerPrefix starts a fake-only request convention: a request
// whose last user message contains [[fake:system-contains TEXT]] is answered
// with "present: TEXT" when any system message contains TEXT, else
// "absent: TEXT". The official model has no such behavior; the marker exists
// so a smoke scenario can assert what the Agent was told without reading the
// server's private prompt.
const SystemContainsMarkerPrefix = "[[fake:system-contains "

var systemContainsMarker = regexp.MustCompile(`\[\[fake:system-contains ([^\]\n]+)\]\]`)

// systemContainsAsk returns the text a marker asks about.
func (r chatRequest) systemContainsAsk() (string, bool) {
	matches := systemContainsMarker.FindAllStringSubmatch(r.lastText(), -1)
	if len(matches) == 0 {
		return "", false
	}
	return strings.TrimSpace(matches[0][1]), true
}

// systemContains reports whether any system message carries the text.
func (r chatRequest) systemContains(text string) bool {
	for _, message := range r.Messages {
		if message.Role != "system" || text == "" {
			continue
		}
		var content string
		if json.Unmarshal(message.Content, &content) == nil && strings.Contains(content, text) {
			return true
		}
	}
	return false
}

// ToolResultsEchoMarker is a fake-only request convention: a request whose
// last message is a tool result and whose last user message contains
// [[fake:echo-tool-results]] is answered with ToolResultsEchoPrefix followed
// by a JSON array of the text of every tool message after that user message,
// in order. The official model has no such behavior; the marker exists so a
// browser acceptance run, which cannot reach the fake's control plane, can
// read what a tool handed back to the model (#630, #632) from the reply the
// conversation shows. A scripted round with steps left, or a round that calls
// a tool, is not an echo.
const ToolResultsEchoMarker = "[[fake:echo-tool-results]]"

// ToolResultsEchoPrefix starts the reply an echo request is answered with.
const ToolResultsEchoPrefix = "tool-results: "

// toolResultsEcho is the echo reply, when the request asks for one.
func (r chatRequest) toolResultsEcho() (string, bool) {
	lastUser := r.lastUserIndex()
	if lastUser < 0 || lastUser == len(r.Messages)-1 || r.Messages[len(r.Messages)-1].Role != "tool" ||
		!strings.Contains(messageText(r.Messages[lastUser].Content), ToolResultsEchoMarker) {
		return "", false
	}
	results := []string{}
	for _, message := range r.Messages[lastUser+1:] {
		if message.Role == "tool" {
			results = append(results, messageText(message.Content))
		}
	}
	encoded, err := json.Marshal(results)
	if err != nil {
		return "", false
	}
	return ToolResultsEchoPrefix + string(encoded), true
}

// PreferencePromptMarker is the fake-only argument convention of the tool
// call markers: {"prompt_from_preferences": true} asks the fake to replace the
// call's prompt with the lines between the system message's preference
// markers. The official model has no such behavior; the marker exists so a
// smoke scenario can assert that the Agent received the stored choices in its
// system prompt and could carry them into the tool prompt, without reading the
// server's private prompt.
const PreferencePromptMarker = "prompt_from_preferences"

// preferenceOpenMarker and preferenceCloseMarker are the framing markers of
// the session preference block (product Schema application.chat.preferences).
const (
	preferenceOpenMarker  = "<<<PREFERENCES>>>"
	preferenceCloseMarker = "<<<END_PREFERENCES>>>"
)

// messageText reads a message content that is either a string or a list of
// text parts.
func messageText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &parts) == nil {
		var all []string
		for _, part := range parts {
			all = append(all, part.Text)
		}
		return strings.Join(all, "\n")
	}
	return ""
}

// preferencePromptArguments builds the tool arguments a
// prompt_from_preferences marker asks for: every item line between the
// preference frame's markers, in prompt order. A request without the block
// yields an empty prompt.
func (r chatRequest) preferencePromptArguments() string {
	var lines []string
	for _, message := range r.Messages {
		if message.Role != "system" {
			continue
		}
		text := messageText(message.Content)
		start := strings.Index(text, preferenceOpenMarker)
		end := strings.Index(text, preferenceCloseMarker)
		if start < 0 || end <= start {
			continue
		}
		block := text[start+len(preferenceOpenMarker) : end]
		for _, line := range strings.Split(block, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "- ") {
				lines = append(lines, strings.TrimSpace(strings.TrimPrefix(line, "- ")))
			}
		}
		break
	}
	arguments, _ := json.Marshal(map[string]string{"prompt": strings.Join(lines, " | ")})
	return string(arguments)
}

// promptFromPreferences reports whether a tool marker asked for the
// preference-derived prompt.
func promptFromPreferences(arguments string) bool {
	var members map[string]json.RawMessage
	if json.Unmarshal([]byte(arguments), &members) != nil {
		return false
	}
	var requested bool
	return json.Unmarshal(members[PreferencePromptMarker], &requested) == nil && requested
}

// ToolMarkerFor builds the marker a test or script puts in a user message.
func ToolMarkerFor(name string, arguments string) string {
	if arguments == "" {
		return "[[fake:tool:" + name + "]]"
	}
	return "[[fake:tool:" + name + " " + arguments + "]]"
}

// docsCheckedAt is the day the constructed fault answers below were checked
// against the official documents; docsErrors is the error-code guide they use.
const (
	docsCheckedAt = "2026-11-08"
	docsErrors    = "https://developers.openai.com/api/docs/guides/error-codes"
)

// endpoints is the version's endpoint table. CheckedAt is the day the fake was
// compared with the live gateway (the samples' capture day); DocURL names the
// protocol reference the gateway claims compatibility with and was not
// re-read for this alignment.
var endpoints = []fakeupstream.Endpoint{
	{Method: "GET", Path: "/models", Evidence: fakeupstream.EvidenceReal, Sample: "GET /v1/models",
		DocURL: "https://platform.openai.com/docs/api-reference/models/list", CheckedAt: "2026-10-29",
		Note: "the model list and the gateway's text/plain 401 are real samples; the invalid-key 401 ErrorResponse is a constructed-from-docs answer built from the OpenAPI ErrorResponse and the error-code guide (" + docsCheckedAt + ")"},
	{Method: "POST", Path: "/chat/completions", Evidence: fakeupstream.EvidenceReal, Sample: "POST /v1/chat/completions",
		DocURL: "https://platform.openai.com/docs/api-reference/chat/create", CheckedAt: "2026-10-29",
		Note: "non-streaming, SSE streaming, tool_calls, reasoning_content and the model_required error are all real samples; the newest one is the 2026-11-23 chat capture (testdata/openai-v1-chat-2026-11-23.candidate.json, five completions of the same model and round), which is the template of every text completion: its usage reports prompt_tokens_details.text_tokens and it carries no system_fingerprint. The fault scenarios are constructed-from-docs answers (no committed sample) built from the OpenAPI and " + docsErrors + " (" + docsCheckedAt + "): invalid-key 401 ErrorResponse, forbidden 403 (text/plain JSON error text), model-not-found 404, service-unavailable 503 with Retry-After, quota-exceeded 429 with error.quota, and " + StreamErrorMarker + " ending a started stream with an error frame, " + StreamCutMarker + " ending a started stream cleanly before any finish_reason or [DONE] and " + StreamPlainMarker + " answering a streaming request with the plain completion object (#509); the messages 400 follows the request schema's required/minItems 1. The gateway error envelope lacks the official param and carries path instead (see doc.go). Model constraints (#401, constraints.go): a request for gpt-astra or gpt-6.2-astra is judged by that model's rules and refused with a 400 invalid_request_error before any completion runs; the tools and temperature refusals are observed from the gateway's logs of 2026-11-20 (no committed sample); reasoning_effort minimal is refused as the gateway's HTTP answer of 2026-11-25 shows (#608, testdata/openai-v1-chat-astra-minimal-2026-11-25.candidate.json: unsupported_value, the Chat list of low, medium, high and xhigh, and the gateway's requestid between param and code, which every model refusal now carries); the none refusal uses the same words and is constructed. Forms and refusals added by #536, all constructed (no committed sample has them; a real round settles each, and the Y items of the live-matrix are the ones to replace): a qwen-family model streams its usage on a last chunk with empty choices after the finish_reason chunk (the Model Studio OpenAI-compatible documents, read 2026-11-24, and the official include_usage shape; the deepseek shape, usage on the finish_reason chunk, stays the observed gateway form, which differs from the official one); a picture is refused by the model's rules (qwen: height or width not larger than 32, the observed body of 2026-11-23; a model named " + TextOnlyModelPrefix + ": no image input, the #253 wording; the default stack model deepseek reads pictures here until a real round says otherwise) or by " + ImageRefusalMarkerPrefix + "KIND]] for the dimensions, size, format, count and unsupported kinds (size, format and count are constructed in the vendor's style); " + DSMLMarker + " writes the matched tool calls as DSML in the reply text (the Schema's chat.dsml spelling) and " + InlineImageMarker + " draws a picture in delta.images or message.images; " + DataInspectionMarker + " streams DashScope's data_inspection_failed refusal frame in a 200 stream when the request carries pictures (formal-test 2026-11-26, sanitized structure, no committed sample; chat_moderation.go); " + QuotaMarkerPrefix + "CODE]] answers 429 with a quota code the chat connection's error_mapping declares, or a rate limit: slow_down (rate_limit_error, the error-code guide's code, checked 2026-11-25, with Retry-After) or rate_limit_exceeded (not listed by the guide) (the official ErrorResponse envelope); deepseek (the family prefix) refuses a reasoning_effort outside low, high, max and the values the vendor maps onto them, and " + StrictReasoningMarker + " switches its reasoning_content rule to the broad reading of the vendor's guide (I28: the guide's wording supports it, the real API's enforcement is not observed); #800, constructed from the request schema and the #800 report: a request that sends back a tool call without a name or without arguments, or a tool result that answers no call, is refused with 400, and " + EmptyToolCallMarker + " adds a call with only its ID to the reply (chat_tool_calls.go)"},
	{Method: "POST", Path: "/responses", Evidence: fakeupstream.EvidenceConstructed,
		DocURL: "https://platform.openai.com/docs/api-reference/responses/create", CheckedAt: "2026-11-20",
		Note: "the Responses API (#401). Aligned to two real probes of the gateway on 2026-11-20 whose sanitized excerpt is testdata/responses-2026-11-20.sample.json. Observed and in the sample: the streamed tool call, text answer and two parallel calls (event order, field set, the event: line), a reasoning item at effort xhigh (its added and done events, the three different encrypted_content values of added, done and completed, no status, no summary event without a requested summary), an input_image part, the non-stream response, a tool schema with strict false and an optional property, a function_call without id or status under a rewritten call_id, the replay of the reasoning item without its id and a round without any reasoning item (both accepted), and the 400s byte for byte: temperature on gpt-astra, an unknown reasoning.effort, none and minimal (refused as unsupported values, naming the dated snapshot gpt-6.2-astra-2026-11-17), a function_call_output with no function_call and a function_call with no output (no code member). Kept constructed, not real, because the probes are not wirefixture candidates (the sample is hand-sanitized, and its provenance says which parts were completed from the non-stream response; the capture pipeline records a named SSE stream with event: lines and no [DONE] since #536, so the next real stream is recorded and back-filled by the pipeline instead) and because some behavior has no sample: response.incomplete, response.failed, the in-stream error event, response.refusal.delta and response.refusal.done (" + RefusalMarker + ", members from the official event types, checked 2026-11-25), the reasoning summary events, and the 400 for a reasoning item with no following item. Two answers formal-test showed on 2026-11-26 (#638, sanitized structure from the gateway's and Plinth's logs, no committed sample; responses_self_image.go) send lines over the 1 MiB line bound of the shipped Schema, as the real ones did: " + SelfImageMarker + " (a reasoning item and an image_generation_call item whose base64 result is megabytes, the three response.image_generation_call progress events, the image_generation tool echoed in tools and tool_usage.image_gen; observed, with the item id, the progress events' members and the token counts constructed) and " + EmptyCompletionMarker + " (a reasoning item only and a terminal line over the bound; observed, with the line's padding constructed). " + GatewayMuteMarker + " (gateway_mute.go, #640) plays the gateway's weekly quota 429 and its own muted and recovering 503s that follow, on both routes. A refused picture is answered with the official ResponseError.code names image_too_small, image_file_too_large and invalid_image_format (constructed). Fake-only request conventions: the chat ones plus " + ReasoningMarker + ", " + IncompleteMarker + ", " + FailedMarker + ", " + UnknownEventMarker + " and " + RefusalMarker + ". The 2026-11-20 live window ended this route with the gateway's HTTP 429 daily model-group quota (testdata/openai-v1-quota-2026-11-20.candidate.json: error.code and error.type quota_exceeded plus the nested quota object), which is the envelope the quota-exceeded scenario answers and a test holds it to"},
}

// Version is the OpenAI-compatible /v1 fake.
func Version() fakeupstream.Version {
	return fakeupstream.Version{
		Provider: "openai", API: "v1", Prefix: Prefix, Official: OfficialBase,
		Endpoints: endpoints,
		Handler:   newHandler,
	}
}

type handler struct {
	env     *fakeupstream.Env
	models  map[string]any
	text    map[string]any
	tool    map[string]any
	invalid map[string]any
	stream  []map[string]any
	toolSSE []map[string]any
	// responses are the structures POST /responses answers are cloned from.
	responses *responsesTemplates
	// mute counts the GatewayMuteMarker requests (gateway_mute.go).
	mute gatewayMute
}

func newHandler(env *fakeupstream.Env) (http.Handler, error) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		return nil, err
	}
	// The newest capture answers a route, and the loops below keep the last
	// exchange they match, so the samples are ordered by capture time: a
	// re-capture changes the template (the 2026-11-23 chat capture, #497).
	sort.SliceStable(samples.Exchanges, func(i, j int) bool {
		return samples.Exchanges[i].Metadata.CapturedAt.Before(samples.Exchanges[j].Metadata.CapturedAt)
	})
	h := &handler{env: env}
	for _, exchange := range samples.Find("GET /v1/models", "") {
		if exchange.Response.Status == http.StatusOK {
			if h.models, err = fakeupstream.JSONBody(exchange); err != nil {
				return nil, err
			}
		}
	}
	for _, exchange := range samples.Find("POST /v1/chat/completions", "") {
		switch {
		case exchange.Response.Status == http.StatusBadRequest:
			var body map[string]any
			body, err = fakeupstream.JSONBody(exchange)
			// A model's own refusal (the #608 reasoning_effort probe) is answered
			// by constraints.go; only the request-shape 400 is the template.
			if fault, _ := body["error"].(map[string]any); err == nil && fault["param"] != "reasoning_effort" {
				h.invalid = body
			}
		case exchange.Response.Status == http.StatusOK && exchange.Response.Body.Encoding == wirefixture.PayloadSSE:
			events, parseErr := streamEvents(exchange.Response.Body.SSE)
			err = parseErr
			if hasToolCall(events) {
				h.toolSSE = events
			} else {
				h.stream = events
			}
		case exchange.Response.Status == http.StatusOK && exchange.Response.Body.Encoding == wirefixture.PayloadJSON:
			var body map[string]any
			body, err = fakeupstream.JSONBody(exchange)
			if strings.Contains(string(exchange.Response.Body.JSON), `"tool_calls"`) {
				h.tool = body
			} else {
				h.text = body
			}
		}
		if err != nil {
			return nil, err
		}
	}
	if h.models == nil || h.text == nil || h.tool == nil || h.invalid == nil || len(h.stream) == 0 || len(h.toolSSE) == 0 {
		return nil, errors.New("openai/v1 sample lacks models, text, tool, stream, tool stream or error exchanges")
	}
	if h.responses, err = newResponsesTemplates(); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /models", h.listModels)
	mux.HandleFunc("POST /chat/completions", h.chat)
	mux.HandleFunc("POST /responses", h.createResponse)
	return mux, nil
}

// streamEvents parses the data events of a sample SSE stream.
func streamEvents(raw string) ([]map[string]any, error) {
	var events []map[string]any
	for _, block := range strings.Split(raw, "\n\n") {
		payload, ok := strings.CutPrefix(strings.TrimSpace(block), "data: ")
		if !ok || payload == "[DONE]" {
			continue
		}
		var event map[string]any
		decoder := json.NewDecoder(strings.NewReader(payload))
		decoder.UseNumber()
		if err := decoder.Decode(&event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

func hasToolCall(events []map[string]any) bool {
	for _, event := range events {
		if _, ok := fakeupstream.Dig(event, "choices", 0, "delta", "tool_calls"); ok {
			return true
		}
	}
	return false
}

// render answers the scenarios the shared Env.Intercept owns (balance, key
// quota, rate limit and server error). Both quota answers are 429: the official
// Chat Completions API has no 402, and the recorded gateway answers its quota
// refusals with 429. The envelope stays the gateway's real one (see doc.go).
func (h *handler) render(w http.ResponseWriter, r *http.Request, scenario fakeupstream.Scenario) {
	status, kind, code, message := http.StatusInternalServerError, "server_error", "internal_error", "internal server error"
	switch scenario {
	case fakeupstream.ScenarioInsufficientBalance:
		status, kind, code, message = http.StatusTooManyRequests, "insufficient_quota", "insufficient_quota", "You exceeded your current quota, please check your plan and billing details."
	case fakeupstream.ScenarioKeyQuota:
		status, kind, code, message = http.StatusTooManyRequests, "insufficient_quota", "quota_exceeded", "API key credit limit reached"
	case fakeupstream.ScenarioRateLimit:
		status, kind, code, message = http.StatusTooManyRequests, "rate_limit_error", "rate_limit_exceeded", "rate limit exceeded"
		w.Header().Set("Retry-After", h.env.RetryAfterSeconds())
	}
	body := fakeupstream.Clone(h.invalid)
	if errorObject, ok := body["error"].(map[string]any); ok {
		errorObject["message"], errorObject["type"], errorObject["code"], errorObject["path"] = message, kind, code, samplePrefix+r.URL.Path
	}
	writeJSON(w, status, body)
}

// officialErrorBody is the ErrorResponse the official OpenAPI declares: the
// error object's required fields are type, message, param and code, and param
// and code may be null. The gateway's real envelope instead carries path and
// no param (see doc.go).
func officialErrorBody(message, kind string, param, code any) map[string]any {
	return map[string]any{"error": map[string]any{
		"message": message, "type": kind, "param": param, "code": code,
	}}
}

// quotaExceededBody is the weekly-quota refusal the dev-test gateway was
// observed to answer (the same body is recorded in
// internal/providers/httpjson/quota_test.go): HTTP 429 with error.code and
// error.type quota_exceeded and a nested error.quota object.
func quotaExceededBody() map[string]any {
	return map[string]any{"error": map[string]any{
		"code": "quota_exceeded", "type": "quota_exceeded",
		"message": "Quota exceeded (weekly). Limit: $100.00, used: $101.21. Resets at 2026-11-09T00:00:00Z",
		"quota": map[string]any{
			"dimension": "weekly", "group_name": "API", "limit_usd": 100,
			"resets_at": "2026-11-09T00:00:00Z", "scope": "model_group", "used_usd": 101.20632699999999,
		},
	}}
}

// documentedFault answers the fault scenarios the shared Intercept table does
// not cover, all opt-in through X-Fake-Scenario or a fake-<scenario> key. The
// bodies are constructed from the official OpenAPI and error-code guide named
// in the endpoint table.
func (h *handler) documentedFault(w http.ResponseWriter, scenario fakeupstream.Scenario) bool {
	switch scenario {
	case fakeupstream.ScenarioInvalidKey:
		writeJSON(w, http.StatusUnauthorized, officialErrorBody("Incorrect API key provided", "invalid_request_error", nil, "invalid_api_key"))
	case fakeupstream.ScenarioForbidden:
		// The official 403 carries text/plain JSON-encoded error text.
		raw, _ := json.Marshal(officialErrorBody("Access to a personal API organization is blocked by the organization policy.", "invalid_request_error", nil, nil))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write(append(raw, '\n'))
	case fakeupstream.ScenarioServiceUnavailable:
		w.Header().Set("Retry-After", h.env.RetryAfterSeconds())
		writeJSON(w, http.StatusServiceUnavailable, officialErrorBody("The model is temporarily overloaded. Please retry your request after a brief delay.", "service_unavailable_error", nil, "server_is_overloaded"))
	case fakeupstream.ScenarioQuotaExceeded:
		writeJSON(w, http.StatusTooManyRequests, quotaExceededBody())
	default:
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	raw, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(raw, '\n'))
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, unauthorizedBody)
}

func (h *handler) listModels(w http.ResponseWriter, r *http.Request) {
	if fakeupstream.BearerKey(r) == "" {
		unauthorized(w)
		return
	}
	if fakeupstream.ScenarioOf(r) == fakeupstream.ScenarioInvalidKey {
		h.documentedFault(w, fakeupstream.ScenarioInvalidKey)
		return
	}
	if h.env.Intercept(w, r, fakeupstream.PhaseRead, h.render) {
		return
	}
	writeJSON(w, http.StatusOK, h.models)
}

type chatRequest struct {
	Model    string `json:"model"`
	Messages []struct {
		Role      string            `json:"role"`
		Content   json.RawMessage   `json:"content"`
		ToolCalls []json.RawMessage `json:"tool_calls"`
		// ToolCallID is the call a tool message answers (#800).
		ToolCallID string `json:"tool_call_id"`
		// ReasoningContent is a pointer so that a message which carries none
		// tells from one that carries the empty string the thinking mode sends
		// for a round that produced no reasoning at all.
		ReasoningContent *string `json:"reasoning_content"`
	} `json:"messages"`
	Stream        bool `json:"stream"`
	StreamOptions struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
	Tools []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
	Thinking       *json.RawMessage `json:"thinking"`
	EnableThinking *bool            `json:"enable_thinking"`
	// Temperature and ReasoningEffort stay raw: a model constraint judges them
	// as the request wrote them (constraints.go).
	Temperature     json.RawMessage `json:"temperature"`
	ReasoningEffort json.RawMessage `json:"reasoning_effort"`
}

func (r chatRequest) lastText() string {
	if len(r.Messages) == 0 {
		return ""
	}
	content := r.Messages[len(r.Messages)-1].Content
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &parts) == nil {
		var all []string
		for _, part := range parts {
			all = append(all, part.Text)
		}
		return strings.Join(all, "\n")
	}
	return ""
}

func (r chatRequest) hasTool(name string) bool {
	for _, tool := range r.Tools {
		if tool.Function.Name == name {
			return true
		}
	}
	return false
}

// toolCall is one marker parsed from the last user message. idOnly is the
// call EmptyToolCallMarker adds: an ID and nothing else (#800).
type toolCall struct {
	name, arguments string
	idOnly          bool
}

// calls decides the reply: one call per marker the request offers, in order.
// A marker naming a tool the request does not offer is ignored, so a request
// without a usable marker is answered with the fixed text.
func (r chatRequest) calls() []toolCall {
	if len(r.Messages) == 0 || r.Messages[len(r.Messages)-1].Role != "user" || len(r.Tools) == 0 {
		return nil
	}
	markers := parseToolMarkers(r.lastText())
	calls := make([]toolCall, 0, len(markers))
	for _, marker := range markers {
		if !r.hasTool(marker.name) {
			continue
		}
		arguments := marker.arguments
		if arguments == "" || !json.Valid([]byte(arguments)) {
			arguments = "{}"
		}
		if promptFromPreferences(arguments) {
			arguments = r.preferencePromptArguments()
		}
		calls = append(calls, toolCall{name: marker.name, arguments: arguments})
	}
	return calls
}

// parseToolMarkers finds every [[fake:tool:NAME ...]] marker in text. The
// optional JSON object is read with a balanced-brace scanner that respects
// strings, so nested objects and arrays are preserved. A malformed or
// unbalanced object falls back to {} like the historical single-level form.
func parseToolMarkers(text string) []toolCall {
	const prefix = ToolMarkerPrefix
	var markers []toolCall
	for offset := 0; offset < len(text); {
		start := strings.Index(text[offset:], prefix)
		if start < 0 {
			break
		}
		start += offset
		nameStart := start + len(prefix)
		nameEnd := nameStart
		for nameEnd < len(text) && isToolMarkerNameChar(text[nameEnd]) {
			nameEnd++
		}
		if nameEnd == nameStart {
			offset = nameStart
			continue
		}
		name := text[nameStart:nameEnd]
		arguments := ""
		position := nameEnd
		if position < len(text) && text[position] == ' ' {
			for position < len(text) && text[position] == ' ' {
				position++
			}
			if position < len(text) && text[position] == '{' {
				if end, ok := scanBalancedJSON(text, position); ok {
					arguments = text[position:end]
					closeAt := end
					for closeAt < len(text) && text[closeAt] == ' ' {
						closeAt++
					}
					if strings.HasPrefix(text[closeAt:], "]]") {
						markers = append(markers, toolCall{name: name, arguments: arguments})
						offset = closeAt + 2
						continue
					}
				}
			}
			// No balanced JSON object closed by ]]: consume the marker up to
			// the next ]] and answer with empty arguments, as before.
			closeRel := strings.Index(text[position:], "]]")
			if closeRel < 0 {
				offset = position
				continue
			}
			closeAt := position + closeRel
			markers = append(markers, toolCall{name: name})
			offset = closeAt + 2
			continue
		}
		if strings.HasPrefix(text[position:], "]]") {
			markers = append(markers, toolCall{name: name})
			offset = position + 2
			continue
		}
		offset = position
	}
	return markers
}

func isToolMarkerNameChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '_' || c == '.' || c == '-'
}

// scriptStep is one step of a script marker: a tool call or "done".
type scriptStep struct {
	name, arguments string
	done            bool
}

// scriptCalls answers a scripted request: one call for the step selected by
// the number of assistant tool-call messages after the last user message, or
// no calls (the fixed text) when that step is done, the script is exhausted,
// or the step names a tool the request does not offer. The report says whether
// a script marker governed the request, so single markers never compete.
func (r chatRequest) scriptCalls() ([]toolCall, bool) {
	lastUser := r.lastUserIndex()
	if lastUser < 0 {
		return nil, false
	}
	markers := parseScriptMarkers(messageText(r.Messages[lastUser].Content))
	if len(markers) == 0 {
		return nil, false
	}
	steps := markers[len(markers)-1]
	round := r.scriptRound(lastUser)
	if round >= len(steps) || steps[round].done || !r.hasTool(steps[round].name) {
		return nil, true
	}
	arguments := steps[round].arguments
	if arguments == "" || !json.Valid([]byte(arguments)) {
		arguments = "{}"
	}
	if promptFromPreferences(arguments) {
		arguments = r.preferencePromptArguments()
	}
	return []toolCall{{name: steps[round].name, arguments: arguments}}, true
}

// lastUserIndex is the index of the last user message, or -1.
func (r chatRequest) lastUserIndex() int {
	for index := len(r.Messages) - 1; index >= 0; index-- {
		if r.Messages[index].Role == "user" {
			return index
		}
	}
	return -1
}

// scriptRound counts the assistant messages that carry tool_calls after the
// last user message. It stays 0 until the first scripted call is answered and
// increments once per assistant message, not per call.
func (r chatRequest) scriptRound(lastUser int) int {
	round := 0
	for _, message := range r.Messages[lastUser+1:] {
		if message.Role == "assistant" && len(message.ToolCalls) > 0 {
			round++
		}
	}
	return round
}

// parseScriptMarkers finds every [[fake:script:...]] marker in text. The
// caller uses the last one. Steps are separated by | and each step is "done"
// or "NAME {json}"; the object is scanned with the same balanced-brace reader
// as tool markers, so | and ]] inside strings do not split a step. A marker
// that never closes or has an empty step is ignored.
func parseScriptMarkers(text string) [][]scriptStep {
	var markers [][]scriptStep
	for offset := 0; offset < len(text); {
		start := strings.Index(text[offset:], ScriptMarkerPrefix)
		if start < 0 {
			break
		}
		start += offset
		steps, end, ok := parseScriptSteps(text, start+len(ScriptMarkerPrefix))
		if !ok {
			offset = start + len(ScriptMarkerPrefix)
			continue
		}
		markers = append(markers, steps)
		offset = end
	}
	return markers
}

// parseScriptSteps reads the steps of one marker starting right after its
// prefix and returns the index just past the closing ]].
func parseScriptSteps(text string, position int) ([]scriptStep, int, bool) {
	var steps []scriptStep
	for {
		for position < len(text) && text[position] == ' ' {
			position++
		}
		nameStart := position
		for position < len(text) && isToolMarkerNameChar(text[position]) {
			position++
		}
		if position == nameStart {
			return nil, 0, false
		}
		name := text[nameStart:position]
		if name == "done" {
			steps = append(steps, scriptStep{done: true})
		} else {
			arguments := ""
			for position < len(text) && text[position] == ' ' {
				position++
			}
			if position < len(text) && text[position] == '{' {
				if end, ok := scanBalancedJSON(text, position); ok {
					arguments = text[position:end]
					position = end
				} else {
					position = scriptStepBoundary(text, position)
				}
			}
			steps = append(steps, scriptStep{name: name, arguments: arguments})
		}
		for position < len(text) && text[position] == ' ' {
			position++
		}
		if strings.HasPrefix(text[position:], "]]") {
			return steps, position + 2, true
		}
		if position < len(text) && text[position] == '|' {
			position++
			continue
		}
		return nil, 0, false
	}
}

// scriptStepBoundary is where an unbalanced JSON object's step ends.
func scriptStepBoundary(text string, position int) int {
	boundary := len(text)
	for _, separator := range []string{"|", "]]"} {
		if rel := strings.Index(text[position:], separator); rel >= 0 && position+rel < boundary {
			boundary = position + rel
		}
	}
	return boundary
}

// scanBalancedJSON returns the end (exclusive) of the JSON object starting at
// start, or false when it never closes. Braces inside strings are ignored.
func scanBalancedJSON(text string, start int) (int, bool) {
	depth := 0
	inString, escaped := false, false
	for index := start; index < len(text); index++ {
		switch {
		case inString && escaped:
			escaped = false
		case inString && text[index] == '\\':
			escaped = true
		case inString && text[index] == '"':
			inString = false
		case inString:
		case text[index] == '"':
			inString = true
		case text[index] == '{':
			depth++
		case text[index] == '}':
			depth--
			if depth == 0 {
				return index + 1, true
			}
		}
	}
	return 0, false
}

func (r chatRequest) thinking() bool {
	if r.EnableThinking != nil && *r.EnableThinking {
		return true
	}
	if r.Thinking == nil {
		return false
	}
	var value struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(*r.Thinking, &value) == nil && value.Type == "enabled"
}

func (h *handler) chat(w http.ResponseWriter, r *http.Request) {
	if fakeupstream.BearerKey(r) == "" {
		unauthorized(w)
		return
	}
	scenario := fakeupstream.ScenarioOf(r)
	if h.documentedFault(w, scenario) {
		return
	}
	if h.env.Intercept(w, r, fakeupstream.PhaseCreate, h.render) {
		return
	}
	var request chatRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 8<<20))
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, officialErrorBody("We could not parse the JSON body of your request. The body may be malformed or contain unsupported characters.", "invalid_request_error", nil, nil))
		return
	}
	if strings.TrimSpace(request.Model) == "" {
		body := fakeupstream.Clone(h.invalid)
		if errorObject, ok := body["error"].(map[string]any); ok {
			errorObject["path"] = samplePrefix + r.URL.Path
		}
		writeJSON(w, http.StatusBadRequest, body)
		return
	}
	if len(request.Messages) == 0 {
		// The official request schema requires messages with at least one item.
		writeJSON(w, http.StatusBadRequest, officialErrorBody("Missing required parameter: 'messages'.", "invalid_request_error", "messages", "missing_required_parameter"))
		return
	}
	h.recordChatRequest(request)
	if scenario == fakeupstream.ScenarioModelNotFound {
		writeJSON(w, http.StatusNotFound, officialErrorBody(fmt.Sprintf("The model %q does not exist or you do not have access to it.", request.Model), "invalid_request_error", "model", "model_not_found"))
		return
	}
	// #640: the gateway answers a muted target itself, before any model.
	if request.gatewayMute() {
		h.writeGatewayMute(w, r)
		return
	}
	// #536: a quota marker answers the 429 of that code before the model judges
	// the request.
	if code, asked := request.quotaFault(); asked {
		h.writeQuotaFault(w, code)
		return
	}
	if strings.Contains(request.lastText(), GatewayFaultMarker) {
		h.writeGatewayFault(w, request)
		return
	}
	// #401: a model with declared constraints refuses a request shape it does
	// not accept before any completion runs, streamed or not.
	if refusal, refused := request.modelRefusal(); refused {
		writeJSON(w, http.StatusBadRequest, refusal)
		return
	}
	// #800: the tool calls the request sends back are judged by the request
	// schema, whatever the model.
	if refusal, refused := request.toolCallRefusal(); refused {
		writeJSON(w, http.StatusBadRequest, refusal)
		return
	}
	// #536: the pictures of the request are judged by the model's rules too.
	if kind, message, refused := request.imageRefusal(); refused {
		writeJSON(w, imageRefusalStatus, chatImageRefusalBody(kind, message))
		return
	}
	// 2026-11-26: DashScope's content review refused a request's pictures in
	// the stream it had already started.
	if request.dataInspection() {
		h.writeDataInspection(w, r)
		return
	}
	if scenario == fakeupstream.ScenarioLostResponse {
		fakeupstream.AbortConnection(w) // the completion ran; its response is lost
		return
	}
	if request.Stream && strings.Contains(request.lastText(), StreamErrorMarker) {
		h.writeStreamError(w, request)
		return
	}
	if request.Stream && strings.Contains(request.lastText(), StreamCutMarker) {
		h.writeStreamCut(w, request)
		return
	}
	// A plain answer to a streaming request is the non-stream body below.
	streamed := request.Stream && !strings.Contains(request.lastText(), StreamPlainMarker)
	calls := request.calls()
	scriptedCalls, scripted := request.scriptCalls()
	if scripted {
		// A script marker takes precedence over single tool markers.
		calls = scriptedCalls
	}
	reasoning := ""
	if request.thinking() {
		reasoning = FixedReasoning
	}
	reply := FixedReply
	if !scripted {
		if needle, asked := request.systemContainsAsk(); asked {
			reply = "absent: " + needle
			if request.systemContains(needle) {
				reply = "present: " + needle
			}
		}
	}
	// #548: a Skill draft request is answered with a draft object.
	if draft, asked := request.skillDraft(); asked && !scripted && len(calls) == 0 {
		reply = draft
	}
	if echo, asked := request.toolResultsEcho(); asked && len(calls) == 0 {
		reply = echo
	}
	form := request.replyForm()
	if form.dsml && len(calls) > 0 {
		// #536: the calls are written into the reply text, not as tool_calls.
		reply, calls = dsmlBlock(calls), nil
	}
	if request.emptyToolCallAsked() {
		calls = append(calls, toolCall{idOnly: true})
	}
	if streamed {
		h.writeStream(w, request, calls, reasoning, reply, form)
		return
	}
	body := fakeupstream.Clone(h.text)
	if len(calls) > 0 {
		body = fakeupstream.Clone(h.tool)
	}
	body["model"] = request.Model
	if message, ok := fakeupstream.DigMap(body, "choices", 0, "message"); ok {
		message["reasoning_content"] = reasoning
		if form.inlineImage {
			message["images"] = inlineImages()
		}
		if len(calls) == 0 {
			message["content"] = reply
		} else if sample, _ := message["tool_calls"].([]any); len(sample) > 0 {
			template, _ := sample[0].(map[string]any)
			rendered := make([]any, 0, len(calls))
			for index, call := range calls {
				if call.idOnly {
					rendered = append(rendered, emptyToolCallBody(index))
					continue
				}
				rendered = append(rendered, renderToolCall(template, index, call))
			}
			message["tool_calls"] = rendered
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// recordChatRequest keeps the bounded #247 record of what Plinth sent: roles,
// short text and each picture part's detail, data-URI marker and byte count.
// Picture bytes are never stored.
func (h *handler) recordChatRequest(request chatRequest) {
	record := fakeupstream.ChatRequestRecord{Model: request.Model}
	for _, message := range request.Messages {
		entry := fakeupstream.ChatMessageRecord{Role: message.Role}
		var text string
		if json.Unmarshal(message.Content, &text) == nil {
			entry.Text = summarizeChatText(text)
		} else {
			var parts []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				ImageURL struct {
					URL    string `json:"url"`
					Detail string `json:"detail"`
				} `json:"image_url"`
			}
			if json.Unmarshal(message.Content, &parts) == nil {
				var texts []string
				for _, part := range parts {
					if part.Text != "" {
						texts = append(texts, part.Text)
						// The text right after a picture is its label.
						if len(entry.Images) > 0 && entry.Images[len(entry.Images)-1].Label == "" &&
							!strings.HasPrefix(part.Text, "以下是") && strings.TrimSpace(part.Text) != "" {
							entry.Images[len(entry.Images)-1].Label = summarizeChatText(part.Text)
						}
					}
					if part.ImageURL.URL != "" || part.Type == "image_url" {
						entry.Images = append(entry.Images, chatImageRecord(part.ImageURL.URL, part.ImageURL.Detail))
					}
				}
				entry.Text = summarizeChatText(strings.Join(texts, "\n"))
			}
		}
		record.Messages = append(record.Messages, entry)
	}
	h.env.RecordChatRequest(record)
}

func chatImageRecord(url, detail string) fakeupstream.ChatImageRecord {
	record := fakeupstream.ChatImageRecord{Detail: detail}
	lower := strings.ToLower(url)
	if strings.HasPrefix(lower, "data:image/") {
		record.DataURI = true
		if comma := strings.Index(url, ","); comma >= 0 {
			if data, err := base64.StdEncoding.DecodeString(url[comma+1:]); err == nil {
				record.Bytes = len(data)
				return record
			}
			record.Bytes = len(url) - comma - 1
			return record
		}
	}
	record.Bytes = len(url)
	return record
}

// summarizeChatText keeps a short, bounded summary; the record is a fixture,
// not a transcript.
func summarizeChatText(text string) string {
	const limit = 200
	text = strings.Join(strings.Fields(text), " ")
	if len(text) <= limit {
		return text
	}
	return text[:limit]
}

// renderToolCall clones the sample's first call for one parsed marker. The
// single-call reply keeps the sample's shape; later calls get unique IDs.
func renderToolCall(template map[string]any, index int, call toolCall) map[string]any {
	clone := fakeupstream.Clone(template)
	clone["id"] = fmt.Sprintf("call_fake_%d", index)
	if function, ok := clone["function"].(map[string]any); ok {
		function["name"], function["arguments"] = call.name, call.arguments
	}
	return clone
}

// writeStreamError starts a normal 200 stream (one opening role chunk) and
// then sends a data frame carrying an error object instead of a completion
// chunk, as the official 200 description allows. The interrupted stream ends
// without [DONE].
func (h *handler) writeStreamError(w http.ResponseWriter, request chatRequest) {
	opening := fakeupstream.Clone(h.stream[0])
	opening["model"] = request.Model
	if choice, ok := fakeupstream.DigMap(opening, "choices", 0); ok {
		choice["delta"] = map[string]any{"role": "assistant", "content": nil, "reasoning_content": ""}
		choice["finish_reason"] = nil
	}
	opening["usage"] = nil
	frame := officialErrorBody("The model is temporarily overloaded. Please retry your request after a brief delay.", "service_unavailable_error", nil, "server_is_overloaded")
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	for _, event := range []map[string]any{opening, frame} {
		raw, _ := json.Marshal(event)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
}

// writeStreamCut starts a normal 200 stream (the opening role chunk and a
// content chunk with the first part of the reply) and then ends the response
// cleanly: no chunk carries a finish_reason and no [DONE] follows.
func (h *handler) writeStreamCut(w http.ResponseWriter, request chatRequest) {
	chunk := func(delta map[string]any) map[string]any {
		event := fakeupstream.Clone(h.stream[0])
		event["model"] = request.Model
		if choice, ok := fakeupstream.DigMap(event, "choices", 0); ok {
			choice["delta"], choice["finish_reason"] = delta, nil
		}
		event["usage"] = nil
		return event
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	for _, event := range []map[string]any{
		chunk(map[string]any{"role": "assistant", "content": nil, "reasoning_content": ""}),
		chunk(map[string]any{"content": StreamCutPart, "reasoning_content": nil}),
	} {
		raw, _ := json.Marshal(event)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
}

// writeStream emits the chunk pattern the official gateway streams (observed
// 2026-10-29): a role chunk, a reasoning chunk, then either the answer text or
// a tool call split into its header and its arguments, and a final chunk
// carrying finish_reason and usage. The envelope fields and the final usage
// object come from the committed sample.
func (h *handler) writeStream(w http.ResponseWriter, request chatRequest, calls []toolCall, reasoning, reply string, form replyForm) {
	sample := h.stream
	if len(calls) > 0 {
		sample = h.toolSSE
	}
	envelope, last := sample[0], sample[len(sample)-1]
	chunk := func(delta map[string]any, finish any, usage any) map[string]any {
		event := fakeupstream.Clone(envelope)
		event["model"] = request.Model
		if choice, ok := fakeupstream.DigMap(event, "choices", 0); ok {
			choice["delta"], choice["finish_reason"] = delta, finish
		}
		event["usage"] = usage
		return event
	}
	var usage any
	if request.StreamOptions.IncludeUsage {
		usage, _ = fakeupstream.Dig(fakeupstream.Clone(last), "usage")
	}
	// #536: a model whose rules say so ends the stream with a chunk of empty
	// choices that carries the usage, after the finish_reason chunk.
	trailing := request.StreamOptions.IncludeUsage && StreamUsageTrailing(request.Model)
	finishUsage := usage
	if trailing {
		finishUsage = nil
	}
	events := []map[string]any{
		chunk(map[string]any{"role": "assistant", "content": nil, "reasoning_content": ""}, nil, nil),
		chunk(map[string]any{"content": nil, "reasoning_content": reasoning}, nil, nil),
	}
	if form.inlineImage {
		events = append(events, chunk(map[string]any{"images": inlineImages()}, nil, nil))
	}
	finish := "stop"
	if len(calls) == 0 {
		pieces := []string{reply}
		if form.dsml {
			pieces = splitForStream(reply)
		}
		for _, piece := range pieces {
			events = append(events, chunk(map[string]any{"content": piece, "reasoning_content": nil}, nil, nil))
		}
	} else {
		finish = "tool_calls"
		for index, call := range calls {
			if call.idOnly {
				events = append(events, chunk(map[string]any{"tool_calls": []any{emptyToolCallFragment(index)}}, nil, nil))
				continue
			}
			events = append(events,
				chunk(map[string]any{"tool_calls": []any{map[string]any{
					"index": index, "id": fmt.Sprintf("call_fake_%d", index), "type": "function",
					"function": map[string]any{"name": call.name, "arguments": ""},
				}}}, nil, nil))
		}
		for index, call := range calls {
			if call.idOnly {
				continue
			}
			events = append(events,
				chunk(map[string]any{"tool_calls": []any{map[string]any{
					"index": index, "function": map[string]any{"arguments": call.arguments},
				}}}, nil, nil))
		}
	}
	events = append(events, chunk(map[string]any{"content": "", "reasoning_content": nil}, finish, finishUsage))
	if trailing {
		tail := chunk(nil, nil, usage)
		tail["choices"] = []any{}
		events = append(events, tail)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	for _, event := range events {
		raw, _ := json.Marshal(event)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}
