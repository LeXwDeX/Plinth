package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/modeldelivery"
)

// The production-list completion tool (#328): inside an item's own sub-session
// the Agent reports whether the item is done or failed. The server decides
// what "done" means: a successful Task of this session must exist and its
// public facts are snapshotted into result_json. The Agent cannot name a Task
// or an asset, and a refusal never leaks an internal error text.

// AssetListTaskSource reads the terminal Tasks created in one sub-session,
// newest first, scoped to the owner. When taskID is not empty it reads that one
// Task by id instead, so a stored report whose Task is older than the newest
// page is still found (an item's sub-session can create more than a hundred
// terminal Tasks); a Task that is gone yields no Tasks. Branch ancestors are
// deliberately not included: an item's outcome is the work of its own session.
// The application supplies it from generation.Module.
type AssetListTaskSource func(ctx context.Context, ownerID, sessionID string, taskID generation.TaskID) ([]generation.Task, error)

// Completion statuses the tool accepts. A status other than these is refused
// before any list state is read.
const (
	assetListItemStatusDone   = "done"
	assetListItemStatusFailed = "failed"
)

// submittedAssetListItemArguments is the tool's declared object. The item,
// owner and session never come from the arguments: the server holds them in
// the tool command and in the turn's frozen AssetListItemID.
type submittedAssetListItemArguments struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// assetListItemResultAsset is one asset reference of the result snapshot. The
// generation Asset carries no display name, so name is the role (with its
// variant) the same way the work ledger names a result.
type assetListItemResultAsset struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// assetListItemResultSnapshot is what result_json stores when the item is
// reported done. It is a server-built snapshot, never an Agent payload.
type assetListItemResultSnapshot struct {
	TaskID string                     `json:"task_id"`
	Assets []assetListItemResultAsset `json:"assets"`
}

// assetListItemReportContent is the Agent-facing result of a stored report.
type assetListItemReportContent struct {
	ItemID  string `json:"item_id"`
	State   string `json:"state"`
	Status  string `json:"status"`
	TaskID  string `json:"task_id,omitempty"`
	Message string `json:"message"`
}

