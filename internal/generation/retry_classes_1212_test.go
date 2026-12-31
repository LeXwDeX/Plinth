package generation_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/matting"
	"github.com/LeXwDeX/Plinth/internal/providers/meshy"
	"github.com/LeXwDeX/Plinth/internal/providers/tripo"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	mattingapiv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/matting/api-v1"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
	meshyv2 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/openapi-v2"
	tripov3 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/tripo/v3"
)

// lateProvider lets a test build the adapter after the harness, whose input
// store the adapter reads.
type lateProvider struct{ generation.ProviderPort }

// retryUpstream is one provider fake behind a connection the test can break:
// refuse is how many creates find no connection, and answer, when set, may
// answer a request in place of the fake.
type retryUpstream struct {
	next    http.RoundTripper
	create  string
	refuse  atomic.Int32
	refused atomic.Int32
	creates atomic.Int32
	header  func(create int32, request *http.Request)
	answer  func(w http.ResponseWriter, r *http.Request) bool
}

func (u *retryUpstream) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.Method == http.MethodPost && strings.HasSuffix(request.URL.Path, u.create) {
		if u.refuse.Add(-1) >= 0 {
			u.refused.Add(1)
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
		}
		count := u.creates.Add(1)
		if u.header != nil {
			request = request.Clone(request.Context())
			u.header(count, request)
		}
	}
	return u.next.RoundTrip(request)
}

func newRetryUpstream(t *testing.T, version fakeupstream.Version, create string) (*retryUpstream, string) {
	t.Helper()
	fake, err := fakeupstream.New(fakeupstream.Config{}, version)
	if err != nil {
		t.Fatal(err)
	}
	upstream := &retryUpstream{create: create}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if upstream.answer != nil && upstream.answer(w, r) {
			return
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	upstream.next = server.Client().Transport
	return upstream, server.URL + version.Prefix
}

func defaultConnection(t *testing.T, adapterKey string) catalog.ProviderConnectionSchema {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, connection := range product.Application().Runtime.ProviderConnections {
		if connection.AdapterKey == adapterKey {
			return connection
		}
	}
	t.Fatalf("connection %s is missing", adapterKey)
	return catalog.ProviderConnectionSchema{}
}

func (h *harness) submitRetryTask(t *testing.T, capability generation.Capability, offering generation.OfferingID, input string) generation.TaskID {
	t.Helper()
	accepted, err := h.submitApproved(t, context.Background(), generation.SubmitCommand{
		OwnerID: "owner-a", Capability: capability, OfferingID: offering, Input: json.RawMessage(input),
	})
	if err != nil {
		t.Fatal(err)
	}
	return accepted.TaskID
}

func (h *harness) uploadPicture(t *testing.T) string {
	t.Helper()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 512, 512))); err != nil {
		t.Fatal(err)
	}
	asset, err := h.inputs.Upload(context.Background(), "owner-a", &picture, "image/png", 1<<24)
	if err != nil {
		t.Fatal(err)
	}
	return string(asset.ID)
}

func mattingTask(t *testing.T, key string) (*harness, *retryUpstream, generation.TaskID) {
	t.Helper()
	upstream, baseURL := newRetryUpstream(t, mattingapiv1.Version(), "/jobs")
	port := &lateProvider{}
	h := newHarness(t, port, nil)
	adapter, err := matting.New(matting.Config{
		BaseURL: strings.TrimSuffix(baseURL, "/api/v1"), APIKey: key, HTTPClient: &http.Client{Transport: upstream},
		InputAssets: h.inputs, ErrorMapping: defaultConnection(t, "matting.v1").ErrorMapping,
	})
	if err != nil {
		t.Fatal(err)
	}
	port.ProviderPort = adapter
	id := h.submitRetryTask(t, generation.BackgroundRemove, "matting/default/background-removal",
		`{"source_assets":["`+h.uploadPicture(t)+`"]}`)
	return h, upstream, id
}

// #1213: a matting create that found no connection was never sent, so the same
// Task sends it again; the service ends with one batch.
func TestMattingCreateThatWasNeverSentIsResentInTheSameTask(t *testing.T) {
	t.Parallel()
	h, upstream, id := mattingTask(t, "matting-key")
	upstream.refuse.Store(2)
	task := h.runUntilTerminal(t, "owner-a", id)
	events := h.eventsOf(t, id)
	if task.State != generation.TaskSucceeded {
		t.Fatalf("state = %s failure = %+v events = %v", task.State, task.Failure, eventTypes(events))
	}
	if upstream.creates.Load() != 1 || countEvents(events, "attempt.started") != 3 ||
		countEvents(events, "attempt.retry_scheduled") != 2 {
		t.Fatalf("creates = %d events = %v", upstream.creates.Load(), eventTypes(events))
	}
}

