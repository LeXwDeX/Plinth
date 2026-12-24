package meshyopenapiv2

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #943: the v2 Image to 3D and Multi Image to 3D creates, from the two v2 pages
// read on 2026-12-09. No real v2 sample exists for either route, so every
// answer below is constructed from the pages.

func imageFixture(t *testing.T) *testkit.Fixture {
	t.Helper()
	return testkit.New(t, fakeupstream.Config{}, meshyopenapiv1.Version(), Version())
}

func pictureURI(t *testing.T, width int) string {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewGray(image.Rect(0, 0, width, 64))); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buffer.Bytes())
}

// catalogImage is the request the Catalog's meshy-7.1 image-to-3d Offering
// builds by default (#943): the old v1 body plus texture_model.
func catalogImage(t *testing.T, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{
		"ai_model": "meshy-7.1", "image_url": pictureURI(t, 64), "geometry_resolution": "4k", "topology": "triangle",
		"target_polycount": 300000, "target_formats": []string{"glb", "obj", "fbx", "stl", "usdz", "3mf"},
		"should_remesh": false, "should_texture": true, "texture_model": "meshy-7", "enable_pbr": true,
		"texture_resolution": "8k", "image_enhancement": true,
	}
	for key, value := range extra {
		body[key] = value
	}
	return body
}

func catalogMulti(t *testing.T, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{
		"ai_model": "meshy-7.1", "image_urls": []string{pictureURI(t, 64), pictureURI(t, 65)}, "geometry_resolution": "2k",
		"topology": "triangle", "target_formats": []string{"glb", "obj", "fbx", "stl", "usdz", "3mf"},
		"should_remesh": false, "should_texture": true, "texture_model": "meshy-7", "enable_pbr": true,
		"texture_resolution": "8k", "image_enhancement": true,
	}
	for key, value := range extra {
		body[key] = value
	}
	return body
}

func TestImageTo3DIsOneV2TaskReadOnTheUnifiedRoute(t *testing.T) {
	f := imageFixture(t)
	status, header, created := f.Do("POST", Prefix+"/image-to-3d", key, catalogImage(t, nil))
	if status != http.StatusAccepted || created["type"] != "image-to-3d" || created["status"] != core.StatusPending {
		t.Fatalf("create = %d %v", status, created)
	}
	id := created["id"].(string)
	if _, alias := created["result"]; alias || created["output"] != nil || created["input"].(map[string]any)["texture_model"] != "meshy-7" {
		t.Fatalf("the v2 create answers the task object alone, echoing the request: %v", created)
	}
	if got := header.Get("Location"); !strings.HasSuffix(got, "/tasks/"+id) || header.Get("Retry-After") == "" {
		t.Fatalf("create headers = %v", header)
	}
	// 20 for the mesh, 5 for the 4k Ultra geometry and 15 for the 8k texture.
	if created["consumed_credits"].(float64) != 40 {
		t.Fatalf("consumed_credits = %v", created["consumed_credits"])
	}
	statuses, done := finishOnTasks(t, f, id)
	if strings.Join(statuses, ",") != "PENDING,IN_PROGRESS,SUCCEEDED" || done["type"] != "image-to-3d" {
		t.Fatalf("flow = %v %v", statuses, done)
	}
	if _, flat := done["model_urls"]; flat || done["expires_at"] == nil || done["task_error"] != nil {
		t.Fatalf("a v2 object keeps its results under output and expires its links: %v", done)
	}
	output := done["output"].(map[string]any)
	for _, name := range []string{"model_urls", "thumbnail_url", "thumbnail_urls", "texture_urls"} {
		if _, has := output[name]; !has {
			t.Errorf("output lacks %s: %v", name, output)
		}
	}
	if _, has := output["target_polycount"]; has || output["thumbnail_urls"] != nil {
		t.Fatalf("a standard task has no target_polycount and no multi-view thumbnails: %v", output)
	}
	formats := output["model_urls"].(map[string]any)
	for _, name := range []string{"glb", "obj", "fbx", "stl", "usdz", "3mf", "mtl"} {
		if formats[name] == nil {
			t.Errorf("model_urls lacks %s: %v", name, formats)
		}
	}
	if status, contentType, data := f.Download(formats["glb"].(string)); status != http.StatusOK || contentType != "model/gltf-binary" || len(data) == 0 {
		t.Fatalf("glb = %d %q %d bytes", status, contentType, len(data))
	}
	maps := output["texture_urls"].([]any)[0].(map[string]any)
	if maps["base_color"] == nil || maps["metallic"] == nil || maps["normal"] == nil || maps["roughness"] == nil || maps["emission"] != nil {
		t.Fatalf("texture maps follow enable_pbr and name all six keys: %v", maps)
	}
	// No per-type read or delete route exists on v2 for this endpoint.
	if status, _, _ := f.Do("GET", Prefix+"/image-to-3d/"+id, key, nil); status != http.StatusNotFound {
		t.Fatalf("GET /image-to-3d/{id} = %d", status)
	}
	if status, _, _ := f.Do("DELETE", Prefix+"/tasks/"+id, key, nil); status != http.StatusOK {
		t.Fatalf("delete = %d", status)
	}
	if status, _, gone := readTask(t, f, id); status != http.StatusNotFound || gone["code"] != "task_not_found" {
		t.Fatalf("deleted task = %d %v", status, gone)
	}
}

