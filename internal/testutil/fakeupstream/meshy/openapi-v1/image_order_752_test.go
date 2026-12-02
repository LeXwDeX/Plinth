package meshyopenapiv1

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #752: the fake keeps, for tests only, the order and the sha256 of the
// pictures each accepted Multi Image to 3D create carried, so a regression can
// assert the front view went first (the Multi Image to 3D page: with meshy-7.1
// or latest the first image is the front view). The create's wire answer does
// not change and no picture bytes are kept.

func digestOf(t *testing.T, uri string) string {
	t.Helper()
	_, payload, found := strings.Cut(uri, ";base64,")
	if !found {
		t.Fatalf("not a base64 data URI: %.40s", uri)
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (f *fixture) multiImageRequests() []fakeupstream.MultiImageRequestRecord {
	f.T.Helper()
	status, _, raw := f.Raw("GET", fakeupstream.MultiImageRequestsPath, "", nil)
	if status != http.StatusOK {
		f.T.Fatalf("GET %s = %d %s", fakeupstream.MultiImageRequestsPath, status, raw)
	}
	var listed struct {
		Requests []fakeupstream.MultiImageRequestRecord `json:"requests"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		f.T.Fatalf("decode %s: %v", raw, err)
	}
	if listed.Requests == nil {
		f.T.Fatalf("an empty record must list [], got %s", raw)
	}
	return listed.Requests
}

func TestMultiImageCreateRecordsThePictureOrder(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	if got := f.multiImageRequests(); len(got) != 0 {
		t.Fatalf("a new fake recorded %+v", got)
	}
	front, left, back := dataURI(t, 64, 64), dataURI(t, 48, 48), dataURI(t, 40, 40)
	remote := "https://example.test/right.png"

	status, _, response := f.Do("POST", f.v1("/multi-image-to-3d"), key,
		map[string]any{"image_urls": []string{front, left, back, remote}})
	if status != http.StatusAccepted || len(response) != 1 {
		t.Fatalf("the create's wire answer changed: %d %v", status, response)
	}
	first := response["result"].(string)

	records := f.multiImageRequests()
	if len(records) != 1 {
		t.Fatalf("records = %+v", records)
	}
	record := records[0]
	if record.TaskID != first || record.Sequence < 1 || len(record.Images) != 4 {
		t.Fatalf("record = %+v", record)
	}
	remoteSum := sha256.Sum256([]byte(remote))
	want := []fakeupstream.MultiImageRecord{
		{Index: 0, SHA256: digestOf(t, front), DataURI: true},
		{Index: 1, SHA256: digestOf(t, left), DataURI: true},
		{Index: 2, SHA256: digestOf(t, back), DataURI: true},
		{Index: 3, SHA256: hex.EncodeToString(remoteSum[:]), DataURI: false},
	}
	for i, image := range record.Images {
		if image.Index != want[i].Index || image.SHA256 != want[i].SHA256 || image.DataURI != want[i].DataURI {
			t.Fatalf("image %d = %+v, want %+v", i, image, want[i])
		}
		if image.DataURI && image.Bytes <= 0 {
			t.Fatalf("image %d has no byte count: %+v", i, image)
		}
	}
	if record.Images[0].SHA256 == record.Images[1].SHA256 {
		t.Fatal("distinct pictures share a digest")
	}

	// The record keeps no picture bytes and no URL text.
	_, _, raw := f.Raw("GET", fakeupstream.MultiImageRequestsPath, "", nil)
	if strings.Contains(string(raw), "base64") || strings.Contains(string(raw), "example.test") {
		t.Fatalf("the record leaks request content: %s", raw)
	}

	if record.AIModel != "" {
		t.Fatalf("a create without ai_model recorded %q", record.AIModel)
	}

	// A refused create (five pictures) is not recorded. A create from an input
	// task is not either, with or without image_urls: the page says
	// input_task_id wins, so its pictures are not what Meshy reads. The next
	// accepted picture create is recorded, in order, after the first, with
	// the ai_model it sent.
	if status, _, body := f.Do("POST", f.v1("/multi-image-to-3d"), key,
		map[string]any{"image_urls": []string{front, front, front, front, front}}); status != http.StatusBadRequest {
		t.Fatalf("five pictures = %d %v", status, body)
	}
	source := f.create("/text-to-image", map[string]any{"ai_model": "nano-banana-pro", "prompt": "p"})
	f.finish("/text-to-image", source, key)
	f.create("/multi-image-to-3d", map[string]any{"input_task_id": source})
	f.create("/multi-image-to-3d", map[string]any{"input_task_id": source, "image_urls": []string{left, front}})
	if got := f.multiImageRequests(); len(got) != 1 {
		t.Fatalf("an input_task_id create was recorded: %+v", got)
	}
	second := f.create("/multi-image-to-3d", map[string]any{"image_urls": []string{back, front}, "ai_model": "meshy-7.1"})
	records = f.multiImageRequests()
	if len(records) != 2 || records[1].TaskID != second || records[1].Sequence <= records[0].Sequence ||
		records[1].AIModel != "meshy-7.1" || len(records[1].Images) != 2 ||
		records[1].Images[0].SHA256 != digestOf(t, back) || records[1].Images[1].SHA256 != digestOf(t, front) {
		t.Fatalf("records after the second create = %+v", records)
	}

	// Single-image creates are not part of the record.
	f.create("/image-to-3d", map[string]any{"image_url": front})
	if got := f.multiImageRequests(); len(got) != 2 {
		t.Fatalf("an image-to-3d create was recorded: %+v", got)
	}

	// DELETE clears the record.
	status, _, _ = f.Raw("DELETE", fakeupstream.MultiImageRequestsPath, "", nil)
	if status != http.StatusNoContent {
		t.Fatalf("DELETE = %d", status)
	}
	if got := f.multiImageRequests(); len(got) != 0 {
		t.Fatalf("records after DELETE = %+v", got)
	}
}
