package generationtool_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1392: Rodin takes the side each picture shows as its own mark. A view may
// repeat, no front is needed, one to five pictures run, and a side the server
// does not know is never sent as a mark.

func uploads(model string, views ...string) *chat.MultiviewRequest {
	request := &chat.MultiviewRequest{Model: model}
	for index, view := range views {
		request.Views = append(request.Views, chat.MultiviewView{View: view, AssetID: fmt.Sprintf("upload-%d", index+1)})
	}
	return request
}

func uploadURLs(numbers ...int) []string {
	urls := make([]string, 0, len(numbers))
	for _, number := range numbers {
		urls = append(urls, fmt.Sprintf("/api/v1/assets/upload-%d", number))
	}
	return urls
}

// wantMarkedRun checks a Rodin step: its pictures in order, and its marks (nil
// for a request without any).
func wantMarkedRun(t *testing.T, run multiviewRun, pictures, marks []string) {
	t.Helper()
	if run.err != nil || run.result.NoSubmission || run.gateway.submitted.OfferingID != rodinImageTo3D {
		t.Fatalf("Rodin did not run: %+v %v (submitted %q)", run.result, run.err, run.gateway.submitted.OfferingID)
	}
	if !slices.Equal(run.resolver.urls, pictures) {
		t.Fatalf("pictures = %v, want %v", run.resolver.urls, pictures)
	}
	if _, views := run.input["reference_views"]; views {
		t.Fatalf("a marked step froze reference_views: %v", run.input)
	}
	var got []string
	if raw, present := run.input[labelsParameter].([]any); present {
		for _, mark := range raw {
			got = append(got, mark.(string))
		}
	}
	if !slices.Equal(got, marks) || (marks == nil) != (run.input[labelsParameter] == nil) {
		t.Fatalf("marks = %v, want %v", got, marks)
	}
}

func wantViewsInvalid(t *testing.T, run multiviewRun) {
	t.Helper()
	if run.err != nil || !run.result.NoSubmission || run.gateway.submitted.OfferingID != "" || len(run.resolver.urls) != 0 ||
		!strings.Contains(run.result.AgentContent, run.chat.ThreeView.Messages.ViewsInvalid) {
		t.Fatalf("want views_invalid: %+v (submitted %q) %v", run.result, run.gateway.submitted.OfferingID, run.err)
	}
}

var markedScenario = multiviewScenario{also: []string{rodinImageTo3D, meshyMultiviewImageTo3D}}

// The person's panel request: the first front goes first with its mark, the
// others keep their order, and the note names every view.
func TestMarkedUploadsBecomeRodinMarks1392(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		views    []string
		pictures []int
		marks    []string
	}{
		"five with repeats and unknown": {[]string{"left", "unknown", "front", "left", "top"}, []int{3, 1, 2, 4, 5}, []string{"F", "L", "?", "L", "U"}},
		"corners and bottom":            {[]string{"front_left", "front_right", "back_left", "back_right", "bottom"}, []int{1, 2, 3, 4, 5}, []string{"FL", "FR", "BL", "BR", "D"}},
		"no front":                      {[]string{"back", "right"}, []int{1, 2}, []string{"B", "R"}},
		"two fronts":                    {[]string{"right", "front", "front"}, []int{2, 1, 3}, []string{"F", "R", "F"}},
		"one picture":                   {[]string{"left"}, []int{1}, []string{"L"}},
		"nothing known":                 {[]string{"unknown", "unknown"}, []int{1, 2}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			run := runMultiviewIn(t, markedScenario, nil, `{"model":"rodin-gen-2.5"}`, uploads("rodin-gen-2.5", test.views...))
			wantMarkedRun(t, run, uploadURLs(test.pictures...), test.marks)
			note, _ := run.content["reference_note"].(string)
			if test.marks == nil && strings.Contains(note, "视图") {
				t.Fatalf("an unmarked step claims views: %q", note)
			}
			if name == "five with repeats and unknown" && !strings.Contains(note, "正面 / 左侧 / 不确定 / 左侧 / 顶部") {
				t.Fatalf("note = %q, want every view in the sent order", note)
			}
		})
	}
	six := uploads("rodin-gen-2.5", "front", "left", "back", "right", "top", "bottom")
	wantViewsInvalid(t, runMultiviewIn(t, markedScenario, nil, `{"model":"rodin-gen-2.5"}`, six))
	// Only a marked model takes a view twice.
	wantViewsInvalid(t, runMultiviewIn(t, markedScenario, nil, `{"model":"tripo-v3.1-multiview"}`, uploads("tripo-v3.1-multiview", "front", "left", "left")))
	wantViewsInvalid(t, runMultiviewIn(t, markedScenario, nil, `{"model":"meshy-7.5-multiview"}`, uploads("meshy-7.5-multiview", "front", "left", "left")))
}

