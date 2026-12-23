package imagereview

// #970: the pictures the fake 2D upstreams answer must pass the platform
// inspect_image tool the way a real picture does. A real chat model reads a
// flat block as a blank or failed picture, draws again, and inflates the number
// of 2D tasks of a reply, so the regression runs the shipped checklists over
// the fake's bytes through the same entry point the Agent calls.

import (
	"fmt"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

func TestFakeUpstreamPicturesPassTheDeliveryChecklist(t *testing.T) {
	for _, spec := range []fakeupstream.PictureSpec{
		// The sizes the 2D fakes answer by default: OpenAI and Seedream squares,
		// a Gemini 16:9 4K picture, the Meshy short-edge-1024 pictures, and a
		// JPEG (Seedream's format). The default purpose needs a short edge of
		// 1024, so none may be smaller.
		{Format: "png", Width: 1024, Height: 1024},
		{Format: "png", Width: 2048, Height: 2048},
		{Format: "png", Width: 1820, Height: 1024},
		{Format: "png", Width: 1024, Height: 1820},
		{Format: "png", Width: 5504, Height: 3072},
		{Format: "jpeg", Width: 2880, Height: 2880},
		{Format: "png", Width: 1024, Height: 1024, Variant: 7},
	} {
		name := fmt.Sprintf("%s %dx%d variant %d", spec.Format, spec.Width, spec.Height, spec.Variant)
		t.Run(name, func(t *testing.T) {
			file, err := fakeupstream.Picture(spec)
			if err != nil {
				t.Fatal(err)
			}
			service, _ := shipped(t, file.Data)
			payload, _, _ := inspectWith(t, service, `{"image":"@img1"}`, nil)
			if payload.UsageCheck.Checklist != "delivery" || payload.UsageCheck.PurposeSource != purposeSourceDefault {
				t.Fatalf("the call judged %q by %q, want the delivery checklist by the default purpose", payload.UsageCheck.Checklist, payload.UsageCheck.PurposeSource)
			}
			for _, check := range payload.UsageCheck.Checks {
				if check.Status == "fail" {
					t.Fatalf("a fake picture fails %q: actual %q, expected %q", check.Check, check.Actual, check.Expected)
				}
			}
			// The checks the picture must pass, not merely not fail: a subject is
			// seen and the short edge is judged.
			for _, name := range []string{"nonblank", "subject_size", "short_edge"} {
				if status, _, _, _ := payload.check(t, name); status != "pass" {
					t.Fatalf("check %q = %q, want pass", name, status)
				}
			}
			if payload.Report.ShortEdge != min(spec.Width, spec.Height) {
				t.Fatalf("short edge = %d, want %d", payload.Report.ShortEdge, min(spec.Width, spec.Height))
			}
		})
	}
}

// The same fake picture is the source of a 3D request when the Agent goes from
// a 2D picture to a model, so it must also pass the 3d_input checklist: one
// complete subject on a plain background that does not touch the edge.
func TestFakeUpstreamPictureStillPassesThe3DInputChecklist(t *testing.T) {
	for _, size := range [][2]int{{1024, 1024}, {1820, 1024}, {768, 1024}} {
		file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: size[0], Height: size[1]})
		if err != nil {
			t.Fatal(err)
		}
		service, _ := shipped(t, file.Data)
		payload, _, _ := inspectWith(t, service, `{"image":"@img1","checklist":"3d_input"}`, nil)
		for _, check := range payload.UsageCheck.Checks {
			if check.Status == "fail" {
				t.Fatalf("%v fails the 3d_input check %q: actual %q, expected %q", size, check.Check, check.Actual, check.Expected)
			}
		}
	}
}

// #1369: the background of a real Gemini cut-out is almost, not exactly, clear.
// The tool still reads it as transparent when the person asked for that.
func TestNearClearCutOutPassesTheTransparencyCheck(t *testing.T) {
	brief := briefOf(t, map[string]any{"image_use": "icon_prop", "image_transparent": true})
	for size, corner := range map[int]uint8{1024: 5, 4096: 1} {
		file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: size, Height: size, Prompt: "a red helmet", Transparent: true, NearClear: corner})
		if err != nil {
			t.Fatal(err)
		}
		service, _ := shipped(t, file.Data)
		payload, _, _ := inspectWith(t, service, `{"image":"@img1"}`, brief)
		for _, name := range []string{"alpha", "edge_fringe", "subject_size"} {
			if status, actual, _, _ := payload.check(t, name); status != "pass" {
				t.Errorf("%d: check %q = %s %q, want pass", size, name, status, actual)
			}
		}
	}
}
