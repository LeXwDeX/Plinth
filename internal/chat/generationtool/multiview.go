package generationtool

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// multiviewPictures are the pictures and views of one multiview step (#65,
// #433), bound by the server: from the person's structured request of the turn,
// from the three-view group the Agent named, or from the pictures the call
// itself names (handles, historical indices, this turn's or the selected
// pictures).
type multiviewPictures struct {
	URLs  []string
	Views []string
	// fromRequest: the turn's structured request named the pictures, so the
	// model it names is the one to run.
	fromRequest bool
	// fromHandles: the call named its own pictures, which the ordinary
	// reference path resolves; URLs is empty and the resolved references are
	// kept as they are (#433).
	fromHandles bool
	// group: the pictures are a finished three-view group's views. Such a
	// group may hold a view of the time before the views followed the
	// multiview keys (a "side"), which is left out instead of refusing. Every
	// other source names each picture itself, so an unsupported view refuses
	// the step rather than silently dropping a picture the person or the Agent
	// chose.
	group bool
	model string
	// ordered is set by fitMultiviewViews for an ordered Offering, whose first
	// picture must be the front (#752); front is the front picture's index in
	// the views as given, before it was moved first.
	ordered bool
	front   int
	// guessed: the views are the platform's order by position, not what the
	// call said; a marked Offering is not told them (#1392).
	guessed bool
	// loose: the call's views repeat, miss the front or are more than the view
	// order names, which only a marked Offering takes (#1392).
	loose bool
	// marked is set by fitMultiviewViews for a marked Offering: Views are then
	// what each picture is marked with, "" for an unmarked one (#1392).
	marked bool
}

// multiviewSelection reads the pictures of a multiview step. It returns nil
// when the call is not one: another tool, or a call that names neither a
// structured request nor a group, which keeps the ordinary handle path
// (callMultiviewViews binds that path's views). A refusal is the Schema's text
// and nothing is prepared.
func (executor *Executor) multiviewSelection(ctx context.Context, command chat.ToolCommand,
	arguments map[string]json.RawMessage) (*multiviewPictures, string, error) {
	multiview := executor.chat.ThreeView.Multiview
	if !executor.isMultiviewTool(command) {
		return nil, "", nil
	}
	messages := executor.chat.ThreeView.Messages
	if request := command.Options.Multiview; request != nil {
		return executor.requestedViews(ctx, command, *request)
	}
	var group string
	if raw, named := arguments[multiview.GroupArgument]; named {
		if err := json.Unmarshal(raw, &group); err != nil || strings.TrimSpace(group) == "" {
			return nil, executor.groupNotFound(ctx, command, ""), nil
		}
	}
	if group == "" {
		return nil, "", nil
	}
	if executor.threeViews == nil {
		return nil, executor.localized(command, messages.GroupNotFound), nil
	}
	views, err := executor.threeViews.GroupViews(ctx, command.OwnerID, command.SessionID, group)
	if errors.Is(err, ErrThreeViewGroupNotFound) {
		return nil, executor.groupNotFound(ctx, command, group), nil
	}
	if err != nil {
		return nil, "", err
	}
	pictures := &multiviewPictures{group: true}
	for _, view := range views {
		if slices.Contains(multiview.ExcludedViews, view.View) {
			continue // the perspective view is only shown (#1429)
		}
		address, named := executor.viewURL(view.TaskID, view.AssetID)
		if !named {
			return nil, "", errors.New("generation tool: input asset route missing")
		}
		pictures.URLs, pictures.Views = append(pictures.URLs, address), append(pictures.Views, view.View)
	}
	return pictures, "", nil
}

