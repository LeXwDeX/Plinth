package modeldelivery

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// directConversions reads the declared conversions the Agent (or any caller
// outside a Processing Plan) started directly for this session (#330): a
// succeeded Task with a READY file of the source Task fills that format, and
// a queued, running or materializing one, or a succeeded one still saving its
// files, holds its formats against a second run. A failed one that may still
// have been charged (an ambiguous failure, or none at all) holds its formats
// the same way, because the money may be gone and the file may still arrive
// upstream (#478); so does one that reports a charge (#1329), which the
// platform must not pay for again by itself. Nor does the platform pay again
// for a format that a charged, succeeded one could not save (#1337), or that a
// canceled one may have been charged for (#1345). A person may still convert
// either format again, told what the last run is known to have cost (#1345). Only a
// conversion whose frozen source is this exact Task counts; the source Task's
// own files stay ahead of every conversion.
func (s *Service) directConversions(ctx context.Context, v *view) error {
	lister, ok := s.gateway.(SessionTaskLister)
	if !ok || v.task.SessionID == "" {
		return nil
	}
	offerings := s.conversionOfferingIDs()
	if len(offerings) == 0 {
		return nil
	}
	scope := generation.OwnTasks(v.task.OwnerID)
	cursor := ""
	for {
		page, err := lister.List(ctx, scope, generation.ListQuery{
			SessionID:   v.task.SessionID,
			OfferingIDs: offerings,
			Cursor:      cursor,
			Limit:       100,
		})
		if err != nil {
			return fmt.Errorf("列出会话的格式转换任务: %w", err)
		}
		for _, summary := range page.Tasks {
			if summary.ID == v.task.ID || summary.OwnerID != v.task.OwnerID || summary.SessionID != v.task.SessionID {
				continue
			}
			// The listing carries no frozen input; only a declared conversion
			// Offering is worth reading in full.
			if !s.ConversionOffering(summary.Offering.ID) {
				continue
			}
			task, err := s.gateway.GetScoped(ctx, scope, summary.ID)
			if err != nil {
				if generation.IsCode(err, generation.ErrNotFound) {
					continue
				}
				return fmt.Errorf("读取会话的格式转换任务 %s: %w", summary.ID, err)
			}
			if task.OwnerID != v.task.OwnerID || task.SessionID != v.task.SessionID ||
				!s.sameConversionSource(task, v.task) {
				continue
			}
			switch task.State {
			case generation.TaskSucceeded:
				classified, _ := s.classify(sortedAssets(task))
				for format, asset := range classified {
					s.keepObtained(v, format, asset, task)
				}
				// A succeeded conversion may still be saving its files as
				// post-success resources (#462): it was paid for, so no second
				// run may be started for them meanwhile (#1337).
				for _, format := range PendingResourceFormats(s.schema, task) {
					if _, taken := v.inFlight[format]; !taken {
						v.inFlight[format] = task
					}
				}
				s.keepDirectCharge(ctx, v, task, s.unsavedFormats(task))
			case generation.TaskQueued, generation.TaskRunning, generation.TaskMaterializing:
				for _, format := range s.convertedFormats(task) {
					if _, taken := v.inFlight[format]; !taken {
						v.inFlight[format] = task
					}
				}
			case generation.TaskFailed:
				// A run that failed ambiguously (or without saying why) may
				// already have been paid for and may still deliver its format
				// upstream: no second run may be started for it (#478). Nor
				// for one that reports its charge (#1329), or whose provider
				// finished before the delivery failed (#1345). Any other
				// definite failure proves it never charged, and its formats
				// stay missing and convertible.
				s.keepDirectCharge(ctx, v, task, s.withoutLeftOut(s.convertedFormats(task), task.Offering, task.Input))
				if task.Failure != nil && !task.Failure.Ambiguous && !task.Failure.Charged {
					break
				}
				for _, format := range s.convertedFormats(task) {
					if _, taken := v.unknown[format]; !taken {
						v.unknown[format] = task
					}
				}
			case generation.TaskCanceled:
				s.keepCanceledCharge(ctx, v, task, s.withoutLeftOut(s.convertedFormats(task), task.Offering, task.Input))
			}
		}
		if page.NextCursor == "" || page.NextCursor == cursor {
			return nil
		}
		cursor = page.NextCursor
	}
}

// directCharge is what a directly started conversion was charged for a format it
// did not deliver, at the price frozen with it. failed tells a failed Task from
// one that succeeded without saving the file or was canceled. fetch is set while
// the result can still be fetched for free.
type directCharge struct {
	taskID  generation.TaskID
	credits int
	amount  *schema.NativeAmount
	failed  bool
	fetch   bool
}

