package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #952: the Schema's two numbers become the process-wide queue, a waiting
// validation is logged with its wait and no file content, and a canceled wait
// leaves without being refused.
func TestModelValidationQueueIsBuiltFromTheSchema(t *testing.T) {
	// Not parallel (#1490): the gate is process-wide and every New replaces it.
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	inputs := c.Application().Runtime.InputAssets
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	previous := modelinput.SetGate(nil)
	t.Cleanup(func() { modelinput.SetGate(previous) })
	if err := configureModelValidationQueue(inputs, logger); err != nil {
		t.Fatal(err)
	}

	large := inputs.ModelValidationQueueMinBytes + 1
	var releases []func()
	for i := 0; i < inputs.ModelValidationConcurrency; i++ {
		_, release, err := modelinput.EnterGate(context.Background(), large)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}
	// A small file passes while every slot is held.
	if _, release, err := modelinput.EnterGate(context.Background(), inputs.ModelValidationQueueMinBytes); err != nil {
		t.Fatal(err)
	} else {
		release()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, _, err = modelinput.EnterGate(ctx, large)
	var failure *modelinput.Error
	if !errors.As(err, &failure) || failure.Kind != modelinput.Canceled {
		t.Fatalf("the slot beyond the limit must queue until canceled, got %v", err)
	}
	for _, release := range releases {
		release()
	}
	text := logs.String()
	for _, want := range []string{"模型校验排队", "request_id=", "waited_ms=", "queued=true", "canceled=true"} {
		if !bytes.Contains([]byte(text), []byte(want)) {
			t.Fatalf("log lacks %q:\n%s", want, text)
		}
	}
}

func TestModelValidationQueueIsOffWithoutAModelProfile(t *testing.T) {
	// Not parallel (#1490): the gate is process-wide and every New replaces it.
	previous := modelinput.SetGate(nil)
	t.Cleanup(func() { modelinput.SetGate(previous) })
	if err := configureModelValidationQueue(catalog.InputAssetRuntimeSchema{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, release, err := modelinput.EnterGate(context.Background(), 1<<40); err != nil {
		t.Fatal(err)
	} else {
		release()
	}
}
