package tripo_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1329: only a failed upstream task that reports a positive consumption is a
// charged failure. Silence, zero, an unreadable value and a canceled task are
// not, so nothing changes for them.
func TestFailedTaskIsChargedOnlyWhenItSaysSo(t *testing.T) {
	for name, test := range map[string]struct {
		status  string
		code    int
		credits any
		want    bool
	}{
		"transient code": {"failed", 1001, 20, true},
		"parameter code": {"failed", 1004, 20, true},
		"fraction":       {"failed", 1001, 0.5, true},
		"banned":         {"banned", 1001, 20, true},
		"expired":        {"expired", 1001, 20, true},
		"zero":           {"failed", 1001, 0, false},
		"null":           {"failed", 1001, nil, false},
		"text":           {"failed", 1001, "20", false},
		"negative":       {"failed", 1001, -5, false},
		"canceled":       {"cancelled", 1001, 20, false},
	} {
		t.Run(name, func(t *testing.T) {
			failure := observeFailedTask(t, map[string]any{"task_id": "uuid-1", "status": test.status, "progress": 100,
				"output": map[string]any{}, "error_code": test.code, "credits_consumed": test.credits}, `{"prompt":"ship"}`).Failure
			if failure == nil || failure.Charged != test.want || failure.Ambiguous || failure.JobResendable && test.want {
				t.Fatalf("failure = %#v, want charged %v", failure, test.want)
			}
		})
	}
}

