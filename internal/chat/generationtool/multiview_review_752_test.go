package generationtool_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
)

// #752 review (PR #795): the fixes the review of the multiview change asked for.

const (
	groupFrontURL = "/api/v1/tasks/task-front/assets/asset-front"
	groupLeftURL  = "/api/v1/tasks/task-left/assets/asset-left"
	groupBackURL  = "/api/v1/tasks/task-back/assets/asset-back"
)

// groupThreeViews is a finished three-view group run-1 of owner-a/session-a,
// both as the group the tool reads and as the session's listed groups (#630).
func groupThreeViews() *fakeThreeViews {
	return &fakeThreeViews{
		groups: map[string][]generationtool.GroupView{"owner-a/session-a/run-1": {
			{View: "front", TaskID: "task-front", AssetID: "asset-front"},
			{View: "left", TaskID: "task-left", AssetID: "asset-left"},
			{View: "back", TaskID: "task-back", AssetID: "asset-back"},
		}},
		listed: map[string][]chat.ThreeViewGroupFact{"owner-a/session-a": {{RunID: "run-1", Views: []chat.ThreeViewViewFact{
			{View: "front", Status: "succeeded", TaskID: "task-front", AssetID: "asset-front"},
			{View: "left", Status: "succeeded", TaskID: "task-left", AssetID: "asset-left"},
			{View: "back", Status: "succeeded", TaskID: "task-back", AssetID: "asset-back"},
		}}}},
	}
}

func wantRefusedWith(t *testing.T, run multiviewRun, text, why string) {
	t.Helper()
	if text == "" {
		t.Fatalf("%s: the shipped Catalog has no refusal text", why)
	}
	if run.err != nil || !run.result.NoSubmission || run.gateway.submitted.OfferingID != "" ||
		!strings.Contains(run.result.AgentContent, text) {
		t.Fatalf("%s: run = %+v %v, want the refusal %q", why, run.result, run.err, text)
	}
}

// Item 1: handles that name pictures of a three-view group are checked by the
// group's own view keys: the picture an ordered Offering reads as the front must
// be the group's front view. The Agent's position or reference_views claim is
// not trusted for such a picture.
func TestOrderedMultiviewHandlesOfGroupPicturesMustPutTheGroupsFrontFirst(t *testing.T) {
	t.Parallel()
	pictures := []string{groupBackURL, groupFrontURL, groupLeftURL}
	positional := runMultiviewIn(t, meshyScenario(pictures), groupThreeViews(),
		`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2","@img3"]}`, nil)
	wantRefusedWith(t, positional, positional.chat.ThreeView.Messages.FrontNotFirst,
		"the group's back view read as the front by position")
	if len(positional.resolver.urls) != 0 {
		t.Fatalf("a refused step resolved its pictures: %v", positional.resolver.urls)
	}

	mislabelled := runMultiviewIn(t, meshyScenario(pictures), groupThreeViews(),
		`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2","@img3"],"reference_views":["front","back","left"]}`, nil)
	wantRefusedWith(t, mislabelled, mislabelled.chat.ThreeView.Messages.FrontNotFirst,
		"the group's back view labelled front")

	// The Agent's reference_views name the group's front: it is moved first and
	// the step runs.
	labelled := runMultiviewIn(t, meshyScenario(pictures), groupThreeViews(),
		`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2","@img3"],"reference_views":["back","front","left"]}`, nil)
	wantMeshyRun(t, labelled)
	wantReferenceOrder(t, labelled, []string{groupFrontURL, groupBackURL, groupLeftURL})

	// Pictures that are no group's view cannot be checked: they keep being
	// read by position (the first is the front).
	own := runMultiviewIn(t, meshyScenario([]string{"left-url", "front-url"}), groupThreeViews(),
		`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2"]}`, nil)
	wantMeshyRun(t, own)
	wantReferenceOrder(t, own, []string{"left-url", "front-url"})

	// Only a group's other view read as the front refuses (#700, maintainer's
	// decision): a first picture that is no group's view (an upload) with the
	// group's front further back runs, and the first picture is read as the
	// front by position.
	upload := runMultiviewIn(t, meshyScenario([]string{"upload-url", groupFrontURL, groupLeftURL}), groupThreeViews(),
		`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2","@img3"]}`, nil)
	wantMeshyRun(t, upload)
	wantReferenceOrder(t, upload, []string{"upload-url", groupFrontURL, groupLeftURL})
}

// Item 1: the approval card and the Agent's result say the first picture is
// read as the front (a Schema text, zh and en), because the upstream knows
// nothing else about the pictures.
func TestOrderedMultiviewNoteSaysTheFirstPictureIsReadAsTheFront(t *testing.T) {
	t.Parallel()
	run := runMultiviewIn(t, meshyScenario([]string{"front-url", "back-url"}), nil,
		`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2"]}`, nil)
	wantMeshyRun(t, run)
	ordered := run.chat.ThreeView.Multiview.OrderedViewsNote
	if ordered == "" || !strings.Contains(ordered, "{views}") {
		t.Fatalf("ordered_views_note = %q", ordered)
	}
	note, _ := run.content["reference_note"].(string)
	want := strings.ReplaceAll(ordered, "{views}", "正面 / 其他视角")
	if note != want {
		t.Fatalf("reference_note = %q, want %q", note, want)
	}
}

