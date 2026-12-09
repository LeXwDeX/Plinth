package meshyopenapiv2

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #945: the v2 Rigging, Animation and Text to Motion creates, from the OpenAPI v2
// document read on 2026-12-09 (RiggingRequest, AnimationRequest,
// TextToMotionRequest, RigOutput, AnimateOutput, TextToMotionOutput). No real v2
// request of any of them exists, so every answer below is constructed from the
// document and every refusal text is ours.

// rigged finishes a Rigging of a finished text-to-3d task and answers the rig id.
func rigged(t *testing.T, f *testkit.Fixture, extra map[string]any) string {
	t.Helper()
	body := map[string]any{"input_task_id": source944(t, f)}
	for key, value := range extra {
		body[key] = value
	}
	id := create2(t, f, "/rigging", body)
	finishOnTasks(t, f, id)
	return id
}

func TestMotionCreatesAreTaskObjectsReadOnTheUnifiedRoute(t *testing.T) {
	f := processingFixture(t)
	rig := rigged(t, f, map[string]any{"skeleton_template": "meshyrig"})
	for _, tc := range []struct {
		route, typ string
		body       map[string]any
		credits    float64
		outputs    []string
	}{
		{"/rigging", "rig", map[string]any{"input_task_id": source944(t, f), "skeleton_template": "mixamo", "height_meters": 1.8}, 5,
			[]string{"rigged_character_glb_url", "rigged_character_fbx_url", "basic_animations"}},
		{"/animations", "animate", map[string]any{"rig_task_id": rig, "action_id": 0}, 3,
			[]string{"animation_glb_url", "animation_fbx_url", "processed_usdz_url", "processed_armature_fbx_url", "processed_animation_fps_fbx_url"}},
		{"/text-to-motion", "text-to-motion", map[string]any{"prompt": "a person waves", "duration": 3, "mode": "prime"}, 10,
			[]string{"motion_url", "motion_format", "duration_ms", "mode"}},
	} {
		t.Run(tc.typ, func(t *testing.T) {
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
			if _, flat := done["result"]; flat || done["expires_at"] == nil {
				t.Fatalf("a v2 object keeps its results under output and expires its links: %v", done)
			}
			output := done["output"].(map[string]any)
			for _, name := range tc.outputs {
				if _, has := output[name]; !has {
					t.Errorf("output lacks %s: %v", name, output)
				}
			}
			for name, value := range output {
				if value == "" {
					t.Errorf("output %s is \"\": a file that was not made is null on v2", name)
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

func TestRiggingOutputHoldsTheRigAndBothBasicAnimations(t *testing.T) {
	f := processingFixture(t)
	id := rigged(t, f, nil)
	_, _, done := readTask(t, f, id)
	output := done["output"].(map[string]any)
	clips, _ := output["basic_animations"].(map[string]any)
	for _, name := range []string{"walking_glb_url", "walking_fbx_url", "walking_armature_glb_url", "running_glb_url", "running_fbx_url", "running_armature_glb_url"} {
		if url, _ := clips[name].(string); !strings.HasPrefix(url, "http") {
			t.Errorf("basic_animations.%s = %v", name, clips[name])
		}
	}
	for _, name := range []string{"rigged_character_glb_url", "rigged_character_fbx_url"} {
		url, _ := output[name].(string)
		if !strings.HasPrefix(url, "http") {
			t.Fatalf("%s = %v", name, output[name])
		}
		if status, _, data := f.Download(url); status != http.StatusOK || len(data) == 0 {
			t.Fatalf("%s is not served: %d", name, status)
		}
	}
}

func TestRiggingRequestRulesOfTheDocument(t *testing.T) {
	f := processingFixture(t)
	source := source944(t, f)
	with := func(extra map[string]any) map[string]any {
		body := map[string]any{"input_task_id": source}
		for key, value := range extra {
			if value == nil {
				delete(body, key)
			} else {
				body[key] = value
			}
		}
		return body
	}
	for name, tc := range map[string]struct {
		body   map[string]any
		status int
		code   string
	}{
		"the plain request":                  {with(nil), http.StatusAccepted, ""},
		"a template and fingers":             {with(map[string]any{"skeleton_template": "unity_humanoid", "include_fingers": true, "height_meters": 1.7}), http.StatusAccepted, ""},
		"the explicit default template":      {with(map[string]any{"skeleton_template": "meshyrig"}), http.StatusAccepted, ""},
		"a glb url":                          {with(map[string]any{"input_task_id": nil, "model_url": "https://assets.meshy.ai/c.glb"}), http.StatusAccepted, ""},
		"a data uri":                         {with(map[string]any{"input_task_id": nil, "model_url": "data:model/gltf-binary;base64,Z2xURg=="}), http.StatusAccepted, ""},
		"neither source":                     {with(map[string]any{"input_task_id": nil}), http.StatusBadRequest, "parameter_missing"},
		"both sources":                       {with(map[string]any{"model_url": "https://assets.meshy.ai/c.glb"}), http.StatusBadRequest, "parameters_conflict"},
		"a url that is not a glb":            {with(map[string]any{"input_task_id": nil, "model_url": "https://assets.meshy.ai/c.fbx"}), http.StatusBadRequest, "parameter_invalid_value"},
		"texture_image_url is gone":          {with(map[string]any{"texture_image_url": "https://assets.meshy.ai/t.png"}), http.StatusBadRequest, "parameter_unknown"},
		"an unknown template":                {with(map[string]any{"skeleton_template": "godot_humanoid"}), http.StatusBadRequest, "parameter_invalid_value"},
		"a negative height":                  {with(map[string]any{"height_meters": -1}), http.StatusBadRequest, "parameter_out_of_range"},
		"fingers that are no switch":         {with(map[string]any{"include_fingers": "yes"}), http.StatusBadRequest, "parameter_invalid_type"},
		"an unknown animation_type":          {with(map[string]any{"animation_type": "bird"}), http.StatusBadRequest, "parameter_invalid_value"},
		"a quadruped":                        {with(map[string]any{"animation_type": "quadruped"}), http.StatusAccepted, ""},
		"a quadruped with a template":        {with(map[string]any{"animation_type": "quadruped", "skeleton_template": "mixamo"}), http.StatusBadRequest, "parameters_conflict"},
		"a quadruped with fingers":           {with(map[string]any{"animation_type": "quadruped", "include_fingers": true}), http.StatusBadRequest, "parameters_conflict"},
		"a quadruped with fingers set false": {with(map[string]any{"animation_type": "quadruped", "include_fingers": false}), http.StatusAccepted, ""},
		"an unknown source":                  {with(map[string]any{"input_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300"}), http.StatusBadRequest, "input_task_not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+"/rigging", key, tc.body)
			if status != tc.status || (tc.code != "" && (response["code"] != tc.code || response["type"] == nil || response["message"] == nil)) {
				t.Fatalf("status %d body %v, want %d %s", status, response, tc.status, tc.code)
			}
		})
	}
}

func TestRiggingRefusesTheSourcesTheDocumentRefuses(t *testing.T) {
	f := processingFixture(t)
	standard := source944(t, f)
	finished := func(route string, body map[string]any) string {
		id := create2(t, f, route, body)
		finishOnTasks(t, f, id)
		return id
	}
	quad := finished("/remesh", map[string]any{"input_task_id": standard, "topology": "quad", "target_polycount": 10000})
	converted := finished("/convert", map[string]any{"input_task_id": standard, "target_formats": []string{"fbx"}})
	resizedHeight := finished("/resize", map[string]any{"input_task_id": standard, "resize_height": 1.8})
	resizedAuto := finished("/resize", map[string]any{"input_task_id": standard, "auto_size": true})
	huge := finished("/remesh", map[string]any{"input_task_id": standard, "target_polycount": 300000, "topology": "quad"})
	// #1063: the limit is 380,000 triangles (a quad counts as 2) on the page and
	// RiggingRequest alike, not the 320000 the v1 capture was taken against.
	overOld := finished("/remesh", map[string]any{"input_task_id": standard, "target_polycount": 160001, "topology": "quad"})
	atLimit := finished("/remesh", map[string]any{"input_task_id": standard, "target_polycount": 190000, "topology": "quad"})
	oneOver := finished("/remesh", map[string]any{"input_task_id": standard, "target_polycount": 190001, "topology": "quad"})
	unfinished := create2(t, f, "/remesh", map[string]any{"input_task_id": standard})
	for name, tc := range map[string]struct {
		body   map[string]any
		status int
		code   string
	}{
		"fingers on a quad mesh":               {map[string]any{"input_task_id": quad, "include_fingers": true}, http.StatusBadRequest, "input_task_unsupported"},
		"a quad mesh without fingers":          {map[string]any{"input_task_id": quad}, http.StatusAccepted, ""},
		"a triangle mesh with fingers":         {map[string]any{"input_task_id": standard, "include_fingers": true}, http.StatusAccepted, ""},
		"a Convert task has no preview image":  {map[string]any{"input_task_id": converted}, http.StatusNotFound, "input_task_unsupported"},
		"a Resize without auto_size has none":  {map[string]any{"input_task_id": resizedHeight}, http.StatusNotFound, "input_task_unsupported"},
		"a Resize with auto_size has one":      {map[string]any{"input_task_id": resizedAuto}, http.StatusAccepted, ""},
		"more than 380000 triangles is a 400":  {map[string]any{"input_task_id": huge}, http.StatusBadRequest, "input_task_unsupported"},
		"320002 triangles is within the limit": {map[string]any{"input_task_id": overOld}, http.StatusAccepted, ""},
		"exactly 380000 triangles is accepted": {map[string]any{"input_task_id": atLimit}, http.StatusAccepted, ""},
		"380002 triangles is a 400":            {map[string]any{"input_task_id": oneOver}, http.StatusBadRequest, "input_task_unsupported"},
		"a task that has not succeeded":        {map[string]any{"input_task_id": unfinished}, http.StatusBadRequest, "input_task_not_ready"},
		"fingers set false on a quad mesh":     {map[string]any{"input_task_id": quad, "include_fingers": false}, http.StatusAccepted, ""},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+"/rigging", key, tc.body)
			if status != tc.status || (tc.code != "" && response["code"] != tc.code) {
				t.Fatalf("status %d body %v, want %d %s", status, response, tc.status, tc.code)
			}
		})
	}
}

// A model with no humanoid is accepted and the task fails with model_not_riggable
// while it runs; the credits are refunded (createRiggingTask). v1 answered a 422
// at create.
func TestRigNonHumanoidFailsTheTaskOnV2(t *testing.T) {
	f := processingFixture(t)
	status, _, created := f.Do("POST", Prefix+"/rigging", key, map[string]any{"input_task_id": source944(t, f)}, "X-Fake-Scenario", "rig-non-humanoid")
	if status != http.StatusAccepted {
		t.Fatalf("create = %d %v", status, created)
	}
	statuses, done := finishOnTasks(t, f, created["id"].(string))
	failure, _ := done["task_error"].(map[string]any)
	if statuses[len(statuses)-1] != core.StatusFailed || failure["code"] != "model_not_riggable" || failure["type"] != "invalid_input" ||
		done["output"] != nil || done["consumed_credits"].(float64) != 0 {
		t.Fatalf("flow = %v %v", statuses, done)
	}
}

func TestAnimationRequestRulesOfTheDocument(t *testing.T) {
	f := processingFixture(t)
	rig := rigged(t, f, nil)
	quadruped := rigged(t, f, map[string]any{"animation_type": "quadruped"})
	motion := create2(t, f, "/text-to-motion", map[string]any{"prompt": "a person waves", "duration": 3})
	finishOnTasks(t, f, motion)
	unfinishedRig := create2(t, f, "/rigging", map[string]any{"input_task_id": source944(t, f)})
	notARig := source944(t, f)
	with := func(extra map[string]any) map[string]any {
		body := map[string]any{"rig_task_id": rig}
		for key, value := range extra {
			if value == nil {
				delete(body, key)
			} else {
				body[key] = value
			}
		}
		return body
	}
	for name, tc := range map[string]struct {
		body   map[string]any
		status int
		code   string
	}{
		"one action":                          {with(map[string]any{"action_id": 92}), http.StatusAccepted, ""},
		"action 0":                            {with(map[string]any{"action_id": 0}), http.StatusAccepted, ""},
		"several actions":                     {with(map[string]any{"action_ids": []int{0, 1, 2}}), http.StatusAccepted, ""},
		"a motion task":                       {with(map[string]any{"motion_task_id": motion}), http.StatusAccepted, ""},
		"post processing":                     {with(map[string]any{"action_id": 0, "post_process": map[string]any{"operation_type": "change_fps", "fps": 24}}), http.StatusAccepted, ""},
		"no rig":                              {with(map[string]any{"rig_task_id": nil, "action_id": 0}), http.StatusBadRequest, "parameter_missing"},
		"no action":                           {with(nil), http.StatusBadRequest, "parameter_missing"},
		"two action sources":                  {with(map[string]any{"action_id": 0, "action_ids": []int{1}}), http.StatusBadRequest, "parameters_conflict"},
		"an action and a motion task":         {with(map[string]any{"action_id": 0, "motion_task_id": motion}), http.StatusBadRequest, "parameters_conflict"},
		"an action over 32767":                {with(map[string]any{"action_id": 32768}), http.StatusBadRequest, "parameter_out_of_range"},
		"a negative action":                   {with(map[string]any{"action_id": -1}), http.StatusBadRequest, "parameter_out_of_range"},
		"eleven actions":                      {with(map[string]any{"action_ids": []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}}), http.StatusBadRequest, "parameter_out_of_range"},
		"a repeated action":                   {with(map[string]any{"action_ids": []int{1, 1}}), http.StatusBadRequest, "parameter_invalid_value"},
		"an unknown operation":                {with(map[string]any{"action_id": 0, "post_process": map[string]any{"operation_type": "flip"}}), http.StatusBadRequest, "parameter_invalid_value"},
		"an fps outside the enum":             {with(map[string]any{"action_id": 0, "post_process": map[string]any{"operation_type": "change_fps", "fps": 48}}), http.StatusBadRequest, "parameter_invalid_value"},
		"a v1 field":                          {with(map[string]any{"action_id": 0, "name": "walk"}), http.StatusBadRequest, "parameter_unknown"},
		"an unknown rig":                      {with(map[string]any{"rig_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300", "action_id": 0}), http.StatusNotFound, "input_task_not_found"},
		"a rig that has not succeeded":        {with(map[string]any{"rig_task_id": unfinishedRig, "action_id": 0}), http.StatusBadRequest, "input_task_not_ready"},
		"a task that is not a rig":            {with(map[string]any{"rig_task_id": notARig, "action_id": 0}), http.StatusBadRequest, "input_task_unsupported"},
		"a quadruped action on a biped rig":   {with(map[string]any{"action_id": 1055}), http.StatusBadRequest, "parameter_invalid_value"},
		"a biped action on a quadruped rig":   {with(map[string]any{"rig_task_id": quadruped, "action_id": 0}), http.StatusBadRequest, "parameter_invalid_value"},
		"a quadruped action on its rig":       {with(map[string]any{"rig_task_id": quadruped, "action_id": 1055}), http.StatusAccepted, ""},
		"a motion task on a quadruped rig":    {with(map[string]any{"rig_task_id": quadruped, "motion_task_id": motion}), http.StatusBadRequest, "parameters_conflict"},
		"a motion task that is not a motion":  {with(map[string]any{"motion_task_id": notARig}), http.StatusBadRequest, "input_task_unsupported"},
		"an unknown motion task":              {with(map[string]any{"motion_task_id": "01a18514-059e-73f7-a0ce-0f88a12c9300"}), http.StatusNotFound, "input_task_not_found"},
		"an action_ids list that is a string": {with(map[string]any{"action_ids": "1,2"}), http.StatusBadRequest, "parameter_invalid_type"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+"/animations", key, tc.body)
			if status != tc.status || (tc.code != "" && response["code"] != tc.code) {
				t.Fatalf("status %d body %v, want %d %s", status, response, tc.status, tc.code)
			}
		})
	}
	// "action_id is required" is the document's text for a request with no action.
	if _, _, response := f.Do("POST", Prefix+"/animations", key, with(nil)); response["message"] != "action_id is required" {
		t.Fatalf("message = %v", response["message"])
	}
}

