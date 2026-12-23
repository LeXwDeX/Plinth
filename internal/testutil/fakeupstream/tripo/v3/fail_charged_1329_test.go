package tripov3

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #1329: under the -charged scenarios a failed task reports its price as
// consumed, by header and by key prefix; under the plain ones it reports 0, and
// the convert scenario leaves the task it converts alone.
func TestFailedTaskReportsAChargeOnlyWhenAskedTo(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{AccountConcurrencyLimit: -1})
	const generate, convert = "/generation/text-to-model", "/models/convert"
	base := f.create(generate, generationBody(generate, modelH31, map[string]any{"prompt": "a chair"}), key)
	f.finish(base, key)
	for _, test := range []struct {
		scenario, path string
		charged        bool
	}{
		{"task-failed-charged", generate, true},
		{"task-failed", generate, false},
		{"task-failed-charged", convert, true},
		{"convert-task-failed-charged", convert, true},
		{"convert-task-failed", convert, false},
	} {
		body := generationBody(generate, modelH31, map[string]any{"prompt": "a chair"})
		if test.path == convert {
			body = map[string]any{"input": base, "format": "GLTF"}
		}
		apiKey := "fake-" + test.scenario + "-1329"
		for name, id := range map[string]string{
			"header": f.create(test.path, body, key, fakeupstream.ScenarioHeader, test.scenario),
			"key":    f.create(test.path, body, apiKey),
		} {
			owner := key
			if name == "key" {
				owner = apiKey
			}
			seen, poll := f.finish(id, owner)
			data := field(t, poll, "data").(map[string]any)
			credits, _ := data["credits_consumed"].(float64)
			if seen[len(seen)-1] != statusFailed || data["error_code"] != float64(1001) || (credits > 0) != test.charged {
				t.Errorf("%s %s by %s: %v code %v credits %v, want charged %v", test.scenario, test.path, name, seen, data["error_code"], data["credits_consumed"], test.charged)
			}
		}
	}
	paid := f.create(generate, generationBody(generate, modelH31, map[string]any{"prompt": "a chair"}), key, fakeupstream.ScenarioHeader, "convert-task-failed-charged")
	if seen, _ := f.finish(paid, key); seen[len(seen)-1] != statusSuccess {
		t.Errorf("the generation itself ended %v", seen)
	}
}
