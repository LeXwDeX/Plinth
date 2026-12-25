package chat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// ErrSelfCheckUnavailable refuses the self-check store before assembly
// installed one.
var ErrSelfCheckUnavailable = errors.New("chat: self-check record unavailable")

// errSelfCheckNoCheck makes AttachCheckHandles a no-op when the check it
// names is not in the record; it never reaches the caller.
var errSelfCheckNoCheck = errors.New("chat: no matching self-check evidence")

// SelfCheckStore is the narrow persistence port of the self-check records.
// SaveSelfCheck writes record only when the stored revision still equals
// expectedRevision (zero for a new record) and reports conflict when another
// writer changed it in between. Every method is scoped to the owner and the
// session; a foreign session is indistinguishable from a missing one.
type SelfCheckStore interface {
	ListSelfChecks(ctx context.Context, owner, session string) ([]SelfCheckRecord, error)
	SelfCheck(ctx context.Context, owner, session, taskID string) (SelfCheckRecord, bool, error)
	// SelfChecksByTask returns the owner's newest records of one task, across
	// sessions: a record may be written in a branch or in an ancestor session.
	SelfChecksByTask(ctx context.Context, owner, taskID string, limit int) ([]SelfCheckRecord, error)
	SaveSelfCheck(ctx context.Context, owner, session string, record SelfCheckRecord,
		expectedRevision int64) (SelfCheckRecord, bool, error)
}

// InheritedSelfCheckStore is the optional part of a SelfCheckStore that knows
// branches (#1400).
type InheritedSelfCheckStore interface {
	// InheritedSelfCheckTasks lists the Tasks the owner's branch session
	// inherited that have a self-check record of the owner in any session.
	InheritedSelfCheckTasks(ctx context.Context, owner, session string) ([]string, error)
	// ParentSession returns the session a branch was made from, empty for none.
	ParentSession(ctx context.Context, owner, session string) (string, error)
}

// SessionSelfCheck is one result's self-check as a session shows it. Record
// states the delivery state, the conclusion and the evidence, which a branch
// may take from its ancestor; Own is the session's own record, the only one its
// counters are read from.
type SessionSelfCheck struct {
	Record SelfCheckRecord
	Own    SelfCheckRecord
}

// selfCheckTaskCandidates bounds the records one task lookup compares. A task
// has one record per session it was inspected in; eight is well above the
// usual one and keeps the read small.
const selfCheckTaskCandidates = 8

// SelfCheckService owns the read-modify-write of the records. It uses the
// Schema's states and limits only; it never creates a Task, spends credits or
// changes the session.
type SelfCheckService struct {
	store  SelfCheckStore
	schema catalog.ChatSelfCheckSchema
	now    func() time.Time
}

// NewSelfCheckService builds the record service. A nil store keeps it
// unavailable (historical Catalogs and tests).
func NewSelfCheckService(store SelfCheckStore, schema catalog.ChatSelfCheckSchema) *SelfCheckService {
	return &SelfCheckService{store: store, schema: schema, now: time.Now}
}

// Schema returns the declared self-check block.
func (service *SelfCheckService) Schema() catalog.ChatSelfCheckSchema {
	if service == nil {
		return catalog.ChatSelfCheckSchema{}
	}
	return service.schema
}

func (service *SelfCheckService) available() bool {
	return service != nil && service.store != nil
}

// List returns the owner's records of one session.
func (service *SelfCheckService) List(ctx context.Context, owner, session string) ([]SelfCheckRecord, error) {
	if !service.available() {
		return nil, ErrSelfCheckUnavailable
	}
	return service.store.ListSelfChecks(ctx, owner, session)
}

// Get returns one record of the owner's session.
func (service *SelfCheckService) Get(ctx context.Context, owner, session, taskID string) (SelfCheckRecord, bool, error) {
	if !service.available() {
		return SelfCheckRecord{}, false, ErrSelfCheckUnavailable
	}
	return service.store.SelfCheck(ctx, owner, session, taskID)
}