// groupNotFound refuses a group the Agent named that is not one of the
// session's (#630). After the Schema's refusal it names the right value: the
// group whose view the value is the Task or picture of, and the session's
// listed groups with their run IDs and view states. A failed listing keeps the
// plain refusal; nothing is prepared either way.
func (executor *Executor) groupNotFound(ctx context.Context, command chat.ToolCommand, value string) string {
	threeView := executor.chat.ThreeView
	text := executor.localized(command, threeView.Messages.GroupNotFound)
	if executor.threeViews == nil {
		return text
	}
	groups, err := executor.threeViews.Groups(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return text
	}
	if run, found := chat.ThreeViewGroupOf(groups, value); found && threeView.Messages.GroupTaskNamed != "" {
		text += strings.NewReplacer("{value}", strings.TrimSpace(value), "{run}", run).
			Replace(executor.localized(command, threeView.Messages.GroupTaskNamed))
	}
	return text + chat.ThreeViewGroupsText(threeView, groups)
}

// isMultiviewTool reports whether the tool is the one the three-view schema
// names for a step that takes several views of one object.
func (executor *Executor) isMultiviewTool(command chat.ToolCommand) bool {
	tool := executor.chat.ThreeView.Multiview.Tool
	return tool != "" && command.Tool.Name == tool
}

// callMultiviewViews binds the views of a multiview step whose pictures the
// call itself supplies (#433): the handles, historical indices or selected
// pictures the ordinary reference path resolves. The tool describes two ways to
// say which view each picture is: reference_views in the same order as the
// pictures, or the platform's view order by position (front, left, back,
// right). Labels that name a view the platform does not declare or give another
// number of views than there are pictures refuse the step with the Schema's
// views_invalid, and nothing is prepared. Labels that repeat a view or leave out
// the required one, and more unlabelled pictures than the order has views, are
// marked loose: only a marked Offering takes them (#1392), and any other refuses
// the same way. A call that supplies no picture at all binds nothing: no
// picture has a view to claim.
func (executor *Executor) callMultiviewViews(command chat.ToolCommand, arguments map[string]json.RawMessage,
	pictures int) (*multiviewPictures, string) {
	multiview := executor.chat.ThreeView.Multiview
	if !executor.isMultiviewTool(command) || pictures == 0 {
		return nil, ""
	}
	messages := executor.chat.ThreeView.Messages
	if raw, named := arguments[multiview.ViewsArgument]; named && string(raw) != "null" {
		var declared []string
		if json.Unmarshal(raw, &declared) != nil {
			return nil, executor.localized(command, messages.ViewsInvalid)
		}
		views, valid := namedViews(declared, pictures, executor.multiviewViewKeys(command.Tool.Capability))
		if !valid {
			return nil, executor.localized(command, messages.ViewsInvalid)
		}
		loose := repeatsView(views) || (multiview.RequiredView != "" && !slices.Contains(views, multiview.RequiredView))
		return &multiviewPictures{Views: views, fromHandles: true, loose: loose}, ""
	}
	order := multiviewViewsOrder(multiview)
	views := make([]string, pictures)
	copy(views, order)
	return &multiviewPictures{Views: views, fromHandles: true, guessed: true, loose: pictures > len(order)}, ""
}

// multiviewViewKeys are the view keys a call may name: the platform's view
// order and every further view an Offering of the capability takes (#1391: top
// and bottom). Whether the Offering that runs takes a view is
// fitMultiviewViews' check.
func (executor *Executor) multiviewViewKeys(capability generation.Capability) []string {
	multiview := executor.chat.ThreeView.Multiview
	keys := append([]string(nil), multiviewViewsOrder(multiview)...)
	if executor.gateway == nil {
		return keys
	}
	for _, offering := range executor.gateway.Offerings(capability) {
		spec, declared := offering.MultiviewSpec(multiview.MultiviewDefaults())
		if !declared {
			continue
		}
		for _, view := range spec.ViewValues() {
			if !slices.Contains(keys, view) {
				keys = append(keys, view)
			}
		}
	}
	return keys
}