// A lock on Rodin opens the multiview tool (before #1392 it was refused). The
// Agent's own views are sent as marks; pictures it says nothing about are sent
// without marks, never with a view guessed from their position.
func TestMarkedHandlesUnderARodinLock1392(t *testing.T) {
	t.Parallel()
	scenario := markedScenario
	scenario.locked, scenario.pictures = "rodin-gen-2.5", []string{"a-url", "b-url", "c-url", "d-url", "e-url"}
	const handles = `"reference_handles":["@img1","@img2","@img3","@img4","@img5"]`

	unmarked := runMultiviewIn(t, scenario, nil, `{`+handles+`}`, nil)
	wantMarkedRun(t, unmarked, scenario.pictures, nil)
	if note, _ := unmarked.content["reference_note"].(string); note != "" {
		t.Fatalf("an unmarked step got the note %q", note)
	}
	named := runMultiviewIn(t, scenario, nil, `{`+handles+`,"reference_views":["left","left","front","unknown","top"]}`, nil)
	wantMarkedRun(t, named, []string{"c-url", "a-url", "b-url", "d-url", "e-url"}, []string{"F", "L", "L", "?", "U"})
	wantViewsInvalid(t, runMultiviewIn(t, scenario, nil, `{`+handles+`,"reference_views":["left"]}`, nil))
	wantViewsInvalid(t, runMultiviewIn(t, scenario, nil, `{"reference_handles":["@img1"],"reference_views":["inside"]}`, nil))

	// The model argument opens it as the lock does. Without either, views only
	// Rodin takes stay a mistake of the call: no other paid model is swapped in.
	scenario.locked = ""
	const loose = `"reference_handles":["@img1","@img2"],"reference_views":["left","left"]`
	wantMarkedRun(t, runMultiviewIn(t, scenario, nil, `{"model":"rodin-gen-2.5",`+loose+`}`, nil), []string{"a-url", "b-url"}, []string{"L", "L"})
	wantViewsInvalid(t, runMultiviewIn(t, scenario, nil, `{`+loose+`}`, nil))
	wantViewsInvalid(t, runMultiviewIn(t, scenario, nil, `{`+handles+`}`, nil))
	// Two views with a lock on another model keep that model's own refusal.
	other := scenario
	other.locked, other.unavailable = "tripo-v3.1-multiview", []string{meshyMultiviewImageTo3D}
	run := runMultiviewIn(t, other, nil, `{"reference_handles":["@img1","@img2"],"reference_views":["front","top"]}`, nil)
	wantNothingSubmitted(t, run)
}

// wantNothingSubmitted checks a refused call: no picture was read, and no step
// was prepared or submitted.
func wantNothingSubmitted(t *testing.T, run multiviewRun) {
	t.Helper()
	if run.err != nil || !run.result.NoSubmission || run.result.AgentContent == "" ||
		run.gateway.submitted.OfferingID != "" || len(run.resolver.urls) != 0 {
		t.Fatalf("want a refusal with nothing submitted: %+v (submitted %q, pictures %v) %v",
			run.result, run.gateway.submitted.OfferingID, run.resolver.urls, run.err)
	}
}

