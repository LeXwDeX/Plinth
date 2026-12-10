package modelimport

import (
	"strings"
	"testing"
)

// The header length limit bounds the search for "end_header" (#1128): a limit
// that was only compared after the whole file had been searched did not bound
// the work at all.
func TestPLYHeaderEndWithinDoesNotLookPastTheWindow(t *testing.T) {
	head := "ply\nformat ascii 1.0\n"
	raw := []byte(head + strings.Repeat("comment x\n", 100) + "end_header\nrest\n")
	line, data := plyHeaderEnd(raw)
	if line < 0 {
		t.Fatal("fixture has no header end")
	}
	// A window ending before the line starts never sees it, though the full
	// search finds it.
	if got, _ := plyHeaderEndWithin(raw, line); got != -1 {
		t.Fatalf("window cut before the line: found at %d", got)
	}
	// A window that holds the line and its break finds the same offsets.
	if gotLine, gotData := plyHeaderEndWithin(raw, data); gotLine != line || gotData != data {
		t.Fatalf("window over the line: (%d, %d), want (%d, %d)", gotLine, gotData, line, data)
	}
	// The cut cannot be taken for the end of the file: "end_header" followed
	// by more text is not an "end_header" line, and a CR cut from its LF would
	// leave the LF in the data.
	for name, c := range map[string]struct {
		raw    string
		window int
	}{
		"text after the match": {"ply\nend_headerX\n", len("ply\nend_header")},
		"CR cut from its LF":   {"ply\nend_header\r\n", len("ply\nend_header\r")},
		"no break in window":   {"ply\nend_header\n", len("ply\nend_header")},
	} {
		if got, _ := plyHeaderEndWithin([]byte(c.raw), c.window); got != -1 {
			t.Errorf("%s: a cut window ended the header at %d", name, got)
		}
	}
}

// A file over the header limit is refused as over a limit whether or not its
// "end_header" is in sight; a small file with no "end_header" is still damaged.
func TestPLYHeaderLimitBoundsTheSearch(t *testing.T) {
	format, _ := ByID("ply")
	narrow := testBudget()
	narrow.MaxTextLine = 1024
	huge := strings.Repeat("0 0 0\n", 1<<20) // 6 MiB of body, no header end
	cases := map[string]struct {
		raw  string
		want string
	}{
		// End beyond the limit, as before.
		"end beyond the limit": {"ply\nformat ascii 1.0\n" + strings.Repeat("comment x\n", 200) + "end_header\n", "limit_work"},
		// Nothing to find, and far more file than the limit: not searched to
		// the end, so it is over the limit rather than damaged.
		"huge file without a header end": {"ply\nformat ascii 1.0\nelement vertex 1\nproperty float x\n" + huge, "limit_work"},
		// Nothing to find in a file the window covers whole: damaged.
		"small file without a header end": {"ply\nformat ascii 1.0\nelement vertex 1\nproperty float x\n", "corrupt"},
		// Header end past the window of a long header whose first lines are fine.
		"end far past the window": {"ply\nformat ascii 1.0\n" + strings.Repeat(" ", 5000) + "\nend_header\n" + huge, "limit_work"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := format.Convert(t.Context(), []byte(c.raw), policy(), narrow)
			if got := reason(t, err); got != c.want {
				t.Fatalf("refused as %q, want %q", got, c.want)
			}
		})
	}
	// Inside the limit nothing changes: a header just under it converts.
	body := asciiPLY("")
	snug := testBudget()
	snug.MaxTextLine = int64(strings.Index(body, "end_header"))
	if _, err := format.Convert(t.Context(), []byte(body), policy(), snug); err != nil {
		t.Fatalf("header exactly at the limit must convert: %v", err)
	}
	snug.MaxTextLine--
	if _, err := format.Convert(t.Context(), []byte(body), policy(), snug); err == nil || reason(t, err) != "limit_work" {
		t.Fatalf("header one byte over the limit: %v", err)
	}
}
