package bailiancompatv1

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, Version())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return server
}

// post sends one request; headers are name, value pairs.
func post(t *testing.T, server *httptest.Server, key string, body any, headers ...string) (*http.Response, map[string]any) {
	t.Helper()
	raw, ok := body.(string)
	if !ok {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		raw = string(encoded)
	}
	request, _ := http.NewRequest(http.MethodPost, server.URL+Prefix+"/images/generations", strings.NewReader(raw))
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	for index := 0; index+1 < len(headers); index += 2 {
		request.Header.Set(headers[index], headers[index+1])
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var answer map[string]any
	if err := json.NewDecoder(response.Body).Decode(&answer); err != nil {
		t.Fatalf("HTTP %d is not JSON: %v", response.StatusCode, err)
	}
	return response, answer
}

func picture(t *testing.T, width, height int, alpha uint8) string {
	t.Helper()
	canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
	for index := 0; index < len(canvas.Pix); index += 4 {
		canvas.Pix[index], canvas.Pix[index+3] = 200, alpha
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, canvas); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes())
}

func with(changes map[string]any) map[string]any {
	return body("a red cube", "b64_json", changes)
}

func keys(object map[string]any) string {
	names := make([]string, 0, len(object))
	for name := range object {
		names = append(names, name)
	}
	slices.Sort(names)
	return strings.Join(names, ",")
}

func decodeInline(t *testing.T, answer map[string]any) image.Image {
	t.Helper()
	item := answer["data"].([]any)[0].(map[string]any)
	data, err := base64.StdEncoding.DecodeString(item["b64_json"].(string))
	if err != nil {
		t.Fatal(err)
	}
	decoded, format, err := image.Decode(bytes.NewReader(data))
	if err != nil || format != "png" {
		t.Fatalf("picture: %s, %v", format, err)
	}
	return decoded
}

// The answer keeps the documented keys (no request ID in the body), draws the
// requested size and meters by the output area, the references included.
func TestAnswerFollowsTheDocumentedShape(t *testing.T) {
	server := newServer(t)
	reference := picture(t, 64, 64, 255)
	for _, test := range []struct {
		size       string
		references int
		width      int
		height     int
		tier       string
	}{
		{"1024x1024", 0, 1024, 1024, "1k"},
		{"1024x1536", 2, 1024, 1536, "1k"}, // seen on the real service, no sample
		{"1500x1500", 2, 1500, 1500, "1k"}, // exactly 2,250,000 pixels
		{"1504x1500", 0, 1504, 1500, "2k"},
		{"2688x1512", 1, 2688, 1512, "2k"},
	} {
		changes := map[string]any{"size": test.size}
		if test.references > 0 {
			changes["image"] = slices.Repeat([]string{reference}, test.references)
		}
		response, answer := post(t, server, "key", with(changes))
		if response.StatusCode != http.StatusOK || response.Header.Get("x-request-id") == "" {
			t.Fatalf("%s: HTTP %d, request ID %q", test.size, response.StatusCode, response.Header.Get("x-request-id"))
		}
		if got := keys(answer); got != "created,data,usage" {
			t.Fatalf("keys = %s", got)
		}
		want := map[string]any{
			"output_width": float64(test.width), "output_height": float64(test.height),
			"input_image_count": float64(test.references), "input_image_type": "qima_input_" + test.tier,
			"output_image_count": float64(1), "output_image_type": "qima_output_" + test.tier,
		}
		if got := answer["usage"].(map[string]any); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s usage = %v, want %v", test.size, got, want)
		}
		if bounds := decodeInline(t, answer).Bounds(); bounds.Dx() != test.width || bounds.Dy() != test.height {
			t.Fatalf("%s drew %v", test.size, bounds)
		}
	}
}