// namedViews reads the views a call labelled its pictures with: one of the
// known multiview keys per picture.
func namedViews(declared []string, pictures int, known []string) ([]string, bool) {
	if len(declared) != pictures {
		return nil, false
	}
	views := make([]string, 0, len(declared))
	for _, view := range declared {
		view = strings.TrimSpace(view)
		if !slices.Contains(known, view) {
			return nil, false
		}
		views = append(views, view)
	}
	return views, true
}

// multiviewViewsOrder is the platform's multiview key order (the Schema's
// view_order, or schema.PlatformMultiviewViewOrder for a Catalog without one),
// which is also the order pictures are read in by position.
func multiviewViewsOrder(multiview catalog.ChatThreeViewMultiviewSchema) []string {
	return multiview.MultiviewDefaults().Order()
}

// requestedViews binds the pictures of the person's structured request. A
// request that names a group must match the group as it stands: every view it
// names is a finished view of the group with exactly that picture. A view
// replaced or made again since the person pressed the button refuses the step
// rather than sending pictures they did not see. Uploads name no group; the
// reference resolver proves each one is the owner's.
func (executor *Executor) requestedViews(ctx context.Context, command chat.ToolCommand,
	request chat.MultiviewRequest) (*multiviewPictures, string, error) {
	messages := executor.chat.ThreeView.Messages
	if !request.Valid() {
		return nil, executor.localized(command, messages.ViewsInvalid), nil
	}
	pictures := &multiviewPictures{fromRequest: true, model: request.Model, group: request.Group != ""}
	if request.Group == "" {
		for _, view := range request.Views {
			address, named := executor.viewURL(view.TaskID, view.AssetID)
			if !named {
				return nil, "", errors.New("generation tool: input asset route missing")
			}
			pictures.URLs, pictures.Views = append(pictures.URLs, address), append(pictures.Views, view.View)
		}
		return pictures, "", nil
	}
	if executor.threeViews == nil {
		return nil, executor.localized(command, messages.GroupNotFound), nil
	}
	current, err := executor.threeViews.GroupViews(ctx, command.OwnerID, command.SessionID, request.Group)
	if errors.Is(err, ErrThreeViewGroupNotFound) {
		return nil, executor.localized(command, messages.GroupNotFound), nil
	}
	if err != nil {
		return nil, "", err
	}
	requested := make(map[string]chat.MultiviewView, len(request.Views))
	for _, view := range request.Views {
		requested[view.View] = view
	}
	for _, view := range current {
		asked, named := requested[view.View]
		if !named {
			continue
		}
		if asked.TaskID != view.TaskID || asked.AssetID != view.AssetID {
			return nil, executor.localized(command, messages.ViewsChanged), nil
		}
		delete(requested, view.View)
		address, addressed := executor.viewURL(view.TaskID, view.AssetID)
		if !addressed {
			return nil, "", errors.New("generation tool: input asset route missing")
		}
		pictures.URLs, pictures.Views = append(pictures.URLs, address), append(pictures.Views, view.View)
	}
	if len(requested) > 0 {
		// A view the person saw finished is no longer a finished view of the group.
		return nil, executor.localized(command, messages.ViewsChanged), nil
	}
	return pictures, "", nil
}