// SubmitAssetListItem validates and stores the outcome of the production-list
// item whose sub-session this turn belongs to (#328). Only a staff-verified
// AssetListItemID counts; an ordinary session, another item's session or an
// item that is no longer working is refused with the Schema's copy. Repeating
// the same report after the item reached the matching terminal state returns
// that state instead of failing, so a retried tool call is idempotent.
func (service *Service) SubmitAssetListItem(ctx context.Context, command ToolCommand) (ToolResult, error) {
	policy := service.assetLists
	if policy == nil || policy.Service == nil || policy.Tasks == nil {
		return assetListRefusal("asset lists are unavailable"), nil
	}
	messages := policy.Schema.Messages
	reportFailed := assetListMessage(messages.ItemReportFailed,
		"the item report could not be stored")
	var arguments submittedAssetListItemArguments
	decoder := json.NewDecoder(strings.NewReader(string(command.Call.Arguments)))
	decoder.DisallowUnknownFields()
	if len(command.Call.Arguments) == 0 || decoder.Decode(&arguments) != nil ||
		decoder.Decode(new(any)) != io.EOF {
		return assetListRefusal(reportFailed), nil
	}
	status := strings.TrimSpace(arguments.Status)
	if status != assetListItemStatusDone && status != assetListItemStatusFailed {
		return assetListRefusal(reportFailed), nil
	}
	itemID := strings.TrimSpace(command.Options.AssetListItemID)
	if itemID == "" {
		return assetListRefusal(assetListMessage(messages.ItemNotInSession,
			"the session is not a production-list item's session")), nil
	}
	item, found, err := policy.Service.ItemBySession(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return assetListRefusal(reportFailed), nil
	}
	if !found || item.ID != itemID {
		return assetListRefusal(assetListMessage(messages.ItemNotInSession,
			"the session is not a production-list item's session")), nil
	}
	// A repeated report is in the terminal state it asks for; returning that
	// state keeps a retried tool call idempotent even after the run stopped.
	if item.State != assetlist.StateWorking {
		if (status == assetListItemStatusDone && item.State == assetlist.StateReview) ||
			(status == assetListItemStatusFailed && item.State == assetlist.StateFailed) {
			return assetListItemReported(item, status, AssetListItemResultTaskID(item.Result),
				messages), nil
		}
		return assetListRefusal(assetListMessage(messages.ItemNotWorking,
			"the production-list item is not working")), nil
	}
	// A paused run still lets an in-flight turn report its outcome; a terminal
	// run does not. An absent run (a deployment without the runner) is not a
	// reason to strand the item.
	run, err := policy.Service.RunByList(ctx, command.OwnerID,
		strings.TrimSpace(command.Options.ProjectID), item.ListID)
	if err != nil && !errors.Is(err, assetlist.ErrNotFound) {
		return assetListRefusal(reportFailed), nil
	}
	if err == nil && (run.Status == assetlist.RunStopped || run.Status == assetlist.RunCompleted) {
		return assetListRefusal(reportFailed), nil
	}
	tasks, err := policy.Tasks(ctx, command.OwnerID, command.SessionID, "")
	if err != nil {
		return assetListRefusal(reportFailed), nil
	}
	switch status {
	case assetListItemStatusDone:
		task, ok := latestAssetListTask(tasks, generation.TaskSucceeded)
		if !ok {
			return assetListRefusal(assetListMessage(messages.ItemNoSuccessfulTask,
				"the session has no successful task")), nil
		}
		// A rework session reports a new version (#508): until the rework
		// produced another success, the newest success of the sub-session is
		// the Task the person sent back, and reporting it again would put the
		// returned version back into review.
		if item.ReturnCount > 0 && string(task.ID) == assetListReviewedTaskID(item.Review) {
			return assetListRefusal(assetListMessage(messages.ItemNoNewTask,
				"the returned version cannot be reported again; produce a new result first")), nil
		}
		// A success can still owe formats: the platform converts the other
		// formats as post-success resources after the main model landed
		// (#457). The item must not enter review before that delivery is
		// stable, so the report is stored on the working item and the runner
		// moves it into review when the formats settle (#459). Only format
		// slots count: a background slot that maps to no format (P2's
		// thumbnail/rendered_image) must not hold the item back.
		if len(modeldelivery.PendingResourceFormats(policy.Delivery, task)) > 0 {
			return service.deferReportedItem(ctx, policy, item, task, messages)
		}
		brief, _ := json.Marshal(command.Options.ProductionBrief)
		finished, err := service.FinishReportedItem(ctx, FinishReportedItemInput{
			OwnerID:   command.OwnerID,
			SessionID: command.SessionID,
			ProjectID: strings.TrimSpace(command.Options.ProjectID),
			ListID:    item.ListID,
			ItemID:    item.ID,
			Kind:      item.Kind,
			Brief:     brief,
			Round:     item.Round,
			Task:      task,
			Tasks:     tasks,
			At:        service.clock(),
		})
		if err != nil {
			return assetListRefusal(reportFailed), nil
		}
		return assetListItemReported(finished, status, string(task.ID), messages), nil
	case assetListItemStatusFailed:
		stateReason := strings.TrimSpace(arguments.Reason)
		taskID := ""
		if task, ok := latestAssetListTask(tasks, generation.TaskFailed); ok {
			taskID = string(task.ID)
			if task.Failure != nil {
				stateReason = string(AssetListFailureReport(task).Category)
			}
		}
		if stopped, ok := AssetListUserCanceled(tasks); ok {
			taskID, stateReason = string(stopped.ID), string(generation.CategoryCanceledByUser)
		}
		// The item is terminal after this report, so the runner never judges
		// its turn: a charge that is possible pauses the list here (#1343). The
		// pause comes first, or the runner could claim the next item between
		// the two writes; without it the item stays working for the runner.
		waits, err := AssetListWaitsAfterCancel(ctx, policy.TurnCanceled, command.OwnerID, command.SessionID,
			command.AssistantMessageID, tasks, run.UpdatedAt)
		if err != nil {
			return assetListRefusal(reportFailed), nil
		}
		if _, possible := AssetListPossibleCharge(tasks); possible {
			if err := policy.Service.PauseForFailure(ctx, command.OwnerID,
				strings.TrimSpace(command.Options.ProjectID), item.ListID); err != nil {
				return assetListRefusal(reportFailed), nil
			}
		} else if waits {
			// The person stopped the item's Task: the list waits for them here
			// too, instead of paying for the next item (#1444).
			if err := policy.Service.PauseForCancellation(ctx, command.OwnerID,
				strings.TrimSpace(command.Options.ProjectID), item.ListID); err != nil {
				return assetListRefusal(reportFailed), nil
			}
		}
		finished, err := policy.Service.FinishItem(ctx, assetlist.FinishItemInput{
			OwnerID:     command.OwnerID,
			ListID:      item.ListID,
			ItemID:      item.ID,
			State:       assetlist.StateFailed,
			StateReason: stateReason,
			At:          service.clock(),
		})
		if err != nil {
			return assetListRefusal(reportFailed), nil
		}
		return assetListItemReported(finished, status, taskID, messages), nil
	}
	return assetListRefusal(reportFailed), nil
}

