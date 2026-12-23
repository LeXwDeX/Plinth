package openaiimagesv1

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

const key = "test-key"

func newFixture(t *testing.T, config fakeupstream.Config) *testkit.Fixture {
	t.Helper()
	return testkit.New(t, config, Version())
}

func generate(f *testkit.Fixture, body map[string]any, headers ...string) (int, map[string]any) {
	f.T.Helper()
	status, _, decoded := f.Do("POST", Prefix+"/images/generations", key, body, headers...)
	return status, decoded
}

func editBody(t *testing.T, partName string, withImage bool) testkit.Body {
	t.Helper()
	return editForm(t, partName, withImage, true)
}

// editForm builds an edit request; withModel false omits the optional model.
func editForm(t *testing.T, partName string, withImage, withModel bool) testkit.Body {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	if withModel {
		_ = writer.WriteField("model", Model)
	}
	_ = writer.WriteField("prompt", "make the cube blue")
	if withImage {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", `form-data; name="`+partName+`"; filename="reference.png"`)
		header.Set("Content-Type", "image/png")
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte("png bytes"))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return testkit.Body{ContentType: writer.FormDataContentType(), Data: buffer.Bytes()}
}

func edit(f *testkit.Fixture, body testkit.Body, headers ...string) (int, map[string]any) {
	f.T.Helper()
	status, _, decoded := f.Do("POST", Prefix+"/images/edits", key, body, headers...)
	return status, decoded
}

// picture decodes the inline picture of a success body and runs Plinth's
// delivery check over it.
func picture(t *testing.T, body map[string]any) []byte {
	t.Helper()
	encoded, _ := testkit.Field(t, body, "data", 0, "b64_json").(string)
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		t.Fatalf("data[0].b64_json is not base64 picture bytes: %v", err)
	}
	return data
}

func TestGenerationAndEditDeliverAValidInlinePicture(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, body := generate(f, map[string]any{"model": Model, "prompt": "a cube", "size": "1024x1024", "quality": "low"})
	if status != http.StatusOK {
		t.Fatalf("generation: %d %v", status, body)
	}
	if err := testkit.DeliveryErr(t, picture(t, body), "image", "", "image/png"); err != nil {
		t.Fatalf("generated picture fails the delivery check: %v", err)
	}
	if body["size"] != "1024x1024" || body["quality"] != "low" {
		t.Fatalf("the response should echo the request's size and quality: %v", body)
	}
	// Plinth sends the reference picture as image[]; the committed sample says image.
	for _, part := range []string{"image[]", "image"} {
		status, body = edit(f, editBody(t, part, true))
		if status != http.StatusOK {
			t.Fatalf("edit with %s: %d %v", part, status, body)
		}
		if err := testkit.DeliveryErr(t, picture(t, body), "image", "", "image/png"); err != nil {
			t.Fatalf("edited picture fails the delivery check: %v", err)
		}
	}
}

func TestRequestValidationAndAuthentication(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, header, _ := f.Raw("POST", Prefix+"/images/generations", "", map[string]any{"model": Model, "prompt": "x"})
	if status != http.StatusUnauthorized || !strings.HasPrefix(header.Get("Content-Type"), "text/plain") {
		t.Fatalf("no key: %d %s", status, header.Get("Content-Type"))
	}
	if status, body := generate(f, map[string]any{"model": Model}); status != http.StatusBadRequest || testkit.Field(t, body, "error", "param") != "prompt" {
		t.Fatalf("missing prompt: %d %v", status, body)
	}
	if status, body := generate(f, map[string]any{"prompt": "x"}); status != http.StatusBadRequest || testkit.Field(t, body, "error", "param") != "model" {
		t.Fatalf("missing model: %d %v", status, body)
	}
	if status, body := edit(f, editBody(t, "image", false)); status != http.StatusBadRequest || testkit.Field(t, body, "error", "param") != "image" {
		t.Fatalf("edit without a picture: %d %v", status, body)
	}
	// model is optional on POST /images/edits (official Create image edit
	// reference); generations still requires it.
	if status, body := edit(f, editForm(t, "image", true, false)); status != http.StatusOK {
		t.Fatalf("edit without model: %d %v", status, body)
	}
	if status, body := generate(f, map[string]any{"prompt": "x"}); status != http.StatusBadRequest || testkit.Field(t, body, "error", "param") != "model" {
		t.Fatalf("generation without model: %d %v", status, body)
	}
}