func TestSmartTopologyImageTaskReportsItsPolycountAndPrice(t *testing.T) {
	f := imageFixture(t)
	request := catalogImage(t, map[string]any{"ai_model": "meshy-t2.5", "target_polycount": 15000})
	for _, name := range []string{"geometry_resolution", "topology", "should_remesh", "image_enhancement"} {
		delete(request, name)
	}
	status, _, created := f.Do("POST", Prefix+"/image-to-3d", key, request)
	if status != http.StatusAccepted {
		t.Fatalf("create = %d %v", status, created)
	}
	// 5 for the Smart Topology mesh and 15 for the 8k texture.
	if created["consumed_credits"].(float64) != 20 {
		t.Fatalf("consumed_credits = %v", created["consumed_credits"])
	}
	_, done := finishOnTasks(t, f, created["id"].(string))
	if output := done["output"].(map[string]any); output["target_polycount"] != float64(15000) {
		t.Fatalf("a Smart Topology task reports target_polycount: %v", output)
	}
}

func TestMeshOnlyImageTaskHasNoTextureAndNoTextureOptionIsJudged(t *testing.T) {
	f := imageFixture(t)
	// should_texture false: the texture options are ignored, never a 400 (v2
	// pages); an untextured task answers an empty texture set.
	request := catalogImage(t, map[string]any{"should_texture": false})
	delete(request, "enable_pbr")
	delete(request, "texture_model")
	request["texture_resolution"] = "8k"
	request["texture_prompt"] = "oak"
	request["texture_image_url"] = "https://example.test/a.png"
	status, _, created := f.Do("POST", Prefix+"/image-to-3d", key, request)
	if status != http.StatusAccepted {
		t.Fatalf("create = %d %v", status, created)
	}
	if created["consumed_credits"].(float64) != 25 {
		t.Fatalf("consumed_credits = %v", created["consumed_credits"])
	}
	_, done := finishOnTasks(t, f, created["id"].(string))
	if textures := done["output"].(map[string]any)["texture_urls"].([]any); len(textures) != 0 {
		t.Fatalf("an untextured task has no texture set: %v", textures)
	}
	if _, has := done["output"].(map[string]any)["model_urls"].(map[string]any)["mtl"]; has {
		t.Fatalf("an untextured OBJ has no material library: %v", done["output"])
	}
}

