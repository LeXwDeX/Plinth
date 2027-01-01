package catalog_test

import (
	"testing"
)

// #1489: the browser is never given a disabled Offering, so the public entry of
// a retired model names the ones the Catalog keeps. A lock on one of them is
// then shown as its successor; a model the Catalog knows no Offering id of
// names none, because the server does not move such a lock either.
func TestPublicSchemaNamesTheRetiredOfferingsTheServerMoves1489(t *testing.T) {
	application := defaultApplication(t)
	named := map[string]map[string]string{}
	for _, entry := range application.Public().Runtime.Frontend.RetiredGenerationModels {
		ids := map[string]string{}
		for capability, id := range entry.OfferingIDs {
			ids[string(capability)] = string(id)
		}
		named[entry.ModelID] = ids
	}
	if got := named["meshy-7"]; len(got) != 2 || got["image-to-3d"] != "meshy/meshy-7/image-to-3d" || got["text-to-3d"] != "meshy/meshy-7/text-to-3d" {
		t.Errorf("meshy-7 offering_ids = %v", got)
	}
	if got := named["nano-banana-2"]; len(got) != 2 {
		t.Errorf("nano-banana-2 offering_ids = %v, want the declared two", got)
	}
	if got := named["gemini-3-pro-image"]; len(got) != 0 {
		t.Errorf("gemini-3-pro-image offering_ids = %v, want none", got)
	}
}
