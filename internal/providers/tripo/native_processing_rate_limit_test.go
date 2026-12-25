package tripo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/upstreampool"
)

// rateLimitPermit records every private dispatch intent. Like the kernel, it
// grants a new permit only after the previous one has been settled.
type rateLimitPermit struct {
	calls   int
	pending bool
	intents []json.RawMessage
}

func (p *rateLimitPermit) Checkpoint(_ context.Context, i generation.DispatchIntent) (generation.DispatchAck, error) {
	if p.pending {
		return generation.DispatchAck{}, generation.ErrDispatchPending
	}
	p.calls++
	p.pending = true
	p.intents = append(p.intents, append(json.RawMessage(nil), i.Bytes...))
	return generation.DispatchAck{Sequence: int64(p.calls), AckToken: fmt.Sprint(p.calls), Opaque: i.Bytes}, nil
}

// settle applies an observation's receipt the way the kernel does.
func (p *rateLimitPermit) settle(t *testing.T, obs generation.Observation) {
	t.Helper()
	if obs.Dispatch == nil {
		return
	}
	if !p.pending || obs.Dispatch.Sequence != int64(p.calls) || obs.Dispatch.AckToken != fmt.Sprint(p.calls) {
		t.Fatalf("receipt does not match the granted permit: %+v", obs.Dispatch)
	}
	p.pending = false
}

type rateLimitServer struct {
	converts []string
	answer   func(n int, w http.ResponseWriter) bool
}

func (s *rateLimitServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodPost {
			if !strings.HasSuffix(q.URL.Path, "models/convert") {
				io.WriteString(w, `{"code":0,"data":{"task_id":"task_processed"}}`)
				return
			}
			body, _ := io.ReadAll(q.Body)
			s.converts = append(s.converts, string(body))
			if s.answer(len(s.converts), w) {
				return
			}
			io.WriteString(w, `{"code":0,"data":{"task_id":"child_fbx"}}`)
			return
		}
		id := strings.TrimPrefix(q.URL.Path, "/v3/tasks/")
		locator := "https://assets.example/original.glb"
		if id != "task_processed" {
			locator = "https://assets.example/" + id + ".fbx"
		}
		fmt.Fprintf(w, `{"code":0,"data":{"task_id":%q,"status":"success","credits_consumed":10,"output":{"model_url":%q}}}`, id, locator)
	}))
	t.Cleanup(server.Close)
	return server
}

func rateLimited(w http.ResponseWriter, retryAfter string) {
	if retryAfter != "" {
		w.Header().Set("Retry-After", retryAfter)
	}
	w.WriteHeader(http.StatusTooManyRequests)
	io.WriteString(w, `{"code":2000,"message":"You have exceeded the limit of generation"}`)
}

func rateLimitAdapter(t *testing.T, server *httptest.Server) *Adapter {
	t.Helper()
	a := rigAdapter(t, server)
	a.nativeSourceClient = nativeDeliveryTestSourceClient(nativeTestGLB, nil)
	return a
}

func conversionState(t *testing.T, opaque json.RawMessage) nativeProcessingState {
	t.Helper()
	var state nativeProcessingState
	if err := json.Unmarshal(opaque, &state); err != nil {
		t.Fatal(err)
	}
	return state
}