func TestAnimationPricesEachActionAndPostProcessFillsItsFile(t *testing.T) {
	f := processingFixture(t)
	rig := rigged(t, f, nil)
	_, _, three := f.Do("POST", Prefix+"/animations", key, map[string]any{"rig_task_id": rig, "action_ids": []int{0, 1, 2}})
	if three["consumed_credits"].(float64) != 9 {
		t.Fatalf("three actions = %v credits, want 9", three["consumed_credits"])
	}
	for operation, file := range map[string]string{
		"change_fps": "processed_animation_fps_fbx_url", "fbx2usdz": "processed_usdz_url", "extract_armature": "processed_armature_fbx_url",
	} {
		id := create2(t, f, "/animations", map[string]any{"rig_task_id": rig, "action_id": 0, "post_process": map[string]any{"operation_type": operation}})
		_, done := finishOnTasks(t, f, id)
		output := done["output"].(map[string]any)
		for _, name := range []string{"processed_animation_fps_fbx_url", "processed_usdz_url", "processed_armature_fbx_url"} {
			value, _ := output[name].(string)
			if (name == file) != strings.HasPrefix(value, "http") || (name != file && output[name] != nil) {
				t.Errorf("%s: output.%s = %v", operation, name, output[name])
			}
		}
	}
}