// FinishReportedItemInput is one done report of a working item, ready to be
// stored: the Task the report names and the sub-session's Tasks for the step
// summary, the item's frozen production brief and the state it was reported in.
type FinishReportedItemInput struct {
	OwnerID string
	// SessionID is the sub-session the report belongs to: the turn's session
	// for the completion tool, the item's bound session for the runner. It
	// scopes the self-check record and the purpose thresholds the snapshot
	// resolves, so it is never derived from a stored Task.
	SessionID string
	ProjectID string
	ListID    string
	ItemID    string
	Kind      string
	Brief     json.RawMessage
	Round     int
	Task      generation.Task
	Tasks     []generation.Task
	At        time.Time
}

// FinishReportedItem stores a done report and moves the item into review
// (#329b). The result snapshot is server-built and the review snapshot is
// generated in the same step that moves the item to waiting for the person; its
// ports resolve the purpose thresholds and inspect the GLB/picture, and a
// failure leaves the report stored with an empty snapshot, never a stuck item.
//
// Both the completion tool and the runner's delivery tick call it (#459), so a
// report deferred for an unstable delivery is finished exactly like one that
// arrived after the formats settled.
func (service *Service) FinishReportedItem(
	ctx context.Context,
	input FinishReportedItemInput,
) (assetlist.Item, error) {
	policy := service.assetLists
	if policy == nil || policy.Service == nil || policy.Tasks == nil {
		return assetlist.Item{}, assetlist.ErrNotFound
	}
	result, err := json.Marshal(assetListItemResultSnapshot{
		TaskID: string(input.Task.ID),
		Assets: assetListItemResultAssets(input.Task.Assets),
	})
	if err != nil {
		return assetlist.Item{}, err
	}
	review, snapshotErr := policy.Service.ReviewSnapshot(ctx, assetlist.ReviewSnapshotInput{
		OwnerID:   input.OwnerID,
		SessionID: input.SessionID,
		ProjectID: strings.TrimSpace(input.ProjectID),
		ListID:    input.ListID,
		ItemID:    input.ItemID,
		Kind:      input.Kind,
		Brief:     input.Brief,
		Round:     input.Round,
		Task:      input.Task,
		Tasks:     input.Tasks,
		At:        input.At,
	})
	if snapshotErr != nil || len(review) == 0 {
		review = nil
	}
	return policy.Service.FinishItem(ctx, assetlist.FinishItemInput{
		OwnerID: input.OwnerID,
		ListID:  input.ListID,
		ItemID:  input.ItemID,
		State:   assetlist.StateReview,
		Result:  result,
		Review:  review,
		At:      input.At,
	})
}

// SettleReportedItemInput is one working item whose done report may be waiting
// for its delivery to settle (#459). The report itself is the item's stored
// result_json; Tasks is the sub-session's Task source.
type SettleReportedItemInput struct {
	OwnerID   string
	ProjectID string
	ListID    string
	Item      assetlist.Item
	Brief     json.RawMessage
	Tasks     []generation.Task
	Now       time.Time
}