// fitMultiviewViews keeps the views the Offering takes, in the given order,
// and checks the step can run: the Offering takes several views (its
// normalized multiview spec, #752), the required view is there and at least the
// spec's min_items remain (a labelled Offering's spec raises that to
// chat.three_view.multiview.minimum_views). A group's view the Offering does
// not name (a "side" view of a group made before the views followed the
// multiview keys) is left out. Pictures the person or the Agent named keep
// every view: a view the Offering does not take is a mistake and refuses the
// step, and an Offering that takes no several views at all refuses it too
// (#433) instead of running one picture as a single-image step.
//
// The Agent's own three_view_group call keeps the readiness of before #752
// (#752 review): at least minimum_views finished views as well, or the group
// is not ready, so the Agent never pays for a step on a group with only its
// front done. Only the person's structured request (they pressed the card with
// the finished views they saw) runs with fewer, down to the Offering's own
// min_items; too few views there are the request's views_invalid.
//
// An ordered Offering reads the first picture as the front and the others in
// any order (#752): the front picture is moved to the first position and the
// others keep their order. An Offering on the multi-image endpoint without the
// declaration (Legacy, an external or older Catalog) keeps the rule of before
// #752: the views are a contiguous prefix of the view order. A marked Offering
// is fitMarkedViews' (#1392); no other takes a view twice.
func (executor *Executor) fitMultiviewViews(command chat.ToolCommand, offering generation.Offering,
	pictures *multiviewPictures, group bool) string {
	multiview := executor.chat.ThreeView.Multiview
	messages := executor.chat.ThreeView.Messages
	spec, declared := offering.MultiviewSpec(multiview.MultiviewDefaults())
	if !declared {
		if group || executor.familyTakesSeveralViews(offering) {
			// The model's family does take several views, so the views given are
			// what does not fit; the view check words that.
			return executor.localized(command, messages.ViewsInvalid)
		}
		return executor.viewsUnsupportedText(command, offering)
	}
	if spec.Mode == schema.MultiviewMarked {
		return executor.fitMarkedViews(command, spec, pictures, group)
	}
	if repeatsView(pictures.Views) {
		return executor.localized(command, messages.ViewsInvalid)
	}
	accepted := spec.ViewValues()
	urls, views := pictures.URLs[:0:0], pictures.Views[:0:0]
	for index, view := range pictures.Views {
		if !slices.Contains(accepted, view) {
			if group {
				continue
			}
			return executor.localized(command, messages.ViewsInvalid)
		}
		views = append(views, view)
		// A call's own pictures keep the list the reference path resolved; only
		// a group's or a request's pictures carry their address here (#433).
		if index < len(pictures.URLs) {
			urls = append(urls, pictures.URLs[index])
		}
	}
	pictures.URLs, pictures.Views = urls, views
	agentGroup := group && !pictures.fromRequest
	minimum := spec.MinItems
	if agentGroup && minimum < multiview.MinimumViews {
		minimum = multiview.MinimumViews
	}
	front := slices.Contains(views, multiview.RequiredView)
	// An Offering may name more views than one step takes (#1391: top and
	// bottom), so its max_items bounds the pictures here.
	if spec.MaxItems > 0 && len(views) > spec.MaxItems {
		return executor.localized(command, messages.ViewsInvalid)
	}
	if !front || len(views) < minimum || (spec.Legacy && !viewPrefix(views, spec.ViewValues())) {
		if agentGroup {
			// #752 PR3: an ordered group whose front is not finished says so; a
			// group with its front but too few views keeps group_not_ready.
			if !front && spec.Mode == schema.MultiviewOrdered && !spec.Legacy && messages.GroupNotReadyOrdered != "" {
				return executor.localized(command, messages.GroupNotReadyOrdered)
			}
			return executor.localized(command, messages.GroupNotReady)
		}
		return executor.localized(command, messages.ViewsInvalid)
	}
	if spec.Mode == schema.MultiviewOrdered {
		pictures.ordered = true
		pictures.front = slices.Index(views, multiview.RequiredView)
		pictures.Views = frontFirst(views, pictures.front)
		if len(urls) == len(views) {
			pictures.URLs = frontFirst(urls, pictures.front)
		}
	}
	return ""
}