func TestFaultScenarios(t *testing.T) {
	short := fakeupstream.Config{TimeoutHold: 50 * time.Millisecond}
	request := map[string]any{"model": Model, "prompt": "x"}
	for scenario, want := range map[string]struct {
		status int
		code   string
	}{
		"insufficient-balance": {http.StatusTooManyRequests, "credit_balance_exhausted"},
		"key-quota":            {http.StatusTooManyRequests, "project_spend_limit_exceeded"},
		"quota-exceeded":       {http.StatusTooManyRequests, "quota_exceeded"},
		"forbidden":            {http.StatusForbidden, "eca_access_denied"},
		"service-unavailable":  {http.StatusServiceUnavailable, "server_is_overloaded"},
		"rate-limit":           {http.StatusTooManyRequests, "rate_limit_exceeded"},
		"server-error":         {http.StatusInternalServerError, "internal_error"},
		"task-failed":          {http.StatusBadRequest, "moderation_blocked"},
	} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t, short)
			status, body := generate(f, request, "X-Fake-Scenario", scenario)
			if status != want.status || testkit.Field(t, body, "error", "code") != want.code {
				t.Fatalf("%d %v", status, body)
			}
			// The edit endpoint answers the same faults.
			if status, _ = edit(f, editBody(t, "image", true), "X-Fake-Scenario", scenario); status != want.status {
				t.Fatalf("edit: %d", status)
			}
		})
	}
	// #579: the error-code guide (checked 2026-11-25) has no 402; a used-up
	// balance or spend limit is 429 with type insufficient_quota and the cause
	// in error.code, and these constructed answers have a null param.
	t.Run("billing answers are the guide's 429 with a null param", func(t *testing.T) {
		for _, scenario := range []string{"insufficient-balance", "key-quota", "rate-limit", "server-error", "task-failed"} {
			status, body := generate(newFixture(t, short), request, "X-Fake-Scenario", scenario)
			object, _ := body["error"].(map[string]any)
			if param, present := object["param"]; !present || param != nil {
				t.Fatalf("%s: param = %#v (present %t), want null: %v", scenario, param, present, body)
			}
			if status == http.StatusTooManyRequests && scenario != "rate-limit" && object["type"] != "insufficient_quota" {
				t.Fatalf("%s: type = %v", scenario, object["type"])
			}
		}
	})
	t.Run("quota exceeded carries the gateway quota object", func(t *testing.T) {
		_, body := generate(newFixture(t, short), request, "X-Fake-Scenario", "quota-exceeded")
		if testkit.Field(t, body, "error", "type") != "quota_exceeded" || testkit.Field(t, body, "error", "quota", "dimension") != "weekly" {
			t.Fatalf("%v", body)
		}
	})
	t.Run("service unavailable carries Retry-After", func(t *testing.T) {
		_, header, _ := newFixture(t, short).Raw("POST", Prefix+"/images/generations", key, request, "X-Fake-Scenario", "service-unavailable")
		if header.Get("Retry-After") != "1" {
			t.Fatalf("Retry-After = %q", header.Get("Retry-After"))
		}
	})
	t.Run("rate limit has Retry-After", func(t *testing.T) {
		_, header, _ := newFixture(t, short).Raw("POST", Prefix+"/images/generations", key, request, "X-Fake-Scenario", "rate-limit")
		if header.Get("Retry-After") != "1" {
			t.Fatalf("Retry-After = %q", header.Get("Retry-After"))
		}
	})
	t.Run("timeout and lost response drop the connection", func(t *testing.T) {
		for _, scenario := range []string{"timeout", "lost-response"} {
			f := newFixture(t, short)
			raw, _ := json.Marshal(request)
			req, _ := http.NewRequest("POST", f.Server.URL+Prefix+"/images/generations", bytes.NewReader(raw))
			req.Header.Set("Authorization", "Bearer "+key)
			req.Header.Set("X-Fake-Scenario", scenario)
			if response, err := http.DefaultClient.Do(req); err == nil {
				response.Body.Close()
				t.Fatalf("%s: got a response %d", scenario, response.StatusCode)
			}
		}
	})
	t.Run("a corrupt picture no longer passes the delivery check", func(t *testing.T) {
		status, body := generate(newFixture(t, short), request, "X-Fake-Scenario", "artifact-corrupt")
		if status != http.StatusOK {
			t.Fatalf("%d", status)
		}
		if err := testkit.DeliveryErr(t, picture(t, body), "image", "", "image/png"); err == nil {
			t.Fatal("a corrupt picture passed the delivery check")
		}
	})
	t.Run("a key prefix selects the scenario", func(t *testing.T) {
		f := newFixture(t, short)
		status, _, _ := f.Raw("POST", Prefix+"/images/generations", "fake-rate-limit-1", request)
		if status != http.StatusTooManyRequests {
			t.Fatalf("status = %d", status)
		}
	})
	t.Run("URL scenarios do not apply to inline pictures", func(t *testing.T) {
		for _, scenario := range []string{"artifact-404", "artifact-expired"} {
			if status, _ := generate(newFixture(t, short), request, "X-Fake-Scenario", scenario); status != http.StatusOK {
				t.Fatalf("%s: %d", scenario, status)
			}
		}
	})
}

