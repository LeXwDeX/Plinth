package generationtool

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// taskOfAssetURL reads the Task a result-picture URL belongs to, using the
// Schema's asset URL template (task first, then asset). A URL that is not a
// generated picture of this deployment reports false.
func (executor *Executor) taskOfAssetURL(reference string) (string, bool) {
	taskID, _, ok := executor.taskAssetOfURL(reference)
	return taskID, ok
}

// taskAssetOfURL reads both parts a generated picture URL names. Only the
// Schema's template decides the split; a path that does not match reports
// false.
func (executor *Executor) taskAssetOfURL(reference string) (string, string, bool) {
	template := executor.chat.Context.AssetURLTemplate
	head, rest, ok := strings.Cut(template, "{task_id}")
	if !ok {
		return "", "", false
	}
	middle, tail, ok := strings.Cut(rest, "{asset_id}")
	if !ok {
		return "", "", false
	}
	path := reference
	if parsed, err := url.Parse(reference); err == nil {
		path = parsed.Path
	}
	if !strings.HasPrefix(path, head) || !strings.HasSuffix(path, tail) {
		return "", "", false
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(path, head), tail)
	taskID, asset, found := strings.Cut(inner, middle)
	if !found || taskID == "" || asset == "" || strings.Contains(taskID, "/") || strings.Contains(asset, "/") {
		return "", "", false
	}
	return taskID, asset, true
}

func (executor *Executor) assetURL(taskID, assetID string) string {
	return strings.NewReplacer("{task_id}", taskID, "{asset_id}", assetID).Replace(executor.chat.Context.AssetURLTemplate)
}

// viewURL names the picture of a three-view view: the Task's asset, or the
// input asset the person put in its place (no Task, #65). An empty route
// reports false.
func (executor *Executor) viewURL(taskID, assetID string) (string, bool) {
	if taskID != "" {
		return executor.assetURL(taskID, assetID), true
	}
	if executor.inputAsset == "" || !strings.Contains(executor.inputAsset, "{assetID}") {
		return "", false
	}
	return strings.ReplaceAll(executor.inputAsset, "{assetID}", url.PathEscape(assetID)), true
}

// uploadedViewSource is ModelSource for a picture the person put in place of a
// view (#1443): it has no Task, so the session's listed groups are searched for
// its address. A picture that stands for no view is not a member.
func (executor *Executor) uploadedViewSource(ctx context.Context, command chat.ToolCommand, reference string) (ModelSource, bool, error) {
	groups, err := executor.threeViews.Groups(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return ModelSource{}, false, err
	}
	for _, group := range groups {
		if !slices.ContainsFunc(group.Views, func(view chat.ThreeViewViewFact) bool {
			address, named := executor.viewURL("", view.AssetID)
			return view.AssetID != "" && named && address == reference
		}) {
			continue
		}
		views, err := executor.threeViews.GroupViews(ctx, command.OwnerID, command.SessionID, group.RunID)
		if err != nil {
			return ModelSource{}, false, err
		}
		for _, view := range views {
			if view.View == executor.chat.ThreeView.ModelSourceStepKey {
				return ModelSource{Available: true, TaskID: view.TaskID, AssetID: view.AssetID}, true, nil
			}
		}
		return ModelSource{}, true, nil // the front view is not finished
	}
	return ModelSource{}, false, nil
}

// modelSourceReferences replaces every reference picture that is a view of a
// three-view group by the group's front view. A model is made from the front
// view alone, whichever view the person pointed at, and the views that do not
// take part are dropped rather than sent along. When the front view is not
// finished it returns the Schema's refusal instead of a model request.
//
// The returned selection names what each retained picture came from, so the
// source fact can be checked against the prepared input instead of being
// inferred again later from the turn or today's groups.
func (executor *Executor) modelSourceReferences(ctx context.Context, command chat.ToolCommand,
	references []string) (referenceSelection, string, error) {
	selection := referenceSelection{Given: len(references)}
	origins := make([]referenceOrigin, 0, len(references))
	for index, reference := range references {
		origin := referenceOrigin{Index: index, Digest: referenceDigest(reference)}
		if taskID, assetID, generated := executor.taskAssetOfURL(reference); generated {
			origin.TaskID, origin.AssetID, origin.Digest = taskID, assetID, ""
		}
		origins = append(origins, origin)
	}
	selection.Origins = origins
	if len(references) == 0 {
		return selection, "", nil
	}
	if executor.threeViews == nil {
		for index, reference := range references {
			selection.Candidates = append(selection.Candidates, referenceCandidate{URL: reference, Origin: origins[index]})
		}
		return selection, "", nil
	}
	result := make([]referenceCandidate, 0, len(references))
	seen := map[string]struct{}{}
	add := func(candidate referenceCandidate) {
		if _, duplicate := seen[candidate.URL]; duplicate {
			selection.Deduped = true
			return
		}
		seen[candidate.URL] = struct{}{}
		result = append(result, candidate)
	}
	for index, reference := range references {
		origin := origins[index]
		var source ModelSource
		var member bool
		var err error
		if taskID, generated := executor.taskOfAssetURL(reference); generated {
			source, member, err = executor.threeViews.ModelSource(ctx, command.OwnerID, command.SessionID, taskID)
		} else {
			source, member, err = executor.uploadedViewSource(ctx, command, reference)
		}
		if err != nil {
			return referenceSelection{}, "", err
		}
		switch {
		case !member:
			add(referenceCandidate{URL: reference, Origin: origin})
		case !source.Available:
			return referenceSelection{}, executor.localized(command, executor.chat.ThreeView.Messages.ModelSourceNotYet), nil
		default:
			front, named := executor.viewURL(source.TaskID, source.AssetID)
			if !named {
				return referenceSelection{}, "", errors.New("generation tool: input asset route missing")
			}
			selection.Replaced = true
			add(referenceCandidate{URL: front, Origin: origin, FrontTaskID: source.TaskID, FrontAssetID: source.AssetID})
		}
	}
	selection.Candidates = result
	return selection, "", nil
}
