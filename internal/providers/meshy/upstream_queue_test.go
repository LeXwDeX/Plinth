package meshy_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
)

// pendingTaskFixture is a Meshy text-to-3d task waiting in Meshy's queue
// (#131). It is constructed, not captured: status, progress, preceding_tasks
// and started_at are what a dev-test GET /openapi/v2/text-to-3d/{id}
// answered; the other fields follow the captured IN_PROGRESS sample.
func pendingTaskFixture(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("testdata/meshy-text-to-3d-pending.json")
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	return body
}

// queueUpstream serves the one task the v2 create made, on the unified task
// route, with the body the test sets.
type queueUpstream struct {
	mu     sync.Mutex
	server *httptest.Server
	task   map[string]any
}

func newQueueUpstream(t *testing.T) *queueUpstream {
	t.Helper()
	upstream := &queueUpstream{}
	upstream.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		upstream.mu.Lock()
		defer upstream.mu.Unlock()
		switch {
		case request.Method == http.MethodPost && request.URL.Path == "/openapi/v2/text-to-3d":
			_ = json.NewEncoder(writer).Encode(map[string]string{"id": "id-1", "result": "id-1"})
		case request.URL.Path == "/openapi/v2/tasks/id-1" && upstream.task != nil:
			_ = json.NewEncoder(writer).Encode(upstream.task)
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(upstream.server.Close)
	return upstream
}

func (u *queueUpstream) set(task map[string]any) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.task = task
}

// withFields copies body with the given fields replaced (nil deletes).
func withFields(body map[string]any, fields map[string]any) map[string]any {
	copied := make(map[string]any, len(body))
	for key, value := range body {
		copied[key] = value
	}
	for key, value := range fields {
		if value == nil {
			delete(copied, key)
			continue
		}
		copied[key] = value
	}
	return copied
}

// #131: Meshy PENDING maps to the generic upstream queue through the
// connection's status_mapping (queued status words, queue_ahead_field
// preceding_tasks), read on the v2 unified task route (#835).
func TestPendingMeshyTaskReportsItsUpstreamQueue(t *testing.T) {
	upstream := newQueueUpstream(t)
	adapter := newMeshyAdapter(t, meshy.Config{
		BaseURL:         upstream.server.URL,
		APIKey:          "meshy-key",
		HTTPClient:      upstream.server.Client(),
		AllowHTTPAssets: true,
	})
	offering := textTo3DOffering(t, upstream.server)
	input := normalizedInput(t, offering, `{"prompt":"castle"}`)
	ctx := context.Background()
	started, err := adapter.Start(ctx, generation.StartRequest{
		TaskID: "task-1", AttemptID: "attempt-1", SubmissionKey: "submission-1",
		Offering: offering, Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	if started.Queue != nil {
		t.Fatalf("a create answer reports no queue: %#v", started.Queue)
	}
	request := generation.ObserveRequest{
		TaskID: "task-1", AttemptID: "attempt-1", Offering: offering,
		Job: *started.Job, Input: input,
	}
	// The recorded dev-test answer is a two-step preview; the v2 one-call task
	// reports the type text-to-3d.
	pending := withFields(pendingTaskFixture(t), map[string]any{"type": "text-to-3d"})

	upstream.set(pending)
	queued, err := adapter.Observe(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if queued.Phase != generation.UpstreamAccepted || queued.Progress != 0 ||
		queued.Queue == nil || queued.Queue.Ahead == nil || *queued.Queue.Ahead != 1313 {
		t.Fatalf("PENDING with preceding_tasks = phase %s progress %d queue %#v", queued.Phase, queued.Progress, queued.Queue)
	}

	upstream.set(withFields(pending, map[string]any{"preceding_tasks": nil}))
	uncounted, err := adapter.Observe(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if uncounted.Queue == nil || uncounted.Queue.Ahead != nil {
		t.Fatalf("PENDING without preceding_tasks still waits in the queue: %#v", uncounted.Queue)
	}

	upstream.set(withFields(pending, map[string]any{"preceding_tasks": "many"}))
	invalid, err := adapter.Observe(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if invalid.Queue == nil || invalid.Queue.Ahead != nil {
		t.Fatalf("an invalid count is dropped, the queue is kept: %#v", invalid.Queue)
	}

	upstream.set(withFields(pending, map[string]any{"status": "IN_PROGRESS", "progress": 20, "preceding_tasks": nil}))
	running, err := adapter.Observe(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if running.Phase != generation.UpstreamRunning || running.Progress != 20 || running.Queue != nil {
		t.Fatalf("IN_PROGRESS = phase %s progress %d queue %#v", running.Phase, running.Progress, running.Queue)
	}

	upstream.set(withFields(pending, map[string]any{
		"status": "SUCCEEDED", "progress": 100, "preceding_tasks": nil,
		"output": map[string]any{
			"model_urls": map[string]string{"glb": upstream.server.URL + "/model.glb"}, "thumbnail_url": nil,
			"alpha_thumbnail_url": nil, "texture_urls": []any{},
		},
	}))
	done, err := adapter.Observe(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if done.Phase != generation.UpstreamCompleted || done.Queue != nil || len(done.Artifacts) != 1 {
		t.Fatalf("SUCCEEDED = phase %s queue %#v artifacts %d", done.Phase, done.Queue, len(done.Artifacts))
	}
}