// SelfCheckByTask returns the owner's newest self-check record of one task
// across the owner's sessions. A record with a written conclusion wins over
// one without one, the latest Conclusion.At first; otherwise the store's newest
// record is returned. The owner scopes the read; a task the platform never
// inspected has no record.
func (service *SelfCheckService) SelfCheckByTask(ctx context.Context, owner, taskID string) (SelfCheckRecord, bool, error) {
	if !service.available() {
		return SelfCheckRecord{}, false, ErrSelfCheckUnavailable
	}
	if strings.TrimSpace(taskID) == "" {
		return SelfCheckRecord{}, false, nil
	}
	records, err := service.store.SelfChecksByTask(ctx, owner, taskID, selfCheckTaskCandidates)
	if err != nil {
		return SelfCheckRecord{}, false, err
	}
	if len(records) == 0 {
		return SelfCheckRecord{}, false, nil
	}
	best := -1
	for index, record := range records {
		if record.Conclusion == nil {
			continue
		}
		if best < 0 || record.Conclusion.At.After(records[best].Conclusion.At) {
			best = index
		}
	}
	if best >= 0 {
		return records[best], true, nil
	}
	return records[0], true, nil
}

// SessionRecords returns the record that states each listed task's delivery
// state in this session (#512). The session's own record is used when it has a
// conclusion; otherwise the owner's newest concluded record of the same task in
// any session (SelfCheckByTask) is, so a branch reads the conclusion its
// ancestor wrote for an inherited model instead of calling it unchecked. A task
// without a concluded record keeps the session's own record, if any, and so does
// one this session or an ancestor of it corrected after that conclusion: a paid
// correction sends the result back to unchecked, and an older conclusion must not
// undo it. Writes stay per session: the counters a branch's own checks are
// limited by are its own.
func (service *SelfCheckService) SessionRecords(ctx context.Context, owner, session string,
	taskIDs []string) (map[string]SelfCheckRecord, error) {
	records, err := service.List(ctx, owner, session)
	if err != nil {
		return nil, err
	}
	byTask := make(map[string]SelfCheckRecord, len(taskIDs))
	for _, record := range records {
		byTask[record.TaskID] = record
	}
	var ancestors [][]SelfCheckRecord // read once, and only when a conclusion is inherited
	for _, taskID := range taskIDs {
		own, listed := byTask[taskID]
		if listed && own.Conclusion != nil {
			continue
		}
		inherited, found, err := service.SelfCheckByTask(ctx, owner, taskID)
		if err != nil {
			return nil, err
		}
		if !found || inherited.Conclusion == nil || correctedAfter(own, inherited.Conclusion.At) {
			continue
		}
		if ancestors == nil {
			if ancestors, err = service.ancestorRecords(ctx, owner, session); err != nil {
				return nil, err
			}
		}
		if !slices.ContainsFunc(ancestors, func(records []SelfCheckRecord) bool {
			return slices.ContainsFunc(records, func(record SelfCheckRecord) bool {
				return record.TaskID == taskID && correctedAfter(record, inherited.Conclusion.At)
			})
		}) {
			byTask[taskID] = inherited
		}
	}
	return byTask, nil
}

// ancestorRecords returns the records of every session this one descends from,
// one list per session, never nil. A deleted ancestor ends the walk, and so does
// a malformed parent cycle.
func (service *SelfCheckService) ancestorRecords(ctx context.Context, owner, session string) ([][]SelfCheckRecord, error) {
	ancestors := [][]SelfCheckRecord{}
	store, ok := service.store.(InheritedSelfCheckStore)
	if !ok {
		return ancestors, nil
	}
	for seen := map[string]bool{session: true}; ; {
		parent, err := store.ParentSession(ctx, owner, session)
		if err != nil {
			return nil, err
		}
		if parent == "" || seen[parent] {
			return ancestors, nil
		}
		records, err := service.List(ctx, owner, parent)
		if err != nil {
			return nil, err
		}
		seen[parent], session = true, parent
		ancestors = append(ancestors, records)
	}
}

