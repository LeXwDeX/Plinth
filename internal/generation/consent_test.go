package generation

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

type consentKernel struct{ offering Offering }

func (k consentKernel) Offering(id OfferingID) (Offering, bool) {
	return k.offering, id == k.offering.ID
}

// ConsentedInput is the one place retry and reroll freeze an Offering's extra
// credit consent: it sets the flag on an Offering that declares one and
// leaves the input alone otherwise (no flag, unknown Offering, or a kernel
// that cannot look Offerings up).
func TestConsentedInputSetsOnlyTheDeclaredFlag(t *testing.T) {
	t.Parallel()
	declared := Offering{ID: "vendor/model", NativePricing: &schema.NativePricing{ConsentParameter: "authorize_extra_credits"}}
	plain := Offering{ID: "vendor/plain"}
	input := json.RawMessage(`{"prompt":"a","authorize_extra_credits":false}`)
	for name, test := range map[string]struct {
		kernel any
		id     OfferingID
		want   string
	}{
		"declared flag is set": {consentKernel{declared}, "vendor/model", `{"authorize_extra_credits":true,"prompt":"a"}`},
		"no flag, unchanged":   {consentKernel{plain}, "vendor/plain", string(input)},
		"unknown, unchanged":   {consentKernel{declared}, "vendor/other", string(input)},
		"no lookup, unchanged": {struct{}{}, "vendor/model", string(input)},
	} {
		got, err := ConsentedInput(test.kernel, test.id, input)
		if err != nil || string(got) != test.want {
			t.Errorf("%s: got %s, %v; want %s", name, got, err, test.want)
		}
	}
	if _, err := ConsentedInput(consentKernel{declared}, "vendor/model", json.RawMessage(`[]`)); err == nil {
		t.Error("a non-object input of an Offering with the flag was accepted")
	}
}
