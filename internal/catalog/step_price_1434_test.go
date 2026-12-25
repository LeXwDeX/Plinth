package catalog

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// The price a processing step names before it is prepared is the one its
// normalized input freezes, also when the step names another value for a fixed
// parameter, which the normalization replaces (#1434).
func TestAStepsPriceIsThatOfItsNormalizedInput1434(t *testing.T) {
	loaded, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	fixed := 0
	for _, offering := range loaded.byID {
		if offering.Domain != schema.DomainProcessing {
			continue
		}
		for _, parameter := range offering.Parameters {
			if !parameter.Fixed || len(parameter.Options) == 0 {
				continue
			}
			value, err := json.Marshal(map[string]any{parameter.Name: []any{parameter.Options[0].Value}})
			if err != nil {
				t.Fatal(err)
			}
			step, err := offering.WithExtraConsent(value)
			if err != nil {
				t.Fatal(err)
			}
			normalized := normalizedStep1434(t, offering, step)
			if normalized == nil {
				continue
			}
			if offering.NativePricing != nil {
				shown, showErr := offering.DefaultNativeQuote(step)
				frozen, freezeErr := offering.EvaluateNativeQuote(normalized)
				if showErr != nil || freezeErr != nil || !schema.SameNativeQuote(shown, frozen) {
					t.Errorf("%s shows %+v (%v), freezes %+v (%v)", offering.ID, shown, showErr, frozen, freezeErr)
				}
			} else if shown, err := offering.DefaultTotalCredits(step); err != nil || shown != offering.EstimateTotalCredits(normalized) {
				t.Errorf("%s shows %d (%v), freezes %d", offering.ID, shown, err, offering.EstimateTotalCredits(normalized))
			}
			fixed++
		}
	}
	if fixed == 0 {
		t.Fatal("no processing Offering has a fixed choice")
	}
}

// normalizedStep1434 normalizes a step with whichever source its Offering takes, nil
// for one that also needs a value only the person can give.
func normalizedStep1434(t *testing.T, offering schema.Offering, step json.RawMessage) json.RawMessage {
	t.Helper()
	for _, parameter := range offering.Parameters {
		if _, source := schema.SourceParameterRole(parameter); !source {
			continue
		}
		values := map[string]json.RawMessage{}
		if err := json.Unmarshal(step, &values); err != nil {
			t.Fatal(err)
		}
		values[parameter.Name] = json.RawMessage(`"source"`)
		input, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		normalized, err := normalizeInput(offering, input)
		if err == nil {
			return normalized
		}
	}
	return nil
}
