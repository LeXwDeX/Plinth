package tripo_test

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #852: files_expired is read like files_expire_at: a value of another JSON
// type must not fail decoding of the whole task object (the poll hot path), and
// anything but a boolean true counts as not expired.
func TestFilesExpiredOfAnotherTypeIsNotExpiredAndDoesNotFailTheTask(t *testing.T) {
	for _, value := range []string{`null`, `"true"`, `1`, `"yes"`, `{"expired":true}`, `[true]`, `false`} {
		t.Run(value, func(t *testing.T) {
			observed := observeRetention(t, map[string]any{
				"files_expired": json.RawMessage(value),
				"output":        map[string]any{"pbr_model_url": "https://tripo3d.ai/m.glb"},
			})
			if observed.Phase != generation.UpstreamCompleted || observed.ResultExpired || len(observed.Artifacts) == 0 {
				t.Fatalf("observation = %#v", observed)
			}
		})
	}
}
