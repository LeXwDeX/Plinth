package generation

import "testing"

// #758: "the system may resend" (Failure.Retryable) and "the person may retry
// in one step" (UserRetryable) are two judgements. A vendor failure the system
// does not resend is still the person's to retry; a failure of the input, the
// parameters, the account or the platform is not, and an ambiguous failure
// (the upstream may still run the job) is neither.
func TestUserRetryableSeparatesThePersonsRetryFromTheSystemsResend(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		failure *Failure
		vendor  bool
		person  bool
	}{
		{"no failure", nil, false, false},
		{"tripo task failed 1001", &Failure{Class: FailureUpstreamUnavailable, UpstreamCode: "1001"}, true, true},
		{"5xx after the system's retries", &Failure{Class: FailureUpstreamUnavailable, Retryable: true}, true, true},
		{"rate limited", &Failure{Class: FailureRateLimited, Retryable: true}, true, true},
		{"timed out", &Failure{Class: FailureTimedOut}, true, true},
		// A preparation-stage timeout is the same class: the person's one-step retry, never the system's resend.
		{"preparation timed out", &Failure{Class: FailureTimedOut, Retryable: false}, true, true},
		{"transport", &Failure{Class: FailureTransport}, true, true},
		{"queue timeout", &Failure{Class: FailureUpstreamQueueTimeout}, true, true},
		{"ambiguous vendor failure", &Failure{Class: FailureUpstreamUnavailable, Retryable: true, Ambiguous: true}, false, false},
		{"submission unknown", &Failure{Class: FailureSubmissionUnknown, Ambiguous: true}, false, false},
		{"invalid input", &Failure{Class: FailureInvalidInput}, false, false},
		{"content rejected", &Failure{Class: FailureContentRejected}, false, false},
		{"insufficient balance", &Failure{Class: FailureInsufficientBalance}, false, false},
		{"upstream denied", &Failure{Class: FailureUpstreamDenied}, false, false},
		{"platform internal", &Failure{Class: FailureInternal}, false, false},
		{"result over its size limit (#1395)", assetStoreFailure(ArtifactClaim{Role: "model", Variant: "glb"},
			AssetStorageDiagnostic{Stage: "write", Reason: "size_limit", Errno: "unknown"}), false, true},
		{"damaged result", assetStoreFailure(ArtifactClaim{Role: "model", Variant: "glb"},
			AssetStorageDiagnostic{Stage: "inspect", Reason: "glb_rejected", Errno: "unknown"}), false, false},
		{"retryable platform failure", &Failure{Class: FailureInternal, Retryable: true}, false, true},
	}
	for _, c := range cases {
		if got := VendorFailure(c.failure); got != c.vendor {
			t.Errorf("%s: VendorFailure = %v, want %v", c.name, got, c.vendor)
		}
		if got := UserRetryable(c.failure); got != c.person {
			t.Errorf("%s: UserRetryable = %v, want %v", c.name, got, c.person)
		}
	}
}