// groupFrontRefusal checks the pictures a call of an ordered multiview step
// names itself (#752 review), which the Offering reads with only the picture at
// front as the front. A picture that is a view of one of the session's
// three-view groups carries its real view: the picture read as the front must
// not be a group's other view, or the step refuses with the Schema's
// front_not_first (views_invalid without it) before anything is prepared. A
// picture that is no group's view (an upload, another generated picture) cannot
// be checked and is read by position; a group's front further back is then not
// refused (#700: an upload first with the group's front later is a valid set).
func (executor *Executor) groupFrontRefusal(ctx context.Context, command chat.ToolCommand, urls []string,
	front int) (string, error) {
	if front < 0 || front >= len(urls) {
		return "", nil
	}
	viewOf, err := executor.groupViewsByURL(ctx, command)
	if err != nil {
		return "", err
	}
	required := executor.chat.ThreeView.Multiview.RequiredView
	if view, known := viewOf[urls[front]]; !known || view == required {
		return "", nil
	}
	messages := executor.chat.ThreeView.Messages
	if strings.TrimSpace(messages.FrontNotFirst) == "" {
		return executor.localized(command, messages.ViewsInvalid), nil
	}
	return executor.localized(command, messages.FrontNotFirst), nil
}

// excludedViewRefusal refuses a call that names a three-view group's picture of
// a view that is only shown (multiview.excluded_views: the perspective view,
// #1429) among its own pictures: any model, labelled, ordered or marked, would
// read it as an orthographic side. The text names the view, so the Agent sends
// the others.
func (executor *Executor) excludedViewRefusal(ctx context.Context, command chat.ToolCommand, urls []string) (string, error) {
	threeView := executor.chat.ThreeView
	if executor.threeViews == nil || len(threeView.Multiview.ExcludedViews) == 0 {
		return "", nil
	}
	groups, err := executor.threeViews.Groups(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return "", err
	}
	for _, group := range groups {
		for _, view := range group.Views {
			if view.AssetID == "" || !slices.Contains(threeView.Multiview.ExcludedViews, view.View) {
				continue
			}
			// The picture of a view the person replaced is an input asset, which
			// has no Task in its address.
			for _, task := range []string{view.TaskID, ""} {
				if address, named := executor.viewURL(task, view.AssetID); named && slices.Contains(urls, address) {
					return executor.viewExcludedText(command, view.View, view.Label), nil
				}
			}
		}
	}
	// The listing holds the newest groups only; a generated picture of an older
	// group is found by its own Task.
	for _, url := range urls {
		taskID, generated := executor.taskOfAssetURL(url)
		if !generated {
			continue
		}
		source, member, err := executor.threeViews.ModelSource(ctx, command.OwnerID, command.SessionID, taskID)
		if err != nil {
			return "", err
		}
		if member && slices.Contains(threeView.Multiview.ExcludedViews, source.View) {
			return executor.viewExcludedText(command, source.View, source.Label), nil
		}
	}
	return "", nil
}

func (executor *Executor) viewExcludedText(command chat.ToolCommand, view, label string) string {
	if label == "" {
		label = view
	}
	return strings.ReplaceAll(executor.localized(command, executor.chat.ThreeView.Messages.ViewExcluded), "{view}", label)
}

// groupViewsByURL is the real view of each picture of the session's three-view
// groups, by the picture's address.
func (executor *Executor) groupViewsByURL(ctx context.Context, command chat.ToolCommand) (map[string]string, error) {
	viewOf := map[string]string{}
	if executor.threeViews == nil {
		return viewOf, nil
	}
	groups, err := executor.threeViews.Groups(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		for _, view := range group.Views {
			if view.TaskID == "" || view.AssetID == "" {
				continue
			}
			if address, named := executor.viewURL(view.TaskID, view.AssetID); named {
				viewOf[address] = view.View
			}
		}
	}
	return viewOf, nil
}

