package tripov3

import (
	"encoding/json"
	"maps"
)

// failsOnce reports whether this create request is the first of its kind under
// task-failed-once. Requests are told apart by endpoint and body without the
// source fields: a client that sends a step again uploads its picture again, so
// the file token is new while the request is the same.
func (h *handler) failsOnce(path string, body map[string]any) bool {
	kept := maps.Clone(body)
	delete(kept, "input")
	delete(kept, "inputs")
	encoded, err := json.Marshal(kept)
	if err != nil {
		return false
	}
	key := path + "\x00" + string(encoded)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failedOnce[key] {
		return false
	}
	h.failedOnce[key] = true
	return true
}
