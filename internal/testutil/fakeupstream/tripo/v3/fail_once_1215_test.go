package tripov3

import (
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #1215: under task-failed-once the first task of a request ends failed with
// error_code 1001 and the same request sent again succeeds, by header and by
// key prefix; another request still fails first. Under task-failed both fail.
func TestTaskFailedOnceFailsOnlyTheFirstTaskOfARequest(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{AccountConcurrencyLimit: -1})
	run := func(prompt, apiKey string, headers ...string) (string, any) {
		t.Helper()
		id := f.create("/generation/text-to-model", generationBody("/generation/text-to-model", modelH31, map[string]any{"prompt": prompt}), apiKey, headers...)
		seen, body := f.finish(id, apiKey)
		return seen[len(seen)-1], field(t, body, "data").(map[string]any)["error_code"]
	}
	header := []string{fakeupstream.ScenarioHeader, scenarioTaskFailedOnce}
	for _, step := range []struct {
		name, prompt, key string
		headers           []string
		status            string
	}{
		{"first", "a chair", key, header, statusFailed},
		{"again", "a chair", key, header, statusSuccess},
		{"another request", "a table", key, header, statusFailed},
		{"by key", "a lamp", "fake-task-failed-once-1", nil, statusFailed},
		{"by key again", "a lamp", "fake-task-failed-once-1", nil, statusSuccess},
		{"always", "a shelf", key, []string{fakeupstream.ScenarioHeader, string(fakeupstream.ScenarioTaskFailed)}, statusFailed},
		{"always again", "a shelf", key, []string{fakeupstream.ScenarioHeader, string(fakeupstream.ScenarioTaskFailed)}, statusFailed},
	} {
		status, code := run(step.prompt, step.key, step.headers...)
		if status != step.status || (status == statusFailed) != (code == float64(1001)) {
			t.Fatalf("%s: status = %s, error_code = %v, want %s", step.name, status, code, step.status)
		}
	}
}

// #1215: a create the concurrency limit refused made no task, so it does not use
// up the one failure: the same request still fails first once it is admitted.
func TestTaskFailedOnceIgnoresARefusedCreate(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{AccountConcurrencyLimit: 1})
	const path = "/generation/text-to-model"
	header := []string{fakeupstream.ScenarioHeader, scenarioTaskFailedOnce}
	body := generationBody(path, modelH31, map[string]any{"prompt": "a chair"})
	blocking := f.create(path, generationBody(path, modelH31, map[string]any{"prompt": "a table"}), key)
	if status, _, _ := f.do(http.MethodPost, path, key, body, header...); status != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429 while the pool is full", status)
	}
	f.finish(blocking, key)
	for _, want := range []string{statusFailed, statusSuccess} {
		seen, _ := f.finish(f.create(path, body, key, header...), key)
		if got := seen[len(seen)-1]; got != want {
			t.Fatalf("status = %s, want %s", got, want)
		}
	}
}
