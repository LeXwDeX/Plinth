package generation_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

// #1357: a Meshy job that ended failed and reports a charge is not sent again
// by the system, whatever its transient class; a repeat by the Agent or MCP
// waits for a person, who can still retry in one step. One that reports 0 is
// sent again once, as the Offering declares.
func TestChargedMeshyFailureIsNotResent(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, taskError := range []string{"server_error", "service_unavailable", "timeout"} {
		for name, test := range map[string]struct {
			charged func(create int32) bool
			creates int32
			want    bool
		}{
			"charged at once":       {func(int32) bool { return true }, 1, true},
			"charged on the resend": {func(create int32) bool { return create == 2 }, 2, true},
			"refunded":              {func(int32) bool { return false }, 2, false},
		} {
			t.Run(taskError+" "+name, func(t *testing.T) {
				h, upstream := meshyHarness(t, "/text-to-3d", func(create int32, request *http.Request) {
					request.Header.Set(core.TaskErrorHeader, taskError)
					if test.charged(create) {
						request.Header.Set(fakeupstream.ScenarioHeader, core.ScenarioTaskFailedCharged)
					}
				})
				id := h.submitRetryTask(t, generation.TextTo3D, "meshy/meshy-7.1/text-to-3d", `{"prompt":"a fox"}`)
				task := h.runUntilTerminal(t, "owner-a", id)
				failure := task.Failure
				if task.State != generation.TaskFailed || upstream.creates.Load() != test.creates || failure == nil ||
					failure.Charged != test.want || failure.Retryable == test.want || failure.Ambiguous || !generation.UserRetryable(failure) {
					t.Fatalf("state = %s creates = %d failure = %+v", task.State, upstream.creates.Load(), failure)
				}
				held, err := generationtool.UnstoredChargedTasks(context.Background(), h.module, product.Application().Chat,
					"owner-a", task.SessionID, []generation.Capability{generation.TextTo3D})
				if err != nil || slices.Contains(held, id) != test.want {
					t.Fatalf("held = %v err = %v, want held %v", held, err, test.want)
				}
				// #1363: there is no result to fetch, but the view names the frozen
				// price: the format list reads what a charged conversion cost from it.
				if view, err := h.module.RefetchEligibility(context.Background(), "owner-a", id); err != nil || view.Eligible ||
					view.Reason != generation.RefetchNotApplicable || view.ChargedAmount == nil {
					t.Fatalf("refetch view = %+v err = %v", view, err)
				}
			})
		}
	}
}

// #1357: these 8 steps do not resend a job that timed out: there is one
// upstream task, and the person may retry it in one step.
func TestMeshyStepsLeaveATimedOutJobToThePerson(t *testing.T) {
	for offering, step := range map[generation.OfferingID]struct {
		capability generation.Capability
		route      string
		source     string // the step whose result this one takes
		input      string
	}{
		"meshy/nano-banana-2/text-to-image":    {generation.TextToImage, "/text-to-image", "", `{"prompt":"a fox"}`},
		"meshy/nano-banana-pro/text-to-image":  {generation.TextToImage, "/text-to-image", "", `{"prompt":"a fox"}`},
		"meshy/nano-banana-2/image-to-image":   {generation.ImageToImage, "/image-to-image", "picture", `{"prompt":"a fox","reference_assets":["SOURCE"]}`},
		"meshy/nano-banana-pro/image-to-image": {generation.ImageToImage, "/image-to-image", "picture", `{"prompt":"a fox","reference_assets":["SOURCE"]}`},
		"meshy/processing/remesh":              {generation.Remesh, "/remesh", "model", `{"source_task":"SOURCE"}`},
		"meshy/processing/retexture":           {generation.Retexture, "/retexture", "model", `{"source_task":"SOURCE","prompt":"rusty","authorize_extra_credits":true}`},
		"meshy/processing/rigging":             {generation.Rigging, "/rigging", "model", `{"source_task":"SOURCE"}`},
		"meshy/processing/animation":           {generation.Animation, "/animations", "rig", `{"source_task":"SOURCE","action_id":0}`},
	} {
		t.Run(string(offering), func(t *testing.T) {
			h, upstream := meshyHarness(t, step.route, func(_ int32, request *http.Request) {
				request.Header.Set(core.TaskErrorHeader, "timeout")
			})
			task := h.runUntilTerminal(t, "owner-a", h.submitRetryTask(t, step.capability, offering, h.withMeshySource(t, step.source, step.input)))
			if task.State != generation.TaskFailed || upstream.creates.Load() != 1 || task.Failure == nil ||
				task.Failure.Class != generation.FailureTimedOut || task.Failure.Charged || !generation.UserRetryable(task.Failure) {
				t.Fatalf("state = %s creates = %d failure = %+v", task.State, upstream.creates.Load(), task.Failure)
			}
		})
	}
}

// withMeshySource makes the source a step takes and puts its ID into input.
func (h *harness) withMeshySource(t *testing.T, source, input string) string {
	t.Helper()
	finished := func(capability generation.Capability, offering generation.OfferingID, input string) string {
		id := h.submitRetryTask(t, capability, offering, input)
		if task := h.runUntilTerminal(t, "owner-a", id); task.State != generation.TaskSucceeded {
			t.Fatalf("source %s = %s %+v", offering, task.State, task.Failure)
		}
		return string(id)
	}
	id := ""
	switch source {
	case "picture":
		id = h.uploadPicture(t)
	case "model", "rig":
		id = finished(generation.TextTo3D, "meshy/meshy-7.1/text-to-3d", `{"prompt":"a fox"}`)
	}
	if source == "rig" {
		id = finished(generation.Rigging, "meshy/processing/rigging", `{"source_task":"`+id+`"}`)
	}
	return strings.ReplaceAll(input, "SOURCE", id)
}
