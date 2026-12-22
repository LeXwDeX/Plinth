package httpjson

import (
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1194: a Meshy 402 is one of three causes, told apart by its code. A plan that
// does not include the request is not an empty account: topping up does not help.
func TestMeshyPlanUpgradeIsNotInsufficientBalance1194(t *testing.T) {
	mapping := connectionMapping(t, "meshy")
	for name, tc := range map[string]struct {
		body string
		want generation.FailureClass
	}{
		"plan":            {`{"type":"permission_denied","code":"plan_upgrade_required","message":"Upgrade your plan"}`, generation.FailurePlanUpgradeRequired},
		"plan, any words": {`{"type":"permission_denied","code":"plan_upgrade_required","message":"credit limit"}`, generation.FailurePlanUpgradeRequired},
		"credits":         {`{"type":"insufficient_credits","code":"insufficient_credits","message":"Insufficient funds"}`, generation.FailureInsufficientBalance},
		"credit limit":    {`{"type":"insufficient_credits","code":"credit_limit_reached","message":"API key credit limit reached"}`, generation.FailureCredentialQuota},
		"message only":    {`{"message":"Insufficient funds"}`, generation.FailureInsufficientBalance},
		"no body":         {``, generation.FailureInsufficientBalance},
	} {
		failure := classify(t, mapping, http.StatusPaymentRequired, tc.body)
		if failure.Class != tc.want || failure.Retryable || failure.Ambiguous {
			t.Errorf("%s = %+v, want a definite %s", name, failure, tc.want)
		}
	}
}

// Only a code declared before_status_ranges outranks its status: the other
// codes of the map keep their place behind it.
func TestDeclaredCodeOutranksItsStatusOnlyWhenItSaysSo1194(t *testing.T) {
	mapping := &generation.ErrorMapping{
		HTTPStatusRanges: []generation.HTTPStatusClass{{Min: 402, Max: 402, Class: string(generation.FailureInsufficientBalance)}},
		UpstreamCodeMap: map[string]generation.ErrorClassRule{
			"specific": {Class: string(generation.FailurePlanUpgradeRequired), BeforeStatusRanges: true},
			"plain":    {Class: string(generation.FailureRejected)},
		},
	}
	if got := classify(t, mapping, 402, `{"code":"specific"}`); got.Class != generation.FailurePlanUpgradeRequired {
		t.Errorf("specific = %+v", got)
	}
	if got := classify(t, mapping, 402, `{"code":"plain"}`); got.Class != generation.FailureInsufficientBalance {
		t.Errorf("plain = %+v", got)
	}
}