// Views with a front and no repeat that Tripo and Meshy still do not take (a
// corner, an unknown side, more pictures than they take) are refused unless
// Rodin is named, and views they do take do not move to Rodin while they are
// unavailable.
func TestMarkedModelRunsOnlyWhenNamed1392(t *testing.T) {
	t.Parallel()
	const five = `"reference_handles":["@img1","@img2","@img3","@img4","@img5"]`
	const two = `"reference_handles":["@img1","@img2"]`
	for name, test := range map[string]struct {
		arguments string
		only      bool // only Rodin takes the views
	}{
		"a corner":           {two + `,"reference_views":["front","front_left"]`, true},
		"an unknown side":    {two + `,"reference_views":["front","unknown"]`, true},
		"five labelled":      {five + `,"reference_views":["front","left","back","right","top"]`, true},
		"views others take":  {two + `,"reference_views":["front","left"]`, false},
		"no views named":     {two, false},
		"a view Meshy takes": {two + `,"reference_views":["front","top"]`, false},
	} {
		t.Run(name, func(t *testing.T) {
			scenario := markedScenario
			scenario.pictures = []string{"a-url", "b-url", "c-url", "d-url", "e-url"}
			run := runMultiviewIn(t, scenario, nil, `{`+test.arguments+`}`, nil)
			if test.only {
				wantViewsInvalid(t, run)
			} else if submitted := string(run.gateway.submitted.OfferingID); submitted == "" || submitted == rodinImageTo3D {
				t.Fatalf("submitted %q, want Tripo or Meshy: %+v", submitted, run.result)
			}

			scenario.unavailable = []string{multiviewOffering, "tripo/tripo-p2-multiview/image-to-3d", meshyMultiviewImageTo3D}
			run = runMultiviewIn(t, scenario, nil, `{`+test.arguments+`}`, nil)
			wantNothingSubmitted(t, run)
			if !strings.Contains(run.result.AgentContent, "Rodin") {
				t.Fatalf("the refusal does not name the model that is left: %s", run.result.AgentContent)
			}

			// Naming it runs it, whether or not the others are available.
			for _, unavailable := range [][]string{nil, scenario.unavailable} {
				named := scenario
				named.unavailable = unavailable
				run = runMultiviewIn(t, named, nil, `{"model":"rodin-gen-2.5",`+test.arguments+`}`, nil)
				if run.gateway.submitted.OfferingID != rodinImageTo3D {
					t.Fatalf("Rodin named by the Agent: submitted %q, %+v", run.gateway.submitted.OfferingID, run.result)
				}
				named.locked = "rodin-gen-2.5"
				run = runMultiviewIn(t, named, nil, `{`+test.arguments+`}`, nil)
				if run.gateway.submitted.OfferingID != rodinImageTo3D {
					t.Fatalf("Rodin locked: submitted %q, %+v", run.gateway.submitted.OfferingID, run.result)
				}
				named.locked = ""
				named.scope = &chat.ChoiceScope{ChoiceID: "choice-1", OptionID: "rodin", OptionLabel: "Rodin",
					Step: &chat.ChoiceStep{Tool: "create_model_3d_from_views", Capability: "image-to-3d", Model: "rodin-gen-2.5"}}
				run = runMultiviewIn(t, named, nil, `{`+test.arguments+`}`, nil)
				if run.gateway.submitted.OfferingID != rodinImageTo3D {
					t.Fatalf("Rodin on the picked card: submitted %q, %+v", run.gateway.submitted.OfferingID, run.result)
				}
			}
		})
	}
}

