package jimengapiv3

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/align"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #720: different requests answer different picture bytes, the same request
// (replayed, or asked for as a URL instead of inline) the same bytes.
func TestDifferentRequestsAnswerDifferentPictureBytes(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	inline := func(request map[string]any) []byte {
		t.Helper()
		status, decoded := generateRequest(f, request)
		if status != http.StatusOK {
			t.Fatalf("%d %v", status, decoded)
		}
		data, err := base64.StdEncoding.DecodeString(testkit.Field(t, decoded, "data", 0, "b64_json").(string))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	front := inline(body40("front view of a cube", "b64_json", nil))
	side := inline(body40("side view of a cube", "b64_json", nil))
	if bytes.Equal(front, side) {
		t.Fatal("two prompts answered the same picture bytes")
	}
	if again := inline(body40("front view of a cube", "b64_json", nil)); !bytes.Equal(front, again) {
		t.Fatal("a replayed request answered different bytes")
	}
	if testkit.DeliveryErr(t, front, "image", "", "image/jpeg") != nil || testkit.DeliveryErr(t, side, "image", "", "image/jpeg") != nil {
		t.Fatal("a marked picture is not a valid JPEG")
	}
	status, remote := generateRequest(f, body40("front view of a cube", "url", nil))
	if status != http.StatusOK {
		t.Fatalf("url: %d %v", status, remote)
	}
	if code, _, fetched := f.Download(testkit.Field(t, remote, "data", 0, "url").(string)); code != http.StatusOK || !bytes.Equal(fetched, front) {
		t.Fatalf("the URL of the same request serves other bytes (%d)", code)
	}
	first := align.DataURI(align.ReferencePNG(64))
	second := align.DataURI(align.TranslucentPNG(64))
	withFirst := inline(body40("make it blue", "b64_json", map[string]any{"image": []string{first}}))
	withSecond := inline(body40("make it blue", "b64_json", map[string]any{"image": []string{second}}))
	if bytes.Equal(withFirst, withSecond) {
		t.Fatal("two reference pictures answered the same bytes")
	}
}

// Seedream 5.5 draws PNG by default, JPEG on request and an RGBA PNG for a
// transparent background (#819); every one of them is marked per request
// (#720), inline and as a signed URL, and the closed-endpoint refusal of
// 2026-11-29 (recorded for Seedream 4.5) is answered for it too (constructed).
func TestSeedream55PicturesAreMarkedPerRequest(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for name, extra := range map[string]map[string]any{
		"png":         nil,
		"jpeg":        {"output_format": "jpeg"},
		"transparent": {"background": "transparent"},
	} {
		t.Run(name, func(t *testing.T) {
			ask := func(prompt string) []byte {
				request := request55(extra)
				request["prompt"] = prompt
				status, decoded := post55(f, request)
				if status != http.StatusOK {
					t.Fatalf("%d %v", status, decoded)
				}
				return picture55(t, decoded)
			}
			front, side := ask("front view of a cube"), ask("side view of a cube")
			if bytes.Equal(front, side) {
				t.Fatal("two prompts answered the same picture bytes")
			}
			if !bytes.Equal(front, ask("front view of a cube")) {
				t.Fatal("a replayed request answered different bytes")
			}
			request := request55(extra)
			request["prompt"], request["response_format"] = "front view of a cube", "url"
			status, remote := post55(f, request)
			if status != http.StatusOK {
				t.Fatalf("url: %d %v", status, remote)
			}
			if code, _, fetched := f.Download(testkit.Field(t, remote, "data", 0, "url").(string)); code != http.StatusOK || !bytes.Equal(fetched, front) {
				t.Fatalf("the URL of the same request serves other bytes (%d)", code)
			}
		})
	}
	status, _, raw := f.Raw("POST", Prefix+"/images/generations", key, request55(nil), UpstreamCodeHeader, ClosedEndpointCode)
	if status != http.StatusBadRequest || !bytes.Contains(raw, []byte(ClosedEndpointCode)) {
		t.Fatalf("5.5 closed endpoint: %d %s", status, raw)
	}
}

// #979: the picture is what the request asks for, inline and as a signed URL.
func TestPicturesFollowTheRequest(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for _, format := range []string{"b64_json", "url"} {
		testkit.AssertPicturesFollowTheRequest(t, func(prompt string, reference []byte) []byte {
			extra := map[string]any{"size": "1024x1024"}
			if reference != nil {
				extra["image"] = align.DataURI(reference)
			}
			status, body := generateRequest(f, body40(prompt, format, extra))
			if status != http.StatusOK {
				t.Fatalf("%d %v", status, body)
			}
			if format == "url" {
				_, _, data := f.Download(testkit.Field(t, body, "data", 0, "url").(string))
				return data
			}
			data, err := base64.StdEncoding.DecodeString(testkit.Field(t, body, "data", 0, "b64_json").(string))
			if err != nil {
				t.Fatal(err)
			}
			return data
		})
	}
}
