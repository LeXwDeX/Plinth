package schema

import "encoding/json"

// MultiviewMode says how an Offering that takes several views of one object
// learns which view each reference picture is (#752).
type MultiviewMode string

const (
	// MultiviewLabelled: a reference-views parameter names the view of each
	// picture (Tripo multiview).
	MultiviewLabelled MultiviewMode = "labelled"
	// MultiviewOrdered: the upstream reads the views from the picture order
	// and takes no view argument (Meshy multi-image).
	MultiviewOrdered MultiviewMode = "ordered"
)

// Valid reports whether the mode is one the platform knows.
func (mode MultiviewMode) Valid() bool {
	return mode == MultiviewLabelled || mode == MultiviewOrdered
}

// MultiviewView is one view an Offering takes: the platform view key and its
// Schema label.
type MultiviewView struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

// MultiviewDeclaration is the Offering's public declaration that it takes
// several views of one object (#752). An ordered Offering lists its views; a
// labelled Offering reads them from its reference-views parameter. Code reads
// it only through Offering.MultiviewSpec.
type MultiviewDeclaration struct {
	Mode  MultiviewMode   `json:"mode"`
	Views []MultiviewView `json:"views,omitempty"`
}

// MultiviewDefaults are the chat three-view settings a multiview spec needs:
// the view every step must contain, the fewest views of a labelled step and the
// platform view order. The catalog fills it from
// chat.three_view.multiview; schema does not import the catalog.
type MultiviewDefaults struct {
	RequiredView string
	MinimumViews int
	ViewOrder    []string
}

// PlatformMultiviewViewOrder is the platform's multiview key order used when
// the Schema declares no view order (a historical Catalog). It is the one copy
// of that order; callers must not modify it.
var PlatformMultiviewViewOrder = []string{"front", "left", "back", "right"}

// Order is the declared view order, or the platform's when none is declared.
func (defaults MultiviewDefaults) Order() []string {
	if len(defaults.ViewOrder) > 0 {
		return defaults.ViewOrder
	}
	return PlatformMultiviewViewOrder
}

// legacyMultiviewEndpoint is the provider endpoint that made an Offering an
// order-only multiview step before the declaration existed. Only frozen
// Offering snapshots of historical Tasks reach it (#752 P1).
const legacyMultiviewEndpoint = "multi-image-to-3d"

// MultiviewSpec is the normalized multiview shape of an Offering: every reader
// (Agent tools, Catalog selection, approval cards, the public projection)
// uses it instead of reading the parameters or the provider options.
type MultiviewSpec struct {
	Mode         MultiviewMode   `json:"mode"`
	Views        []MultiviewView `json:"views"`
	RequiredView string          `json:"required_view,omitempty"`
	// MinItems and MaxItems bound the pictures, from the Offering's one
	// reference-image asset-array parameter. A labelled step takes at least
	// MinimumViews.
	MinItems int `json:"min_items"`
	MaxItems int `json:"max_items"`
	// Legacy marks a spec read from an Offering without the declaration (the
	// provider endpoint): a frozen snapshot of a historical Task, or an
	// external or older Catalog. It is not public. Such a step keeps the rules
	// of before #752 when it runs: the views are a contiguous prefix of the
	// view order and at least MinimumViews (MinItems is raised to it).
	Legacy bool `json:"-"`
	// FirstViewOnly marks an ordered spec whose upstream knows only that the
	// first picture is the required view (#752): the views list what may be
	// sent, but no picture after the first carries a view the upstream reads.
	// A legacy spec reads every position as a view and leaves it out.
	FirstViewOnly bool `json:"first_view_only,omitempty"`
}

// ViewValues lists the view keys in the spec's order.
func (spec MultiviewSpec) ViewValues() []string {
	values := make([]string, 0, len(spec.Views))
	for _, view := range spec.Views {
		values = append(values, view.Value)
	}
	return values
}

// ViewLabel is the spec's label of a view key, or "" when it has none.
func (spec MultiviewSpec) ViewLabel(value string) string {
	for _, view := range spec.Views {
		if view.Value == value {
			return view.Label
		}
	}
	return ""
}

// MultiviewSpec normalizes how the Offering takes several views of one object
// (#752), in three steps:
//  1. the declared multiview field;
//  2. no field, but a reference-views parameter: labelled, views from its
//     options;
//  3. no field, but the order-only multi-image provider endpoint: ordered in
//     the platform view order (Legacy). This branch keeps the frozen Offering
//     snapshots of historical Tasks readable and an external Catalog without
//     the field running under the rules of before #752; the shipped Catalog
//     declares the field.
//
// ok is false for an Offering that does not take several views (a plain
// multi-reference Offering included).
func (offering Offering) MultiviewSpec(defaults MultiviewDefaults) (MultiviewSpec, bool) {
	var spec MultiviewSpec
	parameter := offering.referenceViewsParameter()
	switch {
	case offering.Multiview != nil:
		spec.Mode = offering.Multiview.Mode
		if spec.Mode == MultiviewOrdered || parameter == nil {
			spec.Views = append([]MultiviewView(nil), offering.Multiview.Views...)
		} else {
			spec.Views = viewsOfParameter(*parameter)
		}
	case parameter != nil:
		spec.Mode = MultiviewLabelled
		spec.Views = viewsOfParameter(*parameter)
	case offering.legacyMultiImageEndpoint():
		spec.Mode, spec.Legacy = MultiviewOrdered, true
		for _, value := range defaults.Order() {
			spec.Views = append(spec.Views, MultiviewView{Value: value})
		}
	default:
		return MultiviewSpec{}, false
	}
	spec.RequiredView = defaults.RequiredView
	for _, candidate := range offering.Parameters {
		if candidate.Semantic == SemanticReferenceImage && candidate.Type == "asset-array" {
			spec.MinItems, spec.MaxItems = candidate.MinItems, candidate.MaxItems
			break
		}
	}
	if (spec.Mode == MultiviewLabelled || spec.Legacy) && spec.MinItems < defaults.MinimumViews {
		spec.MinItems = defaults.MinimumViews
	}
	spec.FirstViewOnly = spec.Mode == MultiviewOrdered && !spec.Legacy
	return spec, true
}

func (offering Offering) referenceViewsParameter() *Parameter {
	for index := range offering.Parameters {
		if offering.Parameters[index].Semantic == SemanticReferenceViews {
			return &offering.Parameters[index]
		}
	}
	return nil
}

// legacyMultiImageEndpoint reads the provider endpoint of a frozen Offering
// that predates the multiview declaration. No other code reads the endpoint to
// decide multiview behavior.
func (offering Offering) legacyMultiImageEndpoint() bool {
	var options struct {
		Endpoint string `json:"endpoint"`
	}
	return len(offering.ProviderOptions) > 0 && json.Unmarshal(offering.ProviderOptions, &options) == nil &&
		options.Endpoint == legacyMultiviewEndpoint
}

func viewsOfParameter(parameter Parameter) []MultiviewView {
	views := make([]MultiviewView, 0, len(parameter.Options))
	for _, option := range parameter.Options {
		views = append(views, MultiviewView{Value: option.Value, Label: option.Label})
	}
	return views
}
