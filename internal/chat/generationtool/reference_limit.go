package generationtool

import (
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// referenceLimitNote is the Schema's statement that only the first pictures
// were used because the Offering's reference parameter takes fewer than the
// turn gave (#329: Meshy Image to 3D takes one; several views belong to a
// multi-image model). The pictures themselves are cut as before
// (truncateReferences).
func referenceLimitNote(tool catalog.ChatToolSchema, offering generation.Offering, total int, text func(string) string) string {
	if limit := referenceImageLimit(offering); limit > 0 && total > limit {
		return ReferenceLimitNote(tool, offering, limit, total, text)
	}
	return ""
}

// referenceLimitExceededError is the reason a preserve-policy Offering
// refuses selected reference pictures over its limit: Schema copy with the
// public label and both counts, marked UserFacing so the Agent gets the facts
// instead of a generic failure (#329). Nil when the Schema declares no text.
func referenceLimitExceededError(offering generation.Offering, parameter generation.Parameter, actual int) error {
	detail, values := offering.ExecutionMessages.ReferenceLimitExceededText(parameter.Label, actual, parameter.MaxItems)
	if detail == "" {
		return nil
	}
	return &generation.Error{
		Code:           generation.ErrInvalidInput,
		Operation:      "reference-selection",
		Detail:         detail,
		UserFacing:     true,
		DetailTemplate: offering.ExecutionMessages.ReferenceLimitExceeded,
		DetailValues:   values,
	}
}

// referenceImageLimit is how many pictures the Offering's reference-image list
// takes; 0 when it states no limit (or has no such list).
func referenceImageLimit(offering generation.Offering) int {
	for _, parameter := range offering.Parameters {
		if parameter.Semantic == generation.SemanticReferenceImage && parameter.Type == "asset-array" && parameter.MaxItems > 0 {
			return parameter.MaxItems
		}
	}
	return 0
}

// referenceUse is how many reference pictures a step uses of the ones the
// turn gave, set only when it uses fewer (#329 E). StyleTrimmed is transient
// evidence for the approval/result note; the persisted operation still keeps
// the ordinary total counts for backward compatibility.
type referenceUse struct {
	Used, Given int
	// The classes are counted in final reference order (#250): identity
	// anchors, style pictures (the lock and style anchors), then the turn's
	// ordinary references. The ordinary ones are cut first.
	IdentityGiven, IdentityUsed int
	StyleGiven, StyleUsed       int
	TurnGiven, TurnUsed         int
	StyleTrimmed                bool
	// DroppedTurn names the ordinary pictures the model limit cut, by the
	// handle the session gave each one. DroppedTurnCount keeps the number
	// when a handle is unknown.
	DroppedTurn      []string
	DroppedTurnCount int
	// DroppedStyle names the style pictures (the lock or a style anchor) the
	// model limit cut, by the label the server gave each one (#250).
	DroppedStyle      []string
	DroppedStyleCount int
	// Board names the resolved assets that came from the board (#1214); the
	// prepared input keeps them as evidence.
	Board []generation.AssetID
}

// ReferenceLimitNote writes the reference-limit note for a step of tool that
// used count of the total pictures given on offering; "" when the tool names
// no reference_note result, nothing was left out, or the Schema has no text.
// The text is the Offering's runtime.generation_messages pair (the
// one-picture form when count is 1), the same one the task API answers with
// and the composer shows (#329 note 99647). text maps a Schema text to the
// reader's language; nil keeps the Schema's own (the Agent's tool result).
// The pending-approval service writes the approval card and the finished
// result with it (#329 E).
func ReferenceLimitNote(tool catalog.ChatToolSchema, offering generation.Offering, count, total int, text func(string) string) string {
	if tool.ResultFields.ReferenceNote == "" || count <= 0 || total <= count {
		return ""
	}
	template, model := offering.ExecutionMessages.ReferenceLimitText(count), OfferingModelName(offering)
	if template == "" {
		return ""
	}
	if text != nil {
		template, model = text(template), text(model)
	}
	return generation.ReferenceLimit{Model: model, Count: count, Total: total}.Note(template)
}

// OfferingModelName is the name an Offering's model is shown by.
func OfferingModelName(offering generation.Offering) string {
	if offering.ModelName != "" {
		return offering.ModelName
	}
	return offering.ModelID
}

// ToolDescriptionNote is what a turn adds to a tool's description: how many
// reference pictures the model picked for the tool's domain uses (#329 E'),
// from the tool's reference_capacity_note. It is "" when the tool declares
// none or the turn has no known Offering. Capacity is stated only when known;
// text guidance is independent of the reference-picture limit.
func (executor *Executor) ToolDescriptionNote(tool catalog.ChatToolSchema, options chat.TurnOptions) string {
	notes := tool.ReferenceCapacityNote
	knowledge := executor.chat.Agent.OfferingKnowledge
	// A tool without a capability has no Offering to describe. Without
	// reference-capacity words and without an Offering-knowledge projection
	// there is nothing to add, so skip the Offering lookup (#249 widened this
	// early exit: refine_image declares no capacity note but does declare a
	// model whose prompt craft the Agent needs).
	if tool.Capability == "" ||
		(notes == (catalog.ChatToolReferenceCapacityNote{}) &&
			knowledge.GuidanceTemplate == "" && knowledge.NoTextTemplate == "") {
		return ""
	}
	command := chat.ToolCommand{Tool: tool, Options: options}
	var offering generation.Offering
	if activeHarness(command) {
		snapshot := options.Harness
		if snapshot.ToolName != tool.Name || snapshot.Capability != tool.Capability || snapshot.OfferingRevision != snapshot.Selection.OfferingRevision {
			return ""
		}
		for _, candidate := range executor.gateway.Offerings(snapshot.Capability) {
			if string(candidate.ID) == snapshot.Selection.OfferingID && candidate.Capability == snapshot.Capability &&
				candidate.Revision == snapshot.Selection.OfferingRevision && candidate.Enabled && executor.gateway.OfferingAvailable(candidate.ID) {
				offering = candidate
				break
			}
		}
		if offering.ID == "" {
			return ""
		}
	} else {
		switch {
		case selectsOfferingByArgument(tool):
			return ""
		case tool.ModelArgument != "":
			// #103: the 3D model is no longer the workspace pick. Only the
			// person's explicit session pick is known when tool descriptions are
			// written, so the note names that model and stays silent otherwise;
			// a purpose or default recommendation is not a pick.
			if strings.TrimSpace(options.ExplicitModelFor(toolDomain(command))) == "" {
				return ""
			}
			// The note is written before any turn runs, so no plan pin is
			// known; the person's lock is the first layer anyway (#380).
			choice, err := executor.chooseOffering(command, tool.Capability, nil, modelInput{}, "")
			if err != nil || choice.Refusal != "" || choice.Offering.ID == "" {
				return ""
			}
			offering = choice.Offering
		default:
			model := executor.userModel(command)
			if model == "" && tool.RequireUserModel && !executor.fallbackModelAllowed(command) {
				return ""
			}
			var err error
			offering, err = executor.selectOffering(tool.Capability, tool, model)
			if err != nil {
				return ""
			}
		}
	}
	limit := referenceImageLimit(offering)
	// The Agent repeats this name in its reply, so use the turn's frozen
	// locale as the reference-limit note does.
	modelLabel := executor.localized(command, OfferingModelName(offering))
	parts := make([]string, 0, 4)
	switch {
	case limit == 1:
		if notes.Single != "" {
			parts = append(parts, strings.NewReplacer("{model}", modelLabel).Replace(notes.Single))
		}
	case limit > 1:
		if notes.Multiple != "" {
			parts = append(parts, strings.NewReplacer("{model}", modelLabel, "{count}", strconv.Itoa(limit)).Replace(notes.Multiple))
		}
	}
	// #249: an Offering states whether it reads a text prompt. The statement
	// replaces the historical per-tool no_prompt copy; a Catalog without
	// knowledge keeps that field as the fallback.
	if _, hasPrompt := semanticParameter(offering, generation.SemanticPrompt); !hasPrompt {
		if text := knowledge.RenderNoTextGuidance(modelLabel, offering.Knowledge); text != "" {
			parts = append(parts, executor.localized(command, text))
		} else if notes.NoPrompt != "" {
			parts = append(parts, strings.NewReplacer("{model}", modelLabel).Replace(notes.NoPrompt))
		}
	}
	// The Offering's own prompt craft: language, form, length, negative
	// prompt, reads-text and reference use. Undeclared facts render as
	// unknown, never as a guess.
	if text := knowledge.RenderPromptGuidance(modelLabel, offering.Knowledge); text != "" {
		parts = append(parts, executor.localized(command, text))
	}
	// #65: name the settings the Offering declares, so the Agent recommends
	// only from them instead of the provider's other knobs.
	if notes.Settings != "" {
		if names := executor.declaredSettingNames(command, offering); names != "" {
			parts = append(parts, strings.NewReplacer("{model}", modelLabel, "{settings}", names).Replace(notes.Settings))
		}
	}
	return strings.Join(parts, " ")
}

// declaredSettingNames lists, in Schema order and without repeats, the labels
// of the settings the Offering declares for the person: the parameters the
// Agent may adjust (Offering.AgentParameterAllowed: not hidden, fixed, read-only
// or asset parameters), without the prompt itself.
func (executor *Executor) declaredSettingNames(command chat.ToolCommand, offering generation.Offering) string {
	var names []string
	seen := map[string]struct{}{}
	for _, parameter := range offering.Parameters {
		if !offering.AgentParameterAllowed(parameter) || parameter.Semantic == generation.SemanticPrompt {
			continue
		}
		label := parameter.Label
		if label == "" {
			label = parameter.Name
		}
		label = executor.localized(command, label)
		if _, duplicate := seen[label]; duplicate {
			continue
		}
		seen[label] = struct{}{}
		names = append(names, label)
	}
	return strings.Join(names, ", ")
}