// A pin on another model, the plan's or the picked card's, does not take the
// views either: the refusal is about the views, not about that model. When only
// Rodin is left, the refusal does not offer a single-picture model.
func TestMarkedRefusalsNameWhatIsWrong1392(t *testing.T) {
	t.Parallel()
	const singlePicture = "tripo/tripo-p2/image-to-3d"
	scenario := markedScenario
	scenario.also = append([]string{singlePicture}, markedScenario.also...)
	scenario.pictures = []string{"a-url", "b-url"}
	for _, pinned := range []string{"tripo-v3.1-multiview", singlePicture} {
		scenario.scope = &chat.ChoiceScope{ChoiceID: "choice-1", OptionID: "tripo", OptionLabel: "Tripo",
			Step: &chat.ChoiceStep{Tool: "create_model_3d_from_views", Capability: "image-to-3d", Model: pinned}}
		wantViewsInvalid(t, runMultiviewIn(t, scenario, nil,
			`{"reference_handles":["@img1","@img2"],"reference_views":["front","front_left"]}`, nil))
	}

	scenario.scope, scenario.unavailable = nil, []string{multiviewOffering, meshyMultiviewImageTo3D}
	run := runMultiviewIn(t, scenario, nil, `{"reference_handles":["@img1","@img2"]}`, nil)
	wantNothingSubmitted(t, run)
	if !strings.Contains(run.result.AgentContent, "Rodin") || strings.Contains(run.result.AgentContent, "Tripo") {
		t.Fatalf("the refusal must offer only the model that takes the views: %s", run.result.AgentContent)
	}
	if strings.Contains(run.result.AgentContent, "指定的模型") {
		t.Fatalf("the refusal speaks of a model nobody named: %s", run.result.AgentContent)
	}

	// The person's own request or group card on Rodin runs in one step, whether
	// or not the Agent repeats the model and the others are available.
	for _, unavailable := range [][]string{nil, scenario.unavailable} {
		scenario.unavailable = unavailable
		for _, arguments := range []string{`{}`, `{"model":"rodin-gen-2.5"}`} {
			run = runMultiviewIn(t, scenario, nil, arguments, uploads("rodin-gen-2.5", "front", "front_left"))
			wantMarkedRun(t, run, uploadURLs(1, 2), []string{"F", "FL"})
			request := &chat.MultiviewRequest{Model: "rodin-gen-2.5", Group: "run-1", Views: []chat.MultiviewView{
				{View: "front", TaskID: "task-front", AssetID: "asset-front"}, {View: "left", TaskID: "task-left", AssetID: "asset-left"}}}
			run = runMultiviewIn(t, scenario, listedGroupOfFour(), arguments, request)
			wantMarkedRun(t, run, []string{"/api/v1/tasks/task-front/assets/asset-front", "/api/v1/tasks/task-left/assets/asset-left"}, []string{"F", "L"})
		}
	}
}

// Views no available model takes are what is wrong with a call that names no
// model: the refusal is about them, and offers no model that would refuse them
// again.
func TestViewsNoAvailableModelTakesAreRefusedAsViews1392(t *testing.T) {
	t.Parallel()
	scenario := markedScenario
	scenario.also = append([]string{"tripo/tripo-p2/image-to-3d"}, markedScenario.also...)
	scenario.pictures, scenario.unavailable = []string{"a-url", "b-url"}, []string{rodinImageTo3D}
	wantViewsInvalid(t, runMultiviewIn(t, scenario, nil,
		`{"reference_handles":["@img1","@img2"],"reference_views":["front","front_left"]}`, nil))

	// With no multiview model left, the views are not what is wrong: the refusal
	// points at the single-picture tool.
	scenario.unavailable = []string{rodinImageTo3D, multiviewOffering, meshyMultiviewImageTo3D}
	for _, arguments := range []string{`{"reference_handles":["@img1","@img2"],"reference_views":["front","left"]}`, `{"three_view_group":"run-1"}`} {
		run := runMultiviewIn(t, scenario, listedGroupOfFour(), arguments, nil)
		wantNothingSubmitted(t, run)
		if !strings.Contains(run.result.AgentContent, "create_model_3d_from_image") {
			t.Fatalf("%s: refusal = %s", arguments, run.result.AgentContent)
		}
	}
}

