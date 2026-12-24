package generationtool

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// A marked multiview Offering (#1392, Rodin) takes the upstream's own mark of
// the side each picture shows. Unlike a labelled or an ordered one, it lets a
// view repeat, needs no front and runs unmarked pictures, so a view the server
// would only guess from a picture's place in the list is never sent as a mark.

// takesMarkedViews reports whether an Offering is a marked multiview one.
func takesMarkedViews(offering generation.Offering) bool {
	spec, declared := offering.MultiviewSpec(schema.MultiviewDefaults{})
	return declared && spec.Mode == schema.MultiviewMarked
}

// repeatsView reports whether a view is named twice, which only a marked
// Offering takes.
func repeatsView(views []string) bool {
	seen := make(map[string]bool, len(views))
	for _, view := range views {
		if seen[view] {
			return true
		}
		seen[view] = true
	}
	return false
}

// needsNamedMarkedModel reports whether only a marked Offering takes the call's
// views and nobody chose one: neither the person's lock, the Agent's model
// argument, nor the plan or card option they agreed to. Such a call is a
// mistake, refused as before #1392 rather than moved to another paid model. A
// call whose lock or model argument names another model is left to that model's
// own view check, unless its views are loose. A pin on another model is not:
// the model choice passes over a pin that cannot take the views, so no view
// check would word what is wrong.
func (executor *Executor) needsNamedMarkedModel(ctx context.Context, command chat.ToolCommand,
	arguments map[string]json.RawMessage, pictures *multiviewPictures) bool {
	chosen := []string{executor.planModelLock(command, command.Tool.Capability)}
	if command.Tool.ModelArgument != "" {
		chosen = append(chosen, rawString(arguments[command.Tool.ModelArgument]))
	}
	chosen = slices.DeleteFunc(chosen, func(name string) bool { return strings.TrimSpace(name) == "" })
	names := append(slices.Clone(chosen), executor.pinnedModel(ctx, command, command.Tool.Capability))
	for _, offering := range executor.gateway.Offerings(command.Tool.Capability) {
		if takesMarkedViews(offering) && slices.ContainsFunc(names, func(name string) bool { return modelMatches(offering, name) }) {
			return false
		}
	}
	return pictures.loose || (len(chosen) == 0 && executor.onlyMarkedModelsTake(command.Tool.Capability, pictures))
}

// onlyMarkedModelsTake reports whether an available marked Offering takes the
// call's views and none of the other available multiview Offerings does: a
// corner or unknown view, or more pictures than they take. It is false when no
// other one is available: the model choice then refuses the call and names the
// models that are left (modelDefault).
func (executor *Executor) onlyMarkedModelsTake(capability generation.Capability, pictures *multiviewPictures) bool {
	input := modelInput{Views: pictures.Views, Guessed: pictures.guessed}
	marked, others := false, false
	for _, offering := range executor.availableOfferings(capability) {
		if !TakesSeveralViews(offering) {
			continue
		}
		accepts := multiviewAccepts(offering, input, executor.chat.ThreeView.Multiview)
		if takesMarkedViews(offering) {
			marked = marked || accepts
			continue
		}
		if accepts {
			return false
		}
		others = true
	}
	return marked && others
}

// markedViews are the pictures a marked Offering takes of a step, as indices
// into views, and whether the step can run: every view is one it marks (a
// three-view group leaves out a view it does not name) and their number is
// within its bounds. A group's step also needs the group's front and at least
// minimum_views views, whoever asks for it: paying for a whole step on the
// front alone is what the group's own "front only" button is for. Views read
// from the pictures' positions (guessed) are not checked: they are not sent.
func markedViews(spec schema.MultiviewSpec, defaults schema.MultiviewDefaults, views []string, group, guessed bool) ([]int, bool) {
	kept := make([]int, 0, len(views))
	front := false
	for index, view := range views {
		if !guessed && spec.Mark(view) == "" {
			if group {
				continue
			}
			return nil, false
		}
		kept, front = append(kept, index), front || view == defaults.RequiredView
	}
	minimum := spec.MinItems
	if group {
		minimum = max(minimum, defaults.MinimumViews)
	}
	return kept, len(kept) >= minimum && (spec.MaxItems <= 0 || len(kept) <= spec.MaxItems) && (front || !group)
}

