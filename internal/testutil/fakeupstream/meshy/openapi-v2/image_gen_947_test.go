package meshyopenapiv2

import (
	"bytes"
	"encoding/base64"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #947: the v2 Text to Image and Image to Image creates, from the two v2 pages
// and the OpenAPI schemas read on 2026-12-09. No real v2 sample exists for either
// route, so every answer below is constructed from the pages.

// catalogTextImage is the body the Catalog's nano-banana-3 text-to-image
// Offering builds by default (#947): ai_model, the 1:1 ratio, background opaque
// (the v1 default of remove_background false), multi-view off.
func catalogTextImage(extra map[string]any) map[string]any {
	body := map[string]any{
		"ai_model": "nano-banana-3", "prompt": "a robot", "aspect_ratio": "1:1", "background": "opaque", "generate_multi_view": false,
	}
	for field, value := range extra {
		body[field] = value
	}
	return body
}

func catalogEditImage(t *testing.T, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{
		"ai_model": "nano-banana-3", "prompt": "plain grey", "aspect_ratio": "1:1", "background": "opaque", "generate_multi_view": false,
		"reference_image_urls": []string{pictureURI(t, 64)},
	}
	for field, value := range extra {
		body[field] = value
	}
	return body
}

// drop removes the fields a test sets to nil, so a rule table can say "without".
func drop(body map[string]any) map[string]any {
	out := map[string]any{}
	for field, value := range body {
		if value != nil {
			out[field] = value
		}
	}
	return out
}

func TestTextToImageIsOneV2TaskReadOnTheUnifiedRoute(t *testing.T) {
	f := imageFixture(t)
	status, header, created := f.Do("POST", Prefix+"/text-to-image", key, catalogTextImage(nil))
	if status != http.StatusAccepted || created["type"] != "text-to-image" || created["status"] != core.StatusPending {
		t.Fatalf("create = %d %v", status, created)
	}
	id := created["id"].(string)
	if _, alias := created["result"]; alias || created["output"] != nil || created["input"].(map[string]any)["ai_model"] != "nano-banana-3" {
		t.Fatalf("the v2 create answers the task object alone, echoing the request: %v", created)
	}
	if got := header.Get("Location"); !strings.HasSuffix(got, "/tasks/"+id) || header.Get("Retry-After") == "" {
		t.Fatalf("create headers = %v", header)
	}
	if created["consumed_credits"].(float64) != 4 {
		t.Fatalf("consumed_credits = %v", created["consumed_credits"])
	}
	statuses, done := finishOnTasks(t, f, id)
	if strings.Join(statuses, ",") != "PENDING,IN_PROGRESS,SUCCEEDED" || done["type"] != "text-to-image" {
		t.Fatalf("flow = %v %v", statuses, done)
	}
	// The result is under output.image_urls, not at the top as on v1.
	if _, flat := done["image_urls"]; flat || done["expires_at"] == nil || done["task_error"] != nil {
		t.Fatalf("a v2 object keeps its results under output and expires its links: %v", done)
	}
	output := done["output"].(map[string]any)
	if len(output) != 1 {
		t.Fatalf("a picture task's output holds image_urls alone: %v", output)
	}
	urls := output["image_urls"].([]any)
	if len(urls) != 1 {
		t.Fatalf("image_urls = %v", urls)
	}
	if status, contentType, data := f.Download(urls[0].(string)); status != http.StatusOK || contentType != "image/png" || len(data) == 0 {
		t.Fatalf("picture = %d %q %d bytes", status, contentType, len(data))
	}
	// No per-type read or delete route exists on v2 for this endpoint.
	if status, _, _ := f.Do("GET", Prefix+"/text-to-image/"+id, key, nil); status != http.StatusNotFound {
		t.Fatalf("GET /text-to-image/{id} = %d", status)
	}
	if status, _, _ := f.Do("DELETE", Prefix+"/tasks/"+id, key, nil); status != http.StatusOK {
		t.Fatalf("delete = %d", status)
	}
	if status, _, gone := readTask(t, f, id); status != http.StatusNotFound || gone["code"] != "task_not_found" {
		t.Fatalf("deleted task = %d %v", status, gone)
	}
}

func TestTextToImageRequestRules(t *testing.T) {
	f := imageFixture(t)
	for name, tc := range map[string]struct {
		body map[string]any
		code string // "" means accepted
	}{
		"the Catalog default body":               {catalogTextImage(nil), ""},
		"no ai_model":                            {catalogTextImage(map[string]any{"ai_model": nil}), "parameter_missing"},
		"no prompt":                              {catalogTextImage(map[string]any{"prompt": nil}), "parameter_missing"},
		"whitespace prompt":                      {catalogTextImage(map[string]any{"prompt": "  "}), "parameter_invalid_value"},
		"ai_model outside the eleven":            {catalogTextImage(map[string]any{"ai_model": "nano-banana-4"}), "parameter_invalid_value"},
		"ai_model is case sensitive":             {catalogTextImage(map[string]any{"ai_model": "Nano-Banana-Pro"}), "parameter_invalid_value"},
		"nano-banana-2":                          {catalogTextImage(map[string]any{"ai_model": "nano-banana-2"}), ""},
		"a GPT Image model":                      {catalogTextImage(map[string]any{"ai_model": "gpt-image-2"}), ""},
		"v1 remove_background is removed":        {catalogTextImage(map[string]any{"remove_background": false}), "parameter_unknown"},
		"v1 remove_background true is removed":   {catalogTextImage(map[string]any{"remove_background": true, "background": nil}), "parameter_unknown"},
		"a field the page does not define":       {catalogTextImage(map[string]any{"seed": 1}), "parameter_unknown"},
		"background transparent":                 {catalogTextImage(map[string]any{"background": "transparent"}), ""},
		"no background is allowed":               {catalogTextImage(map[string]any{"background": nil}), ""},
		"background outside the enum":            {catalogTextImage(map[string]any{"background": "white"}), "parameter_invalid_value"},
		"aspect_ratio outside the seven":         {catalogTextImage(map[string]any{"aspect_ratio": "21:9"}), "parameter_invalid_value"},
		"3:2 on a nano-banana model":             {catalogTextImage(map[string]any{"aspect_ratio": "3:2"}), "parameters_conflict"},
		"2:3 on a nano-banana model":             {catalogTextImage(map[string]any{"ai_model": "nano-banana-2", "aspect_ratio": "2:3"}), "parameters_conflict"},
		"3:2 on a GPT Image model":               {catalogTextImage(map[string]any{"ai_model": "gpt-image-2-6-flare", "aspect_ratio": "3:2"}), ""},
		"2:3 on a GPT Image model":               {catalogTextImage(map[string]any{"ai_model": "gpt-image-2-5-sunburst", "aspect_ratio": "2:3"}), ""},
		"multi-view alone":                       {catalogTextImage(map[string]any{"generate_multi_view": true, "aspect_ratio": nil, "background": nil}), ""},
		"multi-view with aspect_ratio":           {catalogTextImage(map[string]any{"generate_multi_view": true, "background": nil}), "parameters_conflict"},
		"multi-view with background opaque":      {catalogTextImage(map[string]any{"generate_multi_view": true, "aspect_ratio": nil}), "parameters_conflict"},
		"multi-view with background transparent": {catalogTextImage(map[string]any{"generate_multi_view": true, "aspect_ratio": nil, "background": "transparent"}), ""},
		"multi-view false with aspect_ratio":     {catalogTextImage(map[string]any{"generate_multi_view": false}), ""},
		"multi-view null with aspect_ratio":      {catalogTextImage(map[string]any{"generate_multi_view": nil}), ""},
		"multi-view is a boolean":                {catalogTextImage(map[string]any{"generate_multi_view": "yes"}), "parameter_invalid_type"},
		"pose_mode a-pose":                       {catalogTextImage(map[string]any{"pose_mode": "a-pose"}), ""},
		"pose_mode outside the enum":             {catalogTextImage(map[string]any{"pose_mode": "sitting"}), "parameter_invalid_value"},
		"prompt is a string":                     {catalogTextImage(map[string]any{"prompt": 7}), "parameter_invalid_type"},
	} {
		t.Run(name, func(t *testing.T) {
			expectCreate(t, f, "/text-to-image", drop(tc.body), tc.code)
		})
	}
}

func TestImageToImageRequestRules(t *testing.T) {
	f := imageFixture(t)
	// A succeeded text-to-image task of the account and a model task that is no picture.
	source := createImage(t, f, "/text-to-image", catalogTextImage(nil))
	finishOnTasks(t, f, source)
	model := createImage(t, f, "/image-to-3d", catalogImage(t, nil))
	finishOnTasks(t, f, model)
	queued := createImage(t, f, "/text-to-image", catalogTextImage(map[string]any{"prompt": "queued"}))
	picture := pictureURI(t, 64)
	for name, tc := range map[string]struct {
		body   map[string]any
		status int
		code   string // "" means accepted
	}{
		"the Catalog default body":           {catalogEditImage(t, nil), 0, ""},
		"no ai_model":                        {catalogEditImage(t, map[string]any{"ai_model": nil}), 400, "parameter_missing"},
		"no prompt":                          {catalogEditImage(t, map[string]any{"prompt": nil}), 400, "parameter_missing"},
		"neither pictures nor a task":        {catalogEditImage(t, map[string]any{"reference_image_urls": nil}), 400, "parameter_missing"},
		"an empty picture list":              {catalogEditImage(t, map[string]any{"reference_image_urls": []string{}}), 400, "parameter_out_of_range"},
		"pictures that are not a list":       {catalogEditImage(t, map[string]any{"reference_image_urls": "data:image/png;base64,AA=="}), 400, "parameter_invalid_type"},
		"a task id that is not a string":     {catalogEditImage(t, map[string]any{"reference_image_urls": nil, "input_task_id": 7}), 400, "parameter_invalid_type"},
		"five pictures":                      {catalogEditImage(t, map[string]any{"reference_image_urls": []string{picture, picture, picture, picture, picture}}), 0, ""},
		"six pictures":                       {catalogEditImage(t, map[string]any{"reference_image_urls": []string{picture, picture, picture, picture, picture, picture}}), 400, "parameter_out_of_range"},
		"a picture under 32 px":              {catalogEditImage(t, map[string]any{"reference_image_urls": []string{pictureURI(t, 16)}}), 400, "input_file_invalid"},
		"a text-to-image task as the source": {catalogEditImage(t, map[string]any{"reference_image_urls": nil, "input_task_id": source}), 0, ""},
		"the task wins over the pictures":    {catalogEditImage(t, map[string]any{"input_task_id": source, "reference_image_urls": []string{pictureURI(t, 16)}}), 0, ""},
		"an unknown task":                    {catalogEditImage(t, map[string]any{"reference_image_urls": nil, "input_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300"}), 404, "input_task_not_found"},
		"a model task as the source":         {catalogEditImage(t, map[string]any{"reference_image_urls": nil, "input_task_id": model}), 400, "input_task_unsupported"},
		"a task that has not succeeded":      {catalogEditImage(t, map[string]any{"reference_image_urls": nil, "input_task_id": queued}), 400, "input_task_not_ready"},
		"v1 remove_background is removed":    {catalogEditImage(t, map[string]any{"remove_background": false}), 400, "parameter_unknown"},
		"pose_mode is a text-to-image field": {catalogEditImage(t, map[string]any{"pose_mode": "a-pose"}), 400, "parameter_unknown"},
		"3:2 on a nano-banana model":         {catalogEditImage(t, map[string]any{"aspect_ratio": "3:2"}), 400, "parameters_conflict"},
		"3:2 on a GPT Image model":           {catalogEditImage(t, map[string]any{"ai_model": "gpt-image-2", "aspect_ratio": "3:2"}), 0, ""},
		"multi-view with aspect_ratio":       {catalogEditImage(t, map[string]any{"generate_multi_view": true, "background": nil}), 400, "parameters_conflict"},
		"multi-view with background opaque":  {catalogEditImage(t, map[string]any{"generate_multi_view": true, "aspect_ratio": nil}), 400, "parameters_conflict"},
		"multi-view alone":                   {catalogEditImage(t, map[string]any{"generate_multi_view": true, "aspect_ratio": nil, "background": nil}), 0, ""},
		"ai_model outside the ten":           {catalogEditImage(t, map[string]any{"ai_model": "meshy-7.1"}), 400, "parameter_invalid_value"},
	} {
		t.Run(name, func(t *testing.T) {
			want := tc.status
			if tc.code == "" {
				want = http.StatusAccepted
			}
			status, _, response := f.Do("POST", Prefix+"/image-to-image", key, drop(tc.body))
			if status != want {
				t.Fatalf("status %d body %v, want %d", status, response, want)
			}
			if tc.code == "" {
				return
			}
			if response["code"] != tc.code || response["message"] == "" || response["type"] != "invalid_input" {
				t.Fatalf("body %v, want code %s", response, tc.code)
			}
			if _, has := response["doc_url"]; !has {
				t.Fatalf("the v2 error carries doc_url: %v", response)
			}
		})
	}
}

// expectCreate posts a body and checks the 400 code, or the 202 for "".
func expectCreate(t *testing.T, f *testkit.Fixture, route string, body map[string]any, code string) {
	t.Helper()
	status, _, response := f.Do("POST", Prefix+route, key, body)
	if code == "" {
		if status != http.StatusAccepted {
			t.Fatalf("a valid request got %d %v", status, response)
		}
		return
	}
	if status != http.StatusBadRequest || response["code"] != code || response["type"] != "invalid_input" || response["message"] == "" {
		t.Fatalf("status %d body %v, want code %s", status, response, code)
	}
	if _, has := response["doc_url"]; !has {
		t.Fatalf("the v2 error carries doc_url: %v", response)
	}
}

func createImage(t *testing.T, f *testkit.Fixture, route string, body map[string]any) string {
	t.Helper()
	status, _, response := f.Do("POST", Prefix+route, key, body)
	if status != http.StatusAccepted {
		t.Fatalf("create %s = %d %v", route, status, response)
	}
	return response["id"].(string)
}

// The documented messages of the two multi-view refusals, and the ones the v1
// field removal points to, are the pages' text.
func TestImageRefusalTextsOfThePages(t *testing.T) {
	f := imageFixture(t)
	for name, tc := range map[string]struct {
		body map[string]any
		text string
	}{
		"aspect_ratio with multi-view": {catalogTextImage(map[string]any{"generate_multi_view": true, "background": nil}), "aspect_ratio cannot be set when generate_multi_view is true"},
		"opaque with multi-view":       {catalogTextImage(map[string]any{"generate_multi_view": true, "aspect_ratio": nil}), "background cannot be opaque when generate_multi_view is true"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+"/text-to-image", key, drop(tc.body))
			if status != http.StatusBadRequest || response["message"] != tc.text {
				t.Fatalf("status %d body %v, want message %q", status, response, tc.text)
			}
		})
	}
	status, _, response := f.Do("POST", Prefix+"/text-to-image", key, catalogTextImage(map[string]any{"remove_background": true}))
	if status != http.StatusBadRequest || !strings.Contains(response["message"].(string), "send background") {
		t.Fatalf("the removed field points to its replacement: %d %v", status, response)
	}
}