// A model the person locked or the Agent named that is unavailable is named in
// the refusal, which offers only models that take the call's pictures.
func TestUnavailableNamedModelOffersOnlyModelsThatTakeTheInput1392(t *testing.T) {
	t.Parallel()
	scenario := markedScenario
	scenario.also = append([]string{"tripo/tripo-p2/image-to-3d"}, markedScenario.also...)
	scenario.pictures, scenario.unavailable = []string{"a-url", "b-url"}, []string{meshyMultiviewImageTo3D}
	const pictures = `"reference_handles":["@img1","@img2"],"reference_views":["front","left"]`
	locked := scenario
	locked.locked = "meshy-7.5-multiview"
	for name, run := range map[string]multiviewRun{
		"named":  runMultiviewIn(t, scenario, nil, `{"model":"meshy-7.5-multiview",`+pictures+`}`, nil),
		"locked": runMultiviewIn(t, locked, nil, `{`+pictures+`}`, nil),
	} {
		wantNothingSubmitted(t, run)
		text := run.result.AgentContent
		if !strings.Contains(text, "指定的模型") || !strings.Contains(text, "Rodin") || !strings.Contains(text, "Tripo H3") || strings.Contains(text, "Tripo P2") {
			t.Fatalf("%s: refusal = %s", name, text)
		}
	}
}

// A call that names neither a model nor a side runs a multiview model that was
// there before, whatever the Catalog order.
func TestMarkedModelIsNeverTheDefault1392(t *testing.T) {
	t.Parallel()
	scenario := markedScenario
	scenario.pictures = fourViewPictures()
	scenario.unavailable = []string{multiviewOffering}
	run := runMultiviewIn(t, scenario, nil, `{"reference_handles":["@img1","@img2"]}`, nil)
	if run.err != nil || run.gateway.submitted.OfferingID != meshyMultiviewImageTo3D {
		t.Fatalf("default = %q, want Meshy before Rodin: %+v", run.gateway.submitted.OfferingID, run.result)
	}
	scenario.unavailable = []string{multiviewOffering, meshyMultiviewImageTo3D}
	run = runMultiviewIn(t, scenario, listedGroupOfFour(), `{"three_view_group":"run-1"}`, nil)
	wantNothingSubmitted(t, run)
}

// listedGroupOfFour is groupOfFour as the session lists it too.
func listedGroupOfFour() *fakeThreeViews {
	views := groupOfFour()
	fact := chat.ThreeViewGroupFact{RunID: "run-1"}
	for _, view := range views.groups["owner-a/session-a/run-1"] {
		fact.Views = append(fact.Views, chat.ThreeViewViewFact{View: view.View, TaskID: view.TaskID, AssetID: view.AssetID})
	}
	views.listed = map[string][]chat.ThreeViewGroupFact{"owner-a/session-a": {fact}}
	return views
}