// correctedAfter reports whether the record counts a paid correction made after
// at. One from before the times were kept (#873) is not dated: while the record
// has no conclusion since, its last change stands for it, so that the result is
// rather called unchecked than passed on an older conclusion. Once a dated one
// follows, it was earlier than that, and the dated ones decide alone.
func correctedAfter(record SelfCheckRecord, at time.Time) bool {
	if record.Conclusion == nil && record.CorrectionsUsed > 0 && len(record.CorrectionTimes) == 0 && record.UpdatedAt.After(at) {
		return true
	}
	return slices.ContainsFunc(record.CorrectionTimes, func(corrected time.Time) bool { return corrected.After(at) })
}

// SessionView returns the session's own records and, for a branch, the
// concluded records of the models it inherited (#1400). The conclusion follows
// SessionRecords, as in the Agent's prompt. When a branch has looked at an
// inherited model without concluding, its own evidence follows the ancestor's.
// The session's own records are read last: a conclusion or correction it writes
// meanwhile then stands by itself, instead of its evidence being added to itself.
func (service *SelfCheckService) SessionView(ctx context.Context, owner, session string) ([]SessionSelfCheck, error) {
	if !service.available() {
		return nil, ErrSelfCheckUnavailable
	}
	var inherited []string
	var err error
	if store, ok := service.store.(InheritedSelfCheckStore); ok {
		if inherited, err = store.InheritedSelfCheckTasks(ctx, owner, session); err != nil {
			return nil, err
		}
	}
	byTask := map[string]SelfCheckRecord{}
	if len(inherited) > 0 {
		if byTask, err = service.SessionRecords(ctx, owner, session, inherited); err != nil {
			return nil, err
		}
	}
	own, err := service.List(ctx, owner, session)
	if err != nil {
		return nil, err
	}
	views := make([]SessionSelfCheck, 0, len(own)+len(inherited))
	listed := make(map[string]bool, len(own))
	for _, record := range own {
		listed[record.TaskID] = true
		view := SessionSelfCheck{Record: record, Own: record}
		if state, found := byTask[record.TaskID]; found && record.Conclusion == nil && state.Conclusion != nil &&
			!correctedAfter(record, state.Conclusion.At) {
			state.Checks = slices.Concat(state.Checks, record.Checks)
			view.Record = state
		}
		views = append(views, view)
	}
	for _, taskID := range inherited {
		if record, found := byTask[taskID]; found && !listed[taskID] {
			views = append(views, SessionSelfCheck{Record: record, Own: SelfCheckRecord{TaskID: taskID}})
		}
	}
	return views, nil
}

// Counts derives the persisted counters of a record over its whole life.
func (service *SelfCheckService) Counts(record SelfCheckRecord) SelfCheckCounters {
	return SelfCheckCounts(service.schema, record)
}

// CountsSince derives the counters the limits are read from: only what
// happened at or after since, the person's latest message (#873).
func (service *SelfCheckService) CountsSince(record SelfCheckRecord, since time.Time) SelfCheckCounters {
	return SelfCheckCountsSince(service.schema, record, since)
}

// WritableStatuses lists the status ids a conclusion may name (every declared
// role except unchecked).
func (service *SelfCheckService) WritableStatuses() []string {
	var statuses []string
	for _, status := range service.schema.Statuses {
		if status.Role != SelfCheckRoleUnchecked {
			statuses = append(statuses, status.ID)
		}
	}
	return statuses
}

// StatusIDs lists every declared status id, for an unknown-status refusal.
func (service *SelfCheckService) StatusIDs() []string {
	statuses := make([]string, 0, len(service.schema.Statuses))
	for _, status := range service.schema.Statuses {
		statuses = append(statuses, status.ID)
	}
	return statuses
}

// CheckpointIDs lists the plan check ids the Schema declares.
func (service *SelfCheckService) CheckpointIDs() []string {
	ids := make([]string, 0, len(service.schema.Checkpoints))
	for _, checkpoint := range service.schema.Checkpoints {
		ids = append(ids, checkpoint.ID)
	}
	return ids
}