func TestDriftFakeResponsesMatchTheRealSamples(t *testing.T) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, fakeupstream.Config{})
	checked := map[string]bool{}
	for endpoint, send := range map[string]func(valid bool) []byte{
		"/images/generations": func(valid bool) []byte {
			body := map[string]any{"model": Model}
			if valid {
				body["prompt"] = "a cube"
			}
			_, _, raw := f.Raw("POST", Prefix+"/images/generations", key, body)
			return raw
		},
		"/images/edits": func(valid bool) []byte {
			_, _, raw := f.Raw("POST", Prefix+"/images/edits", key, editBody(t, "image", valid))
			return raw
		},
	} {
		for _, exchange := range samples.Find("POST "+samplePrefix+endpoint, "") {
			switch exchange.Response.Status {
			case http.StatusOK:
				testkit.AssertSameShape(t, endpoint+" success", exchange.Response.Body.JSON, send(true))
				checked[endpoint+" ok"] = true
			case http.StatusBadRequest:
				testkit.AssertSameShape(t, endpoint+" 400", exchange.Response.Body.JSON, send(false))
				checked[endpoint+" 400"] = true
			}
		}
		for _, kind := range []string{" ok", " 400"} {
			if !checked[endpoint+kind] {
				t.Errorf("the sample has no %s%s exchange to compare", endpoint, kind)
			}
		}
	}
}

func TestEndpointTableIsCompleteAndHonest(t *testing.T) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, fakeupstream.Config{})
	testkit.AssertEndpointTable(t, endpoints, samples, func(endpoint fakeupstream.Endpoint) int {
		status, _, _ := f.Raw(endpoint.Method, Prefix+endpoint.Path, key, map[string]any{})
		return status
	})
}

func TestAlignmentReportIsCommittedAndClean(t *testing.T) {
	testkit.AssertAlignmentReport(t, "testdata/alignment-report.json", OfficialBase, true)
}

// #247: n returns that many distinct candidates. The committed samples only
// ask for one, so this is a constructed-from-docs behavior.
func TestGenerationReturnsEveryRequestedCandidate(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, body := generate(f, map[string]any{"model": Model, "prompt": "six cubes", "n": 6})
	if status != http.StatusOK {
		t.Fatalf("generation: %d %v", status, body)
	}
	data, ok := body["data"].([]any)
	if !ok || len(data) != 6 {
		t.Fatalf("data = %#v; want 6 candidates", body["data"])
	}
	seen := map[string]bool{}
	for index, raw := range data {
		item, _ := raw.(map[string]any)
		encoded, _ := item["b64_json"].(string)
		if encoded == "" || seen[encoded] {
			t.Fatalf("candidate %d is empty or duplicated", index)
		}
		seen[encoded] = true
		bytes, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(bytes) == 0 {
			t.Fatalf("candidate %d does not decode: %v", index, err)
		}
	}
}

