package imagereview

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/jpeg"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

const regionCall = `{"image":"@img1","region":{"x":0.3,"y":0.3,"width":0.1,"height":0.1}}`

// regionService is the review service with the shipped pixel limits.
func regionService(t *testing.T, data []byte) *Service {
	t.Helper()
	svc := cropService(t, fakeInputs{data: data}, catalog.ChatVisionCropSchema{
		Enabled: true, RegionArgument: "region", MinimumSidePixels: 8, MaximumPixels: 1 << 20,
	})
	svc.review.Limits = catalog.ImageInspectLimitsSchema{MaxBytes: 52428800, MaxPixels: 40_000_000}
	svc.context.VisionDerivative.MaximumPixels = 100_000_000
	svc.tooLarge = "over {bytes} bytes / {pixels} pixels, use a smaller picture"
	return svc
}

// headerOnlyPNG claims width x height pixels and has no pixel data, so any
// attempt to decode it reports a decode error instead of the limit.
func headerOnlyPNG(width, height uint32) []byte {
	chunk := append([]byte("IHDR"), make([]byte, 13)...)
	binary.BigEndian.PutUint32(chunk[4:], width)
	binary.BigEndian.PutUint32(chunk[8:], height)
	chunk[12], chunk[13] = 8, 6
	data := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13)
	data = append(data, chunk...)
	return binary.BigEndian.AppendUint32(data, crc32.ChecksumIEEE(chunk))
}

func TestRegionViewRefusesOversizedPicturesBeforeDecoding(t *testing.T) {
	svc := regionService(t, headerOnlyPNG(50_000, 50_000))
	result, err := svc.Inspect(context.Background(), cropCommand(regionCall))
	if err != nil {
		t.Fatal(err)
	}
	if want := "over 52428800 bytes / 100000000 pixels, use a smaller picture"; result.Error != want {
		t.Fatalf("error = %q, want %q", result.Error, want)
	}
	// A custom Catalog without mcp_public has no such text.
	svc.tooLarge = ""
	if result, _ = svc.Inspect(context.Background(), cropCommand(regionCall)); result.Error != "unreadable @img1: > 100000000 px" {
		t.Fatalf("fallback error = %q", result.Error)
	}
}

// A 48-megapixel photo is over the whole-picture limit and under the region
// view's: it can still be looked at region by region.
func TestRegionViewReadsA48MegapixelPhoto(t *testing.T) {
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewYCbCr(image.Rect(0, 0, 8064, 6048), image.YCbCrSubsampleRatio420), nil); err != nil {
		t.Fatal(err)
	}
	result, err := regionService(t, photo.Bytes()).Inspect(context.Background(), cropCommand(regionCall))
	if err != nil || result.Error != "" {
		t.Fatalf("result = %q, %v", result.Error, err)
	}
	var payload struct {
		Image struct {
			SourceWidth  int `json:"source_width"`
			SourceHeight int `json:"source_height"`
		} `json:"image"`
	}
	if err := json.Unmarshal([]byte(result.AgentContent), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Image.SourceWidth != 8064 || payload.Image.SourceHeight != 6048 {
		t.Fatalf("source = %+v", payload.Image)
	}
}

// A region view waits for a decode place instead of being refused, gives it
// back, and stops waiting when the turn ends.
func TestRegionViewWaitsForADecodePlace(t *testing.T) {
	svc := regionService(t, picture(t))
	places := make(chan struct{}, 1)
	svc.acquire = func(ctx context.Context) (func(), error) {
		select {
		case places <- struct{}{}:
			return func() { <-places }, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	places <- struct{}{}
	ended, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	// An answer, not a Go error: that would fail the turn a restart resumes.
	want := "unreadable @img1: " + (&PictureReadFailure{}).Error()
	if result, err := svc.Inspect(ended, cropCommand(regionCall)); err != nil || result.Error != want || !result.NoSubmission {
		t.Fatalf("with no free place = %+v, %v", result, err)
	}
	<-places
	for range 2 {
		if result, err := svc.Inspect(context.Background(), cropCommand(regionCall)); err != nil || result.Error != "" {
			t.Fatalf("with a free place = %q, %v", result.Error, err)
		}
	}
	if len(places) != 0 {
		t.Fatal("the decode place was not given back")
	}
}
