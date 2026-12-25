package generationtool

import (
	"encoding/json"
	"slices"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// A panel-first argument (#1315) sets a model setting for one call: it reaches
// the frozen input and is stored nowhere else, so a stop, a failure or a
// restart leaves nothing for a later picture.

// callParameterValue is the Offering parameter a panel-first argument sets and
// its normalized value. It reports false when the call gives no value, or when
// the Offering does not declare the parameter or does not take the value: the
// step then runs without it instead of being refused.
func callParameterValue(tool catalog.ChatToolSchema, offering generation.Offering,
	arguments map[string]json.RawMessage, argument string) (string, json.RawMessage, bool) {
	raw, given := arguments[argument]
	if !given || isNullParameter(raw) {
		return "", nil, false
	}
	name := tool.OverrideMappings[tool.ArgumentMappings[argument]]
	values, err := catalog.ValidateParameterPatch(offering, map[string]json.RawMessage{name: raw}, true, nil)
	if err != nil {
		return "", nil, false
	}
	return name, values[name], true
}

// personParameterValues are the values the person set for this call: the turn's
// panel values and the values the session remembers as theirs.
func (executor *Executor) personParameterValues(command chat.ToolCommand, offering generation.Offering) map[string]json.RawMessage {
	values := map[string]json.RawMessage{}
	if executor.offeringParameterStates != nil {
		for name, state := range executor.offeringParameterStates(command.OwnerID, command.SessionID, string(offering.ID)) {
			if state.Source == parameterSourceUser {
				values[name] = state.Value
			}
		}
	}
	explicit := command.ExplicitParameters
	if explicit == nil {
		explicit = command.Options.Parameters
	}
	for name, value := range explicit {
		values[name] = value
	}
	for _, parameter := range offering.Parameters {
		if value, set := values[parameter.Name]; set &&
			(len(value) == 0 || isNullParameter(value) || !offering.UserParameterAllowed(parameter)) {
			delete(values, parameter.Name)
		}
	}
	return values
}

// callDefaultValues are the values the Schema gives an Offering when this call
// asks for a declared argument value (argument_defaults), and the reason frozen
// with an advised one. A transparent picture then comes at 2K where the model
// has that size. They replace the purpose's values and the Offering's defaults
// only: a value from the person, the Agent or a Skill is kept. There are none
// when the Offering does not take the argument's value, the person holds the
// parameter at another one, or the call's mask makes the Offering force another
// one: a masked edit comes back opaque, so it keeps its ordinary size.
func (executor *Executor) callDefaultValues(command chat.ToolCommand, offering generation.Offering) (map[string]json.RawMessage, string) {
	if len(command.Tool.ArgumentDefaults) == 0 || len(command.Call.Arguments) == 0 {
		return nil, ""
	}
	var arguments map[string]json.RawMessage
	if json.Unmarshal(command.Call.Arguments, &arguments) != nil {
		return nil, ""
	}
	for _, declared := range command.Tool.ArgumentDefaults {
		values := declared.Parameters[string(offering.ID)]
		if len(values) == 0 {
			continue
		}
		name, value, taken := callParameterValue(command.Tool, offering, arguments, declared.Argument)
		if !taken || !reportSameValue(value, declared.Value) {
			continue
		}
		if set, held := executor.personParameterValues(command, offering)[name]; held && !reportSameValue(set, value) {
			continue
		}
		if maskForcesOther(command, offering, name, value) {
			continue
		}
		return values, declared.Reason
	}
	return nil, ""
}

// maskForcesOther reports whether the mask this call sends makes the Offering
// force the parameter to another value (forced_when).
func maskForcesOther(command chat.ToolCommand, offering generation.Offering, name string, value json.RawMessage) bool {
	mask, declared := semanticParameter(offering, generation.SemanticMask)
	if !declared || !bindsMask(command) && agentMaskArgument(command) == "" {
		return false
	}
	index := slices.IndexFunc(offering.Parameters, func(parameter schema.Parameter) bool { return parameter.Name == name })
	if index < 0 {
		return false
	}
	values := chat.DecodedValues(map[string]json.RawMessage{name: value, mask.Name: json.RawMessage(`"mask"`)})
	for _, forced := range offering.Parameters[index].ForcedWhen {
		if forced.When.Parameter == mask.Name && schema.ConditionMatches(forced.When, values) {
			return !reportSameValue(forced.Value, value)
		}
	}
	return false
}

// callDefaultParameter bounds an output-size parameter by the pixels a call
// default gives it, so the shape of a reference picture can be kept at that size
// (canvasRatioChoice). It reports false when the default is no pixel size.
func callDefaultParameter(callDefaults map[string]json.RawMessage, parameter generation.Parameter) (generation.Parameter, bool) {
	var text string
	if json.Unmarshal(callDefaults[parameter.Name], &text) != nil {
		return parameter, false
	}
	size, ok := parseSizeValue(text)
	if !ok || size.Width == 0 {
		return parameter, false
	}
	pixels := size.Width * size.Height
	parameter.Options = slices.DeleteFunc(slices.Clone(parameter.Options), func(option generation.ParameterOption) bool {
		candidate, ok := parseSizeValue(option.Value)
		return !ok || candidate.Width*candidate.Height > pixels
	})
	if parameter.ImageSize != nil {
		bounded := *parameter.ImageSize
		bounded.MaxPixels = min(bounded.MaxPixels, pixels)
		parameter.ImageSize = &bounded
	}
	return parameter, true
}

// callParameterOfferings narrows the Offerings of a call no layer named a model
// for to those that take its panel-first values, so a request for a transparent
// background does not land on a model that cannot draw one. An Offering's
// default value needs no such model. Candidates stay as they are when none of
// them takes the value and the rest of the input: the call is never refused
// for it. The call's style Skill narrows them the same way first (#1447).
func (executor *Executor) callParameterOfferings(command chat.ToolCommand, candidates []generation.Offering, input modelInput) []generation.Offering {
	candidates = executor.styleSkillOfferings(command, candidates, input)
	if len(command.Tool.PanelFirstArguments) == 0 || len(command.Call.Arguments) == 0 {
		return candidates
	}
	var arguments map[string]json.RawMessage
	if json.Unmarshal(command.Call.Arguments, &arguments) != nil {
		return candidates
	}
	fits := executor.modelFits(command, input)
	for _, argument := range command.Tool.PanelFirstArguments {
		var taking []generation.Offering
		for _, offering := range candidates {
			name, value, taken := callParameterValue(command.Tool, offering, arguments, argument)
			if !taken || !fits(offering) {
				continue
			}
			index := slices.IndexFunc(offering.Parameters, func(parameter schema.Parameter) bool { return parameter.Name == name })
			if !reportSameValue(value, offering.Parameters[index].Default) {
				taking = append(taking, offering)
			}
		}
		if len(taking) > 0 {
			candidates = taking
		}
	}
	return candidates
}
