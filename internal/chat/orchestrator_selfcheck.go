package chat

// The self-check state block (#246): every finished 3D result of the session
// with its delivery state and counters. It is projected from the persisted
// records and the public Task list, not from the message window, so a context
// compaction never changes it. The block states the unchecked rule as a server
// fact: an unchecked result must never be reported as checked.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

type selfCheckPromptEntry struct {
	task    SelfCheckTask
	record  SelfCheckRecord
	line    string
	updated int64
}

func (orchestrator *Orchestrator) selfCheckPrompt(ctx context.Context, ownerID, sessionID string,
	history []Message) string {
	schema := orchestrator.schema.SelfCheck
	policy := schema.Context
	if orchestrator.selfCheckTasks == nil || orchestrator.service == nil ||
		strings.TrimSpace(policy.ContextTemplate) == "" || ownerID == "" || sessionID == "" {
		return ""
	}
	tasks, err := orchestrator.selfCheckTasks(ctx, ownerID, sessionID)
	if err != nil || len(tasks) == 0 {
		return ""
	}
	taskIDs := make([]string, 0, len(tasks))
	for _, task := range tasks {
		taskIDs = append(taskIDs, task.TaskID)
	}
	// Records are read by owner and task across sessions (#512): a branch lists
	// its ancestors' models, and their conclusions were written there.
	byTask, err := orchestrator.service.SessionSelfChecks(ctx, ownerID, sessionID, taskIDs)
	if err != nil {
		orchestrator.logger.Warn("self-check records not readable for the prompt",
			"owner_id", ownerID, "session_id", sessionID, "error", err)
		return ""
	}
	background := backgroundResultTasks(history)
	// The Schema's round, render and correction limits are per message of the
	// person (#873): the line shows what is left since the latest one. A
	// message the server wrote (a list item's turn) is not the person's (#962).
	since := SelfCheckSince(history, orchestrator.schema.Roles.User)
	entries := make([]selfCheckPromptEntry, 0, len(tasks))
	for _, task := range tasks {
		record := byTask[task.TaskID]
		if record.TaskID == "" {
			record = SelfCheckRecord{TaskID: task.TaskID}
		}
		counters := SelfCheckCountsSince(schema, record, since)
		summary := ""
		if record.Conclusion != nil && strings.TrimSpace(record.Conclusion.Summary) != "" {
			summary = "｜" + truncateRunes(record.Conclusion.Summary, policy.MaxCharacters/4)
		}
		backgroundText := ""
		// "后台完成，待自检" states a pending obligation: once a conclusion is
		// written, the status label is the whole fact and the block must not
		// keep asking for a check that already happened.
		if (task.Background || background[task.TaskID]) && counters.StatusRole == SelfCheckRoleUnchecked {
			backgroundText = "｜" + policy.BackgroundText
		}
		line := strings.NewReplacer(
			"{task_id}", task.TaskID,
			"{status}", counters.StatusLabel,
			"{rounds_used}", fmt.Sprint(counters.RoundsUsed),
			"{rounds_limit}", fmt.Sprint(counters.RoundsLimit),
			"{renders_in_round}", fmt.Sprint(counters.RendersInRound),
			"{renders_limit}", fmt.Sprint(counters.RendersLimit),
			"{corrections_used}", fmt.Sprint(counters.CorrectionsUsed),
			"{corrections_limit}", fmt.Sprint(counters.CorrectionsLimit),
			"{background}", backgroundText,
			"{summary}", summary,
		).Replace(orchestrator.text(ctx, policy.TaskLineTemplate))
		// Executable remedies follow the result's own facts; they never change
		// its verdict or counters (#330 step 4).
		if remedies := orchestrator.selfCheckRemediesText(ctx, record); remedies != "" {
			line += "｜" + remedies
		}
		entries = append(entries, selfCheckPromptEntry{
			task: task, record: record, line: line,
			updated: record.UpdatedAt.UnixNano(),
		})
	}
	// Unchecked results first (they are the ones the Agent must not claim as
	// checked), then the most recently updated.
	sort.SliceStable(entries, func(left, right int) bool {
		leftUnchecked := SelfCheckCounts(schema, entries[left].record).StatusRole == SelfCheckRoleUnchecked
		rightUnchecked := SelfCheckCounts(schema, entries[right].record).StatusRole == SelfCheckRoleUnchecked
		if leftUnchecked != rightUnchecked {
			return leftUnchecked
		}
		return entries[left].updated > entries[right].updated
	})
	if limit := policy.MaxResults; limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	var lines []string
	used := 0
	for _, entry := range entries {
		length := len([]rune(entry.line)) + 1
		if policy.MaxCharacters > 0 && used+length > policy.MaxCharacters && len(lines) > 0 {
			break
		}
		lines = append(lines, entry.line)
		used += length
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.NewReplacer(
		"{results}", strings.Join(lines, "\n"),
		"{rule}", policy.UncheckedRuleText,
	).Replace(orchestrator.text(ctx, policy.ContextTemplate))
}

// selfCheckRemediesText renders the executable remedies of one result, read
// from the latest successful inspection's failed purpose checks (#330 step 4).
// The line is added only; the result's verdict and counters stay unchanged.
func (orchestrator *Orchestrator) selfCheckRemediesText(ctx context.Context, record SelfCheckRecord) string {
	production := orchestrator.schema.ModelReview.Inspect.Production
	template := strings.TrimSpace(production.RemedyTemplate)
	if template == "" || orchestrator.stepPolicy == nil {
		return ""
	}
	_, latestOK := SelfCheckLatestInspect(record)
	if latestOK == nil || len(latestOK.UsageFailed) == 0 {
		return ""
	}
	remedies := SelfCheckRemedies(production.Fixes, latestOK.UsageFailed, orchestrator.stepPolicy.CountedCapabilities)
	lines := make([]string, 0, len(remedies))
	for _, remedy := range remedies {
		capabilities := make([]string, 0, len(remedy.Capabilities))
		for _, capability := range remedy.Capabilities {
			capabilities = append(capabilities, orchestrator.capabilityName(ctx, capability))
		}
		lines = append(lines, strings.NewReplacer(
			"{capabilities}", strings.Join(capabilities, production.CapabilityJoiner),
			"{steps}", strconv.Itoa(remedy.Steps),
		).Replace(orchestrator.text(ctx, template)))
	}
	return strings.Join(lines, "｜")
}

// capabilityName is a capability's name in the turn's locale, the copy of its
// own field: another field may translate the same default text differently
// (#1306).
func (orchestrator *Orchestrator) capabilityName(ctx context.Context, id string) string {
	return orchestrator.texts.Field(catalog.LocaleFrom(ctx), "capabilities[id="+id+"].label_cn", orchestrator.capabilityLabel(id))
}

// capabilityLabel is a capability's default-locale name; capabilityName
// translates it. An undeclared capability keeps its id.
func (orchestrator *Orchestrator) capabilityLabel(id string) string {
	for _, capability := range orchestrator.capabilities {
		if string(capability.ID) != id {
			continue
		}
		if capability.LabelCN != "" {
			return capability.LabelCN
		}
		if capability.Label != "" {
			return capability.Label
		}
		break
	}
	return id
}

// attachSelfCheckHandles names the pictures a read-only check produced in its
// persisted record. It reads the compact summary of the call (the same
// summary the conversation shows) and only handles single-model checks:
// compare_models shows two models in one picture set, so its checks keep the
// empty handle list and the card pairs pictures by view.
func (orchestrator *Orchestrator) attachSelfCheckHandles(ctx context.Context, ownerID, sessionID string,
	summary json.RawMessage, handles []string) {
	if orchestrator.service == nil || len(handles) == 0 || len(summary) == 0 {
		return
	}
	var stored struct {
		Tool    string   `json:"tool"`
		TaskID  string   `json:"task_id"`
		TaskIDs []string `json:"task_ids"`
	}
	if json.Unmarshal(summary, &stored) != nil || stored.TaskID == "" || len(stored.TaskIDs) > 0 {
		return
	}
	tool := orchestrator.selfCheckToolName(stored.Tool)
	if tool == "" {
		return
	}
	if err := orchestrator.service.AttachSelfCheckHandles(ctx, ownerID, sessionID,
		stored.TaskID, tool, handles); err != nil {
		orchestrator.logger.Warn("self-check handles not stored",
			"task_id", stored.TaskID, "tool", tool, "error", err)
	}
}

// selfCheckToolName maps a compact summary's tool key to the public tool name
// the record stores, read from the Schema's tool tables.
func (orchestrator *Orchestrator) selfCheckToolName(key string) string {
	switch key {
	case "inspect":
		return orchestrator.schema.ModelReview.Tools.Inspect
	case "render":
		return orchestrator.schema.ModelReview.Tools.Render
	case "compare":
		return orchestrator.schema.ModelReview.Tools.Compare
	case "reference":
		return orchestrator.schema.SelfCheck.Tools.ReferenceCompare
	}
	return ""
}

// backgroundResultTasks names the Tasks the person stopped waiting for, read
// from the historical tool calls of the session.
func backgroundResultTasks(history []Message) map[string]bool {
	tasks := map[string]bool{}
	for _, message := range history {
		for _, call := range message.ToolCalls {
			if call.Background && strings.TrimSpace(call.TaskID) != "" {
				tasks[strings.TrimSpace(call.TaskID)] = true
			}
		}
	}
	return tasks
}
