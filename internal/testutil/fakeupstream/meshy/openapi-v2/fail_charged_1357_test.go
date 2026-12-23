package meshyopenapiv2

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

// #1357: under task-failed-charged, by header or by key, a FAILED task keeps
// its price in consumed_credits; under the plain failures it reports 0. The
// price is shown while the task still runs in either case.
func TestFailedTaskKeepsItsPriceOnlyWhenAskedTo(t *testing.T) {
	f := newFixture(t)
	chargedKey := fakeupstream.KeyPrefix + core.ScenarioTaskFailedCharged + "-1357"
	for name, test := range map[string]struct {
		key     string
		headers []string
		kind    string
		credits float64
	}{
		"header":          {key, []string{fakeupstream.ScenarioHeader, core.ScenarioTaskFailedCharged}, "server_error", 30},
		"key":             {chargedKey, nil, "server_error", 30},
		"selected error":  {chargedKey, []string{core.TaskErrorHeader, "timeout"}, "timeout", 30},
		"plain failure":   {key, []string{core.TaskErrorHeader, "server_error"}, "server_error", 0},
		"shared scenario": {key, []string{fakeupstream.ScenarioHeader, "task-failed"}, "invalid_input", 0},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, created := f.Do("POST", Prefix+"/text-to-3d", test.key, oneCall(nil), test.headers...)
			id, _ := created["id"].(string)
			if created["consumed_credits"] != 30.0 {
				t.Fatalf("create = %v", created)
			}
			for range 8 {
				_, _, body := f.Do("GET", Prefix+"/tasks/"+id, test.key, nil)
				if body["status"] != core.StatusFailed {
					if body["consumed_credits"] != 30.0 {
						t.Fatalf("%v shows %v", body["status"], body["consumed_credits"])
					}
					continue
				}
				failure, _ := body["task_error"].(map[string]any)
				if body["consumed_credits"] != test.credits || failure["type"] != test.kind {
					t.Fatalf("consumed_credits = %v task_error = %v", body["consumed_credits"], failure)
				}
				return
			}
			t.Fatal("the task never failed")
		})
	}
}
