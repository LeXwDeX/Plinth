package fakeupstream

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

// #752: the multi-image record is bounded like the chat record; older
// requests fall off and the sequence keeps counting.
func TestMultiImageRequestRecordIsBounded(t *testing.T) {
	env := NewEnv(Config{})
	for i := 0; i < multiImageRequestRecords+5; i++ {
		env.RecordMultiImageRequest(fmt.Sprintf("task-%d", i), "", []any{"https://example.test/a.png"})
	}
	records := env.MultiImageRequests()
	if len(records) != multiImageRequestRecords {
		t.Fatalf("kept %d records", len(records))
	}
	if records[0].TaskID != "task-5" || records[0].Sequence != 6 ||
		records[len(records)-1].Sequence != multiImageRequestRecords+5 {
		t.Fatalf("oldest %+v, newest %+v", records[0], records[len(records)-1])
	}
	env.ResetMultiImageRequests()
	if got := env.MultiImageRequests(); got == nil || len(got) != 0 {
		t.Fatalf("after reset = %#v", got)
	}
	env.RecordMultiImageRequest("after", "meshy-7.1", []any{"data:image/png;base64,AAEC"})
	got := env.MultiImageRequests()
	if len(got) != 1 || got[0].Sequence != multiImageRequestRecords+6 || got[0].AIModel != "meshy-7.1" ||
		got[0].Images[0].Bytes != 3 || !got[0].Images[0].DataURI || got[0].Images[0].Invalid {
		t.Fatalf("after reset and record = %+v", got)
	}
}

// An entry that is not a string, or a data: URI that the create validation's
// own reading (a base64 payload after ";base64,") cannot decode, is marked
// invalid and carries no digest; a URL is digested as text.
func TestMultiImageRequestRecordMarksInvalidEntries(t *testing.T) {
	env := NewEnv(Config{})
	url := "https://example.test/a.png"
	env.RecordMultiImageRequest("t", "", []any{
		"data:image/png;base64,!!!",
		"data:image/png,AAEC",
		42.0,
		nil,
		url,
	})
	images := env.MultiImageRequests()[0].Images
	if len(images) != 5 {
		t.Fatalf("images = %+v", images)
	}
	for i := 0; i < 4; i++ {
		if !images[i].Invalid || images[i].SHA256 != "" || images[i].Bytes != 0 || images[i].Index != i {
			t.Fatalf("entry %d should be invalid: %+v", i, images[i])
		}
	}
	if !images[0].DataURI || !images[1].DataURI || images[2].DataURI || images[3].DataURI {
		t.Fatalf("data_uri flags = %+v", images)
	}
	sum := sha256.Sum256([]byte(url))
	if images[4].Invalid || images[4].DataURI || images[4].SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("url entry = %+v", images[4])
	}
}