func TestForceRGBADrawsRealTransparency(t *testing.T) {
	server := newServer(t)
	for _, transparent := range []bool{false, true} {
		_, answer := post(t, server, "key", with(map[string]any{"force_rgba": transparent, "size": "512x512"}))
		decoded := decodeInline(t, answer)
		_, _, _, alpha := decoded.At(0, 0).RGBA()
		if (alpha < 0xffff) != transparent {
			t.Fatalf("force_rgba %v: corner alpha %d", transparent, alpha)
		}
		if got := color.NRGBAModel.Convert(decoded.At(256, 256)).(color.NRGBA).A; got != 255 {
			t.Fatalf("force_rgba %v: subject alpha %d", transparent, got)
		}
	}
}

// The clear background of a real cut-out (#1480) is not black at alpha 0: it
// keeps a purple colour at alpha 0 to 2. A reader that drops the alpha channel
// shows it; one that composites over white shows white.
func TestForceRGBAHidesAColourUnderTheClearBackground(t *testing.T) {
	server := newServer(t)
	_, answer := post(t, server, "key", with(map[string]any{"force_rgba": true, "size": "512x512"}))
	drawn := decodeInline(t, answer).(*image.NRGBA)
	for corner, want := range map[image.Point]uint8{{}: 1, {X: 511}: 0, {Y: 511}: 0, {X: 511, Y: 511}: 2} {
		if got := drawn.NRGBAAt(corner.X, corner.Y); got != (color.NRGBA{R: 165, G: 57, B: 209, A: want}) {
			t.Errorf("corner %v = %v", corner, got)
		}
	}
	var clear, faint, dark int
	for index := 0; index < len(drawn.Pix); index += 4 {
		pixel := drawn.Pix[index : index+4]
		if pixel[3] > 2 {
			continue
		}
		clear++
		if pixel[3] > 0 {
			faint++
		}
		if pixel[0] < 100 || pixel[2] < 100 {
			dark++
		}
	}
	if clear < len(drawn.Pix)/4/4 || dark > 0 || faint*100 < clear*50 || faint*100 > clear*70 {
		t.Fatalf("%d background pixels, %d at alpha 1 or 2 (61 %% in the sample), %d without the colour", clear, faint, dark)
	}
}

// The real answers (2026-12-31, through a model gateway): the fake answers the
// sampled requests, a synthetic reference in place of the dropped one, with the
// sampled bodies apart from created and the picture.
func TestFakeMatchesTheRealSamples(t *testing.T) {
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		t.Fatal(err)
	}
	exchanges := samples.Find("POST /images/generations", samplePrefix)
	if len(exchanges) != 3 {
		t.Fatalf("the samples hold %d exchanges, want 3", len(exchanges))
	}
	server := newServer(t)
	colourTypes := map[bool]byte{false: 2, true: 6} // force_rgba: RGB, RGBA
	for _, exchange := range exchanges {
		var request, want map[string]any
		if json.Unmarshal(exchange.Request.Body.JSON, &request) != nil || json.Unmarshal(exchange.Response.Body.JSON, &want) != nil {
			t.Fatal("the sample is not JSON")
		}
		if _, edit := request["image"]; edit {
			request["image"] = []string{picture(t, 1024, 1024, 255)}
		}
		response, got := post(t, server, "key", request)
		if response.StatusCode != exchange.Response.Status {
			t.Fatalf("%v: HTTP %d %v, the real service %d", request["size"], response.StatusCode, got, exchange.Response.Status)
		}
		if id := response.Header.Get("x-request-id"); len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
			t.Errorf("x-request-id %q is not 32 hex digits", id)
		}
		if response.StatusCode == http.StatusOK {
			item := got["data"].([]any)[0].(map[string]any)
			data, err := base64.StdEncoding.DecodeString(item["b64_json"].(string))
			// IHDR: 8 bits a sample, the colour type, not interlaced.
			if err != nil || len(data) < 29 || data[24] != 8 || data[25] != colourTypes[request["force_rgba"] == true] || data[28] != 0 {
				t.Errorf("%v: not the sampled kind of PNG (%v)", request["size"], err)
			}
			if created := got["created"].(float64); created < 1e9 || created > 1e11 {
				t.Errorf("created %v is not in epoch seconds", created)
			}
			item["b64_json"], got["created"] = "ok", want["created"]
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%v: the fake answered %v, the real service %v", request["size"], got, want)
		}
	}
}