func TestImageTo3DRequestRules(t *testing.T) {
	f := imageFixture(t)
	picture := pictureURI(t, 64)
	for name, tc := range map[string]struct {
		body map[string]any
		code string // "" means accepted
	}{
		"the Catalog default body":                  {catalogImage(t, nil), ""},
		"no picture source":                         {map[string]any{"ai_model": "meshy-7.1", "should_texture": false}, "parameter_missing"},
		"textured without texture_model":            {catalogImage(t, map[string]any{"texture_model": nil}), "parameter_missing"},
		"texture_model outside the enum":            {catalogImage(t, map[string]any{"texture_model": "meshy-6"}), "parameter_invalid_value"},
		"meshy-7 is not a geometry model":           {catalogImage(t, map[string]any{"ai_model": "meshy-7", "geometry_resolution": "standard"}), "parameter_invalid_value"},
		"meshy-7.5 geometry":                        {catalogImage(t, map[string]any{"ai_model": "meshy-7.5"}), ""},
		"the standard alias":                        {catalogImage(t, map[string]any{"ai_model": "meshy-standard-latest"}), ""},
		"no ai_model is latest":                     {catalogImage(t, map[string]any{"ai_model": nil}), ""},
		"model_type is removed":                     {catalogImage(t, map[string]any{"model_type": "standard"}), "parameter_unknown"},
		"v1 parameter ultra_mode":                   {catalogImage(t, map[string]any{"ultra_mode": true}), "parameter_unknown"},
		"v1 parameter symmetry_mode":                {catalogImage(t, map[string]any{"symmetry_mode": "auto"}), "parameter_unknown"},
		"4k needs a newest model":                   {catalogImage(t, map[string]any{"ai_model": "meshy-6"}), "parameters_conflict"},
		"2k with meshy-6-lite":                      {catalogImage(t, map[string]any{"ai_model": "meshy-6-lite", "geometry_resolution": "2k"}), "parameters_conflict"},
		"Smart Topology takes no 2k":                {map[string]any{"ai_model": "meshy-t2.5", "image_url": picture, "should_texture": false, "geometry_resolution": "2k"}, "parameters_conflict"},
		"quad on Smart Topology":                    {map[string]any{"ai_model": "meshy-t2.5", "image_url": picture, "should_texture": false, "topology": "quad"}, "parameters_conflict"},
		"Smart Topology above its ceiling":          {map[string]any{"ai_model": "meshy-t2.5", "image_url": picture, "should_texture": false, "target_polycount": 30001}, "parameter_out_of_range"},
		"Smart Topology at its ceiling":             {map[string]any{"ai_model": "meshy-t2.5", "image_url": picture, "should_texture": false, "target_polycount": 30000}, ""},
		"t3 preview quad ceiling":                   {map[string]any{"ai_model": "meshy-t3-preview", "image_url": picture, "should_texture": false, "topology": "quad", "target_polycount": 15001}, "parameter_out_of_range"},
		"auto_polycount on t2.5":                    {map[string]any{"ai_model": "meshy-t2.5", "image_url": picture, "should_texture": false, "auto_polycount": true}, ""},
		"auto_polycount with target_polycount":      {map[string]any{"ai_model": "meshy-t2.5", "image_url": picture, "should_texture": false, "auto_polycount": true, "target_polycount": 8000}, "parameters_conflict"},
		"auto_polycount on a standard model":        {catalogImage(t, map[string]any{"auto_polycount": true}), "parameters_conflict"},
		"target_polycount remeshed out of range":    {catalogImage(t, map[string]any{"should_remesh": true, "target_polycount": 300001}), "parameter_out_of_range"},
		"target_polycount unchecked without remesh": {catalogImage(t, map[string]any{"target_polycount": 300001}), ""},
		"texture_prompt with texture_image_url":     {catalogImage(t, map[string]any{"texture_prompt": "oak", "texture_image_url": "https://example.test/a.png"}), "parameters_conflict"},
		"texture_prompt alone":                      {catalogImage(t, map[string]any{"texture_prompt": "oak"}), ""},
		"texture_prompt over 800":                   {catalogImage(t, map[string]any{"texture_prompt": strings.Repeat("a", 801)}), "parameter_out_of_range"},
		"meshy-n1 with PBR":                         {catalogImage(t, map[string]any{"texture_model": "meshy-n1", "texture_resolution": "2k"}), "parameters_conflict"},
		"meshy-n1 2k base color":                    {catalogImage(t, map[string]any{"texture_model": "meshy-n1", "texture_resolution": "2k", "enable_pbr": false}), ""},
		"meshy-n1 with 8k":                          {catalogImage(t, map[string]any{"texture_model": "meshy-n1", "enable_pbr": false}), "parameters_conflict"},
		"meshy-n1 with a texture prompt":            {catalogImage(t, map[string]any{"texture_model": "meshy-n1", "texture_resolution": "2k", "enable_pbr": false, "texture_prompt": "oak"}), "parameters_conflict"},
		"meshy-6-lite texture with 4k":              {catalogImage(t, map[string]any{"texture_model": "meshy-6-lite", "texture_resolution": "4k"}), "parameters_conflict"},
		"meshy-6-lite texture 2k with PBR":          {catalogImage(t, map[string]any{"texture_model": "meshy-6-lite", "texture_resolution": "2k"}), ""},
		"image_enhancement is ignored by 6-lite":    {catalogImage(t, map[string]any{"ai_model": "meshy-6-lite", "geometry_resolution": "standard"}), ""},
		"thumbnail_resolution 2048":                 {catalogImage(t, map[string]any{"thumbnail_resolution": 2048}), "parameter_invalid_value"},
		"empty pose_mode":                           {catalogImage(t, map[string]any{"pose_mode": ""}), "parameter_invalid_value"},
		"a-pose":                                    {catalogImage(t, map[string]any{"pose_mode": "a-pose"}), ""},
		"format outside the six":                    {catalogImage(t, map[string]any{"target_formats": []string{"blend"}}), "parameter_invalid_value"},
		"low poly needs the newest model":           {catalogImage(t, map[string]any{"add_low_poly": true, "ai_model": "meshy-7.1"}), "parameters_conflict"},
		"low_poly_detail without add_low_poly":      {catalogImage(t, map[string]any{"low_poly_detail": "high"}), "parameters_conflict"},
		"a picture under 32 px":                     {catalogImage(t, map[string]any{"image_url": pictureURI(t, 16)}), "parameter_invalid_value"},
	} {
		t.Run(name, func(t *testing.T) {
			body := map[string]any{}
			for field, value := range tc.body {
				if value != nil {
					body[field] = value
				}
			}
			status, _, response := f.Do("POST", Prefix+"/image-to-3d", key, body)
			if tc.code == "" {
				if status != http.StatusAccepted {
					t.Fatalf("a valid request got %d %v", status, response)
				}
				return
			}
			if status != http.StatusBadRequest || response["code"] != tc.code || response["type"] != "invalid_input" || response["message"] == "" {
				t.Fatalf("status %d body %v, want code %s", status, response, tc.code)
			}
			if _, has := response["doc_url"]; !has {
				t.Fatalf("the v2 error carries doc_url: %v", response)
			}
		})
	}
}

