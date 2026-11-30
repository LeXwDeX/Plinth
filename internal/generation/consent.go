package generation

import "encoding/json"

// ConsentedInput sets the extra-credit consent on the input of an Offering
// that declares one, for a step whose ExecutionGrant (a person's card or the
// session approval mode) is the consent, as for the Agent, MCP, retry and
// reroll steps. An input frozen before its Offering quoted extras (#626:
// Meshy 7.1 and t2.5 image, priced natively since) would otherwise be refused
// with no way to consent. kernel is whatever prepares the step: one that
// cannot look Offerings up, or does not know the Offering, keeps the input
// as it is.
func ConsentedInput(kernel any, id OfferingID, input json.RawMessage) (json.RawMessage, error) {
	lookup, ok := kernel.(interface {
		Offering(OfferingID) (Offering, bool)
	})
	if !ok {
		return input, nil
	}
	offering, found := lookup.Offering(id)
	if !found {
		return input, nil
	}
	return offering.WithExtraConsent(input)
}
