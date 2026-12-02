package generationtool_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
)

// #752: an ordered multiview Offering (Meshy 7.1 multiview) reads the first
// picture as the front and the others in any order. Its own min_items (1) is
// the lower bound, the views need not be a contiguous front, left, back, right
// prefix, and the front picture is moved to the first position on every path
// (handles, the person's labelled uploads, a three-view group, a canvas turn)
// before anything is frozen.

func meshyScenario(pictures []string) multiviewScenario {
	return multiviewScenario{also: []string{meshyMultiviewImageTo3D}, pictures: pictures}
}

func wantMeshyRun(t *testing.T, run multiviewRun) {
	t.Helper()
	if run.err != nil || run.result.NoSubmission {
		t.Fatalf("ordered multiview step refused: %+v %v", run.result, run.err)
	}
	if run.gateway.submitted.OfferingID != meshyMultiviewImageTo3D {
		t.Fatalf("offering = %q, want Meshy 7.1 multiview", run.gateway.submitted.OfferingID)
	}
	if _, written := run.input["reference_views"]; written {
		t.Fatalf("an ordered Offering must get no view labels: %v", run.input["reference_views"])
	}
}

func TestOrderedMultiviewHandlesTakeOneToFourPicturesFrontFirst(t *testing.T) {
	for _, test := range []struct {
		name      string
		pictures  []string
		arguments string
		want      []string
	}{
		{"one front picture", []string{"front-url"},
			`{"model":"meshy-7.1-multiview","reference_handles":["@img1"]}`, []string{"front-url"}},
		{"front and back", []string{"front-url", "back-url"},
			`{"model":"meshy-7.1-multiview","reference_handles":["@img1","@img2"],"reference_views":["front","back"]}`,
			[]string{"front-url", "back-url"}},
		{"front not first", []string{"left-url", "back-url", "front-url"},
			`{"model":"meshy-7.1-multiview","reference_handles":["@img1","@img2","@img3"],"reference_views":["left","back","front"]}`,
			[]string{"front-url", "left-url", "back-url"}},
		{"four pictures", fourViewPictures(),
			`{"model":"meshy-7.1-multiview","reference_handles":["@img1","@img2","@img3","@img4"]}`, fourViewPictures()},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := runMultiviewIn(t, meshyScenario(test.pictures), nil, test.arguments, nil)
			wantMeshyRun(t, run)
			wantReferenceOrder(t, run, test.want)
		})
	}
}

// The front picture still leads on an artboard turn whose selection holds the
// call's pictures in another order: a multiview step never lets a selected
// picture move ahead (#752 P2).
func TestOrderedMultiviewKeepsTheFrontFirstOnACanvasTurn(t *testing.T) {
	scenario := meshyScenario([]string{"back-url", "front-url"})
	scenario.selection = []string{"back-url", "front-url"}
	scenario.canvas = true
	run := runMultiviewIn(t, scenario, nil,
		`{"model":"meshy-7.1-multiview","reference_handles":["@img1","@img2"],"reference_views":["back","front"]}`, nil)
	wantMeshyRun(t, run)
	wantReferenceOrder(t, run, []string{"front-url", "back-url"})
}

func TestOrderedMultiviewFromLabelledUploadsPutsTheFrontFirst(t *testing.T) {
	request := chat.MultiviewRequest{Model: "meshy-7.1-multiview", Views: []chat.MultiviewView{
		{View: "back", AssetID: "upload-1"}, {View: "front", AssetID: "upload-2"}, {View: "right", AssetID: "upload-3"}}}
	run := runMultiviewIn(t, meshyScenario(nil), nil, `{"model":"meshy-7.1-multiview"}`, &request)
	wantMeshyRun(t, run)
	want := []string{"/api/v1/assets/upload-2", "/api/v1/assets/upload-1", "/api/v1/assets/upload-3"}
	if !reflect.DeepEqual(run.resolver.urls, want) {
		t.Fatalf("frozen pictures = %v, want the front first and the others in their order %v", run.resolver.urls, want)
	}
	// #752 (a): the first picture is the front, the others are other views.
	note, _ := run.content["reference_note"].(string)
	if !strings.Contains(note, "正面 / 其他视角 / 其他视角") {
		t.Fatalf("reference_note = %q, want the front and the other views", note)
	}

	one := chat.MultiviewRequest{Model: "meshy-7.1-multiview", Views: []chat.MultiviewView{{View: "front", AssetID: "upload-1"}}}
	single := runMultiviewIn(t, meshyScenario(nil), nil, `{"model":"meshy-7.1-multiview"}`, &one)
	wantMeshyRun(t, single)
	if !reflect.DeepEqual(single.resolver.urls, []string{"/api/v1/assets/upload-1"}) {
		t.Fatalf("one upload = %v", single.resolver.urls)
	}

	noFront := chat.MultiviewRequest{Model: "meshy-7.1-multiview", Views: []chat.MultiviewView{
		{View: "left", AssetID: "upload-1"}, {View: "back", AssetID: "upload-2"}}}
	refused := runMultiviewIn(t, meshyScenario(nil), nil, `{"model":"meshy-7.1-multiview"}`, &noFront)
	if refused.err != nil || !refused.result.NoSubmission || refused.gateway.submitted.OfferingID != "" ||
		!strings.Contains(refused.result.AgentContent, refused.chat.ThreeView.Messages.ViewsInvalid) {
		t.Fatalf("an ordered step without the front must refuse: %+v %v", refused.result, refused.err)
	}
}

