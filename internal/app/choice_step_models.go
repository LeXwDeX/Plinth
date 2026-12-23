package app

import (
	"encoding/json"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// choiceStepModels lists the names a tool takes as its model for one of its
// capabilities (#1361): the values of its model argument, or for a processing
// tool the Offering IDs of its services. One without a service argument that
// picks its route by the delivery format (format conversion) takes them too: the
// server runs the service the option names, and the card could not show the
// price of a paid conversion otherwise (#1376). Any other tool, a processing
// tool of a Catalog from before the service argument included, runs what the
// server picks, so an option cannot name a model.
func choiceStepModels(tools []catalog.ChatToolSchema, offerings func() []generation.Offering,
	available func(generation.OfferingID) bool) func(tool, capability string) []string {
	return func(name, capability string) []string {
		index := slices.IndexFunc(tools, func(tool catalog.ChatToolSchema) bool { return tool.Name == name })
		if index < 0 {
			return nil
		}
		tool := tools[index]
		var running []generation.Offering
		for _, offering := range offerings() {
			if offering.Enabled && string(offering.Capability) == capability && available(offering.ID) {
				running = append(running, offering)
			}
		}
		if tool.ModelArgument != "" {
			models := handwrittenModels(tool)
			if len(models) == 0 {
				if tool.ModelChoices == nil {
					// No enum either: the argument takes any model name.
					tool.ModelChoices = &catalog.ChatToolModelChoicesSchema{}
				}
				models = catalog.DerivedModelChoices(tool, offerings(), available)
			}
			return slices.DeleteFunc(models, func(model string) bool {
				_, found := chat.MatchModel(running, model)
				return !found
			})
		}
		processing := tool.Processing
		if processing == nil || processing.Plan != nil ||
			(processing.Choice == nil || processing.Choice.OfferingArgument == "") && processing.DeliveryFormatArgument == "" {
			return nil
		}
		ids := make([]string, 0, len(running))
		for _, offering := range running {
			if !takesOnlyUploads(offering) {
				ids = append(ids, string(offering.ID))
			}
		}
		return ids
	}
}

// takesOnlyUploads reports a service whose every source is a file from the
// owner's upload table. The processing tools work on the models of finished
// tasks and never bind one (generation.BindModelSource), so an option that
// named it would show a price and then run nothing (#1376).
func takesOnlyUploads(offering generation.Offering) bool {
	only := false
	for _, parameter := range offering.Parameters {
		if _, isSource := schema.SourceParameterRole(parameter); !isSource {
			continue
		}
		if parameter.UploadedModel == nil || !parameter.UploadedModel.NativeOnly {
			return false
		}
		only = true
	}
	return only
}

// handwrittenModels is the enum a Catalog from before model_choices writes on
// the tool's model argument. The run of a picked option does not check it
// again, so an option must not name a model outside it. A tool that declares
// model_choices has none (the Catalog refuses both).
func handwrittenModels(tool catalog.ChatToolSchema) []string {
	var parameters struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if tool.ModelChoices != nil || json.Unmarshal(tool.Parameters, &parameters) != nil {
		return nil
	}
	return parameters.Properties[tool.ModelArgument].Enum
}