// A three-view group's pictures carry the group's real views, whether the group
// is named or its pictures are given one by one; a view the Agent wrote wins.
// The group still needs its front and two views.
func TestMarkedStepsUseTheThreeViewGroupsRealViews1392(t *testing.T) {
	t.Parallel()
	front, left, back := "/api/v1/tasks/task-front/assets/asset-front", "/api/v1/tasks/task-left/assets/asset-left", "/api/v1/assets/upload-back"
	run := runMultiviewIn(t, markedScenario, listedGroupOfFour(), `{"model":"rodin-gen-2.5","three_view_group":"run-1"}`, nil)
	wantMarkedRun(t, run, []string{front, left, back}, []string{"F", "L", "B"})

	scenario := markedScenario
	scenario.pictures = []string{left, "upload-url", front}
	run = runMultiviewIn(t, scenario, listedGroupOfFour(), `{"model":"rodin-gen-2.5","reference_handles":["@img1","@img2","@img3"]}`, nil)
	wantMarkedRun(t, run, []string{front, left, "upload-url"}, []string{"F", "L", "?"})
	run = runMultiviewIn(t, scenario, listedGroupOfFour(), `{"model":"rodin-gen-2.5","reference_handles":["@img1","@img2"],"reference_views":["back","top"]}`, nil)
	wantMarkedRun(t, run, []string{left, "upload-url"}, []string{"B", "U"})

	onlyFront := &fakeThreeViews{groups: map[string][]generationtool.GroupView{
		"owner-a/session-a/run-1": {{View: "front", TaskID: "task-front", AssetID: "asset-front"}}}}
	run = runMultiviewIn(t, markedScenario, onlyFront, `{"model":"rodin-gen-2.5","three_view_group":"run-1"}`, nil)
	if !run.result.NoSubmission || !strings.Contains(run.result.AgentContent, run.chat.ThreeView.Messages.GroupNotReady) {
		t.Fatalf("a group with only its front view must refuse: %+v", run.result)
	}
}

// Style pictures go behind the views and are marked unknown; the model's limit
// drops them from the tail, never a view, and the note says so next to the
// views. A view that belongs to a three-view group is not replaced by its front.
func TestMarkedViewsLeadTheStylePictures1392(t *testing.T) {
	t.Parallel()
	scenario := markedScenario
	scenario.styles = []string{"style-a", "style-b"}
	styles := []string{"/api/v1/assets/style-a", "/api/v1/assets/style-b"}
	run := runMultiviewIn(t, scenario, nil, `{"model":"rodin-gen-2.5"}`, uploads("rodin-gen-2.5", "left", "front"))
	wantMarkedRun(t, run, append(uploadURLs(2, 1), styles...), []string{"F", "L", "?", "?"})

	run = runMultiviewIn(t, scenario, nil, `{"model":"rodin-gen-2.5"}`, uploads("rodin-gen-2.5", "left", "front", "back", "top"))
	wantMarkedRun(t, run, append(uploadURLs(2, 1, 3, 4), styles[0]), []string{"F", "L", "B", "U", "?"})
	note, _ := run.content["reference_note"].(string)
	if !strings.Contains(note, "正面 / 左侧 / 背面 / 顶部") || !strings.Contains(note, "最多使用 5 张") {
		t.Fatalf("note = %q, want the views and the dropped style picture", note)
	}

	run = runMultiviewIn(t, scenario, nil, `{"model":"rodin-gen-2.5"}`, uploads("rodin-gen-2.5", "left", "front", "back", "top", "right"))
	wantMarkedRun(t, run, uploadURLs(2, 1, 3, 4, 5), []string{"F", "L", "B", "U", "R"})
	if note, _ := run.content["reference_note"].(string); !strings.Contains(note, "最多使用 5 张") {
		t.Fatalf("note = %q, want the dropped style pictures", note)
	}

	group := listedGroupOfFour()
	group.source = generationtool.ModelSource{Available: true, TaskID: "task-front", AssetID: "asset-front"}
	group.members = map[string]bool{"task-front": true, "task-left": true}
	scenario.styles = nil
	scenario.pictures = []string{"/api/v1/tasks/task-left/assets/asset-left"}
	run = runMultiviewIn(t, scenario, group, `{"model":"rodin-gen-2.5","reference_handles":["@img1"]}`, nil)
	wantMarkedRun(t, run, scenario.pictures, []string{"L"})
}