// SettleReportedItem finishes a working item whose done report is stored, once
// the delivery that report names is stable (#459). It reports false when the
// item has no stored report (an ordinary working item, which the loop
// continues), and true when it finished the item or left it waiting: the loop
// must not open another turn for it either way.
//
// This is the one place that advances a deferred report, so the automatic
// completion reconciler of #461 can settle an item the same way once it has
// finished the formats it was completing.
func (service *Service) SettleReportedItem(
	ctx context.Context,
	input SettleReportedItemInput,
) (assetlist.Item, bool, error) {
	policy := service.assetLists
	if policy == nil || policy.Service == nil || policy.Tasks == nil {
		return input.Item, false, nil
	}
	// Only a deferred done report is settled here (#508). A stored result
	// without the deferral mark is not a report of this work session (an
	// older row's returned version), so the item continues as an ordinary one
	// instead of re-entering review with it.
	if !input.Item.DeliveryDeferred {
		return input.Item, false, nil
	}
	taskID := AssetListItemResultTaskID(input.Item.Result)
	if taskID == "" {
		return input.Item, false, nil
	}
	var task generation.Task
	found := false
	for _, candidate := range input.Tasks {
		if string(candidate.ID) == taskID {
			task, found = candidate, true
			break
		}
	}
	if !found {
		// The reported Task is gone (deleted with its session): there is no
		// delivery left to wait for, so the item continues as an ordinary one.
		return input.Item, false, nil
	}
	if len(modeldelivery.PendingResourceFormats(policy.Delivery, task)) > 0 {
		// Still converting: the item keeps its state, and its next check moves
		// one observation interval ahead (capped by the Catalog) instead of
		// waiting for the kernel's deadline.
		if _, err := policy.Service.RescheduleDeferredReport(ctx,
			assetlist.RescheduleDeferredReportInput{
				OwnerID:         input.OwnerID,
				ListID:          input.ListID,
				ItemID:          input.Item.ID,
				NextActionAt:    assetListNextDeliveryCheck(policy, task, input.Now),
				ExpectedVersion: input.Item.Version,
				At:              input.Now,
			}); err != nil {
			return input.Item, true, err
		}
		return input.Item, true, nil
	}
	finished, err := service.FinishReportedItem(ctx, FinishReportedItemInput{
		OwnerID:   input.OwnerID,
		SessionID: input.Item.SessionID,
		ProjectID: input.ProjectID,
		ListID:    input.ListID,
		ItemID:    input.Item.ID,
		Kind:      input.Item.Kind,
		Brief:     input.Brief,
		Round:     input.Item.Round,
		Task:      task,
		Tasks:     input.Tasks,
		At:        input.Now,
	})
	if err != nil {
		return input.Item, true, err
	}
	return finished, true, nil
}

// assetListItemDeliveryPending stores a done report whose delivery is not
// stable yet (#459): the formats the task still owes are still converting, so
// the item keeps its state and its next scheduling instant moves one
// post-success observation interval ahead (capped by the Catalog). The
// runner's delivery tick moves the item into review once every format is
// terminal; the report is never lost.
func (service *Service) deferReportedItem(
	ctx context.Context,
	policy *AssetListPolicy,
	item assetlist.Item,
	task generation.Task,
	messages catalog.AssetListMessagesSchema,
) (ToolResult, error) {
	result, err := json.Marshal(assetListItemResultSnapshot{
		TaskID: string(task.ID),
		Assets: assetListItemResultAssets(task.Assets),
	})
	if err != nil {
		return assetListRefusal(assetListMessage(messages.ItemReportFailed,
			"the item report could not be stored")), nil
	}
	now := service.clock()
	if _, err := policy.Service.DeferReport(ctx, assetlist.DeferReportInput{
		OwnerID:         item.OwnerID,
		ListID:          item.ListID,
		ItemID:          item.ID,
		Result:          result,
		NextActionAt:    assetListNextDeliveryCheck(policy, task, now),
		ExpectedVersion: item.Version,
		At:              now,
	}); err != nil {
		return assetListRefusal(assetListMessage(messages.ItemReportFailed,
			"the item report could not be stored")), nil
	}
	message := strings.NewReplacer("{name}", item.Name).Replace(
		assetListMessage(messages.ItemDeliveryPending,
			"the item's formats are still converting, so it does not enter review yet"))
	content, err := json.Marshal(assetListItemReportContent{
		ItemID:  item.ID,
		State:   item.State,
		Status:  assetListItemStatusDone,
		TaskID:  string(task.ID),
		Message: message,
	})
	if err != nil {
		return ToolResult{Error: message, NoSubmission: true}, nil
	}
	summary, _ := json.Marshal(map[string]string{
		"asset_list_item_id": item.ID,
		"status":             assetListItemStatusDone,
	})
	return ToolResult{
		AgentContent: string(content),
		Summary:      summary,
		NoSubmission: true,
	}, nil
}

// assetListNextDeliveryCheck is when the runner re-checks a deferred done
// report (#459): one post-success observation interval of the reported
// Offering (the kernel's read-only export; 60s when the Offering declares
// none), capped by the Catalog's asset_list.delivery_settle_max_seconds so a
// long interval cannot strand the item in working. A Catalog without the cap
// leaves the interval un-capped.
func assetListNextDeliveryCheck(policy *AssetListPolicy, task generation.Task, now time.Time) time.Time {
	wait := generation.PostSuccessInterval(task)
	if declared := policy.Schema.DeliverySettleMaxSeconds; declared > 0 {
		if maxWait := time.Duration(declared) * time.Second; wait > maxWait {
			wait = maxWait
		}
	}
	return now.Add(wait)
}