// #1213: the retries are bounded, and the last failure says the service could
// not be reached and stays the person's to retry in one step.
func TestMattingUnreachableServiceEndsAfterTheDeclaredAttempts(t *testing.T) {
	t.Parallel()
	h, upstream, id := mattingTask(t, "matting-key")
	upstream.refuse.Store(1000)
	task := h.runUntilTerminal(t, "owner-a", id)
	if task.State != generation.TaskFailed || task.Failure == nil ||
		task.Failure.Class != generation.FailureTransport || !generation.UserRetryable(task.Failure) {
		t.Fatalf("state = %s failure = %+v", task.State, task.Failure)
	}
	if got := upstream.refused.Load(); got != 4 {
		t.Fatalf("dials = %d, want the 4 declared attempts", got)
	}
}

// #1213: the service has no idempotency key, and every accepted create is a new
// batch on its queue and GPU. A 5xx, a dropped connection and a lost response
// cannot prove the batch does not exist, so the create is not sent again.
func TestMattingCreateWithUnknownOutcomeIsNotResent(t *testing.T) {
	t.Parallel()
	for _, scenario := range []fakeupstream.Scenario{
		fakeupstream.ScenarioServerError, fakeupstream.ScenarioLostResponse, fakeupstream.ScenarioAcceptedServerError,
	} {
		t.Run(string(scenario), func(t *testing.T) {
			h, upstream, id := mattingTask(t, fakeupstream.KeyPrefix+string(scenario))
			task := h.runUntilTerminal(t, "owner-a", id)
			if task.State != generation.TaskFailed || task.Failure == nil ||
				task.Failure.Class != generation.FailureSubmissionUnknown || !task.Failure.Ambiguous {
				t.Fatalf("state = %s failure = %+v", task.State, task.Failure)
			}
			if got := upstream.creates.Load(); got != 1 {
				t.Fatalf("creates = %d, want 1", got)
			}
		})
	}
}

// #1212: Meshy refunds a task that ended with task_error.type timeout and says
// to create it again: a generation that declares the class does so once.
func TestMeshyTaskTimeoutIsResentOnce(t *testing.T) {
	t.Parallel()
	h, upstream := meshyHarness(t, "/text-to-3d", func(create int32, request *http.Request) {
		if create == 1 {
			request.Header.Set(core.TaskErrorHeader, "timeout")
		}
	})
	id := h.submitRetryTask(t, generation.TextTo3D, "meshy/meshy-7.5/text-to-3d", `{"prompt":"a fox"}`)
	for range 12 {
		h.reconcile(t)
	}
	events := h.eventsOf(t, id)
	if upstream.creates.Load() != 2 || countEvents(events, "attempt.retry_scheduled") != 1 {
		t.Fatalf("creates = %d events = %v", upstream.creates.Load(), eventTypes(events))
	}
}