// AppendCheck records one real tool call. A successful inspect opens a new
// round (its number is the count of inspect checks); render, compare and
// reference evidence belongs to the current round. A read-only check changes
// nothing about the model, so a written conclusion stays (#512): a second look
// at the same result, or compare_models naming it as the other side, never sends
// it back to unchecked. Only the Agent's next conclusion replaces it, and only a
// paid correction (IncrementCorrectionsOnce) clears it.
func (service *SelfCheckService) AppendCheck(ctx context.Context, owner, session, taskID, modelAssetID string,
	check SelfCheckCheck) (SelfCheckRecord, error) {
	if !service.available() {
		return SelfCheckRecord{}, ErrSelfCheckUnavailable
	}
	if strings.TrimSpace(taskID) == "" {
		return SelfCheckRecord{}, errors.New("chat: self-check needs a task")
	}
	record, err := service.mutate(ctx, owner, session, taskID, modelAssetID, func(record *SelfCheckRecord) error {
		counter := SelfCheckCounts(service.schema, *record)
		if check.Kind == SelfCheckKindInspect {
			check.Round = counter.RoundsUsed + 1
		} else {
			check.Round = counter.RoundsUsed
			if check.Round < 1 {
				check.Round = 1
			}
		}
		if check.At.IsZero() {
			check.At = service.now().UTC()
		}
		record.Checks = append(record.Checks, check)
		return nil
	})
	return record, err
}

// AttachCheckHandles names the pictures a recorded check produced once the
// reply's attachments have assigned them. It finds the newest check of the
// same tool without handles and leaves the conclusion untouched: naming a
// picture is not new evidence.
func (service *SelfCheckService) AttachCheckHandles(ctx context.Context, owner, session, taskID, tool string,
	handles []string) error {
	if !service.available() || strings.TrimSpace(taskID) == "" || strings.TrimSpace(tool) == "" || len(handles) == 0 {
		return nil
	}
	_, err := service.mutate(ctx, owner, session, taskID, "", func(record *SelfCheckRecord) error {
		for index := len(record.Checks) - 1; index >= 0; index-- {
			if record.Checks[index].Tool == tool && len(record.Checks[index].Handles) == 0 {
				record.Checks[index].Handles = append([]string(nil), handles...)
				return nil
			}
		}
		return errSelfCheckNoCheck
	})
	if errors.Is(err, errSelfCheckNoCheck) {
		return nil
	}
	return err
}

// RecordConclusion writes the Agent's conclusion after applying the Schema's
// rules.
func (service *SelfCheckService) RecordConclusion(ctx context.Context, owner, session, taskID,
	modelAssetID string, conclusion SelfCheckConclusion) (SelfCheckRecord, error) {
	if !service.available() {
		return SelfCheckRecord{}, ErrSelfCheckUnavailable
	}
	if strings.TrimSpace(taskID) == "" {
		return SelfCheckRecord{}, errors.New("chat: self-check needs a task")
	}
	conclusion.Status = strings.TrimSpace(conclusion.Status)
	conclusion.Summary = strings.TrimSpace(conclusion.Summary)
	conclusion.Findings = selfCheckTrimmed(conclusion.Findings)
	conclusion.Fixes = selfCheckTrimmed(conclusion.Fixes)
	conclusion.Remaining = selfCheckTrimmed(conclusion.Remaining)
	conclusion.Waiver = strings.TrimSpace(conclusion.Waiver)
	var validation *SelfCheckConclusionError
	record, err := service.mutate(ctx, owner, session, taskID, modelAssetID, func(record *SelfCheckRecord) error {
		validation = ValidateSelfCheckConclusion(service.schema, *record, conclusion)
		if validation != nil {
			return validation
		}
		if conclusion.At.IsZero() {
			conclusion.At = service.now().UTC()
		}
		next := conclusion
		if status, found := SelfCheckStatus(service.schema, next.Status); !found || status.Role != SelfCheckRolePassed {
			// A waiver only explains a pass; other states list remaining items.
			next.Waiver = ""
		}
		next.Purpose, next.PurposeLabel, next.PurposeSource = "", "", ""
		if _, latestOK := SelfCheckLatestInspect(*record); latestOK != nil {
			next.Purpose, next.PurposeLabel, next.PurposeSource = latestOK.Purpose, latestOK.PurposeLabel, latestOK.PurposeSource
		}
		record.Conclusion = &next
		return nil
	})
	if validation != nil {
		return SelfCheckRecord{}, validation
	}
	return record, err
}