// latestAssetListTask picks the newest Task in one state. The source reads
// newest first, but the choice is made by time so a differently ordered source
// cannot report an older success or failure.
func latestAssetListTask(tasks []generation.Task, state generation.TaskState) (generation.Task, bool) {
	var latest generation.Task
	found := false
	for _, task := range tasks {
		if task.State != state {
			continue
		}
		if !found || task.CreatedAt.After(latest.CreatedAt) ||
			(task.CreatedAt.Equal(latest.CreatedAt) && string(task.ID) > string(latest.ID)) {
			latest = task
			found = true
		}
	}
	return latest, found
}

// AssetListUserCanceled returns the item's Task that the person stopped (#1444),
// when nothing ended after it: the newest thing that happened to the item is
// their own decision, not a failure.
func AssetListUserCanceled(tasks []generation.Task) (generation.Task, bool) {
	ended := func(task generation.Task) time.Time {
		if task.FinishedAt != nil {
			return *task.FinishedAt
		}
		return task.CreatedAt
	}
	var latest generation.Task
	for index, task := range tasks {
		if index == 0 || ended(task).After(ended(latest)) {
			latest = task
		}
	}
	_, stopped := generation.UserCanceled(latest)
	return latest, stopped
}

// TurnCanceledReader reports whether the person stopped a Task of the session
// after the turn began and has approved nothing there since: the fact that keeps
// the turn from paying by itself (#1444).
type TurnCanceledReader func(ctx context.Context, ownerID, sessionID, turnID string) (bool, error)

// AssetListWaitsAfterCancel reports whether the list waits for the person who
// stopped a Task of the item after since, when they last moved the list (#1444).
// canceled decides whether they answered that stop: what the platform submits by
// itself, such as the next step of a processing plan, does not. Without it every
// such stop waits.
func AssetListWaitsAfterCancel(ctx context.Context, canceled TurnCanceledReader, ownerID, sessionID, turnID string,
	tasks []generation.Task, since time.Time) (bool, error) {
	for _, task := range tasks {
		if _, stopped := generation.UserCanceled(task); stopped && task.FinishedAt != nil && task.FinishedAt.After(since) {
			if canceled == nil {
				return true, nil
			}
			return canceled(ctx, ownerID, sessionID, turnID)
		}
	}
	return false, nil
}

// AssetListFailureReport classifies the failed Task that ends a list item, for
// the completion tool and the runner alike. UserDecisionRequired means the
// upstream may already have charged: an unknown outcome, a job that reports a
// charge (#1329) or leaves it open (#1360), or a paid job the upstream finished and the platform could not
// store or verify (#1343). The list pauses before it pays for the next item. The
// category, which is what an item stores, does not depend on the charge.
func AssetListFailureReport(task generation.Task) generation.FailureReport {
	if task.Failure == nil {
		return generation.ClassifyFailure("", false, false)
	}
	unstored := assetListTaskBills(task) && task.Failure.Class == generation.FailureIntegrity
	return generation.ClassifyFailure(task.Failure.Class, task.Failure.Retryable,
		task.Failure.Ambiguous || task.Failure.Charged || task.Failure.ChargeUnconfirmed || unstored)
}

// assetListTaskBills reports whether a Task costs anything: a metered provider
// also runs steps at a price of zero (the rig and print checks). It reads the
// quote frozen with the Task, because the task list carries no price
// declaration; a Task without a quote counts as billed.
func assetListTaskBills(task generation.Task) bool {
	quote := task.NativeQuote
	return task.Offering.CreditsMetered && (quote == nil || quote.TotalAmount != "0")
}

// AssetListPossibleCharge returns the failed Task of the item's sub-session that
// may have been charged and that nothing has answered since (#1343). The
// completion tool and the runner share it (#1347). Only a later paid success or a
// free refetch that brought the paid result back answers it: neither a Task that
// bills nothing nor a paid failure that cost nothing (#1360) does. Without such a
// paid Task, an unknown outcome of an unmetered one counts until any later Task
// succeeds.
func AssetListPossibleCharge(tasks []generation.Task) (generation.Task, bool) {
	var billed, uncertain []generation.Task
	for _, task := range tasks {
		if task.State == generation.TaskFailed && !AssetListFailureReport(task).UserDecisionRequired {
			continue // It cost nothing.
		}
		if assetListTaskBills(task) {
			billed = append(billed, task)
		} else if task.State == generation.TaskFailed {
			uncertain = append(uncertain, task)
		}
	}
	if failed, found := assetListUnanswered(billed, billed); found && !assetListResultRefetched(tasks, failed) {
		return failed, true
	}
	return assetListUnanswered(uncertain, tasks)
}

