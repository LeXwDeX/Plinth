package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1309: a Task the system retried by itself says which attempt it is on and
// why the last one failed, in Schema copy only: nothing the upstream wrote and
// no internal field reaches the response or the public event.
func TestTaskResponseCarriesTheSystemRetry(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{generation: &generation.Module{}, application: application, texts: texts,
		taskEventWhitelist: map[string]map[string]struct{}{
			"attempt.retry_scheduled": {"class": {}, "retryable": {}, "ambiguous": {}, "detail": {}}}}
	failure := func(class generation.FailureClass) *generation.Failure {
		return &generation.Failure{Class: class, SafeDetail: "Tripo 任务状态为 failed", UpstreamStatus: 200, UpstreamCode: "1001",
			UpstreamExcerpt: "code=1001 message=PRIVATE upstream words", SystemRetry: generation.SystemRetryFailedJob}
	}
	for _, test := range []struct {
		name, locale string
		retry        *generation.SystemRetry
		want         string
	}{
		{"accepted job failed", "", &generation.SystemRetry{Attempt: 2, LastFailure: failure(generation.FailureUpstreamUnavailable)},
			`{"attempt":2,"detail":"第 2 次尝试（系统自动重试）。上一次失败：供应商（模型服务）出错或暂时不可用"}`},
		{"in English", "en", &generation.SystemRetry{Attempt: 2, LastFailure: failure(generation.FailureUpstreamUnavailable)},
			`{"attempt":2,"detail":"Attempt 2 (retried automatically). The previous attempt failed: the provider (model service) failed or was temporarily unavailable"}`},
		{"never sent", "", &generation.SystemRetry{Attempt: 3, LastFailure: failure(generation.FailureTransport)},
			`{"attempt":3,"detail":"第 3 次尝试（系统自动重试）。上一次失败：无法连接上游服务"}`},
		{"no retry", "", nil, ""},
	} {
		for _, state := range []generation.TaskState{generation.TaskQueued, generation.TaskRunning, generation.TaskSucceeded, generation.TaskFailed} {
			encoded, err := json.Marshal(s.newTaskResponse(test.locale, generation.Task{ID: "task", State: state, SystemRetry: test.retry}))
			if err != nil {
				t.Fatal(err)
			}
			var response struct {
				RetryNotice json.RawMessage `json:"retry_notice"`
			}
			if err := json.Unmarshal(encoded, &response); err != nil {
				t.Fatal(err)
			}
			if string(response.RetryNotice) != test.want {
				t.Fatalf("%s %s: retry_notice = %s, want %s", test.name, state, response.RetryNotice, test.want)
			}
			for _, private := range []string{"PRIVATE", "1001", "system_retry", "Tripo 任务状态"} {
				if strings.Contains(string(encoded), private) {
					t.Fatalf("%s: the response leaks %q: %s", test.name, private, encoded)
				}
			}
		}
	}

	data, err := json.Marshal(failure(generation.FailureUpstreamUnavailable))
	if err != nil {
		t.Fatal(err)
	}
	events := s.publicEvents("", []generation.Event{{TaskID: "task", Type: "attempt.retry_scheduled", Data: data}})
	if len(events) != 1 {
		t.Fatalf("events = %v", events)
	}
	for _, private := range []string{"PRIVATE", "1001", "system_retry", "failed_job", "Tripo 任务状态"} {
		if strings.Contains(string(events[0].Data), private) {
			t.Fatalf("the public event leaks %q: %s", private, events[0].Data)
		}
	}
}
