package tripov3

import (
	"encoding/json"
	"maps"
)

// failOnceKey names a create request under task-failed-once, "" when its body
// cannot be encoded. Requests are told apart by endpoint and body without the
// source fields: a client that sends a step again uploads its picture again, so
// the file token is new while the request is the same.
func failOnceKey(path string, body map[string]any) string {
	kept := maps.Clone(body)
	delete(kept, "input")
	delete(kept, "inputs")
	encoded, err := json.Marshal(kept)
	if err != nil {
		return ""
	}
	return path + "\x00" + string(encoded)
}

// failsOnce reports whether the request named key is the first of its kind and
// records it. A request refused afterwards made no task: its caller deletes the
// record, so the next one still fails.
func (h *handler) failsOnce(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if key == "" || h.failedOnce[key] {
		return false
	}
	h.failedOnce[key] = true
	return true
}