// The single-picture tool on Rodin is as it was (#376): its marks are hints, so
// neither its card nor its reply states views, and without marks it freezes the
// input the multiview tool freezes for the same unmarked pictures.
func TestMarkedModelOnTheSinglePictureToolClaimsNoViews1392(t *testing.T) {
	t.Parallel()
	scenario := markedScenario
	scenario.toolName, scenario.locked = "create_model_3d_from_image", "rodin-gen-2.5"
	scenario.pictures = []string{"a-url", "b-url"}
	const handles = `"prompt":"a robot","reference_handles":["@img1","@img2"]`
	plain := runMultiviewIn(t, scenario, nil, `{`+handles+`}`, nil)
	wantMarkedRun(t, plain, scenario.pictures, nil)
	marked := runMultiviewIn(t, scenario, nil, `{`+handles+`,"view_labels":{"@img1":"F","@img2":"L"}}`, nil)
	wantMarkedRun(t, marked, scenario.pictures, []string{"F", "L"})
	for _, run := range []multiviewRun{plain, marked} {
		if note, _ := run.content["reference_note"].(string); note != "" {
			t.Fatalf("the single-picture tool got the note %q", note)
		}
	}

	rodin, _ := catalogOf(t).Get(rodinImageTo3D)
	multiview := marked.chat.ThreeView.Multiview
	input := marked.gateway.submitted.Input
	if views, ok := generationtool.StepReferenceViews("create_model_3d_from_image", rodin, multiview, input); ok {
		t.Fatalf("the single-picture step states views %v", views)
	}
	if views, ok := generationtool.StepReferenceViews(multiview.Tool, rodin, multiview, input); !ok || !reflect.DeepEqual(views, []string{"front", "left"}) {
		t.Fatalf("the multiview step's views = %v %v", views, ok)
	}
	if views, ok := generationtool.StepReferenceViews(multiview.Tool, rodin, multiview, plain.gateway.submitted.Input); ok {
		t.Fatalf("an unmarked step states views %v", views)
	}
}

// The turn's start asks the same rules: a repeat only on a marked model, at most
// its pictures, and a group with its front and two views.
func TestMarkedRequestsFitTheirModelAtTheStartOfTheTurn1392(t *testing.T) {
	t.Parallel()
	product := catalogOf(t)
	defaults := product.Application().Chat.ThreeView.Multiview.MultiviewDefaults()
	fits := func(group string, request *chat.MultiviewRequest) bool {
		request.Group = group
		return request.Valid() && generationtool.MultiviewViewsFit(product.List(""), []generation.Capability{generation.ImageTo3D}, nil, defaults, *request)
	}
	for name, test := range map[string]struct {
		group   string
		request *chat.MultiviewRequest
		want    bool
	}{
		"Rodin repeats":              {"", uploads("rodin-gen-2.5", "left", "left", "unknown"), true},
		"Rodin five":                 {"", uploads("rodin-gen-2.5", "front", "left", "back", "right", "unknown"), true},
		"Rodin unknown key":          {"", uploads("rodin-gen-2.5", "inside"), false},
		"Rodin six":                  {"", uploads("rodin-gen-2.5", "front", "left", "back", "right", "top", "top"), false},
		"Tripo repeats":              {"", uploads("tripo-v3.1-multiview", "front", "left", "left"), false},
		"Meshy repeats":              {"", uploads("meshy-7.5-multiview", "front", "top", "top"), false},
		"the old four views":         {"", uploads("tripo-v3.1-multiview", "front", "left", "back", "right"), true},
		"group on Rodin":             {"run-1", uploads("rodin-gen-2.5", "front", "left"), true},
		"group on Rodin, front only": {"run-1", uploads("rodin-gen-2.5", "front"), false},
		"group on Rodin, no front":   {"run-1", uploads("rodin-gen-2.5", "left", "back"), false},
		"group repeats":              {"run-1", uploads("rodin-gen-2.5", "front", "left", "left"), false},
	} {
		if got := fits(test.group, test.request); got != test.want {
			t.Errorf("%s: fits = %v, want %v", name, got, test.want)
		}
	}
}

