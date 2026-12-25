package agentparams

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// The scope remains the real session so session deletion removes these rows.
// Separate user/agent keys preserve harness priority across process restarts.
const offeringStatePrefix = "__offering_params_v1:"

func isOfferingStateKey(key string) bool { return strings.HasPrefix(key, offeringStatePrefix) }

func offeringPrefix(offeringID string, user bool) string {
	layer := "agent:"
	if user {
		layer = "user:"
	}
	return offeringStatePrefix + base64.RawURLEncoding.EncodeToString([]byte(offeringID)) + ":" + layer
}

// GetOffering returns legacy defaults overlaid by this exact offering only.
// Catalog defaults are deliberately not persisted by reads.
func (s *Store) GetOffering(scope, offeringID string) map[string]json.RawMessage {
	if offeringID == "" {
		return s.Get(scope)
	}
	state := s.rawParams(scope)
	out := offeringOverrides(state, offeringID)
	legacy := s.visibleParams(cloneParameterValues(state))
	for key, value := range legacy {
		if _, exists := out[key]; !exists && !offeringCleared(state, offeringID, key) {
			out[key] = value
		}
	}
	return out
}

// OfferingOverrides excludes legacy defaults, which the harness merges into
// Options for compatibility. It is consulted only when preparing a new input.
func (s *Store) OfferingOverrides(scope, offeringID string) map[string]json.RawMessage {
	state := s.rawParams(scope)
	out := offeringOverrides(state, offeringID)
	for name, value := range s.offeringStates(state, offeringID) {
		if value.Source == "default" {
			out[name] = json.RawMessage("null")
		}
	}
	return out
}

func offeringOverrides(state map[string]json.RawMessage, offeringID string) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage)
	if offeringID == "" {
		return out
	}
	for _, user := range []bool{false, true} {
		prefix := offeringPrefix(offeringID, user)
		for key, value := range state {
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(key, prefix))
			if err != nil || isPrivateAgentStateKey(string(decoded)) || isOfferingStateKey(string(decoded)) {
				continue
			}
			if len(value) > 0 && string(value) != "null" {
				out[string(decoded)] = append(json.RawMessage(nil), value...)
			}
		}
	}
	return out
}

func (s *Store) SetOffering(scope, offeringID string, params map[string]json.RawMessage) error {
	return s.setOffering(scope, offeringID, params, false, nil)
}

func (s *Store) SetUserOffering(scope, offeringID string, params map[string]json.RawMessage) error {
	return s.setOffering(scope, offeringID, params, true, nil)
}

func (s *Store) setOffering(scope, offeringID string, params map[string]json.RawMessage, user bool, reasons map[string]string) error {
	return s.setOfferings(scope, []offeringPatch{{id: offeringID, params: params, reasons: reasons}}, user)
}

// offeringPatch is one Offering's part of a write.
type offeringPatch struct {
	id      string
	params  map[string]json.RawMessage
	reasons map[string]string
	// family marks a model-family member's part of the person's write
	// (#759): a restore-default only clears the person's own value there
	// (the Agent's value and reason stay in force), and writes a tombstone
	// only where the person, a legacy session value or a value carried from
	// a retired Offering (#1430) had one.
	family bool
	// carried holds the rows a read adds from retired Offerings.
	carried map[string]json.RawMessage
}

// ErrParameterLimit wraps every refusal caused by the per-session row or byte
// bound, so a caller can tell a full session from an invalid write.
var ErrParameterLimit = errors.New("session parameter bound exceeded")

func limitError(message string) error { return fmt.Errorf("%s: %w", message, ErrParameterLimit) }

// SetUserOfferingFamily writes the person's panel values for the selected
// Offering and, as a model-family preference (#759), for its family members.
// The selected Offering is always written; the family is best effort. All
// parts are first tried as one atomic write; when that exceeds the session's
// bound, the selected Offering alone is written atomically and skipped is
// true, with no family member half written. Only an error for the selected
// Offering's own part (including its bound) is returned.
func (s *Store) SetUserOfferingFamily(scope, selected string, params map[string]json.RawMessage, family map[string]map[string]json.RawMessage) (skipped bool, err error) {
	parts := []offeringPatch{{id: selected, params: params}}
	ids := make([]string, 0, len(family))
	for id, values := range family {
		if id != selected && len(values) > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		parts = append(parts, offeringPatch{id: id, params: family[id], family: true})
	}
	err = s.setOfferings(scope, parts, true)
	if err == nil || len(parts) == 1 || !errors.Is(err, ErrParameterLimit) {
		return false, err
	}
	return true, s.setOfferings(scope, parts[:1], true)
}

