package generationtool_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
)

const groupPerspectiveURL = "/api/v1/tasks/task-perspective/assets/asset-perspective"

// perspectiveGroup is a finished three-view group with its perspective view.
// replaced puts an uploaded picture in place of that view.
func perspectiveGroup(replaced bool) *fakeThreeViews {
	views := groupThreeViews()
	task, asset := "task-perspective", "asset-perspective"
	if replaced {
		task, asset = "", "upload-perspective"
	}
	const key = "owner-a/session-a"
	views.groups[key+"/run-1"] = append(views.groups[key+"/run-1"], generationtool.GroupView{View: "perspective", TaskID: task, AssetID: asset})
	views.listed[key][0].Views = append(views.listed[key][0].Views,
		chat.ThreeViewViewFact{View: "perspective", Label: "透视图", Status: "succeeded", TaskID: task, AssetID: asset})
	return views
}

// #1429: a 3D step from the group never sends the perspective view, whichever
// kind of multiview model runs it, and the model choice does not count it.
func TestGroupModelStepLeavesThePerspectiveViewOut1429(t *testing.T) {
	t.Parallel()
	want := []string{groupFrontURL, groupLeftURL, groupBackURL}
	for _, model := range []string{"tripo-v3.1-multiview", "meshy-7.5-multiview", "rodin-gen-2.5"} {
		run := runMultiviewIn(t, markedScenario, perspectiveGroup(false), `{"model":"`+model+`","three_view_group":"run-1"}`, nil)
		if run.err != nil || run.result.NoSubmission || run.gateway.submitted.OfferingID == "" {
			t.Fatalf("%s: %+v %v", model, run.result, run.err)
		}
		wantReferenceOrder(t, run, want)
	}
	// Without a named model the same default runs as for a group without one.
	with := runMultiviewIn(t, markedScenario, perspectiveGroup(false), `{"three_view_group":"run-1"}`, nil)
	without := runMultiviewIn(t, markedScenario, groupThreeViews(), `{"three_view_group":"run-1"}`, nil)
	if with.err != nil || with.gateway.submitted.OfferingID == "" || with.gateway.submitted.OfferingID != without.gateway.submitted.OfferingID {
		t.Fatalf("default = %q, want %q", with.gateway.submitted.OfferingID, without.gateway.submitted.OfferingID)
	}
	wantReferenceOrder(t, with, want)

	// A front and a perspective view are not two views for a 3D step.
	alone := perspectiveGroup(false)
	views := alone.groups["owner-a/session-a/run-1"]
	alone.groups["owner-a/session-a/run-1"] = []generationtool.GroupView{views[0], views[3]}
	run := runMultiviewIn(t, markedScenario, alone, `{"three_view_group":"run-1"}`, nil)
	wantRefusedWith(t, run, run.chat.ThreeView.Messages.GroupNotReady, "front and perspective only")
}

// The Agent cannot hand the picture over by its handle either: it is refused by
// name before anything is submitted, with or without a view claimed for it.
func TestHandlesOfThePerspectiveViewAreRefused1429(t *testing.T) {
	t.Parallel()
	for _, replaced := range []bool{false, true} {
		scenario := markedScenario
		scenario.pictures = []string{groupFrontURL, groupLeftURL, groupPerspectiveURL}
		if replaced {
			scenario.pictures[2] = "/api/v1/assets/upload-perspective"
		}
		for _, arguments := range []string{
			`{"model":"rodin-gen-2.5","reference_handles":["@img1","@img2","@img3"]}`,
			`{"model":"rodin-gen-2.5","reference_handles":["@img1","@img2","@img3"],"reference_views":["front","left","front_left"]}`,
			`{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2","@img3"]}`,
			`{"model":"tripo-v3.1-multiview","reference_handles":["@img1","@img2","@img3"],"reference_views":["front","left","right"]}`,
		} {
			run := runMultiviewIn(t, scenario, perspectiveGroup(replaced), arguments, nil)
			wantRefusedWith(t, run, strings.ReplaceAll(run.chat.ThreeView.Messages.ViewExcluded, "{view}", "透视图"), arguments)
		}
		scenario.pictures = scenario.pictures[:2]
		run := runMultiviewIn(t, scenario, perspectiveGroup(replaced), `{"model":"rodin-gen-2.5","reference_handles":["@img1","@img2"]}`, nil)
		wantMarkedRun(t, run, []string{groupFrontURL, groupLeftURL}, []string{"F", "L"})
	}
}

// The listing holds the newest groups only: the perspective view of an older one
// is found by its own Task and refused the same way.
func TestAnUnlistedGroupsPerspectiveViewIsRefused1429(t *testing.T) {
	t.Parallel()
	views := perspectiveGroup(false)
	views.listed = nil
	views.members = map[string]bool{"task-front": true, "task-perspective": true}
	views.sources = map[string]generationtool.ModelSource{
		"task-front":       {Available: true, View: "front", Label: "正面"},
		"task-perspective": {Available: true, View: "perspective", Label: "透视图"},
	}
	scenario := markedScenario
	scenario.pictures = []string{groupFrontURL, groupPerspectiveURL}
	run := runMultiviewIn(t, scenario, views, `{"model":"rodin-gen-2.5","reference_handles":["@img1","@img2"]}`, nil)
	wantRefusedWith(t, run, strings.ReplaceAll(run.chat.ThreeView.Messages.ViewExcluded, "{view}", "透视图"), "unlisted group")
}

// #1443: a picture the person put in place of a view has no Task. Pointing at
// it for a single-image model still sends the front view, as pointing at the
// generated one does; another upload is sent as it is.
func TestAnUploadedViewIsReplacedByTheFrontView1443(t *testing.T) {
	t.Parallel()
	const uploaded, other = "/api/v1/assets/upload-perspective", "/api/v1/assets/own-upload"
	const key = "owner-a/session-a"
	run := runModelFromImages(t, perspectiveGroup(true), []string{uploaded})
	if run.err != nil || run.result.NoSubmission || !slices.Equal(run.resolver.urls, []string{groupFrontURL}) {
		t.Fatalf("made from %v, want the front view: %+v %v", run.resolver.urls, run.result, run.err)
	}
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	if note := run.content["reference_note"]; note != product.Application().Chat.ThreeView.ModelSourceNote {
		t.Errorf("reference_note = %v", note)
	}

	run = runModelFromImages(t, perspectiveGroup(true), []string{other})
	if run.err != nil || !slices.Equal(run.resolver.urls, []string{other}) {
		t.Fatalf("an ordinary upload was replaced by %v, %v", run.resolver.urls, run.err)
	}

	// The front view was replaced as well: its own upload stands for it.
	views := perspectiveGroup(true)
	views.groups[key+"/run-1"][0] = generationtool.GroupView{View: "front", AssetID: "upload-front"}
	run = runModelFromImages(t, views, []string{uploaded})
	if run.err != nil || !slices.Equal(run.resolver.urls, []string{"/api/v1/assets/upload-front"}) {
		t.Fatalf("made from %v, want the uploaded front view: %v", run.resolver.urls, run.err)
	}

	views = perspectiveGroup(true)
	views.groups[key+"/run-1"] = views.groups[key+"/run-1"][1:]
	run = runModelFromImages(t, views, []string{uploaded})
	if run.err != nil || !run.result.NoSubmission || run.gateway.submitted.OfferingID != "" {
		t.Fatalf("an unfinished front view still produced a paid task: %+v %v", run.result, run.err)
	}
}
