//go:build race

package local

// raceDetectorEnabled lets single-goroutine tests over hundreds of MiB skip
// the race build, where they add minutes and no concurrency coverage. The
// plain go test gate still runs them. GitHub Actions has no such gate, so its
// go check job names each of them (dev_test.md §2 item 12);
// src/__tests__/ci-gate-parity.test.ts fails when that list and the skips differ.
const raceDetectorEnabled = true
