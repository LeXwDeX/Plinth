package meshy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/assets/local"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	meshycore "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyopenapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v1"
	meshyopenapiv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
)

// #835: Meshy Text to 3D on the v2 one-call route. One create makes the
// textured model (no mode, no preview task, no private refine), and the task is
// read and deleted on the unified /v2/tasks/{id} route. The tests drive the
// Adapter against the Meshy fake, which refuses a one-call request the v2 page
// documents as a 400.

// recordingUpstream is the Meshy fake with a record of every request and, for
// the first N creates, one injected scenario (the fake's own X-Fake-Scenario).
type recordingUpstream struct {
	mu       sync.Mutex
	server   *httptest.Server
	scenario fakeupstream.Scenario
	refusals int
	// createAnswer selects a thinner create answer of the fake (core.CreateAnswerHeader).
	createAnswer string
	posts        int
	bodies       []map[string]any
	requests     []string
}

func newRecordingUpstream(t *testing.T, scenario fakeupstream.Scenario, refusals int) *recordingUpstream {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{RetryAfter: 7 * time.Second}, meshyopenapiv1.Version(), meshyopenapiv2.Version())
	if err != nil {
		t.Fatal(err)
	}
	upstream := &recordingUpstream{scenario: scenario, refusals: refusals}
	upstream.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstream.mu.Lock()
		upstream.requests = append(upstream.requests, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/openapi/v2/text-to-3d") {
			raw, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			upstream.bodies = append(upstream.bodies, body)
			upstream.posts++
			if upstream.createAnswer != "" {
				r.Header.Set(meshycore.CreateAnswerHeader, upstream.createAnswer)
			}
			if upstream.refusals > 0 {
				upstream.refusals--
				r.Header.Set(fakeupstream.ScenarioHeader, string(upstream.scenario))
			}
		}
		upstream.mu.Unlock()
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(upstream.server.Close)
	return upstream
}

func (u *recordingUpstream) createBodies() []map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]map[string]any(nil), u.bodies...)
}

func (u *recordingUpstream) requestLog() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.requests...)
}

func (u *recordingUpstream) adapter(t *testing.T) *meshy.Adapter {
	t.Helper()
	return newMeshyAdapter(t, meshy.Config{
		BaseURL: u.server.URL + "/meshy", APIKey: "test", HTTPClient: u.server.Client(), AllowHTTPAssets: true,
	})
}

// textTo3DOffering is the default Catalog's Meshy 7.1 Text to 3D Offering with
// the upstream's host allowed for the downloads.
func textTo3DOffering(t *testing.T, upstream *httptest.Server) generation.Offering {
	t.Helper()
	_, offering := upgradeOffering(t, "meshy/meshy-7.1/text-to-3d", upstream)
	return offering
}

