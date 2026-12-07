package jimengapiv3

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/align"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #930: Seedream 4.5 was stopped upstream on 2026-11-24 and the real service
// answers it with the recorded 404 (probe of 2026-12-07). The default fake does
// the same for text-to-image and image-to-image alike, echoing the model, and
// only VersionWithLegacySeedream45 keeps the former pictures.
func requireRetired404(t *testing.T, status int, decoded map[string]any, model string) {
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

func TestRetiredSeedream45AnswersTheRecordedNotFound(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	reference := align.DataURI(align.ReferencePNG(64))
	for name, request := range map[string]map[string]any{
		"text-to-image":  body("a cube", "b64_json", nil),
		"image-to-image": body("make the sphere blue", "b64_json", map[string]any{"image": []string{reference}}),
		"url answer":     body("a cube", "url", nil),
		"group":          sequential("a cube", "b64_json", 2),
		// The real probe sent no prompt and still got the 404: the model is
		// checked first.
		"no prompt":     {"model": Model},
		"invalid size":  body("a cube", "b64_json", map[string]any{"size": "10x10"}),
		"another build": body("a cube", "b64_json", map[string]any{"model": "doubao-seedream-4-5-260101"}),
	} {
		t.Run(name, func(t *testing.T) {
			status, decoded := generateRequest(f, request)
			requireRetired404(t, status, decoded, request["model"].(string))
			if _, has := decoded["data"]; has {
				t.Fatalf("a retired model must not answer a picture: %v", decoded)
			}
		})
	}
}

// Only 4.5 is retired: 4.0, 5.5 and a request without a model keep answering as
// before, and the legacy fake still draws 4.5 pictures.
func TestOtherModelsAndTheLegacyFakeAreNotRetired(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for _, model := range []string{"doubao-seedream-4-0-250828", model55, ""} {
		request := body("a cube", "b64_json", map[string]any{"model": model, "size": "2048x2048"})
		if status, decoded := generateRequest(f, request); status != http.StatusOK {
			t.Errorf("model %q: %d %v", model, status, decoded)
		}
	}
	legacy := newLegacyFixture(t, fakeupstream.Config{})
	status, decoded := generateRequest(legacy, body("a cube", "b64_json", nil))
	if status != http.StatusOK || testkit.Field(t, decoded, "model") != Model {
		t.Fatalf("the legacy fake must draw a 4.5 picture: %d %v", status, decoded)
	}
	// The legacy fake leaves the 4.5 request without a prompt as the 2026-10-29
	// 400, not the 404.
	if status, decoded = generateRequest(legacy, map[string]any{"model": Model}); status != http.StatusBadRequest {
		t.Fatalf("legacy 4.5 without a prompt: %d %v", status, decoded)
	}
}

// The code channel and the model-not-found scenario answer the recorded
// envelope with the requested model in the message (their interception used to
// run before the body was read, and answered a generic sentence).
func TestNotFoundCodeChannelAndScenarioNameTheRequestedModel(t *testing.T) {
	for variant, fixture := range map[string]*testkit.Fixture{
		"default": newFixture(t, fakeupstream.Config{}),
		"legacy":  newLegacyFixture(t, fakeupstream.Config{}),
	} {
		for _, model := range []string{Model, model55, "doubao-seedream-4-0-250828"} {
			request := body("a cube", "b64_json", map[string]any{"model": model})
			for name, headers := range map[string][]string{
				"code channel": {UpstreamCodeHeader, "InvalidEndpointOrModel.NotFound"},
				"scenario":     {"X-Fake-Scenario", "model-not-found"},
			} {
				status, _, decoded := fixture.Do("POST", Prefix+"/images/generations", key, request, headers...)
				t.Run(variant+"/"+name+"/"+model, func(t *testing.T) { requireRetired404(t, status, decoded, model) })
			}
		}
	}
}

// A request that names no model, or has no JSON body, still gets the real
// wording with the placeholder model name (what the service says then is not
// recorded).
func TestNotFoundWithoutAModelNamesThePlaceholder(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	// The scenario fires after the request is validated, so it can only name
	// the placeholder for a valid request without a model; an unreadable body is
	// reachable through the code channel only.
	status, _, decoded := f.Do("POST", Prefix+"/images/generations", key, map[string]any{"prompt": "a cube"}, "X-Fake-Scenario", "model-not-found")
	requireRetired404(t, status, decoded, unknownModel)
	for name, request := range map[string]any{
		"no model":      map[string]any{"prompt": "a cube"},
		"empty body":    testkit.Body{Data: nil, ContentType: "application/json"},
		"not JSON body": testkit.Body{Data: []byte("not json"), ContentType: "text/plain"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, decoded := f.Do("POST", Prefix+"/images/generations", key, request, UpstreamCodeHeader, "InvalidEndpointOrModel.NotFound")
			requireRetired404(t, status, decoded, unknownModel)
		})
	}
}

// An explicit failure request wins over the retired model (a test that asks for
// a code or a scenario keeps what it asked for), and the other 404 codes keep
// their constructed generic message.
func TestExplicitFailuresWinOverTheRetiredModel(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	request := body("a cube", "b64_json", nil)
	status, _, decoded := f.Do("POST", Prefix+"/images/generations", key, request, UpstreamCodeHeader, "AccessDenied")
	if status != http.StatusForbidden || testkit.Field(t, decoded, "error", "code") != "AccessDenied" {
		t.Fatalf("code header: %d %v", status, decoded)
	}
	status, _, decoded = f.Do("POST", Prefix+"/images/generations", key, request, "X-Fake-Scenario", "forbidden")
	if status != http.StatusForbidden || testkit.Field(t, decoded, "error", "code") != "AccessDenied" {
		t.Fatalf("scenario: %d %v", status, decoded)
	}
	// The failure scenarios only answer a request that passes the parameter
	// checks: a 4.5 request that would not (no prompt, a size out of bounds)
	// skips the 404 for them and gets the 400 of those checks, as the endpoint
	// note and the register say.
	for name, invalid := range map[string]map[string]any{
		"no prompt":    {"model": Model},
		"invalid size": body("a cube", "b64_json", map[string]any{"size": "10x10"}),
	} {
		for _, scenario := range []string{"forbidden", "model-not-found"} {
			status, _, decoded = f.Do("POST", Prefix+"/images/generations", key, invalid, "X-Fake-Scenario", scenario)
			if status != http.StatusBadRequest {
				t.Fatalf("%s with the %s scenario: %d %v", name, scenario, status, decoded)
			}
		}
	}
	status, _, decoded = f.Do("POST", Prefix+"/images/generations", key, request, UpstreamCodeHeader, "ModelNotOpen")
	message, _ := testkit.Field(t, decoded, "error", "message").(string)
	if status != http.StatusNotFound || testkit.Field(t, decoded, "error", "code") != "ModelNotOpen" ||
		strings.Contains(message, "does not exist or you do not have access") {
		t.Fatalf("ModelNotOpen keeps its generic message: %d %v", status, decoded)
	}
}
