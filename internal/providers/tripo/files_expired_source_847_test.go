package tripo

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
	tripov3 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/tripo/v3"
)

// #847-3: Tripo refuses a task_id whose files have expired as the source of a
// downstream step with HTTP 400 and code 2006 (task lifecycle page, read
// 2026-12-04; register entry tripo-v3/expired-source-2006, constructed). The
// shipped steps run through the real adapter against the fake: the refusal is
// a determinate rejection of that step: the Task ends rejected, with no retry
// and no ambiguity, and the adapter sends the create request once.

// expiredSource creates a text-to-model task under the files-gone scenario on
// the fake and reads it to its (expired) finish, then makes it the stack's
// source model.
func (s *rigStack) expiredSource() {
	s.t.Helper()
	request, err := http.NewRequest(http.MethodPost, s.server.URL+tripov3.Prefix+"/generation/text-to-model",
		strings.NewReader(`{"model":"v3.1-20260211","prompt":"a robot"}`))
	if err != nil {
		s.t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer test-key")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Fake-Scenario", "files-gone")
	response, err := s.server.Client().Do(request)
	if err != nil {
		s.t.Fatal(err)
	}
	defer response.Body.Close()
	var created struct {
		Data struct {
			TaskID string `json:"task_id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil || created.Data.TaskID == "" {
		s.t.Fatalf("create the expired source: %v %#v", err, created)
	}
	s.source = created.Data.TaskID
	if finished := s.finish(s.source); finished["files_expired"] != true {
		s.t.Fatalf("the source is not expired: %v", finished)
	}
}

func TestStepOnAnExpiredSourceIsRejectedByTheUpstreamAndEndsDeterminately(t *testing.T) {
	for _, step := range []struct {
		capability generation.Capability
		offering   string
		endpoint   string
		input      string
	}{
		{schema.RigCheck, "tripo/processing/rig-check", "animations/rig-check", `{"source_task":"source"}`},
		{generation.Rigging, "tripo/processing/rigging-v3", "animations/rig", `{"source_task":"source","authorize_extra_credits":true}`},
		{generation.Retexture, "tripo/processing/texture", "models/texture", `{"source_task":"source","authorize_extra_credits":true,"prompt":"blue coat"}`},
	} {
		t.Run(step.offering, func(t *testing.T) {
			stack := newRigStack(t)
			stack.expiredSource()
			offering, normalized := stack.normalize(step.capability, step.offering, step.input)
			_, err := stack.adapter.Start(generation.WithDispatchCheckpointer(context.Background(), &nativeDeliveryPermit{}), generation.StartRequest{
				OwnerID: "owner", TaskID: "expired-task", AttemptID: "expired-attempt", SubmissionKey: "expired-key",
				Offering: offering, Input: normalized,
				TaskDependencies: map[string]generation.TaskDependency{"source_task": {
					TaskID: "source", OfferingID: "tripo/tripo-v3.1-full/text-to-3d", Capability: generation.TextTo3D, ProviderID: "tripo",
					UpstreamJob: generation.UpstreamJob{ProviderID: "tripo", RemoteID: stack.source},
				}},
			})
			var provider *generation.ProviderError
			if !errors.As(err, &provider) || provider.Failure == nil {
				t.Fatalf("a refused step = %v, want a provider failure", err)
			}
			failure := provider.Failure
			if failure.Class != generation.FailureRejected || failure.Retryable || failure.Ambiguous {
				t.Fatalf("failure = %#v: the upstream said no, so the step is rejected, final and not ambiguous", failure)
			}
			if posts := stack.recorder.posts(step.endpoint); len(posts) != 1 {
				t.Fatalf("%d create requests for %s, want exactly one", len(posts), step.endpoint)
			}
		})
	}
}