func TestMultiImageTo3DRequestRules(t *testing.T) {
	f := imageFixture(t)
	picture := pictureURI(t, 64)
	for name, tc := range map[string]struct {
		body map[string]any
		code string
	}{
		"the Catalog default body":                     {catalogMulti(t, nil), ""},
		"no pictures":                                  {map[string]any{"should_texture": false}, "parameter_missing"},
		"five pictures":                                {catalogMulti(t, map[string]any{"image_urls": []string{picture, picture, picture, picture, picture}}), "parameter_out_of_range"},
		"empty texture_image_urls":                     {catalogMulti(t, map[string]any{"texture_image_urls": []string{}}), "parameter_out_of_range"},
		"texture_image_urls alone":                     {catalogMulti(t, map[string]any{"texture_image_urls": []string{picture}}), ""},
		"texture_image_urls with texture_prompt":       {catalogMulti(t, map[string]any{"texture_image_urls": []string{picture}, "texture_prompt": "oak"}), "parameters_conflict"},
		"texture_image_urls with should_texture false": {catalogMulti(t, map[string]any{"texture_image_urls": []string{picture}, "should_texture": false}), ""},
		"model_type is removed":                        {catalogMulti(t, map[string]any{"model_type": "standard"}), "parameter_unknown"},
		"meshy-7 is not a geometry model":              {catalogMulti(t, map[string]any{"ai_model": "meshy-7"}), "parameter_invalid_value"},
		"Smart Topology is refused":                    {catalogMulti(t, map[string]any{"ai_model": "meshy-t2.5", "geometry_resolution": "standard"}), "parameter_invalid_value"},
		"2k with meshy-7.1":                            {catalogMulti(t, nil), ""},
		"4k with meshy-7.5":                            {catalogMulti(t, map[string]any{"ai_model": "meshy-7.5", "geometry_resolution": "4k"}), ""},
		"4k needs meshy-7.5 or latest":                 {catalogMulti(t, map[string]any{"geometry_resolution": "4k"}), "parameters_conflict"},
		"4k with latest":                               {catalogMulti(t, map[string]any{"geometry_resolution": "4k", "ai_model": "latest"}), ""},
		"meshy-6-lite is no texture model here":        {catalogMulti(t, map[string]any{"texture_model": "meshy-6-lite", "texture_resolution": "2k"}), "parameter_invalid_value"},
		"texture_model is ignored when mesh only":      {catalogMulti(t, map[string]any{"texture_model": "meshy-6-lite", "should_texture": false}), ""},
		"textured without texture_model":               {catalogMulti(t, map[string]any{"texture_model": nil}), "parameter_missing"},
		"meshy-n1 with 8k":                             {catalogMulti(t, map[string]any{"texture_model": "meshy-n1", "enable_pbr": false}), "parameters_conflict"},
		"image_enhancement is ignored by 6-lite":       {catalogMulti(t, map[string]any{"ai_model": "meshy-6-lite", "geometry_resolution": "standard"}), ""},
		"auto_polycount is not a field":                {catalogMulti(t, map[string]any{"auto_polycount": true}), "parameter_unknown"},
		"a picture under 32 px":                        {catalogMulti(t, map[string]any{"image_urls": []string{picture, pictureURI(t, 16)}}), "parameter_invalid_value"},
	} {
		t.Run(name, func(t *testing.T) {
			body := map[string]any{}
			for field, value := range tc.body {
				if value != nil {
					body[field] = value
				}
			}
			status, _, response := f.Do("POST", Prefix+"/multi-image-to-3d", key, body)
			if tc.code == "" {
				if status != http.StatusAccepted {
					t.Fatalf("a valid request got %d %v", status, response)
				}
				return
			}
			if status != http.StatusBadRequest || response["code"] != tc.code {
				t.Fatalf("status %d body %v, want code %s", status, response, tc.code)
			}
		})
	}
}

