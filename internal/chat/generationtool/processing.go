package generationtool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/references"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/modeldelivery"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// taskLister is the optional read side of the Gateway used to find a
// session's finished models. It is always owner scoped.
type taskLister interface {
	List(context.Context, generation.TaskListScope, generation.ListQuery) (generation.TaskPage, error)
}

const (
	sessionTaskPageSize = 50
	// sessionTaskMaxPages bounds the scan for models so a long session
	// cannot turn one tool call into an unbounded read.
	sessionTaskMaxPages = 4
)

// taskInSession reports whether a Task is readable as a source of this chat
// session: its own Task or one inherited by a branch from an ancestor (#186).
// Ownership and the exact Task identity are always the caller's.
func (executor *Executor) taskInSession(ctx context.Context, owner, session string, task generation.Task) bool {
	if task.OwnerID != generation.OwnerID(owner) || task.ID == "" {
		return false
	}
	if task.SessionID == session {
		return true
	}
	scope, ok := executor.gateway.(generation.SessionTaskScope)
	if !ok {
		return false
	}
	allowed, err := scope.TaskInSession(ctx, generation.OwnerID(owner), session, task.ID)
	return err == nil && allowed
}

// sessionModelTasks returns the owner's succeeded tasks of this session that
// delivered a saved model file, newest first, at most limit of them. A branch
// additionally lists the models its ancestors produced.
//
// A format conversion delivers files of the model it converted, so it is
// never a new model of the session: the listing and the self-check queue
// leave it out, and the converted files show on the source model's
// export_formats (#458). The source resolution paths that follow a converted
// file back to its Task read sessionSourceTasks instead.
func (executor *Executor) sessionModelTasks(ctx context.Context, owner, session string, limit int) ([]generation.Task, error) {
	return executor.sessionTasks(ctx, owner, session, limit, false)
}

// sessionSourceTasks is sessionModelTasks for resolving an explicit source
// asset: a conversion's output is a legitimate source for a later step, so
// conversions stay among the candidates (#458).
func (executor *Executor) sessionSourceTasks(ctx context.Context, owner, session string, limit int) ([]generation.Task, error) {
	return executor.sessionTasks(ctx, owner, session, limit, true)
}

func (executor *Executor) sessionTasks(
	ctx context.Context, owner, session string, limit int, includeConversions bool,
) ([]generation.Task, error) {
	lister, ok := executor.gateway.(taskLister)
	if !ok || owner == "" || session == "" {
		return nil, errors.New("generation tool: task listing unavailable")
	}
	var found []generation.Task
	cursor := ""
	for page := 0; page < sessionTaskMaxPages && len(found) < limit; page++ {
		result, err := lister.List(ctx, generation.OwnTasks(generation.OwnerID(owner)), generation.ListQuery{
			SessionID: session, IncludeBranchRefs: true,
			States: []generation.TaskState{generation.TaskSucceeded},
			Cursor: cursor, Limit: sessionTaskPageSize,
		})
		if err != nil {
			return nil, err
		}
		for _, task := range result.Tasks {
			if !executor.taskInSession(ctx, owner, session, task) ||
				task.State != generation.TaskSucceeded || !hasSavedModel(task) {
				continue
			}
			if !includeConversions && executor.isConversion != nil && executor.isConversion(task.Offering.ID, task.Input) {
				continue
			}
			found = append(found, task)
			if len(found) >= limit {
				break
			}
		}
		if result.NextCursor == "" {
			break
		}
		cursor = result.NextCursor
	}
	return found, nil
}

func hasSavedModel(task generation.Task) bool {
	for _, asset := range task.Assets {
		if asset.Role == modelRole && asset.StorageKey != "" {
			return true
		}
	}
	return false
}

const modelRole = "model"

// maxPartsManifestBytes bounds the parts_manifest read of the model listing,
// matching the split Offering's declared output size.
const maxPartsManifestBytes = 16 << 20

// ModelAssetRole is the asset role of a saved 3D model file.
const ModelAssetRole = modelRole

// sessionModelView is what list_session_models shows the Agent: platform IDs
// and public facts only. It never carries an upstream job ID or URL.
type sessionModelView struct {
	TaskID       string                 `json:"task_id"`
	Capability   string                 `json:"capability"`
	Provider     string                 `json:"provider"`
	ProviderID   string                 `json:"provider_id"`
	Model        string                 `json:"model"`
	CreatedAt    string                 `json:"created_at"`
	Formats      []string               `json:"formats"`
	ModelAssets  []sessionModelAsset    `json:"model_assets"`
	HasThumbnail bool                   `json:"has_thumbnail"`
	NextSteps    []sessionModelNextStep `json:"next_steps"`
	// Parts lists the model files of a split result, in ordinal order, so the
	// Agent can name one with @modelN#ordinal.
	Parts []sessionModelPart `json:"parts,omitempty"`
	// ExportFormats is the format coverage the 格式 tab shows (#321): format
	// ID → available, obtainable, converting or unavailable. Only these say
	// which formats can be downloaded or converted.
	ExportFormats map[string]string `json:"export_formats,omitempty"`
	// Version is the label the version strip and the approval card show
	// for the model ("3D v5", #326 L).
	Version string `json:"version,omitempty"`
}

// ModelFormatStatus reads a finished model's format coverage, owner scoped:
// format ID → its status. It is the source of the 格式 tab.
type ModelFormatStatus func(ctx context.Context, owner generation.OwnerID, task generation.TaskID) (map[string]string, error)

// SetModelFormats wires the format coverage into list_session_models.
func (executor *Executor) SetModelFormats(read ModelFormatStatus) { executor.modelFormats = read }

// ModelVersions reads the version numbers the page shows for a session's
// Tasks (the version strip's "3D v5"), owner scoped (#326 L).
type ModelVersions func(ctx context.Context, owner generation.OwnerID, session string) (map[generation.TaskID]int, error)

// SetModelVersions wires the page's version numbers into the tool results.
func (executor *Executor) SetModelVersions(read ModelVersions) { executor.modelVersions = read }

// ConversionRule reports whether a Task's frozen Offering and input run a
// declared format conversion. A conversion delivers files of the model it
// converted, so it is never a new model of the session (#458). The App
// injects the same rule the version chain folds conversions with; nil leaves
// conversions in the listing.
type ConversionRule func(offering generation.OfferingID, input json.RawMessage) bool

// SetConversionRule wires the format-conversion recognizer into the session
// model listing and the self-check queue.
func (executor *Executor) SetConversionRule(isConversion ConversionRule) {
	executor.isConversion = isConversion
}

// versionLabels names the session's models by the label the page shows
// (chat.context.model_version_template); nil when that is not known.
func (executor *Executor) versionLabels(ctx context.Context, owner, session string) map[generation.TaskID]string {
	template := executor.chat.Context.ModelVersionTemplate
	if executor.modelVersions == nil || template == "" {
		return nil
	}
	versions, err := executor.modelVersions(ctx, generation.OwnerID(owner), session)
	if err != nil {
		executor.logger.Warn("model versions unavailable for the tool result", "session_id", session, "error", err)
		return nil
	}
	labels := make(map[generation.TaskID]string, len(versions))
	for id, version := range versions {
		if version > 0 {
			labels[id] = fill(template, "{version}", strconv.Itoa(version))
		}
	}
	return labels
}

