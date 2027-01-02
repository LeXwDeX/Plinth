package generationtool

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #321 D (notes 98949, 98950): what the person selected is used silently.
// When a call would run a paid step on another model than the one selected
// on the workspace, and the person neither named that model in their latest
// message nor answered the question about it, the tool asks first instead of
// letting the Agent pay for a model of its own choosing. The rule is held here,
// not only in the prompt, because a published Agent configuration may carry
// an older prompt.

// sourceQuestion is the question a call puts to the person before running
// on another model than the selected one: the text, and both models as the
// Agent should name them (#326 K, L).
type sourceQuestion struct {
	message            string
	selected, proposed map[string]any
}

// sourceConfirmation returns the question when the call must ask the person
// before running on source; nil when it may go on. wanted are the services
// the person (or the call) asked for: when one of them cannot take the
// selected model, the question says why (#326 K), whichever model the Agent
// tried, and lists only combinations that can be submitted.
func (executor *Executor) sourceConfirmation(ctx context.Context, command chat.ToolCommand, arguments map[string]json.RawMessage,
	source generation.Task, capability generation.Capability, wanted []generation.Offering) *sourceQuestion {
	processing := command.Tool.Processing
	if text := executor.partQuestion(ctx, command, arguments, source); text != "" {
		origin, part, _ := executor.replyOrigin(ctx, command, arguments, source)
		view := sourceView(command, executor.modelDelivery, origin, partFile(origin, part), processing.SourceVariantPreference,
			executor.versionLabels(ctx, command.OwnerID, command.SessionID), executor.localizeText(command))
		view["handle"] = partName(handleOf(command, origin.ID), part)
		return &sourceQuestion{message: text, proposed: view}
	}
	template := processing.Messages.SourceConfirmation
	selectedTask, selectedAsset := selectedModelTask(command)
	// #1461: the models the person named with their handles in the latest
	// message are the ones they mean, whatever the workspace has selected.
	named, asked := executor.mentionedModels(ctx, command)
	if slices.ContainsFunc(append(slices.Clone(named), asked...), func(model chat.Attachment) bool { return model.TaskID == string(source.ID) }) {
		return nil
	}
	// A step on the result of this reply's own processing is a step on the
	// model that processing started from (#25, #1462).
	origin, part, settled := executor.replyOrigin(ctx, command, arguments, source)
	// A model that cannot be used is another one too: naming it is no yes.
	answeredAnother := len(named) > 0 || len(command.Options.UnavailableModels) > 0
	if settled {
		return nil
	}
	if origin.ID != source.ID && slices.ContainsFunc(append(slices.Clone(named), asked...), func(model chat.Attachment) bool { return model.TaskID == string(origin.ID) }) {
		return nil
	}
	if len(named) == 0 && len(asked) > 0 && !executor.cardOffered(ctx, command, origin) {
		// The answer of a card goes on with the model named before the card,
		// not with the one the workspace has selected by now.
		named = asked
	}
	unavailable := command.Options.UnavailableModels
	switch {
	case len(named) > 0:
		selectedTask, selectedAsset = named[0].TaskID, ""
	case len(unavailable) > 0:
		// The person named a model that cannot be used: every other one,
		// the selected one too, is a switch they have to agree to. The token
		// is no Task, so the question says that nothing can run on it.
		selectedTask, selectedAsset = unavailable[0], ""
	}
	if selectedTask == "" {
		return executor.ambiguousSource(ctx, command, source, origin, part, capability)
	}
	if template == "" || selectedTask == string(origin.ID) {
		return nil
	}
	if madeInReply(command, origin.ID) && executor.asksForNewModel(ctx, command) {
		// This reply made the model because the person asked for one (#25).
		return nil
	}
	source = origin
	handles := map[string]string{}
	for _, message := range command.ReferenceHistory() {
		for _, attachment := range message.Attachments {
			if attachment.Kind == chat.AttachmentKindModel && attachment.Handle != "" && attachment.TaskID != "" {
				handles[attachment.Handle] = attachment.TaskID
			}
		}
	}
	names := func(raw string) bool {
		raw = executor.wholeHandle(raw)
		return raw != "" && (raw == string(source.ID) || handles[raw] == string(source.ID))
	}
	userRole := executor.chat.Roles.User
	latest := -1
	for index := len(command.History) - 1; index >= 0; index-- {
		if command.History[index].Role == userRole {
			latest = index
			break
		}
	}
	labels := executor.versionLabels(ctx, command.OwnerID, command.SessionID)
	if latest >= 0 {
		// The person named the model in their latest message, by its version too.
		if namesVersion(command.History[latest].Content, labels[source.ID]) || executor.pickedOptionNames(ctx, command, source.ID, part, labels) {
			return nil
		}
		message := command.History[latest]
		for _, attachment := range message.Attachments {
			// The selected model is on the message only to get its handle.
			if attachment.TaskID == string(source.ID) && !slices.ContainsFunc(command.Options.Selection, func(selected chat.Attachment) bool {
				return selected.TaskID == attachment.TaskID
			}) {
				return nil
			}
		}
		if strings.Contains(message.Content, string(source.ID)) {
			return nil
		}
		for handle, task := range handles {
			if task == string(source.ID) && mentions(message.Content, handle) {
				return nil
			}
		}
		// A message that names another model is no yes to this one.
		answeredAnother = answeredAnother || namesAnotherVersion(command.History[latest].Content, source.ID, labels)
	}
	if latest >= 0 && !answeredAnother {
		// The person answered the question this tool asked about the model in
		// the Agent's previous reply (a call on it that submitted nothing).
		// The answer settles the part that was asked about, not the whole model
		// or another part (#1466). A no agrees to neither (#1467).
		answer, refused := command.History[latest].Content, executor.refusedParts(ctx, command, latest, source)
		no := executor.refuses(ctx, command, answer, source.ID, part)
		if !no && slices.Contains(refused, part) || executor.choosesPart(ctx, command, answer, refused, part) {
			return nil
		}
		// #321 H: the person answered the question a call of this tool
		// proposed this very model in (the model the refused one was made
		// from): one answer is the confirmation.
		if !no && executor.proposalAnswered(ctx, command, latest, source, capability, handles) {
			return nil
		}
	}
	selected := selectedTask
	for _, attachment := range command.Options.Selection {
		if attachment.Kind == chat.AttachmentKindModel && attachment.TaskID == selectedTask && attachment.Handle != "" {
			selected = attachment.Handle
		}
	}
	picked := selected
	if len(named) > 0 {
		handles := make([]string, 0, len(named))
		for _, model := range named {
			handles = append(handles, model.Handle)
		}
		selected, picked = named[0].Handle, strings.Join(handles, ", ")
	} else if len(unavailable) > 0 {
		picked = strings.Join(unavailable, ", ")
	}
	proposed := executor.wholeHandle(rawString(arguments[processing.SourceTaskArgument]))
	if !names(proposed) || part > 0 && proposed == string(source.ID) {
		proposed = string(source.ID)
		for handle, task := range handles {
			if task == string(source.ID) {
				proposed = handle
			}
		}
	}
	proposed = partName(proposed, part)
	question := &sourceQuestion{}
	prefer := processing.SourceVariantPreference
	question.proposed = sourceView(command, executor.modelDelivery, source, partFile(source, part), prefer, labels, executor.localizeText(command))
	question.proposed["handle"] = proposed
	reason, options := "", ""
	localize := executor.localizeText(command)
	text := func(value string) string {
		if localize == nil {
			return value
		}
		return localize(value)
	}
	selectedModel, err := executor.gateway.Get(ctx, generation.OwnerID(command.OwnerID), generation.TaskID(selectedTask))
	if err != nil || !executor.taskInSession(ctx, command.OwnerID, command.SessionID, selectedModel) {
		reason = text(processing.Messages.SelectedSourceIncompatible)
	} else {
		asset := generation.AssetID(selectedAsset)
		if asset != "" && !slices.ContainsFunc(selectedModel.Assets, func(candidate generation.Asset) bool { return candidate.ID == asset }) {
			asset = ""
		}
		question.selected = sourceView(command, executor.modelDelivery, selectedModel, asset, prefer, labels, executor.localizeText(command))
		question.selected["handle"] = selected
		takesSelected := executor.compatibleOfferings(capability, selectedModel, asset, processing)
		if len(takesSelected) == 0 {
			reason = text(processing.Messages.SelectedSourceIncompatible)
		}
		if service := processing.Messages.Service; service != nil && processing.Messages.SelectedServiceRefused != "" {
			// #326 K: why each asked-for service cannot take the selected
			// model, and the combinations that can actually be submitted.
			var reasons, listed []string
			takesSource := executor.compatibleOfferings(capability, source, "", processing)
			for _, offering := range wanted {
				if slices.ContainsFunc(takesSelected, func(candidate selectedOffering) bool { return candidate.offering.ID == offering.ID }) {
					continue
				}
				reasons = append(reasons, reasonText(service, offering, executor.refusalOf(offering, selectedModel, asset, prefer), ", ", localize))
				if slices.ContainsFunc(takesSource, func(candidate selectedOffering) bool { return candidate.offering.ID == offering.ID }) {
					listed = append(listed, executor.fillText(command, service.OptionService, "{service}", localizedServiceTitle(offering, localize), "{source}", proposed,
						"{cost}", costText(service, defaultQuote(offering, localize), localize)))
				}
			}
			if len(reasons) > 0 {
				reason += executor.fillText(command, processing.Messages.SelectedServiceRefused, "{reasons}",
					strings.Join(reasons, text(service.ReasonSeparator)))
			}
			for _, candidate := range takesSelected {
				listed = append(listed, executor.fillText(command, service.OptionService, "{service}", localizedServiceTitle(candidate.offering, localize), "{source}", selected,
					"{cost}", costText(service, defaultQuote(candidate.offering, localize), localize)))
			}
			if len(listed) > 0 {
				options = executor.fillText(command, service.Options, "{options}", strings.Join(listed, text(service.OptionSeparator)))
			}
		}
	}
	question.message = executor.fillText(command, template, "{reason}", reason, "{selected}", picked, "{source}", proposed, "{step}", string(capability),
		"{options}", options)
	return question
}