func TestOrderedMultiviewFromAGroupPutsTheFrontFirst(t *testing.T) {
	views := &fakeThreeViews{groups: map[string][]generationtool.GroupView{
		"owner-a/session-a/run-1": {
			{View: "left", TaskID: "task-left", AssetID: "asset-left"},
			{View: "back", TaskID: "task-back", AssetID: "asset-back"},
			{View: "front", TaskID: "task-front", AssetID: "asset-front"},
		},
	}}
	want := []string{"/api/v1/tasks/task-front/assets/asset-front", "/api/v1/tasks/task-left/assets/asset-left",
		"/api/v1/tasks/task-back/assets/asset-back"}
	run := runMultiviewIn(t, meshyScenario(nil), views, `{"model":"meshy-7.1-multiview","three_view_group":"run-1"}`, nil)
	wantMeshyRun(t, run)
	if !reflect.DeepEqual(run.resolver.urls, want) {
		t.Fatalf("frozen pictures = %v, want %v", run.resolver.urls, want)
	}

	// On a canvas turn whose selection is the group's back view, the selected
	// picture does not lead either.
	canvas := meshyScenario(nil)
	canvas.canvas = true
	canvas.selection = []string{"/api/v1/tasks/task-back/assets/asset-back"}
	selected := runMultiviewIn(t, canvas, views, `{"model":"meshy-7.1-multiview","three_view_group":"run-1"}`, nil)
	wantMeshyRun(t, selected)
	if !reflect.DeepEqual(selected.resolver.urls, want) {
		t.Fatalf("canvas turn frozen pictures = %v, want %v", selected.resolver.urls, want)
	}

	// A group with only its front view finished runs on Meshy (min_items 1).
	onlyFront := &fakeThreeViews{groups: map[string][]generationtool.GroupView{
		"owner-a/session-a/run-1": {{View: "front", TaskID: "task-front", AssetID: "asset-front"}},
	}}
	front := runMultiviewIn(t, meshyScenario(nil), onlyFront, `{"model":"meshy-7.1-multiview","three_view_group":"run-1"}`, nil)
	wantMeshyRun(t, front)
}

// A labelled Offering keeps chat.three_view.multiview.minimum_views: one
// picture passes the request shape check but the tool refuses it with
// views_invalid and submits nothing.
func TestLabelledMultiviewStillNeedsTheMinimumViews(t *testing.T) {
	request := chat.MultiviewRequest{Model: "tripo-v3.1-multiview", Views: []chat.MultiviewView{{View: "front", AssetID: "upload-1"}}}
	if !request.Valid() {
		t.Fatal("a one-view request must be a valid shape")
	}
	run := runMultiview(t, nil, `{"model":"tripo-v3.1-multiview"}`, &request)
	if run.err != nil || !run.result.NoSubmission || run.gateway.submitted.OfferingID != "" ||
		!strings.Contains(run.result.AgentContent, run.chat.ThreeView.Messages.ViewsInvalid) {
		t.Fatalf("one view on a labelled Offering must refuse: %+v %v", run.result, run.err)
	}
	handles := runMultiviewIn(t, multiviewScenario{pictures: []string{"front-url"}}, nil,
		`{"model":"tripo-v3.1-multiview","reference_handles":["@img1"]}`, nil)
	if handles.err != nil || !handles.result.NoSubmission || handles.gateway.submitted.OfferingID != "" ||
		!strings.Contains(handles.result.AgentContent, handles.chat.ThreeView.Messages.ViewsInvalid) {
		t.Fatalf("one handle on a labelled Offering must refuse: %+v %v", handles.result, handles.err)
	}
}