// An explicit HTTP 429 on a private export child is an upstream refusal: the
// child was not accepted. The adapter settles the permit as not dispatched,
// keeps the export ledger, waits for Retry-After and sends the same child again
// under a new permit. It never becomes an unknown result.
func TestNativeExport429RetriesTheSameChildAfterRetryAfter(t *testing.T) {
	backend := &rateLimitServer{answer: func(n int, w http.ResponseWriter) bool {
		if n == 1 {
			rateLimited(w, "7")
			return true
		}
		return false
	}}
	server := backend.start(t)
	r := nativeDeliveryFixture(generation.Rigging)
	p := &rateLimitPermit{}
	ctx := generation.WithDispatchCheckpointer(context.Background(), p)
	accepted, err := rateLimitAdapter(t, server).Start(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	p.settle(t, accepted)
	q := rigObserve(r, accepted)

	refused, err := rateLimitAdapter(t, server).Observe(ctx, q)
	if err != nil {
		t.Fatalf("explicit 429 became an error (unknown result): %v", err)
	}
	if refused.Phase != generation.UpstreamRunning || refused.Failure != nil || refused.Dispatch == nil || refused.Dispatch.Result != generation.DispatchResultNotDispatched {
		t.Fatalf("429 not settled as a refused, not-dispatched child: %+v", refused)
	}
	if refused.PollAfter != 7*time.Second {
		t.Fatalf("Retry-After not honoured: %v", refused.PollAfter)
	}
	if refused.Progress <= 80 || refused.CheckpointBaseSHA256 == "" {
		t.Fatalf("a refused child must advance one private stage so the ledger is kept: %+v", refused)
	}
	state := conversionState(t, refused.Opaque)
	item := state.Conversions["FBX"]
	if item.Status != conversionItemRateLimited || item.RemoteID != "" || item.RateLimitRetries != 1 || len(state.ConversionRequests) != 1 {
		t.Fatalf("ledger lost the refused child: %+v", state.nativeConversionLedger)
	}
	p.settle(t, refused)

	q.Opaque = refused.Opaque
	submitted, err := rateLimitAdapter(t, server).Observe(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(backend.converts) != 2 || backend.converts[0] != backend.converts[1] {
		t.Fatalf("the retry is not the same child: %q", backend.converts)
	}
	if submitted.Dispatch == nil || submitted.Dispatch.Result != generation.DispatchResultDispatched || submitted.Progress <= refused.Progress {
		t.Fatalf("retried child not submitted under a new permit: %+v", submitted)
	}
	if got := conversionState(t, submitted.Opaque).Conversions["FBX"]; got.Status != conversionItemSubmitted || got.RemoteID != "child_fbx" || got.RateLimitRetries != 1 {
		t.Fatalf("retried child state %+v", got)
	}
	p.settle(t, submitted)

	q.Opaque = submitted.Opaque
	var obs generation.Observation
	for i := 0; i < 4; i++ {
		obs, err = rateLimitAdapter(t, server).Observe(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		p.settle(t, obs)
		q.Opaque = obs.Opaque
		if obs.Phase == generation.UpstreamCompleted {
			break
		}
	}
	if obs.Phase != generation.UpstreamCompleted || len(backend.converts) != 2 || p.calls != 3 {
		t.Fatalf("export did not finish after one refusal: converts%d permits%d %+v", len(backend.converts), p.calls, obs)
	}
}

// Without Retry-After the wait doubles from 1 s (the official backoff). The
// retries are bounded; when they run out the export fails as rate limited and
// not retryable, so no new Attempt repeats the paid base operation.
func TestNativeExport429BacksOffAndStopsAfterBoundedRetries(t *testing.T) {
	backend := &rateLimitServer{answer: func(_ int, w http.ResponseWriter) bool {
		rateLimited(w, "")
		return true
	}}
	server := backend.start(t)
	r := nativeDeliveryFixture(generation.Rigging)
	p := &rateLimitPermit{}
	ctx := generation.WithDispatchCheckpointer(context.Background(), p)
	accepted, err := rateLimitAdapter(t, server).Start(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	p.settle(t, accepted)
	q := rigObserve(r, accepted)
	var waits []time.Duration
	last := 0
	var obs generation.Observation
	for i := 0; i < 12; i++ {
		obs, err = rateLimitAdapter(t, server).Observe(ctx, q)
		if err != nil {
			t.Fatalf("429 became an error: %v", err)
		}
		p.settle(t, obs)
		if obs.Dispatch == nil || obs.Dispatch.Result != generation.DispatchResultNotDispatched {
			t.Fatalf("refusal not settled as not dispatched: %+v", obs)
		}
		q.Opaque = obs.Opaque
		if obs.Phase != generation.UpstreamRunning {
			break
		}
		if obs.Progress <= last {
			t.Fatalf("refusal stage not strictly increasing %d→%d", last, obs.Progress)
		}
		last = obs.Progress
		waits = append(waits, obs.PollAfter)
	}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	if fmt.Sprint(waits) != fmt.Sprint(want) {
		t.Fatalf("backoff %v, want %v", waits, want)
	}
	if obs.Phase != generation.UpstreamFailed || obs.Failure == nil || obs.Failure.Class != generation.FailureRateLimited || obs.Failure.Retryable || obs.Failure.Ambiguous {
		t.Fatalf("exhausted retries must fail as a definite, non-retryable rate limit: %+v", obs.Failure)
	}
	if len(backend.converts) != 1+maximumConversionRateLimitRetries {
		t.Fatalf("converts %d", len(backend.converts))
	}
	if got := conversionState(t, obs.Opaque).Conversions["FBX"]; got.Status != conversionItemFailed || got.RemoteID != "" {
		t.Fatalf("exhausted child state %+v", got)
	}
}

// A Retry-After beyond the bound is capped; an HTTP-date is accepted.
func TestNativeExport429RetryAfterIsBounded(t *testing.T) {
	for _, header := range []string{"86400", time.Now().Add(48 * time.Hour).UTC().Format(http.TimeFormat)} {
		backend := &rateLimitServer{answer: func(_ int, w http.ResponseWriter) bool {
			rateLimited(w, header)
			return true
		}}
		server := backend.start(t)
		r := nativeDeliveryFixture(generation.Rigging)
		p := &rateLimitPermit{}
		ctx := generation.WithDispatchCheckpointer(context.Background(), p)
		accepted, err := rateLimitAdapter(t, server).Start(ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		p.settle(t, accepted)
		obs, err := rateLimitAdapter(t, server).Observe(ctx, rigObserve(r, accepted))
		if err != nil || obs.PollAfter != maximumConversionRateLimitWait {
			t.Fatalf("Retry-After %q gave wait %v err %v", header, obs.PollAfter, err)
		}
	}
}

// Only an explicit 429 is a refusal. A timeout or an unconfirmed server error
// on the create request stays an unknown result: no not-dispatched receipt,
// the permit stays pending and the child is never sent again.
func TestNativeExportUnconfirmedResultsStayUnknown(t *testing.T) {
	for _, status := range []int{http.StatusRequestTimeout, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			backend := &rateLimitServer{answer: func(_ int, w http.ResponseWriter) bool {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(status)
				io.WriteString(w, `{"code":2000,"message":"busy"}`)
				return true
			}}
			server := backend.start(t)
			r := nativeDeliveryFixture(generation.Rigging)
			p := &rateLimitPermit{}
			ctx := generation.WithDispatchCheckpointer(context.Background(), p)
			accepted, err := rateLimitAdapter(t, server).Start(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			p.settle(t, accepted)
			q := rigObserve(r, accepted)
			obs, err := rateLimitAdapter(t, server).Observe(ctx, q)
			var provider *generation.ProviderError
			if err == nil || !errors.As(err, &provider) || provider.Failure == nil || !provider.Failure.Ambiguous || provider.Failure.Class != generation.FailureSubmissionUnknown || obs.Dispatch != nil {
				t.Fatalf("status %d must stay an unknown result: %v %+v", status, err, obs)
			}
			// Resume from the durable intent: no second create request.
			q.Opaque = p.intents[len(p.intents)-1]
			resumed, err := rateLimitAdapter(t, server).Observe(ctx, q)
			if len(backend.converts) != 1 || err == nil && resumed.Phase != generation.UpstreamFailed {
				t.Fatalf("unknown result replayed: converts %d err %v %+v", len(backend.converts), err, resumed)
			}
		})
	}
}

// #1329: an export child the upstream definitely refuses ends the step with an
// error; the processed model was paid for, so that failure reports the charge.
func TestNativeExportRefusedAfterAPaidBaseIsCharged(t *testing.T) {
	backend := &rateLimitServer{answer: func(_ int, w http.ResponseWriter) bool {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"code":2010,"message":"You need more credits to start a new task"}`)
		return true
	}}
	server := backend.start(t)
	r := nativeDeliveryFixture(generation.Rigging)
	p := &rateLimitPermit{}
	ctx := generation.WithDispatchCheckpointer(context.Background(), p)
	accepted, err := rateLimitAdapter(t, server).Start(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	p.settle(t, accepted)
	_, err = rateLimitAdapter(t, server).Observe(ctx, rigObserve(r, accepted))
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil {
		t.Fatalf("err = %v, want the refusal", err)
	}
	if failure := provider.Failure; !failure.Charged || failure.Retryable || failure.Ambiguous {
		t.Fatalf("failure = %#v, want the refusal marked as charged", failure)
	}
}

// A rate-limited ledger entry is private state; a forged or inconsistent one
// fails closed.
func TestNativeExportRateLimitCheckpointFailsClosed(t *testing.T) {
	r := nativeDeliveryFixture(generation.Retexture)
	var options providerOptions
	if err := json.Unmarshal(r.Offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	formats := options.NativeConversion.Formats
	units := nativeConversionProgressUnits(len(formats))
	request := func(format string) json.RawMessage {
		body, err := nativeConversionBody(r.Offering, options.NativeConversion, r.Input, "https://assets.example/original.glb", format)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(body)
		return raw
	}
	ledger := func(items map[string]conversionItem, progressUnits int) nativeConversionLedger {
		l := nativeConversionLedger{ConversionSource: &nativeConversionSource{Alias: "model_url", SHA256: strings.Repeat("a", 64), Size: 16}, Conversions: items, ConversionRequests: map[string]json.RawMessage{}, ProgressUnits: progressUnits}
		for format := range items {
			l.ConversionRequests[format] = request(format)
		}
		return l
	}
	valid := ledger(map[string]conversionItem{"FBX": {Status: conversionItemDone, RemoteID: "child_fbx", Locator: "https://assets.example/fbx"}, "OBJ": {Status: conversionItemRateLimited, RateLimitRetries: 2}}, units)
	if err := nativeConversionCheckpoint(valid, r.Offering, r.Input, options); err != nil {
		t.Fatalf("valid rate-limited ledger rejected: %v", err)
	}
	// #460 A2/A5: every format has its own refusal budget, formats may be in
	// flight at once, and the new private states are checkpointed.
	for name, l := range map[string]nativeConversionLedger{
		"retry pending":          ledger(map[string]conversionItem{"FBX": {Status: conversionItemRetryPending, RetryAttempts: 2, RetryWaitSeconds: 4}}, units),
		"unknown child":          ledger(map[string]conversionItem{"FBX": {Status: conversionItemUnknown}}, units),
		"per-format budget":      ledger(map[string]conversionItem{"FBX": {Status: conversionItemRateLimited, RateLimitRetries: 4}, "OBJ": {Status: conversionItemRateLimited, RateLimitRetries: 4}}, units),
		"two children in flight": ledger(map[string]conversionItem{"FBX": {Status: conversionItemSubmitted, RemoteID: "child_fbx"}, "OBJ": {Status: conversionItemSubmitted, RemoteID: "child_obj"}}, units),
	} {
		if err := nativeConversionCheckpoint(l, r.Offering, r.Input, options); err != nil {
			t.Errorf("%s rejected: %v", name, err)
		}
	}
	budget := maximumConversionRateLimitRetries
	cases := map[string]nativeConversionLedger{
		"remote id on a refused child": ledger(map[string]conversionItem{"FBX": {Status: conversionItemRateLimited, RemoteID: "child", RateLimitRetries: 1}}, units),
		"remote id on a retry pending": ledger(map[string]conversionItem{"FBX": {Status: conversionItemRetryPending, RemoteID: "child"}}, units),
		"refusal without a count":      ledger(map[string]conversionItem{"FBX": {Status: conversionItemRateLimited}}, units),
		"count over the budget":        ledger(map[string]conversionItem{"FBX": {Status: conversionItemRateLimited, RateLimitRetries: budget + 1}}, units),
		"retries over the budget":      ledger(map[string]conversionItem{"FBX": {Status: conversionItemRetryPending, RetryAttempts: maximumConversionChildRetries + 1}}, units),
		"unknown child with a locator": ledger(map[string]conversionItem{"FBX": {Status: conversionItemUnknown, Locator: "https://assets.example/fbx"}}, units),
		"forged progress units":        ledger(map[string]conversionItem{"FBX": {Status: conversionItemRateLimited, RateLimitRetries: 1}}, units+1),
	}
	for name, l := range cases {
		if nativeConversionCheckpoint(l, r.Offering, r.Input, options) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	_ = formats
}

// Every stage, including each refused child, raises the progress within the
// private export band and never past it. #460 A2 gives each format its own
// refusal budget, so a run can spend more stages than the band has points: the
// reported progress then stops at the top of the band instead of regressing or
// overflowing.
func TestNativeExportStagesWithRefusalsNeverRegress(t *testing.T) {
	for count := 1; count <= maximumNativeConversionFormats; count++ {
		units := nativeConversionProgressUnits(count)
		budget := maximumConversionRateLimitRetries
		if units > 18 || units < 2*count {
			t.Fatalf("count %d: units %d budget %d", count, units, budget)
		}
		state := nativeProcessingState{nativeConversionLedger: nativeConversionLedger{Conversions: map[string]conversionItem{}, ProgressUnits: units}}
		run := &nativeConversionRun{ledger: &state.nativeConversionLedger, encode: func() json.RawMessage { return state.encode() }}
		last := 80
		step := func() {
			obs := nativeConversionRunning(generation.ObserveRequest{}, run, generation.Observation{}, count)
			if obs.Progress < last || obs.Progress > 98 {
				t.Fatalf("count %d: stage %d→%d", count, last, obs.Progress)
			}
			last = obs.Progress
		}
		for i := 0; i < count; i++ {
			key := fmt.Sprint(i)
			if i == 0 {
				for retry := 1; retry <= budget; retry++ {
					state.Conversions[key] = conversionItem{Status: conversionItemRateLimited, RateLimitRetries: retry}
					step()
				}
			}
			retries := state.Conversions[key].RateLimitRetries
			for _, status := range []string{conversionItemSubmitted, conversionItemDone} {
				state.Conversions[key] = conversionItem{Status: status, RemoteID: "child", RateLimitRetries: retries}
				step()
			}
		}
	}
}

// #468: a full account pool (code 2000) on a native export is not a
// per-format rate limit. The adapter releases the slot, keeps the export
// ledger, waits for Retry-After and queues again without spending a retry.
func TestNativeExportFullPoolQueuesWithoutBudget(t *testing.T) {
	backend := &rateLimitServer{answer: func(n int, w http.ResponseWriter) bool {
		if n == 1 {
			rateLimited(w, "7")
			return true
		}
		return false
	}}
	server := backend.start(t)
	pool := upstreampool.New(upstreampool.Options{})
	pool.Register("tripo.v3", TripoPoolName, upstreampool.PoolConfig{Limit: 5})
	adapter := rateLimitAdapter(t, server)
	adapter.pool = pool
	adapter.poolID = TripoPoolName
	r := nativeDeliveryFixture(generation.Rigging)
	p := &rateLimitPermit{}
	ctx := generation.WithDispatchCheckpointer(context.Background(), p)
	accepted, err := adapter.Start(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	p.settle(t, accepted)
	q := rigObserve(r, accepted)

	refused, err := adapter.Observe(ctx, q)
	if err != nil {
		t.Fatalf("full pool became an error: %v", err)
	}
	if refused.Phase != generation.UpstreamRunning || refused.Failure != nil || refused.Queue == nil {
		t.Fatalf("full pool did not return a queued running observation: %+v", refused)
	}
	if refused.Dispatch == nil || refused.Dispatch.Result != generation.DispatchResultNotDispatched {
		t.Fatalf("full pool did not settle the permit as not dispatched: %+v", refused.Dispatch)
	}
	state := conversionState(t, refused.Opaque)
	item := state.Conversions["FBX"]
	if item.Status == "rate_limited" || item.RateLimitRetries != 0 {
		t.Fatalf("full pool spent a per-format retry: %+v", item)
	}
	p.settle(t, refused)

	q.Opaque = refused.Opaque
	submitted, err := adapter.Observe(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if submitted.Dispatch == nil || submitted.Dispatch.Result != generation.DispatchResultDispatched || len(backend.converts) != 2 {
		t.Fatalf("the export did not resume after the pool freed: %+v converts=%v", submitted, backend.converts)
	}
	if got := conversionState(t, submitted.Opaque).Conversions["FBX"]; got.Status != conversionItemSubmitted || got.RateLimitRetries != 0 {
		t.Fatalf("resumed child state %+v", got)
	}
}

// #1436: an export POST that never got a connection was not submitted. The
// permit is settled as not dispatched, the ledger goes back to what it was and
// the same child is sent on a later poll.
func TestNativeExportThatNeverConnectedIsSentAgain1436(t *testing.T) {
	backend := &rateLimitServer{answer: func(int, http.ResponseWriter) bool { return false }}
	server := backend.start(t)
	adapter := rateLimitAdapter(t, server)
	base, refuse := adapter.client.HTTPClient.Transport, true
	adapter.client.HTTPClient = &http.Client{Transport: nativeRoundTrip(func(r *http.Request) (*http.Response, error) {
		if refuse && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "models/convert") {
			refuse = false
			r = r.Clone(r.Context())
			r.URL.Host = "127.0.0.1:1"
		}
		return base.RoundTrip(r)
	})}
	r := nativeDeliveryFixture(generation.Rigging)
	p := &rateLimitPermit{}
	ctx := generation.WithDispatchCheckpointer(context.Background(), p)
	accepted, err := adapter.Start(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	p.settle(t, accepted)
	q := rigObserve(r, accepted)
	unsent, err := adapter.Observe(ctx, q)
	if err != nil {
		t.Fatalf("a refused connection became an error: %v", err)
	}
	if unsent.Phase != generation.UpstreamRunning || unsent.Queue != nil || unsent.Dispatch == nil ||
		unsent.Dispatch.Result != generation.DispatchResultNotDispatched {
		t.Fatalf("a refused connection was not settled as not dispatched: %+v", unsent)
	}
	if state := conversionState(t, unsent.Opaque); len(state.Conversions) != 0 {
		t.Fatalf("the ledger kept the unsent child: %+v", state.Conversions)
	}
	p.settle(t, unsent)
	q.Opaque = unsent.Opaque
	submitted, err := adapter.Observe(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if submitted.Dispatch == nil || submitted.Dispatch.Result != generation.DispatchResultDispatched || len(backend.converts) != 1 {
		t.Fatalf("the export was not sent once: %+v converts=%v", submitted, backend.converts)
	}
}

// #473: a 429 on a native export child that is being resent must not rebuild
// the format's ledger entry. Attempts and retry_attempts are the evidence of
// what was already sent, and the next dispatch derives its submission key from
// them: rebuilding the entry reset both, so the resent child reused the spent
// key "...:convert:<format>:retry:1".
func TestNativeExport429KeepsTheChildAttemptEvidence473(t *testing.T) {
	converts := 0
	var requestIDs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodPost {
			if !strings.HasSuffix(q.URL.Path, "models/convert") {
				io.WriteString(w, `{"code":0,"data":{"task_id":"task_processed"}}`)
				return
			}
			converts++
			requestIDs = append(requestIDs, q.Header.Get("X-Request-ID"))
			switch converts {
			case 2:
				rateLimited(w, "")
				return
			case 1:
				io.WriteString(w, `{"code":0,"data":{"task_id":"child_1"}}`)
			default:
				io.WriteString(w, fmt.Sprintf(`{"code":0,"data":{"task_id":"child_%d"}}`, converts))
			}
			return
		}
		id := strings.TrimPrefix(q.URL.Path, "/v3/tasks/")
		data := map[string]any{"task_id": id, "status": "success", "progress": 100}
		switch id {
		case "task_processed":
			data["output"] = map[string]any{"model_url": "https://assets.example/processed.glb"}
		case "child_1":
			// The first child ends failed: the same format is resent under a new
			// permit, and its second create is refused with an explicit 429.
			data = map[string]any{"task_id": id, "status": "failed", "progress": 0, "credits_consumed": 0, "error_code": 1001}
		default:
			data["output"] = map[string]any{"model_url": "https://assets.example/" + id + ".glb"}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
	}))
	defer server.Close()
	statusMapping := &generation.StatusMapping{UpstreamStatus: map[string]generation.StatusRule{
		"success": {Phase: "completed"},
		"running": {Phase: "running"},
		"failed":  {Phase: "failed"},
	}}
	factory := func() *Adapter {
		a, err := New(Config{
			BaseURL:    server.URL + "/v3",
			APIKey:     "test",
			HTTPClient: server.Client(),
			// #487: whether a failed child may be resent is decided by the
			// connection's task-level vocabulary, not by the Adapter.
			ErrorMapping:  taskErrorMapping(t),
			StatusMapping: statusMapping,
		})
		if err != nil {
			t.Fatal(err)
		}
		a.nativeSourceClient = nativeDeliveryTestSourceClient(nativeTestGLB, nil)
		return a
	}
	r := nativeDeliveryFixture(generation.Rigging)
	permit := &rateLimitPermit{}
	ctx := generation.WithDispatchCheckpointer(context.Background(), permit)
	accepted, err := factory().Start(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	permit.settle(t, accepted)
	request := rigObserve(r, accepted)
	// Round 1 dispatches the FBX child; round 2 collects its failed outcome.
	for round := 0; round < 2; round++ {
		observation, err := factory().Observe(ctx, request)
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		permit.settle(t, observation)
		request.Opaque = observation.Opaque
	}
	pending := conversionState(t, request.Opaque).Conversions["FBX"]
	if pending.Status != conversionItemRetryPending || pending.RetryAttempts != 0 || len(pending.Attempts) != 1 {
		t.Fatalf("the failed child left %+v, want retry_pending with one attempt", pending)
	}
	submissionKey := conversionState(t, request.Opaque).SubmissionKey
	// Round 3 resends it and the upstream refuses the create with a 429.
	refused, err := factory().Observe(ctx, request)
	if err != nil {
		t.Fatalf("the 429 became an error: %v", err)
	}
	permit.settle(t, refused)
	if refused.Dispatch == nil || refused.Dispatch.Result != generation.DispatchResultNotDispatched {
		t.Fatalf("the refusal was not settled as not dispatched: %+v", refused)
	}
	request.Opaque = refused.Opaque
	item := conversionState(t, refused.Opaque).Conversions["FBX"]
	if item.Status != conversionItemRateLimited || item.RateLimitRetries != 1 ||
		item.RetryAttempts != 1 || len(item.Attempts) != 1 {
		t.Fatalf("the refused child lost its attempt evidence: %+v", item)
	}
	// Round 4 counts one more attempt, so its submission key differs from the
	// refused one instead of reusing it.
	resent, err := factory().Observe(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	permit.settle(t, resent)
	if resent.Dispatch == nil || resent.Dispatch.Result != generation.DispatchResultDispatched {
		t.Fatalf("the refused child was not resent under a new permit: %+v", resent)
	}
	if got := conversionState(t, resent.Opaque).Conversions["FBX"]; got.RetryAttempts != 2 || got.RemoteID != "child_3" {
		t.Fatalf("resent child = %+v, want retry_attempts 2 and the new remote id", got)
	}
	if len(requestIDs) != 3 {
		t.Fatalf("convert requests = %d, want three: %v", len(requestIDs), requestIDs)
	}
	if requestIDs[1] == requestIDs[2] {
		t.Fatalf("the resent child reused the spent submission key %q", requestIDs[2])
	}
	if want := submissionKey + ":convert:FBX:retry:2"; requestIDs[2] != want {
		t.Fatalf("submission key = %q, want %q", requestIDs[2], want)
	}
}
