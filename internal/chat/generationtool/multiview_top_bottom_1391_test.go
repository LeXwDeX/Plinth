package generationtool_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// #1391: Meshy 7.5 multiview also takes a top and a bottom view. A picture is
// one only when the call names it: the step then runs a model that takes the
// view, the front still goes first, and four pictures stay the most.

func TestMultiviewTopAndBottomRunFrontFirst1391(t *testing.T) {
	t.Parallel()
	scenario := multiviewScenario{also: []string{meshyMultiviewImageTo3D},
		pictures: []string{"top-url", "front-url", "bottom-url", "left-url", "back-url"}}
	for name, arguments := range map[string]string{
		"the model is named": `{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2","@img3"],"reference_views":["top","front","bottom"]}`,
		// Tripo is the first multiview model but takes no top view, so the model
		// choice passes it over.
		"no model is named": `{"reference_handles":["@img1","@img2","@img3"],"reference_views":["top","front","bottom"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			run := runMultiviewIn(t, scenario, nil, arguments, nil)
			wantMeshyRun(t, run)
			wantReferenceOrder(t, run, []string{"front-url", "top-url", "bottom-url"})
		})
	}
	for name, arguments := range map[string]string{
		"five pictures":        `{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2","@img3","@img4","@img5"],"reference_views":["top","front","bottom","left","back"]}`,
		"five without labels":  `{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2","@img3","@img4","@img5"]}`,
		"no front":             `{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img3"],"reference_views":["top","bottom"]}`,
		"Tripo takes no top":   `{"model":"tripo-v3.1-multiview","reference_handles":["@img1","@img2"],"reference_views":["top","front"]}`,
		"a view nothing takes": `{"model":"meshy-7.5-multiview","reference_handles":["@img1","@img2"],"reference_views":["diagonal","front"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			run := runMultiviewIn(t, scenario, nil, arguments, nil)
			if run.err != nil || !run.result.NoSubmission || run.gateway.submitted.OfferingID != "" ||
				!strings.Contains(run.result.AgentContent, run.chat.ThreeView.Messages.ViewsInvalid) {
				t.Fatalf("want views_invalid: %+v (submitted %q) %v", run.result, run.gateway.submitted.OfferingID, run.err)
			}
		})
	}
}

// The person's labelled uploads take the same views (the panel sends them as a
// structured request).
func TestMultiviewLabelledUploadsMayBeATopView1391(t *testing.T) {
	t.Parallel()
	request := chat.MultiviewRequest{Model: "meshy-7.5-multiview", Views: []chat.MultiviewView{
		{View: "top", AssetID: "upload-1"}, {View: "front", AssetID: "upload-2"}}}
	run := runMultiviewIn(t, meshyScenario(nil), nil, `{"model":"meshy-7.5-multiview"}`, &request)
	wantMeshyRun(t, run)
	want := []string{"/api/v1/assets/upload-2", "/api/v1/assets/upload-1"}
	if !reflect.DeepEqual(run.resolver.urls, want) {
		t.Fatalf("frozen pictures = %v, want the front first %v", run.resolver.urls, want)
	}
}
