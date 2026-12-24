package meshyopenapiv2

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/meshy/core"
)

// #1360: under task-timeout-unreported, by header or by key, a task ends FAILED
// with a timeout and consumed_credits null.
func TestTimedOutTaskReportsNoCreditsOnlyWhenAskedTo(t *testing.T) {
	f := newFixture(t)
	for name, test := range map[string]struct {
		key     string
		headers []string
	}{
		"header": {key, []string{fakeupstream.ScenarioHeader, core.ScenarioTaskTimeoutUnreported}},
		"key":    {fakeupstream.KeyPrefix + core.ScenarioTaskTimeoutUnreported + "-1360", nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, created := f.Do("POST", Prefix+"/text-to-3d", test.key, oneCall(nil), test.headers...)
			id, _ := created["id"].(string)
			for range 8 {
				_, _, body := f.Do("GET", Prefix+"/tasks/"+id, test.key, nil)
				if body["status"] != core.StatusFailed {
					continue
				}
				credits, present := body["consumed_credits"]
				failure, _ := body["task_error"].(map[string]any)
				if !present || credits != nil || failure["type"] != "timeout" {
					t.Fatalf("consumed_credits = %v (present %v) task_error = %v", credits, present, failure)
				}
				return
			}
			t.Fatal("the task never failed")
		})
	}
}
