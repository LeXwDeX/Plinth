package generation_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

// #1360: a Meshy job that timed out without saying whether it was charged may
// have been. The system does not send it again, a repeat by the Agent or MCP
// waits for a person, and the person's one-step retry says it may charge again
// (Retryable false). One that reports 0 was not charged: nothing is held. A
// step at a price of zero cannot have been charged either.
func TestMeshyTimeoutThatDoesNotSayItWasFreeWaitsForAPerson1360(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		capability    generation.Capability
		offering      generation.OfferingID
		route         string
		source, input string
		header, value string
		creates       int32
		held          bool
	}{
		"generation, not said": {generation.TextTo3D, "meshy/meshy-7.5/text-to-3d", "/text-to-3d", "", `{"prompt":"a fox"}`,
			fakeupstream.ScenarioHeader, core.ScenarioTaskTimeoutUnreported, 1, true},
		"generation, reports 0": {generation.TextTo3D, "meshy/meshy-7.5/text-to-3d", "/text-to-3d", "", `{"prompt":"a fox"}`,
			core.TaskErrorHeader, "timeout", 2, false},
		"processing, not said": {generation.Remesh, "meshy/processing/remesh", "/remesh", "model", `{"source_task":"SOURCE"}`,
			fakeupstream.ScenarioHeader, core.ScenarioTaskTimeoutUnreported, 1, true},
		"processing, reports 0": {generation.Remesh, "meshy/processing/remesh", "/remesh", "model", `{"source_task":"SOURCE"}`,
			core.TaskErrorHeader, "timeout", 1, false},
		"free check, not said": {"analyze-printability", "meshy/processing/analyze-printability", "/print/analyze", "model", `{"source_task":"SOURCE"}`,
			fakeupstream.ScenarioHeader, core.ScenarioTaskTimeoutUnreported, 2, false},
	} {
		t.Run(name, func(t *testing.T) {
			h, upstream := meshyHarness(t, test.route, func(_ int32, request *http.Request) {
				request.Header.Set(test.header, test.value)
			})
			id := h.submitRetryTask(t, test.capability, test.offering, h.withMeshySource(t, test.source, test.input))
			task := h.runUntilTerminal(t, "owner-a", id)
			failure := task.Failure
			if task.State != generation.TaskFailed || upstream.creates.Load() != test.creates || failure == nil ||
				failure.Class != generation.FailureTimedOut || failure.Ambiguous || failure.Charged {
				t.Fatalf("state = %s creates = %d failure = %+v", task.State, upstream.creates.Load(), failure)
			}
			if failure.ChargeUnconfirmed != test.held || failure.Retryable == test.held || !generation.UserRetryable(failure) {
				t.Fatalf("failure = %+v, want held %v", failure, test.held)
			}
			held, err := generationtool.UnstoredChargedTasks(context.Background(), h.module, product.Application().Chat,
				"owner-a", task.SessionID, []generation.Capability{test.capability})
			if err != nil || slices.Contains(held, id) != test.held {
				t.Fatalf("held = %v err = %v, want held %v", held, err, test.held)
			}
			if test.held && !generationtool.ChargeUnconfirmed(context.Background(), h.module, "owner-a", id) {
				t.Fatal("the card would say that the provider finished the job")
			}
		})
	}
}
