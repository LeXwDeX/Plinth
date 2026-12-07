package openaiimagesv1

import (
	"encoding/base64"
	"net/http"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #811: a 2xx answer without a picture. The official reference documents only
// a data list of pictures and, for a refusal, a 4xx Error; what the real
// gateway sends when it finishes with HTTP 200 and no picture is not
// documented (the shapes below come from the field structure Plinth's #802
// evidence names, not from a recorded answer), so every shape here is
// constructed and the register keeps the real behavior as a gap.
const (
	// NoPictureShapeHeader picks the shape of a no-picture answer; the key
	// suffix fake-no-picture-<shape> does the same for a caller that cannot
	// add headers (the header wins). No shape means NoPictureDataEmpty; a key
	// suffix that names no shape is a free-form suffix and keeps the default,
	// while an unknown shape in the header answers 400.
	NoPictureShapeHeader = "X-Fake-No-Picture-Shape"

	// NoPictureDataAbsent answers a body without a data member.
	NoPictureDataAbsent = "data-absent"
	// NoPictureDataNull answers "data": null.
	NoPictureDataNull = "data-null"
	// NoPictureDataEmpty answers "data": [].
	NoPictureDataEmpty = "data-empty"
	// NoPictureDataNotList answers "data" as an object, not a list.
	NoPictureDataNotList = "data-not-list"
	// NoPictureImageFieldMissing answers one entry that has no b64_json but
	// another image field and a revised_prompt.
	NoPictureImageFieldMissing = "image-field-missing"
	// NoPictureB64Empty answers one entry whose b64_json is "".
	NoPictureB64Empty = "b64-empty"
	// NoPictureRefused answers an empty data list beside an error object that
	// names moderation_blocked and repeats the prompt in its message.
	NoPictureRefused = "refused"
	// NoPictureNoContent answers HTTP 204 with no body; it echoes the
	// X-Request-ID the client sent, as a gateway that has no ID of its own does.
	NoPictureNoContent = "no-content"

	// NoPictureRequestID is the upstream request ID the other shapes carry in
	// X-Request-Id (constructed: the committed samples record no headers).
	NoPictureRequestID = "req_fake_no_picture"
)

// NoPictureNote is the endpoint-table wording of the no-picture scenario.
const NoPictureNote = "The no-picture scenario (X-Fake-Scenario: no-picture, or the key fake-no-picture[-<shape>]; shape by " + NoPictureShapeHeader + "; a key suffix that names no shape keeps the default data-empty, an unknown shape in the header answers 400) answers a 2xx without a picture after the request passed validation, in the shapes data-absent, data-null, data-empty, data-not-list, image-field-missing, b64-empty, refused and no-content (a 204): constructed from the official schema, whose ImagesResponse requires only created (data may be absent) and whose Image requires no member (#811); every JSON shape keeps created; no real answer of this kind is recorded."

var noPictureShapes = []string{
	NoPictureDataAbsent, NoPictureDataNull, NoPictureDataEmpty, NoPictureDataNotList,
	NoPictureImageFieldMissing, NoPictureB64Empty, NoPictureRefused, NoPictureNoContent,
}

// noPictureShapeOf reads the shape a request asks for; an empty result is the
// default shape. A key suffix that names no shape is the free-form suffix every
// fake-<scenario>[-suffix] key may carry (such as fake-no-picture-key1), so it
// keeps the default shape; only the header refuses an unknown shape.
func noPictureShapeOf(r *http.Request) string {
	if shape := strings.TrimSpace(r.Header.Get(NoPictureShapeHeader)); shape != "" {
		return shape
	}
	if rest, ok := strings.CutPrefix(fakeupstream.BearerKey(r), fakeupstream.KeyPrefix+string(fakeupstream.ScenarioNoPicture)); ok {
		// ScenarioFromKey takes '-' or '_' after the scenario name.
		if strings.HasPrefix(rest, "-") || strings.HasPrefix(rest, "_") {
			rest = rest[1:]
		}
		if slices.Contains(noPictureShapes, rest) {
			return rest
		}
	}
	return ""
}

// writeNoPicture answers the no-picture scenario for a request that passed
// validation.
func (h *handler) writeNoPicture(w http.ResponseWriter, r *http.Request, endpoint, prompt string) {
	shape := noPictureShapeOf(r)
	if shape == "" {
		shape = NoPictureDataEmpty
	}
	if !slices.Contains(noPictureShapes, shape) {
		writeJSON(w, http.StatusBadRequest, h.errorBody(endpoint, "invalid_request_error", "invalid_value",
			"Unknown no-picture shape '"+shape+"'; the fake knows "+strings.Join(noPictureShapes, ", ")+".", nil))
		return
	}
	if shape == NoPictureNoContent {
		if id := r.Header.Get("X-Request-ID"); id != "" {
			w.Header().Set("X-Request-Id", id)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Picture bytes the shapes below carry in the wrong place, so a log that
	// repeated them would be caught.
	file, err := fakeupstream.ImageFile("png")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	encoded := base64.StdEncoding.EncodeToString(file.Data)
	body := fakeupstream.Clone(h.ok[endpoint])
	switch shape {
	case NoPictureDataAbsent:
		delete(body, "data")
	case NoPictureDataNull:
		body["data"] = nil
	case NoPictureDataEmpty:
		body["data"] = []any{}
	case NoPictureDataNotList:
		body["data"] = map[string]any{"b64_json": encoded}
	case NoPictureImageFieldMissing:
		body["data"] = []any{map[string]any{"revised_prompt": prompt, "image_base64": encoded}}
	case NoPictureB64Empty:
		body["data"] = []any{map[string]any{"b64_json": ""}}
	case NoPictureRefused:
		body["data"] = []any{}
		body["error"] = map[string]any{
			"code": "moderation_blocked", "type": "image_generation_user_error",
			"message": "Your request was rejected by the safety system: " + prompt,
		}
	}
	w.Header().Set("X-Request-Id", NoPictureRequestID)
	writeJSON(w, http.StatusOK, body)
}
