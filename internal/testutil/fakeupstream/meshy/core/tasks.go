package core

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// The v2 unified task route (docs.meshy.ai/api/v2 OpenAPI, read 2026-12-04):
// every v2 task is read and deleted on /v2/tasks/{id}, whatever endpoint
// created it, and answers one task object. Nothing here has been observed from
// the real service (constructed): the v2 text-to-3d create and the legacy read
// route were captured, the unified route was not. What the fake reproduces from
// the page:
//
//   - the thirteen keys every task object carries, all always present: a value
//     that does not exist yet is null, never 0 or ""; progress, created_at and
//     the rest follow the fixed sample values like the other routes;
//   - input is the request as sent (defaults are not filled in) and output is
//     null until the task succeeds; its keys are the kind's OutputKeys, and
//     texture_urls items carry all six maps, null for one the task did not make;
//   - expires_at is always null for the three Text to 3D types;
//   - preceding_tasks is the queue position while PENDING, else 0;
//   - task_error has all four keys (code and doc_url null when the error has no
//     public code);
//   - errors answer {type, code, message, doc_url}: 401 api_key_missing or
//     api_key_invalid, 404 task_not_found with the id in quotes, 409
//     task_in_progress on deleting a running task.
//
// A task whose kind declares no OutputKeys (a v1-only task of this fake) answers
// 404 here: the route serves no v2 body for it (only a v2 webhook delivers one,
// webhook.go).

// v1ResultKeys are the result keys of a v1 poll body copied into the output of
// the v2 object a v2 webhook delivers for a v1-route task (constructed).
var v1ResultKeys = []string{"model_urls", "thumbnail_url", "alpha_thumbnail_url", "texture_urls", "image_urls", "result", "seed"}

// failCoded writes the v2 error body.
func (e *engine) failCoded(w http.ResponseWriter, status int, typ, code, message string) {
	writeJSON(w, status, map[string]any{"type": typ, "code": code, "message": message, "doc_url": nil})
}

// authV2 answers the v2 401 unless the request carries a bearer key.
func (e *engine) authV2(w http.ResponseWriter, r *http.Request) bool {
	if fakeupstream.BearerKey(r) != "" {
		return true
	}
	if strings.TrimSpace(r.Header.Get("Authorization")) == "" {
		e.failCoded(w, http.StatusUnauthorized, "authentication_error", "api_key_missing", "Missing API key")
	} else {
		e.failCoded(w, http.StatusUnauthorized, "authentication_error", "api_key_invalid", "Invalid API key")
	}
	return false
}

// renderV2 writes the v2-shaped error of an injected scenario.
func (e *engine) renderV2(w http.ResponseWriter, _ *http.Request, scenario fakeupstream.Scenario) {
	switch scenario {
	case fakeupstream.ScenarioInsufficientBalance:
		e.failCoded(w, http.StatusPaymentRequired, "insufficient_credits", "insufficient_credits", "Insufficient funds")
	case fakeupstream.ScenarioKeyQuota:
		e.failCoded(w, http.StatusPaymentRequired, "insufficient_credits", "credit_limit_reached", "API key credit limit reached")
	case fakeupstream.ScenarioRateLimit:
		w.Header().Set("Retry-After", e.cfg.Env.RetryAfterSeconds())
		e.failCoded(w, http.StatusTooManyRequests, "rate_limited", "rate_limit_exceeded", "Rate limit exceeded.")
	case fakeupstream.ScenarioForbidden:
		e.failCoded(w, http.StatusForbidden, "permission_denied", "access_denied", "You aren't allowed to make this request")
	default:
		e.failCoded(w, http.StatusInternalServerError, "server_error", "internal_error", "Internal server error")
	}
}

// taskOf looks a task up for the unified route; one this engine cannot render
// is a 404 like a task of another account.
func (e *engine) taskOf(w http.ResponseWriter, r *http.Request) *task {
	id := r.PathValue("id")
	var t *task
	if validID(id) {
		t = e.cfg.Store.lookup(id)
	}
	if t == nil || len(t.kind.OutputKeys) == 0 {
		e.failCoded(w, http.StatusNotFound, "not_found", "task_not_found", fmt.Sprintf("Task %q not found", id))
		return nil
	}
	return t
}

func (e *engine) getTask(w http.ResponseWriter, r *http.Request) {
	if !e.authV2(w, r) || e.cfg.Env.Intercept(w, r, fakeupstream.PhaseRead, e.renderV2) {
		return
	}
	t := e.taskOf(w, r)
	if t == nil {
		return
	}
	store := e.cfg.Store
	store.mu.Lock()
	t.polls++
	n := t.polls
	store.mu.Unlock()
	status := e.statusAt(t, n)
	e.announce(r, t, status)
	if status == StatusPending || status == StatusInProgress {
		w.Header().Set("Retry-After", e.cfg.Env.PollRetryAfterSeconds())
	}
	writeJSON(w, http.StatusOK, e.unifiedBody(r, t, status))
}

func (e *engine) deleteTask(w http.ResponseWriter, r *http.Request) {
	if !e.authV2(w, r) || e.cfg.Env.Intercept(w, r, fakeupstream.PhaseRead, e.renderV2) {
		return
	}
	t := e.taskOf(w, r)
	if t == nil {
		return
	}
	if e.statusOf(t) == StatusInProgress {
		e.failCoded(w, http.StatusConflict, "conflict", "task_in_progress", "Task is IN_PROGRESS and cannot be deleted.")
		return
	}
	e.removeTask(w, t)
}