// #244: an edit with a mask copies the reference picture and repaints only the
// mask's transparent pixels, so the bytes outside the mask stay identical.
func TestMaskedEditChangesOnlyTheMaskedPixels(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	source := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			source.SetNRGBA(x, y, color.NRGBA{R: 200, G: 40, B: 30, A: 255})
		}
	}
	mask := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if x >= 4 && x < 12 && y >= 4 && y < 12 {
				continue
			}
			mask.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	encode := func(picture image.Image) []byte {
		var buffer bytes.Buffer
		if err := png.Encode(&buffer, picture); err != nil {
			t.Fatal(err)
		}
		return buffer.Bytes()
	}
	build := func(maskBytes []byte) testkit.Body {
		var buffer bytes.Buffer
		writer := multipart.NewWriter(&buffer)
		_ = writer.WriteField("model", Model)
		_ = writer.WriteField("prompt", maskedPrompt)
		_ = writer.WriteField("background", "opaque")
		for name, data := range map[string][]byte{"image": encode(source), "mask": maskBytes} {
			header := make(textproto.MIMEHeader)
			header.Set("Content-Disposition", `form-data; name="`+name+`"; filename="`+name+`.png"`)
			header.Set("Content-Type", "image/png")
			part, err := writer.CreatePart(header)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = part.Write(data)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return testkit.Body{ContentType: writer.FormDataContentType(), Data: buffer.Bytes()}
	}
	status, body := edit(f, build(encode(mask)))
	if status != http.StatusOK {
		t.Fatalf("masked edit: %d %v", status, body)
	}
	outputBytes := picture(t, body)
	output, _, err := image.Decode(bytes.NewReader(outputBytes))
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			want := color.NRGBAModel.Convert(source.At(x, y)).(color.NRGBA)
			got := color.NRGBAModel.Convert(output.At(x, y)).(color.NRGBA)
			inside := x >= 4 && x < 12 && y >= 4 && y < 12
			if !inside && got != want {
				t.Fatalf("pixel %d,%d outside the mask changed: %+v -> %+v", x, y, want, got)
			}
			if inside && got == want {
				t.Fatalf("pixel %d,%d inside the mask did not change", x, y)
			}
		}
	}
	status, body = edit(f, build([]byte("not a mask")))
	if status != http.StatusBadRequest {
		t.Fatalf("corrupt mask status = %d %v", status, body)
	}
}

// #332: the official edit applies the mask to the first picture when several
// are sent; the fake composes the same way, so a Plinth call that sends the
// mask beside a list of references cannot mask the wrong one.
func TestMaskedEditAppliesToTheFirstPicture(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	solid := func(red, green, blue uint8) []byte {
		picture := image.NewNRGBA(image.Rect(0, 0, 8, 8))
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				picture.SetNRGBA(x, y, color.NRGBA{R: red, G: green, B: blue, A: 255})
			}
		}
		var buffer bytes.Buffer
		if err := png.Encode(&buffer, picture); err != nil {
			t.Fatal(err)
		}
		return buffer.Bytes()
	}
	mask := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			if x >= 2 && x < 6 && y >= 2 && y < 6 {
				continue
			}
			mask.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	var encodedMask bytes.Buffer
	if err := png.Encode(&encodedMask, mask); err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	_ = writer.WriteField("model", Model)
	_ = writer.WriteField("prompt", maskedPrompt)
	_ = writer.WriteField("background", "opaque")
	part := func(name string, data []byte) {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", `form-data; name="`+name+`"; filename="`+name+`.png"`)
		header.Set("Content-Type", "image/png")
		file, err := writer.CreatePart(header)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write(data)
	}
	first, second := solid(200, 40, 30), solid(30, 200, 40)
	part("image[]", first)
	part("image[]", second)
	part("mask", encodedMask.Bytes())
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	status, body := edit(f, testkit.Body{ContentType: writer.FormDataContentType(), Data: buffer.Bytes()})
	if status != http.StatusOK {
		t.Fatalf("masked edit = %d %v", status, body)
	}
	output, _, err := image.Decode(bytes.NewReader(picture(t, body)))
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			if x >= 2 && x < 6 && y >= 2 && y < 6 {
				continue
			}
			got := color.NRGBAModel.Convert(output.At(x, y)).(color.NRGBA)
			if got.R != 200 || got.G != 40 || got.B != 30 {
				t.Fatalf("pixel %d,%d outside the mask = %+v, want the first picture", x, y, got)
			}
		}
	}
}

