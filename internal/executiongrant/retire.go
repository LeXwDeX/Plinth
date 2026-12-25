package executiongrant

import (
	"context"
	"fmt"
)

// KeyRetirer denies the undecided or approved grant of an idempotency key and
// returns the status the grant then has, "" when the key has no grant.
type KeyRetirer interface {
	RetireExecutionGrantKey(ctx context.Context, ownerID, key string) (Status, error)
}

// RetireKey makes an idempotency key unusable, so its work can be prepared
// again under a new key without a second paid Task (#1358). Denied is the only
// answer that proves it: no Task was admitted with the key's grant and none can
// be. A claimed or bound grant is left alone and reported; "" means that the
// key never had a grant.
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

// ReplacedKeyMark separates a key from the number of its replacement.
const ReplacedKeyMark = "#"