// fitMarkedViews is fitMultiviewViews for a marked Offering.
func (executor *Executor) fitMarkedViews(command chat.ToolCommand, spec schema.MultiviewSpec,
	pictures *multiviewPictures, group bool) string {
	kept, fits := markedViews(spec, executor.chat.ThreeView.Multiview.MultiviewDefaults(), pictures.Views, group, pictures.guessed)
	if !fits {
		if group && !pictures.fromRequest {
			return executor.localized(command, executor.chat.ThreeView.Messages.GroupNotReady)
		}
		return executor.localized(command, executor.chat.ThreeView.Messages.ViewsInvalid)
	}
	urls, views := make([]string, 0, len(kept)), make([]string, 0, len(kept))
	for _, index := range kept {
		view := pictures.Views[index]
		if pictures.guessed {
			view = ""
		}
		views = append(views, view)
		if index < len(pictures.URLs) {
			urls = append(urls, pictures.URLs[index])
		}
	}
	pictures.URLs, pictures.Views, pictures.marked = urls, views, true
	return ""
}

// markedReferenceGroups orders the pictures of a marked step: the views come
// first, the front ahead of the others when one is there, and the anchors and
// style pictures follow. Rodin makes the material from the first picture, which
// a style picture must not be; and the model's limit cuts the tail, so it drops
// style pictures and never a view. The call's own pictures (turn) that it gave
// no views for get the real view of the ones that belong to a three-view group;
// the others stay unmarked.
func (executor *Executor) markedReferenceGroups(ctx context.Context, command chat.ToolCommand,
	pictures *multiviewPictures, identity, style, turn []string) (referenceGroups, error) {
	if pictures.fromHandles {
		pictures.URLs = append([]string(nil), turn...)
	}
	if pictures.guessed {
		viewOf, err := executor.groupViewsByURL(ctx, command)
		if err != nil {
			return referenceGroups{}, err
		}
		for index, url := range pictures.URLs {
			pictures.Views[index] = viewOf[url]
		}
	}
	front := slices.Index(pictures.Views, executor.chat.ThreeView.Multiview.RequiredView)
	pictures.URLs, pictures.Views = frontFirst(pictures.URLs, front), frontFirst(pictures.Views, front)

	groups := referenceGroups{URLs: append([]string(nil), pictures.URLs...), Classes: turnClasses(len(pictures.URLs)),
		Turn: len(pictures.URLs), TurnURLs: append([]string(nil), pictures.URLs...), StyleURLs: uniqueReferenceURLs(style)}
	add := func(urls []string, class referenceClass, count *int) {
		for _, url := range uniqueReferenceURLs(urls) {
			if !slices.Contains(groups.URLs, url) {
				groups.URLs, groups.Classes = append(groups.URLs, url), append(groups.Classes, class)
				*count++
			}
		}
	}
	add(identity, referenceClassIdentity, &groups.Identity)
	add(style, referenceClassStyle, &groups.Style)
	return groups, nil
}

// multiviewMarks is the reference-image-labels value of a marked step: one mark
// per picture that is sent, in their order. The views lead that list, and a
// picture without a view (an unlabelled one, a style picture) gets the unknown
// mark. Nothing is written when no picture has a known side, as
// referenceImageLabels does: the request then is the one without marks.
func (executor *Executor) multiviewMarks(offering generation.Offering, pictures *multiviewPictures, sent int) []string {
	spec, _ := offering.MultiviewSpec(executor.chat.ThreeView.Multiview.MultiviewDefaults())
	marks := make([]string, sent)
	known := false
	for index := range marks {
		marks[index] = spec.UnknownMark()
		if index < len(pictures.Views) && spec.Mark(pictures.Views[index]) != "" {
			marks[index] = spec.Mark(pictures.Views[index])
		}
		known = known || marks[index] != spec.UnknownMark()
	}
	if !known {
		return nil
	}
	return marks
}

// markedReferenceViews reads the views back from a marked step's frozen marks.
// ok is false without marks: a single picture, or several no one marked, has no
// view to state.
func markedReferenceViews(offering generation.Offering, spec schema.MultiviewSpec, values map[string]json.RawMessage) ([]string, bool) {
	parameter, declared := semanticParameter(offering, generation.SemanticReferenceImageLabels)
	var marks []string
	if !declared || json.Unmarshal(values[parameter.Name], &marks) != nil || len(marks) == 0 {
		return nil, false
	}
	views := make([]string, 0, len(marks))
	for _, mark := range marks {
		views = append(views, spec.ViewOfMark(mark))
	}
	return views, true
}

// StepReferenceViews is ReferenceViews for a step a tool ran. A marked Offering
// also runs the single-picture tool, whose view_labels are hints on ordinary
// references (#376): its card and reply keep saying how many pictures were
// used, so only the multiview tool's marks are stated as the step's views.
func StepReferenceViews(tool string, offering generation.Offering,
	multiview catalog.ChatThreeViewMultiviewSchema, input json.RawMessage) ([]string, bool) {
	if tool != multiview.Tool && takesMarkedViews(offering) {
		return nil, false
	}
	return ReferenceViews(offering, input)
}
