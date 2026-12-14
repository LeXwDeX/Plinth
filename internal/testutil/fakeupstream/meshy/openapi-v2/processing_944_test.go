package meshyopenapiv2

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #944: the v2 Retexture, Remesh, Resize, Convert and UV Unwrap creates, from
// the OpenAPI v2 document read on 2026-12-09 (RetextureRequest, RemeshRequest,
// ResizeRequest, ConvertRequest, UVUnwrapRequest and the five task outputs). No
// real v2 request of any of them exists, so every answer below is constructed
// from the document and every refusal text is ours.

func processingFixture(t *testing.T) *testkit.Fixture {
	t.Helper()
	return testkit.New(t, fakeupstream.Config{}, meshyopenapiv1.Version(), Version())
}

// source944 makes a succeeded one-call text-to-3d task to name as input_task_id.
func source944(t *testing.T, f *testkit.Fixture) string {
	t.Helper()
	id := create(t, f, oneCall(nil))
	finishOnTasks(t, f, id)
	return id
}

func retextureBody(extra map[string]any) map[string]any {
	body := map[string]any{
		"model_url": "https://assets.meshy.ai/source.glb", "texture_model": "meshy-7", "texture_prompt": "rusty metal",
		"enable_pbr": true, "texture_resolution": "8k", "target_formats": []string{"glb", "obj", "fbx", "stl", "usdz", "3mf"},
	}
	for key, value := range extra {
		if value == nil {
			delete(body, key)
		} else {
			body[key] = value
		}
	}
	return body
}

// Every processing create answers the task object alone and the task is read on
// the unified route; the output keys follow the page's output schema of each
// task type (Model3DOutput, MeshOutput, ModelWithThumbnailOutput).
func TestProcessingCreatesAreTaskObjectsReadOnTheUnifiedRoute(t *testing.T) {
	for _, tc := range []struct {
		route, typ string
		body       map[string]any
		credits    float64
		outputs    []string
		absent     []string
	}{
		{"/retexture", "retexture", retextureBody(nil), 15, []string{"model_urls", "thumbnail_url", "texture_urls"}, nil},
		{"/remesh", "remesh", map[string]any{"model_url": "https://assets.meshy.ai/source.glb", "topology": "quad", "target_polycount": 300000,
			"target_formats": []string{"glb", "fbx", "obj", "usdz", "stl", "3mf"}}, 5, []string{"model_urls", "thumbnail_url", "texture_urls"}, nil},
		{"/resize", "resize", map[string]any{"model_url": "https://assets.meshy.ai/source.glb", "resize_height": 1.8, "origin_at": "bottom"}, 1,
			[]string{"model_urls", "texture_urls"}, []string{"thumbnail_url"}},
		{"/convert", "convert", map[string]any{"model_url": "https://assets.meshy.ai/source.glb", "target_formats": []string{"glb", "fbx"}}, 1,
			[]string{"model_urls", "texture_urls"}, []string{"thumbnail_url"}},
		{"/uv-unwrap", "uv-unwrap", map[string]any{"model_url": "https://assets.meshy.ai/source.glb"}, 5,
			[]string{"model_urls", "thumbnail_url"}, []string{"texture_urls"}},
	} {
		t.Run(tc.typ, func(t *testing.T) {
			f := processingFixture(t)
			status, header, created := f.Do("POST", Prefix+tc.route, key, tc.body)
			if status != http.StatusAccepted || created["type"] != tc.typ || created["status"] != core.StatusPending {
				t.Fatalf("create = %d %v", status, created)
			}
			id := created["id"].(string)
			if _, alias := created["result"]; alias || created["output"] != nil || created["input"] == nil {
				t.Fatalf("the v2 create answers the task object alone, echoing the request: %v", created)
			}
			if got := header.Get("Location"); !strings.HasSuffix(got, "/tasks/"+id) || header.Get("Retry-After") == "" {
				t.Fatalf("create headers = %v", header)
			}
			if created["consumed_credits"].(float64) != tc.credits {
				t.Fatalf("consumed_credits = %v, want %v", created["consumed_credits"], tc.credits)
			}
			statuses, done := finishOnTasks(t, f, id)
			if strings.Join(statuses, ",") != "PENDING,IN_PROGRESS,SUCCEEDED" || done["type"] != tc.typ {
				t.Fatalf("flow = %v %v", statuses, done)
			}
			if _, flat := done["model_urls"]; flat || done["expires_at"] == nil {
				t.Fatalf("a v2 object keeps its results under output and expires its links: %v", done)
			}
			output := done["output"].(map[string]any)
			for _, name := range tc.outputs {
				if _, has := output[name]; !has {
					t.Errorf("output lacks %s: %v", name, output)
				}
			}
			for _, name := range tc.absent {
				if _, has := output[name]; has {
					t.Errorf("output carries %s: %v", name, output)
				}
			}
			// There is no per-type read or delete route on v2.
			if status, _, _ := f.Do("GET", Prefix+tc.route+"/"+id, key, nil); status != http.StatusNotFound {
				t.Fatalf("GET %s/{id} = %d", tc.route, status)
			}
			if status, _, _ := f.Do("DELETE", Prefix+"/tasks/"+id, key, nil); status != http.StatusOK {
				t.Fatalf("delete = %d", status)
			}
		})
	}
}