// A generation that succeeded and was charged has no result once its required
// conversion failed: the failure is charged even when the conversion was not. A
// transient conversion code gives it a class the person may retry in one step; a
// determinate one keeps the refusal. Without any reported charge nothing
// changes, and an unknown outcome stays one.
func TestFailedConversionOfAPaidBaseIsCharged(t *testing.T) {
	for name, test := range map[string]struct {
		base    any
		credits int
		code    int
		attempt string
		charged bool
		class   generation.FailureClass
	}{
		"paid base":             {50, 0, 1001, "", true, generation.FailureUpstreamUnavailable},
		"paid child":            {nil, 5, 1001, "", true, generation.FailureUpstreamUnavailable},
		"paid base, refused":    {50, 0, 1004, "", true, generation.FailureRejected},
		"nothing reported":      {nil, 0, 1001, "", false, generation.FailureRejected},
		"price of an open task": {nil, 0, 1004, `{"remote_id":"x","credits_consumed":5,"outcome":"unknown"}`, false, generation.FailureRejected},
	} {
		t.Run(name, func(t *testing.T) {
			upstream := newExportFixture(t)
			upstream.set(func(f *exportFixture) {
				f.failFormats["GLTF"], f.failCredits["GLTF"], f.failCodes["GLTF"], f.submitted["GLTF"] = true, test.credits, test.code, "child"
				f.baseCredits = test.base
			})
			request := fullFormatRequest(t)
			request.Opaque = json.RawMessage(`{"conversions":{"GLTF":{"status":"submitted","remote_id":"child","retry_attempts":5,"attempts":[` + test.attempt + `]}}}`)
			observation, err := newAdapter(t, upstream.server).Observe(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			failure := observation.Failure
			if observation.Phase != generation.UpstreamFailed || failure.Charged != test.charged || failure.Class != test.class ||
				failure.Retryable || failure.JobResendable || failure.Ambiguous {
				t.Fatalf("phase = %s failure = %#v", observation.Phase, failure)
			}
		})
	}
}

// #1329: before the Task succeeds, a failed conversion loses the paid model, so
// a child that reports it was charged is sent again within the small budget of
// its own, not the five resends of one that was not charged.
func TestChargedConvertChildSpendsTheSmallBudgetBeforeSuccess(t *testing.T) {
	for name, test := range map[string]struct {
		credits, posts int
	}{"charged": {5, 2}, "not charged": {0, 6}} {
		t.Run(name, func(t *testing.T) {
			upstream := newExportFixture(t)
			upstream.set(func(f *exportFixture) {
				f.failFormats["GLTF"], f.failCredits["GLTF"] = true, test.credits
				f.runningPolls = 0
			})
			observation := driveExport(t, newAdapter(t, upstream.server), fullFormatRequest(t), &conversionPermit{}, 60)
			posts, _, _ := upstream.snapshot()
			if observation.Phase != generation.UpstreamFailed || len(posts) != test.posts {
				t.Fatalf("phase = %s after %v, want failed after %d children", observation.Phase, posts, test.posts)
			}
		})
	}
}

// The charged resends are counted from the checkpoint, so a restart between two
// children does not grant them again, and a failure that charged nothing after a
// charged one still uses the ordinary budget.
func TestChargedConvertResendsAreCountedFromTheCheckpoint(t *testing.T) {
	const charged = `{"remote_id":"old","credits_consumed":5,"outcome":"failed"}`
	const free = `{"remote_id":"older","credits_consumed":0,"outcome":"failed"}`
	for name, test := range map[string]struct {
		attempts string
		credits  int
		want     string
	}{
		"second charge":           {charged, 5, "failed"},
		"first charge":            {free, 5, "retry_pending"},
		"no charge after charge":  {charged, 0, "retry_pending"},
		"no charge after nothing": {free, 0, "retry_pending"},
	} {
		t.Run(name, func(t *testing.T) {
			upstream := newExportFixture(t)
			upstream.set(func(f *exportFixture) {
				f.failFormats["GLTF"], f.failCredits["GLTF"], f.submitted["GLTF"] = true, test.credits, "child"
			})
			request := fullFormatRequest(t)
			request.Opaque = json.RawMessage(`{"conversions":{"GLTF":{"status":"submitted","remote_id":"child","retry_attempts":1,"attempts":[` + test.attempts + `]}}}`)
			observation, err := newAdapter(t, upstream.server).Observe(generation.WithDispatchCheckpointer(context.Background(), &conversionPermit{}), request)
			if err != nil {
				t.Fatal(err)
			}
			if status, _ := conversionStatus(t, observation.Opaque, "GLTF"); status != test.want {
				t.Fatalf("GLTF = %q, want %q", status, test.want)
			}
		})
	}
}

// After success the model is safe and the format page converts one format on
// its own, so a charged child is not sent again at all; the other formats go on.
func TestChargedConvertChildAfterSuccessIsLeftToThePerson(t *testing.T) {
	upstream := newExportFixture(t)
	upstream.set(func(f *exportFixture) {
		f.failFormats["GLTF"], f.failCredits["GLTF"] = true, 5
		f.runningPolls = 0
	})
	offering := selectedSetOffering(t)
	adapter := newAdapterWithImage(t, upstream.server, nil, offering)
	permit := &conversionPermit{}
	ctx := generation.WithDispatchCheckpointer(context.Background(), permit)
	request := generation.ObserveRequest{TaskID: "parent", AttemptID: "attempt", Offering: offering, PostSuccess: true,
		Job:   generation.UpstreamJob{ProviderID: "tripo", RemoteID: "base"},
		Input: json.RawMessage(`{"output_formats":["GLTF","FBX"],"authorize_extra_credits":true}`)}
	for range 20 {
		observation, err := adapter.Observe(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		permit.settle(t, observation)
		request.Opaque = observation.Opaque
	}
	posts, _, _ := upstream.snapshot()
	gltf, _ := conversionStatus(t, request.Opaque, "GLTF")
	fbx, _ := conversionStatus(t, request.Opaque, "FBX")
	if len(posts) != 2 || gltf != "failed" || fbx != "done" {
		t.Fatalf("children = %v GLTF = %s FBX = %s, want one child each", posts, gltf, fbx)
	}
}

// A conversion the upstream refuses to create ends the Task with an error, not
// an observation. After a paid base that failure is charged as well; without a
// reported charge it stays as it was, and its class is the refusal's own.
func TestRefusedConversionOfAPaidBaseIsCharged(t *testing.T) {
	for name, test := range map[string]struct {
		base any
		want bool
	}{"paid base": {50, true}, "nothing reported": {nil, false}} {
		t.Run(name, func(t *testing.T) {
			upstream := newExportFixture(t)
			upstream.set(func(f *exportFixture) { f.emptyAccount, f.baseCredits = true, test.base })
			_, err := newAdapter(t, upstream.server).Observe(
				generation.WithDispatchCheckpointer(context.Background(), &conversionPermit{}), fullFormatRequest(t))
			var provider *generation.ProviderError
			if !errors.As(err, &provider) || provider.Failure == nil {
				t.Fatalf("err = %v, want the refusal", err)
			}
			if failure := provider.Failure; failure.Charged != test.want || failure.Class != generation.FailureInsufficientBalance ||
				failure.Retryable || failure.Ambiguous {
				t.Fatalf("failure = %#v, want charged %v", failure, test.want)
			}
		})
	}
}