// A real edit with a mask answered 200 and ignored the area (one call through
// the gateway, no sample): the fake answers the picture it answers without one.
func TestMaskIsAcceptedAndIgnored(t *testing.T) {
	server := newServer(t)
	edit := map[string]any{"image": picture(t, 64, 64, 255), "size": "512x512"}
	_, plain := post(t, server, "key", with(edit))
	edit["mask"] = picture(t, 64, 64, 0)
	response, masked := post(t, server, "key", with(edit))
	if response.StatusCode != http.StatusOK || !reflect.DeepEqual(masked["data"], plain["data"]) || !reflect.DeepEqual(masked["usage"], plain["usage"]) {
		t.Fatalf("HTTP %d: the mask changed the answer", response.StatusCode)
	}
}

// #1483: a right mask as the second picture is followed, with the rest slightly
// redrawn. Any other second picture is an ordinary reference: never an error,
// always metered, and the white area means nothing.
func TestMaskAsTheSecondPictureIsFollowed(t *testing.T) {
	server := newServer(t)
	original := picture(t, 512, 512, 255)
	area := image.Rect(128, 128, 384, 256)
	mask := func(size int, white color.Color) string {
		canvas := image.NewNRGBA(image.Rect(0, 0, size, size))
		for y := range size {
			for x := range size {
				canvas.Set(x, y, color.Black)
				if image.Pt(x, y).In(area) {
					canvas.Set(x, y, white)
				}
			}
		}
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, canvas); err != nil {
			t.Fatal(err)
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes())
	}
	edit := func(prompt string, images ...string) image.Image {
		t.Helper()
		response, answer := post(t, server, "key", with(map[string]any{"prompt": prompt, "image": images, "size": "512x512", "consistent_edit": false}))
		if response.StatusCode != http.StatusOK || answer["usage"].(map[string]any)["input_image_count"] != float64(len(images)) {
			t.Fatalf("HTTP %d: %v", response.StatusCode, answer["usage"])
		}
		return decodeInline(t, answer)
	}
	// followed reports whether the change is the drawing in the area and a drift beside it.
	followed := func(result image.Image) bool {
		for y := range 512 {
			for x := range 512 {
				got := color.NRGBAModel.Convert(result.At(x, y)).(color.NRGBA)
				near := got.R >= 198 && got.R <= 199 && got.G >= 1 && got.G <= 2 && got.B >= 1 && got.B <= 2
				if near == image.Pt(x, y).In(area) {
					return false
				}
			}
		}
		return true
	}
	right := mask(512, color.White)
	if !followed(edit("图2是图1的蒙版", original, right)) || !followed(edit("image 2 is the mask", original, right, original)) {
		t.Error("a right mask was not followed")
	}
	for name, result := range map[string]image.Image{
		"no word of a mask": edit("a cat", original, right),
		"mask first":        edit("图2是图1的蒙版", right, original),
		"another size":      edit("图2是图1的蒙版", original, mask(400, color.White)),
		"alpha":             edit("图2是图1的蒙版", original, mask(512, color.Transparent)),
		"another colour":    edit("图2是图1的蒙版", original, mask(512, color.NRGBA{R: 250, G: 250, B: 250, A: 255})),
	} {
		if followed(result) {
			t.Errorf("%s: followed as a mask", name)
		}
	}
}