func pictureOf(t *testing.T, f *testkit.Fixture, url string) image.Image {
	t.Helper()
	status, contentType, data := f.Download(url)
	if status != http.StatusOK || contentType != "image/png" {
		t.Fatalf("picture = %d %q", status, contentType)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func hasTransparency(picture image.Image) bool {
	bounds := picture.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 8 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 8 {
			if _, _, _, alpha := picture.At(x, y).RGBA(); alpha == 0 {
				return true
			}
		}
	}
	return false
}

// The default background is transparent and background opaque keeps it; a
// multi-view task delivers one transparent picture per view.
func TestImageBackgroundAndViewsFollowTheRequest(t *testing.T) {
	f := imageFixture(t)
	deliver := func(body map[string]any) (map[string]any, []any) {
		id := createImage(t, f, "/text-to-image", drop(body))
		_, done := finishOnTasks(t, f, id)
		return done, done["output"].(map[string]any)["image_urls"].([]any)
	}
	_, opaque := deliver(catalogTextImage(nil))
	if len(opaque) != 1 || hasTransparency(pictureOf(t, f, opaque[0].(string))) {
		t.Fatalf("background opaque keeps the background: %v", opaque)
	}
	_, removed := deliver(catalogTextImage(map[string]any{"background": nil}))
	if len(removed) != 1 || !hasTransparency(pictureOf(t, f, removed[0].(string))) {
		t.Fatalf("a request without background gets it removed: %v", removed)
	}
	_, views := deliver(catalogTextImage(map[string]any{"generate_multi_view": true, "aspect_ratio": nil, "background": nil}))
	if len(views) != 3 {
		t.Fatalf("a multi-view task delivers three views: %v", views)
	}
	seen := map[string]bool{}
	for _, view := range views {
		picture := pictureOf(t, f, view.(string))
		if !hasTransparency(picture) {
			t.Errorf("a multi-view picture is transparent")
		}
		seen[view.(string)] = true
	}
	if len(seen) != 3 {
		t.Errorf("the three views are three files: %v", views)
	}
}

func TestPosedNanoBananaPictureIsAlwaysThreeByFour(t *testing.T) {
	f := imageFixture(t)
	size := func(extra map[string]any) (int, int) {
		id := createImage(t, f, "/text-to-image", catalogTextImage(extra))
		_, done := finishOnTasks(t, f, id)
		bounds := pictureOf(t, f, done["output"].(map[string]any)["image_urls"].([]any)[0].(string)).Bounds()
		return bounds.Dx(), bounds.Dy()
	}
	if width, height := size(map[string]any{"pose_mode": "a-pose", "aspect_ratio": "16:9"}); width != 1024 || height != 1365 {
		t.Errorf("a posed nano-banana picture is 3:4 whatever aspect_ratio says: %dx%d", width, height)
	}
	if width, height := size(map[string]any{"pose_mode": "a-pose", "ai_model": "gpt-image-2", "aspect_ratio": "16:9"}); width != 1820 || height != 1024 {
		t.Errorf("a GPT Image model keeps aspect_ratio: %dx%d", width, height)
	}
	if width, height := size(map[string]any{"aspect_ratio": "16:9"}); width != 1820 || height != 1024 {
		t.Errorf("no pose keeps aspect_ratio: %dx%d", width, height)
	}
}

func TestImageCreditsFollowThePricingPage(t *testing.T) {
	f := imageFixture(t)
	for model, want := range map[string]float64{
		"nano-banana": 3, "nano-banana-2": 6, "nano-banana-2-lite": 3, "nano-banana-2-1": 4, "nano-banana-3": 4, "nano-banana-pro": 9, "gpt-image-2": 9,
	} {
		_, _, created := f.Do("POST", Prefix+"/text-to-image", key, catalogTextImage(map[string]any{"ai_model": model}))
		if created["consumed_credits"].(float64) != want {
			t.Errorf("text %s = %v credits, want %v", model, created["consumed_credits"], want)
		}
	}
	_, _, edited := f.Do("POST", Prefix+"/image-to-image", key, catalogEditImage(t, map[string]any{"ai_model": "gpt-image-2"}))
	if edited["consumed_credits"].(float64) != 12 {
		t.Errorf("image GPT Image = %v credits, want 12", edited["consumed_credits"])
	}
}

// An image-to-image task takes the pictures of a text-to-image task and
// delivers its own, and the Image to 3D route takes either as input_task_id.
func TestImageTasksChainOnTheUnifiedRoute(t *testing.T) {
	f := imageFixture(t)
	text := createImage(t, f, "/text-to-image", catalogTextImage(nil))
	finishOnTasks(t, f, text)
	edit := createImage(t, f, "/image-to-image", catalogEditImage(t, map[string]any{"reference_image_urls": nil, "input_task_id": text}))
	_, done := finishOnTasks(t, f, edit)
	if done["type"] != "image-to-image" || len(done["output"].(map[string]any)["image_urls"].([]any)) != 1 {
		t.Fatalf("image-to-image = %v", done)
	}
	three := catalogImage(t, map[string]any{"input_task_id": edit})
	delete(three, "image_url")
	createImage(t, f, "/image-to-3d", three)
}

// #979: v2 pictures are what the request asks for; an edit of an earlier task
// is made from that task's picture, and the views of a multi-view task differ.
func TestPicturesFollowTheRequest(t *testing.T) {
	f := imageFixture(t)
	pictures := func(route string, body map[string]any) (string, [][]byte) {
		t.Helper()
		status, _, created := f.Do("POST", Prefix+route, key, drop(body))
		if status != http.StatusAccepted {
			t.Fatalf("create = %d %v", status, created)
		}
		_, done := finishOnTasks(t, f, created["id"].(string))
		var out [][]byte
		for _, address := range done["output"].(map[string]any)["image_urls"].([]any) {
			_, _, data := f.Download(address.(string))
			out = append(out, data)
		}
		return created["id"].(string), out
	}
	draw := func(prompt string, reference []byte) []byte {
		route, body := "/text-to-image", catalogTextImage(map[string]any{"prompt": prompt})
		if reference != nil {
			route, body = "/image-to-image", catalogEditImage(t, map[string]any{"prompt": prompt,
				"reference_image_urls": []string{"data:image/png;base64," + base64.StdEncoding.EncodeToString(reference)}})
		}
		_, out := pictures(route, body)
		return out[0]
	}
	testkit.AssertPicturesFollowTheRequest(t, draw)

	id, first := pictures("/text-to-image", catalogTextImage(map[string]any{"prompt": "a green knight"}))
	_, chained := pictures("/image-to-image", catalogEditImage(t, map[string]any{"prompt": "clean up", "reference_image_urls": nil, "input_task_id": id}))
	direct := draw("clean up", first[0])
	one, err := imageinspect.Decode(chained[0], imageinspect.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	two, err := imageinspect.Decode(direct, imageinspect.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(one.Pix, two.Pix) {
		t.Error("an edit of a task differs from the edit of its picture")
	}

	_, views := pictures("/text-to-image", catalogTextImage(map[string]any{"prompt": "a green knight", "generate_multi_view": true, "aspect_ratio": nil, "background": nil}))
	if len(views) != 3 || bytes.Equal(views[0], views[1]) || bytes.Equal(views[0], views[2]) || bytes.Equal(views[1], views[2]) {
		t.Errorf("%d views, not three different ones", len(views))
	}

	// A reference with no plain background once panicked on its back view.
	board := image.NewGray(image.Rect(0, 0, 64, 64))
	for index := range board.Pix {
		board.Pix[index] = uint8((index/8 + index/64/8) % 2 * 255)
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, board); err != nil {
		t.Fatal(err)
	}
	_, views = pictures("/image-to-image", catalogEditImage(t, map[string]any{"prompt": "a turnaround", "generate_multi_view": true, "aspect_ratio": nil, "background": nil,
		"reference_image_urls": []string{"data:image/png;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes())}}))
	if len(views) != 3 || bytes.Equal(views[0], views[1]) || bytes.Equal(views[0], views[2]) || bytes.Equal(views[1], views[2]) {
		t.Errorf("%d views of a photograph, not three different ones", len(views))
	}
}
