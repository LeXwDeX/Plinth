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
)

// ChoiceStepServices tells the direction card which service runs a processing
// step that names none (#1376), so the card shows that service's price and one
// click runs it. The model and the service are found with the functions the
// tool itself runs the step with. Where the tool would ask on a second card,
// the step takes the service of the model's own provider, but only when its
// price is certain; otherwise the card names no service and Candidates lists
// the ones that could run. A service the option's own text declines is not
// certain either: "不用 Meshy" may turn it down, or, as in "换掉 Meshy 模型的贴图",
// speak of the model, so the Agent chooses among all of them. A generation step
// only gets the services its text names or declines (#1381). It only reads: nothing is
// submitted or stored.
func (executor *Executor) ChoiceStepServices(ctx context.Context, command chat.ToolCommand,
	toolName, capability, label, description string) chat.ChoiceStepServices {
	index := slices.IndexFunc(executor.chat.Tools, func(tool catalog.ChatToolSchema) bool { return tool.Name == toolName })
	if index < 0 {
		return chat.ChoiceStepServices{}
	}
	command.Tool = executor.chat.Tools[index]
	text := label + "\n" + description
	var result chat.ChoiceStepServices
	said := executor.mentionsIn(ctx, command, generation.Capability(capability), chat.Message{Content: text})
	declined := said.declined
	for id := range declined {
		result.Declined = append(result.Declined, id)
	}
	if command.Tool.Processing == nil {
		for id := range said.named {
			result.Named = append(result.Named, id)
		}
		return result // a generation step has no source model to follow
	}
	if command.Tool.Processing.Messages.Service != nil {
		for id := range executor.mentionsIn(ctx, command, generation.Capability(capability), chat.Message{Content: label}).named {
			result.Named = append(result.Named, id)
		}
	}
	certain := true
	for _, source := range executor.choiceStepSources(ctx, command, text) {
		services, runs := executor.choiceStepServicesOf(ctx, command, generation.Capability(capability), source, text)
		if len(services) == 0 {
			// The step cannot run on this model, so it is not the one meant.
			continue
		}
		if runs && declined[services[0].ID] {
			runs = false
			services = offeringsOf(executor.compatibleOfferings(generation.Capability(capability), source.task, source.asset, command.Tool.Processing))
		}
		certain = certain && runs && (result.Runs == nil || result.Runs.ID == services[0].ID)
		result.Runs = &services[0]
		for _, service := range services {
			if !slices.ContainsFunc(result.Candidates, func(listed generation.Offering) bool { return listed.ID == service.ID }) {
				result.Candidates = append(result.Candidates, service)
			}
		}
	}
	if !certain {
		result.Runs = nil
	}
	return result
}

// choiceStepSource is a model an option's step may run on.
type choiceStepSource struct {
	task  generation.Task
	asset generation.AssetID
}

// choiceStepSources are the models the step may run on: the ones the option's
// text names by handle; otherwise the ones the person's latest message names,
// or the selected one, together with the ones this reply made (#25), which the
// person could not select yet; otherwise every model of the session.
func (executor *Executor) choiceStepSources(ctx context.Context, command chat.ToolCommand, text string) []choiceStepSource {
	prefer := command.Tool.Processing.SourceVariantPreference
	namedIn := func(text string) (tasks []string) {
		for _, message := range command.ReferenceHistory() {
			for _, attachment := range message.Attachments {
				if attachment.Kind == chat.AttachmentKindModel && attachment.Handle != "" && attachment.TaskID != "" &&
					mentions(text, attachment.Handle) && !slices.Contains(tasks, attachment.TaskID) {
					tasks = append(tasks, attachment.TaskID)
				}
			}
		}
		return tasks
	}
	named, selected, asset := namedIn(text), "", ""
	var made []string
	if len(named) == 0 {
		if latest := executor.latestUserIndex(command.History, len(command.History)); latest >= 0 {
			named = namedIn(command.History[latest].Content)
		}
		if len(named) == 0 {
			if selected, asset = selectedModelTask(command); selected != "" {
				named = []string{selected}
			}
		}
		// "Redo the texture" after a new model may mean the new one or the old:
		// the service is certain only when both lead to the same.
		for _, call := range command.Turn.ToolCalls {
			if len(named) > 0 && call.TaskID != "" && !slices.Contains(named, call.TaskID) && !slices.Contains(made, call.TaskID) {
				made = append(made, call.TaskID)
			}
		}
	}
	var sources []choiceStepSource
	if len(named) == 0 {
		tasks, err := executor.sessionModelTasks(ctx, command.OwnerID, command.SessionID, executor.chat.Agent.MaxListedModels)
		if err != nil {
			executor.logger.Warn("direction card cannot read the session's models", "session_id", command.SessionID,
				"call_id", command.Call.ID, "error", err)
		}
		for _, task := range tasks {
			sources = append(sources, choiceStepSource{task: task, asset: preferredModelAsset(task, prefer)})
		}
		return sources
	}
	for _, id := range append(named, made...) {
		file := ""
		if id == selected {
			file = asset
		}
		task, source, rejection, err := executor.resolveModelSource(ctx, command, id, file, modelSourceContract{VariantPreference: prefer})
		if err != nil {
			executor.logger.Warn("direction card cannot read its source model", "session_id", command.SessionID,
				"call_id", command.Call.ID, "task_id", id, "error", err)
		}
		// A file this reply converted is no new model (#458).
		converted := slices.Contains(made, id) && executor.isConversion != nil && executor.isConversion(task.Offering.ID, task.Input)
		if err == nil && rejection == nil && !converted {
			sources = append(sources, choiceStepSource{task: task, asset: source})
		}
	}
	return sources
}

