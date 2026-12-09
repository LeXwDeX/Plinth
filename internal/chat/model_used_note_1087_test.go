package chat

import "testing"

// #1087: the closing model line is written by finalizers that can run again
// (the stop finalizer after a failed write, the background finalizer on retry
// and after a restart). It must end up in the reply once.
func TestTheModelLineIsPlacedOnceWhateverTheFinalizerRepeats1087(t *testing.T) {
	const note = "本次使用的模型：模型甲（你的明确选择或已批准的计划）。"
	for name, test := range map[string]struct{ content, want string }{
		"an empty reply becomes the line": {"", note},
		"text gets a paragraph":           {"画好了。", "画好了。\n\n" + note},
		"the line already there stays":    {"画好了。\n\n" + note, "画好了。\n\n" + note},
		"the line alone stays":            {note, note},
	} {
		if got := withModelUsedNote(test.content, note); got != test.want {
			t.Fatalf("%s: got %q, want %q", name, got, test.want)
		}
	}
	if got := withModelUsedNote("画好了。", ""); got != "画好了。" {
		t.Fatalf("no line, no change: %q", got)
	}
	for name, test := range map[string]struct{ content, want string }{
		"the line at the end comes off": {"画好了。\n\n" + note, "画好了。"},
		"the line alone comes off":      {note, ""},
		"text without it is unchanged":  {"画好了。", "画好了。"},
	} {
		if got := withoutModelUsedNote(test.content, note); got != test.want {
			t.Fatalf("%s: got %q, want %q", name, got, test.want)
		}
	}
}