func TestMultiImageCreateIsRecordedInOrderAndPriced(t *testing.T) {
	f := imageFixture(t)
	front, left := pictureURI(t, 64), pictureURI(t, 65)
	status, _, created := f.Do("POST", Prefix+"/multi-image-to-3d", key, catalogMulti(t, map[string]any{"image_urls": []string{front, left}}))
	if status != http.StatusAccepted || created["type"] != "multi-image-to-3d" {
		t.Fatalf("create = %d %v", status, created)
	}
	// 20 for the mesh, 5 for the 2k Ultra geometry and 15 for the 8k texture.
	if created["consumed_credits"].(float64) != 40 {
		t.Fatalf("consumed_credits = %v", created["consumed_credits"])
	}
	_, _, raw := f.Raw("GET", fakeupstream.MultiImageRequestsPath, "", nil)
	if !strings.Contains(string(raw), created["id"].(string)) || !strings.Contains(string(raw), `"ai_model":"meshy-7.1"`) {
		t.Fatalf("the picture order record misses the v2 create: %s", raw)
	}
	_, done := finishOnTasks(t, f, created["id"].(string))
	if done["type"] != "multi-image-to-3d" || done["output"].(map[string]any)["model_urls"].(map[string]any)["glb"] == nil {
		t.Fatalf("multi-image task = %v", done)
	}
}

// input_task_id names a succeeded text-to-image or image-to-image task of the
// account; an unknown or non-matching id is 404 (v2 pages), a task that has not
// succeeded is 400.
func TestImageSourceTask(t *testing.T) {
	f := imageFixture(t)
	status, _, source := f.Do("POST", meshyopenapiv1.Prefix+"/text-to-image", key, map[string]any{"ai_model": "nano-banana-pro", "prompt": "a robot"})
	if status != http.StatusAccepted {
		t.Fatalf("source create = %d %v", status, source)
	}
	sourceID := source["result"].(string)
	request := func() map[string]any {
		return map[string]any{"input_task_id": sourceID, "should_texture": false}
	}
	if status, _, body := f.Do("POST", Prefix+"/image-to-3d", key, request()); status != http.StatusBadRequest || body["code"] != "input_task_not_ready" {
		t.Fatalf("a source that has not succeeded = %d %v", status, body)
	}
	for i := 0; i < 8; i++ {
		if _, _, polled := f.Do("GET", meshyopenapiv1.Prefix+"/text-to-image/"+sourceID, key, nil); polled["status"] == core.StatusSucceeded {
			break
		}
	}
	for _, route := range []string{"/image-to-3d", "/multi-image-to-3d"} {
		if status, _, body := f.Do("POST", Prefix+route, key, request()); status != http.StatusAccepted || body["input"].(map[string]any)["input_task_id"] != sourceID {
			t.Fatalf("%s from a succeeded image task = %d %v", route, status, body)
		}
		missing := map[string]any{"input_task_id": missingTask, "should_texture": false}
		if status, _, body := f.Do("POST", Prefix+route, key, missing); status != http.StatusNotFound || body["code"] != "input_task_not_found" || body["type"] != "not_found" {
			t.Fatalf("%s from an unknown task = %d %v", route, status, body)
		}
	}
	// A task of another type (a one-call text-to-3d task) does not match.
	other := create(t, f, oneCall(nil))
	finishOnTasks(t, f, other)
	if status, _, body := f.Do("POST", Prefix+"/image-to-3d", key, map[string]any{"input_task_id": other, "should_texture": false}); status != http.StatusNotFound || body["code"] != "task_not_found" {
		t.Fatalf("a non-matching task = %d %v", status, body)
	}
}