// assetListUnanswered returns the newest failed Task, whose charge is open, when
// none of answers succeeded after it.
func assetListUnanswered(tasks, answers []generation.Task) (generation.Task, bool) {
	failed, found := latestAssetListTask(tasks, generation.TaskFailed)
	if !found {
		return generation.Task{}, false
	}
	succeeded, found := latestAssetListTask(answers, generation.TaskSucceeded)
	return failed, !found || !succeeded.CreatedAt.After(failed.CreatedAt)
}

// assetListResultRefetched reports whether the result a paid job lost
// (integrity_failure) was fetched again for free (#295). A refetch is a Task of
// the same Offering frozen without its billing, and each lost result has at most
// one that succeeded; with fewer of them than losses, which result came back is
// not known here and the failure stands. A loss whose own Task reads as succeeded
// because its files were completed since still counts as one. A refetch created
// before the failed Task brought back an earlier result.
func assetListResultRefetched(tasks []generation.Task, failed generation.Task) bool {
	if !failed.Offering.CreditsMetered || failed.Failure.Class != generation.FailureIntegrity {
		return false
	}
	lost, refetched, since := 0, 0, false
	for _, task := range tasks {
		if task.Offering.ID != failed.Offering.ID {
			continue
		}
		switch {
		case task.State == generation.TaskSucceeded && !task.Offering.CreditsMetered:
			refetched++
			since = since || task.CreatedAt.After(failed.CreatedAt)
		case task.State == generation.TaskSucceeded && task.DeliveryCompleted:
			lost++
		case task.State == generation.TaskFailed && task.Offering.CreditsMetered &&
			task.Failure != nil && task.Failure.Class == generation.FailureIntegrity:
			lost++
		}
	}
	return since && refetched >= lost
}

// assetListItemResultAssets snapshots the public identity of a Task's assets.
func assetListItemResultAssets(assets []generation.Asset) []assetListItemResultAsset {
	result := make([]assetListItemResultAsset, 0, len(assets))
	for _, asset := range assets {
		name := asset.Role
		if asset.Variant != "" {
			name += "/" + asset.Variant
		}
		result = append(result, assetListItemResultAsset{
			ID:   string(asset.ID),
			Name: name,
			Role: asset.Role,
		})
	}
	return result
}

// AssetListItemResultTaskID reads back the snapshot's Task id for an
// idempotent reply. A failed item stores no snapshot, so the id stays empty.
// The asset-list runner uses it to read that one Task by id when it settles a
// deferred report (#473).
func AssetListItemResultTaskID(raw json.RawMessage) string {
	var snapshot struct {
		TaskID string `json:"task_id"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &snapshot) != nil {
		return ""
	}
	return snapshot.TaskID
}

// assetListReviewedTaskID reads the Task of the item's review snapshot: the
// version the person last decided. A return keeps that snapshot while it clears
// the reported result (#508), so a rework report can tell the returned version
// from a new one. An item without a snapshot names no Task.
func assetListReviewedTaskID(raw json.RawMessage) string {
	return AssetListItemResultTaskID(raw)
}

// assetListItemReported renders the stored terminal state with the Schema's
// success copy.
func assetListItemReported(item assetlist.Item, status, taskID string,
	messages catalog.AssetListMessagesSchema) ToolResult {
	declared := messages.ItemReportedDone
	fallback := "the production-list item was reported done"
	if status == assetListItemStatusFailed {
		declared = messages.ItemReportedFailed
		fallback = "the production-list item was reported failed"
	}
	message := strings.NewReplacer("{name}", item.Name).Replace(assetListMessage(declared, fallback))
	content, err := json.Marshal(assetListItemReportContent{
		ItemID:  item.ID,
		State:   item.State,
		Status:  status,
		TaskID:  taskID,
		Message: message,
	})
	if err != nil {
		return ToolResult{Error: fallback, NoSubmission: true}
	}
	summary, _ := json.Marshal(map[string]string{
		"asset_list_item_id": item.ID,
		"status":             status,
	})
	return ToolResult{
		AgentContent: string(content),
		Summary:      summary,
		NoSubmission: true,
	}
}
