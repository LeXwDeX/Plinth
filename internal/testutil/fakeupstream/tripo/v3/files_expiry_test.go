package tripov3

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// The retention fields of the task object (#836). The official task lifecycle
// page (read 2026-12-04) says a finished task's files are kept for 7 days:
// files_expire_at is the deadline (ISO 8601 UTC, the creation date plus 8 days
// at 00:00:00Z), and once it has passed files_expired is true and the output
// field is omitted from the V3 response.
func TestFilesRetentionFields(t *testing.T) {
	t.Run("a finished task shows files_expired false and the deadline", func(t *testing.T) {
		f := newFixture(t, fakeupstream.Config{})
		id := f.create("/generation/text-to-model", textBody(), "fake-files-retention")
		before := time.Now().UTC()
		_, body := f.finish(id, "fake-files-retention")
		if expired, ok := field(t, body, "data", "files_expired").(bool); !ok || expired {
			t.Fatalf("files_expired = %v, want false", field(t, body, "data", "files_expired"))
		}
		raw, _ := field(t, body, "data", "files_expire_at").(string)
		deadline, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			t.Fatalf("files_expire_at %q: %v", raw, err)
		}
		// (UTC creation date + 8 days) at 00:00:00Z: at least 7 full days of retention.
		want := time.Date(before.Year(), before.Month(), before.Day()+8, 0, 0, 0, 0, time.UTC)
		if !deadline.Equal(want) && !deadline.Equal(want.AddDate(0, 0, 1)) {
			t.Fatalf("files_expire_at = %s, want %s (the creation date plus 8 days)", raw, want.Format(time.RFC3339))
		}
		if deadline.Sub(before) < 7*24*time.Hour {
			t.Fatalf("files_expire_at %s keeps the files less than 7 days", raw)
		}
	})
	t.Run("tasks that are not finished carry no retention fields", func(t *testing.T) {
		f := newFixture(t, fakeupstream.Config{})
		id := f.create("/generation/text-to-model", textBody(), "fake-files-retention")
		_, _, queued := f.do(http.MethodGet, "/tasks/"+id, "fake-files-retention", nil)
		data, _ := queued["data"].(map[string]any)
		for _, name := range []string{"files_expired", "files_expire_at"} {
			if _, has := data[name]; has {
				t.Fatalf("a %v task shows %s", data["status"], name)
			}
		}
	})
}

// The files-expired scenario is the fake's constructed account of a result lost
// to the retention period: the first finished read hands out URLs that no longer
// download, and every later read answers files_expired true with no output.
func TestFilesExpiredScenario(t *testing.T) {
	const expiring = "fake-files-expired"
	t.Run("first read has URLs that fail, later reads report the expiry", func(t *testing.T) {
		f := newFixture(t, fakeupstream.Config{})
		id := f.create("/generation/text-to-model", textBody(), expiring)
		_, first := f.finish(id, expiring)
		if expired, _ := field(t, first, "data", "files_expired").(bool); expired {
			t.Fatal("the first finished read is already expired")
		}
		status, _, raw := f.download(f.outputURL(first, "model_url"))
		if status != http.StatusForbidden || !strings.Contains(string(raw), "<Code>AccessDenied</Code>") {
			t.Fatalf("download of an expired task's URL = %d %s", status, raw)
		}
		_, _, again := f.do(http.MethodGet, "/tasks/"+id, expiring, nil)
		data, _ := again["data"].(map[string]any)
		if data["status"] != statusSuccess {
			t.Fatalf("status = %v, billing metadata and status stay (task lifecycle page)", data["status"])
		}
		if expired, ok := data["files_expired"].(bool); !ok || !expired {
			t.Fatalf("files_expired = %v, want true", data["files_expired"])
		}
		if _, has := data["output"]; has {
			t.Fatal("an expired task still has output")
		}
		raw2, _ := data["files_expire_at"].(string)
		deadline, err := time.Parse(time.RFC3339, raw2)
		if err != nil || !deadline.Before(time.Now()) {
			t.Fatalf("files_expire_at = %q (err %v), want a time already passed", raw2, err)
		}
	})
	t.Run("other tasks of the same fake are unaffected", func(t *testing.T) {
		f := newFixture(t, fakeupstream.Config{})
		id := f.create("/generation/text-to-model", textBody(), key)
		_, _ = f.finish(id, key)
		_, _, again := f.do(http.MethodGet, "/tasks/"+id, key, nil)
		data, _ := again["data"].(map[string]any)
		for _, name := range []string{"files_expired", "files_expire_at"} {
			if _, has := data[name]; has {
				t.Fatalf("a task without the scenario shows %s: the default poll keeps the real sample's keys", name)
			}
		}
		if _, has := data["output"]; !has {
			t.Fatal("a normal task lost its output")
		}
	})
}