func TestTextToMotionRequestRulesAndOutputOfTheDocument(t *testing.T) {
	f := processingFixture(t)
	for name, tc := range map[string]struct {
		body    map[string]any
		status  int
		code    string
		message string
	}{
		"prime":                  {map[string]any{"prompt": "a person waves", "duration": 4.5}, http.StatusAccepted, "", ""},
		"swift":                  {map[string]any{"prompt": "a person jumps", "duration": 2.5, "mode": "swift"}, http.StatusAccepted, "", ""},
		"no prompt":              {map[string]any{"duration": 3}, http.StatusBadRequest, "parameter_missing", ""},
		"a prompt of spaces":     {map[string]any{"prompt": "   ", "duration": 3}, http.StatusBadRequest, "parameter_invalid_value", "prompt must not be empty"},
		"a long prompt":          {map[string]any{"prompt": strings.Repeat("a", 401), "duration": 3}, http.StatusBadRequest, "parameter_out_of_range", ""},
		"no duration":            {map[string]any{"prompt": "p"}, http.StatusBadRequest, "parameter_missing", ""},
		"a duration over 10":     {map[string]any{"prompt": "p", "duration": 10.5}, http.StatusBadRequest, "parameter_out_of_range", "duration must be between 2 and 10 seconds in 0.5 second steps"},
		"a duration off a step":  {map[string]any{"prompt": "p", "duration": 3.2}, http.StatusBadRequest, "parameter_out_of_range", "duration must be between 2 and 10 seconds in 0.5 second steps"},
		"a duration under 2":     {map[string]any{"prompt": "p", "duration": 1.5}, http.StatusBadRequest, "parameter_out_of_range", ""},
		"an unknown mode":        {map[string]any{"prompt": "p", "duration": 3, "mode": "turbo"}, http.StatusBadRequest, "parameter_invalid_value", ""},
		"an unknown field":       {map[string]any{"prompt": "p", "duration": 3, "seed": 1}, http.StatusBadRequest, "parameter_unknown", ""},
		"the maximum duration":   {map[string]any{"prompt": "p", "duration": 10}, http.StatusAccepted, "", ""},
		"the 400 character edge": {map[string]any{"prompt": strings.Repeat("a", 400), "duration": 2}, http.StatusAccepted, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			status, _, response := f.Do("POST", Prefix+"/text-to-motion", key, tc.body)
			if status != tc.status || (tc.code != "" && response["code"] != tc.code) || (tc.message != "" && response["message"] != tc.message) {
				t.Fatalf("status %d body %v, want %d %s", status, response, tc.status, tc.code)
			}
		})
	}
	// The output reports the requested duration and mode; swift is a BVH clip at 3 credits.
	for mode, want := range map[string]struct {
		format, extension string
		credits           float64
		duration          float64
	}{
		"prime": {"fbx", ".fbx", 10, 4500},
		"swift": {"bvh", ".bvh", 3, 4500},
	} {
		_, _, created := f.Do("POST", Prefix+"/text-to-motion", key, map[string]any{"prompt": "a person waves", "duration": 4.5, "mode": mode})
		if created["consumed_credits"].(float64) != want.credits {
			t.Fatalf("%s credits = %v", mode, created["consumed_credits"])
		}
		_, done := finishOnTasks(t, f, created["id"].(string))
		output := done["output"].(map[string]any)
		url, _ := output["motion_url"].(string)
		if output["mode"] != mode || output["motion_format"] != want.format || output["duration_ms"].(float64) != want.duration || !strings.HasSuffix(url, want.extension) {
			t.Fatalf("%s output = %v", mode, output)
		}
	}
}

// A task of the v1 routes is a rig for an Animation of v2 (the fake shares one
// task store; the document does not say, register gap
// meshy-openapi-v2/motion-v1-source), and a v2 rig is readable as a source of the
// v1 Animation route too.
func TestARigOfTheV1RouteIsAcceptedAsRigTaskID(t *testing.T) {
	f := processingFixture(t)
	status, _, created := f.Do("POST", meshyopenapiv1.Prefix+"/rigging", key, map[string]any{"input_task_id": source944(t, f)})
	if status != http.StatusAccepted {
		t.Fatalf("v1 rigging = %d %v", status, created)
	}
	v1Rig := created["result"].(string)
	for i := 0; i < 8; i++ {
		_, _, body := f.Do("GET", meshyopenapiv1.Prefix+"/rigging/"+v1Rig, key, nil)
		if body["status"] == core.StatusSucceeded {
			break
		}
	}
	if status, _, body := f.Do("POST", Prefix+"/animations", key, map[string]any{"rig_task_id": v1Rig, "action_id": 0}); status != http.StatusAccepted {
		t.Fatalf("a v1 rig on v2 = %d %v", status, body)
	}
}
