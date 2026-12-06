package tripo_test

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #852: files_expired is read like files_expire_at: a value of another JSON
// type must not fail decoding of the whole task object (the poll hot path), and
// anything but a boolean true counts as not expired. The task object is the
// fake's files-retention one (files_expired false, the output present) with the
// flag replaced by the value under test.
func TestFilesExpiredOfAnotherTypeIsNotExpiredAndDoesNotFailTheTask(t *testing.T) {
	for _, value := range []string{`null`, `"true"`, `1`, `"yes"`, `{"expired":true}`, `[true]`, `false`} {
		t.Run(value, func(t *testing.T) {
			observed, _ := observeRetention(t, "files-retention", map[string]any{"files_expired": json.RawMessage(value)})
			if observed.Phase != generation.UpstreamCompleted || observed.ResultExpired || len(observed.Artifacts) == 0 {
				t.Fatalf("observation = %#v", observed)
			}
		})
	}
}