// sessionModelAsset is one saved model file of a listed model, named by its
// public format (#326: never by the Provider's result field). Main marks the
// model's main file, the one a step binds when only the model is named.
type sessionModelAsset struct {
	AssetID   string `json:"asset_id"`
	Format    string `json:"format,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Main      bool   `json:"main,omitempty"`
}

// sessionModelNextStep names a processing tool call whose Offering input
// contract accepts this task as its source.
type sessionModelNextStep struct {
	Tool string `json:"tool"`
	Step string `json:"step,omitempty"`
	// Services are the available services that take this model for the
	// step (#321 I): only these can be offered for it.
	Services []sessionModelService `json:"services,omitempty"`
}

// sessionModelService names a service by provider and model; its Offering ID
// is for the tool call only.
type sessionModelService struct {
	OfferingID string `json:"offering_id"`
	Provider   string `json:"provider"`
	Model      string `json:"model"`
}

// sessionModelPart is one model file of a split result. AssetID is what a
// merge call passes; Ordinal is what @modelN#ordinal names.
type sessionModelPart struct {
	Ordinal   int                    `json:"ordinal"`
	AssetID   string                 `json:"asset_id"`
	Name      string                 `json:"name"`
	Triangles int                    `json:"triangles"`
	Bounds    schema.ModelPartBounds `json:"bounds"`
	NextSteps []sessionModelNextStep `json:"next_steps,omitempty"`
}

// ListSessionModels backs the list_session_models tool: this owner's
// succeeded 3D tasks of this session with the processing steps each can feed.
func (executor *Executor) ListSessionModels(ctx context.Context, ownerID, sessionID string) (json.RawMessage, error) {
	tasks, err := executor.sessionModelTasks(ctx, ownerID, sessionID, executor.chat.Agent.MaxListedModels)
	if err != nil {
		return nil, err
	}
	locale := catalog.LocaleFrom(ctx)
	localize := func(text string) string {
		if executor.texts == nil {
			return text
		}
		return executor.texts.Text(locale, text)
	}
	views := make([]sessionModelView, 0, len(tasks))
	labels := executor.versionLabels(ctx, ownerID, sessionID)
	for _, task := range tasks {
		nextSteps := executor.nextSteps(task, localize)
		view := sessionModelView{
			TaskID: string(task.ID), Capability: string(task.Capability),
			Provider: localize(task.Offering.ProviderName), ProviderID: task.Offering.ProviderID,
			Model: localize(task.Offering.ModelName), CreatedAt: task.CreatedAt.UTC().Format(time.RFC3339),
			Formats: []string{}, ModelAssets: []sessionModelAsset{}, NextSteps: nextSteps,
			Version: labels[task.ID],
		}
		main := preferredModelAsset(task, executor.sourcePreference())
		for _, asset := range task.Assets {
			switch {
			case asset.Role == "thumbnail" && asset.StorageKey != "":
				view.HasThumbnail = true
			case asset.Role == modelRole && asset.StorageKey != "":
				format := executor.publicFormat(asset)
				view.ModelAssets = append(view.ModelAssets, sessionModelAsset{
					AssetID: string(asset.ID), Format: format, MediaType: asset.MediaType, Main: asset.ID == main})
				if format != "" && !slices.Contains(view.Formats, format) {
					view.Formats = append(view.Formats, format)
				}
			}
		}
		if executor.modelFormats != nil {
			if formats, err := executor.modelFormats(ctx, generation.OwnerID(ownerID), task.ID); err == nil && len(formats) > 0 {
				view.ExportFormats = formats
			} else if err != nil {
				executor.logger.Warn("format coverage unavailable for the model listing", "task_id", task.ID, "error", err)
			}
		}
		view.Parts = executor.modelParts(ctx, generation.OwnerID(ownerID), task, nextSteps)
		views = append(views, view)
	}
	return json.Marshal(map[string]any{"models": views})
}

// SessionModelTasks lists this session's finished 3D results for the
// self-check prompt (#246): platform Task IDs and public model names only. It
// shares the listing rules of list_session_models, including branch ancestry.
func (executor *Executor) SessionModelTasks(ctx context.Context, ownerID, sessionID string) ([]chat.SelfCheckTask, error) {
	limit := executor.chat.SelfCheck.Context.MaxResults
	if limit <= 0 {
		limit = executor.chat.Agent.MaxListedModels
	}
	if limit <= 0 {
		limit = 20
	}
	// The whole bounded candidate window is read before the limit is applied:
	// the prompt puts unchecked results first, so an old unchecked result must
	// be able to displace a newer checked one (#246). Truncating the list read
	// first would hide exactly those results.
	tasks, err := executor.sessionModelTasks(ctx, ownerID, sessionID, sessionTaskMaxPages*sessionTaskPageSize)
	if err != nil {
		return nil, err
	}
	records := map[string]chat.SelfCheckRecord{}
	if executor.selfChecks != nil {
		taskIDs := make([]string, 0, len(tasks))
		for _, task := range tasks {
			taskIDs = append(taskIDs, string(task.ID))
		}
		// A branch lists its ancestors' models; their conclusions are read by
		// owner and task, so an inherited checked model is not queued first as
		// unchecked (#512).
		if stored, listErr := executor.selfChecks.SessionRecords(ctx, ownerID, sessionID, taskIDs); listErr != nil {
			executor.logger.Warn("self-check records not readable for the prompt task list",
				"owner_id", ownerID, "session_id", sessionID, "error", listErr)
		} else {
			records = stored
		}
	}
	type selfCheckTaskEntry struct {
		task      chat.SelfCheckTask
		unchecked bool
		updated   int64
	}
	entries := make([]selfCheckTaskEntry, 0, len(tasks))
	for _, task := range tasks {
		model := task.Offering.ModelName
		if model == "" {
			model = task.Offering.ModelID
		}
		finished := task.CreatedAt
		if task.FinishedAt != nil {
			finished = *task.FinishedAt
		}
		entry := selfCheckTaskEntry{
			task: chat.SelfCheckTask{TaskID: string(task.ID), Model: model, ResultAt: finished},
			// Without the record service every result is unchecked.
			unchecked: true,
		}
		if executor.selfChecks != nil {
			record := records[string(task.ID)]
			entry.unchecked = executor.selfChecks.Counts(record).StatusRole == chat.SelfCheckRoleUnchecked
			entry.updated = record.UpdatedAt.UnixNano()
		}
		entries = append(entries, entry)
	}
	sort.SliceStable(entries, func(left, right int) bool {
		if entries[left].unchecked != entries[right].unchecked {
			return entries[left].unchecked
		}
		return entries[left].updated > entries[right].updated
	})
	if len(entries) > limit {
		entries = entries[:limit]
	}
	result := make([]chat.SelfCheckTask, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry.task)
	}
	return result, nil
}

// modelParts reads a split result's parts_manifest and pairs each entry with
// the saved model file of the same ordinal. A missing or unreadable manifest
// leaves the list without parts; it never fails the model listing.
func (executor *Executor) modelParts(
	ctx context.Context, owner generation.OwnerID, task generation.Task, nextSteps []sessionModelNextStep,
) []sessionModelPart {
	if executor.modelAssets == nil {
		return nil
	}
	var manifest generation.Asset
	for _, asset := range task.Assets {
		if asset.Role == "parts_manifest" && asset.StorageKey != "" {
			manifest = asset
			break
		}
	}
	if manifest.ID == "" {
		return nil
	}
	content, err := executor.modelAssets.OpenAsset(ctx, owner, task.ID, manifest.ID)
	if err != nil {
		executor.logger.Warn("parts manifest unreadable for the model listing", "task_id", task.ID, "asset_id", manifest.ID, "error", err)
		return nil
	}
	defer content.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(content.Body, maxPartsManifestBytes+1))
	if err != nil || len(raw) > maxPartsManifestBytes {
		executor.logger.Warn("parts manifest unreadable for the model listing", "task_id", task.ID, "asset_id", manifest.ID, "error", err)
		return nil
	}
	var parsed schema.ModelPartsManifest
	if json.Unmarshal(raw, &parsed) != nil || parsed.Version != schema.ModelPartsManifestVersion || len(parsed.Parts) == 0 {
		executor.logger.Warn("parts manifest invalid for the model listing", "task_id", task.ID, "asset_id", manifest.ID)
		return nil
	}
	byOrdinal := make(map[int]generation.Asset, len(task.Assets))
	for _, asset := range task.Assets {
		if asset.Role == modelRole && asset.StorageKey != "" && asset.Ordinal > 0 {
			byOrdinal[asset.Ordinal] = asset
		}
	}
	seen := make(map[int]bool, len(parsed.Parts))
	parts := make([]sessionModelPart, 0, len(parsed.Parts))
	for _, part := range parsed.Parts {
		asset, exists := byOrdinal[part.Ordinal]
		if part.Ordinal < 1 || !exists || seen[part.Ordinal] {
			continue
		}
		seen[part.Ordinal] = true
		parts = append(parts, sessionModelPart{
			Ordinal: part.Ordinal, AssetID: string(asset.ID), Name: part.Name,
			Triangles: part.Triangles, Bounds: part.Bounds, NextSteps: nextSteps,
		})
	}
	if len(parts) == 0 {
		return nil
	}
	return parts
}

// nextSteps lists the processing tool calls whose available Offering accepts
// the task as a source, using the same binding rule the tools apply.
func (executor *Executor) nextSteps(task generation.Task, localize func(string) string) []sessionModelNextStep {
	text := func(value string) string {
		if localize == nil {
			return value
		}
		return localize(value)
	}
	steps := []sessionModelNextStep{}
	for _, tool := range executor.chat.Tools {
		if tool.Processing == nil || tool.Processing.Plan != nil {
			continue
		}
		type candidate struct {
			step       string
			capability generation.Capability
		}
		var candidates []candidate
		if tool.Processing.StepArgument == "" {
			candidates = append(candidates, candidate{"", tool.Capability})
		} else {
			for step, capability := range tool.Processing.Steps {
				candidates = append(candidates, candidate{step, capability})
			}
			sort.Slice(candidates, func(i, j int) bool { return candidates[i].step < candidates[j].step })
		}
		for _, candidate := range candidates {
			// The main model is what the panel and the tools bind (#326): an
			// attachment that would fit is not a reason to offer a step.
			compatible := executor.compatibleOfferings(candidate.capability, task,
				preferredModelAsset(task, tool.Processing.SourceVariantPreference), tool.Processing)
			if len(compatible) == 0 {
				continue
			}
			// The same rule the tool applies by default (#839).
			compatible, _ = executor.sourceProviderCandidates(tool.Processing, candidate.capability, task, compatible)
			step := sessionModelNextStep{Tool: tool.Name, Step: candidate.step}
			for _, service := range compatible {
				step.Services = append(step.Services, sessionModelService{OfferingID: string(service.offering.ID),
					Provider: text(service.offering.ProviderName), Model: text(service.offering.ModelName)})
			}
			steps = append(steps, step)
		}
	}
	return steps
}

// bindResult is what bindableOffering found: the Offering to run, or the
// formats and the kernel refusal to answer with when there is none.
type bindResult struct {
	chosen  selectedOffering
	skipped []string
	refused *generation.Error
	found   bool
}

// skippedOffering is an Offering bindableOffering's format rules passed over, with the
// formats its refusal would name.
type skippedOffering struct {
	offering generation.Offering
	binding  generation.ModelSourceBinding
	fixed    string
	formats  []string
}

// bindableOffering is the ordinary Offering order for a tool without a choice:
// the first available Offering that binds the source. A tool that names a
// delivery format skips an Offering whose own Schema fixes another target
// format (#1048): it could only be refused after the pick, with a reason that
// blames the format instead of the missing route. skipped lists the fixed
// formats of the Offerings skipped that way, in Schema order, for the refusal
// that names what the services taking the model do deliver.
//
// A call that names a delivery format also passes each candidate through the
// kernel's own input check (#1060), the one the routes above went through: an
// Offering it refuses for this model (its size limit, an untrusted source) is
// skipped, so a paid service is never picked only to be refused after a source
// confirmation, and the formats listed are only ones that can run. refused is
// the last such refusal of an Offering that would deliver the requested
// format (a passed-over one's only when there is none), the reason to tell
// when nothing is left; only a
// model-input refusal counts, any other check failure keeps the Offering, as
// the check here is an approximation of the frozen input.
func (executor *Executor) bindableOffering(
	ctx context.Context, owner generation.OwnerID, capability generation.Capability,
	task generation.Task, asset generation.AssetID,
	processing *catalog.ChatToolProcessingSchema, arguments map[string]json.RawMessage,
) (bindResult, error) {
	var result bindResult
	var passedOver []skippedOffering
	for _, offering := range executor.gateway.Offerings(capability) {
		if !offering.Enabled || !executor.gateway.OfferingAvailable(offering.ID) {
			continue
		}
		binding, err := generation.BindModelSource(offering, task, asset, processing.SourceVariantPreference)
		if err != nil {
			continue
		}
		// A whole-run route that provides the requested format (matched without
		// case, as executeProcessing does) never receives the format argument,
		// so its fixed target cannot conflict with it.
		wholeRun := executor.wholeRunProvides(offering.ID, processing, arguments)
		fixed, conflicts := deliveryFormatConflict(offering, processing, arguments)
		if conflicts && !wholeRun {
			passedOver = append(passedOver, skippedOffering{offering: offering, binding: binding, fixed: fixed,
				formats: nonEmpty(fixed)})
			continue
		}
		// An Offering that neither declares the format argument's parameter nor
		// delivers the requested format in one run (Meshy Convert asked for a
		// format it does not provide) would only be refused for an unsupported
		// argument after the pick, possibly behind a paid-service question
		// (#1048 review): skip it and name the formats it does deliver. An
		// Offering with no whole-run formats to name is kept, so its refusal
		// still names the unsupported argument instead of blaming the source.
		if !wholeRun && !acceptsDeliveryFormat(offering, processing, arguments) {
			if formats := executor.wholeRunFormats(offering.ID); len(formats) > 0 {
				passedOver = append(passedOver, skippedOffering{offering: offering, binding: binding, formats: formats})
				continue
			}
		}
		refusal, err := executor.modelRefusal(ctx, owner, offering, binding, processing, arguments, fixed)
		if err != nil {
			return bindResult{}, err
		}
		if refusal != nil {
			result.refused = refusal
			continue
		}
		result.chosen, result.found = selectedOffering{offering: offering, binding: binding}, true
		return result, nil
	}
	// Nothing runs: the formats the passed-over Offerings deliver are named only
	// when the kernel's check accepts the model for them.
	for _, passed := range passedOver {
		if len(passed.formats) == 0 {
			continue
		}
		refusal, err := executor.modelRefusal(ctx, owner, passed.offering, passed.binding, processing, arguments, passed.fixed)
		if err != nil {
			return bindResult{}, err
		}
		if refusal != nil {
			// The refusal of an Offering that would deliver the requested
			// format is the one to tell; a converter fixed to another format
			// only speaks when no such Offering was refused.
			if result.refused == nil {
				result.refused = refusal
			}
			continue
		}
		for _, format := range passed.formats {
			if !slices.Contains(result.skipped, format) {
				result.skipped = append(result.skipped, format)
			}
		}
	}
	return result, nil
}

func nonEmpty(value string) []string {
	if value == "" {
		return nil
	}
	return []string{value}
}

// modelRefusal runs the kernel's read-only input check on the call the
// Offering would receive: the bound source and, when it declares the delivery
// format argument's parameter, that format (its fixed value when it fixes one).
// It returns the check's refusal only when the model itself is refused
// (invalid, unsupported or over a limit); a gateway without the check, a call
// naming no format and any other failure return nil, and a canceled or expired
// context is the error.
func (executor *Executor) modelRefusal(
	ctx context.Context, owner generation.OwnerID, offering generation.Offering, binding generation.ModelSourceBinding,
	processing *catalog.ChatToolProcessingSchema, arguments map[string]json.RawMessage, fixedFormat string,
) (*generation.Error, error) {
	validator, validates := executor.gateway.(offeringInputValidator)
	requested := rawString(arguments[processing.DeliveryFormatArgument])
	if !validates || processing.DeliveryFormatArgument == "" || requested == "" {
		return nil, nil
	}
	input := map[string]any{binding.Parameter: binding.Value}
	if parameterName := processing.ParameterArguments[processing.DeliveryFormatArgument]; parameterName != "" &&
		acceptsDeliveryFormat(offering, processing, arguments) && !executor.wholeRunProvides(offering.ID, processing, arguments) {
		input[parameterName] = requested
		if fixedFormat != "" {
			input[parameterName] = fixedFormat
		}
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return nil, nil
	}
	err = validator.ValidateOfferingInput(ctx, owner, offering.ID, offering.Revision, encoded)
	if err == nil {
		return nil, nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	var refusal *generation.Error
	if errors.As(err, &refusal) {
		switch refusal.Code {
		case generation.ErrInvalidModelInput, generation.ErrUnsupportedModelInput, generation.ErrModelInputLimit:
			return refusal, nil
		}
	}
	return nil, nil
}

// acceptsDeliveryFormat reports that the Offering declares the parameter the
// tool's delivery format argument maps to, or that the call names no format.
func acceptsDeliveryFormat(offering generation.Offering, processing *catalog.ChatToolProcessingSchema,
	arguments map[string]json.RawMessage) bool {
	if processing.DeliveryFormatArgument == "" || rawString(arguments[processing.DeliveryFormatArgument]) == "" {
		return true
	}
	parameterName := processing.ParameterArguments[processing.DeliveryFormatArgument]
	return slices.ContainsFunc(offering.Parameters, func(parameter generation.Parameter) bool { return parameter.Name == parameterName })
}

// wholeRunFormats lists the formats a whole-run conversion route of the
// Offering provides, in Schema order (model_delivery.conversions).
func (executor *Executor) wholeRunFormats(offering generation.OfferingID) []string {
	var formats []string
	for _, conversion := range executor.modelDelivery.Conversions {
		if !conversion.Retired && conversion.FormatParameter == "" && generation.OfferingID(conversion.OfferingID) == offering {
			formats = append(formats, conversion.Provides...)
		}
	}
	return formats
}

// deliveryFormatConflict reports that the Offering's own Schema fixes a target
// format other than the one the call asked for through the tool's delivery
// format argument, and returns that fixed format. A tool without a delivery
// format argument, a call without a format and an Offering that does not fix
// its format never conflict.
func deliveryFormatConflict(offering generation.Offering, processing *catalog.ChatToolProcessingSchema,
	arguments map[string]json.RawMessage) (string, bool) {
	if processing.DeliveryFormatArgument == "" {
		return "", false
	}
	raw, present := arguments[processing.DeliveryFormatArgument]
	if !present || rawString(raw) == "" {
		return "", false
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return fixedFormatConflict(offering, processing.ParameterArguments[processing.DeliveryFormatArgument], true, value)
}

// fixedFormatConflict reports that the Offering fixes its target format (a
// parameter declared fixed with a default) and the requested value is not that
// format; the first result is the fixed format. Which parameter is the format:
// the one a legacy price names (cost.format_parameter), or, for a natively
// priced Offering, which has no such declaration (#1081), the one the tool's
// delivery format argument maps to. Another fixed parameter is never a format.
// Format IDs match without case, as the delivery routes match them ("STL"
// asks for the fixed "stl"). The same rule decides the Offering order above
// and the refusal of an explicit format, so a converter's fixed target never
// replaces the one asked for (#1048).
func fixedFormatConflict(offering generation.Offering, parameterName string, deliveryFormat bool, requested any) (string, bool) {
	isFormat := deliveryFormat && offering.NativePricing != nil
	if offering.Cost != nil {
		isFormat = parameterName == offering.Cost.FormatParameter
	}
	if parameterName == "" || !isFormat {
		return "", false
	}
	for _, parameter := range offering.Parameters {
		if parameter.Name != parameterName || !parameter.Fixed {
			continue
		}
		var fixed string
		requestedFormat, isString := requested.(string)
		if json.Unmarshal(parameter.Default, &fixed) != nil || !isString || !strings.EqualFold(requestedFormat, fixed) {
			return fixed, true
		}
		return fixed, false
	}
	return "", false
}

// offeringInputValidator is the kernel's read-only input check, the one the
// format coverage applies before it offers a route.
type offeringInputValidator interface {
	ValidateOfferingInput(ctx context.Context, owner generation.OwnerID, offering generation.OfferingID,
		revision string, input json.RawMessage) error
}

// deliveryConversion picks the conversion route for a tool whose Schema names
// a delivery format argument, the way the format coverage does: the
// model_delivery.conversions of the requested format, in Schema order, whose
// Offering is available, binds the source and passes the kernel's own input
// validation (source trust, resource profile). A trusted platform-generated
// GLB therefore takes the generated-model route first, while a source no
// route accepts falls back to the ordinary Offering order and its reason.
//
// The services the person named come first (#330): when one of their routes
// can run, it is used; otherwise the Schema order decides, and the usual
// service question follows if that runs another paid service. A retired
// conversion is never a route. The second result reports a route that
// delivers every format it provides in one run (Meshy Convert): the requested
// format is then the route's own business, not an argument it declares.
func (executor *Executor) deliveryConversion(
	ctx context.Context, owner generation.OwnerID, capability generation.Capability,
	source generation.Task, asset generation.AssetID, processing *catalog.ChatToolProcessingSchema,
	arguments map[string]json.RawMessage, named map[generation.OfferingID]bool,
) (selectedOffering, bool, bool, error) {
	if len(named) > 0 {
		chosen, allFormats, found, err := executor.deliveryRoute(ctx, owner, capability, source, asset, processing, arguments, named)
		if found || err != nil {
			return chosen, allFormats, found, err
		}
	}
	return executor.deliveryRoute(ctx, owner, capability, source, asset, processing, arguments, nil)
}

func (executor *Executor) deliveryRoute(
	ctx context.Context, owner generation.OwnerID, capability generation.Capability,
	source generation.Task, asset generation.AssetID, processing *catalog.ChatToolProcessingSchema,
	arguments map[string]json.RawMessage, only map[generation.OfferingID]bool,
) (selectedOffering, bool, bool, error) {
	if processing.DeliveryFormatArgument == "" {
		return selectedOffering{}, false, false, nil
	}
	validator, validates := executor.gateway.(offeringInputValidator)
	requested := rawString(arguments[processing.DeliveryFormatArgument])
	if !validates || requested == "" {
		return selectedOffering{}, false, false, nil
	}
	// The source task may still be converting this very format as a
	// post-success resource (#457): the platform is already doing it, so no
	// route is offered and nothing is submitted. The refusal names the Schema's
	// own copy for that case.
	if format, converting := pendingDeliveryFormat(executor.modelDelivery, source, requested); converting {
		return selectedOffering{}, false, false, deliveryConverting{format: format}
	}
	// The source did not save this very format because its file is too large
	// (#1395): another conversion would be paid for and give the same size.
	if format := executor.oversizeFormat(source, requested); format != "" {
		return selectedOffering{}, false, false, deliveryOversize{format: format}
	}
	listed := map[generation.OfferingID]generation.Offering{}
	for _, offering := range executor.gateway.Offerings(capability) {
		listed[offering.ID] = offering
	}
	for _, conversion := range executor.modelDelivery.Conversions {
		// A whole-run route names format IDs, so "FBX" asks for "fbx"; a
		// per-format route keeps its Offering's exact option value.
		provided := slices.ContainsFunc(conversion.Provides, func(format string) bool { return strings.EqualFold(format, requested) })
		for _, value := range conversion.FormatValues {
			provided = provided || value == requested
		}
		offering, exists := listed[generation.OfferingID(conversion.OfferingID)]
		if conversion.Retired || !provided || !exists || !offering.Enabled || !executor.gateway.OfferingAvailable(offering.ID) ||
			(only != nil && !only[offering.ID]) {
			continue
		}
		binding, err := generation.BindModelSource(offering, source, asset, processing.SourceVariantPreference)
		if err != nil {
			continue
		}
		input := map[string]json.RawMessage{}
		if len(conversion.Input) > 0 && json.Unmarshal(conversion.Input, &input) != nil {
			continue
		}
		if conversion.FormatParameter != "" && len(conversion.FormatValues) > 0 {
			input[conversion.FormatParameter], _ = json.Marshal(requested)
		}
		input[binding.Parameter], _ = json.Marshal(binding.Value)
		encoded, err := json.Marshal(input)
		if err != nil {
			continue
		}
		if err := validator.ValidateOfferingInput(ctx, owner, offering.ID, offering.Revision, encoded); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return selectedOffering{}, false, false, err
			}
			continue
		}
		allFormats := conversion.FormatParameter == "" && len(conversion.Provides) > 0
		return selectedOffering{offering: offering, binding: binding}, allFormats, true, nil
	}
	return selectedOffering{}, false, false, nil
}

// deliveryConverting marks a requested format the source task is already
// converting as a post-success resource (#457): nothing is submitted, and the
// call answers with the Schema's own sentence for that case instead of a
// service that cannot take the model.
type deliveryConverting struct{ format string }

func (e deliveryConverting) Error() string { return "format already converting: " + e.format }

// deliveryOversize marks a requested format the source task did not save
// because its file is too large (#1395): nothing is submitted.
type deliveryOversize struct{ format string }

func (e deliveryOversize) Error() string { return "format too large to save: " + e.format }

// oversizeFormat returns which of the requested formats the source did not save
// for its size, "" for none.
func (executor *Executor) oversizeFormat(source generation.Task, requested ...string) string {
	for _, format := range modeldelivery.OversizeFormats(executor.modelDelivery, source) {
		if slices.ContainsFunc(requested, func(name string) bool { return strings.EqualFold(format, name) }) {
			return format
		}
	}
	return ""
}

// parameterWords lists the text values of a planned step's parameters, one level
// of lists included. The formats a conversion asks for are among them, whichever
// parameter its Offering names them in.
func parameterWords(parameters json.RawMessage) []string {
	var values map[string]any
	if json.Unmarshal(parameters, &values) != nil {
		return nil
	}
	var words []string
	for _, value := range values {
		items, ok := value.([]any)
		if !ok {
			items = []any{value}
		}
		for _, item := range items {
			if text, ok := item.(string); ok {
				words = append(words, text)
			}
		}
	}
	return words
}

// refuseOversize says that a skipped format is not converted, with the way on.
func (executor *Executor) refuseOversize(command chat.ToolCommand, messages catalog.ChatToolProcessingMessages, format string) (chat.ToolResult, error) {
	message := messages.FormatOversize
	if message == "" {
		message = messages.SourceIncompatible
	}
	return executor.reject(command, executor.fillText(command, message, "{format}", format, "{step}", string(generation.FormatConversion)))
}

// pendingDeliveryFormat names the format of the source task's pending
// post-success resources the caller asked for (#459). The mapping is the
// Schema's format matches (model_delivery.formats[].matches); the comparison
// ignores case, as the format argument does elsewhere.
func pendingDeliveryFormat(delivery catalog.ModelDeliverySchema, source generation.Task, requested string) (string, bool) {
	for _, format := range modeldelivery.PendingResourceFormats(delivery, source) {
		if strings.EqualFold(format, requested) {
			return format, true
		}
	}
	return "", false
}

// wholeRunProvides reports that an Offering chosen outside the delivery
// routes (the ordinary Offering order) is a whole-run conversion providing
// the requested format: the format argument is then not its input (#330).
func (executor *Executor) wholeRunProvides(offering generation.OfferingID, processing *catalog.ChatToolProcessingSchema,
	arguments map[string]json.RawMessage) bool {
	if processing.DeliveryFormatArgument == "" {
		return false
	}
	requested := rawString(arguments[processing.DeliveryFormatArgument])
	for _, conversion := range executor.modelDelivery.Conversions {
		if !conversion.Retired && conversion.FormatParameter == "" && generation.OfferingID(conversion.OfferingID) == offering &&
			slices.ContainsFunc(conversion.Provides, func(format string) bool { return strings.EqualFold(format, requested) }) {
			return true
		}
	}
	return false
}

type selectedOffering struct {
	offering generation.Offering
	binding  generation.ModelSourceBinding
}

// sourceIncompatibleText is the refusal of a step no available Offering
// accepts the source for. When an Offering refused only because the
// Provider no longer keeps the source's original task (#325), the Schema's
// source_expired text says so instead of the generic reason.
func sourceIncompatibleText(messages catalog.ChatToolProcessingMessages, capability generation.Capability, expired bool, localize func(string) string) string {
	template := messages.SourceIncompatible
	if expired && messages.SourceExpired != "" {
		template = messages.SourceExpired
	}
	if localize != nil {
		template = localize(template)
	}
	return fill(template, "{step}", string(capability))
}

// processingRejection is a deterministic, nothing-submitted refusal whose
// text the Agent can act on.
type processingRejection struct{ message string }

func (executor *Executor) reject(command chat.ToolCommand, message string) (chat.ToolResult, error) {
	return executor.rejectBecause(command, message, nil)
}

// rejectBecause refuses the call and logs the refusal with the call it
// belongs to and its internal cause (#321 A, #233): a refused tool call is
// otherwise invisible on the server.
func (executor *Executor) rejectBecause(command chat.ToolCommand, message string, cause error) (chat.ToolResult, error) {
	attributes := []any{"tool", command.Tool.Name, "call_id", command.Call.ID, "owner_id", command.OwnerID,
		"session_id", command.SessionID, "reason", message}
	var domain *generation.Error
	if cause != nil && errors.As(cause, &domain) {
		attributes = append(attributes, "code", domain.Code)
	}
	executor.logger.Warn("agent tool call refused", attributes...)
	// Translate the Schema template before any Offering ID is replaced: a
	// filled sentence no longer matches its bundle entry.
	message = executor.publicText(command, executor.localized(command, message))
	content, _ := json.Marshal(map[string]any{
		command.Tool.ResultFields.Success: false,
		command.Tool.ResultFields.Error:   message,
	})
	return chat.ToolResult{Error: message, AgentContent: string(content), NoSubmission: true}, nil
}

// asking marks a refusal whose text is a question or a request to the person
// (a missing input, a choice only they can make), not a failure of the step
// (#832): the Agent relays it, and a reply that ends at a card does not add a
// failure notice for it.
func asking(result chat.ToolResult, err error) (chat.ToolResult, error) {
	result.NotFailure = true
	return result, err
}

func fill(template string, replacements ...string) string {
	return strings.NewReplacer(replacements...).Replace(template)
}

// fillText translates the Schema template before interpolation: a filled
// sentence no longer matches its translation entry.
func (executor *Executor) fillText(command chat.ToolCommand, template string, replacements ...string) string {
	return fill(executor.localized(command, template), replacements...)
}

// formatRefusal says an explicitly requested format conflicts with the
// converter's fixed target. The format value is an identifier; the service
// name is Schema copy translated in the turn locale.
func (executor *Executor) formatRefusal(command chat.ToolCommand, offering generation.Offering, fixedFormat string) string {
	return fmt.Sprintf("%s requires target format %q",
		localizedServiceTitle(offering, executor.localizeText(command)), fixedFormat)
}

// executeProcessing runs a tool that processes an existing 3D model of the
// session. It resolves the source and the Offering from the Offering's own
// input contract, then hands the frozen input to the same PrepareInput →
// ExecutionGrant (session approval policy) → SubmitPrepared path as every
// other paid Agent tool. Nothing here can approve or submit by itself.
func (executor *Executor) executeProcessing(
	ctx context.Context,
	command chat.ToolCommand,
	observe func(chat.ToolObservation) error,
) (chat.ToolResult, error) {
	processing := command.Tool.Processing
	messages := processing.Messages
	if !executor.UsesExecutionGrants() {
		// Without exact grants the session approval policy cannot apply.
		return executor.reject(command, messages.Unavailable)
	}
	var arguments map[string]json.RawMessage
	if err := json.Unmarshal(command.Call.Arguments, &arguments); err != nil || arguments == nil {
		return executor.reject(command, executor.fillText(command, messages.InvalidInput, "{detail}", "arguments must be a JSON object"))
	}
	// Before the other refusals: a call they refused was never handed back, and
	// the corrected one would pass for insisting (#1466).
	if result, back := executor.objectCorrection(ctx, command); back {
		return result, nil
	}
	capability := command.Tool.Capability
	if processing.StepArgument != "" {
		step := rawString(arguments[processing.StepArgument])
		var known bool
		capability, known = processing.Steps[step]
		if !known {
			return executor.reject(command, executor.fillText(command, messages.StepUnknown, "{step}", step))
		}
	}
	// The result's steps object follows this call's real capability, not the
	// tool's main one (#330 step 3B review).
	recordStepCapability(ctx, capability)
	allowed := map[string]bool{processing.SourceTaskArgument: true, processing.SourceAssetArgument: true,
		processing.SourceAssetsArgument: true,
		processing.StepArgument:         true, processing.PromptArgument: true, processing.ReferenceArgument: true,
		executor.chat.Context.ReferenceHandlesArgument: true}
	choice := processing.Choice
	// #1361: the service the picked card option names runs when the call names
	// none.
	pickedService := command.ChoiceScope.ModelFor(command.Tool.Name, capability)
	if choice != nil {
		allowed[choice.OfferingArgument], allowed[choice.DefaultArgument] = true, true
		if pickedService != "" && choice.OfferingArgument != "" {
			if rawString(arguments[choice.OfferingArgument]) == "" {
				arguments[choice.OfferingArgument], _ = json.Marshal(pickedService)
				delete(arguments, choice.DefaultArgument)
			}
			if rawString(arguments[choice.OfferingArgument]) != pickedService {
				pickedService = ""
			}
		}
	}
	for argument := range processing.ParameterArguments {
		allowed[argument] = true
	}
	names := make([]string, 0, len(arguments))
	for argument := range arguments {
		names = append(names, argument)
	}
	sort.Strings(names)
	for _, argument := range names {
		if !allowed[argument] || argument == "" {
			return executor.reject(command, executor.fillText(command, messages.ArgumentUnsupported, "{argument}", argument))
		}
	}
	owner := generation.OwnerID(command.OwnerID)
	if processing.SourceAssetsArgument != "" {
		if _, present := arguments[processing.SourceAssetsArgument]; present {
			return executor.executeMultiSourceProcessing(ctx, command, capability, arguments, observe)
		}
	}
	source, asset, rejection, err := executor.resolveProcessingSource(ctx, command, arguments)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	if rejection != nil {
		return executor.reject(command, rejection.message)
	}
	mentions := executor.serviceMentions(ctx, command, capability)
	preferred := mentions.named
	if picked := generation.OfferingID(pickedService); picked != "" {
		executor.useDeclaredFormat(processing, picked, arguments)
		mentions = executor.withPickedService(ctx, command, capability, picked, mentions)
		// A converter takes no service argument: the pick chooses its route.
		preferred = map[generation.OfferingID]bool{picked: true}
	}
	chosen, allFormats, found, err := executor.deliveryConversion(ctx, owner, capability, source, asset, processing, arguments, preferred)
	if err != nil {
		var converting deliveryConverting
		if errors.As(err, &converting) {
			// The platform is converting this format already (#459): no second
			// paid run, and the Agent is told so in the Schema's own words.
			return executor.reject(command, executor.fillText(command, processing.Messages.FormatConverting,
				"{format}", converting.format))
		}
		var oversize deliveryOversize
		if errors.As(err, &oversize) {
			return executor.refuseOversize(command, processing.Messages, oversize.format)
		}
		return chat.ToolResult{NoSubmission: true}, err
	}
	if !found && choice != nil {
		// #321: the person's choice first, otherwise a choice card, and the
		// default only when the person accepted it (or there is one option).
		requested := generation.OfferingID(rawString(arguments[choice.OfferingArgument]))
		useDefault := rawBool(arguments[choice.DefaultArgument])
		candidates := executor.compatibleOfferings(capability, source, asset, processing)
		if service := processing.Messages.Service; service != nil {
			// #321 G: a service the person (or this call) asked for that cannot
			// take the model is refused with its reason; nothing else runs in
			// its place without the person's answer.
			if requested != "" {
				if _, exists := executor.availableOffering(capability, requested); !exists {
					return executor.refuseRequestedService(command, choice, capability, requested)
				}
			}
			wanted := executor.wantedServices(capability, requested, mentions)
			accepted := slices.DeleteFunc(slices.Clone(candidates), func(candidate selectedOffering) bool {
				return !slices.ContainsFunc(wanted, func(offering generation.Offering) bool { return offering.ID == candidate.offering.ID })
			})
			requestedFits := requested == "" || slices.ContainsFunc(accepted, func(candidate selectedOffering) bool { return candidate.offering.ID == requested })
			switch {
			case len(wanted) > 0 && (len(accepted) == 0 || !requestedFits):
				return executor.serviceQuestion(ctx, command, capability, source, asset, wanted, false, nil, candidates)
			case requested == "" && len(mentions.named) > 0:
				// The services the person named are the only candidates.
				candidates = accepted
			}
		}
		if requested == "" && allCharge(candidates) {
			// Before the questions about the model and the service: a yes or a
			// pick for the whole split model could not run (#1466).
			if text := executor.splitSourceQuestion(ctx, command, arguments, source); text != "" {
				return asking(executor.reject(command, text))
			}
		}
		if requested == "" && len(mentions.named) == 0 {
			// #839: the provider that made the model runs the step; with no
			// service of it, ask on one explanation card instead of running
			// another provider's. A named service or an offering_id skips this.
			same, none := executor.sourceProviderCandidates(processing, capability, source, candidates)
			if none {
				// Ask about the model before asking about the service.
				if slices.ContainsFunc(candidates, func(c selectedOffering) bool { return chargesForModel(c.offering) }) {
					if question := executor.sourceConfirmation(ctx, command, arguments, source, capability,
						executor.wantedServices(capability, requested, mentions)); question != nil {
						return executor.confirmSource(command, question)
					}
				}
				offerings := make([]generation.Offering, 0, len(candidates))
				for _, candidate := range candidates {
					offerings = append(offerings, candidate.offering)
				}
				return executor.askSourceProviderChoice(ctx, command, capability, -1, offerings, func(offering generation.Offering) json.RawMessage {
					return withArguments(executor.cardArguments(ctx, command, source), func(values map[string]any) {
						delete(values, choice.DefaultArgument)
						values[choice.OfferingArgument] = string(offering.ID)
					})
				})
			}
			candidates = same
		}
		if requested == "" && len(candidates) > 1 && slices.ContainsFunc(candidates, func(c selectedOffering) bool { return chargesForModel(c.offering) }) {
			// Ask about the model before asking about the service.
			if question := executor.sourceConfirmation(ctx, command, arguments, source, capability,
				executor.wantedServices(capability, requested, mentions)); question != nil {
				return executor.confirmSource(command, question)
			}
		}
		switch {
		case requested != "":
			for _, candidate := range candidates {
				if candidate.offering.ID == requested {
					chosen, found = candidate, true
				}
			}
			if !found {
				return executor.unknownService(command, executor.fillText(command, choice.UnknownOffering, "{step}", string(capability)), requested)
			}
		case len(candidates) > 1 && !useDefault && executor.choices != nil:
			offerings := make([]generation.Offering, 0, len(candidates))
			for _, candidate := range candidates {
				offerings = append(offerings, candidate.offering)
			}
			return executor.askChoice(ctx, command, capability, -1, offerings,
				func(offering generation.Offering) json.RawMessage {
					return withArguments(executor.cardArguments(ctx, command, source), func(values map[string]any) {
						delete(values, choice.DefaultArgument)
						values[choice.OfferingArgument] = string(offering.ID)
					})
				},
				withArguments(executor.cardArguments(ctx, command, source), func(values map[string]any) {
					delete(values, choice.OfferingArgument)
					values[choice.DefaultArgument] = true
				}))
		case len(candidates) > 0:
			chosen, found = candidates[0], true
		}
		if found && (requested != "" || useDefault) {
			executor.settleChoice(ctx, command, capability, -1, chosen.offering.ID, useDefault)
		}
	}
	var skippedFormats []string
	var kernelRefusal *generation.Error
	if !found && choice == nil {
		bound, err := executor.bindableOffering(ctx, owner, capability, source, asset, processing, arguments)
		if err != nil {
			return chat.ToolResult{NoSubmission: true}, err
		}
		chosen, skippedFormats, found = bound.chosen, bound.skipped, bound.found
		kernelRefusal = bound.refused
	}
	if found && !allFormats {
		allFormats = executor.wholeRunProvides(chosen.offering.ID, processing, arguments)
	}
	if !found {
		if len(skippedFormats) > 0 && messages.FormatUnavailable != "" {
			// The model binds only converters fixed to another format (#1048).
			return executor.reject(command, executor.fillText(command, messages.FormatUnavailable,
				"{format}", rawString(arguments[processing.DeliveryFormatArgument]),
				"{formats}", strings.Join(skippedFormats, ", ")))
		}
		if kernelRefusal != nil {
			// Every service that takes the model was refused by the kernel's
			// check (#1060): tell the person why, not a question about
			// another model or a list of formats nothing can deliver.
			if result, refusedInput := executor.inputRefusal(command, kernelRefusal); refusedInput {
				return result, nil
			}
		}
		available, expired := false, false
		for _, offering := range executor.gateway.Offerings(capability) {
			if offering.Enabled && executor.gateway.OfferingAvailable(offering.ID) {
				available = true
				_, bindErr := generation.BindModelSource(offering, source, asset, processing.SourceVariantPreference)
				expired = expired || errors.Is(bindErr, generation.ErrSourceExpired)
			}
		}
		if available {
			if text := executor.noServiceText(ctx, command, capability, source, asset); text != "" {
				return executor.reject(command, text)
			}
			return executor.reject(command, sourceIncompatibleText(messages, capability, expired, executor.localizeText(command)))
		}
		return executor.reject(command, executor.fillText(command, messages.NoOffering, "{step}", string(capability)))
	}
	if bills(chosen.offering) {
		if processing.Messages.Service != nil && mentions.any() && !mentions.allows(chosen.offering.ID) {
			// #321 G: the person named another service, or declined this one.
			wanted := executor.wantedServices(capability, "", mentions)
			compatible := executor.compatibleOfferings(capability, source, asset, processing)
			return executor.serviceQuestion(ctx, command, capability, source, asset, wanted, mentions.declined[chosen.offering.ID],
				&chosen.offering, compatible)
		}
	}
	if chargesForModel(chosen.offering) {
		if text := executor.splitSourceQuestion(ctx, command, arguments, source); text != "" {
			return asking(executor.reject(command, text))
		}
		var wanted []generation.Offering
		if processing.Messages.Service != nil {
			requested := generation.OfferingID("")
			if choice != nil {
				requested = generation.OfferingID(rawString(arguments[choice.OfferingArgument]))
			}
			wanted = executor.wantedServices(capability, requested, mentions)
		}
		if question := executor.sourceConfirmation(ctx, command, arguments, source, capability, wanted); question != nil {
			return executor.confirmSource(command, question)
		}
	}
	input := map[string]any{chosen.binding.Parameter: chosen.binding.Value}
	if raw, present := arguments[processing.PromptArgument]; present && processing.PromptArgument != "" {
		parameter, ok := semanticParameter(chosen.offering, generation.SemanticPrompt)
		if !ok {
			return executor.reject(command, executor.fillText(command, messages.ArgumentUnsupported, "{argument}", processing.PromptArgument))
		}
		input[parameter.Name] = rawString(raw)
	}
	// A style reference must be asked for (by index or by the UI selection):
	// an image that merely sits in the current turn is not one, because it
	// would silently turn a text-prompt step into a conflicting two-input one.
	_, referenceAsked := arguments[processing.ReferenceArgument]
	_, handlesAsked := arguments[executor.chat.Context.ReferenceHandlesArgument]
	selectedInUI := len(command.Options.ReferenceImageIndices) > 0
	if processing.StepArgument != "" && !referenceAsked && !handlesAsked {
		// A multi-step tool (process_model) takes a picture only selected in
		// the UI just for a step whose service declares a reference image
		// (#187 D); a remesh is not refused because a picture is selected.
		if _, declares := semanticParameter(chosen.offering, generation.SemanticReferenceImage); !declares {
			selectedInUI = false
		}
	}
	// A service that requires its reference image (Hyper3D texture, Bang of a
	// local model) takes the one image of this turn or of the selection even
	// when the call did not name it; with none or several it asks the person
	// instead of freezing a step the kernel would refuse (#92).
	referenceParameter, declaresReference := semanticParameter(chosen.offering, generation.SemanticReferenceImage)
	referenceRequired := declaresReference && referenceParameter.Required && processing.ReferenceArgument != ""
	var used referenceUse
	if processing.ReferenceArgument != "" && (referenceAsked || handlesAsked || selectedInUI || referenceRequired) {
		urls, err := executor.selectReferencesBy(command, arguments, processing.ReferenceArgument)
		if err != nil {
			return executor.reject(command, err.Error())
		}
		if referenceRequired && (len(urls) == 0 || (len(urls) > 1 && referenceParameter.Type == "asset")) {
			return asking(executor.reject(command, messages.ReferenceRequired))
		}
		if len(urls) > 0 {
			parameter, ok := semanticParameter(chosen.offering, generation.SemanticReferenceImage)
			if !ok || (parameter.Type == "asset" && len(urls) != 1) {
				return executor.reject(command, messages.ReferenceUnsupported)
			}
			assets, err := executor.references.Resolve(ctx, references.ReferenceScope{
				Owner: owner, SessionID: command.SessionID, ProjectID: command.Options.ProjectID,
				AssetListItemID:     command.Options.AssetListItemID,
				AssetListReferences: command.Options.AssetListReferences,
			}, urls)
			if result, refused := executor.inputRefusal(command, err); refused {
				return result, nil
			}
			if err != nil || len(assets) == 0 {
				return executor.reject(command, messages.ReferenceUnsupported)
			}
			used.Board = executor.boardAssets(command, arguments, urls, assets)
			if parameter.Type == "asset" {
				input[parameter.Name] = assets[0]
			} else {
				input[parameter.Name] = assets
			}
		}
	}
	if rejection := executor.applyProcessingParameterArguments(command, chosen, processing, arguments, input, allFormats); rejection != nil {
		return executor.reject(command, rejection.message)
	}
	// #250: retexture may carry the session's style picture when it accepts a
	// reference image and the step did not name one. The style text never goes
	// into a 3D prompt; a skipped picture is reported in the result's warning.
	styleNote, styleReferences, styleErr := executor.processingStyleReference(ctx, command, capability, chosen.offering, input)
	if styleErr != nil {
		return executor.reject(command, executor.chat.StyleLock.UnsupportedNote)
	}
	// #240: the initial submission path reports the project assets whose
	// pictures the style reference really carried, like the observation path
	// does for a recovered or detached step.
	styleSources := executor.projectStyleSources(command, styleReferences)
	// #129: the session purpose's budget fills the bounded parameters this
	// call left unset, as it does for the generation tools.
	current, err := rawInput(input)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	executor.applyPurposeValues(command, chosen.offering, current, false)
	for name, value := range current {
		if _, set := input[name]; set {
			continue
		}
		var decoded any
		if err := json.Unmarshal(value, &decoded); err != nil {
			return chat.ToolResult{NoSubmission: true}, err
		}
		input[name] = decoded
	}
	// #249: a processing step follows the Schema's over-limit policy for its
	// prompt, like every generation tool. The processing path must never cut
	// the prompt itself and then submit: over_limit=refuse stops here, before
	// PrepareInput, so no Task exists and nothing is charged.
	promptTrace, refusal, refused := executor.applyProcessingPromptLength(command, chosen.offering, input)
	if refused {
		return refusal, nil
	}
	if gaps := executor.inputGaps(command, chosen.offering, input); len(gaps) > 0 {
		return executor.reject(command, executor.fillText(command, messages.InvalidInput, "{detail}", strings.Join(gaps, "; ")))
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	prompt := ""
	if promptTrace != nil {
		prompt = promptTrace.Final
	}
	// #246: a paid correction counts against the result it changes. The
	// operation freezes that source Task, so the count is taken on the path
	// that really submits the step (the turn or a later detached approval),
	// never when a bound grant is merely observed again.
	result, err := executor.prepareAgentOperation(ctx, command, capability, chosen.offering, encoded, prompt,
		command.IdempotencyKey(), used, referenceSelection{}, nil, nil, string(source.ID), observe, promptTrace, styleSources)
	result = executor.attachProcessingReferenceNote(command.Tool, styleNote, result)
	return executor.processingOutcome(command, result, err, executor.inputShape(command, input))
}

// applyProcessingParameterArguments maps the tool arguments declared in
// parameter_arguments onto the chosen Offering's parameters. Source and
// extra-credit consent parameters are never settable from a tool argument.
func (executor *Executor) applyProcessingParameterArguments(
	command chat.ToolCommand, chosen selectedOffering, processing *catalog.ChatToolProcessingSchema,
	arguments map[string]json.RawMessage, input map[string]any, allFormats bool,
) *processingRejection {
	messages := processing.Messages
	declared := make(map[string]generation.Parameter, len(chosen.offering.Parameters))
	for _, parameter := range chosen.offering.Parameters {
		declared[parameter.Name] = parameter
	}
	names := make([]string, 0, len(arguments))
	for argument := range arguments {
		names = append(names, argument)
	}
	sort.Strings(names)
	for _, argument := range names {
		parameterName, mapped := processing.ParameterArguments[argument]
		if !mapped || (allFormats && argument == processing.DeliveryFormatArgument) {
			// A whole-run conversion route already delivers the requested
			// format among all it provides (#330).
			continue
		}
		parameter, ok := declared[parameterName]
		if !ok {
			return &processingRejection{message: executor.fillText(command, messages.ArgumentUnsupported, "{argument}", argument)}
		}
		if _, isSource := schema.SourceParameterRole(parameter); isSource {
			return &processingRejection{message: executor.fillText(command, messages.ArgumentUnsupported, "{argument}", argument)}
		}
		// Consent to extra credits comes from the approval of the frozen step
		// (prepareAgentOperation); no tool argument may set it, whatever the
		// Schema maps.
		if parameterName == chosen.offering.ExtraConsentParameter() {
			return &processingRejection{message: executor.fillText(command, messages.ArgumentUnsupported, "{argument}", argument)}
		}
		var value any
		if err := json.Unmarshal(arguments[argument], &value); err != nil {
			return &processingRejection{message: executor.fillText(command, messages.InvalidInput, "{detail}", argument)}
		}
		// A converter's fixed target must not replace an explicitly requested
		// format. Keep fixed quality policy elsewhere, and do not select a
		// different (potentially paid) route as a side effect of this check.
		if fixedFormat, conflicts := fixedFormatConflict(chosen.offering, parameterName,
			argument == processing.DeliveryFormatArgument, value); conflicts {
			return &processingRejection{message: executor.fillText(command, messages.InvalidInput, "{detail}",
				executor.formatRefusal(command, chosen.offering, fixedFormat))}
		} else if fixedFormat != "" {
			// The same format in another case: freeze the declared value.
			value = fixedFormat
		}
		input[parameterName] = value
	}
	return nil
}

// executeMultiSourceProcessing submits a step whose source is an asset-array
// (local model merge): every named file must be a saved model of a succeeded
// Task of this same session. The source count and per-file limits come from
// the Offering's own source parameter; the kernel resolves and checks the
// assets again before freezing the step.
func (executor *Executor) executeMultiSourceProcessing(
	ctx context.Context, command chat.ToolCommand, capability generation.Capability,
	arguments map[string]json.RawMessage, observe func(chat.ToolObservation) error,
) (chat.ToolResult, error) {
	processing := command.Tool.Processing
	messages := processing.Messages
	if capability != generation.ModelMerge {
		return executor.reject(command, executor.fillText(command, messages.ArgumentUnsupported, "{argument}", processing.SourceAssetsArgument))
	}
	for _, argument := range []string{processing.SourceTaskArgument, processing.SourceAssetArgument} {
		if argument == "" {
			continue
		}
		if _, present := arguments[argument]; present {
			return executor.reject(command, executor.fillText(command, messages.ArgumentUnsupported, "{argument}", argument))
		}
	}
	choice := processing.Choice
	requestedOffering := generation.OfferingID("")
	useDefault := false
	if choice != nil {
		requestedOffering = generation.OfferingID(rawString(arguments[choice.OfferingArgument]))
		useDefault = rawBool(arguments[choice.DefaultArgument])
	}
	candidates := executor.multiSourceOfferings(capability)
	var chosen selectedOffering
	found := false
	if requestedOffering != "" {
		for _, candidate := range candidates {
			if candidate.ID == requestedOffering {
				chosen, found = selectedOffering{offering: candidate}, true
			}
		}
		if !found {
			return executor.unknownService(command, executor.fillText(command, choice.UnknownOffering, "{step}", string(capability)), requestedOffering)
		}
	}
	if !found && len(candidates) > 1 && !useDefault && executor.choices != nil {
		return executor.askChoice(ctx, command, capability, -1, candidates,
			func(offering generation.Offering) json.RawMessage {
				return withArguments(command.Call.Arguments, func(values map[string]any) {
					delete(values, choice.DefaultArgument)
					values[choice.OfferingArgument] = string(offering.ID)
				})
			},
			withArguments(command.Call.Arguments, func(values map[string]any) {
				delete(values, choice.OfferingArgument)
				values[choice.DefaultArgument] = true
			}))
	}
	if !found && len(candidates) > 0 {
		chosen, found = selectedOffering{offering: candidates[0]}, true
	}
	if !found {
		return executor.reject(command, executor.fillText(command, processing.Messages.NoOffering, "{step}", string(capability)))
	}
	if choice != nil && (requestedOffering != "" || useDefault) {
		executor.settleChoice(ctx, command, capability, -1, chosen.offering.ID, useDefault)
	}
	sourceParameter, ok := multiSourceParameter(chosen.offering)
	if !ok {
		return executor.reject(command, executor.fillText(command, messages.NoOffering, "{step}", string(capability)))
	}
	var requestedAssets []string
	if err := json.Unmarshal(arguments[processing.SourceAssetsArgument], &requestedAssets); err != nil {
		return executor.reject(command, executor.fillText(command, messages.InvalidInput, "{detail}", "source_assets must be an array of model asset IDs"))
	}
	minimum := sourceParameter.MinItems
	if minimum < 1 {
		minimum = 1
	}
	countText := func() string {
		detail := fmt.Sprintf("source_assets must contain between %d and %d model files", minimum, sourceParameter.MaxItems)
		if sourceParameter.MaxItems <= 0 {
			detail = fmt.Sprintf("source_assets must contain at least %d model files", minimum)
		}
		return executor.fillText(command, messages.InvalidInput, "{detail}", detail)
	}
	outside := func(count int) bool {
		return count < minimum || sourceParameter.MaxItems > 0 && count > sourceParameter.MaxItems
	}
	// One handle of a split model may stand for enough files (#1473).
	if outside(len(requestedAssets)) && !(len(requestedAssets) == 1 && strings.HasPrefix(strings.TrimSpace(requestedAssets[0]), "@")) {
		return executor.reject(command, countText())
	}
	seen := make(map[string]bool, len(requestedAssets))
	ids := make([]string, 0, len(requestedAssets))
	for _, value := range requestedAssets {
		id := strings.TrimSpace(value)
		if id == "" || seen[id] {
			return executor.reject(command, executor.fillText(command, messages.InvalidInput, "{detail}", "source_assets must name distinct non-empty model asset IDs"))
		}
		seen[id] = true
		ids = append(ids, id)
	}
	// A merge may draw from several finished tasks, so scan the same bounded
	// window list_session_models uses, not only its display limit. A converted
	// file is a legitimate merge source, so conversions stay in the candidates.
	tasks, err := executor.sessionSourceTasks(ctx, command.OwnerID, command.SessionID, sessionTaskMaxPages*sessionTaskPageSize)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	owned := make(map[string]generation.Asset)
	for _, task := range tasks {
		for _, asset := range task.Assets {
			if asset.Role == modelRole && asset.StorageKey != "" {
				owned[string(asset.ID)] = asset
			}
		}
	}
	ids, unresolved, err := executor.mergeSources(ctx, command, ids, owned)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	if unresolved != "" {
		return executor.reject(command, unresolved)
	}
	if outside(len(ids)) {
		return executor.reject(command, countText())
	}
	if len(slices.Compact(slices.Sorted(slices.Values(ids)))) != len(ids) {
		return executor.reject(command, executor.fillText(command, messages.InvalidInput, "{detail}", "source_assets must name distinct non-empty model asset IDs"))
	}
	for _, id := range ids {
		asset, exists := owned[id]
		if !exists {
			return executor.reject(command, messages.SourceNotFound)
		}
		if len(sourceParameter.MediaTypes) > 0 && !slices.Contains(sourceParameter.MediaTypes, asset.MediaType) ||
			sourceParameter.MaxBytes > 0 && asset.Size > sourceParameter.MaxBytes {
			return executor.reject(command, executor.fillText(command, messages.SourceIncompatible, "{step}", string(capability)))
		}
	}
	input := map[string]any{sourceParameter.Name: ids}
	if rejection := executor.applyProcessingParameterArguments(command, chosen, processing, arguments, input, false); rejection != nil {
		return executor.reject(command, rejection.message)
	}
	// #249: the same Schema over-limit policy applies to every processing
	// path, including one whose prompt came from a mapped parameter argument.
	promptTrace, refusal, refused := executor.applyProcessingPromptLength(command, chosen.offering, input)
	if refused {
		return refusal, nil
	}
	if gaps := executor.inputGaps(command, chosen.offering, input); len(gaps) > 0 {
		return executor.reject(command, executor.fillText(command, messages.InvalidInput, "{detail}", strings.Join(gaps, "; ")))
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return chat.ToolResult{NoSubmission: true}, err
	}
	prompt := ""
	if promptTrace != nil {
		prompt = promptTrace.Final
	}
	result, err := executor.prepareAgentOperation(ctx, command, capability, chosen.offering, encoded, prompt,
		command.IdempotencyKey(), referenceUse{}, referenceSelection{}, nil, nil, "", observe, promptTrace, nil)
	return executor.processingOutcome(command, result, err, executor.inputShape(command, input))
}

// mergeSources turns what a merge names into asset IDs (#1473): a saved asset
// stays as it is; a model handle, a part (@model2#3) or a Task ID is resolved like
// any other source, a split result as a whole into all its parts. Files found this
// way are added to owned. refused is the text for a name that does not resolve.
func (executor *Executor) mergeSources(ctx context.Context, command chat.ToolCommand, names []string,
	owned map[string]generation.Asset) (ids []string, refused string, err error) {
	config := command.Tool.Processing
	for _, name := range names {
		if _, saved := owned[name]; saved {
			ids = append(ids, name)
			continue
		}
		source, file, rejection, err := executor.resolveModelSource(ctx, command, name, "", modelSourceContract{
			VariantPreference: config.SourceVariantPreference, SourceRequired: config.Messages.SourceRequired,
			SourceNotFound: config.Messages.SourceNotFound, SourceNotReady: config.Messages.SourceNotReady})
		if err != nil {
			return nil, "", err
		}
		if rejection != nil {
			return nil, rejection.message, nil
		}
		files := []generation.AssetID{file}
		_, _, _, isPart := executor.partToken(name)
		// The selection may be one later part of a split model (@selected).
		if parts := splitParts(source); !isPart && len(parts) > 0 && file == parts[0].ID {
			files = files[:0]
			for _, part := range parts {
				files = append(files, part.ID)
			}
		}
		for _, asset := range source.Assets {
			if slices.Contains(files, asset.ID) {
				owned[string(asset.ID)] = asset
			}
		}
		for _, id := range files {
			ids = append(ids, string(id))
		}
	}
	return ids, "", nil
}

// multiSourceParameter is the Offering's asset-array source parameter.
func multiSourceParameter(offering generation.Offering) (generation.Parameter, bool) {
	for _, parameter := range offering.Parameters {
		role, isSource := schema.SourceParameterRole(parameter)
		if isSource && role == schema.SemanticSourceAsset && parameter.Type == "asset-array" {
			return parameter, true
		}
	}
	return generation.Parameter{}, false
}

// multiSourceOfferings lists the available Offerings of a multi-source step.
// The person's explicit choice, then a choice card, then Schema order decide
// among them, exactly like the single-source path.
func (executor *Executor) multiSourceOfferings(capability generation.Capability) []generation.Offering {
	candidates := make([]generation.Offering, 0, 1)
	for _, offering := range executor.gateway.Offerings(capability) {
		if !offering.Enabled || !executor.gateway.OfferingAvailable(offering.ID) {
			continue
		}
		if _, ok := multiSourceParameter(offering); ok {
			candidates = append(candidates, offering)
		}
	}
	return candidates
}

// processingOutcome reports a step the kernel or the Provider refused before
// anything was submitted with its public reason, and logs it (#321 A). A
// Provider that is only temporarily unable (no room for the upload copy, a
// stored file it cannot read) says so, so the Agent neither blames the model
// nor invents a cause. A diagnostic-only kernel Detail is replaced by the
// public invalid-parameters copy.
func (executor *Executor) processingOutcome(command chat.ToolCommand, result chat.ToolResult, err error, sent string) (chat.ToolResult, error) {
	messages := command.Tool.Processing.Messages
	var domainError *generation.Error
	if err != nil && result.NoSubmission && errors.As(err, &domainError) {
		if message, ok := executor.modelInputDetail(command, err); ok {
			return executor.rejectBecause(command, message, err)
		}
		if softProcessingRejection(domainError.Code) {
			// The sent field names and types (never values) let the Agent
			// compare them with the Offering's declared inputs (#92).
			detail := executor.refusalDetail(command, err, domainError.Detail)
			if sent != "" {
				detail += " (" + sent + ")"
			}
			return executor.rejectBecause(command, executor.fillText(command, messages.InvalidInput, "{detail}", detail), err)
		}
		if domainError.Code == generation.ErrUnavailable {
			// A temporary server condition is still Schema copy when the
			// Provider supplied a refusal: say it in the turn's language. The
			// Provider diagnostic remains the fallback, never a generic text.
			if reason := generation.UserFacingError(err); reason != nil {
				return executor.rejectBecause(command, reason.LocalizedDetailBy(executor.localizeMessage(command), executor.localizeText(command)), err)
			}
			if reason := providerSafeDetail(err); reason != "" {
				return executor.rejectBecause(command, executor.localized(command, reason), err)
			}
		}
	}
	if err == nil && result.NoSubmission && result.Error != "" && !result.Suspend {
		executor.logger.Warn("agent tool call refused", "tool", command.Tool.Name, "call_id", command.Call.ID,
			"owner_id", command.OwnerID, "session_id", command.SessionID, "reason", result.Error)
	}
	return result, err
}

func softProcessingRejection(code generation.ErrorCode) bool {
	return code == generation.ErrInvalidInput || code == generation.ErrInvalidCapability ||
		code == generation.ErrUnknownOffering || code == generation.ErrNoOffering
}

func semanticParameter(offering generation.Offering, semantic generation.ParameterSemantic) (generation.Parameter, bool) {
	for _, parameter := range offering.Parameters {
		if parameter.Semantic == semantic {
			return parameter, true
		}
	}
	return generation.Parameter{}, false
}

// modelSourceContract names the arguments that choose a model and the texts
// of a refusal. Processing tools and the read-only model review tools share
// the same owner, session and model-file checks.
type modelSourceContract struct {
	VariantPreference []string
	SourceRequired    string
	SourceNotFound    string
	SourceNotReady    string
	// SourceNotModel optionally distinguishes an explicit asset that belongs
	// to the task but is not one of its saved model files. Empty reports it
	// like a missing one.
	SourceNotModel string
}

// resolveProcessingSource finds the owner's succeeded task of this very
// session (and, when asked, one of its saved model files). A task of another
// owner or session is reported exactly like a missing one.
func (executor *Executor) resolveProcessingSource(
	ctx context.Context, command chat.ToolCommand, arguments map[string]json.RawMessage,
) (generation.Task, generation.AssetID, *processingRejection, error) {
	processing := command.Tool.Processing
	assetID := ""
	if processing.SourceAssetArgument != "" {
		assetID = rawString(arguments[processing.SourceAssetArgument])
	}
	return executor.resolveModelSource(ctx, command,
		rawString(arguments[processing.SourceTaskArgument]), assetID,
		modelSourceContract{
			VariantPreference: processing.SourceVariantPreference,
			SourceRequired:    processing.Messages.SourceRequired,
			SourceNotFound:    processing.Messages.SourceNotFound,
			SourceNotReady:    processing.Messages.SourceNotReady,
		})
}

// resolveModelSource is the shared source resolution of the processing and
// model review tools.
func (executor *Executor) resolveModelSource(
	ctx context.Context, command chat.ToolCommand, taskID, assetID string, contract modelSourceContract,
) (generation.Task, generation.AssetID, *processingRejection, error) {
	explicitAsset, calledTask := assetID != "", taskID
	notFound := &processingRejection{message: contract.SourceNotFound}
	policy := executor.handlePolicy()
	// A chat handle names a model, not one of its files: the file it recorded
	// is whichever the result listed first (a 3MF package, say). The source
	// file is then chosen like the stage and the 加工 panel choose it (#321 B).
	handleNamesModel := false
	part := 0
	partToken := ""
	if policy.Enabled() {
		handleToken := taskID
		// @modelN#k names the k-th part of a split result: the saved model
		// asset of that Task whose role ordinal is k. <task id>#k is the same
		// part of a model without a handle (#1466).
		whole, kind, ordinal, isPart := executor.partToken(taskID)
		if isPart {
			if kind != chat.AttachmentKindModel || assetID != "" {
				return generation.Task{}, "", notFound, nil
			}
			handleToken, part, partToken = whole, ordinal, taskID
			taskID = whole
		}
		// A model handle (or the selection alias) stands for the Task of a
		// model the server recorded for this session. The Task is still
		// checked below like one named by ID.
		if _, _, isHandle := policy.Parse(handleToken); isHandle || policy.IsSelectionAlias(handleToken) {
			handleNamesModel = part == 0 && assetID == "" && !policy.IsSelectionAlias(handleToken)
			resolved, err := policy.ResolveHandles(command.ReferenceHistory(), command.Options.Selection,
				[]string{handleToken}, chat.AttachmentKindModel)
			if err != nil || len(resolved) == 0 {
				token := handleToken
				reason := "unknown"
				var unknown *chat.UnknownHandleError
				if errors.As(err, &unknown) {
					reason = unknown.Reason
				}
				return generation.Task{}, "", &processingRejection{
					message: executor.handleFailure(command, &chat.UnknownHandleError{Handle: token, Reason: reason}).Error(),
				}, nil
			}
			taskID = resolved[0].Attachment.TaskID
			if part == 0 && assetID == "" {
				assetID = resolved[0].Attachment.AssetID
			}
		}
		if taskID == "" && assetID == "" {
			// "This model": the call names nothing, so the model the person
			// named, or else the selected one, is the source.
			taskID, assetID = executor.unnamedModelSource(ctx, command)
		}
	}
	if taskID == "" && assetID == "" {
		return generation.Task{}, "", &processingRejection{message: contract.SourceRequired}, nil
	}
	var task generation.Task
	if taskID == "" {
		// An explicit asset reference may name a converted file, so conversions
		// stay among the candidates here (#458).
		tasks, err := executor.sessionSourceTasks(ctx, command.OwnerID, command.SessionID,
			executor.chat.Agent.MaxListedModels)
		if err != nil {
			return generation.Task{}, "", nil, err
		}
		for _, candidate := range tasks {
			for _, asset := range candidate.Assets {
				if string(asset.ID) == assetID {
					task = candidate
				}
			}
		}
		if task.ID == "" {
			return generation.Task{}, "", notFound, nil
		}
	} else {
		var err error
		task, err = executor.gateway.Get(ctx, generation.OwnerID(command.OwnerID), generation.TaskID(taskID))
		if generation.IsCode(err, generation.ErrNotFound) || generation.IsCode(err, generation.ErrForbidden) {
			return generation.Task{}, "", notFound, nil
		}
		if err != nil {
			return generation.Task{}, "", nil, err
		}
		if string(task.OwnerID) != command.OwnerID || !executor.taskInSession(ctx, command.OwnerID, command.SessionID, task) || task.ID != generation.TaskID(taskID) {
			return generation.Task{}, "", notFound, nil
		}
	}
	if task.State != generation.TaskSucceeded || !hasSavedModel(task) {
		return generation.Task{}, "", &processingRejection{message: contract.SourceNotReady}, nil
	}
	if part > 0 {
		assetID = ""
		for _, asset := range task.Assets {
			if asset.Ordinal == part && asset.Role == modelRole && asset.StorageKey != "" {
				assetID = string(asset.ID)
				break
			}
		}
		if assetID == "" {
			return generation.Task{}, "", &processingRejection{
				message: executor.handleFailure(command, &chat.UnknownHandleError{Handle: partToken, Reason: "unknown"}).Error(),
			}, nil
		}
	}
	if !explicitAsset && policy.IsSelectionAlias(calledTask) {
		// The conversation records a split model with its first file; the
		// selection may be another part of it (#1466).
		if selected, asset := selectedModelTask(command); selected == string(task.ID) && assetPart(task, asset) > 1 {
			assetID = asset
		}
	}
	if handleNamesModel || assetID == "" {
		// A model named without one of its files is its main model (#326):
		// the file the stage shows and the 加工 panel binds, never an
		// attachment the result happened to list first.
		assetID = string(preferredModelAsset(task, contract.VariantPreference))
	}
	if assetID != "" {
		owned := false
		for _, asset := range task.Assets {
			owned = owned || (string(asset.ID) == assetID && asset.Role == modelRole && asset.StorageKey != "")
		}
		if !owned {
			if explicitAsset && contract.SourceNotModel != "" {
				return generation.Task{}, "", &processingRejection{
					message: fill(contract.SourceNotModel, "{asset}", string(assetID)),
				}, nil
			}
			return generation.Task{}, "", notFound, nil
		}
	}
	return task, generation.AssetID(assetID), nil, nil
}

// preferredModelAsset is the main model file of a task
// (generation.PrimaryModelAsset): what a source binds when only the model is
// named, the file the stage shows and the 加工 panel binds.
func preferredModelAsset(task generation.Task, prefer []string) generation.AssetID {
	primary, _ := generation.PrimaryModelAsset(task, prefer)
	return primary.ID
}

// publicModelFormats lists the distinct public formats of the model files a task
// delivered (#326: never the Provider's result field names).
func (executor *Executor) publicModelFormats(task generation.Task) []string {
	formats := []string{}
	for _, asset := range task.Assets {
		if asset.Role != modelRole || asset.StorageKey == "" {
			continue
		}
		if format := executor.publicFormat(asset); format != "" && !slices.Contains(formats, format) {
			formats = append(formats, format)
		}
	}
	return formats
}

// publicFormat names a saved model file by the Schema's public format
// (model_delivery formats); "" when it has none.
func (executor *Executor) publicFormat(asset generation.Asset) string {
	format, _ := executor.modelDelivery.FormatOf(asset.Role, asset.Variant, asset.MediaType)
	return format
}

// sourcePreference is the Schema's saved-model variant preference of the
// processing tools (GLB first in the shipped Schema).
func (executor *Executor) sourcePreference() []string {
	for _, tool := range executor.chat.Tools {
		if tool.Processing != nil && len(tool.Processing.SourceVariantPreference) > 0 {
			return tool.Processing.SourceVariantPreference
		}
	}
	return nil
}
