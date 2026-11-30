package httpapi_test

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// meshy626Offerings are the Meshy Offerings whose default native quote carries
// consented extras since #626 (Ultra geometry, 8K, texture).
var meshy626Offerings = map[generation.OfferingID]bool{
	"meshy/meshy-7.1/text-to-3d":   true,
	"meshy/meshy-7.1/image-to-3d":  true,
	"meshy/meshy-t2.5/image-to-3d": true,
}

// meshy626Consent adds the consent the approving person gives on the card to
// a fixture input for one of those Offerings (named, or the capability
// default) unless the input names the flag itself. Other Offerings keep their
// input as written, so consent refusals elsewhere stay visible.
func meshy626Consent(t *testing.T, module *generation.Module, command generation.SubmitCommand) json.RawMessage {
	t.Helper()
	id := command.OfferingID
	if id == "" {
		resolved, err := module.DefaultOfferingID(command.Capability)
		if err != nil {
			return command.Input
		}
		id = resolved
	}
	offering, ok := module.Offering(id)
	if !ok || !meshy626Offerings[id] {
		return command.Input
	}
	values := map[string]json.RawMessage{}
	if json.Unmarshal(command.Input, &values) != nil {
		return command.Input
	}
	if _, named := values[offering.ExtraConsentParameter()]; named {
		return command.Input
	}
	consented, err := offering.WithExtraConsent(command.Input)
	if err != nil {
		t.Fatal(err)
	}
	return consented
}