// meshyHarness runs the real Meshy Adapter against the fake; create is the
// route whose task creations are counted, and header sees each of them.
func meshyHarness(t *testing.T, create string, header func(int32, *http.Request)) (*harness, *retryUpstream) {
	t.Helper()
	upstream, baseURL := newRetryUpstream(t, meshyv2.Version(), create)
	upstream.header = header
	port := &lateProvider{}
	h := newHarness(t, port, nil)
	connection := defaultConnection(t, "meshy.v2")
	adapter, err := meshy.New(meshy.Config{
		BaseURL: strings.TrimSuffix(baseURL, "/openapi/v2"), APIKey: "meshy-key", HTTPClient: &http.Client{Transport: upstream},
		InputAssets: h.inputs, ErrorMapping: connection.ErrorMapping, StatusMapping: connection.StatusMapping, AllowHTTPAssets: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	port.ProviderPort = inlineModels{adapter}
	return h, upstream
}

// inlineModels delivers the model files of a finished job as this package's
// valid local fixtures and leaves its pictures out: a processing step only
// needs the job of its source, not the fake's download host. The harness itself
// adds a file the Offering requires a fidelity of (a rig's skeleton).
type inlineModels struct{ generation.ProviderPort }

func (p inlineModels) Observe(ctx context.Context, request generation.ObserveRequest) (generation.Observation, error) {
	observation, err := p.ProviderPort.Observe(ctx, request)
	var models []generation.ArtifactClaim
	for _, claim := range observation.Artifacts {
		faithful := slices.ContainsFunc(request.Offering.Outputs, func(output generation.AssetRequirement) bool {
			return output.Variant == claim.Variant && output.Fidelity != ""
		})
		if err != nil || faithful || strings.HasPrefix(claim.MediaType, "image/") {
			continue
		}
		claim.Locator = ""
		claim.Inline, claim.MediaType, err = fixtureModelPayload(claim.Variant, claim.MediaType)
		models = append(models, claim)
	}
	observation.Artifacts = models
	return observation, err
}

func tripoTask(t *testing.T, create string, capability generation.Capability, offering generation.OfferingID,
	input func(*harness) string, prepare func(*retryUpstream)) (*harness, *retryUpstream, generation.TaskID) {
	t.Helper()
	upstream, baseURL := newRetryUpstream(t, tripov3.Version(), create)
	prepare(upstream)
	port := &lateProvider{}
	h := newHarness(t, port, nil)
	connection := defaultConnection(t, "tripo.v3")
	adapter, err := tripo.New(tripo.Config{
		BaseURL: baseURL, APIKey: "tripo-key", HTTPClient: &http.Client{Transport: upstream}, InputAssets: h.inputs,
		ErrorMapping: connection.ErrorMapping, StatusMapping: connection.StatusMapping, AllowHTTPAssets: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	port.ProviderPort = adapter
	return h, upstream, h.submitRetryTask(t, capability, offering, input(h))
}

// #1212: a paid create that found no connection was not accepted, so it is sent
// again; the upstream sees one create.
func TestTripoCreateThatWasNeverSentIsResent(t *testing.T) {
	t.Parallel()
	h, upstream, id := tripoTask(t, "/generation/text-to-model", generation.TextTo3D, "tripo/tripo-v3.1-full/text-to-3d",
		func(*harness) string { return `{"prompt":"a chair","authorize_extra_credits":true}` },
		func(u *retryUpstream) { u.refuse.Store(1) })
	for range 4 {
		h.reconcile(t)
	}
	events := h.eventsOf(t, id)
	if upstream.creates.Load() != 1 || countEvents(events, "attempt.retry_scheduled") != 1 {
		t.Fatalf("creates = %d events = %v", upstream.creates.Load(), eventTypes(events))
	}
}

// #1212: Tripo's file upload is free and creates no task, so a 504 on it is
// sent again; the paid create still happens once. A 504 on the create itself
// proves nothing and ends the Task.
func TestTripoUploadTimeoutIsResentAndCreateTimeoutIsNot(t *testing.T) {
	t.Parallel()
	picture := func(h *harness) string {
		return `{"reference_assets":["` + h.uploadPicture(t) + `"],"authorize_extra_credits":true}`
	}
	gatewayTimeout := func(suffix string, times int32) func(*retryUpstream) {
		return func(u *retryUpstream) {
			var left atomic.Int32
			left.Store(times)
			u.answer = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, suffix) || left.Add(-1) < 0 {
					return false
				}
				w.WriteHeader(http.StatusGatewayTimeout)
				return true
			}
		}
	}
	h, upstream, id := tripoTask(t, "/generation/image-to-model", generation.ImageTo3D, "tripo/tripo-v3.1-full/image-to-3d",
		picture, gatewayTimeout("/files", 1))
	for range 4 {
		h.reconcile(t)
	}
	if events := h.eventsOf(t, id); upstream.creates.Load() != 1 || countEvents(events, "attempt.retry_scheduled") != 1 {
		t.Fatalf("upload: creates = %d events = %v", upstream.creates.Load(), eventTypes(events))
	}

	h, upstream, id = tripoTask(t, "/generation/image-to-model", generation.ImageTo3D, "tripo/tripo-v3.1-full/image-to-3d",
		picture, gatewayTimeout("/generation/image-to-model", 1000))
	task := h.runUntilTerminal(t, "owner-a", id)
	if upstream.creates.Load() != 1 || task.Failure == nil || task.Failure.Class != generation.FailureSubmissionUnknown {
		t.Fatalf("create: creates = %d failure = %+v", upstream.creates.Load(), task.Failure)
	}
}
