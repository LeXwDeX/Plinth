package tripo_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/tripo"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
	tripov3 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/tripo/v3"
)

// The retention fields of the Tripo task object (#836). The official task
// lifecycle page (read 2026-12-04): files_expire_at is the deadline in ISO 8601
// UTC and the one to rely on; once it has passed files_expired is true and the
// output field is omitted, while the task still answers 200 with its status.
//
// The tasks are the Tripo v3 fake's: the files-retention, files-expired and
// files-gone scenarios (register entries tripo-v3/files-retention-fields,
// tripo-v3/files-expired, tripo-v3/files-gone) answer the task objects, and the
// adapter reads them through the fake's server (#847, #875). A value the fake
// never produces (a deadline nobody can read, a flag of another JSON type) is a
// change laid over the fake's own task object by retentionFake.change, so the
// rest of the object stays the fake's.

const retentionKey = "tripo-key"

// retentionFake is a Tripo v3 fake with an adapter reading it. Its transport
// can change fields of the task objects the fake answers and counts the
// requests the adapter sends.
type retentionFake struct {
	t       *testing.T
	fixture *testkit.Fixture
	adapter *tripo.Adapter

	mu      sync.Mutex
	changes map[string]any // data fields to set (nil removes the field)
	posts   map[string]int
}

