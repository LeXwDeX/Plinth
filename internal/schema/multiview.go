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
	// MultiviewMarked: the upstream takes its own mark of the side each picture
	// shows, through a reference-image-labels parameter (Rodin, #1392). A view
	// may repeat and none is required.
	MultiviewMarked MultiviewMode = "marked"
)

// Valid reports whether the mode is one the platform knows.
func (mode MultiviewMode) Valid() bool {
	return mode == MultiviewLabelled || mode == MultiviewOrdered || mode == MultiviewMarked
}

// MultiviewView is one view an Offering takes: the platform view key and its
// Schema label.
type MultiviewView struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	// Mark is the upstream's mark of the view, declared by a marked Offering
	// only (#1392). It stays on the server: a MultiviewSpec never lists it.
	Mark string `json:"mark,omitempty"`
}

// MultiviewDeclaration is the Offering's declaration that it takes several
// views of one object (#752). An ordered Offering lists its views; a labelled
// Offering reads them from its reference-views parameter; a marked Offering
// lists each view with the upstream's mark, whose label is the mark's option of
// the reference-image-labels parameter (#1392). Code reads it only through
// Offering.MultiviewSpec.
type MultiviewDeclaration struct {
	Mode  MultiviewMode   `json:"mode"`
	Views []MultiviewView `json:"views,omitempty"`
	// UnknownView is a marked Offering's view for a picture whose side is not
	// known; its mark fills the pictures no one marked.
	UnknownView string `json:"unknown_view,omitempty"`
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
	Mode  MultiviewMode   `json:"mode"`
	Views []MultiviewView `json:"views"`
	// RequiredView is empty for a marked step, which needs no view in
	// particular (#1392).
	RequiredView string `json:"required_view,omitempty"`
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
	// DefaultViews are the views the upload panel starts a marked step's
	// pictures with, by position (#1392): the platform view order, then the
	// unknown view. Empty for the other modes, which start with Views.
	DefaultViews []string `json:"default_views,omitempty"`
	// marks are a marked Offering's upstream marks by view key, and unknown is
	// its unknown view. They are not projected.
	marks   map[string]string
	unknown string
}

// Mark is the upstream's mark of a view of a marked Offering, or "" when the
// Offering does not mark it (#1392).
func (spec MultiviewSpec) Mark(view string) string { return spec.marks[view] }

// UnknownMark is the mark of a marked Offering for a picture whose side is not
// known (#1392).
func (spec MultiviewSpec) UnknownMark() string { return spec.marks[spec.unknown] }

// ViewOfMark is the view a mark of a marked Offering names, or "" (#1392).
func (spec MultiviewSpec) ViewOfMark(mark string) string {
	for _, view := range spec.Views {
		if spec.marks[view.Value] == mark {
			return view.Value
		}
	}
	return ""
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
	parameter := offering.semanticParameter(SemanticReferenceViews)
	switch {
	case offering.Multiview != nil && offering.Multiview.Mode == MultiviewMarked:
		spec.markViews(offering, defaults)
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
	if spec.Mode != MultiviewMarked {
		spec.RequiredView = defaults.RequiredView
	}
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

// markViews fills the spec of a marked Offering (#1392): its declared views
// with the labels of their marks, the marks kept apart, and the views the
// upload panel starts with.
func (spec *MultiviewSpec) markViews(offering Offering, defaults MultiviewDefaults) {
	labels := map[string]string{}
	if parameter := offering.semanticParameter(SemanticReferenceImageLabels); parameter != nil {
		for _, option := range parameter.Options {
			labels[option.Value] = option.Label
		}
	}
	spec.Mode, spec.unknown = MultiviewMarked, offering.Multiview.UnknownView
	spec.marks = make(map[string]string, len(offering.Multiview.Views))
	for _, view := range offering.Multiview.Views {
		spec.marks[view.Value] = view.Mark
		spec.Views = append(spec.Views, MultiviewView{Value: view.Value, Label: labels[view.Mark]})
	}
	for _, view := range append(append([]string(nil), defaults.Order()...), spec.unknown) {
		if spec.marks[view] != "" {
			spec.DefaultViews = append(spec.DefaultViews, view)
		}
	}
}

func (offering Offering) semanticParameter(semantic ParameterSemantic) *Parameter {
	for index := range offering.Parameters {
		if offering.Parameters[index].Semantic == semantic {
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
