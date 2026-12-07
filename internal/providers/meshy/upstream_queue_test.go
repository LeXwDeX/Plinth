package meshy_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	meshycore "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

// startedTextTo3D starts a one-call Text to 3D task on the shared fake and
// returns an adapter whose reads carry the given fake header (none when empty),
// with the ObserveRequest of that task.
func startedTextTo3D(t *testing.T, upstream *recordingUpstream, header, value string) (*meshy.Adapter, generation.ObserveRequest) {
	t.Helper()
	client := upstream.server.Client()
	if header != "" {
		client = &http.Client{Transport: headerTransport{base: client.Transport, header: header, value: value}}
	}
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "meshy-key", HTTPClient: client, AllowHTTPAssets: true,
	})
	offering := textTo3DOffering(t, upstream.server)
	input := normalizedInput(t, offering, `{"prompt":"castle"}`)
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-1", AttemptID: "attempt-1", SubmissionKey: "submission-1", Offering: offering, Input: input,
	})
	if err != nil || started.Job == nil {
		t.Fatalf("start = %+v, %v", started, err)
	}
	if started.Queue != nil {
		t.Fatalf("a create answer reports no queue: %#v", started.Queue)
	}
	return adapter, generation.ObserveRequest{TaskID: "task-1", AttemptID: "attempt-1", Offering: offering, Job: *started.Job, Input: input}
}

// #131: Meshy PENDING maps to the generic upstream queue through the
// connection's status_mapping (queued status words, queue_ahead_field
// preceding_tasks), read on the v2 unified task route (#835). The shared fake
// answers PENDING on a task's first read, IN_PROGRESS on the second and
// SUCCEEDED from the third; its preceding_tasks header sets the queue count.
func TestPendingMeshyTaskReportsItsUpstreamQueue(t *testing.T) {
	ctx := context.Background()
	observeQueued := func(t *testing.T, header, value string) generation.Observation {
		t.Helper()
		adapter, request := startedTextTo3D(t, newRecordingUpstream(t, fakeupstream.ScenarioNone, 0), header, value)
		observed, err := adapter.Observe(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		return observed
	}

	queued := observeQueued(t, meshycore.PrecedingTasksHeader, "1313")
	if queued.Phase != generation.UpstreamAccepted || queued.Progress != 0 ||
		queued.Queue == nil || queued.Queue.Ahead == nil || *queued.Queue.Ahead != 1313 {
		t.Fatalf("PENDING with preceding_tasks = phase %s progress %d queue %#v", queued.Phase, queued.Progress, queued.Queue)
	}

	if uncounted := observeQueued(t, meshycore.PrecedingTasksHeader, "null"); uncounted.Queue == nil || uncounted.Queue.Ahead != nil {
		t.Fatalf("PENDING without preceding_tasks still waits in the queue: %#v", uncounted.Queue)
	}

	if invalid := observeQueued(t, meshycore.PrecedingTasksHeader, "many"); invalid.Queue == nil || invalid.Queue.Ahead != nil {
		t.Fatalf("an invalid count is dropped, the queue is kept: %#v", invalid.Queue)
	}

	// The same task, read again: running (no queue), then done with its files.
	adapter, request := startedTextTo3D(t, newRecordingUpstream(t, fakeupstream.ScenarioNone, 0), "", "")
	for _, step := range []struct {
		name  string
		phase generation.UpstreamPhase
	}{{"PENDING", generation.UpstreamAccepted}, {"IN_PROGRESS", generation.UpstreamRunning}} {
		observed, err := adapter.Observe(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		if observed.Phase != step.phase || (step.phase == generation.UpstreamRunning && observed.Queue != nil) {
			t.Fatalf("%s = phase %s queue %#v", step.name, observed.Phase, observed.Queue)
		}
	}
	done, err := adapter.Observe(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if done.Phase != generation.UpstreamCompleted || done.Queue != nil || len(done.Artifacts) == 0 {
		t.Fatalf("SUCCEEDED = phase %s queue %#v artifacts %d", done.Phase, done.Queue, len(done.Artifacts))
	}
}