// normalizedInput runs the Product Schema normalization, so the test sees the
// same frozen input the kernel would hand to the adapter.
func normalizedInput(t *testing.T, offering generation.Offering, raw string) json.RawMessage {
	t.Helper()
	taskCatalog, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	_, normalized, err := taskCatalog.Normalize(offering.Capability, offering.ID, consented(t, offering, json.RawMessage(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return normalized
}

func startTextTo3DTask(t *testing.T, upstream *recordingUpstream, offeringID generation.OfferingID, raw string) (*meshy.Adapter, generation.ObserveRequest) {
	t.Helper()
	taskCatalog, offering := upgradeOffering(t, offeringID, upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, raw)
	adapter := upstream.adapter(t)
	started, err := adapter.Start(context.Background(), generation.StartRequest{
		TaskID: "task-1", AttemptID: "attempt-1", SubmissionKey: "submission-1", Offering: offering, Input: input,
	})
	if err != nil || started.Job == nil {
		t.Fatalf("start = %+v, %v", started, err)
	}
	return adapter, generation.ObserveRequest{
		TaskID: "task-1", AttemptID: "attempt-1", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque,
	}
}

func observeUntilDone(t *testing.T, adapter *meshy.Adapter, request generation.ObserveRequest) generation.Observation {
	t.Helper()
	for range 12 {
		observed, err := adapter.Observe(context.Background(), request)
		if err != nil {
			t.Fatalf("observe: %v", err)
		}
		if observed.Phase == generation.UpstreamCompleted || observed.Phase == generation.UpstreamFailed {
			return observed
		}
		request.Opaque = observed.Opaque
	}
	t.Fatal("the task never finished")
	return generation.Observation{}
}

// The default Meshy 7.1 request is one call: the model, its 4k geometry, the 8k
// PBR texture and the Plinth-fixed texture model go in one body, with no mode and
// no preview task. The task is read on /v2/tasks/{id} only, and the whole result
// (model files, both thumbnails, texture maps) comes from its output.
func TestTextTo3DOneCallIsOneCreateReadOnTheUnifiedRoute835(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	adapter, request := startTextTo3DTask(t, upstream, "meshy/meshy-7.1/text-to-3d", `{"prompt":"a small robot"}`)
	done := observeUntilDone(t, adapter, request)
	if done.Phase != generation.UpstreamCompleted || len(done.Artifacts) == 0 {
		t.Fatalf("observation = %+v", done)
	}
	bodies := upstream.createBodies()
	if len(bodies) != 1 {
		t.Fatalf("creates = %d, want exactly one", len(bodies))
	}
	body := bodies[0]
	for field, want := range map[string]any{
		"prompt": "a small robot", "ai_model": "meshy-7.1", "texture_model": "meshy-7",
		"geometry_resolution": "4k", "texture_resolution": "8k", "enable_pbr": true,
	} {
		if body[field] != want {
			t.Errorf("%s = %v, want %v: %#v", field, body[field], want, body)
		}
	}
	for _, gone := range []string{"mode", "preview_task_id", "ultra_mode", "model_type"} {
		if _, sent := body[gone]; sent {
			t.Errorf("the one-call body sends %s: %#v", gone, body)
		}
	}
	remote := request.Job.RemoteID
	for _, line := range upstream.requestLog() {
		if strings.Contains(line, "/text-to-3d/") {
			t.Errorf("the task was read on the legacy route: %s", line)
		}
	}
	if !strings.Contains(strings.Join(upstream.requestLog(), "\n"), "GET /meshy/openapi/v2/tasks/"+remote) {
		t.Fatalf("the task was never read on /v2/tasks: %v", upstream.requestLog())
	}
	roles := map[string]int{}
	for _, claim := range done.Artifacts {
		roles[string(claim.Role)+"/"+claim.Variant]++
	}
	if roles["model/glb"] != 1 || roles["model/mtl"] != 1 || roles["thumbnail/primary"] != 1 || roles["texture/texture.1.base_color"] != 1 {
		t.Fatalf("delivered artifacts = %v", roles)
	}
	if body, metadata, err := adapter.OpenAsset(context.Background(), generation.OpenAssetRequest{Offering: request.Offering, Claim: done.Artifacts[0]}); err != nil || metadata.MediaType == "" {
		t.Fatalf("download = %v %+v", err, metadata)
	} else {
		data, _ := io.ReadAll(body)
		_ = body.Close()
		if len(data) == 0 {
			t.Fatal("the first artifact is empty")
		}
	}
	// The delete goes to the same unified route.
	if err := adapter.DeleteProviderTask(context.Background(), generation.DeleteProviderRequest{
		AttemptID: request.AttemptID, Offering: request.Offering, Job: request.Job,
	}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if !strings.Contains(strings.Join(upstream.requestLog(), "\n"), "DELETE /meshy/openapi/v2/tasks/"+remote) {
		t.Fatalf("the delete never reached /v2/tasks: %v", upstream.requestLog())
	}
}

// The Smart Topology Offering sends the same one-call shape: meshy-t2.5 with its
// 15000 faces and the fixed 2k texture, no refine stage and no mode.
func TestTextTo3DSmartTopologyOneCallWire835(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	adapter, request := startTextTo3DTask(t, upstream, "meshy/meshy-t2.5/text-to-3d", `{"prompt":"low poly sword"}`)
	if done := observeUntilDone(t, adapter, request); done.Phase != generation.UpstreamCompleted {
		t.Fatalf("observation = %+v", done)
	}
	bodies := upstream.createBodies()
	if len(bodies) != 1 {
		t.Fatalf("creates = %d, want exactly one", len(bodies))
	}
	body := bodies[0]
	if body["ai_model"] != "meshy-t2.5" || body["texture_model"] != "meshy-7" || body["texture_resolution"] != "2k" ||
		body["target_polycount"] != float64(15000) || body["enable_pbr"] != true {
		t.Fatalf("body = %#v", body)
	}
	for _, gone := range []string{"mode", "preview_task_id", "model_type", "topology", "should_remesh", "geometry_resolution"} {
		if _, sent := body[gone]; sent {
			t.Errorf("Smart Topology one-call body sends %s: %#v", gone, body)
		}
	}
}

// The two texture sources are exclusive on a one-call task (400 upstream): the
// Catalog refuses the pair before it is sent, and the mode and preview_task_id
// of the retired two-step flow are no longer parameters.
func TestTextTo3DCatalogRefusesTheRetiredTwoStepFieldsAndTheTextureConflict835(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, _ := product.Get("meshy/meshy-7.1/text-to-3d")
	for _, raw := range []string{
		`{"prompt":"castle","mode":"refine"}`,
		`{"prompt":"castle","mode":"preview"}`,
		`{"prompt":"castle","preview_task_id":"task-1"}`,
		`{"prompt":"castle","texture_prompt":"oak","texture_image_url":"https://example.test/a.png"}`,
	} {
		if _, _, err := product.Normalize(offering.Capability, offering.ID, consented(t, offering, []byte(raw))); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{
		`{"prompt":"castle","texture_prompt":"oak"}`,
		`{"prompt":"castle","texture_image_url":"https://example.test/a.png"}`,
	} {
		if _, _, err := product.Normalize(offering.Capability, offering.ID, consented(t, offering, []byte(raw))); err != nil {
			t.Errorf("refused %s: %v", raw, err)
		}
	}
}

// The create answers the v2 task object, whose id is the remote identity. The
// fake can thin the answer (core.CreateAnswerHeader): without the result alias
// the id alone names the task, and an answer without any id is an unknown
// submission (the create may have been charged), never an empty remote ID. The
// result-only answer is the v1 and Creative Lab create; it is read against the
// fake by the v1 extension tests (extension_task_source_93_test.go).
func TestTextTo3DCreateReadsTheTaskIDFromWhicheverAnswerShape835(t *testing.T) {
	for _, c := range []struct {
		name, answer string
		named        bool
	}{
		{"v2 task object", "", true},
		{"id without alias", meshycore.CreateAnswerIDOnly, true},
		{"no task id", meshycore.CreateAnswerNoID, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
			upstream.createAnswer = c.answer
			taskCatalog, offering := upgradeOffering(t, "meshy/meshy-7.1/text-to-3d", upstream.server)
			input := normalizedOfferingInput(t, taskCatalog, offering, `{"prompt":"p"}`)
			adapter := upstream.adapter(t)
			started, err := adapter.Start(context.Background(), generation.StartRequest{
				TaskID: "task-1", AttemptID: "attempt-1", SubmissionKey: "submission-1", Offering: offering, Input: input,
			})
			if !c.named {
				var provider *generation.ProviderError
				if !errors.As(err, &provider) || provider.Failure == nil ||
					provider.Failure.Class != generation.FailureSubmissionUnknown || !provider.Failure.Ambiguous {
					t.Fatalf("an answer without any task id = %+v, %v; want an ambiguous unknown submission", started, err)
				}
				return
			}
			if err != nil || started.Job == nil || started.Job.RemoteID == "" {
				t.Fatalf("start = %+v %v", started, err)
			}
			// The id read is the task the fake created: reading it is not a 404.
			if _, err := adapter.Observe(context.Background(), generation.ObserveRequest{
				TaskID: "task-1", AttemptID: "attempt-1", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque,
			}); err != nil {
				t.Fatalf("observe %q: %v", started.Job.RemoteID, err)
			}
		})
	}
}

// The webhook of an account keeps the payload version it was created with.
// A v1 body (results at the top level, no output) cannot complete a v2
// Offering, so it is left to polling; a v2 task object is decoded.
func TestTextTo3DWebhookNeedsTheV2TaskObject835(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	offering := textTo3DOffering(t, upstream.server)
	adapter := upstream.adapter(t)
	decode := func(payload string) (generation.Observation, error) {
		return adapter.DecodeWebhook(context.Background(), generation.WebhookDecodeRequest{
			TaskID: "task-1", AttemptID: "attempt-1", Offering: offering,
			Job:     generation.UpstreamJob{ProviderID: "meshy", RemoteID: "task-1"},
			Payload: []byte(payload),
		})
	}
	if _, err := decode(`{"id":"task-1","status":"SUCCEEDED","progress":100,"model_urls":{"glb":"https://example.test/m.glb"}}`); !errors.Is(err, generation.ErrWebhookNotApplicable) {
		t.Fatalf("a v1 body = %v, want ErrWebhookNotApplicable", err)
	}
	observed, err := decode(`{"id":"task-1","type":"text-to-3d","status":"IN_PROGRESS","progress":50,"task_error":null,"input":{},"output":null}`)
	if err != nil || observed.Phase != generation.UpstreamRunning || observed.Progress != 50 {
		t.Fatalf("a v2 task object = %+v %v", observed, err)
	}
}

// A task error object of the v2 task is the failure the kernel sees.
func TestTextTo3DFailedTaskReportsTheV2TaskError835(t *testing.T) {
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	taskCatalog, offering := upgradeOffering(t, "meshy/meshy-7.1/text-to-3d", upstream.server)
	input := normalizedOfferingInput(t, taskCatalog, offering, `{"prompt":"a small robot"}`)
	// The fake's own X-Fake-Task-Error selects the documented task_error type.
	failing := newMeshyAdapter(t, meshy.Config{
		BaseURL: upstream.server.URL + "/meshy", APIKey: "test", AllowHTTPAssets: true,
		HTTPClient: &http.Client{Transport: headerTransport{base: upstream.server.Client().Transport, header: "X-Fake-Task-Error", value: "timeout"}},
	})
	started, err := failing.Start(context.Background(), generation.StartRequest{TaskID: "task", AttemptID: "attempt", SubmissionKey: "once", Offering: offering, Input: input})
	if err != nil || started.Job == nil {
		t.Fatalf("start = %+v %v", started, err)
	}
	done := observeUntilDone(t, failing, generation.ObserveRequest{
		TaskID: "task", AttemptID: "attempt", Offering: offering, Job: *started.Job, Input: input, Opaque: started.Opaque,
	})
	if done.Phase != generation.UpstreamFailed || done.Failure == nil || len(done.Artifacts) != 0 {
		t.Fatalf("observation = %+v", done)
	}
}

type headerTransport struct {
	base          http.RoundTripper
	header, value string
}

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(h.header, h.value)
	base := h.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(r)
}

// #504 for the one-call create: an explicit 429 on the paid create is a refusal
// Meshy did not accept, so the kernel may send the same create again, bounded by
// the Offering's own retry policy. The wait is Retry-After for the per-second
// limit and the Offering's backoff for the concurrency limit.
func TestTextTo3DCreateRefusedBy429IsARetryableRateLimit835(t *testing.T) {
	for _, tc := range []struct {
		name     string
		scenario fakeupstream.Scenario
	}{
		{"requests-per-second", fakeupstream.ScenarioRateLimit},
		{"concurrency", fakeupstream.ScenarioConcurrencyLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := newRecordingUpstream(t, tc.scenario, 1)
			taskCatalog, offering := upgradeOffering(t, "meshy/meshy-7.1/text-to-3d", upstream.server)
			input := normalizedOfferingInput(t, taskCatalog, offering, `{"prompt":"a small robot"}`)
			adapter := upstream.adapter(t)
			_, err := adapter.Start(context.Background(), generation.StartRequest{TaskID: "task", AttemptID: "attempt", SubmissionKey: "once", Offering: offering, Input: input})
			var provider *generation.ProviderError
			if !errors.As(err, &provider) || provider.Failure == nil || provider.Failure.Class != generation.FailureRateLimited || !provider.Failure.Retryable {
				t.Fatalf("a refused create = %v, want a retryable rate limit", err)
			}
			started, err := adapter.Start(context.Background(), generation.StartRequest{TaskID: "task", AttemptID: "attempt", SubmissionKey: "twice", Offering: offering, Input: input})
			if err != nil || started.Job == nil {
				t.Fatalf("the resend = %+v %v", started, err)
			}
			if len(upstream.createBodies()) != 2 {
				t.Fatalf("creates = %d, want the refused one and the resend", len(upstream.createBodies()))
			}
		})
	}
}

// assetHostCatalog is the default Catalog with the fake's host allowed for the
// result downloads.
type assetHostCatalog struct {
	*catalog.Catalog
	host string
}

func (c assetHostCatalog) patch(offering generation.Offering) generation.Offering {
	offering.AssetHosts = []string{c.host}
	return offering
}

func (c assetHostCatalog) Get(id generation.OfferingID) (generation.Offering, bool) {
	offering, ok := c.Catalog.Get(id)
	return c.patch(offering), ok
}

func (c assetHostCatalog) List(capability generation.Capability) []generation.Offering {
	offerings := c.Catalog.List(capability)
	for index := range offerings {
		offerings[index] = c.patch(offerings[index])
	}
	return offerings
}

func (c assetHostCatalog) Normalize(
	capability generation.Capability,
	id generation.OfferingID,
	raw json.RawMessage,
) (generation.Offering, json.RawMessage, error) {
	offering, normalized, err := c.Catalog.Normalize(capability, id, raw)
	return c.patch(offering), normalized, err
}

type oneCallTestClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *oneCallTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *oneCallTestClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// One-call Text to 3D through the real kernel and SQLite: the Task ends
// SUCCEEDED with the textured model after exactly one upstream create.
func TestTextTo3DOneCallSucceedsThroughTheKernel835(t *testing.T) {
	ctx := context.Background()
	upstream := newRecordingUpstream(t, fakeupstream.ScenarioNone, 0)
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(upstream.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	clock := &oneCallTestClock{now: time.Now().UTC()}
	repository, err := sqlitetest.Open(filepath.Join(root, "one-call.db"))
	if err != nil {
		t.Fatal(err)
	}
	repository.SetClock(clock.Now)
	store, err := local.New(filepath.Join(root, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	registry := providers.NewRegistry()
	if err := registry.Register("meshy.v2", upstream.adapter(t)); err != nil {
		t.Fatal(err)
	}
	module, err := generation.New(generation.Dependencies{
		Conversions: generation.NoConversions, Repository: repository,
		Catalog: assetHostCatalog{Catalog: product, host: parsed.Hostname()}, Providers: registry,
		Assets: store, Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = module.Close() })
	if _, err := repository.CreateSession(ctx, chat.Session{ID: "session", OwnerID: "owner", Title: "one-call", CreatedAt: clock.Now(), UpdatedAt: clock.Now()}); err != nil {
		t.Fatal(err)
	}
	prepared, err := module.PrepareInput(ctx, generation.PrepareInputCommand{
		OwnerID: "owner", SessionID: "session", Capability: generation.TextTo3D,
		// #626: the default quote carries Ultra and 8K extras the human grant consents to.
		OfferingID: "meshy/meshy-7.1/text-to-3d", Input: json.RawMessage(`{"prompt":"a small robot","authorize_extra_credits":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	grants := executiongrant.Service{Grants: repository, Prepared: repository}
	human := executiongrant.Principal{OwnerID: "owner", ActorID: "test-human", Source: executiongrant.HumanBrowser}
	grant, err := grants.Prepare(ctx, executiongrant.PrepareCommand{
		Principal: human, SessionID: "session", OfferingID: string(prepared.OfferingID),
		OfferingRevision: prepared.OfferingRevision, PreparedInputID: string(prepared.ID),
		PreparedInputHash: prepared.InputHash, IdempotencyKey: "one-call-835", OperationID: "one-call-835",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := grants.Decide(ctx, human, grant.RequestID, executiongrant.Approve); err != nil {
		t.Fatal(err)
	}
	accepted, err := module.SubmitPrepared(ctx, generation.SubmitPreparedCommand{
		OwnerID: "owner", SessionID: "session", PreparedInputID: prepared.ID,
		AuthorizationRef: grant.RequestID, OperationID: "one-call-835", IdempotencyKey: "one-call-835",
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 40 {
		if _, err := module.ReconcileOnce(ctx, generation.CoordinatorConfig{WorkerID: "one-call-835", LeaseFor: time.Minute, BatchSize: 1}); err != nil {
			t.Fatal(err)
		}
		clock.Advance(time.Minute)
		task, err := module.Get(ctx, "owner", accepted.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if task.State.Terminal() {
			if task.State != generation.TaskSucceeded {
				t.Fatalf("task = %s failure %+v", task.State, task.Failure)
			}
			if bodies := upstream.createBodies(); len(bodies) != 1 || bodies[0]["mode"] != nil {
				t.Fatalf("creates = %#v, want one without mode", bodies)
			}
			return
		}
	}
	t.Fatal("task did not finish")
}