// SetUserOfferings writes the person's values for several Offerings as one
// write (#759: a panel value for the selected Offering and its model family).
// Every part is admitted against the same bounded state and published in one
// PatchOfferingState, so either every Offering takes its part or, on any
// failure (an invalid key, the per-session key or byte bound, a concurrent
// change), none does and the error names the Offering that could not.
func (s *Store) SetUserOfferings(scope string, patches map[string]map[string]json.RawMessage) error {
	ids := make([]string, 0, len(patches))
	for id := range patches {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	parts := make([]offeringPatch, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, offeringPatch{id: id, params: patches[id]})
	}
	return s.setOfferings(scope, parts, true)
}

func (s *Store) setOfferings(scope string, patches []offeringPatch, user bool) error {
	for _, patch := range patches {
		if patch.id == "" {
			return errors.New("offering ID missing")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Read durable state under the write lock: patches never replace another
	// offering's values, and bounds apply after restart as well as in memory.
	current := make(map[string]json.RawMessage)
	var durable OfferingStatePersister
	var ownerID, subScope string
	if s.persister != nil {
		var ok bool
		ownerID, subScope, ok = splitScope(scope)
		if !ok {
			return errors.New("invalid offering parameter scope")
		}
		durable, ok = s.persister.(OfferingStatePersister)
		if !ok {
			return errors.New("atomic offering parameter persistence unavailable")
		}
		persisted, err := s.persister.LoadAgentState(ownerID, subScope)
		if err != nil {
			return err
		}
		current = cloneParameterValues(persisted)
	} else {
		for key, value := range s.scopes[scope] {
			current[key] = append(json.RawMessage(nil), value...)
		}
		for key, value := range s.userOverrides[scope] {
			current[key] = append(json.RawMessage(nil), value...)
		}
	}
	if s.scopes[scope] == nil && len(s.scopes) >= maxScopes {
		return errors.New("offering parameter scope limit exceeded")
	}
	expected := cloneParameterValues(current)
	accepted := make(map[string]json.RawMessage)
	var deleted []string
	// Admission works on a copy: a failing part returns before anything is
	// persisted or published, so earlier parts are discarded with it.
	rows, bytes := s.limitsLocked()
	carried := s.carriedPins(current)
	for _, patch := range patches {
		patch.carried = carried
		if err := admitOfferingPatch(current, accepted, &deleted, patch, user, rows, bytes); err != nil {
			if len(patches) > 1 {
				return fmt.Errorf("offering %s: %w", patch.id, err)
			}
			return err
		}
	}
	// Persist the complete patch before publishing its in-memory view. The
	// expected state also fences concurrent writers across Store instances.
	if durable != nil {
		if err := durable.PatchOfferingState(ownerID, subScope, expected, accepted, deleted); err != nil {
			return err
		}
	}
	s.scopes[scope] = current
	return nil
}

// admitOfferingPatch applies one Offering's part to current within the
// bounds, recording the rows to upsert and delete.
func admitOfferingPatch(current, accepted map[string]json.RawMessage, deletedRows *[]string, patch offeringPatch, user bool, maxKeysPerScope, maxScopeBytes int) error {
	offeringID, params, reasons := patch.id, patch.params, patch.reasons
	deleted := *deletedRows
	defer func() { *deletedRows = deleted }()
	prefix := offeringPrefix(offeringID, user)
	// Restore-defaults first, then by name: a part that clears one value and
	// sets another is judged the same way every time, the clear making room
	// before the new value is weighed against the bound.
	names := make([]string, 0, len(params))
	for name := range params {
		names = append(names, name)
	}
	restore := func(value json.RawMessage) bool { return len(value) == 0 || string(value) == "null" }
	sort.Slice(names, func(i, j int) bool {
		if ri, rj := restore(params[names[i]]), restore(params[names[j]]); ri != rj {
			return ri
		}
		return names[i] < names[j]
	})
	for _, name := range names {
		value := params[name]
		if name == "" || isPrivateAgentStateKey(name) || isOfferingStateKey(name) {
			return errors.New("invalid offering parameter key")
		}
		key := prefix + base64.RawURLEncoding.EncodeToString([]byte(name))
		if len(key) > maxValueKeyBytes || len(value) > maxValueKeyBytes || (len(value) > 0 && !json.Valid(value)) {
			return errors.New("invalid offering parameter value")
		}
		if (len(value) == 0 || string(value) == "null") && patch.family {
			// A family member's restore-default clears the person's value
			// only. The tombstone is written where the person had a value, or a
			// legacy session value or one carried from a retired Offering would
			// otherwise apply; the member's Agent value and reason stay.
			old, pinned := current[key]
			_, legacy := current[name]
			_, carried := patch.carried[key]
			if (pinned && string(old) == "null") || (!pinned && !legacy && !carried) {
				continue // already cleared, or nothing of the person's to clear
			}
			current[key] = json.RawMessage("null")
			if !pinned && len(current) > maxKeysPerScope {
				delete(current, key)
				return limitError("offering parameter key limit exceeded")
			}
			// A tombstone that replaces the person's own value (at most three
			// bytes more than a one-byte value such as `1`) is always admitted,
			// so a session already over a lowered bound can still be cleared.
			// Only a new row over a legacy value is weighed against the bound.
			if !pinned && totalBytes(current) > maxScopeBytes {
				delete(current, key)
				return limitError("offering parameter byte limit exceeded")
			}
			accepted[key] = current[key]
			continue
		}
		if len(value) == 0 || string(value) == "null" {
			// A bounded null tombstone suppresses this offering's legacy
			// fallback, while allowing the next Agent suggestion in auto mode.
			if _, exists := current[key]; !user && !exists && len(current) >= maxKeysPerScope {
				return limitError("offering parameter key limit exceeded")
			}
			if user {
				// The tombstone also clears this name's Agent value and reason
				// (below), so it is judged by the state it leaves: a restore that
				// adds no row, and replaces a value row of this name (the person's
				// or the Agent's, at most a few bytes more than a short value such
				// as `1`) or does not grow the bytes, is admitted over a lowered
				// bound.
				before, beforeRows := totalBytes(current), len(current)
				old, existed := current[key]
				agentKey := offeringPrefix(offeringID, false) + base64.RawURLEncoding.EncodeToString([]byte(name))
				reasonKey := offeringReasonKey(offeringID, name)
				oldAgent, hadAgent := current[agentKey]
				oldReason, hadReason := current[reasonKey]
				current[key] = json.RawMessage("null")
				delete(current, agentKey)
				delete(current, reasonKey)
				refused := ""
				if len(current) > maxKeysPerScope && len(current) > beforeRows {
					refused = "offering parameter key limit exceeded"
				} else if after := totalBytes(current); after > maxScopeBytes && after > before && !existed && !hadAgent {
					refused = "offering parameter byte limit exceeded"
				}
				if refused != "" {
					if existed {
						current[key] = old
					} else {
						delete(current, key)
					}
					if hadAgent {
						current[agentKey] = oldAgent
					}
					if hadReason {
						current[reasonKey] = oldReason
					}
					return limitError(refused)
				}
				accepted[key] = current[key]
			} else {
				delete(current, key)
				deleted = append(deleted, key)
			}
			reasonKey := offeringReasonKey(offeringID, name)
			delete(current, reasonKey)
			deleted = append(deleted, reasonKey)
			// Clearing a harness override must not resurrect an older agent value.
			if user {
				agentKey := offeringPrefix(offeringID, false) + base64.RawURLEncoding.EncodeToString([]byte(name))
				delete(current, agentKey)
				deleted = append(deleted, agentKey)
			}
			continue
		}
		old, exists := current[key]
		if !exists && len(current) >= maxKeysPerScope {
			return limitError("offering parameter key limit exceeded")
		}
		current[key] = append(json.RawMessage(nil), value...)
		if totalBytes(current) > maxScopeBytes {
			if exists {
				current[key] = old
			} else {
				delete(current, key)
			}
			return limitError("offering parameter byte limit exceeded")
		}
		reasonKey := offeringReasonKey(offeringID, name)
		if !user && strings.TrimSpace(reasons[name]) != "" {
			encoded, _ := json.Marshal(strings.TrimSpace(reasons[name]))
			oldReason, hadReason := current[reasonKey]
			current[reasonKey] = encoded
			if len(encoded) > maxValueKeyBytes || len(current) > maxKeysPerScope || totalBytes(current) > maxScopeBytes {
				// A reason and its value are one suggestion. Preserve the old
				// pair if the bounded store cannot accept the new pair.
				if exists {
					current[key] = old
				} else {
					delete(current, key)
				}
				if hadReason {
					current[reasonKey] = oldReason
				} else {
					delete(current, reasonKey)
				}
				return limitError("offering parameter reason limit exceeded")
			}
			accepted[reasonKey] = encoded
		} else if !patch.family {
			// A family member's value only overrides the Agent's on that shape;
			// the Agent's value stays and so does its reason (#759), so a later
			// family restore-default shows the Agent's value with its reason.
			delete(current, reasonKey)
			deleted = append(deleted, reasonKey)
		}
		accepted[key] = current[key]
	}
	return nil
}

// ParameterState is a projection of the existing user/Agent layers, not a
// second store. Default means no user pin and no current Agent suggestion.
type ParameterState struct {
	Value  json.RawMessage `json:"value,omitempty"`
	Source string          `json:"source"`
	Reason string          `json:"reason,omitempty"`
}

func offeringReasonKey(id, name string) string {
	return offeringStatePrefix + base64.RawURLEncoding.EncodeToString([]byte(id)) + ":reason:" + base64.RawURLEncoding.EncodeToString([]byte(name))
}
func offeringCleared(state map[string]json.RawMessage, id, name string) bool {
	return string(state[offeringPrefix(id, true)+base64.RawURLEncoding.EncodeToString([]byte(name))]) == "null"
}
func (s *Store) SetAgentOffering(scope, id string, values map[string]json.RawMessage, reasons map[string]string) error {
	return s.setOffering(scope, id, values, false, reasons)
}
func (s *Store) OfferingStates(scope, id string) map[string]ParameterState {
	return s.offeringStates(s.rawParams(scope), id)
}
func (s *Store) offeringStates(state map[string]json.RawMessage, id string) map[string]ParameterState {
	out := map[string]ParameterState{}
	for name, value := range s.visibleParams(cloneParameterValues(state)) {
		if !offeringCleared(state, id, name) {
			out[name] = ParameterState{Value: append(json.RawMessage(nil), value...), Source: "user"}
		}
	}
	for _, user := range []bool{false, true} {
		prefix := offeringPrefix(id, user)
		for key, value := range state {
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(key, prefix))
			if err != nil {
				continue
			}
			name := string(decoded)
			if isPrivateAgentStateKey(name) || isOfferingStateKey(name) {
				continue
			}
			if string(value) == "null" {
				if _, exists := out[name]; !exists {
					out[name] = ParameterState{Source: "default"}
				}
				continue
			}
			source := "agent"
			reason := ""
			if user {
				source = "user"
			} else {
				_ = json.Unmarshal(state[offeringReasonKey(id, name)], &reason)
			}
			out[name] = ParameterState{Value: append(json.RawMessage(nil), value...), Source: source, Reason: reason}
		}
	}
	return out
}
func cloneParameterValues(in map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(in))
	for k, v := range in {
		out[k] = append(json.RawMessage(nil), v...)
	}
	return out
}

