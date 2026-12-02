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
// out; an ordered step names its pictures by position. ok is false for an
// Offering that takes no several views.
func ReferenceViews(offering generation.Offering, input json.RawMessage) (views []string, ok bool) {
	var values map[string]json.RawMessage
	if json.Unmarshal(input, &values) != nil {
		return nil, false
	}
	spec, declared := offering.MultiviewSpec(schema.MultiviewDefaults{})
	if !declared {
		return nil, false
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
	views, ok := ReferenceViews(offering, input)
	if !ok || len(views) == 0 {
		return ""
	}
	if text == nil {
		text = func(value string) string { return value }
	}
	labels := make([]string, 0, len(views))
	for _, view := range views {
		labels = append(labels, text(ReferenceViewLabel(offering, view)))
	}
	return strings.ReplaceAll(text(multiview.ViewsNote), "{views}", strings.Join(labels, multiview.ViewSeparator))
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