// multiviewReferences fits a multiview step's views to the Offering that runs
// it and orders the step's reference pictures. A refusal is the Schema's text
// and nothing is prepared; turn is the call's own pictures.
//
// #752: a multiview step's pictures never lead with a selected or input-marked
// picture: each position is a view, and an ordered Offering reads the first
// picture as the front. fitMultiviewViews moved the front picture first; a
// call's own pictures are moved here, in the list the reference path resolved.
func (executor *Executor) multiviewReferences(ctx context.Context, command chat.ToolCommand,
	arguments map[string]json.RawMessage, offering generation.Offering, pictures *multiviewPictures,
	groups referenceGroups, identity, style, turn []string) (referenceGroups, string, error) {
	if pictures.fromHandles {
		if refusal, err := executor.excludedViewRefusal(ctx, command, turn); err != nil || refusal != "" {
			return groups, refusal, err
		}
	}
	if refusal := executor.fitMultiviewViews(command, offering, pictures, pictures.group); refusal != "" {
		return groups, refusal, nil
	}
	if pictures.marked {
		groups, err := executor.markedReferenceGroups(ctx, command, pictures, identity, style, turn)
		return groups, "", err
	}
	if declaresReferenceViews(offering) {
		// An order-only Offering has no view-label parameter: the pictures
		// already arrive in the declared view order (#243).
		views, _ := json.Marshal(pictures.Views)
		arguments[executor.chat.ThreeView.Multiview.ViewsArgument] = views
	}
	front := ""
	switch {
	case !pictures.fromHandles:
		groups = executor.referenceGroupsOf(command, identity, style, pictures.URLs, false)
		if pictures.ordered && len(pictures.URLs) > 0 {
			front = pictures.URLs[0]
		}
	case pictures.ordered && pictures.front < len(turn):
		// #752 review: a picture of a three-view group is checked by its
		// group's own view, not by the call's position or label.
		if refusal, err := executor.groupFrontRefusal(ctx, command, turn, pictures.front); err != nil || refusal != "" {
			return groups, refusal, err
		}
		front = turn[pictures.front]
		groups = executor.referenceGroupsOf(command, identity, style, frontFirst(turn, pictures.front), false)
	}
	// #752: an ordered Offering reads the first picture as the front, so the
	// list must start with it; anything else is refused before the input is
	// reviewed, the prompt is written or anything is frozen or sent.
	if pictures.ordered && (len(groups.URLs) == 0 || groups.URLs[0] != front) {
		return groups, executor.localized(command, executor.chat.ThreeView.Messages.ViewsInvalid), nil
	}
	return groups, "", nil
}

// viewPrefix reports whether views are a contiguous prefix of the view order,
// the rule an undeclared multi-image Offering keeps (#752 review): it reads its
// pictures by position, so a gap would label every later picture wrong.
func viewPrefix(views, order []string) bool {
	if len(views) == 0 || len(views) > len(order) {
		return false
	}
	for index, view := range views {
		if view != order[index] {
			return false
		}
	}
	return true
}

// frontFirst moves the item at index to the first position and keeps the
// others in their order (#752).
func frontFirst(items []string, index int) []string {
	if index <= 0 || index >= len(items) {
		return append([]string(nil), items...)
	}
	moved := make([]string, 0, len(items))
	moved = append(moved, items[index])
	moved = append(moved, items[:index]...)
	return append(moved, items[index+1:]...)
}

// declaresReferenceViews reports whether an Offering labels each picture's
// view through a reference-views argument (a labelled multiview spec). An
// ordered Offering takes no such argument.
func declaresReferenceViews(offering generation.Offering) bool {
	spec, ok := offering.MultiviewSpec(schema.MultiviewDefaults{})
	return ok && spec.Mode == schema.MultiviewLabelled
}

// viewsUnsupportedText refuses a step whose chosen Offering takes no several
// views at all, such as the single-image shape of a model the person locked
// (#433). It names the model and says nothing ran, so the Agent neither reports
// a single-image 3D model as the multiview result nor asks the person to
// relabel pictures that are not the problem. A Catalog without that copy keeps
// the view check's older wording.
func (executor *Executor) viewsUnsupportedText(command chat.ToolCommand, offering generation.Offering) string {
	messages := executor.chat.ThreeView.Messages
	if strings.TrimSpace(messages.ViewsUnsupported) == "" {
		return executor.localized(command, messages.ViewsInvalid)
	}
	return strings.ReplaceAll(
		executor.localized(command, messages.ViewsUnsupported),
		"{model}", executor.localized(command, OfferingModelName(offering)),
	)
}

