package app

import (
	"slices"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// choiceStepModels lists the names a tool takes as its model for one of its
// capabilities (#1361): the values of its model argument, or the Offering IDs
// of its service argument. A tool with neither runs what the server picks, so
// an option cannot name a model for it.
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
			if tool.ModelChoices == nil {
				// A Catalog that writes the enum by hand: the tool's own
				// argument check still refuses a model outside it.
				tool.ModelChoices = &catalog.ChatToolModelChoicesSchema{}
			}
			return slices.DeleteFunc(catalog.DerivedModelChoices(tool, offerings(), available), func(model string) bool {
				_, found := chat.MatchModel(running, model)
				return !found
			})
		}
		if tool.Processing == nil || tool.Processing.Choice == nil || tool.Processing.Choice.OfferingArgument == "" {
			return nil
		}
		ids := make([]string, 0, len(running))
		for _, offering := range running {
			ids = append(ids, string(offering.ID))
		}
		return ids
	}
}