// #1107: a masked edit over a white backdrop (a transparent picture the caller
// flattened) comes back as a drawing on that backdrop: off-white around it, and
// a white patch enclosed in it. Every candidate is drawn, all opaque.
func TestMaskedEditLeavesTheWhiteBackdropAroundTheDrawing(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	source := solidPNG(t, 64, 64, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	status, body := edit(f, editParts(t, [][]byte{source}, holedMask(t, 64, 64),
		map[string]string{"background": "opaque", "prompt": maskedPrompt, "n": "2"}))
	if status != http.StatusOK {
		t.Fatalf("masked edit: %d %v", status, body)
	}
	for index := 0; index < 2; index++ {
		decoded, _ := pictureAt(t, body, index)
		at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA) }
		drawn, backdrop, other := 0, 0, 0
		for y := 0; y < 64; y++ {
			for x := 0; x < 64; x++ {
				switch pixel := at(x, y); {
				case pixel.A != 255:
					t.Fatalf("candidate %d pixel %d,%d = %+v, want an opaque answer", index, x, y, pixel)
				case pixel.R == 255 && pixel.G == 255 && pixel.B == 255:
					other++
				case pixel.R >= 245 && pixel.R == pixel.G && pixel.G == pixel.B:
					backdrop++
				default:
					drawn++
				}
			}
		}
		if drawn == 0 || backdrop == 0 || other == 0 {
			t.Fatalf("candidate %d: drawn=%d off-white=%d white=%d", index, drawn, backdrop, other)
		}
		if at(32, 32) != (color.NRGBA{R: 255, G: 255, B: 255, A: 255}) {
			t.Fatalf("candidate %d centre = %+v, want the enclosed white patch", index, at(32, 32))
		}
	}
}

// #1349: over a cut-out part (content beside pure white in the masked area) the
// drawing is smaller than what was there: the content around it is painted over
// with the backdrop, and the content outside the mask is redrawn a little off.
func TestMaskedEditPaintsTheBackdropOverContent(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	red := color.NRGBA{R: 200, G: 40, B: 30, A: 255}
	source := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			source.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			if x < 32 {
				source.SetNRGBA(x, y, red)
			}
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, source); err != nil {
		t.Fatal(err)
	}
	status, body := edit(f, editParts(t, [][]byte{encoded.Bytes()}, holedMask(t, 64, 64),
		map[string]string{"background": "opaque", "prompt": maskedPrompt}))
	if status != http.StatusOK {
		t.Fatalf("masked edit: %d %v", status, body)
	}
	decoded, _ := pictureAt(t, body, 0)
	at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(decoded.At(x, y)).(color.NRGBA) }
	mask, err := png.Decode(bytes.NewReader(holedMask(t, 64, 64)))
	if err != nil {
		t.Fatal(err)
	}
	painted, halo := 0, 0
	for y := 0; y < 64; y++ {
		for x := 0; x < 32; x++ {
			_, _, _, alpha := mask.At(x, y).RGBA()
			got := at(x, y)
			switch darkest := min(got.R, got.G, got.B); {
			case alpha != 0:
				if got != (color.NRGBA{R: 193, G: 47, B: 37, A: 255}) {
					t.Fatalf("pixel %d,%d outside the mask = %v, want the red 7 off", x, y, got)
				}
			case darkest >= 253:
				painted++
			case darkest == 245:
				halo++
			}
		}
	}
	if painted == 0 || halo == 0 {
		t.Fatalf("%d pixels of the content became backdrop, %d halo", painted, halo)
	}
}

