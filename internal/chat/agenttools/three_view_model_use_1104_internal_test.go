package agenttools

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/threeview"
)

// #1104: a paused continuation never fills Completed, so the model line of a
// pause reads the group's slots: a generated view counts, a view the person
// replaced with an upload or one still running does not.
func TestAPausedThreeViewReportsTheModelOfItsGeneratedViews1104(t *testing.T) {
	generated := threeview.Slot{Key: "front", Status: threeview.Succeeded, TaskID: "task", OutputAssetID: "asset"}
	replaced := generated
	replaced.Replaced = true
	running := threeview.Slot{Key: "left", TaskID: "task-2"}
	for name, test := range map[string]struct {
		slots []threeview.Slot
		want  bool
	}{
		"a generated view":     {[]threeview.Slot{generated, running}, true},
		"only a replaced view": {[]threeview.Slot{replaced, running}, false},
		"nothing finished":     {[]threeview.Slot{running}, false},
		"an empty group":       {nil, false},
	} {
		if got := threeViewGenerated(threeview.Group{Slots: test.slots}); got != test.want {
			t.Fatalf("%s: generated = %v, want %v", name, got, test.want)
		}
	}
}