// OfferingIDs lists, sorted, the Offerings this scope holds a per-Offering
// value for (the person's or the Agent's, including a cleared one), so a
// reader can report the session's parameters without knowing in advance
// which Offerings the person opened (#564).
func (s *Store) OfferingIDs(scope string) []string {
	seen := map[string]bool{}
	for key := range s.rawParams(scope) {
		if !isOfferingStateKey(key) {
			continue
		}
		encoded, _, found := strings.Cut(strings.TrimPrefix(key, offeringStatePrefix), ":")
		if !found {
			continue
		}
		decoded, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil || len(decoded) == 0 {
			continue
		}
		seen[string(decoded)] = true
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// OfferingStatesExcept is OfferingStates with the person's pins of the named
// parameters left out (#586): a value the person may no longer set (an old
// panel image count) neither applies nor hides the Agent's own value for the
// same parameter, which then shows as the Agent's. The stored rows are left
// in place.
func (s *Store) OfferingStatesExcept(scope, id string, retired func(name string) bool) map[string]ParameterState {
	return s.offeringStates(withoutUserPins(s.rawParams(scope), id, retired), id)
}

// OfferingOverridesExcept is OfferingOverrides with the same pins left out.
func (s *Store) OfferingOverridesExcept(scope, id string, retired func(name string) bool) map[string]json.RawMessage {
	state := withoutUserPins(s.rawParams(scope), id, retired)
	out := offeringOverrides(state, id)
	for name, value := range s.offeringStates(state, id) {
		if value.Source == "default" {
			out[name] = json.RawMessage("null")
		}
	}
	return out
}

// withoutUserPins drops, from a copy of the raw state, the person's layer of
// one Offering and the session-wide values (read as the person's) for each
// retired name.
func withoutUserPins(state map[string]json.RawMessage, id string, retired func(name string) bool) map[string]json.RawMessage {
	if retired == nil {
		return state
	}
	state = cloneParameterValues(state)
	prefix := offeringPrefix(id, true)
	for key := range state {
		name := key
		if strings.HasPrefix(key, prefix) {
			decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(key, prefix))
			if err != nil {
				continue
			}
			name = string(decoded)
		} else if isOfferingStateKey(key) {
			continue
		}
		if retired(name) {
			delete(state, key)
		}
	}
	return state
}