// IncrementCorrectionsOnce counts one paid correction step against the result
// it changes. key identifies the paid step (an operation, a tool call); a key
// that is already on the record makes this a no-op, so a restarted turn and a
// retried detached approval cannot count the same submission twice. A
// correction is new evidence too, so a written conclusion is invalidated and
// the state returns to unchecked. A session that states another session's
// conclusion for the result gets a record of its own with the correction and no
// check, or the older conclusion would stand after the paid change (#1400). Any
// other result without a record stays without one: a correction of an unchecked
// result is already visible as unchecked, and recording a paid step as
// self-check evidence would be false.
func (service *SelfCheckService) IncrementCorrectionsOnce(ctx context.Context, owner, session, taskID,
	key string) (SelfCheckRecord, bool, error) {
	if !service.available() {
		return SelfCheckRecord{}, false, ErrSelfCheckUnavailable
	}
	record, found, err := service.Get(ctx, owner, session, taskID)
	if err != nil {
		return SelfCheckRecord{}, false, err
	}
	if !found {
		stated, err := service.SessionRecords(ctx, owner, session, []string{taskID})
		if err != nil {
			return SelfCheckRecord{}, false, err
		}
		inherited := stated[taskID]
		if inherited.Conclusion == nil {
			return SelfCheckRecord{}, false, nil
		}
		record = SelfCheckRecord{ModelAssetID: inherited.ModelAssetID}
	}
	key = strings.TrimSpace(key)
	if key != "" && slices.Contains(record.CorrectionKeys, key) {
		return record, true, nil
	}
	next, err := service.mutate(ctx, owner, session, taskID, record.ModelAssetID, func(record *SelfCheckRecord) error {
		if key != "" {
			if slices.Contains(record.CorrectionKeys, key) {
				return nil
			}
			record.CorrectionKeys = append(record.CorrectionKeys, key)
		}
		record.CorrectionsUsed++
		record.CorrectionTimes = append(record.CorrectionTimes, service.now().UTC())
		record.Conclusion = nil
		return nil
	})
	return next, true, err
}

// mutate is the revision compare-and-swap of both writers. It reads the record,
// lets apply change it and retries once when another writer won the race.
func (service *SelfCheckService) mutate(ctx context.Context, owner, session, taskID, modelAssetID string,
	apply func(*SelfCheckRecord) error) (SelfCheckRecord, error) {
	for attempt := 0; attempt < 2; attempt++ {
		record, found, err := service.Get(ctx, owner, session, taskID)
		if err != nil {
			return SelfCheckRecord{}, err
		}
		if !found {
			record = SelfCheckRecord{TaskID: taskID, CreatedAt: service.now().UTC()}
			record.Checks = []SelfCheckCheck{}
		}
		if strings.TrimSpace(modelAssetID) != "" {
			record.ModelAssetID = modelAssetID
		}
		if err := apply(&record); err != nil {
			return SelfCheckRecord{}, err
		}
		record.TaskID = taskID
		record.UpdatedAt = service.now().UTC()
		saved, conflict, err := service.store.SaveSelfCheck(ctx, owner, session, record, record.Revision)
		if err != nil {
			return SelfCheckRecord{}, err
		}
		if !conflict {
			return saved, nil
		}
	}
	return SelfCheckRecord{}, fmt.Errorf("chat: self-check record changed concurrently")
}

func selfCheckTrimmed(values []string) []string {
	trimmed := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			trimmed = append(trimmed, value)
		}
	}
	return trimmed
}
