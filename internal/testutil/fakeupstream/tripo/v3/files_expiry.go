package tripov3

import (
	"time"
)

// Retention of the finished task's files (#836).
//
// The official task lifecycle page (read 2026-12-04) says task outputs are kept
// for 7 days. A finished task's object carries files_expire_at, "the deadline in
// ISO 8601 UTC", and for a task created on or after 2026-12-01 it is the UTC
// creation date plus 8 days at 00:00:00Z (at least 7 full days). Once it has
// passed, files_expired is true, the output field is omitted, GET /v3/tasks/{id}
// still answers 200 with the status and billing metadata intact, and the signed
// URLs stop working. The page says to rely on the returned files_expire_at
// rather than recompute the cutoff, and to check files_expired rather than
// output being null.
//
// No real poll sample carries either field (the committed samples predate the
// policy), so both are constructed from the page, not from a capture (register:
// tripo-v3/files-retention-fields, tripo-v3/files-expired and tripo-v3/files-gone). The drift tests hold every default poll to the real
// samples, so the fields appear only on a task whose creating request names one
// of the three words below.
//
//   - files-retention: a finished read shows files_expired false and the deadline.
//   - files-expired: the fake cannot wait seven days, so this word stands in for
//     the time. The first finished read answers a normal success (with the
//     retention fields) whose URLs no longer download, which is what a late
//     materialization sees, and every later read answers the expired object.
//   - files-gone: the task is first read after its retention ended (a service
//     that was down for a week), so even the first finished read answers the
//     expired object. A step that never reads a finished task before it
//     expires, such as a Rig Check, which completes at its first finished read,
//     can only meet the expiry this way (#861).
//
// A task whose files are gone is no source for a downstream endpoint: the page
// says its task_id is refused with HTTP 400 and code 2006 (register:
// tripo-v3/expired-source-2006, constructed; #847). The fake answers that at
// creation for a files-gone task and, for a files-expired one, from its second
// finished read on. The creation time (files_expire_at's date, and created_at
// and completed_at on the retention scenarios) comes from the fake's clock.
const (
	scenarioFilesRetention = "files-retention"
	scenarioFilesExpired   = "files-expired"
	scenarioFilesGone      = "files-gone"
)

// filesRetentionDays is the deadline offset the page gives: creation date + 8
// days at 00:00:00Z.
const filesRetentionDays = 8

// filesExpireAt is the deadline the page's formula gives for a task created at
// the given time.
func filesExpireAt(created time.Time) time.Time {
	created = created.UTC()
	return time.Date(created.Year(), created.Month(), created.Day()+filesRetentionDays, 0, 0, 0, 0, time.UTC)
}

// noteFinishedRead counts a finished read of the task and reports whether the
// files of a files-expired task are gone by it: every read after the first, or
// every read of a files-gone task.
func (h *handler) noteFinishedRead(t *task) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	t.finishedReads++
	return t.filesExpiring && (t.filesGone || t.finishedReads > 1)
}

// expiredSourceMessage is the message of the 2006 refusal of a source task
// whose files have expired. The code and the status are the page's; the text is
// the fake's own (the page gives none).
const expiredSourceMessage = "The task's files have expired"

// filesLost reports whether the files of a task are already gone at this
// moment: a files-gone task from the start, a files-expired one from its
// second finished read on. It only reads; a read of the task is what counts.
func (h *handler) filesLost(t *task) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return t.filesExpiring && (t.filesGone || t.finishedReads > 1)
}

// showRetention adds the retention fields to a finished task's poll body.
func (t *task) showRetention(data map[string]any, lost bool) {
	if !t.filesRetention {
		return
	}
	// The creation time the deadline is computed from, on the fake's clock: the
	// default polls keep the real samples' fixed timestamp, which a deadline
	// could not be read against (#847).
	for _, key := range []string{"created_at", "completed_at"} {
		if _, has := data[key]; has {
			data[key] = t.created.Format(time.RFC3339)
		}
	}
	if !lost {
		data["files_expired"] = false
		data["files_expire_at"] = filesExpireAt(t.created).Format(time.RFC3339)
		return
	}
	// A deadline that has passed: the creation day itself is before now.
	data["files_expired"] = true
	data["files_expire_at"] = time.Date(t.created.Year(), t.created.Month(), t.created.Day(), 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	delete(data, "output")
}
