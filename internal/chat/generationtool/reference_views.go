package generationtool

import (
	"encoding/json"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// ReferenceViews reads the view of each reference picture of a step whose
// Offering takes several views of one object (#65), from its frozen input and
// the Offering's normalized multiview spec (#752): a labelled step's
// reference-views argument, or the spec's view order when the input leaves it
// out. An ordered step's first picture is its front and the others are other
// views, named "" (#752); a historical ordered snapshot names its pictures by
// position as before. A marked step's views are its frozen marks (#1392). ok is
// false for an Offering that takes no several views, and for a marked one whose
// input carries no marks.
func ReferenceViews(offering generation.Offering, input json.RawMessage) (views []string, ok bool) {
	var values map[string]json.RawMessage
	if json.Unmarshal(input, &values) != nil {
		return nil, false
	}
	spec, declared := offering.MultiviewSpec(schema.MultiviewDefaults{})
	if !declared {
		return nil, false
	}
	if spec.Mode == schema.MultiviewMarked {
		return markedReferenceViews(offering, spec, values)
	}
	var parameter *generation.Parameter
	pictures := 0
	for index := range offering.Parameters {
		switch offering.Parameters[index].Semantic {
		case generation.SemanticReferenceViews:
			parameter = &offering.Parameters[index]
		case generation.SemanticReferenceImage:
			var assets []json.RawMessage
			if json.Unmarshal(values[offering.Parameters[index].Name], &assets) == nil {
				pictures = len(assets)
			}
		}
	}
	if spec.Mode == schema.MultiviewOrdered && !spec.Legacy {
		// #752: an ordered Offering reads the first picture as the front and
		// the others in any order, so only the first carries a view; the
		// others are other views ("").
		for index := 0; index < pictures && len(spec.Views) > 0; index++ {
			view := ""
			if index == 0 {
				view = spec.Views[0].Value
			}
			views = append(views, view)
		}
		return views, len(views) > 0
	}
	if spec.Mode == schema.MultiviewLabelled && parameter != nil &&
		json.Unmarshal(values[parameter.Name], &views) == nil && len(views) > 0 {
		return views, true
	}
	for _, view := range spec.ViewValues() {
		if len(views) >= pictures {
			break
		}
		views = append(views, view)
	}
	if spec.Mode == schema.MultiviewOrdered {
		// An ordered Offering carries the views by position; the spec's view
		// order names them for the note and the approval card (#243).
		return views, len(views) > 0
	}
	return views, true
}

// ReferenceViewsNote says which views a multiview step is made from, such as
// "由 正面 / 左侧 / 背面 视图生成", with the Offering's own view labels. Empty
// when the tool names no reference_note result or the step is not one.
func ReferenceViewsNote(tool catalog.ChatToolSchema, offering generation.Offering,
	multiview catalog.ChatThreeViewMultiviewSchema, input json.RawMessage, text func(string) string) string {
	if tool.ResultFields.ReferenceNote == "" || multiview.ViewsNote == "" {
		return ""
	}
	views, ok := StepReferenceViews(tool.Name, offering, multiview, input)
	if !ok || len(views) == 0 {
		return ""
	}
	if text == nil {
		text = func(value string) string { return value }
	}
	labels := make([]string, 0, len(views))
	for _, view := range views {
		labels = append(labels, text(ReferenceViewDisplayLabel(offering, multiview, view)))
	}
	note := multiview.ViewsNote
	if spec, _ := offering.MultiviewSpec(schema.MultiviewDefaults{}); spec.FirstViewOnly && multiview.OrderedViewsNote != "" {
		// #752 review: the upstream reads only the first picture as the front,
		// and a picture that is no group's view is not checked, so the note
		// says the first picture is read as the front.
		note = multiview.OrderedViewsNote
	}
	return strings.ReplaceAll(text(note), "{views}", strings.Join(labels, multiview.ViewSeparator))
}

// ReferenceViewDisplayLabel is what a picture's view is called on the note and
// the approval card: the Offering's label of the view, or, for a picture of an
// ordered step after the first (an empty view, #752), the Schema's
// other_view_label.
func ReferenceViewDisplayLabel(offering generation.Offering, multiview catalog.ChatThreeViewMultiviewSchema, view string) string {
	if view == "" {
		return multiview.OtherViewLabel
	}
	return ReferenceViewLabel(offering, view)
}

// ReferenceViewLabel is the label the Offering's normalized multiview spec
// gives a view key (#752), or the key when it has none (a historical ordered
// snapshot).
func ReferenceViewLabel(offering generation.Offering, view string) string {
	if spec, ok := offering.MultiviewSpec(schema.MultiviewDefaults{}); ok {
		if label := spec.ViewLabel(view); label != "" {
			return label
		}
	}
	return view
}
