package app

import (
	"encoding/json"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// sessionParameterGroups reads, for the Agent's system prompt (#564), the
// parameter values a session holds per Offering: the person's panel values
// the Offering lets them set and the Agent's set_params values it lets the
// Agent set, in declared order, each shown by its label and option label.
// A fixed or hidden parameter, a cleared value, a value whose writer may no
// longer set it (an old panel count, #586) and a disabled or unknown Offering
// are left out, so the list is what the next call would really run with.
func sessionParameterGroups(
	store *agentparams.Store,
	lookup func(generation.OfferingID) (generation.Offering, bool),
) func(ownerID, sessionID string) []chat.SessionParameterGroup {
	return func(ownerID, sessionID string) []chat.SessionParameterGroup {
		scope := agentparams.ScopeKey(ownerID, sessionID)
		var groups []chat.SessionParameterGroup
		for _, id := range store.OfferingIDs(scope) {
			offering, ok := lookup(generation.OfferingID(id))
			if !ok || !offering.Enabled {
				continue
			}
			states := store.OfferingStatesExcept(scope, id, userPinRetired(offering))
			group := chat.SessionParameterGroup{Model: offering.ModelName, Capability: string(offering.Capability)}
			if group.Model == "" {
				group.Model = offering.ModelID
			}
			for _, parameter := range offering.Parameters {
				if parameter.Fixed ||
					(parameter.Presentation != nil && parameter.Presentation.Surface == schema.SurfaceHidden) {
					continue
				}
				state, held := states[parameter.Name]
				if !held || len(state.Value) == 0 || string(state.Value) == "null" {
					continue
				}
				switch {
				case state.Source == "user" && offering.UserParameterAllowed(parameter):
				case state.Source == "agent" && offering.AgentParameterAllowed(parameter):
				default:
					continue
				}
				group.Parameters = append(group.Parameters, chat.SessionParameterValue{
					Label: parameter.Label, Value: sessionParameterDisplay(parameter, state.Value), Source: state.Source,
				})
			}
			if len(group.Parameters) > 0 {
				groups = append(groups, group)
			}
		}
		return groups
	}
}

// sessionParameterDisplay shows a value by its option label when the
// parameter declares one, and otherwise as written, without JSON quotes.
func sessionParameterDisplay(parameter schema.Parameter, value json.RawMessage) string {
	var text string
	if json.Unmarshal(value, &text) != nil {
		return strings.TrimSpace(string(value))
	}
	for _, option := range parameter.Options {
		if option.Value == text && option.Label != "" {
			return option.Label
		}
	}
	return text
}

// configureParameterStore applies the per-session bounds the Product Schema
// declares (#759; an undeclared bound keeps the store's default) and its
// retired models: a value the person saved for a retired model's Offering is
// read as one for the successor Offering when the successor still lets the
// person set that parameter to that value (#1430). A Catalog that declares no
// retired model carries nothing.
func configureParameterStore(store *agentparams.Store, config catalog.ChatSessionParametersSchema, product *catalog.Catalog) {
	store.SetLimits(config.StoreMaxRows, config.StoreMaxBytes)
	var links []agentparams.OfferingSuccession
	for _, entry := range product.RetiredModelSuccessors() {
		for _, retired := range entry.OfferingIDs {
			if successor := entry.SuccessorOfferingIDs[retired]; successor != "" {
				links = append(links, agentparams.OfferingSuccession{Retired: retired, Successor: successor})
			}
		}
	}
	store.CarryUserValues(links, func(offeringID, name string, value json.RawMessage) (json.RawMessage, bool) {
		offering, ok := product.Get(generation.OfferingID(offeringID))
		if !ok {
			return nil, false
		}
		valid, err := catalog.ValidateParameterPatch(offering, map[string]json.RawMessage{name: value}, false, nil)
		return valid[name], err == nil
	})
}

// userPinRetired names the parameters of an Offering the person may no longer
// set although an older release let them (#586: the panel image count). Their
// stored pins are skipped on read, so the Agent's value for them shows.
func userPinRetired(offering generation.Offering) func(name string) bool {
	return func(name string) bool {
		for _, parameter := range offering.Parameters {
			if parameter.Name == name {
				return !offering.UserParameterAllowed(parameter) && offering.AgentParameterAllowed(parameter)
			}
		}
		return false
	}
}
