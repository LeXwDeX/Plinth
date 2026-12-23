package tripo

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1215: the same for a native step whose exports were already sent.
func TestNativeStepWithDispatchedConversionsIsNotSentAgain(t *testing.T) {
	for _, converted := range []bool{false, true} {
		state := nativeProcessingState{}
		if converted {
			state.Conversions = map[string]conversionItem{"FBX": {Status: conversionItemSubmitted, RemoteID: "child"}}
		}
		run := &nativeConversionRun{ledger: &state.nativeConversionLedger, encode: func() json.RawMessage { return state.encode() }}
		base := generation.Observation{Phase: generation.UpstreamFailed,
			Failure: &generation.Failure{Class: generation.FailureUpstreamUnavailable, JobResendable: true}}
		observation, err := (&Adapter{}).observeNativeConversions(context.Background(), generation.ObserveRequest{},
			providerOptions{NativeConversion: &nativeConversionOptions{}}, run, base)
		if err != nil {
			t.Fatal(err)
		}
		if observation.Failure == nil || observation.Failure.JobResendable == converted {
			t.Fatalf("converted %v: failure = %#v", converted, observation.Failure)
		}
	}
}

// #1215: the checkpoint of a paid native job does not depend on the resend
// budget, so a version that does not know the field still reads it.
func TestNativeOfferingDigestIgnoresTheResendBudget(t *testing.T) {
	offering := nativeDeliveryFixture(generation.Rigging).Offering
	before := nativeOfferingDigest(offering)
	offering.FailedJobRetry = &schema.FailedJobRetryPolicy{MaxRetries: 1, InitialBackoff: time.Second, MaxBackoff: time.Second}
	if nativeOfferingDigest(offering) != before || offering.FailedJobRetry == nil {
		t.Fatal("the resend budget changed the checkpoint digest")
	}
	raw, err := json.Marshal(func() generation.Offering { o := offering; o.FailedJobRetry = nil; return o }())
	if err != nil || uploadedDigest(raw) != before {
		t.Fatalf("the digest is not the one a version without the field computes: %v", err)
	}
	offering.Revision += "-changed"
	if nativeOfferingDigest(offering) == before {
		t.Fatal("the digest no longer covers the Offering")
	}
}
