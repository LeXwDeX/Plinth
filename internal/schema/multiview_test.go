package schema_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

func multiviewReferenceAssets(minItems, maxItems int) schema.Parameter {
	return schema.Parameter{
		Name: "reference_assets", Type: "asset-array", Semantic: schema.SemanticReferenceImage,
		MinItems: minItems, MaxItems: maxItems,
	}
}

func multiviewReferenceViews() schema.Parameter {
	return schema.Parameter{
		Name: "reference_views", Type: "string-array", Semantic: schema.SemanticReferenceViews,
		Options: []schema.ParameterOption{
			{Value: "front", Label: "正面"}, {Value: "left", Label: "左侧"},
			{Value: "back", Label: "背面"}, {Value: "right", Label: "右侧"},
		},
	}
}

var multiviewTestDefaults = schema.MultiviewDefaults{
	RequiredView: "front", MinimumViews: 2, ViewOrder: []string{"front", "left", "back", "right"},
}

// A declared ordered Offering (Meshy 7.1 multiview, #752) reads its own views
// and labels, and its lower bound is its own reference_assets min_items.
func TestMultiviewSpecReadsTheOrderedDeclaration(t *testing.T) {
	offering := schema.Offering{
		Parameters: []schema.Parameter{multiviewReferenceAssets(1, 4)},
		Multiview: &schema.MultiviewDeclaration{Mode: schema.MultiviewOrdered, Views: []schema.MultiviewView{
			{Value: "front", Label: "正面"}, {Value: "left", Label: "左侧"},
			{Value: "back", Label: "背面"}, {Value: "right", Label: "右侧"},
		}},
		ProviderOptions: json.RawMessage(`{"endpoint":"multi-image-to-3d"}`),
	}
	spec, ok := offering.MultiviewSpec(multiviewTestDefaults)
	if !ok {
		t.Fatal("declared ordered Offering is not a multiview step")
	}
	want := schema.MultiviewSpec{
		Mode: schema.MultiviewOrdered, Views: offering.Multiview.Views,
		RequiredView: "front", MinItems: 1, MaxItems: 4, FirstViewOnly: true,
	}
	if !reflect.DeepEqual(spec, want) {
		t.Fatalf("spec = %+v, want %+v", spec, want)
	}
	if spec.ViewLabel("left") != "左侧" || spec.ViewLabel("side") != "" {
		t.Fatalf("labels = %q/%q", spec.ViewLabel("left"), spec.ViewLabel("side"))
	}
}

// An Offering without the field but with a reference-views parameter (Tripo)
// is labelled; its views come from the parameter options, and its lower bound
// is at least the chat minimum_views.
func TestMultiviewSpecDerivesLabelledFromTheReferenceViewsParameter(t *testing.T) {
	offering := schema.Offering{Parameters: []schema.Parameter{multiviewReferenceAssets(1, 4), multiviewReferenceViews()}}
	spec, ok := offering.MultiviewSpec(multiviewTestDefaults)
	if !ok || spec.Mode != schema.MultiviewLabelled || spec.Legacy {
		t.Fatalf("spec = %+v ok=%v, want labelled", spec, ok)
	}
	if got := spec.ViewValues(); !reflect.DeepEqual(got, []string{"front", "left", "back", "right"}) {
		t.Fatalf("views = %v", got)
	}
	if spec.ViewLabel("back") != "背面" || spec.MinItems != 2 || spec.MaxItems != 4 || spec.RequiredView != "front" {
		t.Fatalf("spec = %+v", spec)
	}
}

