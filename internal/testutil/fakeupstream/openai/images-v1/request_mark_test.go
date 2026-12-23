package openaiimagesv1

import (
	"bytes"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
	"image"
	"image/color"
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #720: different requests answer different picture bytes (the three views of
// a three-view set must not share one SHA-256), while a replayed request, or
// the same edit sent as a JSON body instead of a multipart form, answers the
// same bytes. Size and format do not change. What the pixels show follows the
// request too (TestPicturesFollowTheRequest).
func TestDifferentRequestsAnswerDifferentPictureBytes(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	answer := func(status int, body map[string]any) []byte {
		t.Helper()
		if status != http.StatusOK {
			t.Fatalf("%d %v", status, body)
		}
		return picture(t, body)
	}
	front := answer(generate(f, map[string]any{"model": Model, "prompt": "front view of a cube"}))
	side := answer(generate(f, map[string]any{"model": Model, "prompt": "side view of a cube"}))
	again := answer(generate(f, map[string]any{"model": Model, "prompt": "front view of a cube"}))
	if bytes.Equal(front, side) {
		t.Fatal("two prompts answered the same picture bytes")
	}
	if !bytes.Equal(front, again) {
		t.Fatal("a replayed generation answered different bytes")
	}
	frontPicture, frontFormat := decodeBytes(t, front)
	sidePicture, sideFormat := decodeBytes(t, side)
	if frontFormat != "png" || sideFormat != "png" || frontPicture.Bounds() != sidePicture.Bounds() {
		t.Fatalf("the mark changed the picture: %s %v, %s %v", frontFormat, frontPicture.Bounds(), sideFormat, sidePicture.Bounds())
	}

	red := solidPNG(t, 64, 48, color.NRGBA{R: 200, A: 255})
	blue := solidPNG(t, 64, 48, color.NRGBA{B: 200, A: 255})
	form := answer(edit(f, editParts(t, [][]byte{red, blue}, nil, nil)))
	viaJSON := answer(editJSON(f, jsonEdit([][]byte{red, blue}, nil, nil)))
	if !bytes.Equal(form, viaJSON) {
		t.Fatal("the same edit as multipart and as JSON answered different bytes")
	}
	if replay := answer(edit(f, editParts(t, [][]byte{red, blue}, nil, nil))); !bytes.Equal(form, replay) {
		t.Fatal("a replayed edit answered different bytes")
	}
	// The second picture and the order of the pictures are part of the request.
	swapped := answer(edit(f, editParts(t, [][]byte{blue, red}, nil, nil)))
	other := answer(edit(f, editParts(t, [][]byte{red, red}, nil, nil)))
	if bytes.Equal(form, swapped) || bytes.Equal(form, other) {
		t.Fatal("edits with other reference pictures answered the same bytes")
	}
	// A masked edit marks its composition too.
	mask := holedMask(t, 64, 48)
	fields := func(prompt string) map[string]string {
		return map[string]string{"prompt": prompt, "background": "opaque"}
	}
	masked := answer(edit(f, editParts(t, [][]byte{red}, mask, fields(maskedPrompt))))
	maskedOther := answer(edit(f, editParts(t, [][]byte{red}, mask, fields(maskedPrompt+" in green"))))
	if bytes.Equal(masked, maskedOther) {
		t.Fatal("two masked edits with different prompts answered the same bytes")
	}
	if replay := answer(edit(f, editParts(t, [][]byte{red}, mask, fields(maskedPrompt)))); !bytes.Equal(masked, replay) {
		t.Fatal("a replayed masked edit answered different bytes")
	}
}

func decodeBytes(t *testing.T, data []byte) (image.Image, string) {
	t.Helper()
	picture, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the picture does not decode: %v", err)
	}
	return picture, format
}

// #979: generations and edits draw what the request asks for.
func TestPicturesFollowTheRequest(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	testkit.AssertPicturesFollowTheRequest(t, func(prompt string, reference []byte) []byte {
		status, body := 0, map[string]any(nil)
		if reference == nil {
			status, body = generate(f, map[string]any{"model": Model, "prompt": prompt})
		} else {
			status, body = edit(f, editParts(t, [][]byte{reference}, nil, map[string]string{"prompt": prompt}))
		}
		if status != http.StatusOK {
			t.Fatalf("%d %v", status, body)
		}
		return picture(t, body)
	})
}