func newRetentionFake(t *testing.T, config fakeupstream.Config) *retentionFake {
	t.Helper()
	f := &retentionFake{t: t, fixture: testkit.New(t, config, tripov3.Version()), posts: map[string]int{}}
	errorMapping, statusMapping := declaredTripoMappings(t)
	adapter, err := tripo.New(tripo.Config{
		BaseURL: f.fixture.Server.URL + tripov3.Prefix, APIKey: retentionKey,
		HTTPClient: &http.Client{Transport: f}, AllowHTTPAssets: true,
		ErrorMapping: errorMapping, StatusMapping: statusMapping,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.adapter = adapter
	return f
}

func (f *retentionFake) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.Method == http.MethodPost {
		f.mu.Lock()
		f.posts[strings.TrimPrefix(request.URL.Path, tripov3.Prefix)]++
		f.mu.Unlock()
	}
	response, err := http.DefaultTransport.RoundTrip(request)
	f.mu.Lock()
	changes := f.changes
	f.mu.Unlock()
	if err != nil || len(changes) == 0 || request.Method != http.MethodGet || !strings.Contains(request.URL.Path, "/tasks/") {
		return response, err
	}
	raw, readErr := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	var envelope map[string]any
	if json.Unmarshal(raw, &envelope) == nil {
		if data, _ := envelope["data"].(map[string]any); data != nil {
			for name, value := range changes {
				if value == nil {
					delete(data, name)
				} else {
					data[name] = value
				}
			}
			raw, _ = json.Marshal(envelope)
		}
	}
	response.Body = io.NopCloser(strings.NewReader(string(raw)))
	response.ContentLength = int64(len(raw))
	response.Header.Del("Content-Length")
	return response, nil
}

// change makes the adapter see these fields on every task object (nil removes one).
func (f *retentionFake) change(changes map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes = changes
}

func (f *retentionFake) posted(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.posts[path]
}

// createTask creates a v3.1 text-to-model task on the fake under a scenario ("" for none)
// and reads it to its finish; the id is the one the adapter observes.
func (f *retentionFake) createTask(scenario string) string {
	f.t.Helper()
	var headers []string
	if scenario != "" {
		headers = []string{fakeupstream.ScenarioHeader, scenario}
	}
	status, _, created := f.fixture.Do(http.MethodPost, tripov3.Prefix+"/generation/text-to-model", retentionKey,
		map[string]any{"model": "v3.1-20260211", "prompt": "a robot"}, headers...)
	data, _ := created["data"].(map[string]any)
	id, _ := data["task_id"].(string)
	if status != http.StatusOK || id == "" {
		f.t.Fatalf("create on the fake = %d %v", status, created)
	}
	for range 8 {
		_, _, polled := f.fixture.Do(http.MethodGet, tripov3.Prefix+"/tasks/"+id, retentionKey, nil, headers...)
		if data, _ := polled["data"].(map[string]any); data["status"] == "success" {
			return id
		}
	}
	f.t.Fatalf("task %s never finished on the fake", id)
	return ""
}

// observe reads the task through the adapter.
func (f *retentionFake) observe(offering generation.Offering, input json.RawMessage, id string) generation.Observation {
	f.t.Helper()
	observed, err := f.adapter.Observe(context.Background(), generation.ObserveRequest{
		TaskID: "task", AttemptID: "attempt", Offering: offering, Input: input,
		Job: generation.UpstreamJob{ProviderID: "tripo", RemoteID: id},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return observed
}

// observeRetention creates a text-to-3D task under the scenario, lays the
// changes over its task object and observes it.
func observeRetention(t *testing.T, scenario string, changes map[string]any) (generation.Observation, *retentionFake) {
	t.Helper()
	f := newRetentionFake(t, fakeupstream.Config{})
	id := f.createTask(scenario)
	f.change(changes)
	return f.observe(tripoOffering(generation.TextTo3D), nil, id), f
}

func TestFilesExpireAtIsKeptOnEveryClaim(t *testing.T) {
	now := time.Date(2030, time.March, 3, 10, 30, 0, 0, time.UTC)
	f := newRetentionFake(t, fakeupstream.Config{Now: func() time.Time { return now }})
	id := f.createTask("files-retention")
	observed := f.observe(tripoOffering(generation.TextTo3D), nil, id)
	if observed.Phase != generation.UpstreamCompleted || observed.ResultExpired || len(observed.Artifacts) < 1 {
		t.Fatalf("observation = %#v", observed)
	}
	// The fake's deadline is the creation date plus 8 days at 00:00:00Z on its own clock.
	want := time.Date(2030, time.March, 11, 0, 0, 0, 0, time.UTC)
	for _, claim := range observed.Artifacts {
		if claim.ExpiresAt == nil || !claim.ExpiresAt.Equal(want) {
			t.Fatalf("claim %s expires at %v, want the upstream's files_expire_at %s", claim.ID, claim.ExpiresAt, want)
		}
	}
}

func TestFilesExpiredIsReportedWithoutClaims(t *testing.T) {
	observed, _ := observeRetention(t, "files-gone", nil)
	if observed.Phase != generation.UpstreamCompleted || !observed.ResultExpired {
		t.Fatalf("an expired task must be a completed job whose result is gone: %#v", observed)
	}
	if len(observed.Artifacts) != 0 || observed.Failure != nil {
		t.Fatalf("artifacts %v, failure %v: the kernel decides the terminal reason", observed.Artifacts, observed.Failure)
	}
}

// An unreadable deadline is dropped, not guessed: the Plinth window stays in force.
func TestUnreadableFilesExpireAtIsIgnored(t *testing.T) {
	observed, _ := observeRetention(t, "files-retention", map[string]any{"files_expire_at": "next tuesday"})
	if observed.ResultExpired || len(observed.Artifacts) == 0 {
		t.Fatalf("observation = %#v", observed)
	}
	for _, claim := range observed.Artifacts {
		if claim.ExpiresAt != nil {
			t.Fatalf("claim %s got a deadline from an unreadable value: %v", claim.ID, claim.ExpiresAt)
		}
	}
}

// A task object without the fields (an older response) behaves as before: the
// fake's default poll carries neither.
func TestTaskWithoutRetentionFieldsIsUnchanged(t *testing.T) {
	observed, _ := observeRetention(t, "", nil)
	if observed.Phase != generation.UpstreamCompleted || observed.ResultExpired || len(observed.Artifacts) == 0 {
		t.Fatalf("observation = %#v", observed)
	}
	for _, claim := range observed.Artifacts {
		if claim.ExpiresAt != nil {
			t.Fatalf("claim %s has a deadline nobody reported: %v", claim.ID, claim.ExpiresAt)
		}
	}
}

// A deadline of another JSON type is dropped like an unreadable one; it must
// not fail decoding of the whole task object.
func TestNonStringFilesExpireAtIsIgnored(t *testing.T) {
	observed, _ := observeRetention(t, "files-retention", map[string]any{"files_expire_at": 1765497600})
	if observed.ResultExpired || len(observed.Artifacts) == 0 {
		t.Fatalf("observation = %#v", observed)
	}
	for _, claim := range observed.Artifacts {
		if claim.ExpiresAt != nil {
			t.Fatalf("claim %s got a deadline from a non-string value: %v", claim.ID, claim.ExpiresAt)
		}
	}
}

// An Offering that converts its result before completing reports an expired
// base as it is, and starts no conversion of files that are gone.
func TestExpiredBaseStartsNoConversion(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := c.Get("tripo/tripo-v3.1-full/text-to-3d")
	if !ok {
		t.Fatal("missing full-format offering")
	}
	f := newRetentionFake(t, fakeupstream.Config{})
	base := f.createTask("files-gone")
	observed := f.observe(offering, fullTextFrozenInput(t, c), base)
	if observed.Phase != generation.UpstreamCompleted || !observed.ResultExpired || len(observed.Artifacts) != 0 {
		t.Fatalf("observation = %#v", observed)
	}
	if n := f.posted("/models/convert"); n != 0 {
		t.Fatalf("%d conversions started for an expired base", n)
	}
}