// unifiedBody is the v2 task object of a task in a status, built from the
// kind's poll body: the thirteen envelope keys plus input and output.
func (e *engine) unifiedBody(r *http.Request, t *task, status string) map[string]any {
	flat := e.pollBody(r, t, status)
	final := status == StatusSucceeded || status == StatusFailed || status == StatusCanceled
	body := map[string]any{
		"id": t.id, "type": t.typ, "status": status, "progress": flat["progress"],
		"created_at": sampleTimestamp, "started_at": nil, "finished_at": nil, "expires_at": nil,
		"preceding_tasks": json.Number("0"), "consumed_credits": flat["consumed_credits"],
		"task_error": nil, "input": echoInput(t.request), "output": nil,
	}
	if t.kind.TaskFields != nil {
		for key, value := range t.kind.TaskFields(t.request, status) {
			body[key] = value
		}
	}
	if status != StatusPending {
		body["started_at"] = sampleTimestamp
	}
	if status == StatusPending {
		body["preceding_tasks"] = json.Number("3")
		switch value := strings.TrimSpace(r.Header.Get(PrecedingTasksHeader)); {
		case value == "null":
			body["preceding_tasks"] = nil
		case value == "many":
			body["preceding_tasks"] = "many"
		case value != "":
			if count, err := strconv.ParseInt(value, 10, 64); err == nil && count >= 0 {
				body["preceding_tasks"] = json.Number(strconv.FormatInt(count, 10))
			}
		}
	}
	if final {
		body["finished_at"] = sampleTimestamp
	}
	// The links of the other types stop working three days after the task
	// finished; the three Text to 3D types have no expires_at.
	if status == StatusSucceeded && !strings.HasPrefix(t.typ, "text-to-3d") {
		body["expires_at"] = sampleTimestamp
	}
	if status == StatusFailed && t.failure != nil {
		taskError := map[string]any{"type": t.failure.Type, "code": nil, "message": t.failure.Message, "doc_url": nil}
		if t.failure.Code != "" {
			taskError["code"] = t.failure.Code
			taskError["doc_url"] = "https://docs.meshy.ai/en/api/v2/errors#" + strings.ReplaceAll(t.failure.Code, "_", "-")
		}
		body["task_error"] = taskError
	}
	if status == StatusSucceeded {
		output := map[string]any{}
		if len(t.kind.OutputKeys) == 0 {
			// A v1-route task delivered to a v2 webhook (webhook.go): its output
			// is constructed from the result keys its v1 poll body carries.
			for _, key := range v1ResultKeys {
				if value, has := flat[key]; has {
					output[key] = value
				}
			}
		}
		if t.kind.ResultOutput {
			// Rigging, Animation and Text to Motion keep their files in the object the
			// v1 body calls result; v2 returns null for a file that was not made, never "".
			if result, ok := flat["result"].(map[string]any); ok {
				output = nullEmpty(result).(map[string]any)
			}
		} else {
			for _, key := range t.kind.OutputKeys {
				value, has := flat[key]
				if !has {
					value = nil
				}
				output[key] = value
			}
		}
		if entries, ok := output["texture_urls"].([]any); ok {
			for _, value := range entries {
				if entry, ok := value.(map[string]any); ok {
					for _, key := range []string{"base_color", "metallic", "roughness", "normal", "metallic_roughness", "emission"} {
						if _, has := entry[key]; !has {
							entry[key] = nil
						}
					}
				}
			}
		} else if _, listed := output["texture_urls"]; listed {
			output["texture_urls"] = []any{}
		}
		if t.kind.OutputExtra != nil {
			for key, value := range t.kind.OutputExtra(t.request) {
				output[key] = value
			}
		}
		body["output"] = output
	}
	return body
}

// nullEmpty turns every empty string of a poll body value into null: the v2 task
// object says a value that does not exist is null, never "" (OpenAPI v2
// TaskBase, read 2026-12-09), where the v1 result keeps "" for a file that was
// not made (the processed_* keys of an Animation).
func nullEmpty(value any) any {
	switch typed := value.(type) {
	case string:
		if typed == "" {
			return nil
		}
	case map[string]any:
		for key, child := range typed {
			typed[key] = nullEmpty(child)
		}
	}
	return value
}

// echoInput is the input of a v2 task object: the request as sent, except that a
// model or image sent as a data URI comes back shortened to
// data:...;base64,[omitted ~N] (the page says it comes back as a short-lived link
// to Meshy's stored copy, or shortened when there is no copy; the fake keeps no
// copy). N is the size of the decoded file. Constructed from the TaskBase.input
// description of the OpenAPI v2 document, read 2026-12-09 (#946): the echo of a
// whole 70 MiB model would not be what the real service answers.
func echoInput(request map[string]any) map[string]any {
	out := fakeupstream.Clone(request)
	for field, value := range out {
		switch typed := value.(type) {
		case string:
			out[field] = shortenDataURI(typed)
		case []any:
			for index, item := range typed {
				if text, ok := item.(string); ok {
					typed[index] = shortenDataURI(text)
				}
			}
		}
	}
	return out
}

func shortenDataURI(value string) string {
	header, payload, found := strings.Cut(value, ",")
	if !strings.HasPrefix(value, "data:") || !found || !strings.HasSuffix(header, ";base64") {
		return value
	}
	// N is the decoded size: three bytes per four characters, less the padding.
	size := len(payload)/4*3 - (len(payload) - len(strings.TrimRight(payload, "=")))
	if size < 0 {
		size = 0
	}
	return header + ",[omitted ~" + strconv.Itoa(size) + "]"
}
