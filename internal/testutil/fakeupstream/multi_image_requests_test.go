package fakeupstream

import (
	"fmt"
	"testing"
)

// #752: the multi-image record is bounded like the chat record; older
// requests fall off and the sequence keeps counting.
func TestMultiImageRequestRecordIsBounded(t *testing.T) {
	env := NewEnv(Config{})
	for i := 0; i < multiImageRequestRecords+5; i++ {
		env.RecordMultiImageRequest(fmt.Sprintf("task-%d", i), []string{"https://example.test/a.png"})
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
	env.RecordMultiImageRequest("after", []string{"data:image/png;base64,AAEC"})
	got := env.MultiImageRequests()
	if len(got) != 1 || got[0].Sequence != multiImageRequestRecords+6 || got[0].Images[0].Bytes != 3 || !got[0].Images[0].DataURI {
		t.Fatalf("after reset and record = %+v", got)
	}
}
