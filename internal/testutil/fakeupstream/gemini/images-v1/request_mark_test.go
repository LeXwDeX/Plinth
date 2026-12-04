package geminiimagesv1

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #720: different requests answer different picture bytes, the same request
// the same bytes again; the MIME type does not change.
func TestDifferentRequestsAnswerDifferentPictureBytes(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	answer := func(request map[string]any) (string, []byte) {
		t.Helper()
		status, decoded := complete(f, request)
		if status != http.StatusOK {
			t.Fatalf("%d %v", status, decoded)
		}
		return picture(t, decoded)
	}
	text := func(prompt string) map[string]any {
		return requestBody([]any{map[string]any{"type": "text", "text": prompt}})
	}
	frontType, front := answer(text("front view of a cube"))
	sideType, side := answer(text("side view of a cube"))
	if bytes.Equal(front, side) || frontType != sideType {
		t.Fatalf("two prompts: same bytes %v, types %s %s", bytes.Equal(front, side), frontType, sideType)
	}
	if _, again := answer(text("front view of a cube")); !bytes.Equal(front, again) {
		t.Fatal("a replayed request answered different bytes")
	}
	edit := func(reference string) map[string]any {
		return requestBody([]any{
			map[string]any{"type": "text", "text": "make it blue"},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": reference}},
		})
	}
	_, first := answer(edit("data:image/png;base64,AAAA"))
	_, second := answer(edit("data:image/png;base64,BBBB"))
	if bytes.Equal(first, second) {
		t.Fatal("two reference pictures answered the same bytes")
	}
}
