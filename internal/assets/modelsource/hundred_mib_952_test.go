package modelsource_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/modelinspect"
)

// The measured side of #952: a model of the size a person drops from a local
// tool must pass the Schema's static-model profile (the same Policy the upload
// route and the preview build from the default Catalog), and the cost of that
// check is written down. Fixtures are built here, not committed; #951 reuses
// them as its 100 MiB cases.

func defaultStaticPolicy(t *testing.T) modelinput.Policy {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	profile := product.Application().Runtime.InputAssets.ModelProfile
	l := profile.Limits
	policy := modelinput.Policy{ProfileID: profile.ID, Revision: profile.Revision, Limits: modelinput.Limits{
		MaxBytes: l.MaxBytes, MaxJSONBytes: l.MaxJSONBytes, MaxDepth: l.MaxDepth, MaxElements: l.MaxElements,
		MaxVertices: l.MaxVertices, MaxTriangles: l.MaxTriangles, MaxNodes: l.MaxNodes, MaxWork: l.MaxWork,
		MaxImagePixels: l.MaxImagePixels, MaxTotalImagePixels: l.MaxTotalImagePixels}}
	if err := policy.Validate(); err != nil {
		t.Fatal(err)
	}
	return policy
}

// measure validates the file the way an upload does and reports wall time and
// the peak heap seen by a sampler (process-wide, so a lower bound of the cost
// plus whatever else runs in this process).
func measure(t *testing.T, name string, raw []byte, policy modelinput.Policy) modelinput.Profile {
	t.Helper()
	path := filepath.Join(t.TempDir(), "model.glb")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	var peak atomic.Uint64
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var stats runtime.MemStats
		for {
			runtime.ReadMemStats(&stats)
			if stats.HeapAlloc > peak.Load() {
				peak.Store(stats.HeapAlloc)
			}
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	started := time.Now()
	profile, err := modelinput.ValidateGLB(context.Background(), file, policy)
	elapsed := time.Since(started)
	close(stop)
	<-done
	if err != nil {
		t.Fatalf("%s: a %d-byte model within the profile was refused: %v", name, len(raw), err)
	}
	t.Logf("%s: %d bytes, %d vertices, %d triangles, validated in %s, peak heap +%d MiB over a %d MiB baseline",
		name, len(raw), profile.Vertices, profile.Triangles, elapsed.Round(time.Millisecond), (peak.Load()-before.HeapAlloc)>>20, before.HeapAlloc>>20)
	return profile
}

func TestHundredMiBStaticProfileValidatesModels(t *testing.T) {
	policy := defaultStaticPolicy(t)
	if policy.Limits.MaxBytes != 100<<20 {
		t.Fatalf("profile limit = %d", policy.Limits.MaxBytes)
	}
	cases := map[string]modelinputtest.LargeOptions{
		// Geometry only: the largest mesh 100 MiB can hold (1.85M vertices, 3.7M triangles).
		"geometry only": {Grid: 1360},
		// A mid-size mesh with one incompressible 4096-square base color map.
		"geometry and a 4096 base color map": {Grid: 600, Images: []modelinputtest.LargeImage{{Width: 4096, Height: 4096, Noise: true, RGBA: true}}},
		// Textures at the pixel budget: two 5792-square maps (33.5M pixels each,
		// the per-image ceiling) cost almost no bytes but the most decoding.
		"textures at the pixel budget": {Grid: 300, Images: []modelinputtest.LargeImage{{Width: 5792, Height: 5792, RGBA: true}, {Width: 5792, Height: 5792, RGBA: true}}},
	}
	for name, options := range cases {
		raw := modelinputtest.Large(options)
		if int64(len(raw)) > policy.Limits.MaxBytes {
			t.Fatalf("%s: fixture is %d bytes, over the profile", name, len(raw))
		}
		measure(t, name, raw, policy)
	}
}

// Past the byte limit the check refuses before reading, so the 100 MiB figure
// is also the bound of what one validation can hold.
func TestHundredMiBStaticProfileRefusesAModelOverTheByteLimit(t *testing.T) {
	policy := defaultStaticPolicy(t)
	raw := modelinputtest.Large(modelinputtest.LargeOptions{Grid: 1380})
	if int64(len(raw)) <= policy.Limits.MaxBytes {
		t.Fatalf("fixture is %d bytes", len(raw))
	}
	path := filepath.Join(t.TempDir(), "model.glb")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := modelinput.ValidateGLB(context.Background(), file, policy); err == nil {
		t.Fatal("a model over the byte limit was validated")
	}
}

// The server-side review (inspect and render_model_views) has its own limits
// in the Schema and does not follow the upload limit (#952). This measures one
// 100 MiB model through the same Parse, Inspect and Render calls under those
// limits, so the cost of a model the upload now accepts is on record.
func TestHundredMiBServerSideReviewCost(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	review := product.Application().Chat.ModelReview.Inspect.Limits
	limits := modelinspect.Limits{
		MaxBytes: review.MaxBytes, MaxTriangles: review.MaxTriangles, MaxVertices: review.MaxVertices,
		MaxTexturePixels: review.MaxTexturePixels, MaxTotalTexturePixels: review.MaxTotalTexturePixels,
		MaxTextureBytes: review.MaxTextureBytes, MaxNodes: review.MaxNodes, MaxDepth: review.MaxDepth,
	}
	raw := modelinputtest.Large(modelinputtest.LargeOptions{Grid: 1360})
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	var peak atomic.Uint64
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var stats runtime.MemStats
		for {
			runtime.ReadMemStats(&stats)
			if stats.HeapAlloc > peak.Load() {
				peak.Store(stats.HeapAlloc)
			}
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	started := time.Now()
	model, err := modelinspect.Parse(bytes.NewReader(raw), int64(len(raw)), limits)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	parsed := time.Since(started)
	report, err := modelinspect.InspectContext(context.Background(), model, modelinspect.DefaultInspectOptions())
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	inspected := time.Since(started)
	image, err := modelinspect.Render(model, modelinspect.RenderRequest{View: modelinspect.ViewFront, Width: 1024, Height: 1024, Mode: modelinspect.ModeClay, Workers: 0})
	rendered := time.Since(started)
	close(stop)
	<-done
	if err != nil || image.Bounds().Dx() != 1024 {
		t.Fatalf("render: %v", err)
	}
	t.Logf("%d bytes, %d triangles: parse %s, inspect %s, one 1024-square view %s; peak heap +%d MiB over a %d MiB baseline",
		len(raw), report.Triangles, parsed.Round(time.Millisecond), (inspected - parsed).Round(time.Millisecond), (rendered - inspected).Round(time.Millisecond), (peak.Load()-before.HeapAlloc)>>20, before.HeapAlloc>>20)
}