func TestRetextureOutputFollowsTheRequestedFormatsAndTextureMaps(t *testing.T) {
	f := processingFixture(t)
	status, _, created := f.Do("POST", Prefix+"/retexture", key, retextureBody(nil))
	if status != http.StatusAccepted {
		t.Fatalf("create = %d %v", status, created)
	}
	_, done := finishOnTasks(t, f, created["id"].(string))
	output := done["output"].(map[string]any)
	formats := output["model_urls"].(map[string]any)
	for _, name := range []string{"glb", "obj", "fbx", "stl", "usdz", "3mf", "mtl"} {
		if formats[name] == nil {
			t.Errorf("model_urls lacks %s: %v", name, formats)
		}
	}
	maps := output["texture_urls"].([]any)[0].(map[string]any)
	if maps["base_color"] == nil || maps["metallic"] == nil || maps["normal"] == nil || maps["roughness"] == nil || maps["emission"] != nil {
		t.Fatalf("texture maps follow enable_pbr and name all six keys: %v", maps)
	}
	if status, contentType, data := f.Download(formats["glb"].(string)); status != http.StatusOK || contentType != "model/gltf-binary" || len(data) == 0 {
		t.Fatalf("glb = %d %q %d bytes", status, contentType, len(data))
	}
	// Without enable_pbr and with one format only the base color and the GLB come back.
	status, _, plain := f.Do("POST", Prefix+"/retexture", key, retextureBody(map[string]any{"enable_pbr": nil, "texture_resolution": nil, "target_formats": nil}))
	if status != http.StatusAccepted || plain["consumed_credits"].(float64) != 10 {
		t.Fatalf("default retexture = %d %v", status, plain)
	}
	_, plainDone := finishOnTasks(t, f, plain["id"].(string))
	plainOutput := plainDone["output"].(map[string]any)
	if maps := plainOutput["texture_urls"].([]any)[0].(map[string]any); maps["base_color"] == nil || maps["metallic"] != nil {
		t.Fatalf("a base color texture only: %v", maps)
	}
}