// The comparison with the pictures pairs only sides a render shows, and
// compares the first ones when there are more than one call takes.
func TestCompareModelReferenceSkipsMarkedSidesNoRenderShows1392(t *testing.T) {
	t.Parallel()
	rodin, ok := catalogOf(t).Get(rodinImageTo3D)
	if !ok {
		t.Fatal("missing the Rodin Offering")
	}
	for _, test := range []struct {
		name, marks string
		pictures    int
		want        []string
	}{
		{"sides without a render", `["U","F","FL","?","B"]`, 5, []string{"ref-2", "ref-5"}},
		{"more than one call compares", `["F","L","B","R","F"]`, 5, []string{"ref-1", "ref-2", "ref-3", "ref-4"}},
		{"no marks", ``, 5, []string{"ref-1", "ref-2", "ref-3", "ref-4"}},
		{"nothing to compare", `["U","D"]`, 2, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			glb := reviewModelGLB(t, 1, 1)
			task := referenceTask("task-a", "owner-a", "session-a", glb)
			task.Offering = rodin
			input := map[string]any{}
			pictures := &reviewPictures{pictures: map[string][]byte{}}
			var references []string
			for index := 1; index <= test.pictures; index++ {
				id := fmt.Sprintf("ref-%d", index)
				references, pictures.pictures[id] = append(references, id), referencePNG(t, 32, 32)
			}
			input["reference_assets"] = references
			if test.marks != "" {
				input[labelsParameter] = json.RawMessage(test.marks)
			}
			task.Input, _ = json.Marshal(input)
			executor := referenceExecutor(t, newReviewGateway(task), newReviewAssets(map[generation.AssetID][]byte{"task-a-glb": glb}), pictures, newReviewSelfCheckStore(), nil)
			result, err := executor.CompareModelReference(context.Background(), reviewCommand("compare_model_reference", `{"model":"task-a"}`))
			if err != nil || !reflect.DeepEqual(pictures.opened, test.want) {
				t.Fatalf("compared %v, want %v (%+v, %v)", pictures.opened, test.want, result, err)
			}
			if refused := strings.Contains(result.Error, "没有冻结的参考图"); refused != (test.want == nil) {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}

// Both tools tell the Agent that Rodin is marked by what each picture shows, and
// the multiview tool's view list has every view of every multiview model.
func TestMarkedViewsAreInTheToolDescriptions1392(t *testing.T) {
	t.Parallel()
	application := catalogOf(t).Application()
	var tools []catalog.ChatToolSchema
	for _, tool := range application.Chat.Tools {
		if tool.Name == "create_model_3d_from_views" || tool.Name == "create_model_3d_from_image" {
			tools = append(tools, tool)
			if !strings.Contains(tool.Description, "Rodin") {
				t.Errorf("%s does not mention Rodin", tool.Name)
			}
		}
	}
	if len(tools) != 2 {
		t.Fatalf("tools = %d", len(tools))
	}
	for _, tool := range tools {
		if tool.Name != application.Chat.ThreeView.Multiview.Tool {
			continue
		}
		var parameters struct {
			Properties map[string]struct {
				MaxItems int `json:"maxItems"`
				Items    struct {
					Enum []string `json:"enum"`
				} `json:"items"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tool.Parameters, &parameters); err != nil {
			t.Fatal(err)
		}
		rodin, _ := catalogOf(t).Get(rodinImageTo3D)
		spec, _ := rodin.MultiviewSpec(application.Chat.ThreeView.Multiview.MultiviewDefaults())
		views := parameters.Properties["reference_views"]
		if !slices.Equal(views.Items.Enum, spec.ViewValues()) || views.MaxItems != spec.MaxItems || parameters.Properties["reference_handles"].MaxItems != spec.MaxItems {
			t.Errorf("reference_views = %+v, want Rodin's views %v", views, spec.ViewValues())
		}
	}
}