func TestDocumentedConstraintsAnswer400(t *testing.T) {
	server := newServer(t)
	reference := picture(t, 64, 64, 255)
	oversized := "data:image/png;base64," + base64.StdEncoding.EncodeToString(make([]byte, maxReferenceBytes+1))
	for name, test := range map[string]struct {
		changes map[string]any
		param   string
	}{
		"no prompt":                       {map[string]any{"prompt": ""}, "prompt"},
		"image null":                      {map[string]any{"image": nil}, "image"},
		"image empty array":               {map[string]any{"image": []string{}}, "image"},
		"eleven images":                   {map[string]any{"image": slices.Repeat([]string{reference}, 11)}, "image"},
		"image over 10 MB":                {map[string]any{"image": oversized}, "image"},
		"image side over 8000":            {map[string]any{"image": picture(t, 8001, 900, 255)}, "image"},
		"image ratio over 10":             {map[string]any{"image": picture(t, 110, 10, 255)}, "image"},
		"image not a picture":             {map[string]any{"image": "data:image/png;base64,AAAA"}, "image"},
		"image without a data URI":        {map[string]any{"image": "AAAA"}, "image"},
		"force_rgba with consistent_edit": {map[string]any{"image": reference, "force_rgba": true, "consistent_edit": true}, ""},
		"consistent_edit without image":   {map[string]any{"consistent_edit": true}, "consistent_edit"},
		"consistent_edit as a string":     {map[string]any{"image": reference, "consistent_edit": "true"}, ""},
		"consistent_edit with alpha":      {map[string]any{"image": picture(t, 64, 64, 100), "consistent_edit": true}, "image"},
		"force_rgba as a string":          {map[string]any{"force_rgba": "true"}, "force_rgba"},
		"n above one with b64_json":       {map[string]any{"n": 2}, "n"},
		"n as a string":                   {map[string]any{"n": "1"}, "n"},
		"n over six":                      {map[string]any{"n": 7, "response_format": "url"}, "n"},
		"size below 512x512":              {map[string]any{"size": "511x512"}, "size"},
		"size above 2048x2048":            {map[string]any{"size": "2049x2048"}, "size"},
		"size ratio over 8":               {map[string]any{"size": "4104x512"}, "size"},
		"size with an asterisk":           {map[string]any{"size": "1024*1024"}, "size"},
		"seed out of range":               {map[string]any{"seed": -1}, "seed"},
		"negative_prompt":                 {map[string]any{"negative_prompt": "blur"}, "negative_prompt"},
	} {
		t.Run(name, func(t *testing.T) {
			response, answer := post(t, server, "key", with(test.changes))
			failure, _ := answer["error"].(map[string]any)
			var param any // null for the refusal the real sample shows
			if test.param != "" {
				param = test.param
			}
			if response.StatusCode != http.StatusBadRequest || failure["code"] != "InvalidParameter" || failure["param"] != param ||
				failure["type"] != "invalid_request_error" || response.Header.Get("x-request-id") == "" {
				t.Fatalf("HTTP %d %v, want 400 on %v", response.StatusCode, answer, param)
			}
		})
	}
	// The same reference pictures at the bounds are taken.
	response, answer := post(t, server, "key", with(map[string]any{"size": "4096x512", "consistent_edit": true,
		"image": append(slices.Repeat([]string{reference}, 9), picture(t, 8000, 800, 255))}))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("HTTP %d %v", response.StatusCode, answer)
	}
}