// mentions reports a handle written as its own token, so "@model1" does not
// match "@model12".
func mentions(text, handle string) bool {
	for offset := 0; ; {
		index := strings.Index(text[offset:], handle)
		if index < 0 {
			return false
		}
		end := offset + index + len(handle)
		if end >= len(text) || !strings.ContainsRune("0123456789", rune(text[end])) {
			return true
		}
		offset = end
	}
}

// bills reports whether running the Offering costs credits or native units. An Offering that declares a
// native price of nothing (Meshy's printability analysis, Tripo's rig check, #626) is free: asking the
// person to confirm which model to use before a free check would stop them for no cost to protect (#700).
func bills(offering generation.Offering) bool {
	if p := offering.NativePricing; p != nil {
		base, err := schema.ParseNativeAmount(p.BaseAmount)
		free := err == nil && base == 0 && len(p.Components) == 0 && p.Selection == nil
		return !free
	}
	return offering.EstimatedCredits > 0 || offering.Cost != nil || offering.CostPolicy != nil
}

// chargesForModel reports a step that must run on the model the person meant. A local step that declares
// a cost of zero credits (a glTF conversion, a split into parts) costs nothing, so the source question
// does not stop it (#1462); a service the person named is still theirs to change (bills).
func chargesForModel(offering generation.Offering) bool {
	zero := offering.EstimatedCredits == 0 && offering.CostPolicy == nil && offering.NativePricing == nil &&
		offering.Cost != nil && offering.Cost.BaseCredits == 0 && offering.Cost.ExtraCredits == 0
	return bills(offering) && !zero
}

