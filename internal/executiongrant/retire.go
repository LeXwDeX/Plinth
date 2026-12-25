package executiongrant

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// KeyRetirer denies the undecided or approved grant of an idempotency key and
// returns the status the grant then has, "" when the key has no grant.
type KeyRetirer interface {
	RetireExecutionGrantKey(ctx context.Context, ownerID, key string) (Status, error)
}

// RetireKey takes back the grant of an idempotency key, so its work can be
// prepared again under a new key without a second paid Task (#1358). Denied is
// the only answer that proves it: no Task was admitted with that grant, and the
// grant admits none as it stands. A claimed or bound grant is left alone and
// reported; "" means that the key never had a grant.
//
// The key itself is not closed: a person who asks again for a grant of the exact
// same frozen input, operation and key gets a new pending one (preparePending).
// The caller must therefore move its step to a new key and never ask for the old
// identity again. Whoever else did would still need a new decision for it, and
// the kernel refuses an outdated input.
func (s Service) RetireKey(ctx context.Context, ownerID, key string) (Status, error) {
	store, ok := s.Grants.(KeyRetirer)
	if !ok || ownerID == "" || key == "" {
		return "", ErrInvalid
	}
	return store.RetireExecutionGrantKey(ctx, ownerID, key)
}

// CurrentKey follows a key through the ones that replaced it: a key whose grant
// the system retired (AbandonedActor) is followed by the next one of its series.
// It returns the first key that is not retired, with its grant if it has one. A
// grant the person declined ends the series.
func CurrentKey(key string, grantByKey func(string) (Grant, bool, error)) (string, Grant, bool, error) {
	for attempt, current := 1, key; ; attempt++ {
		grant, found, err := grantByKey(current)
		if err != nil || !found || grant.Status != Denied || grant.DecidedBy != AbandonedActor {
			return current, grant, found, err
		}
		current = fmt.Sprintf("%s%s%d", key, ReplacedKeyMark, attempt)
	}
}

// PreviousKey is the key that a key CurrentKey found has replaced, "" for the
// first one of its series.
func PreviousKey(first, current string) string {
	number, replaced := strings.CutPrefix(current, first+ReplacedKeyMark)
	attempt, err := strconv.Atoi(number)
	if !replaced || err != nil || attempt < 1 {
		return ""
	}
	if attempt == 1 {
		return first
	}
	return fmt.Sprintf("%s%s%d", first, ReplacedKeyMark, attempt-1)
}

// ReplacedKeyMark separates a key from the number of its replacement.
const ReplacedKeyMark = "#"