func TestScenariosAnswerTheDocumentedErrors(t *testing.T) {
	server := newServer(t)
	for scenario, want := range map[fakeupstream.Scenario]struct {
		status int
		code   string
	}{
		fakeupstream.ScenarioInvalidKey:          {401, "invalid_api_key"},
		fakeupstream.ScenarioInsufficientBalance: {400, "Arrearage"},
		fakeupstream.ScenarioKeyQuota:            {403, "AllocationQuota.FreeTierOnly"},
		fakeupstream.ScenarioQuotaExceeded:       {429, "insufficient_quota"},
		fakeupstream.ScenarioRateLimit:           {429, "limit_requests"},
		fakeupstream.ScenarioForbidden:           {403, "AccessDenied.Unpurchased"},
		fakeupstream.ScenarioModelNotFound:       {404, "model_not_found"},
		fakeupstream.ScenarioTaskFailed:          {400, "DataInspectionFailed"},
		fakeupstream.ScenarioServerError:         {500, "InternalError"},
		fakeupstream.ScenarioServiceUnavailable:  {503, "ServiceUnavailable"},
	} {
		response, answer := post(t, server, fakeupstream.KeyPrefix+string(scenario), with(nil))
		failure, _ := answer["error"].(map[string]any)
		if response.StatusCode != want.status || failure["code"] != want.code || keys(failure) != "code,message,param,type" {
			t.Errorf("%s: HTTP %d %v, want %d %s", scenario, response.StatusCode, answer, want.status, want.code)
		}
		if (response.Header.Get("Retry-After") != "") != (want.status == 429) {
			t.Errorf("%s: Retry-After = %q", scenario, response.Header.Get("Retry-After"))
		}
	}
	if response, _ := post(t, server, "", with(nil)); response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no key: HTTP %d", response.StatusCode)
	}
	if response, answer := post(t, server, "key", with(map[string]any{"model": "qwen-image-9"})); response.StatusCode != http.StatusNotFound ||
		!strings.Contains(fmt.Sprint(answer), "qwen-image-9") {
		t.Fatalf("unknown model: HTTP %d %v", response.StatusCode, answer)
	}
	if response, _ := post(t, server, "key", "not json"); response.StatusCode != http.StatusBadRequest {
		t.Fatalf("not JSON: HTTP %d", response.StatusCode)
	}
}

// A url answer carries up to six pictures on signed addresses that expire.
func TestURLAnswer(t *testing.T) {
	server := newServer(t)
	fetch := func(address string) (int, []byte) {
		response, err := server.Client().Get(address)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		return response.StatusCode, data
	}
	_, answer := post(t, server, "key", with(map[string]any{"response_format": "url", "n": 6, "size": "512x512"}))
	seen := map[string]bool{}
	for _, entry := range answer["data"].([]any) {
		item := entry.(map[string]any)
		address := item["url"].(string)
		if keys(item) != "url" || !strings.Contains(address, "Expires=") {
			t.Fatalf("item = %v", item)
		}
		status, data := fetch(address)
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		if status != http.StatusOK || err != nil || format != "png" || config.Width != 512 {
			t.Fatalf("%s: HTTP %d %s %v", address, status, format, err)
		}
		seen[string(data)] = true
	}
	if len(seen) != 6 || answer["usage"].(map[string]any)["output_image_count"] != float64(6) {
		t.Fatalf("%d different pictures, usage %v", len(seen), answer["usage"])
	}
	for scenario, want := range map[fakeupstream.Scenario]int{
		fakeupstream.ScenarioArtifactExpired: http.StatusForbidden, fakeupstream.ScenarioArtifactNotFound: http.StatusNotFound,
	} {
		_, answer := post(t, server, fakeupstream.KeyPrefix+string(scenario), with(map[string]any{"response_format": "url", "size": "512x512"}))
		if status, _ := fetch(answer["data"].([]any)[0].(map[string]any)["url"].(string)); status != want {
			t.Fatalf("%s: HTTP %d, want %d", scenario, status, want)
		}
	}
}

func TestEndpointTable(t *testing.T) {
	server := newServer(t)
	samples, err := fakeupstream.LoadSamples(sampleFS, sampleFiles...)
	if err != nil {
		t.Fatal(err)
	}
	_, answer := post(t, server, "key", with(map[string]any{"response_format": "url", "size": "512x512"}))
	address := answer["data"].([]any)[0].(map[string]any)["url"].(string)
	testkit.AssertEndpointTable(t, endpoints, samples, func(endpoint fakeupstream.Endpoint) int {
		if endpoint.Method == http.MethodPost {
			response, _ := post(t, server, "key", with(nil))
			return response.StatusCode
		}
		response, err := server.Client().Get(address)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	})
}
