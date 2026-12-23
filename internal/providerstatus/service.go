// Package providerstatus answers how the generation providers are doing now
// (#1263): per Catalog provider, the Tasks waiting and executing over the whole
// platform, the failure rate of the Tasks that ended recently, and the state
// that follows. It is a read model: it never changes a Task and limits nothing,
// and its answer names providers only, never a person, a Task or a connection.
package providerstatus

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// The states of a provider. The Product Schema owns their labels
// (ui.workspace.provider_status.state.*) and the policy that separates the
// first two.
const (
	StateNormal = "normal"
	// StateAbnormal: enough Tasks ended in the window, and too many failed.
	StateAbnormal = "abnormal"
	// StateUnavailable: no Offering of the provider can run now.
	StateUnavailable = "unavailable"
)

// Counts is one provider's Tasks of every owner. Each Task is counted once,
// by its own state: the retries inside it are Attempts and do not appear, and
// a canceled Task is in none of them.
type Counts struct {
	// Queued waits for a worker, a retry, the upstream's rate limit or in the
	// upstream's own queue; Running is every other Task that has not ended.
	Queued, Running int
	// Succeeded and Failed ended in the window asked for. UserFailed is the
	// part of Failed whose failure class was asked for as the person's own.
	Succeeded, Failed, UserFailed int
}

// Source reads the Task facts. Tasks that name no provider are counted under
// the empty key.
type Source interface {
	ProviderTaskCounts(ctx context.Context, since time.Time, userFailures []generation.FailureClass) (map[string]Counts, error)
}

// Offerings is the generation module's view of the Catalog.
type Offerings interface {
	OfferingsShared(capability generation.Capability) []generation.Offering
	OfferingRunnable(offering generation.Offering) bool
}

// Provider is one row. FailureRate is nil when no Task ended in the window.
type Provider struct {
	ID          string
	Name        string
	State       string
	Queued      int
	Running     int
	FailureRate *float64
}

// Snapshot is the answer to every caller until the policy's cache time passes.
// It is shared: callers must not change it.
type Snapshot struct {
	WindowSeconds int
	Providers     []Provider
}

type Config struct {
	Policy catalog.ProviderStatusSchema
	// Clock is the time source; nil means time.Now.
	Clock func() time.Time
	// Logger is nil for slog.Default().
	Logger *slog.Logger
}

type Service struct {
	source    Source
	offerings Offerings
	policy    catalog.ProviderStatusSchema
	clock     func() time.Time
	logger    *slog.Logger
	// unattributed is the last logged count of Tasks without a provider. Only
	// the one running read uses it.
	unattributed Counts

	mu      sync.Mutex
	kept    *Snapshot
	expires time.Time
	running *flight
}

type flight struct {
	done     chan struct{}
	snapshot *Snapshot
	err      error
}

func New(source Source, offerings Offerings, config Config) (*Service, error) {
	if source == nil || offerings == nil {
		return nil, errors.New("providerstatus: source and offerings are required")
	}
	if err := config.Policy.Validate(); err != nil {
		return nil, err
	}
	clock := config.Clock
	if clock == nil {
		clock = time.Now
	}
	logger := config.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{source: source, offerings: offerings, policy: config.Policy, clock: clock, logger: logger}, nil
}

// Snapshot returns the kept answer, or reads a new one. However many callers
// ask at once, one read runs, and it is not cut short when a caller leaves. A
// failed read is the answer of the callers waiting for it and is not kept.
func (s *Service) Snapshot(ctx context.Context) (*Snapshot, error) {
	s.mu.Lock()
	if s.kept != nil && s.clock().Before(s.expires) {
		defer s.mu.Unlock()
		return s.kept, nil
	}
	running := s.running
	if running == nil {
		running = &flight{done: make(chan struct{})}
		s.running = running
		go s.run(running)
	}
	s.mu.Unlock()
	select {
	case <-running.done:
		return running.snapshot, running.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) run(current *flight) {
	// Also after a panic of the reader the flight ends, with an error for the
	// callers to log, so nobody waits for ever.
	defer func() {
		if recovered := recover(); recovered != nil {
			current.snapshot, current.err = nil, fmt.Errorf("providerstatus: panic while reading: %v", recovered)
		}
		s.mu.Lock()
		if current.snapshot != nil {
			s.kept = current.snapshot
			s.expires = s.clock().Add(time.Duration(s.policy.CacheSeconds) * time.Second)
		}
		s.running = nil
		s.mu.Unlock()
		close(current.done)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(s.policy.ReadTimeoutSeconds)*time.Second)
	defer cancel()
	counts, err := s.source.ProviderTaskCounts(ctx, s.clock().Add(-time.Duration(s.policy.WindowSeconds)*time.Second), s.policy.UserFailureClasses)
	if err != nil {
		current.err = err
		return
	}
	s.reportUnattributed(counts[""])
	current.snapshot = &Snapshot{WindowSeconds: s.policy.WindowSeconds, Providers: s.providers(counts)}
}

// reportUnattributed logs the Tasks that name no provider, which are in no row
// (#1289), when their numbers change: the read repeats every few seconds.
func (s *Service) reportUnattributed(counts Counts) {
	if counts != s.unattributed && counts != (Counts{}) {
		s.logger.Warn("供应商状态：有任务记录缺少 provider_id，未计入任何供应商",
			"queued", counts.Queued, "running", counts.Running, "succeeded", counts.Succeeded, "failed", counts.Failed)
	}
	s.unattributed = counts
}

type catalogProvider struct {
	id, name, short string
	order           int
	mixed, runnable bool
}

// providers builds one row per provider the Catalog offers, in the declared
// provider order (providers that declare none come last, by id).
func (s *Service) providers(counts map[string]Counts) []Provider {
	known := map[string]*catalogProvider{}
	ordered := []*catalogProvider{}
	for _, offering := range s.offerings.OfferingsShared("") {
		provider := known[offering.ProviderID]
		if provider == nil {
			provider = &catalogProvider{id: offering.ProviderID, name: offering.ProviderName, short: offering.ProviderShortLabel}
			known[provider.id] = provider
			ordered = append(ordered, provider)
		}
		provider.mixed = provider.mixed || provider.name != offering.ProviderName
		if offering.ProviderOrder > 0 && (provider.order == 0 || offering.ProviderOrder < provider.order) {
			provider.order = offering.ProviderOrder
		}
		provider.runnable = provider.runnable || s.offerings.OfferingRunnable(offering)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if left.order != right.order {
			return right.order == 0 || (left.order != 0 && left.order < right.order)
		}
		return left.id < right.id
	})
	rows := make([]Provider, 0, len(ordered))
	for _, provider := range ordered {
		count := counts[provider.id]
		row := Provider{ID: provider.id, Name: provider.name, Queued: count.Queued, Running: count.Running}
		// The platform's own processing names each Offering group differently;
		// its short label is the name they share.
		if provider.mixed && provider.short != "" {
			row.Name = provider.short
		}
		ended := count.Succeeded + count.Failed
		if ended > 0 {
			rate := float64(count.Failed) / float64(ended)
			row.FailureRate = &rate
		}
		// A refused or expired input says nothing about the provider: it is
		// neither a failure nor a sample of the state (#1289).
		failed, samples := count.Failed-count.UserFailed, ended-count.UserFailed
		switch {
		case !provider.runnable:
			row.State = StateUnavailable
		case samples >= s.policy.MinimumSamples && failed*100 >= s.policy.FailureRatePercent*samples:
			row.State = StateAbnormal
		default:
			row.State = StateNormal
		}
		rows = append(rows, row)
	}
	return rows
}
