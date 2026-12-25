package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/registry"
)

// syncBuffer collects log lines written by the parallel lease workers.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// convertLog counts what the fake answered to the paid requests.
type convertLog struct {
	mu       sync.Mutex
	accepted map[string]int // source task + format → accepted conversions
	refused  int            // 429 code 2000 answers to a conversion
	other    []string
	creates  int
	attempts map[string]int // format → POSTs the Adapter tried
}

// attempt counts one POST of a format and returns its 1-based number.
func (l *convertLog) attempt(format string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.attempts[format]++
	return l.attempts[format]
}

func (l *convertLog) record(path, request string, status int, body string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case strings.HasSuffix(path, "/generation/text-to-model") && status == http.StatusOK:
		l.creates++
	case !strings.HasSuffix(path, "/models/convert"):
	case status == http.StatusOK:
		l.accepted[request]++
	case status == http.StatusTooManyRequests && strings.Contains(body, "2000"):
		l.refused++
	default:
		l.other = append(l.other, fmt.Sprintf("%d %s", status, body))
	}
}

// newConvertHarness runs the real kernel, SQLite and Tripo Adapter against the
// fake. fault picks what happens to the n-th POST of one conversion format:
// "dial" fails before a connection exists, "drop" lets the upstream accept it
// and closes the connection without an answer, "500", "429" and "403" are
// answered without creating a job, and "" passes it on.
func newConvertHarness(t *testing.T, fault func(format string, n int) string) (*acmeHarness, *convertLog) {
	t.Helper()
	fake, err := registry.New(fakeupstream.Config{QueuedPolls: 1, RunningPolls: 2, ArtifactOrigin: "https://" + fakeAssetHost})
	if err != nil {
		t.Fatal(err)
	}
	log := &convertLog{accepted: map[string]int{}, attempts: map[string]int{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fake.ServeHTTP(w, r)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(payload))
		answer := r.Header.Get("X-Test-Fault")
		switch answer {
		case "500", "429", "403":
			status, _ := strconv.Atoi(answer)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, map[string]string{
				"500": `{"code":1000,"message":"Internal server error"}`,
				"429": `{"code":1007,"message":"Rate limit exceeded"}`,
				"403": `{"code":2010,"message":"You don't have enough credit to create this task"}`,
			}[answer])
			return
		}
		recorder := httptest.NewRecorder()
		fake.ServeHTTP(recorder, r)
		log.record(r.URL.Path, string(payload), recorder.Code, recorder.Body.String())
		if answer == "drop" {
			fakeupstream.AbortConnection(w)
			return
		}
		maps.Copy(w.Header(), recorder.Header())
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(recorder.Body.Bytes())
	}))
	t.Cleanup(server.Close)
	fakeURL, _ := url.Parse(server.URL)
	taskCatalog, err := loadCatalogForShape("", upstreamShape{origin: fakeURL})
	if err != nil {
		t.Fatal(err)
	}
	shape := fakeShapeHTTPTransport(fakeURL)
	return newAcmeHarnessWithTransport(t, taskCatalog, map[string]string{
		"tripo_base_url": server.URL + "/tripo/v3",
		"tripo_api_key":  fakeUpstreamKeyPrefix + "test-key",
	}, func(connection string, base http.RoundTripper) http.RoundTripper {
		next := shape(connection, base)
		return fakeShapeTransport(func(r *http.Request) (*http.Response, error) {
			if fault == nil || r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/models/convert") {
				return next.RoundTrip(r)
			}
			payload, _ := io.ReadAll(r.Body)
			var body struct {
				Format string `json:"format"`
			}
			_ = json.Unmarshal(payload, &body)
			r = r.Clone(r.Context())
			r.Body = io.NopCloser(bytes.NewReader(payload))
			kind := fault(body.Format, log.attempt(body.Format))
			if kind == "dial" {
				// A real refused connection: nothing listens on this port.
				r.URL.Host = "127.0.0.1:1"
			}
			r.Header.Set("X-Test-Fault", kind)
			return next.RoundTrip(r)
		})
	}), log
}

// settleConvertTasks reconciles until every task and its formats are settled.
func settleConvertTasks(t *testing.T, harness *acmeHarness, ids []generation.TaskID) []generation.Task {
	t.Helper()
	var tasks []generation.Task
	for range 400 {
		if _, err := harness.module.ReconcileOnce(context.Background(), generation.CoordinatorConfig{
			WorkerID: "convert-1436", LeaseFor: time.Minute, BatchSize: 12,
		}); err != nil {
			t.Fatal(err)
		}
		harness.clock.Advance(3 * time.Second)
		tasks = tasks[:0]
		settled := true
		for _, id := range ids {
			task, err := harness.module.Get(context.Background(), "owner-acme", id)
			if err != nil {
				t.Fatal(err)
			}
			settled = settled && task.State.Terminal() && !generation.ResourcesPending(task.Resources)
			tasks = append(tasks, task)
		}
		if settled {
			break
		}
	}
	return tasks
}

