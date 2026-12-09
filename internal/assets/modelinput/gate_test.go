package modelinput_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
)

func waitDone(t *testing.T, done <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not finish", what)
		return nil
	}
}

func assertBlocked(t *testing.T, done <-chan error, what string) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("%s must be queued behind the held slot, finished with %v", what, err)
	case <-time.After(100 * time.Millisecond):
	}
}

// installGate swaps in a gate for one test; the gate is process-wide, so these
// tests never run in parallel.
func installGate(t *testing.T, concurrency int, minBytes int64, observe func(context.Context, modelinput.GateWait)) *modelinput.Gate {
	t.Helper()
	gate, err := modelinput.NewGate(concurrency, minBytes, observe)
	if err != nil {
		t.Fatal(err)
	}
	previous := modelinput.SetGate(gate)
	t.Cleanup(func() { modelinput.SetGate(previous) })
	return gate
}

func TestGateRejectsNonPositiveSettings(t *testing.T) {
	for _, c := range []struct {
		concurrency int
		minBytes    int64
	}{{0, 1}, {-1, 1}, {1, 0}} {
		if _, err := modelinput.NewGate(c.concurrency, c.minBytes, nil); err == nil {
			t.Fatalf("NewGate(%d, %d) accepted", c.concurrency, c.minBytes)
		}
	}
}

func TestGateQueuesTheValidationAfterTheLimitAndReleasesInOrder(t *testing.T) {
	gate := installGate(t, 2, 1, nil)
	raw := modelinputtest.Triangle(modelinputtest.Options{})
	_, releaseA, err := gate.Enter(context.Background(), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	_, releaseB, err := gate.Enter(context.Background(), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}

	// The third validation goes through the real entry point and must wait.
	done := make(chan error, 1)
	go func() {
		_, err := modelinput.ValidateGLBBytes(context.Background(), raw, policy())
		done <- err
	}()
	assertBlocked(t, done, "third validation")

	releaseA()
	releaseA() // a second release must not free a second slot
	if err := waitDone(t, done, "third validation after a release"); err != nil {
		t.Fatalf("a queued validation runs unchanged once a slot frees: %v", err)
	}

	// B is still held, so only one slot is free: a later pair must again queue
	// the second, which proves the double release above freed one slot only.
	_, releaseC, err := gate.Enter(context.Background(), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	second := make(chan error, 1)
	go func() {
		_, err := modelinput.ValidateGLBBytes(context.Background(), raw, policy())
		second <- err
	}()
	assertBlocked(t, second, "validation behind B and C")
	releaseB()
	releaseC()
	if err := waitDone(t, second, "validation after both releases"); err != nil {
		t.Fatal(err)
	}
}

func TestGateCancelWhileQueuedLeavesWithoutDeadlockOrRefusal(t *testing.T) {
	gate := installGate(t, 1, 1, nil)
	raw := modelinputtest.Triangle(modelinputtest.Options{})
	_, release, err := gate.Enter(context.Background(), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := modelinput.ValidateGLBBytes(ctx, raw, policy())
		done <- err
	}()
	assertBlocked(t, done, "queued validation")
	cancel()
	err = waitDone(t, done, "canceled validation")
	var failure *modelinput.Error
	if !errors.As(err, &failure) || failure.Kind != modelinput.Canceled {
		t.Fatalf("a canceled wait must report Canceled, got %v", err)
	}

	// The canceled waiter took nothing: freeing the held slot lets the next one in.
	release()
	if _, err := modelinput.ValidateGLBBytes(context.Background(), raw, policy()); err != nil {
		t.Fatalf("slot leaked by the canceled waiter: %v", err)
	}
}

func TestGateDoesNotQueueFilesAtOrUnderTheThreshold(t *testing.T) {
	gate := installGate(t, 1, 1<<20, nil)
	raw := modelinputtest.Triangle(modelinputtest.Options{})
	// Hold the only slot with a file above the threshold.
	_, release, err := gate.Enter(context.Background(), 1<<20+1)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	done := make(chan error, 1)
	go func() {
		_, err := modelinput.ValidateGLBBytes(context.Background(), raw, policy())
		done <- err
	}()
	if err := waitDone(t, done, "small validation while the slot is held"); err != nil {
		t.Fatal(err)
	}
	// Exactly at the threshold is still small.
	if _, rel, err := gate.Enter(context.Background(), 1<<20); err != nil {
		t.Fatal(err)
	} else {
		rel()
	}
}

func TestGateNestedEntryUnderAHeldSlotPassesThrough(t *testing.T) {
	gate := installGate(t, 1, 1, nil)
	raw := modelinputtest.Triangle(modelinputtest.Options{})
	ctx, release, err := gate.Enter(context.Background(), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	done := make(chan error, 1)
	go func() {
		// The caller already holds the only slot (as the preview route does);
		// the validation inside must not wait for a second one.
		_, err := modelinput.ValidateGLBBytes(ctx, raw, policy())
		done <- err
	}()
	if err := waitDone(t, done, "nested validation"); err != nil {
		t.Fatal(err)
	}
}

func TestValidateGLBFileQueuesBehindTheGateAndHonorsCancel(t *testing.T) {
	gate := installGate(t, 1, 1, nil)
	raw := modelinputtest.Triangle(modelinputtest.Options{})
	path := filepath.Join(t.TempDir(), "model.glb")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	open := func() *os.File {
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = file.Close() })
		return file
	}
	_, release, err := gate.Enter(context.Background(), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	canceled := make(chan error, 1)
	go func() { _, err := modelinput.ValidateGLB(ctx, open(), policy()); canceled <- err }()
	waiting := make(chan error, 1)
	go func() { _, err := modelinput.ValidateGLB(context.Background(), open(), policy()); waiting <- err }()
	assertBlocked(t, waiting, "file validation")
	cancel()
	var failure *modelinput.Error
	if err := waitDone(t, canceled, "canceled file validation"); !errors.As(err, &failure) || failure.Kind != modelinput.Canceled {
		t.Fatalf("canceled file validation: %v", err)
	}
	release()
	if err := waitDone(t, waiting, "queued file validation"); err != nil {
		t.Fatal(err)
	}
}

func TestGateReportsWaitsWithoutFileContent(t *testing.T) {
	var mu sync.Mutex
	var waits []modelinput.GateWait
	gate := installGate(t, 1, 1, func(_ context.Context, w modelinput.GateWait) {
		mu.Lock()
		waits = append(waits, w)
		mu.Unlock()
	})
	_, release, err := gate.Enter(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, rel, err := gate.Enter(context.Background(), 200)
		if err == nil {
			rel()
		}
		done <- err
	}()
	assertBlocked(t, done, "queued entry")
	release()
	if err := waitDone(t, done, "queued entry"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(waits) != 2 || waits[0].Queued || waits[0].Size != 100 || !waits[1].Queued || waits[1].Size != 200 || waits[1].Waited < 50*time.Millisecond || waits[1].Canceled {
		t.Fatalf("waits = %+v", waits)
	}
}
