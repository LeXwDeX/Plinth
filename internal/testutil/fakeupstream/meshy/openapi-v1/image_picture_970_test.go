package meshyopenapiv1

import (
	"bytes"
	"encoding/base64"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
	"image"
	_ "image/png"
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// imageURL downloads the first image_urls entry of a finished picture task.
func imageURL(t *testing.T, f *fixture, body map[string]any) []byte {
	t.Helper()
	entries, _ := body["image_urls"].([]any)
	if len(entries) == 0 {
		t.Fatalf("image_urls = %v", body["image_urls"])
	}
	status, contentType, data := f.Download(entries[0].(string))
	if status != http.StatusOK || contentType != "image/png" || len(data) == 0 {
		t.Fatalf("image = %d %q %d bytes", status, contentType, len(data))
	}
	return data
}

// #970: Text to Image and Image to Image deliver a picture of the fake 2D
// subject at the requested aspect ratio, not the model fixture's 64x64 texture
// atlas (six flat colour blocks), which a chat model reads as a failed picture
// and which is below every purpose's minimum short edge.
func TestPictureTasksDeliverAPictureNotTheTextureAtlas(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	atlas, err := fakeupstream.ModelFile("png")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name          string
		path          string
		body          map[string]any
		width, height int
	}{
		{"text, default ratio", "/text-to-image", map[string]any{"ai_model": "nano-banana-pro", "prompt": "p"}, 1024, 1024},
		{"text, 16:9", "/text-to-image", map[string]any{"ai_model": "nano-banana-pro", "prompt": "p", "aspect_ratio": "16:9"}, 1820, 1024},
		{"text, 3:4", "/text-to-image", map[string]any{"ai_model": "nano-banana-pro", "prompt": "p", "aspect_ratio": "3:4"}, 1024, 1365},
		{"image, 1:1", "/image-to-image", map[string]any{"ai_model": "nano-banana-pro", "prompt": "p", "aspect_ratio": "1:1",
			"reference_image_urls": []string{"https://example.test/a.png"}}, 1024, 1024},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := f.create(tc.path, tc.body)
			_, body := f.finish(tc.path, id, key)
			data := imageURL(t, f, body)
			config, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil || format != "png" || config.Width != tc.width || config.Height != tc.height {
				t.Fatalf("picture is %s %dx%d (%v), want png %dx%d", format, config.Width, config.Height, err, tc.width, tc.height)
			}
			if bytes.Equal(data, atlas.Data) {
				t.Fatal("the task delivered the texture atlas")
			}
			report, err := imageinspect.Inspect(data, imageinspect.Limits{})
			if err != nil || report.SubjectRatio < 0.05 || report.TouchesEdge || report.ComponentCount != 1 || report.ShortEdge < 1024 {
				t.Fatalf("report = %+v (%v)", report, err)
			}
		})
	}

	// The same request answers the same bytes; another request another picture.
	first := f.create("/text-to-image", map[string]any{"ai_model": "nano-banana-pro", "prompt": "a knight"})
	_, firstBody := f.finish("/text-to-image", first, key)
	again := f.create("/text-to-image", map[string]any{"ai_model": "nano-banana-pro", "prompt": "a knight"})
	_, againBody := f.finish("/text-to-image", again, key)
	other := f.create("/text-to-image", map[string]any{"ai_model": "nano-banana-pro", "prompt": "a dragon"})
	_, otherBody := f.finish("/text-to-image", other, key)
	if !bytes.Equal(imageURL(t, f, firstBody), imageURL(t, f, againBody)) {
		t.Error("the same request answered different bytes")
	}
	if bytes.Equal(imageURL(t, f, firstBody), imageURL(t, f, otherBody)) {
		t.Error("two different requests answered the same bytes")
	}
}

// A model task's texture maps stay the fixed fixture texture: only the picture
// kinds changed.
func TestModelTexturesAreStillTheFixtureTexture(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	atlas, err := fakeupstream.ModelFile("png")
	if err != nil {
		t.Fatal(err)
	}
	id := f.create("/image-to-3d", map[string]any{"image_url": "https://example.test/a.png", "should_texture": true, "enable_pbr": true})
	_, body := f.finish("/image-to-3d", id, key)
	entry := textureMaps(t, f, body)
	for field, value := range entry {
		_, _, data := f.Download(value.(string))
		if !bytes.Equal(data, atlas.Data) {
			t.Errorf("texture %s is not the fixture texture", field)
		}
	}
}

// #979: the picture is what the request asks for.
func TestPicturesFollowTheRequest(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	testkit.AssertPicturesFollowTheRequest(t, func(prompt string, reference []byte) []byte {
		route, request := "/text-to-image", map[string]any{"ai_model": "nano-banana-pro", "prompt": prompt}
		if reference != nil {
			route = "/image-to-image"
			request["reference_image_urls"] = []string{"data:image/png;base64," + base64.StdEncoding.EncodeToString(reference)}
		}
		_, body := f.finish(route, f.create(route, request), key)
		return imageURL(t, f, body)
	})
}
