package jimengapiv3

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/align"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #930, #933: the fake serves Seedream 4.0 and 5.5 only. Any other model gets
// the 404 the real service answered for the stopped Seedream 4.5 (probe of
// 2026-12-07, doubao-seedream-4-5-251128, stopped upstream on 2026-11-24): the
// recorded envelope, with the requested model in the message, before the prompt
// is checked.
func requireNotFound404(t *testing.T, status int, decoded map[string]any, model string) {
	t.Helper()
	want := "The model or endpoint " + model + " does not exist or you do not have access to it. Request id: [redacted]"
	if status != http.StatusNotFound ||
		testkit.Field(t, decoded, "error", "code") != "InvalidEndpointOrModel.NotFound" ||
		testkit.Field(t, decoded, "error", "type") != "Not Found" ||
		testkit.Field(t, decoded, "error", "param") != "" ||
		testkit.Field(t, decoded, "error", "message") != want {
		t.Fatalf("want the recorded 404 naming %s, got %d %v", model, status, decoded)
	}
}

func TestAnUnsupportedModelAnswersTheRecordedNotFound(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	reference := align.DataURI(align.ReferencePNG(64))
	// stopped is the Seedream 4.5 model of the real probe; the fake no longer
	// has a special case for it (#933), so it is one unsupported name among
	// others.
	const stopped = "doubao-seedream-4-5-251128"
	with := func(model string, extra map[string]any) map[string]any {
		request := body40("a cube", "b64_json", extra)
		request["model"] = model
		return request
	}
	for name, request := range map[string]map[string]any{
		"the stopped 4.5":            with(stopped, nil),
		"image-to-image":             with(stopped, map[string]any{"image": []string{reference}}),
		"url answer":                 with(stopped, map[string]any{"response_format": "url"}),
		"group":                      with(stopped, map[string]any{"sequential_image_generation": "auto"}),
		"another 4.5 build":          with("doubao-seedream-4-5-260101", nil),
		"invalid size":               with(stopped, map[string]any{"size": "10x10"}),
		"a model that never existed": with("doubao-seedream-9-9-990101", nil),
		// A deliberate difference: the real service serves an Ark inference
		// access point ("ep-..."), but the platform sends Model IDs only (#819
		// audit), so the fake does not model access points and answers the 404
		// (register jimeng-api-v3/unsupported-model-not-found-extended).
		"an access point": with("ep-20260101000000-abcde", nil),
		// The real probe sent no prompt and still got the 404: the model is
		// checked first.
		"no prompt": {"model": stopped},
	} {
		t.Run(name, func(t *testing.T) {
			status, decoded := generateRequest(f, request)
			requireNotFound404(t, status, decoded, request["model"].(string))
			if _, has := decoded["data"]; has {
				t.Fatalf("an unsupported model must not answer a picture: %v", decoded)
			}
		})
	}
}

// A request that names no model, or has no JSON body, is an unsupported model
// too, and gets the real wording with the placeholder model name (what the
// service says then is not recorded).
func TestARequestWithoutAModelNamesThePlaceholder(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for name, request := range map[string]any{
		"no model":      map[string]any{"prompt": "a cube", "size": "2048x2048"},
		"empty body":    testkit.Body{Data: nil, ContentType: "application/json"},
		"not JSON body": testkit.Body{Data: []byte("not json"), ContentType: "text/plain"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, decoded := f.Do("POST", Prefix+"/images/generations", key, request)
			requireNotFound404(t, status, decoded, unknownModel)
		})
	}
}

// Seedream 4.0 and 5.5 are the supported models and keep answering pictures.
func TestSupportedModelsAreNotAnsweredWithTheNotFound(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for _, model := range []string{model40, model55} {
		request := body40("a cube", "b64_json", map[string]any{"model": model, "size": "2048x2048"})
		if status, decoded := generateRequest(f, request); status != http.StatusOK {
			t.Errorf("model %q: %d %v", model, status, decoded)
		}
	}
}

// The code channel and the model-not-found scenario answer the recorded
// envelope with the requested model in the message (their interception used to
// run before the body was read, and answered a generic sentence), for supported
// and unsupported models alike.
func TestNotFoundCodeChannelAndScenarioNameTheRequestedModel(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for _, model := range []string{"doubao-seedream-4-5-251128", model55, model40} {
		request := body40("a cube", "b64_json", map[string]any{"model": model})
		for name, headers := range map[string][]string{
			"code channel": {UpstreamCodeHeader, "InvalidEndpointOrModel.NotFound"},
			"scenario":     {"X-Fake-Scenario", "model-not-found"},
		} {
			status, _, decoded := f.Do("POST", Prefix+"/images/generations", key, request, headers...)
			t.Run(name+"/"+model, func(t *testing.T) { requireNotFound404(t, status, decoded, model) })
		}
	}
	// The code channel also names the placeholder when the body has no model or
	// is not JSON (it fires before the model is checked).
	for name, request := range map[string]any{
		"no model":      map[string]any{"prompt": "a cube"},
		"empty body":    testkit.Body{Data: nil, ContentType: "application/json"},
		"not JSON body": testkit.Body{Data: []byte("not json"), ContentType: "text/plain"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, decoded := f.Do("POST", Prefix+"/images/generations", key, request, UpstreamCodeHeader, "InvalidEndpointOrModel.NotFound")
			requireNotFound404(t, status, decoded, unknownModel)
		})
	}
}

// An explicit failure request keeps what it asked for over the unsupported-model
// 404 when the fake answers it before the model is checked: any code of the
// code channel, and the scenarios that need no valid request. The scenarios that
// only answer a request passing the model and parameter checks (forbidden,
// model-not-found, service-unavailable, quota-exceeded, task-failed,
// lost-response) do not: an unsupported model gets the 404 first. The other 404
// codes keep their constructed generic message.
func TestExplicitFailuresAndTheUnsupportedModel(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	stopped := body40("a cube", "b64_json", map[string]any{"model": "doubao-seedream-4-5-251128"})
	status, _, decoded := f.Do("POST", Prefix+"/images/generations", key, stopped, UpstreamCodeHeader, "AccessDenied")
	if status != http.StatusForbidden || testkit.Field(t, decoded, "error", "code") != "AccessDenied" {
		t.Fatalf("code header: %d %v", status, decoded)
	}
	status, _, decoded = f.Do("POST", Prefix+"/images/generations", key, stopped, "X-Fake-Scenario", "rate-limit")
	if status != http.StatusTooManyRequests {
		t.Fatalf("a scenario answered before the model is checked: %d %v", status, decoded)
	}
	for _, scenario := range []string{"forbidden", "service-unavailable", "quota-exceeded", "task-failed"} {
		status, _, decoded = f.Do("POST", Prefix+"/images/generations", key, stopped, "X-Fake-Scenario", scenario)
		requireNotFound404(t, status, decoded, "doubao-seedream-4-5-251128")
	}
	status, _, decoded = f.Do("POST", Prefix+"/images/generations", key, body40("a cube", "b64_json", nil), UpstreamCodeHeader, "ModelNotOpen")
	message, _ := testkit.Field(t, decoded, "error", "message").(string)
	if status != http.StatusNotFound || testkit.Field(t, decoded, "error", "code") != "ModelNotOpen" ||
		strings.Contains(message, "does not exist or you do not have access") {
		t.Fatalf("ModelNotOpen keeps its generic message: %d %v", status, decoded)
	}
}