// Twelve full-format tasks run at the same time against the official pool of
// five model-processing jobs (#1436). Their conversions queue locally through the
// generation-h pool the Offering declares (ten by default), so the upstream
// refuses some with 429 code 2000. A refusal is not a submission: every task
// waits and succeeds, and no conversion is accepted twice. With the local limit
// at five the upstream never refuses one, because a slot stays held while its
// conversion still runs.
func TestTripoConcurrentTasksSurviveAFullConversionPool1436(t *testing.T) {
	const tasks = 12
	for _, tc := range []struct {
		limit   string
		refused bool
	}{{limit: "10", refused: true}, {limit: "5", refused: false}} {
		t.Run("local limit "+tc.limit, func(t *testing.T) {
			t.Setenv("TRIPO_POOL_GENERATION_H_CONCURRENCY", tc.limit)
			harness, log := newConvertHarness(t, nil)
			ids := make([]generation.TaskID, 0, tasks)
			for index := range tasks {
				ids = append(ids, submitStep(t, harness, generation.TextTo3D, "tripo/tripo-v3.1-full/text-to-3d",
					`{"prompt":"a brass robot","authorize_extra_credits":true}`,
					fmt.Sprintf("full-pool-1436-%d", index), nil).TaskID)
			}
			for _, task := range settleConvertTasks(t, harness, ids) {
				if task.State != generation.TaskSucceeded || generation.ResourcesPending(task.Resources) {
					t.Errorf("task %s = %s, failure %+v, resources %+v", task.ID, task.State, task.Failure, task.Resources)
				}
			}
			log.mu.Lock()
			defer log.mu.Unlock()
			if (log.refused > 0) != tc.refused {
				t.Fatalf("the upstream refused %d conversions, want any: %v", log.refused, tc.refused)
			}
			if len(log.other) != 0 {
				t.Fatalf("unexpected conversion answers: %v", log.other)
			}
			if log.creates != tasks || len(log.accepted) != tasks*6 {
				t.Fatalf("creates = %d, accepted conversions = %d; want %d and %d", log.creates, len(log.accepted), tasks, tasks*6)
			}
			for request, count := range log.accepted {
				if count != 1 {
					t.Fatalf("a conversion was accepted %d times: %s", count, request)
				}
			}
		})
	}
}

// Each way a conversion POST can fail (#1436). What provably never reached the
// upstream, or was refused, waits and is sent again; what may have been accepted
// ends the task without a second POST. Every case leaves a log line that says why.
func TestTripoConvertSubmissionFailures1436(t *testing.T) {
	const prompt = "a brass robot"
	for _, tc := range []struct {
		name, format, fault string
		posts, accepted     int
		state               generation.TaskState
		ambiguous           bool
		wantLog             []string
	}{
		{name: "refused connection", format: "GLTF", fault: "dial", posts: 2, accepted: 1, state: generation.TaskSucceeded,
			wantLog: []string{"level=WARN", "outcome=not_sent", "class=transport", "upstream_status=0", "cause=dial"}},
		{name: "refused connection after success", format: "FBX", fault: "dial", posts: 2, accepted: 1, state: generation.TaskSucceeded,
			wantLog: []string{"level=WARN", "outcome=not_sent", "cause=dial"}},
		{name: "request rate limit", format: "GLTF", fault: "429", posts: 2, accepted: 1, state: generation.TaskSucceeded,
			wantLog: []string{"level=INFO", "outcome=rate_limited", "upstream_status=429", "upstream_code=1007"}},
		{name: "answer lost after acceptance", format: "GLTF", fault: "drop", posts: 1, accepted: 1, state: generation.TaskFailed, ambiguous: true,
			wantLog: []string{"level=WARN", "outcome=unknown", "class=transport", "upstream_status=0", "cause=eof"}},
		{name: "server error", format: "GLTF", fault: "500", posts: 1, state: generation.TaskFailed, ambiguous: true,
			wantLog: []string{"level=WARN", "outcome=unknown", "class=submission_unknown", "upstream_status=500", "upstream_code=1000"}},
		{name: "no credit", format: "GLTF", fault: "403", posts: 1, state: generation.TaskFailed,
			wantLog: []string{"level=WARN", "outcome=refused", "upstream_status=403", "upstream_code=2010"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logged syncBuffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			harness, log := newConvertHarness(t, func(format string, n int) string {
				if format == tc.format && n == 1 {
					return tc.fault
				}
				return ""
			})
			id := submitStep(t, harness, generation.TextTo3D, "tripo/tripo-v3.1-full/text-to-3d",
				`{"prompt":"`+prompt+`","authorize_extra_credits":true,"output_formats":["GLTF","FBX"]}`,
				"convert-1436", map[string]string{"output_formats": "the game set: GLB and FBX"}).TaskID
			task := settleConvertTasks(t, harness, []generation.TaskID{id})[0]
			if task.State != tc.state || generation.ResourcesPending(task.Resources) {
				t.Fatalf("task = %s, failure %+v, resources %+v", task.State, task.Failure, task.Resources)
			}
			if task.State == generation.TaskFailed && task.Failure.Ambiguous != tc.ambiguous {
				t.Fatalf("failure = %+v, want ambiguous %v", task.Failure, tc.ambiguous)
			}
			log.mu.Lock()
			defer log.mu.Unlock()
			accepted := 0
			for request, count := range log.accepted {
				if strings.Contains(request, `"format":"`+tc.format+`"`) {
					accepted += count
				}
			}
			if log.attempts[tc.format] != tc.posts || accepted != tc.accepted || log.creates != 1 {
				t.Fatalf("%s: %d POSTs, %d accepted, %d creates; want %d, %d and 1", tc.format, log.attempts[tc.format], accepted, log.creates, tc.posts, tc.accepted)
			}
			var line string
			for _, candidate := range strings.Split(logged.String(), "\n") {
				if strings.Contains(candidate, "event=tripo.convert_submit_failed") {
					line = candidate
				}
			}
			for _, want := range append(tc.wantLog, "task_id="+string(id), "format="+tc.format) {
				if !strings.Contains(line, want) {
					t.Errorf("log line misses %q: %s", want, line)
				}
			}
			for _, private := range []string{prompt, "http://", "https://", fakeUpstreamKeyPrefix} {
				if strings.Contains(line, private) {
					t.Errorf("log line holds %q: %s", private, line)
				}
			}
		})
	}
}
