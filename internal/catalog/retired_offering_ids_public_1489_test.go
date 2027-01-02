package catalog_test

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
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

// A removed Offering id the document declares is known from nowhere else: a
// disabled Offering kept for the same capability does not take its place, so
// the server still moves a lock on either one.
func TestDeclaredRetiredOfferingStaysBesideAKeptOne1489(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	const kept, removed = "meshy/meshy-7/text-to-3d", "meshy/meshy-7/text-to-3d-removed"
	frontend := document["application"].(map[string]any)["runtime"].(map[string]any)["frontend"].(map[string]any)
	entry := frontend["retired_generation_models"].([]any)[0].(map[string]any)
	entry["offering_ids"] = map[string]any{"text-to-3d": removed}
	if raw, err = json.Marshal(document); err != nil {
		t.Fatal(err)
	}
	product, err := catalog.Load(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{kept, removed} {
		if successor, ok := product.SuccessorOffering(schemacontract.OfferingID(id)); !ok || successor != "meshy/meshy-7.5/text-to-3d" {
			t.Errorf("successor of %s = %q %v", id, successor, ok)
		}
	}
}
