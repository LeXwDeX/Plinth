package agentparams

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

// OfferingSuccession names a retired Offering and the one that replaces it.
type OfferingSuccession struct{ Retired, Successor string }

// succession is how the person's values of retired Offerings are read (#1430).
type succession struct {
	links []OfferingSuccession
	// accept returns the value as the successor takes it, or false when the
	// successor does not declare the parameter for the person or refuses it.
	accept func(offeringID, name string, value json.RawMessage) (json.RawMessage, bool)
}

// CarryUserValues makes every read treat the person's values of a retired
// Offering as their values of its successor. It converts on read and stores
// nothing. What the person set or restored on the successor itself comes
// first; of several retired Offerings with one successor the later link comes
// first. The Agent's values are not carried. It is called once while the
// application is assembled.
func (s *Store) CarryUserValues(links []OfferingSuccession, accept func(offeringID, name string, value json.RawMessage) (json.RawMessage, bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.succession = &succession{links: links, accept: accept}
}

func (s *Store) withCarriedPins(state map[string]json.RawMessage) map[string]json.RawMessage {
	for key, value := range s.carriedPins(state) {
		state[key] = value
	}
	return state
}

// carriedPins returns the successor rows the retired Offerings' rows stand
// for, without those the person already has. A restored default is carried
// too: it keeps an older retired value and a session-wide one from applying.
func (s *Store) carriedPins(state map[string]json.RawMessage) map[string]json.RawMessage {
	if s.succession == nil || len(state) == 0 {
		return nil
	}
	carried, decided := map[string]json.RawMessage{}, map[string]bool{}
	for index := len(s.succession.links) - 1; index >= 0; index-- {
		link := s.succession.links[index]
		from, to := offeringPrefix(link.Retired, true), offeringPrefix(link.Successor, true)
		for key, value := range state {
			encoded, found := strings.CutPrefix(key, from)
			if !found || decided[to+encoded] {
				continue
			}
			if _, own := state[to+encoded]; own {
				continue
			}
			decided[to+encoded] = true
			name, err := base64.RawURLEncoding.DecodeString(encoded)
			if err != nil {
				continue
			}
			if accepted, ok := s.succession.accept(link.Successor, string(name), value); ok {
				carried[to+encoded] = accepted
			}
		}
	}
	return carried
}