// choiceStepServicesOf lists the services that could run the step on one model.
// runs reports that the first one does, at a price that is certain.
func (executor *Executor) choiceStepServicesOf(ctx context.Context, command chat.ToolCommand, capability generation.Capability,
	source choiceStepSource, text string) (services []generation.Offering, runs bool) {
	processing := command.Tool.Processing
	said := executor.serviceMentions(ctx, command, capability)
	compatible := executor.compatibleOfferings(capability, source.task, source.asset, processing)
	if processing.DeliveryFormatArgument != "" {
		chosen, found, converting := executor.choiceStepConversion(ctx, command, capability, source, text, said)
		switch {
		case found:
			return []generation.Offering{chosen}, true
		case converting:
			// The platform makes this format already (#459): the tool submits
			// nothing, so there is no service to name.
			return nil, false
		}
		return offeringsOf(compatible), false
	}
	if allowed := slices.DeleteFunc(slices.Clone(compatible), func(candidate selectedOffering) bool {
		return !said.allows(candidate.offering.ID)
	}); len(allowed) > 0 {
		compatible = allowed
	}
	kept, none := chat.KeepSourceProvider(compatible, chat.SourceProvider(source.task.Offering.ProviderID, executor.gateway.Offerings("")),
		func(candidate selectedOffering) string { return candidate.offering.ProviderID })
	services = offeringsOf(kept)
	// #839: running another provider's service needs the person to read why,
	// unless they asked for that service themselves.
	explained := none && len(said.named) == 0 && slices.Contains(processing.SourceProviderFirst, capability)
	return services, len(services) > 0 && !explained && said.allows(services[0].ID) && chat.SameDefaultPrice(services)
}

// choiceStepConversion is the route of a format conversion whose target format
// the option's text names. A step has no format of its own, so a text that
// names none, or several the model does not have yet ("GLB to FBX" names one),
// decides nothing. converting reports a format the platform is making already.
func (executor *Executor) choiceStepConversion(ctx context.Context, command chat.ToolCommand, capability generation.Capability,
	source choiceStepSource, text string, said serviceMentions) (route generation.Offering, found, converting bool) {
	processing := command.Tool.Processing
	owned := executor.publicModelFormats(source.task)
	lower := chat.ASCIILower(text)
	var formats []string
	for _, format := range executor.modelDelivery.Formats {
		if len(chat.WordOffsets(lower, chat.ASCIILower(format.ID))) > 0 {
			formats = append(formats, format.ID)
		}
	}
	if len(formats) > 1 {
		formats = slices.DeleteFunc(formats, func(format string) bool { return slices.Contains(owned, format) })
	}
	if len(formats) != 1 {
		return generation.Offering{}, false, false
	}
	// The tool takes the value a service declares ("FBX") and the format's own
	// ID ("gltf"), and the spelling can decide the route: a free route wins, so
	// the card never charges for what costs nothing.
	spellings := []string{formats[0]}
	for _, conversion := range executor.modelDelivery.Conversions {
		if value := conversion.FormatValues[formats[0]]; value != "" && value != formats[0] && !conversion.Retired {
			spellings = []string{value, formats[0]}
			break
		}
	}
	owner := generation.OwnerID(command.OwnerID)
	var first *generation.Offering
	for _, requested := range spellings {
		encoded, _ := json.Marshal(requested)
		arguments := map[string]json.RawMessage{processing.DeliveryFormatArgument: encoded}
		chosen, _, found, err := executor.deliveryConversion(ctx, owner, capability, source.task, source.asset, processing, arguments, said.named)
		if err == nil && !found {
			var bound bindResult
			bound, err = executor.bindableOffering(ctx, owner, capability, source.task, source.asset, processing, arguments)
			chosen, found = bound.chosen, bound.found
		}
		switch {
		case errors.As(err, new(deliveryConverting)), errors.As(err, new(deliveryOversize)):
			return generation.Offering{}, false, true
		case err != nil || !found:
		case !charges(chosen.offering):
			return chosen.offering, true, false
		case first == nil && said.allows(chosen.offering.ID):
			first = &chosen.offering
		}
	}
	if first == nil {
		return generation.Offering{}, false, false
	}
	return *first, true, false
}

// useDeclaredFormat writes the target format the way the service of the picked
// option declares it ("fbx" as "FBX"): the option's service runs, and not
// another one that happens to take the Agent's spelling.
func (executor *Executor) useDeclaredFormat(processing *catalog.ChatToolProcessingSchema, picked generation.OfferingID,
	arguments map[string]json.RawMessage) {
	requested := rawString(arguments[processing.DeliveryFormatArgument])
	for _, conversion := range executor.modelDelivery.Conversions {
		if requested == "" || generation.OfferingID(conversion.OfferingID) != picked {
			continue
		}
		for _, value := range conversion.FormatValues {
			if strings.EqualFold(value, requested) {
				arguments[processing.DeliveryFormatArgument], _ = json.Marshal(value)
				return
			}
		}
	}
}

func offeringsOf(candidates []selectedOffering) []generation.Offering {
	offerings := make([]generation.Offering, 0, len(candidates))
	for _, candidate := range candidates {
		offerings = append(offerings, candidate.offering)
	}
	return offerings
}