// A frozen Offering snapshot from before the declaration (a historical Meshy
// multiview Task, #752 P1) keeps reading as ordered from its endpoint, in the
// platform view order, without labels.
func TestMultiviewSpecKeepsTheLegacyEndpointOfFrozenOfferings(t *testing.T) {
	offering := schema.Offering{
		Parameters:      []schema.Parameter{multiviewReferenceAssets(1, 4)},
		ProviderOptions: json.RawMessage(`{"endpoint":"multi-image-to-3d"}`),
	}
	spec, ok := offering.MultiviewSpec(schema.MultiviewDefaults{})
	if !ok || spec.Mode != schema.MultiviewOrdered || !spec.Legacy {
		t.Fatalf("spec = %+v ok=%v, want legacy ordered", spec, ok)
	}
	if got := spec.ViewValues(); !reflect.DeepEqual(got, []string{"front", "left", "back", "right"}) {
		t.Fatalf("views = %v", got)
	}
	if spec.ViewLabel("front") != "" || spec.MinItems != 1 || spec.MaxItems != 4 || spec.FirstViewOnly {
		t.Fatalf("spec = %+v", spec)
	}
	custom, _ := offering.MultiviewSpec(schema.MultiviewDefaults{ViewOrder: []string{"front", "back"}})
	if got := custom.ViewValues(); !reflect.DeepEqual(got, []string{"front", "back"}) {
		t.Fatalf("custom order views = %v", got)
	}
}

// #752 review: an Offering without the declaration (an external or older
// Catalog, or a frozen snapshot) keeps the rules of before #752 when it runs:
// its lower bound is at least minimum_views, and every position is a view, so
// it is not first_view_only. A declared ordered spec is.
func TestLegacyMultiviewSpecKeepsTheMinimumViewsAndReadsEveryPosition(t *testing.T) {
	legacy := schema.Offering{
		Parameters:      []schema.Parameter{multiviewReferenceAssets(1, 4)},
		ProviderOptions: json.RawMessage(`{"endpoint":"multi-image-to-3d"}`),
	}
	spec, ok := legacy.MultiviewSpec(multiviewTestDefaults)
	if !ok || !spec.Legacy || spec.MinItems != 2 || spec.FirstViewOnly {
		t.Fatalf("legacy spec = %+v ok=%v, want min 2 and every position a view", spec, ok)
	}
	if order := (schema.MultiviewDefaults{}).Order(); !reflect.DeepEqual(order, []string{"front", "left", "back", "right"}) {
		t.Fatalf("platform order = %v", order)
	}
}

// A plain multi-reference Offering, and one on another endpoint, take no
// several views.
func TestMultiviewSpecRefusesPlainReferenceOfferings(t *testing.T) {
	for name, offering := range map[string]schema.Offering{
		"plain":          {Parameters: []schema.Parameter{multiviewReferenceAssets(1, 4)}},
		"other endpoint": {Parameters: []schema.Parameter{multiviewReferenceAssets(1, 4)}, ProviderOptions: json.RawMessage(`{"endpoint":"image-to-3d"}`)},
		"bad options":    {ProviderOptions: json.RawMessage(`[]`)},
	} {
		if spec, ok := offering.MultiviewSpec(multiviewTestDefaults); ok {
			t.Errorf("%s: spec = %+v, want none", name, spec)
		}
	}
}

// The declaration wins over the endpoint, and it round-trips through the frozen
// Offering JSON.
func TestMultiviewDeclarationRoundTripsThroughTheFrozenOffering(t *testing.T) {
	offering := schema.Offering{
		Parameters:      []schema.Parameter{multiviewReferenceAssets(1, 4)},
		Multiview:       &schema.MultiviewDeclaration{Mode: schema.MultiviewOrdered, Views: []schema.MultiviewView{{Value: "front", Label: "正面"}}},
		ProviderOptions: json.RawMessage(`{"endpoint":"multi-image-to-3d"}`),
	}
	encoded, err := json.Marshal(offering)
	if err != nil {
		t.Fatal(err)
	}
	var frozen schema.Offering
	if err := json.Unmarshal(encoded, &frozen); err != nil {
		t.Fatal(err)
	}
	spec, ok := frozen.MultiviewSpec(multiviewTestDefaults)
	if !ok || spec.Legacy || !reflect.DeepEqual(spec.ViewValues(), []string{"front"}) {
		t.Fatalf("spec = %+v ok=%v", spec, ok)
	}
	plain, _ := json.Marshal(schema.Offering{})
	if json.Valid(plain) && containsKey(plain, "multiview") {
		t.Fatalf("an undeclared Offering writes the multiview key: %s", plain)
	}
}

func containsKey(encoded []byte, key string) bool {
	var values map[string]json.RawMessage
	_ = json.Unmarshal(encoded, &values)
	_, exists := values[key]
	return exists
}
