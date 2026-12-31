package tripo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/upstreampool"
)

// TripoPoolName is the pool the shipped connection declares for texture,
// format-convert and refine (the official default holds five jobs across the
// three). The Adapter resolves an Offering's pool from that Offering's own
// declaration (#487); this constant only names the model-processing pool in
// tests and fixtures, it is not a value the Adapter hardcodes.
const TripoPoolName = "model-processing"

// defaultPoolQueuePoll is the fallback poll a queued round asks for when the
// connection does not declare queue_poll_seconds. The Schema value is the real
// source; this is only the code fallback. The upstream queue clock, not the job
// timeout, measures this wait (N1).
const defaultPoolQueuePoll = 2 * time.Second

// poolIDFor is the upstream pool an Offering's gated work draws slots from: the
// connection's conversion pool, since only the private format conversions are
// gated (#1439); for a public job that is itself counted, and shares its slot
// with its children, the pool that Offering declared, else the Adapter's default
// one (#487). Empty means no queueing, which is also what an unregistered pool
// resolves to.
func (a *Adapter) poolIDFor(offering generation.Offering) string {
	if a.conversionPoolID != "" && !poolCountsPublicJob(offering) {
		return a.conversionPoolID
	}
	if pool, ok := a.poolIDs[offering.ID]; ok {
		return pool
	}
	return a.poolID
}

// OfferingPool is the upstream pool name an Offering declared for its
// dispatches, empty when it declared none (#487). The assembly layer checks a
// declared name against the connection's registered pools at startup: a name
// nothing registers would silently queue nothing.
func OfferingPool(offering generation.Offering) (string, error) {
	var values map[string]json.RawMessage
	if len(offering.ProviderOptions) == 0 {
		return "", nil
	}
	if err := json.Unmarshal(offering.ProviderOptions, &values); err != nil {
		return "", err
	}
	raw, declared := values["pool"]
	if !declared {
		return "", nil
	}
	var name string
	if err := json.Unmarshal(raw, &name); err != nil {
		return "", err
	}
	return strings.TrimSpace(name), nil
}

// poolEnabled reports whether the offering's declared pool is registered with a
// positive limit. A pool the connection does not declare (or declares with limit
// 0) is not really enabled: gating children behind it would serialize or stall
// work against a queue that never admits them (#478).
func (a *Adapter) poolEnabled(offering generation.Offering) bool {
	poolID := a.poolIDFor(offering)
	if a.pool == nil || poolID == "" {
		return false
	}
	return a.pool.Enabled(a.poolHolder(offering, ""))
}

func (a *Adapter) poolHolder(offering generation.Offering, attempt generation.AttemptID) upstreampool.Holder {
	return upstreampool.Holder{
		Connection: offering.AdapterKey,
		Pool:       a.poolIDFor(offering),
		Attempt:    string(attempt),
	}
}

func (a *Adapter) touchPool(offering generation.Offering, attempt generation.AttemptID) {
	if a.poolEnabled(offering) {
		a.pool.Touch(a.poolHolder(offering, attempt))
	}
}

func (a *Adapter) acquirePool(
	ctx context.Context,
	offering generation.Offering,
	attempt generation.AttemptID,
) (upstreampool.Ticket, bool, time.Duration) {
	if !a.poolEnabled(offering) {
		return upstreampool.Ticket{}, true, 0
	}
	return a.pool.Acquire(ctx, a.poolHolder(offering, attempt))
}

func (a *Adapter) readoptPool(offering generation.Offering, attempt generation.AttemptID) {
	if a.poolEnabled(offering) {
		a.pool.Readopt(a.poolHolder(offering, attempt))
	}
}

func (a *Adapter) handoffPool(offering generation.Offering, attempt generation.AttemptID) {
	if a.poolEnabled(offering) {
		a.pool.Handoff(a.poolHolder(offering, attempt))
	}
}

func (a *Adapter) releasePool(offering generation.Offering, attempt generation.AttemptID) {
	if a.poolEnabled(offering) {
		a.pool.ReleaseHolder(a.poolHolder(offering, attempt))
	}
}

// poolCountsPublicJob reports whether a public job's own upstream work belongs
// to the shared pool. Those jobs are counted only (C3): Start registers them,
// Observe refreshes them and a terminal observation releases them. They are
// never blocked, because the public state machine has no "not dispatched, try
// later" exit.
func poolCountsPublicJob(offering generation.Offering) bool {
	return offering.Capability == generation.FormatConversion ||
		offering.Capability == generation.Retexture
}

// queuePoll is the configured poll a queued round uses for this offering's
// pool, or the code fallback.
func (a *Adapter) queuePoll(offering generation.Offering) time.Duration {
	if a.poolEnabled(offering) {
		if poll := a.pool.QueuePoll(offering.AdapterKey, a.poolIDFor(offering)); poll > 0 {
			return poll
		}
	}
	return defaultPoolQueuePoll
}

// poolQueueObservation marks a running observation as waiting for an upstream
// slot: it carries the upstream queue clock and a short poll, so the wait does
// not count toward the job timeout and reads as "queued", not as a failure.
func (a *Adapter) poolQueueObservation(
	observation generation.Observation,
	offering generation.Offering,
	wait time.Duration,
) generation.Observation {
	queuePoll := a.queuePoll(offering)
	if wait <= 0 || wait > queuePoll {
		wait = queuePoll
	}
	observation.PollAfter = wait
	observation.Queue = &generation.UpstreamQueue{}
	return observation
}

// poolFullRetryAfter reports an explicit code 2000 refusal (the account's
// concurrency pool is full) and its Retry-After. It is not a per-format rate
// limit: the caller releases its slot and queues again without spending the
// retry budget (C4).
func poolFullRetryAfter(err error) (time.Duration, bool) {
	if _, refused := explicitRateLimit(err); !refused {
		return 0, false
	}
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil {
		return 0, false
	}
	if provider.Failure.UpstreamCode != "2000" {
		return 0, false
	}
	return provider.Failure.RetryAfter, true
}

// terminalPhase reports whether an observation ends the attempt.
func terminalPhase(phase generation.UpstreamPhase) bool {
	switch phase {
	case generation.UpstreamCompleted, generation.UpstreamFailed, generation.UpstreamCanceled:
		return true
	default:
		return false
	}
}

// restoreConversionItem puts a format's entry back the way it was before a
// dispatch attempt that never reached the upstream (a full pool). An absent
// entry is removed again so the format still counts as unstarted.
func restoreConversionItem(
	conversions map[string]conversionItem,
	format string,
	previous conversionItem,
	existed bool,
) {
	if existed {
		conversions[format] = previous
		return
	}
	delete(conversions, format)
}
