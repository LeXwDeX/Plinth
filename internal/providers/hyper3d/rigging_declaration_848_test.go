package hyper3d

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #848: the Rigging download is narrowed by selectRiggingModel from the first
// declared rule (files[0] in Observe). That is only the declared selector while
// the declaration, after the per-run filtering by when, is always exactly one
// rule. Giving a Rigging rule a when, or adding a second rule, would silently
// change which file is claimed, so the shipped declaration is pinned here for
// every value of every select parameter a run can freeze.
func TestRiggingDownloadDeclarationIsAlwaysExactlyOneRule(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, ok := product.Get("hyper3d/rigging/rodin-task")
	if !ok {
		t.Fatal("Rigging Offering missing")
	}
	var options wireOptions
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil || options.Endpoint != riggingEndpoint {
		t.Fatalf("provider options = %s, %v", offering.ProviderOptions, err)
	}
	declared, err := parseDownloadFiles(options.DownloadFiles, offering)
	if err != nil {
		t.Fatal(err)
	}
	if len(declared) != 1 || declared[0].When != nil || declared[0].NameSuffix != ".glb" {
		t.Fatalf("declared download files = %+v, want the single unconditional .glb selector", declared)
	}
	inputs := []map[string]any{{}}
	for _, parameter := range offering.Parameters {
		if parameter.Type != "select" {
			continue
		}
		var next []map[string]any
		for _, base := range inputs {
			for _, option := range parameter.Options {
				input := map[string]any{}
				for key, value := range base {
					input[key] = value
				}
				input[parameter.Name] = option.Value
				next = append(next, input)
			}
		}
		inputs = next
	}
	if len(inputs) < 2 {
		t.Fatalf("only %d frozen inputs were tried", len(inputs))
	}
	for _, input := range inputs {
		raw, _ := json.Marshal(input)
		active := activeDownloadFiles(declared, offering, options.RequestTemplate, raw)
		if len(active) != 1 || active[0].NameSuffix != ".glb" {
			t.Fatalf("input %s keeps %+v, want exactly the .glb selector", raw, active)
		}
	}
}
