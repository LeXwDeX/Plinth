package meshy_test

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// consented adds the Offering's extra-credit consent to a test input, the way
// an approval card (Agent, MCP) does before the step is frozen (#626: the
// default Meshy 7.1 and t2.5 image quotes carry Ultra/8K/texture extras). An
// input that names the flag itself is kept as written.
func consented(t *testing.T, offering generation.Offering, raw []byte) []byte {
	t.Helper()
	name := offering.ExtraConsentParameter()
	if name == "" {
		return raw
	}
	values := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &values); err != nil {
		t.Fatal(err)
	}
	if _, named := values[name]; named {
		return raw
	}
	values[name] = json.RawMessage(`true`)
	encoded, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