// familyTakesSeveralViews reports whether another shape of the Offering's model
// family takes several views (#417). When one does, a view set it does not
// accept means the views are wrong, not that the model cannot take several
// views at all.
func (executor *Executor) familyTakesSeveralViews(offering generation.Offering) bool {
	if offering.ModelFamily == "" || executor.gateway == nil {
		return false
	}
	for _, candidate := range executor.gateway.Offerings(offering.Capability) {
		if candidate.ID == offering.ID || !chat.SameModelFamily(offering, candidate) {
			continue
		}
		if _, declared := candidate.MultiviewSpec(executor.chat.ThreeView.Multiview.MultiviewDefaults()); declared {
			return true
		}
	}
	return false
}

// TakesSeveralViews reports whether an Offering takes several views of one
// object (#65): it has a normalized multiview spec (#752), labelled, ordered
// or marked (#1392).
func TakesSeveralViews(offering generation.Offering) bool {
	_, declared := offering.MultiviewSpec(schema.MultiviewDefaults{})
	return declared
}

// ReadsViewsUnmarked reports whether an Offering makes one model of several
// views without being told more than the pictures and their order. The external
// MCP service (#332) picks such a service for a call that gives several
// pictures of one model and names none: it cannot pass a marked Offering's
// marks (#1392).
func ReadsViewsUnmarked(offering generation.Offering) bool {
	return TakesSeveralViews(offering) && !takesMarkedViews(offering)
}

// MultiviewModelAvailable reports whether model names an enabled Offering of
// one of the capabilities that takes several views of one object (TakesSeveralViews)
// and, when available is given, whose runtime configuration is present (#373).
// model is any form the generation tools match: the model ID, the Offering ID
// or the provider/model pair. The chat service uses it to refuse a structured
// multiview request for a model that cannot run before the turn starts.
func MultiviewModelAvailable(offerings []generation.Offering, capabilities []generation.Capability,
	available func(generation.OfferingID) bool, model string) bool {
	for _, offering := range offerings {
		if !offering.Enabled || !slices.Contains(capabilities, offering.Capability) ||
			!modelMatches(offering, model) || !TakesSeveralViews(offering) {
			continue
		}
		if available == nil || available(offering.ID) {
			return true
		}
	}
	return false
}

// MultiviewViewsFit reports whether a structured multiview request fits the
// model it names (#752 review): one of the Offerings MultiviewModelAvailable
// accepts for the model takes that many pictures by its normalized multiview
// spec (at least min_items, which a labelled or an undeclared multi-image
// Offering raises to minimum_views, and at most max_items when declared) and,
// unless it is a marked one, no view is named twice (#1392). The chat service
// refuses a request that fits none before the turn starts.
func MultiviewViewsFit(offerings []generation.Offering, capabilities []generation.Capability,
	available func(generation.OfferingID) bool, defaults schema.MultiviewDefaults, request chat.MultiviewRequest) bool {
	views := make([]string, 0, len(request.Views))
	for _, view := range request.Views {
		views = append(views, view.View)
	}
	for _, offering := range offerings {
		if !offering.Enabled || !slices.Contains(capabilities, offering.Capability) || !modelMatches(offering, request.Model) {
			continue
		}
		spec, declared := offering.MultiviewSpec(defaults)
		if !declared || (available != nil && !available(offering.ID)) {
			continue
		}
		if spec.Mode == schema.MultiviewMarked {
			if _, fits := markedViews(spec, defaults, views, request.Group != "", false); fits {
				return true
			}
			continue
		}
		if len(views) >= spec.MinItems && (spec.MaxItems <= 0 || len(views) <= spec.MaxItems) && !repeatsView(views) {
			return true
		}
	}
	return false
}