// The files-gone scenario is a task first read after its retention ended: the
// first finished read already answers files_expired true with no output, and no
// artifact URL is ever handed out (#861).
func TestFilesGoneScenario(t *testing.T) {
	const gone = "fake-files-gone"
	f := newFixture(t, fakeupstream.Config{})
	id := f.create("/generation/text-to-model", textBody(), gone)
	_, first := f.finish(id, gone)
	data, _ := first["data"].(map[string]any)
	if data["status"] != statusSuccess {
		t.Fatalf("status = %v, billing metadata and status stay (task lifecycle page)", data["status"])
	}
	if expired, ok := data["files_expired"].(bool); !ok || !expired {
		t.Fatalf("files_expired = %v, want true on the first finished read", data["files_expired"])
	}
	if _, has := data["output"]; has {
		t.Fatal("a task whose files are gone still has output")
	}
	raw, _ := data["files_expire_at"].(string)
	if deadline, err := time.Parse(time.RFC3339, raw); err != nil || !deadline.Before(time.Now()) {
		t.Fatalf("files_expire_at = %q (err %v), want a time already passed", raw, err)
	}
	// Every later read stays expired: no URL is handed out after the first one.
	_, _, again := f.do(http.MethodGet, "/tasks/"+id, gone, nil)
	againData, _ := again["data"].(map[string]any)
	if expired, _ := againData["files_expired"].(bool); !expired || againData["output"] != nil {
		t.Fatalf("a later read of a task whose files are gone = %v", againData)
	}
	// The files themselves are gone too: a direct request for one is refused.
	status, _, body := f.download(f.base() + "/artifacts/" + id + "/model.glb")
	if status != http.StatusForbidden || !strings.Contains(string(body), "<Code>AccessDenied</Code>") {
		t.Fatalf("download of a gone task's file = %d %s", status, body)
	}
	// A task not created under the scenario keeps its first finished read.
	other := f.create("/generation/text-to-model", textBody(), key)
	_, normal := f.finish(other, key)
	if normalData, _ := normal["data"].(map[string]any); normalData["output"] == nil {
		t.Fatal("a normal task lost its output")
	}
}