// Item 2: a structured request with a group that gives a labelled Offering
// fewer views than it takes refuses with views_invalid: the person named the
// views, so the group is not "not ready".
func TestLabelledMultiviewRequestWithAGroupAndTooFewViewsIsViewsInvalid(t *testing.T) {
	t.Parallel()
	request := chat.MultiviewRequest{Group: "run-1", Model: "tripo-v3.1-multiview", Views: []chat.MultiviewView{
		{View: "front", TaskID: "task-front", AssetID: "asset-front"}}}
	run := runMultiviewIn(t, multiviewScenario{}, groupThreeViews(), `{"model":"tripo-v3.1-multiview"}`, &request)
	wantRefusedWith(t, run, run.chat.ThreeView.Messages.ViewsInvalid, "one view of a group for Tripo")
	if strings.Contains(run.result.AgentContent, run.chat.ThreeView.Messages.GroupNotReady) {
		t.Fatalf("a request the person made is not group_not_ready: %q", run.result.AgentContent)
	}
}

// Item 4: the Agent's own three_view_group call keeps the readiness of before
// #752 (the front and at least minimum_views finished views), so the Agent
// cannot submit a paid ordered step on a group with only its front done. The
// person's own press on the card (a structured request naming the finished
// views) runs with the front alone.
func TestOrderedMultiviewGroupWithOnlyTheFrontRunsOnlyFromThePersonsPress(t *testing.T) {
	t.Parallel()
	onlyFront := &fakeThreeViews{groups: map[string][]generationtool.GroupView{
		"owner-a/session-a/run-1": {{View: "front", TaskID: "task-front", AssetID: "asset-front"}},
	}}
	agent := runMultiviewIn(t, meshyScenario(nil), onlyFront, `{"model":"meshy-7.5-multiview","three_view_group":"run-1"}`, nil)
	wantRefusedWith(t, agent, agent.chat.ThreeView.Messages.GroupNotReady, "the Agent's group call with only the front")

	request := chat.MultiviewRequest{Group: "run-1", Model: "meshy-7.5-multiview", Views: []chat.MultiviewView{
		{View: "front", TaskID: "task-front", AssetID: "asset-front"}}}
	person := runMultiviewIn(t, meshyScenario(nil), onlyFront, `{"model":"meshy-7.5-multiview"}`, &request)
	wantMeshyRun(t, person)
	if !reflect.DeepEqual(person.resolver.urls, []string{groupFrontURL}) {
		t.Fatalf("the person's press froze %v, want the front only", person.resolver.urls)
	}

	// Two finished views are enough for the Agent, as before #752.
	two := &fakeThreeViews{groups: map[string][]generationtool.GroupView{
		"owner-a/session-a/run-1": {
			{View: "front", TaskID: "task-front", AssetID: "asset-front"},
			{View: "back", TaskID: "task-back", AssetID: "asset-back"},
		},
	}}
	wantMeshyRun(t, runMultiviewIn(t, meshyScenario(nil), two, `{"model":"meshy-7.5-multiview","three_view_group":"run-1"}`, nil))
}

// Item 5: an Offering on the multi-image endpoint without the multiview
// declaration (an external or older Catalog) runs under the rules of before
// #752: a contiguous prefix of the view order and at least minimum_views, so
// front+back and a single front are refused, and the views it runs with are
// read by position (the note and the approval card stay aligned).
func TestUndeclaredMultiImageOfferingKeepsThePrefixRule(t *testing.T) {
	t.Parallel()
	scenario := func(pictures []string) multiviewScenario {
		return multiviewScenario{also: []string{meshyMultiviewImageTo3D}, undeclared: []string{meshyMultiviewImageTo3D},
			pictures: pictures}
	}
	for _, test := range []struct {
		name      string
		pictures  []string
		arguments string
	}{
		{"front and back", []string{"front-url", "back-url"},
			`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2"],"reference_views":["front","back"]}`},
		{"one front", []string{"front-url"}, `{"model":"meshy-7.5-multiview","reference_handles":["@img1"]}`},
		{"front not first", []string{"left-url", "front-url"},
			`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2"],"reference_views":["left","front"]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := runMultiviewIn(t, scenario(test.pictures), nil, test.arguments, nil)
			if run.err != nil || !run.result.NoSubmission || run.gateway.submitted.OfferingID != "" {
				t.Fatalf("an undeclared multi-image Offering ran %s: %+v %v", test.name, run.result, run.err)
			}
		})
	}
	run := runMultiviewIn(t, scenario([]string{"front-url", "left-url", "back-url"}), nil,
		`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2","@img3"]}`, nil)
	wantMeshyRun(t, run)
	wantReferenceOrder(t, run, []string{"front-url", "left-url", "back-url"})
	note, _ := run.content["reference_note"].(string)
	if !strings.Contains(note, "front / left / back") {
		t.Fatalf("an undeclared Offering's note = %q, want every position as its view", note)
	}
}

// Item 6: a labelled Offering's (Tripo) pictures from a three-view group do not
// let a picture selected on an artboard turn lead: reference_views is written
// in the group's order, so a leading selected back view would be labelled
// front.
func TestLabelledMultiviewGroupOnACanvasTurnKeepsPicturesAndViewsAligned(t *testing.T) {
	t.Parallel()
	scenario := multiviewScenario{canvas: true, selection: []string{groupBackURL}}
	run := runMultiviewIn(t, scenario, groupThreeViews(), `{"model":"tripo-v3.1-multiview","three_view_group":"run-1"}`, nil)
	if run.err != nil || run.result.NoSubmission {
		t.Fatalf("Tripo group step refused: %+v %v", run.result, run.err)
	}
	if want := []string{groupFrontURL, groupLeftURL, groupBackURL}; !reflect.DeepEqual(run.resolver.urls, want) {
		t.Fatalf("frozen pictures = %v, want the group's order %v", run.resolver.urls, want)
	}
	views, _ := run.input["reference_views"].([]any)
	if !reflect.DeepEqual(views, []any{"front", "left", "back"}) {
		t.Fatalf("reference_views = %v, want front, left, back for the pictures in that order", views)
	}
}