// ChargesForModel is chargesForModel for the other entries that start a step.
func ChargesForModel(offering generation.Offering) bool { return chargesForModel(offering) }

// planMayCharge reports a plan with a step that a paid service would run, or
// could run when the step names none.
func (executor *Executor) planMayCharge(steps []proposedProcessingStep) bool {
	return slices.ContainsFunc(steps, func(step proposedProcessingStep) bool {
		return slices.ContainsFunc(executor.availableOfferings(step.Capability), func(offering generation.Offering) bool {
			return (step.OfferingID == "" || step.OfferingID == offering.ID) && chargesForModel(offering)
		})
	})
}

// planMustCharge reports a plan with a step that only paid services can run.
func (executor *Executor) planMustCharge(steps []proposedProcessingStep) bool {
	return slices.ContainsFunc(steps, func(step proposedProcessingStep) bool {
		var running []selectedOffering
		for _, offering := range executor.availableOfferings(step.Capability) {
			if step.OfferingID == "" || step.OfferingID == offering.ID {
				running = append(running, selectedOffering{offering: offering})
			}
		}
		return allCharge(running)
	})
}

// confirmSource refuses the call with the question to put to the person.
func (executor *Executor) confirmSource(command chat.ToolCommand, question *sourceQuestion) (chat.ToolResult, error) {
	executor.logger.Info("agent tool call waits for the person to confirm its source", "tool", command.Tool.Name,
		"call_id", command.Call.ID, "owner_id", command.OwnerID, "session_id", command.SessionID)
	fields := map[string]any{
		command.Tool.ResultFields.Success: false,
		command.Tool.ResultFields.Error:   question.message,
		"source_confirmation_required":    true,
		"proposed_source":                 question.proposed,
	}
	if question.selected != nil {
		fields["selected_source"] = question.selected
	}
	content, _ := json.Marshal(fields)
	// The text in Error is a question for the person, not a failure (#832).
	return chat.ToolResult{Error: question.message, AgentContent: string(content), NoSubmission: true, NotFailure: true}, nil
}
