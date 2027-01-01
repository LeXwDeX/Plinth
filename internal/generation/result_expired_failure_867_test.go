package generation

import (
	"encoding/json"
	"testing"
)

// #867, #847-4: resultExpiredFailure never ends a Task with an empty reason.
// The text is the Schema's result_expired. A frozen snapshot that predates it
// (#295, #836) takes the running Catalog's wording first; the refetch text
// follows; a Catalog that declares none of them still gets a non-empty reason.

type expiredTextCatalog struct{ current ExecutionMessages }

func (c expiredTextCatalog) Normalize(Capability, OfferingID, json.RawMessage) (Offering, json.RawMessage, error) {
	return Offering{}, nil, nil
}
func (c expiredTextCatalog) Get(OfferingID) (Offering, bool) {
	return Offering{ExecutionMessages: c.current}, true
}
func (c expiredTextCatalog) List(Capability) []Offering { return nil }

func TestResultExpiredFailureNeverHasAnEmptyReason(t *testing.T) {
	t.Parallel()
	frozen := func(messages ExecutionMessages) Task {
		return Task{Offering: Offering{ID: "tripo/any", ExecutionMessages: messages}}
	}
	// A snapshot frozen before #295/#836: the required texts exist, the refetch ones do not.
	old := ExecutionMessages{InlineStoreFailed: "inline", StoredAssetInvalid: "stored", SubmissionUnknown: "unknown"}
	for _, test := range []struct {
		name    string
		task    Task
		current ExecutionMessages
		want    string // "" means: any non-empty text
	}{
		{"the frozen result_expired wins",
			frozen(ExecutionMessages{SubmissionUnknown: "unknown", ResultExpired: "frozen expired", RefetchResultUnavailable: "frozen refetch"}),
			ExecutionMessages{ResultExpired: "current expired"}, "frozen expired"},
		{"an old snapshot takes the current result_expired",
			frozen(old), ExecutionMessages{ResultExpired: "current expired", RefetchResultUnavailable: "current refetch"}, "current expired"},
		{"the frozen refetch text comes before the current one",
			frozen(ExecutionMessages{SubmissionUnknown: "unknown", RefetchResultUnavailable: "frozen refetch"}),
			ExecutionMessages{RefetchResultUnavailable: "current refetch"}, "frozen refetch"},
		{"an old snapshot falls back to the current refetch text",
			frozen(old), ExecutionMessages{RefetchResultUnavailable: "current refetch"}, "current refetch"},
		{"a custom Catalog with none of the texts still gets a reason",
			frozen(old), ExecutionMessages{}, ""},
		{"a snapshot with no texts at all and an empty Catalog still gets a reason",
			frozen(ExecutionMessages{}), ExecutionMessages{}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := &Module{catalog: expiredTextCatalog{current: test.current}}
			failure := m.resultExpiredFailure(test.task, FailureIntegrity)
			if failure.SafeDetail == "" {
				t.Fatalf("failure = %#v: an expired result must say why", failure)
			}
			if test.want != "" && failure.SafeDetail != test.want {
				t.Fatalf("detail = %q, want %q", failure.SafeDetail, test.want)
			}
			if failure.UpstreamCode != UpstreamCodeResultExpired || failure.Class != FailureIntegrity || failure.Retryable || failure.Ambiguous {
				t.Fatalf("failure = %#v", failure)
			}
		})
	}
}