// keepDirectCharge records that the Task was charged for formats it did not
// deliver, and at what price (#1345): the platform does not pay for them again,
// and the step that offers them names the charge. A failed Task was charged when
// it reports so or its provider had finished, the judgment refetchOf makes for a
// plan's step; a metered one that succeeded always was. Listings are newest
// first, so the first one kept is the last charge, unless only an older one can
// still be fetched for free. One that cannot be read is kept as chargeErr: the
// format would otherwise be offered at an ordinary price.
func (s *Service) keepDirectCharge(ctx context.Context, v *view, task generation.Task, formats []string) {
	failed := task.State == generation.TaskFailed
	if v.planTasks[task.ID] {
		if !failed && task.Offering.CreditsMetered {
			v.markCharged(formats)
		}
		return // Its plan names the charge.
	}
	if !task.Offering.CreditsMetered && (task.Failure == nil || !task.Failure.Charged) {
		return // Free of charge.
	}
	if !failed || task.Failure != nil && task.Failure.Charged {
		v.markCharged(formats)
	}
	reader, ok := s.gateway.(RefetchReader)
	if !ok || !v.lacksAny(formats) {
		return
	}
	var refetch generation.RefetchEligibility
	var err error
	charged := true
	if failed {
		refetch, charged, err = s.refetchOf(ctx, task.OwnerID, task.ID)
	} else {
		refetch, err = reader.RefetchEligibility(ctx, task.OwnerID, task.ID)
	}
	if generation.IsCode(err, generation.ErrNotFound) {
		return
	}
	if err != nil {
		v.chargeErr = fmt.Errorf("读取格式转换任务 %s 的扣费记录: %w", task.ID, err)
		return
	}
	if !charged {
		return
	}
	v.markCharged(formats)
	charge := directCharge{taskID: task.ID, credits: refetch.ChargedCredits, amount: refetch.ChargedAmount, failed: failed, fetch: refetchOpen(refetch)}
	for _, format := range formats {
		if last, kept := v.lastCharge[format]; !kept || charge.fetch && !last.fetch {
			v.lastCharge[format] = charge
		}
	}
}

// keepCanceledCharge records what a canceled direct conversion was, or may have
// been, charged for (#1345): its provider can finish and bill a job the platform
// stopped following, so no paid run is started for its formats automatically. A
// free route still may, and the person may convert them again. Only a proven
// charge is named on the step; a possible one has no text there. The current run
// of a completion plan is left to that plan, which holds its formats; a step of
// a longer plan holds none and is read like a direct one.
func (s *Service) keepCanceledCharge(ctx context.Context, v *view, task generation.Task, formats []string) {
	reader, ok := s.gateway.(RefetchReader)
	if !ok || !task.Offering.CreditsMetered || v.planTasks[task.ID] || !v.lacksAny(formats) {
		return
	}
	run, err := reader.RefetchEligibility(ctx, task.OwnerID, task.ID)
	if generation.IsCode(err, generation.ErrNotFound) {
		return
	}
	if err != nil {
		v.chargeErr = fmt.Errorf("读取已取消的格式转换任务 %s 的扣费记录: %w", task.ID, err)
		return
	}
	if run.CanceledCharge == generation.CanceledUncharged {
		return
	}
	v.markCharged(formats)
	if run.CanceledCharge != generation.CanceledCharged {
		return
	}
	for _, format := range formats {
		if _, kept := v.lastCharge[format]; !kept {
			v.lastCharge[format] = directCharge{taskID: task.ID, credits: run.ChargedCredits, amount: run.ChargedAmount}
		}
	}
}

// nameDirectCharge puts the last direct charge of the step's formats on a step
// that offers a paid run and names no charge of its own. A free run keeps only
// the failure: the client reads a named charge as "this charges again". A result
// that can still be fetched for free comes before the other charges, also that
// of an earlier plan, and is offered on a step that has no run of its own, for
// the formats that run was charged for.
func nameDirectCharge(out *Step, v view, metered bool) {
	own := out.ChargedCredits > 0 || out.ChargedAmount != nil
	var named directCharge
	for _, format := range out.Formats {
		charge, ok := v.lastCharge[format]
		if !ok {
			continue
		}
		if out.State == "" && out.PreviousFailure == "" && charge.failed {
			out.PreviousFailure = processing.ReasonTaskFailed
		}
		if metered && (charge.credits > 0 || charge.amount != nil) && (named.taskID == "" || charge.fetch && !named.fetch) {
			named = charge
		}
	}
	free := out.State == "" && named.fetch
	if !own || free {
		out.ChargedCredits, out.ChargedAmount = named.credits, named.amount
	}
	if !free {
		return
	}
	out.ResultTaskID = named.taskID
	out.Refetch = &StepRefetch{Eligible: true}
	for _, format := range out.Formats {
		if v.lastCharge[format].taskID == named.taskID {
			out.Refetch.Formats = append(out.Refetch.Formats, format)
		}
	}
}