// maskedPrompt names the masked area the way Plinth's prompt_wraps does (#687).
const maskedPrompt = "Edit only the masked area: replace it. Keep everything outside the masked area exactly unchanged."

// #1107: the size asked for is the size of a masked edit too, not the
// reference picture's; the drawing and the pixels around it scale with it.
func TestMaskedEditIsDrawnAtTheRequestedSize(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	red := color.NRGBA{R: 200, G: 40, B: 30, A: 255}
	status, body := edit(f, editParts(t, [][]byte{solidPNG(t, 64, 64, red)}, holedMask(t, 64, 64),
		map[string]string{"background": "opaque", "prompt": maskedPrompt, "size": "1024x1024"}))
	if status != http.StatusOK || body["size"] != "1024x1024" {
		t.Fatalf("masked edit: %d size %v", status, body["size"])
	}
	output, err := png.Decode(bytes.NewReader(picture(t, body)))
	if err != nil {
		t.Fatal(err)
	}
	if size := output.Bounds().Size(); size != image.Pt(1024, 1024) {
		t.Fatalf("picture = %v, want the requested 1024x1024", size)
	}
	if got := color.NRGBAModel.Convert(output.At(4, 4)); got != red {
		t.Fatalf("outside the mask = %v, want the reference's %v", got, red)
	}
	if got := color.NRGBAModel.Convert(output.At(512, 512)); got == red {
		t.Fatal("the masked area did not change")
	}
}

// #687: the real gateway follows a mask only with an explicit background and a
// prompt that names the masked area. background=auto (or omitted) and a short
// prompt answer the spoiled shape it was seen to answer: a hole where the mask
// is clear and a recoloured picture around it.
func TestMaskedEditIsSpoiledWithoutExplicitBackgroundOrMaskedAreaPrompt(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	source := solidPNG(t, 64, 48, color.NRGBA{R: 200, G: 40, B: 30, A: 255})
	for name, fields := range map[string]map[string]string{
		"auto background":        {"background": "auto", "prompt": maskedPrompt},
		"omitted background":     {"prompt": maskedPrompt},
		"short prompt":           {"background": "opaque", "prompt": "换成红色"},
		"short prompt with auto": {"background": "auto", "prompt": "换个颜色"},
	} {
		t.Run(name, func(t *testing.T) {
			status, body := edit(f, editParts(t, [][]byte{source}, holedMask(t, 64, 48), fields))
			if status != http.StatusOK {
				t.Fatalf("masked edit: %d %v", status, body)
			}
			decoded, _ := pictureAt(t, body, 0)
			if got := color.NRGBAModel.Convert(decoded.At(32, 24)).(color.NRGBA); got.A != 0 {
				t.Fatalf("the masked area = %+v, want the erased hole", got)
			}
			if got := color.NRGBAModel.Convert(decoded.At(0, 0)).(color.NRGBA); got == (color.NRGBA{R: 200, G: 40, B: 30, A: 255}) {
				t.Fatal("a pixel outside the mask survived a spoiled edit")
			}
		})
	}
	for name, fields := range map[string]map[string]string{
		"opaque":      {"background": "opaque", "prompt": maskedPrompt},
		"transparent": {"background": "transparent", "prompt": "Change the color of the masked area to red."},
	} {
		t.Run("followed "+name, func(t *testing.T) {
			status, body := edit(f, editParts(t, [][]byte{source}, holedMask(t, 64, 48), fields))
			if status != http.StatusOK {
				t.Fatalf("masked edit: %d %v", status, body)
			}
			decoded, _ := pictureAt(t, body, 0)
			if got := color.NRGBAModel.Convert(decoded.At(0, 0)).(color.NRGBA); got != (color.NRGBA{R: 200, G: 40, B: 30, A: 255}) {
				t.Fatalf("a pixel outside the mask changed: %+v", got)
			}
		})
	}
}
