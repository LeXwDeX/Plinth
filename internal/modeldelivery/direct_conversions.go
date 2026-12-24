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
// files, holds its formats against a second run. The platform does not pay
// again by itself for a format that a failed one may have been charged for (an
// ambiguous failure, or none at all, #478) or reports a charge for (#1329),
// that a charged, succeeded one could not save (#1337), or that a canceled one
// may have been charged for (#1345). A person may still convert each of them
// again, told what the last run cost or may have cost (#1398). Only the formats
// the run was asked for count, and only a conversion whose frozen source is
// this exact Task; the source Task's own files stay ahead of every conversion.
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
				// A definite failure without a charge proves that nothing was
				// paid: its formats stay missing and convertible.
				s.keepDirectCharge(ctx, v, task, s.withoutLeftOut(s.convertedFormats(task), task.Offering, task.Input))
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
// one that succeeded without saving the file or was canceled. charged is a known
// charge, unconfirmed a run that only may have been charged and names no price
// (#1398). fetch is set while the result can still be fetched for free.
type directCharge struct {
	taskID      generation.TaskID
	credits     int
	amount      *schema.NativeAmount
	failed      bool
	canceled    bool
	charged     bool
	unconfirmed bool
	fetch       bool
}

// keepCharge keeps the charge a person has to know most about for each format
// (rank): one that can still be fetched for free, then one with a known price,
// then one that may have been charged. Listings are newest first, so among
// equals the last run stays.
func (v view) keepCharge(formats []string, charge directCharge) {
	for _, format := range formats {
		if last, kept := v.lastCharge[format]; !kept || charge.rank() > last.rank() {
			v.lastCharge[format] = charge
		}
	}
}

// keepDirectCharge records that the Task was, or may have been, charged for
// formats it did not deliver, and at what price (#1345): the platform does not
// pay for them again, and the row that offers them names the charge. A failed
// Task was charged when it reports so or its provider had finished, the judgment
// refetchOf makes for a plan's step, and may have been when its failure is
// ambiguous, missing (#478) or leaves the charge open (#1360); a metered one that succeeded always was. One
// that cannot be read may have been charged too, and is kept as chargeErr.
func (s *Service) keepDirectCharge(ctx context.Context, v *view, task generation.Task, formats []string) {
	failed := task.State == generation.TaskFailed
	reported := task.Failure != nil && task.Failure.Charged
	ambiguous := failed && (task.Failure == nil || task.Failure.Ambiguous || task.Failure.ChargeUnconfirmed)
	if !task.Offering.CreditsMetered && !reported {
		return // Free of charge.
	}
	if !failed || reported || ambiguous {
		v.markCharged(formats)
	}
	if v.planTasks[task.ID] {
		return // Its plan names the charge.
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
	}
	switch {
	case charged && err == nil:
		v.markCharged(formats)
		v.keepCharge(formats, directCharge{taskID: task.ID, charged: true, credits: refetch.ChargedCredits, amount: refetch.ChargedAmount, failed: failed, fetch: refetchOpen(refetch)})
	case ambiguous || err != nil:
		v.keepCharge(formats, directCharge{taskID: task.ID, failed: failed, unconfirmed: true})
	}
}

// keepCanceledCharge records what a canceled direct conversion was, or may have
// been, charged for (#1345): its provider can finish and bill a job the platform
// stopped following, so no paid run is started for its formats automatically. A
// free route still may, and the person may convert them again: a proven charge
// is named with its price, a possible one without (#1398). The current run of a
// completion plan is left to that plan, which holds its formats; a step of a
// longer plan holds none and is read like a direct one.
func (s *Service) keepCanceledCharge(ctx context.Context, v *view, task generation.Task, formats []string) {
	if v.planTasks[task.ID] || !task.Offering.CreditsMetered || !v.lacksAny(formats) {
		return
	}
	charge, charged, err := s.canceledRun(ctx, task.OwnerID, task.ID)
	if err != nil {
		v.chargeErr = fmt.Errorf("读取已取消的格式转换任务 %s 的扣费记录: %w", task.ID, err)
	}
	if charged {
		v.markCharged(formats)
		v.keepCharge(formats, charge)
	}
}

// canceledRun reads what a canceled run was, or may have been, charged. It
// reports false when nothing was; one that cannot be read may have been.
func (s *Service) canceledRun(ctx context.Context, owner generation.OwnerID, id generation.TaskID) (directCharge, bool, error) {
	reader, ok := s.gateway.(RefetchReader)
	if !ok {
		return directCharge{}, false, nil
	}
	run, err := reader.RefetchEligibility(ctx, owner, id)
	if generation.IsCode(err, generation.ErrNotFound) {
		return directCharge{}, false, nil
	}
	charge := directCharge{taskID: id, canceled: true}
	switch {
	case err != nil || run.CanceledCharge == generation.CanceledMayBeCharged:
		charge.unconfirmed = true
	case run.CanceledCharge == generation.CanceledCharged:
		charge.charged, charge.credits, charge.amount = true, run.ChargedCredits, run.ChargedAmount
	default:
		return directCharge{}, false, nil
	}
	return charge, true, err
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