// fetchesAll reports a step without a run of its own whose every format can be
// fetched for free from a direct conversion (#1345): completing all formats
// does not pay for it again; its rows offer the refetch.
func (step Step) fetchesAll() bool {
	return step.State == "" && step.Refetch != nil && len(step.Refetch.Formats) == len(step.Formats)
}

// unsavedFormats lists the formats of a succeeded Task whose post-success
// resource ended without a file.
func (s *Service) unsavedFormats(task generation.Task) []string {
	var formats []string
	for key, state := range task.Resources {
		if state.State == generation.ResourcePending || state.State == generation.ResourceReady {
			continue
		}
		if role, scope, _, err := generation.ParseResourceStateKey(key); err == nil {
			formats = append(formats, s.schema.PendingFormats(role, scope)...)
		}
	}
	return formats
}

// conversionOfferingIDs narrows the session listing to declared conversion
// Offerings: a long session cannot turn the format projection into one full
// read per Task.
func (s *Service) conversionOfferingIDs() []generation.OfferingID {
	ids := make([]generation.OfferingID, 0, len(s.schema.Conversions))
	seen := map[generation.OfferingID]bool{}
	for _, conversion := range s.schema.Conversions {
		id := generation.OfferingID(conversion.OfferingID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

// sameConversionSource reports a Task running a declared conversion whose
// frozen input names this exact source: the source Task itself, or one of its
// READY model assets. A conversion of an upload or of another Task is not
// this version's delivery, and neither is a chain of conversions.
func (s *Service) sameConversionSource(task, source generation.Task) bool {
	if !s.IsConversion(task.Offering.ID, task.Input) {
		return false
	}
	var input map[string]json.RawMessage
	if json.Unmarshal(task.Input, &input) != nil {
		return false
	}
	taskID, assetID := conversionSource(task.Offering, input)
	if taskID != "" {
		return taskID == source.ID
	}
	if assetID == "" {
		return false
	}
	for _, asset := range source.Assets {
		if asset.ID == assetID {
			return asset.Role == modelRole && ready(asset)
		}
	}
	return false
}

// convertedFormats lists the formats a directly started Task will deliver.
// A per-format run names one; a whole-run Offering names everything it
// provides.
func (s *Service) convertedFormats(task generation.Task) []string {
	format, ok := s.conversionInput(task.Offering.ID, task.Input)
	if !ok {
		return nil
	}
	if format != "" {
		return []string{format}
	}
	for _, conversion := range s.schema.Conversions {
		if conversion.OfferingID == string(task.Offering.ID) && len(conversion.Provides) > 0 {
			return conversion.Provides
		}
	}
	return nil
}

// conversionSource reads the conversion's frozen source parameter. A Task
// source is the public Task ID; an asset source is the saved model asset of
// the source Task.
func conversionSource(offering generation.Offering, input map[string]json.RawMessage) (generation.TaskID, generation.AssetID) {
	for _, parameter := range offering.Parameters {
		role, isSource := schema.SourceParameterRole(parameter)
		if !isSource {
			continue
		}
		raw, present := input[parameter.Name]
		if !present {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil || value == "" {
			continue
		}
		switch role {
		case schema.SemanticSourceTask:
			return generation.TaskID(value), ""
		case schema.SemanticSourceAsset:
			return "", generation.AssetID(value)
		}
	}
	return "", ""
}

// conversionOfTask names a directly started conversion the way an active plan
// is named, so the row says who converts and what it was estimated at. The
// Task's frozen Offering and NativeQuote are authoritative: a later Catalog
// revision or price must not rewrite the running Task's quote.
func (s *Service) conversionOfTask(task generation.Task) *Conversion {
	offering := task.Offering
	if offering.ID == "" {
		return nil
	}
	return &Conversion{
		OfferingID: offering.ID, ProviderID: offering.ProviderID,
		ProviderName: offering.ProviderName, ProviderShortLabel: offering.ProviderShortLabel,
		EstimatedCredits: offering.EstimateTotalCredits(task.Input),
		CreditsMetered:   offering.CreditsMetered,
		NativeQuote:      task.NativeQuote,
	}
}

// sourceAssetMaxBytes is the largest saved file the Offering's source-asset
// parameters accept: the smallest bound they declare, so a route is judged by
// the parameter the source would actually travel through. Zero means the
// Offering declares no bound (the kernel's own ceiling applies).
func sourceAssetMaxBytes(offering generation.Offering) int64 {
	limit := int64(0)
	for _, parameter := range offering.Parameters {
		role, isSource := schema.SourceParameterRole(parameter)
		if !isSource || role != schema.SemanticSourceAsset {
			continue
		}
		if parameter.MaxBytes <= 0 {
			continue
		}
		if limit == 0 || parameter.MaxBytes < limit {
			limit = parameter.MaxBytes
		}
	}
	return limit
}
