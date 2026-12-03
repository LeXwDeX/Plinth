package schemaimages

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/httpjson"
	"github.com/LeXwDeX/Plinth/internal/providers/imagewire"
)

// The shapes of a 2xx answer that carried no picture (#802). Each one is a
// different upstream story, so the failure's internal excerpt names it; the
// failure class and its text do not change.
const (
	// noPictureRefused: the answer gave a reason for drawing nothing, either a
	// reason word the connection maps or an error object in the 2xx body.
	noPictureRefused = "upstream_refused"
	// noPictureDataAbsent: the container the images are read from is missing
	// or null (OpenAI Images: no "data").
	noPictureDataAbsent = "data_absent"
	// noPictureDataNotList: the container is there but is not a list.
	noPictureDataNotList = "data_not_list"
	// noPictureDataEmpty: the container is an empty list.
	noPictureDataEmpty = "data_empty"
	// noPictureFieldMissing: the list has entries, none carrying the declared
	// image field (OpenAI Images: "b64_json") with a value.
	noPictureFieldMissing = "image_field_missing"
)

// upstreamRequestIDHeaders are the response headers upstreams and gateways use
// for their own request ID, in the order they are read: OpenAI x-request-id,
// generic request-id, one-api style gateways, Azure APIM.
var upstreamRequestIDHeaders = []string{"X-Request-Id", "Request-Id", "X-Oneapi-Request-Id", "Apim-Request-Id"}

var (
	// evidenceToken is the shape of an upstream word the excerpt may repeat:
	// a short identifier, never free text.
	evidenceToken = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_./-]{0,39}$`)
	// evidenceRequestID is the shape of a request ID the excerpt may repeat.
	evidenceRequestID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	// evidenceKey is the shape of a field name the structure summary repeats.
	evidenceKey = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,40}$`)
)

const (
	evidenceMaxKeys  = 16
	evidenceMaxItems = 3
)

// noPictureEvidence is the internal excerpt of a picture-less 2xx answer: the
// shape, the HTTP status, the upstream's request ID and the field structure
// (names and JSON types, never values), so no image bytes, Base64 or prompt
// text can reach a log. mappedReason is the reason word the connection maps,
// when there was one. sentRequestID is the X-Request-ID the client sent; a
// gateway that echoes it back has not given an upstream ID.
func noPictureEvidence(response map[string]any, protocol imagewire.Protocol, exchange httpjson.Response, mappedReason, sentRequestID string, echoes []string) string {
	shape, reason := noPictureShape(response, protocol, mappedReason)
	parts := []string{"no_image=" + shape, fmt.Sprintf("http_status=%d", exchange.StatusCode)}
	if id := upstreamRequestID(exchange.Header, sentRequestID); id != "" {
		parts = append(parts, "upstream_request_id="+id)
	}
	if reason != "" {
		parts = append(parts, "reason="+reason)
	}
	parts = append(parts, "body="+describeObject(response))
	if items := describeItems(imagewire.Select(response, protocol.Response.ImagesPath)); items != "" {
		parts = append(parts, "items="+items)
	}
	return generation.UpstreamExcerpt(strings.Join(parts, " "), generation.UpstreamExcerptRunes, echoes...)
}

// noPictureShape names the picture-less shape and the reason word to record.
func noPictureShape(response map[string]any, protocol imagewire.Protocol, mappedReason string) (string, string) {
	if mappedReason != "" {
		return noPictureRefused, token(mappedReason)
	}
	if reason := errorObjectReason(response); reason != "" {
		return noPictureRefused, reason
	}
	// An unmapped reason word is recorded, but the shape stays structural: the
	// connection does not declare it a refusal.
	reason := declaredReasonWord(response, protocol)
	container := imagesContainer(protocol.Response.ImagesPath)
	if container == "" {
		if len(imagewire.Select(response, protocol.Response.ImagesPath)) == 0 {
			return noPictureDataAbsent, reason
		}
		return noPictureFieldMissing, reason
	}
	values := imagewire.Select(response, container)
	present, lists, entries := false, false, 0
	for _, value := range values {
		if value == nil {
			continue
		}
		present = true
		if list, ok := value.([]any); ok {
			lists = true
			entries += len(list)
		}
	}
	switch {
	case !present:
		return noPictureDataAbsent, reason
	case !lists:
		return noPictureDataNotList, reason
	case entries == 0:
		return noPictureDataEmpty, reason
	}
	return noPictureFieldMissing, reason
}

// imagesContainer is the list images_path reads its entries from, the path
// before its last list step: "data.*" reads "data",
// "choices.*.message.content.*.image_url" reads "choices.*.message.content".
// A path without a list step has no container.
func imagesContainer(path string) string {
	if strings.HasSuffix(path, ".*") {
		return strings.TrimSuffix(path, ".*")
	}
	if index := strings.LastIndex(path, ".*."); index >= 0 {
		return path[:index]
	}
	return ""
}

// errorObjectReason is the code (or type) of an error object a 2xx body
// carries, when it is shaped like a word.
func errorObjectReason(response map[string]any) string {
	object, ok := response["error"].(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"code", "type"} {
		if word, ok := object[key].(string); ok {
			if word = token(word); word != "" {
				return word
			}
		}
	}
	return "error"
}

// declaredReasonWord is the first word-shaped value at the reason paths the
// protocol declares.
func declaredReasonWord(response map[string]any, protocol imagewire.Protocol) string {
	for _, path := range []string{protocol.Response.PromptFeedbackPath, protocol.Response.FinishReasonPath} {
		if strings.TrimSpace(path) == "" {
			continue
		}
		for _, raw := range imagewire.Select(response, path) {
			if word, ok := raw.(string); ok {
				if word = token(word); word != "" {
					return word
				}
			}
		}
	}
	return ""
}

func token(word string) string {
	word = strings.TrimSpace(word)
	if !evidenceToken.MatchString(word) {
		return ""
	}
	return word
}

func upstreamRequestID(header http.Header, sent string) string {
	for _, name := range upstreamRequestIDHeaders {
		value := strings.TrimSpace(header.Get(name))
		if sent != "" && value == sent {
			continue
		}
		if evidenceRequestID.MatchString(value) {
			return value
		}
	}
	return ""
}

// describeObject lists an object's field names with their JSON types, sorted,
// at most evidenceMaxKeys; a list also gives its length.
func describeObject(object map[string]any) string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for index, key := range keys {
		if index == evidenceMaxKeys {
			parts = append(parts, fmt.Sprintf("+%d", len(keys)-index))
			break
		}
		name := key
		if !evidenceKey.MatchString(name) {
			name = "?"
		}
		parts = append(parts, name+":"+jsonType(object[key]))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// describeItems describes the first entries read from images_path.
func describeItems(items []any) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, evidenceMaxItems)
	for index, item := range items {
		if index == evidenceMaxItems {
			parts = append(parts, fmt.Sprintf("+%d", len(items)-index))
			break
		}
		if object, ok := item.(map[string]any); ok {
			parts = append(parts, describeObject(object))
			continue
		}
		parts = append(parts, jsonType(item))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func jsonType(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		if typed == "" {
			return "empty_string"
		}
		return "string"
	case bool:
		return "bool"
	case float64:
		return "number"
	case []any:
		return fmt.Sprintf("array[%d]", len(typed))
	case map[string]any:
		return "object"
	default:
		return "other"
	}
}

// withExcerpt records the internal evidence on a provider failure.
func withExcerpt(err error, excerpt string) error {
	var provider *generation.ProviderError
	if errors.As(err, &provider) && provider.Failure != nil {
		provider.Failure.UpstreamExcerpt = excerpt
	}
	return err
}
