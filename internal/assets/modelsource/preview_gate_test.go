package modelsource_test

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// The validation gate is process-wide: these tests install their own and never
// run in parallel.
func installPreviewGate(t *testing.T, concurrency int, minBytes int64) *modelinput.Gate {
	t.Helper()
	gate, err := modelinput.NewGate(concurrency, minBytes, nil)
	if err != nil {
		t.Fatal(err)
	}
	previous := modelinput.SetGate(gate)
	t.Cleanup(func() { modelinput.SetGate(previous) })
	return gate
}

type previewResult struct {
	preview io.ReadCloser
	err     error
}

func openPreviewAsync(service interface {
	OpenPreview(context.Context, generation.OwnerID, generation.AssetID) (generation.InputAsset, io.ReadCloser, error)
}, ctx context.Context) <-chan previewResult {
	done := make(chan previewResult, 1)
	go func() {
		_, preview, err := service.OpenPreview(ctx, "owner-a", "upload-a")
		done <- previewResult{preview, err}
	}()
	return done
}

func TestOpenPreviewQueuesALargeFileBehindTheGateBeforeReadingIt(t *testing.T) {
	raw := modelinputtest.Triangle(modelinputtest.Options{})
	gate := installPreviewGate(t, 1, 1)
	_, release, err := gate.Enter(context.Background(), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}

	body := &observedReadCloser{reader: bytes.NewReader(raw)}
	native := &previewNative{asset: previewAsset(raw), body: body}
	service := previewService(t, native, policy())
	ctx, cancel := context.WithCancel(context.Background())
	done := openPreviewAsync(service, ctx)
	select {
	case got := <-done:
		t.Fatalf("preview must queue behind the held slot, finished with %v", got.err)
	case <-time.After(100 * time.Millisecond):
	}
	if body.readBytes != 0 {
		t.Fatalf("a queued preview must not hold the file in memory yet, read %d bytes", body.readBytes)
	}

	cancel()
	select {
	case got := <-done:
		if got.preview != nil {
			got.preview.Close()
		}
		if !generation.IsCode(got.err, generation.ErrUnavailable) {
			t.Fatalf("a canceled wait is unavailable, not a refusal: %v", got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled preview did not return")
	}
	if body.closed != 1 {
		t.Fatalf("the native body must be closed once, closed %d", body.closed)
	}

	// The canceled waiter leaked nothing: after the release a preview works.
	release()
	service2 := previewService(t, &previewNative{asset: previewAsset(raw), body: &observedReadCloser{reader: bytes.NewReader(raw)}}, policy())
	got := <-openPreviewAsync(service2, context.Background())
	if got.err != nil {
		t.Fatal(got.err)
	}
	got.preview.Close()
}

func TestOpenPreviewDoesNotQueueASmallFile(t *testing.T) {
	raw := modelinputtest.Triangle(modelinputtest.Options{})
	gate := installPreviewGate(t, 1, int64(len(raw))) // the file is exactly at the threshold
	_, release, err := gate.Enter(context.Background(), int64(len(raw))+1)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	native := &previewNative{asset: previewAsset(raw), body: &observedReadCloser{reader: bytes.NewReader(raw)}}
	service := previewService(t, native, policy())
	select {
	case got := <-openPreviewAsync(service, context.Background()):
		if got.err != nil {
			t.Fatal(got.err)
		}
		got.preview.Close()
	case <-time.After(5 * time.Second):
		t.Fatal("a small preview waited for a slot")
	}
}