func TestRetextureRequestRules(t *testing.T) {
	f := processingFixture(t)
	picture := pictureURI(t, 64)
	for name, tc := range map[string]struct {
		body map[string]any
		code string // "" means accepted
	}{
		"the Catalog default body":                 {retextureBody(nil), ""},
		"a task source":                            {retextureBody(map[string]any{"model_url": nil, "input_task_id": "@task"}), ""},
		"an image style":                           {retextureBody(map[string]any{"texture_prompt": nil, "texture_image_url": picture}), ""},
		"three views":                              {retextureBody(map[string]any{"texture_prompt": nil, "multiview_image_urls": []string{picture, picture, picture}}), ""},
		"v1 ai_model":                              {retextureBody(map[string]any{"ai_model": "meshy-7"}), "parameter_unknown"},
		"v1 text_style_prompt":                     {retextureBody(map[string]any{"texture_prompt": nil, "text_style_prompt": "rusty"}), "parameter_unknown"},
		"v1 image_style_url":                       {retextureBody(map[string]any{"texture_prompt": nil, "image_style_url": picture}), "parameter_unknown"},
		"v1 enable_original_uv":                    {retextureBody(map[string]any{"enable_original_uv": true}), "parameter_unknown"},
		"v1 hd_texture":                            {retextureBody(map[string]any{"hd_texture": true}), "parameter_unknown"},
		"v1 hd_texture null":                       {retextureBody(map[string]any{"hd_texture": false}), "parameter_unknown"},
		"v1 negative_prompt":                       {retextureBody(map[string]any{"negative_prompt": "blurry"}), "parameter_unknown"},
		"no source":                                {retextureBody(map[string]any{"model_url": nil}), "parameter_missing"},
		"both sources":                             {retextureBody(map[string]any{"input_task_id": "@task"}), "parameters_conflict"},
		"no texture model":                         {retextureBody(map[string]any{"texture_model": nil}), "parameter_missing"},
		"texture model outside the enum":           {retextureBody(map[string]any{"texture_model": "meshy-6"}), "parameter_invalid_value"},
		"no texture input":                         {retextureBody(map[string]any{"texture_prompt": nil}), "parameter_missing"},
		"prompt and image":                         {retextureBody(map[string]any{"texture_image_url": picture}), "parameters_conflict"},
		"prompt and views":                         {retextureBody(map[string]any{"multiview_image_urls": []string{picture}}), "parameters_conflict"},
		"image and views":                          {retextureBody(map[string]any{"texture_prompt": nil, "texture_image_url": picture, "multiview_image_urls": []string{picture}}), "parameters_conflict"},
		"all three":                                {retextureBody(map[string]any{"texture_image_url": picture, "multiview_image_urls": []string{picture}}), "parameters_conflict"},
		"a prompt of spaces counts as not sent":    {retextureBody(map[string]any{"texture_prompt": "   ", "texture_image_url": picture}), ""},
		"prompt over 800":                          {retextureBody(map[string]any{"texture_prompt": strings.Repeat("a", 801)}), "parameter_out_of_range"},
		"empty views":                              {retextureBody(map[string]any{"texture_prompt": nil, "multiview_image_urls": []string{}}), "parameter_out_of_range"},
		"five views":                               {retextureBody(map[string]any{"texture_prompt": nil, "multiview_image_urls": []string{picture, picture, picture, picture, picture}}), "parameter_out_of_range"},
		"views with meshy-6-lite":                  {retextureBody(map[string]any{"texture_prompt": nil, "multiview_image_urls": []string{picture}, "texture_model": "meshy-6-lite", "texture_resolution": "2k"}), "parameters_conflict"},
		"views with meshy-n1":                      {retextureBody(map[string]any{"texture_prompt": nil, "multiview_image_urls": []string{picture}, "texture_model": "meshy-n1", "texture_resolution": "2k", "enable_pbr": false}), ""},
		"meshy-n1 with a prompt":                   {retextureBody(map[string]any{"texture_model": "meshy-n1", "texture_resolution": "2k", "enable_pbr": false}), "parameters_conflict"},
		"meshy-n1 with PBR":                        {retextureBody(map[string]any{"texture_model": "meshy-n1", "texture_prompt": nil, "texture_image_url": picture, "texture_resolution": "2k"}), "parameters_conflict"},
		"meshy-n1 with 4k":                         {retextureBody(map[string]any{"texture_model": "meshy-n1", "texture_prompt": nil, "texture_image_url": picture, "texture_resolution": "4k", "enable_pbr": false}), "parameters_conflict"},
		"meshy-n1 base color":                      {retextureBody(map[string]any{"texture_model": "meshy-n1", "texture_prompt": nil, "texture_image_url": picture, "texture_resolution": "2k", "enable_pbr": false}), ""},
		"meshy-6-lite with 8k":                     {retextureBody(map[string]any{"texture_model": "meshy-6-lite"}), "parameters_conflict"},
		"meshy-6-lite 2k":                          {retextureBody(map[string]any{"texture_model": "meshy-6-lite", "texture_resolution": "2k"}), ""},
		"texture_resolution 16k":                   {retextureBody(map[string]any{"texture_resolution": "16k"}), "parameter_invalid_value"},
		"uv_mode regenerate":                       {retextureBody(map[string]any{"uv_mode": "regenerate"}), ""},
		"uv_mode outside the enum":                 {retextureBody(map[string]any{"uv_mode": "keep"}), "parameter_invalid_value"},
		"blend is not a retexture format":          {retextureBody(map[string]any{"target_formats": []string{"blend"}}), "parameter_invalid_value"},
		"thumbnail_resolution 2048":                {retextureBody(map[string]any{"thumbnail_resolution": 2048}), "parameter_invalid_value"},
		"thumbnail_resolution 1024":                {retextureBody(map[string]any{"thumbnail_resolution": 1024}), ""},
		"remove_lighting is accepted and ignored":  {retextureBody(map[string]any{"remove_lighting": false}), ""},
		"a style picture under 32 px":              {retextureBody(map[string]any{"texture_prompt": nil, "texture_image_url": pictureURI(t, 16)}), "parameter_invalid_value"},
		"a view under 32 px":                       {retextureBody(map[string]any{"texture_prompt": nil, "multiview_image_urls": []string{picture, pictureURI(t, 16)}}), "parameter_invalid_value"},
		"enable_pbr as text":                       {retextureBody(map[string]any{"enable_pbr": "yes"}), "parameter_invalid_type"},
		"a data URI holding something else":        {retextureBody(map[string]any{"model_url": "data:image/png;base64,AAAA"}), "parameter_invalid_value"},
		"a style picture labelled as a model":      {retextureBody(map[string]any{"texture_prompt": nil, "texture_image_url": strings.Replace(picture, "data:image/png", "data:model/gltf-binary", 1)}), "parameter_invalid_value"},
		"a GLB data URI of the official form":      {retextureBody(map[string]any{"model_url": "data:model/gltf-binary;base64,Z2xURg=="}), ""},
		"the octet-stream data URI Plinth used":    {retextureBody(map[string]any{"model_url": "data:application/octet-stream;base64,Z2xURg=="}), ""},
		"a data URI that is not base64":            {retextureBody(map[string]any{"model_url": "data:model/gltf-binary,Z2xURg=="}), "parameter_invalid_value"},
		"an input_task_id that is not a task uuid": {retextureBody(map[string]any{"model_url": nil, "input_task_id": "not-a-uuid"}), "parameter_invalid_value"},
	} {
		t.Run(name, func(t *testing.T) {
			body := map[string]any{}
			for field, value := range tc.body {
				if value == "@task" {
					value = source944(t, f)
				}
				body[field] = value
			}
			status, _, response := f.Do("POST", Prefix+"/retexture", key, body)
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

// The removed v1 keys answer 400 parameter_unknown even as null or false, and
// the message points to Convert and Resize (RemeshRequest, read 2026-12-09).
func TestRemeshRefusesTheRemovedV1Keys(t *testing.T) {
	f := processingFixture(t)
	for _, field := range []string{"resize_height", "resize_longest_side", "origin_at", "auto_size", "convert_format_only"} {
		for name, value := range map[string]any{"a value": 1.8, "null": nil, "false": false} {
			t.Run(field+" as "+name, func(t *testing.T) {
				status, _, response := f.Do("POST", Prefix+"/remesh", key, map[string]any{
					"model_url": "https://assets.meshy.ai/source.glb", field: value,
				})
				if status != http.StatusBadRequest || response["code"] != "parameter_unknown" || response["type"] != "invalid_input" {
					t.Fatalf("status %d body %v", status, response)
				}
				message, _ := response["message"].(string)
				if !strings.Contains(message, field) || !strings.Contains(message, "/openapi/v2/convert") || !strings.Contains(message, "/openapi/v2/resize") {
					t.Fatalf("message = %q", message)
				}
			})
		}
	}
}

func TestRemeshRequestRules(t *testing.T) {
	f := processingFixture(t)
	for name, tc := range map[string]struct {
		body map[string]any
		code string
	}{
		"the Catalog default body":            {map[string]any{"model_url": "https://a.test/m.glb", "topology": "quad", "target_polycount": 300000, "target_formats": []string{"glb", "fbx", "obj", "usdz", "stl", "3mf"}}, ""},
		"only a source":                       {map[string]any{"model_url": "https://a.test/m.glb"}, ""},
		"no source":                           {map[string]any{"topology": "quad"}, "parameter_missing"},
		"both sources":                        {map[string]any{"model_url": "https://a.test/m.glb", "input_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300"}, "parameters_conflict"},
		"v1 ai_model":                         {map[string]any{"model_url": "https://a.test/m.glb", "ai_model": "meshy-7"}, "parameter_unknown"},
		"topology outside the enum":           {map[string]any{"model_url": "https://a.test/m.glb", "topology": "hexagon"}, "parameter_invalid_value"},
		"target_polycount 99":                 {map[string]any{"model_url": "https://a.test/m.glb", "target_polycount": 99}, "parameter_out_of_range"},
		"target_polycount 300001":             {map[string]any{"model_url": "https://a.test/m.glb", "target_polycount": 300001}, "parameter_out_of_range"},
		"target_polycount 100":                {map[string]any{"model_url": "https://a.test/m.glb", "target_polycount": 100}, ""},
		"target_polycount as text":            {map[string]any{"model_url": "https://a.test/m.glb", "target_polycount": "300"}, "parameter_invalid_type"},
		"decimation_mode 3":                   {map[string]any{"model_url": "https://a.test/m.glb", "decimation_mode": 3}, ""},
		"decimation_mode 5":                   {map[string]any{"model_url": "https://a.test/m.glb", "decimation_mode": 5}, "parameter_out_of_range"},
		"blend is a remesh format":            {map[string]any{"model_url": "https://a.test/m.glb", "target_formats": []string{"blend"}}, ""},
		"a format outside the seven":          {map[string]any{"model_url": "https://a.test/m.glb", "target_formats": []string{"ply"}}, "parameter_invalid_value"},
		"null target_formats is the default":  {map[string]any{"model_url": "https://a.test/m.glb", "target_formats": nil}, ""},
		"empty target_formats is the default": {map[string]any{"model_url": "https://a.test/m.glb", "target_formats": []string{}}, ""},
		"thumbnail_resolution 256":            {map[string]any{"model_url": "https://a.test/m.glb", "thumbnail_resolution": 256}, "parameter_invalid_value"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+"/remesh", key, tc.body)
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

func TestResizeRequestRules(t *testing.T) {
	f := processingFixture(t)
	model := "https://a.test/m.glb"
	for name, tc := range map[string]struct {
		body map[string]any
		code string
	}{
		"the Catalog default body":        {map[string]any{"model_url": model, "resize_height": 1.8, "origin_at": "bottom"}, ""},
		"the longest side":                {map[string]any{"model_url": model, "resize_longest_side": 0.3, "origin_at": "center"}, ""},
		"auto size":                       {map[string]any{"model_url": model, "auto_size": true, "origin_at": "bottom"}, ""},
		"the origin alone":                {map[string]any{"model_url": model, "origin_at": "center"}, ""},
		"auto_size false is omitted":      {map[string]any{"model_url": model, "auto_size": false, "resize_height": 1}, ""},
		"neither a size nor an origin":    {map[string]any{"model_url": model}, "parameter_missing"},
		"auto_size false and no origin":   {map[string]any{"model_url": model, "auto_size": false}, "parameter_missing"},
		"two sizes":                       {map[string]any{"model_url": model, "resize_height": 1, "resize_longest_side": 1}, "parameters_conflict"},
		"a size with auto_size":           {map[string]any{"model_url": model, "resize_height": 1, "auto_size": true}, "parameters_conflict"},
		"a negative size":                 {map[string]any{"model_url": model, "resize_height": -1}, "parameter_out_of_range"},
		"a zero size":                     {map[string]any{"model_url": model, "resize_longest_side": 0}, "parameter_out_of_range"},
		"a size as text":                  {map[string]any{"model_url": model, "resize_height": "tall"}, "parameter_invalid_type"},
		"origin outside the enum":         {map[string]any{"model_url": model, "resize_height": 1, "origin_at": "top"}, "parameter_invalid_value"},
		"no source":                       {map[string]any{"resize_height": 1}, "parameter_missing"},
		"a field resize does not define":  {map[string]any{"model_url": model, "resize_height": 1, "topology": "quad"}, "parameter_unknown"},
		"a Remesh-style target_polycount": {map[string]any{"model_url": model, "resize_height": 1, "target_polycount": 100}, "parameter_unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+"/resize", key, tc.body)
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

func TestConvertAndUVUnwrapRequestRules(t *testing.T) {
	f := processingFixture(t)
	model := "https://a.test/m.glb"
	for name, tc := range map[string]struct {
		route string
		body  map[string]any
		code  string
	}{
		"convert to two formats":           {"/convert", map[string]any{"model_url": model, "target_formats": []string{"glb", "stl"}}, ""},
		"convert to blend":                 {"/convert", map[string]any{"model_url": model, "target_formats": []string{"blend"}}, ""},
		"convert without formats":          {"/convert", map[string]any{"model_url": model}, "parameter_missing"},
		"convert with an empty list":       {"/convert", map[string]any{"model_url": model, "target_formats": []string{}}, "parameter_missing"},
		"convert to an unknown format":     {"/convert", map[string]any{"model_url": model, "target_formats": []string{"ply"}}, "parameter_invalid_value"},
		"convert with a field of remesh":   {"/convert", map[string]any{"model_url": model, "target_formats": []string{"glb"}, "topology": "quad"}, "parameter_unknown"},
		"convert without a source":         {"/convert", map[string]any{"target_formats": []string{"glb"}}, "parameter_missing"},
		"convert with both sources":        {"/convert", map[string]any{"model_url": model, "input_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300", "target_formats": []string{"glb"}}, "parameters_conflict"},
		"unwrap a GLB url":                 {"/uv-unwrap", map[string]any{"model_url": model}, ""},
		"unwrap a GLB url with a query":    {"/uv-unwrap", map[string]any{"model_url": model + "?token=1"}, ""},
		"unwrap a GLB data URI":            {"/uv-unwrap", map[string]any{"model_url": "data:model/gltf-binary;base64,Z2xURg=="}, ""},
		"unwrap a model that is no GLB":    {"/uv-unwrap", map[string]any{"model_url": "https://a.test/m.fbx"}, "parameter_invalid_value"},
		"unwrap without a source":          {"/uv-unwrap", map[string]any{}, "parameter_missing"},
		"unwrap with a field it lacks":     {"/uv-unwrap", map[string]any{"model_url": model, "target_formats": []string{"glb"}}, "parameter_unknown"},
		"unwrap with both sources":         {"/uv-unwrap", map[string]any{"model_url": model, "input_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300"}, "parameters_conflict"},
		"unwrap an unknown task":           {"/uv-unwrap", map[string]any{"input_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300"}, "input_task_not_found"},
		"convert an unknown task is a 404": {"/convert", map[string]any{"input_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300", "target_formats": []string{"glb"}}, "input_task_not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+tc.route, key, tc.body)
			switch tc.code {
			case "":
				if status != http.StatusAccepted {
					t.Fatalf("a valid request got %d %v", status, response)
				}
			case "input_task_not_found":
				if status != http.StatusNotFound || response["code"] != "input_task_not_found" || response["type"] != "not_found" {
					t.Fatalf("status %d body %v", status, response)
				}
			default:
				if status != http.StatusBadRequest || response["code"] != tc.code {
					t.Fatalf("status %d body %v, want code %s", status, response, tc.code)
				}
			}
		})
	}
}

// A Convert or Resize of a model file has no texture maps of its own; of a task
// it lists that task's (MeshOutput, read 2026-12-09).
func TestConvertOfAFileHasNoTextureMaps(t *testing.T) {
	f := processingFixture(t)
	_, _, byURL := f.Do("POST", Prefix+"/convert", key, map[string]any{"model_url": "https://a.test/m.glb", "target_formats": []string{"glb"}})
	_, done := finishOnTasks(t, f, byURL["id"].(string))
	if textures := done["output"].(map[string]any)["texture_urls"].([]any); len(textures) != 0 {
		t.Fatalf("a model file has no texture set: %v", textures)
	}
}

// input_task_id of the processing steps names a succeeded task of the account;
// the Image to 3D and Text to 3D tasks the pages list are sources, and so is a
// task made on the v1 routes of this fake (whether the real v2 steps accept a v1
// task is a gap of the register).
func TestProcessingSourceTasks(t *testing.T) {
	f := processingFixture(t)
	source := source944(t, f)
	for _, tc := range []struct {
		route string
		body  map[string]any
	}{
		{"/retexture", retextureBody(map[string]any{"model_url": nil, "input_task_id": source})},
		{"/remesh", map[string]any{"input_task_id": source, "topology": "triangle"}},
		{"/resize", map[string]any{"input_task_id": source, "resize_height": 1.8}},
		{"/convert", map[string]any{"input_task_id": source, "target_formats": []string{"fbx"}}},
		{"/uv-unwrap", map[string]any{"input_task_id": source}},
	} {
		status, _, response := f.Do("POST", Prefix+tc.route, key, tc.body)
		if status != http.StatusAccepted || response["input"].(map[string]any)["input_task_id"] != source {
			t.Fatalf("%s from a succeeded task = %d %v", tc.route, status, response)
		}
	}
	// A source that has not succeeded is a 400.
	_, _, pending := f.Do("POST", Prefix+"/text-to-3d", key, oneCall(nil))
	if status, _, body := f.Do("POST", Prefix+"/uv-unwrap", key, map[string]any{"input_task_id": pending["id"]}); status != http.StatusBadRequest {
		t.Fatalf("a source that has not succeeded = %d %v", status, body)
	}
	// A task made on the v1 route is a source of the v2 step in this fake (the
	// real behavior is a gap of the register).
	status, _, v1 := f.Do("POST", meshyopenapiv1.Prefix+"/image-to-3d", key, map[string]any{
		"ai_model": "meshy-7.1", "image_url": pictureURI(t, 64), "should_texture": false,
	})
	if status != http.StatusAccepted {
		t.Fatalf("v1 create = %d %v", status, v1)
	}
	v1ID := v1["result"].(string)
	for i := 0; i < 8; i++ {
		if _, _, polled := f.Do("GET", meshyopenapiv1.Prefix+"/image-to-3d/"+v1ID, key, nil); polled["status"] == core.StatusSucceeded {
			break
		}
	}
	if status, _, body := f.Do("POST", Prefix+"/remesh", key, map[string]any{"input_task_id": v1ID}); status != http.StatusAccepted {
		t.Fatalf("remesh of a v1 task = %d %v", status, body)
	}
}

// The Meshy T3 Preview mesh refusals of the pages: a Remesh or UV Unwrap of a
// task made with meshy-t3-preview, and a meshy-n1 Retexture of its quad mesh,
// answer 400 input_task_unsupported (RemeshRequest, UVUnwrapRequest and
// RetextureRequest, read 2026-12-09); a Retexture task that kept its quads
// cannot be remeshed.
func TestProcessingRefusesSourcesThePagesRefuse(t *testing.T) {
	f := processingFixture(t)
	picture := pictureURI(t, 64)
	t3 := create2(t, f, "/image-to-3d", catalogImageBody(t, map[string]any{"ai_model": "meshy-t3-preview", "image_url": picture, "topology": "quad", "target_polycount": 10000}))
	finishOnTasks(t, f, t3)
	standard := source944(t, f)
	for _, tc := range []struct {
		name, route string
		body        map[string]any
		code        string
	}{
		{"remesh of a T3 Preview task", "/remesh", map[string]any{"input_task_id": t3}, "input_task_unsupported"},
		{"unwrap of a T3 Preview task", "/uv-unwrap", map[string]any{"input_task_id": t3}, "input_task_unsupported"},
		{"meshy-n1 retexture of a T3 Preview quad task", "/retexture", retextureBody(map[string]any{"model_url": nil, "input_task_id": t3, "texture_model": "meshy-n1", "texture_prompt": nil, "texture_image_url": picture, "texture_resolution": "2k", "enable_pbr": false}), "input_task_unsupported"},
		{"meshy-7 retexture of a T3 Preview task", "/retexture", retextureBody(map[string]any{"model_url": nil, "input_task_id": t3}), ""},
		{"remesh of a standard task", "/remesh", map[string]any{"input_task_id": standard}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+tc.route, key, tc.body)
			if tc.code == "" {
				if status != http.StatusAccepted {
					t.Fatalf("status %d body %v", status, response)
				}
				return
			}
			if status != http.StatusBadRequest || response["code"] != tc.code || response["type"] != "invalid_input" {
				t.Fatalf("status %d body %v, want code %s", status, response, tc.code)
			}
		})
	}
	// A quad Remesh, retextured, keeps its quads and cannot be remeshed again.
	quad := create2(t, f, "/remesh", map[string]any{"input_task_id": standard, "topology": "quad"})
	finishOnTasks(t, f, quad)
	retextured := create2(t, f, "/retexture", retextureBody(map[string]any{"model_url": nil, "input_task_id": quad}))
	finishOnTasks(t, f, retextured)
	status, _, response := f.Do("POST", Prefix+"/remesh", key, map[string]any{"input_task_id": retextured})
	if status != http.StatusBadRequest || response["code"] != "input_task_unsupported" {
		t.Fatalf("remesh of a quad retexture = %d %v", status, response)
	}
	if status, _, response := f.Do("POST", Prefix+"/remesh", key, map[string]any{"input_task_id": quad}); status != http.StatusAccepted {
		t.Fatalf("remesh of a quad remesh = %d %v", status, response)
	}
}

// UV Unwrap refuses a mesh over its face limit with the page's message.
func TestUVUnwrapFaceLimit(t *testing.T) {
	f := processingFixture(t)
	big := create2(t, f, "/remesh", map[string]any{"model_url": "https://a.test/m.glb", "target_polycount": 100000})
	finishOnTasks(t, f, big)
	status, _, response := f.Do("POST", Prefix+"/uv-unwrap", key, map[string]any{"input_task_id": big})
	message, _ := response["message"].(string)
	if status != http.StatusBadRequest || response["type"] != "invalid_input" || !strings.Contains(message, "UV Unwrap maximum of 40,000") || !strings.Contains(message, "Run remesh first") {
		t.Fatalf("unwrap of a 100000-face task = %d %v", status, response)
	}
	small := create2(t, f, "/remesh", map[string]any{"model_url": "https://a.test/m.glb", "target_polycount": 30000})
	finishOnTasks(t, f, small)
	if status, _, response := f.Do("POST", Prefix+"/uv-unwrap", key, map[string]any{"input_task_id": small}); status != http.StatusAccepted {
		t.Fatalf("unwrap of a 30000-face task = %d %v", status, response)
	}
}

// create2 creates a task on a v2 processing route and answers its id.
func create2(t *testing.T, f *testkit.Fixture, route string, body map[string]any) string {
	t.Helper()
	status, _, response := f.Do("POST", Prefix+route, key, body)
	if status != http.StatusAccepted {
		t.Fatalf("POST %s = %d %v", route, status, response)
	}
	return response["id"].(string)
}

func catalogImageBody(t *testing.T, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{"ai_model": "meshy-7.1", "image_url": pictureURI(t, 64), "should_texture": false}
	for key, value := range extra {
		body[key] = value
	}
	return body
}