// The official task lifecycle page (read 2026-12-04) says a task_id whose files
// have expired, passed to a downstream conversion or processing endpoint, is
// refused with HTTP 400 and code 2006 (#847). A task that still holds its files
// (an ordinary one, one that only shows the retention fields, a files-expired
// task before its expired read) is accepted as before.
func TestExpiredSourceTaskIsRefusedByDownstreamEndpoints(t *testing.T) {
	downstream := map[string]map[string]any{
		"/animations/rig-check": {},
		"/animations/rig":       {"model": "v3.0-20260909"},
		"/models/convert":       {"format": "GLTF"},
		"/mesh/decimate":        decimateSampleRequest("SOURCE"),
		"/mesh/segment":         {"model": "v2.0-20260430"},
		"/models/texture":       {"model": "v3.5-20260815"},
	}
	post := func(f *fixture, path, source string) (int, map[string]any) {
		body := map[string]any{"input": source}
		for name, value := range downstream[path] {
			body[name] = value
		}
		if path == "/mesh/decimate" {
			body = decimateSampleRequest(source)
		}
		status, _, response := f.do(http.MethodPost, path, key, body)
		return status, response
	}
	for path := range downstream {
		t.Run(path, func(t *testing.T) {
			f := newFixture(t, fakeupstream.Config{})
			gone := f.create("/generation/text-to-model", textBody(), "fake-files-gone")
			f.finish(gone, "fake-files-gone")
			status, response := post(f, path, gone)
			if status != http.StatusBadRequest || field(t, response, "code") != float64(2006) {
				t.Fatalf("a files-gone source = %d %v, want 400 with code 2006", status, response)
			}

			// files-expired: the first finished read still holds the files, every
			// later read does not; the source is refused only from then on.
			expiring := f.create("/generation/text-to-model", textBody(), "fake-files-expired")
			f.finish(expiring, "fake-files-expired")
			if status, response := post(f, path, expiring); status != http.StatusOK {
				t.Fatalf("a files-expired source before its expired read = %d %v", status, response)
			}
			f.do(http.MethodGet, "/tasks/"+expiring, "fake-files-expired", nil)
			if status, response := post(f, path, expiring); status != http.StatusBadRequest || field(t, response, "code") != float64(2006) {
				t.Fatalf("a files-expired source after its expired read = %d %v, want 400 with code 2006", status, response)
			}

			// A task that only shows the retention fields, and an ordinary one, keep their files.
			for _, word := range []string{"fake-files-retention", key} {
				source := f.create("/generation/text-to-model", textBody(), word)
				f.finish(source, word)
				f.do(http.MethodGet, "/tasks/"+source, word, nil)
				if status, response := post(f, path, source); status != http.StatusOK {
					t.Fatalf("a source created as %s = %d %v", word, status, response)
				}
			}
		})
	}
}

// The deadline and the creation time the fake reports come from the fake's own
// clock (fakeupstream.Config.Now), not from the wall clock, so a test that
// injects a clock gets the same window every day (#847). The task object's
// created_at agrees with the date the deadline was computed from.
func TestRetentionFieldsFollowTheFakesClock(t *testing.T) {
	now := time.Date(2030, time.March, 3, 10, 30, 0, 0, time.UTC)
	f := newFixture(t, fakeupstream.Config{Now: func() time.Time { return now }})
	id := f.create("/generation/text-to-model", textBody(), "fake-files-retention")
	// Every poll of the task, not only the finished one, names the same creation time.
	_, _, queued := f.do(http.MethodGet, "/tasks/"+id, "fake-files-retention", nil)
	if got := field(t, queued, "data", "status"); got != "queued" {
		t.Fatalf("first poll status = %v, want queued", got)
	}
	if got, has := queued["data"].(map[string]any)["created_at"]; !has || got != "2030-03-03T10:30:00Z" {
		t.Fatalf("queued created_at = %v (present %v), want the task's creation time", got, has)
	}
	_, body := f.finish(id, "fake-files-retention")
	if got := field(t, body, "data", "files_expire_at"); got != "2030-03-11T00:00:00Z" {
		t.Fatalf("files_expire_at = %v, want the injected creation date plus 8 days", got)
	}
	if got := field(t, body, "data", "created_at"); got != "2030-03-03T10:30:00Z" {
		t.Fatalf("created_at = %v, want the task's creation time (the deadline is computed from it)", got)
	}
	gone := f.create("/generation/text-to-model", textBody(), "fake-files-gone")
	_, goneBody := f.finish(gone, "fake-files-gone")
	if got := field(t, goneBody, "data", "files_expire_at"); got != "2030-03-03T00:00:00Z" {
		t.Fatalf("an expired task's files_expire_at = %v, want the start of the creation day", got)
	}
}
