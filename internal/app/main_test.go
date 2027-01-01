package app

import (
	"os"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/providers/mock"
)

// Every New in this package's tests opens its database through the migrated
// template: a new file starts as a copy instead of replaying every migration
// under the race detector. Existing files, such as seeded legacy databases,
// are still opened as they are.
func TestMain(m *testing.M) {
	openRepository = sqlitetest.Open
	// The development latency (8 s per 3D step) only shows progress to a person (#1500).
	mockLatency = func() mock.Options {
		return mock.Options{ImageLatency: 50 * time.Millisecond, ModelLatency: 200 * time.Millisecond}
	}
	os.Exit(m.Run())
}
