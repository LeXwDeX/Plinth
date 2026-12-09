package modelinput

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

// Gate bounds how many large GLB files are validated at the same time in this
// process (#952). One whole-file validation of a file near the 100 MiB ceiling
// holds several hundred MiB of heap, so a few of them at once can exhaust the
// server's memory. The protection is a queue, never a refusal: a validation
// above MinBytes waits for a free slot and then runs unchanged, it only gives
// up when its own context is canceled. Smaller files never wait.
type Gate struct {
	slots    chan struct{}
	minBytes int64
	observe  func(context.Context, GateWait)
}

// GateWait is what a Gate reports to its observer for each validation it
// admitted or lost to cancellation. It carries sizes and durations only.
type GateWait struct {
	Size     int64
	Waited   time.Duration
	Queued   bool
	Canceled bool
}

// NewGate makes a gate with concurrency slots that applies to files larger
// than minBytes. observe may be nil.
func NewGate(concurrency int, minBytes int64, observe func(context.Context, GateWait)) (*Gate, error) {
	if concurrency < 1 || minBytes < 1 {
		return nil, errors.New("modelinput: gate needs concurrency and minimum bytes of at least 1")
	}
	return &Gate{slots: make(chan struct{}, concurrency), minBytes: minBytes, observe: observe}, nil
}

type gateHeld struct{ gate *Gate }

// Enter takes a slot for a validation of size bytes and returns the context to
// validate under and the release function (always non-nil, safe to call more
// than once). A nil gate, a size at or under the threshold, or a context that
// already holds a slot of this gate (a gated caller that calls another gated
// function) passes straight through, so nesting cannot deadlock the pool.
func (g *Gate) Enter(ctx context.Context, size int64) (context.Context, func(), error) {
	if g == nil || size <= g.minBytes {
		return ctx, func() {}, nil
	}
	if held, _ := ctx.Value(gateHeld{g}).(bool); held {
		return ctx, func() {}, nil
	}
	started := time.Now()
	queued := false
	select {
	case g.slots <- struct{}{}:
	default:
		queued = true
		select {
		case g.slots <- struct{}{}:
		case <-ctx.Done():
			g.report(ctx, GateWait{Size: size, Waited: time.Since(started), Queued: true, Canceled: true})
			return ctx, func() {}, failure(Canceled, "context_canceled")
		}
	}
	g.report(ctx, GateWait{Size: size, Waited: time.Since(started), Queued: queued})
	var released atomic.Bool
	return context.WithValue(ctx, gateHeld{g}, true), func() {
		if released.CompareAndSwap(false, true) {
			<-g.slots
		}
	}, nil
}

func (g *Gate) report(ctx context.Context, wait GateWait) {
	if g.observe != nil {
		g.observe(ctx, wait)
	}
}

var activeGate atomic.Pointer[Gate]

// SetGate installs the process-wide gate that every whole-file GLB validation
// in this package passes through, and returns the previous one. A nil gate
// turns queueing off. The application sets it once from the Product Schema.
func SetGate(g *Gate) *Gate { return activeGate.Swap(g) }

// EnterGate is Enter on the process-wide gate. Callers that read a model into
// memory before validating it (the preview route) enter before the read so the
// read is bounded too.
func EnterGate(ctx context.Context, size int64) (context.Context, func(), error) {
	return activeGate.Load().Enter(ctx, size)
}
