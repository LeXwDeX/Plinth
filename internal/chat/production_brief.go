package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// The session production brief (#103): the user's purpose and locked choices,
// written once through the brief API or the Agent tool before 3D work starts.
// The Schema declares the fields; the service validates a whole replacement,
// owns the profile table, and closes a purpose card when the purpose is set.

var (
	// ErrProductionBriefUnavailable refuses a brief write when the Schema
	// declares no brief fields (a historical Catalog).
	ErrProductionBriefUnavailable = errors.New("chat: production brief is not declared")
	// ErrInvalidExplicitModel3D refuses a model id outside the stored form: a
	// bounded token naming a model or Offering, never free text.
	ErrInvalidExplicitModel3D = errors.New("chat: invalid explicit 3d model")
	// ErrInvalidExplicitModelImage refuses a 2D model id outside the stored
	// form, the same bounded token rule as the 3D lock (#239).
	ErrInvalidExplicitModelImage = errors.New("chat: invalid explicit image model")
	// ErrProductionBriefConflict means another writer changed the brief during
	// every bounded retry of a read-merge-write (#103 review C5).
	ErrProductionBriefConflict = errors.New("chat: production brief changed")
)

// productionBriefWriteAttempts bounds the compare-and-swap retries of a brief
// write. A conflict means another writer committed between the read and the
// conditional update, so the merged value is recomputed from the new state.
const productionBriefWriteAttempts = 3

var explicitModel3DName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

// ProductionBriefEnabled reports whether the Schema declares the brief.
func (service *Service) ProductionBriefEnabled() bool {
	return len(service.model3DUsage.Brief.Fields) > 0
}

// ProductionBriefFields returns the declared brief fields for the session
// read, so a client can edit the brief without a second Schema endpoint.
func (service *Service) ProductionBriefFields() []catalog.ChatProductionBriefField {
	return append([]catalog.ChatProductionBriefField(nil), service.model3DUsage.Brief.Fields...)
}

// SessionBrief reads the owner's stored brief. A missing or foreign session is
// ErrSessionNotFound.
func (service *Service) SessionBrief(ctx context.Context, ownerID, sessionID string) (ProductionBrief, error) {
	brief, found, err := service.repository.SessionBrief(ctx, ownerID, sessionID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrSessionNotFound
	}
	return brief, nil
}

// SetProductionBrief validates and replaces the whole brief of the owner's
// session. The session API uses it; the Agent tool patches through
// UpdateProductionBrief. Both share one compare-and-swap write path, so a
// concurrent writer cannot drop the other's change and the returned previous
// value is the one the audit compares against (#103 review C5). Returns the
// brief before and after the write. Being a whole replacement, it reads a
// JSON null like an omitted field, as cleared; UpdateProductionBrief reads
// null as unchanged (#665). Only the session API replaces the whole brief and
// the Agent tool only patches, so the model never meets the replacement rule.
func (service *Service) SetProductionBrief(
	ctx context.Context,
	ownerID string,
	sessionID string,
	raw map[string]json.RawMessage,
) (previous, stored ProductionBrief, err error) {
	return service.writeProductionBrief(ctx, ownerID, sessionID, func(previous ProductionBrief) (ProductionBrief, error) {
		return ValidateProductionBriefChange(service.model3DUsage.Brief, service.model3DUsage.Profiles, service.image2DUsage.Profiles, previous, raw)
	})
}

// UpdateProductionBrief applies the named fields to the session's brief and
// leaves every other field as it was. The choice-card continuation replays
// update_production_brief with only the purpose argument, so treating that
// replay as a whole replacement would clear the style, notes and triangle
// budget the person had already set (#103 review C2). A present empty string
// clears that field. A JSON null leaves it as stored, like an omitted field:
// tool-argument validation treats a null optional property as absent (#665,
// toolschema.OptionalNullAbsent), and models often send null for every
// optional field, which must not wipe the confirmed style or transparency.
func (service *Service) UpdateProductionBrief(
	ctx context.Context,
	ownerID string,
	sessionID string,
	patch map[string]json.RawMessage,
) (previous, stored ProductionBrief, err error) {
	return service.writeProductionBrief(ctx, ownerID, sessionID, func(previous ProductionBrief) (ProductionBrief, error) {
		normalized, err := ValidateProductionBriefChange(service.model3DUsage.Brief, service.model3DUsage.Profiles, service.image2DUsage.Profiles, previous, patch)
		if err != nil {
			return nil, err
		}
		merged := make(ProductionBrief, len(previous))
		for name, value := range previous {
			merged[name] = value
		}
		for name, value := range patch {
			if briefValueEmpty(value) {
				continue
			}
			if normalized, present := normalized[name]; present {
				merged[name] = normalized
				continue
			}
			delete(merged, name)
		}
		return merged, nil
	})
}

// writeProductionBrief is the one read-merge-validate-write loop of the brief.
// The conditional update makes the previous value truthful for the audit; a
// conflict re-reads and recomputes instead of overwriting the other writer.
func (service *Service) writeProductionBrief(
	ctx context.Context,
	ownerID, sessionID string,
	transform func(ProductionBrief) (ProductionBrief, error),
) (previous, stored ProductionBrief, err error) {
	if !service.ProductionBriefEnabled() {
		return nil, nil, ErrProductionBriefUnavailable
	}
	for attempt := 0; attempt < productionBriefWriteAttempts; attempt++ {
		before, found, err := service.repository.SessionBrief(ctx, ownerID, sessionID)
		if err != nil {
			return nil, nil, err
		}
		if !found {
			return nil, nil, ErrSessionNotFound
		}
		next, err := transform(before)
		if err != nil {
			return nil, nil, err
		}
		found, conflict, err := service.repository.ReplaceSessionBrief(ctx, ownerID, sessionID, before, next)
		if err != nil {
			return nil, nil, err
		}
		if !found {
			return nil, nil, ErrSessionNotFound
		}
		if conflict {
			continue
		}
		// A purpose card the Agent opened before this write is now answered by
		// the value the brief carries. Answering twice is harmless: a closed
		// card is left as it is. The 3D and 2D purposes settle their own card
		// by the argument each kind writes (#239).
		if purpose := next.Text(productionBriefPurposeField(service.model3DUsage.Brief)); purpose != "" {
			service.settleUsageProfileChoice(ctx, ownerID, sessionID, service.usageProfileKind, purpose)
		}
		if imageUse := next.Text(productionBriefImageUseField(service.model3DUsage.Brief)); imageUse != "" {
			service.settleUsageProfileChoice(ctx, ownerID, sessionID, service.imageUsageProfileKind, imageUse)
		}
		return before, next, nil
	}
	return nil, nil, ErrProductionBriefConflict
}

// productionBriefPurposeField is the declared profile field's name. Locating
// it by type keeps a renamed Schema field working without a code change (#103
// review C3).
func productionBriefPurposeField(brief catalog.ChatProductionBriefSchema) string {
	return brief.FieldNameOfType("profile")
}

// productionBriefIntegerField is the declared integer field's name, the one
// carrying the session triangle override. Locating it by type keeps a renamed
// Schema field working without a code change (#103 review C3).
func productionBriefIntegerField(brief catalog.ChatProductionBriefSchema) string {
	return brief.FieldNameOfType("integer")
}

// productionBriefImageUseField is the declared image_profile field's name, the
// one carrying the session's 2D purpose (#239).
func productionBriefImageUseField(brief catalog.ChatProductionBriefSchema) string {
	return brief.FieldNameOfType("image_profile")
}

func briefValueEmpty(value json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(value))
	return trimmed == "" || trimmed == "null"
}

// SessionExplicitModel3D reads the 3D model the person explicitly picked in
// the session. An empty string means no explicit pick.
func (service *Service) SessionExplicitModel3D(ctx context.Context, ownerID, sessionID string) (string, error) {
	model, found, err := service.repository.SessionExplicitModel3D(ctx, ownerID, sessionID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", ErrSessionNotFound
	}
	return model, nil
}

// SetExplicitModel3D records the person's explicit 3D model pick for the
// session; an empty model clears it. The pick is only a lock the generation
// tools honor; it submits nothing.
func (service *Service) SetExplicitModel3D(ctx context.Context, ownerID, sessionID, model string) (string, error) {
	model = strings.TrimSpace(model)
	if model != "" && !explicitModel3DName.MatchString(model) {
		return "", ErrInvalidExplicitModel3D
	}
	// The lock is honored by every 3D tool, so a token that names no enabled
	// 3D Offering would refuse the whole session instead of one step (#103
	// review C4).
	if model != "" && service.explicitModel3DValid != nil && !service.explicitModel3DValid(model) {
		return "", ErrInvalidExplicitModel3D
	}
	found, err := service.repository.SetSessionExplicitModel3D(ctx, ownerID, sessionID, model)
	if err != nil {
		return "", err
	}
	if !found {
		return "", ErrSessionNotFound
	}
	return model, nil
}

// SessionExplicitModelImage reads the 2D model the person explicitly picked in
// the session (#239). An empty string means no explicit pick.
func (service *Service) SessionExplicitModelImage(ctx context.Context, ownerID, sessionID string) (string, error) {
	model, found, err := service.repository.SessionExplicitModelImage(ctx, ownerID, sessionID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", ErrSessionNotFound
	}
	return model, nil
}

// SetExplicitModelImage records the person's explicit 2D model pick for the
// session; an empty model clears it. The pick is only a lock the image tools
// honor; it submits nothing.
func (service *Service) SetExplicitModelImage(ctx context.Context, ownerID, sessionID, model string) (string, error) {
	model = strings.TrimSpace(model)
	if model != "" && !explicitModel3DName.MatchString(model) {
		return "", ErrInvalidExplicitModelImage
	}
	if model != "" && service.explicitModelImageValid != nil && !service.explicitModelImageValid(model) {
		return "", ErrInvalidExplicitModelImage
	}
	found, err := service.repository.SetSessionExplicitModelImage(ctx, ownerID, sessionID, model)
	if err != nil {
		return "", err
	}
	if !found {
		return "", ErrSessionNotFound
	}
	return model, nil
}

// AskChoiceArguments is one generic choice card the Agent asks for (#103,
// #239). Options is only read for a kind whose option_source is agent (the
// direction card); the server builds the options of a purpose kind.
type AskChoiceArguments struct {
	Kind        string
	Question    string
	Recommended string
	Options     []ChoiceOptionInput
	// Proposal is the Agent's exact proposal whose confirmation an
	// agent_proposal card offers. It is the target tool's arguments object.
	Proposal json.RawMessage
}

// ChoiceOptionInput is one Agent-supplied option of a direction card. ID is
// the bounded token the answer writes into the target tool's argument; Label
// and Description are what the person reads. Arguments, when present, is the
// exact target-tool argument object the answer replays (#242);
// Thumbnail names a session picture handle the card shows.
type ChoiceOptionInput struct {
	ID          string
	Label       string
	Description string
	Thumbnail   string
	Arguments   json.RawMessage
	// Action is what the page does when the person picks the option (#374);
	// only a kind that declares actions accepts one.
	Action *ChoiceAction
	// Steps are the paid steps the Agent says the option runs (#549). A kind
	// that declares steps accepts at most one: one option does one thing.
	Steps []ChoiceStep
}

// choiceQuestionMaxRunes is ask_choice's declared question maxLength, the
// same way the tool's option label and description bounds are applied.
const choiceQuestionMaxRunes = 300

// AskChoice opens a generic card of a kind the Schema declares. The usage
// profile kind builds its options from model3d_usage.profiles; each option's
// arguments are the target tool's declared argument filled with the profile
// id, so the answer continuation calls exactly that tool. A recommended id
// that names no option is ignored. One reply opens at most one card: while a
// card another call of this reply opened is pending, a call that passes the
// card's own checks is ErrChoiceOpenInReply and nothing is stored (#615).
func (service *Service) AskChoice(
	ctx context.Context,
	command ToolCommand,
	kind catalog.ChatChoiceKindSchema,
	arguments AskChoiceArguments,
) (ToolResult, error) {
	if service.choices == nil {
		return ToolResult{Error: "choice cards unavailable", NoSubmission: true}, nil
	}
	recommended := strings.TrimSpace(arguments.Recommended)
	type optionSpec struct {
		id, label, description string
		thumbnail              string
		arguments              json.RawMessage
		action                 *ChoiceAction
		step                   choiceStepQuote
	}
	var specs []optionSpec
	var proposalOptions []ChoiceOption
	defaultOptionID := ""
	var defaultArguments json.RawMessage
	switch kind.OptionSource {
	case "usage_profiles":
		for _, profile := range service.model3DUsage.Profiles {
			specs = append(specs, optionSpec{id: profile.ID, label: profile.Label, description: profile.Description})
		}
		// The declared default purpose is the card's default (#381): the
		// person can accept it instead of picking, and the answer runs the
		// target tool with that purpose. A Catalog whose default names no
		// declared purpose simply has no default.
		if kind.Argument != "" {
			for _, profile := range service.model3DUsage.Profiles {
				if profile.ID != service.model3DUsage.DefaultProfile {
					continue
				}
				encoded, err := json.Marshal(map[string]string{kind.Argument: profile.ID})
				if err != nil {
					return ToolResult{Error: "choice card unavailable", NoSubmission: true}, nil
				}
				defaultOptionID, defaultArguments = profile.ID, encoded
				break
			}
		}
	case "image_usage_profiles":
		for _, profile := range service.image2DUsage.Profiles {
			specs = append(specs, optionSpec{id: profile.ID, label: profile.Label, description: profile.Description})
		}
	case "concept_quantities":
		// The quantity card (#360) asks how many low-cost sketches to draw.
		// Its options are counts the server builds; the answer is the chosen
		// count itself, not a target-tool call. The reply that opens it draws
		// no concept sketch; since #873 it may already hold the default single
		// refine_image picture, which the card never blocks.
		concept := service.conceptDirections
		quantity := concept.Quantity
		if !concept.Enabled || quantity.MinCount < 1 || quantity.MaxCount < quantity.MinCount {
			return ToolResult{Error: "choice kind unavailable", NoSubmission: true}, nil
		}
		for _, call := range command.EarlierCalls {
			if call.Name == concept.SketchTool {
				return ToolResult{Error: quantity.SketchRefusal, NoSubmission: true}, nil
			}
		}
		for count := quantity.MinCount; count <= quantity.MaxCount; count++ {
			text := strconv.Itoa(count)
			arguments, err := json.Marshal(map[string]int{"count": count})
			if err != nil {
				return ToolResult{Error: "choice card unavailable", NoSubmission: true}, nil
			}
			specs = append(specs, optionSpec{
				id:          text,
				label:       strings.ReplaceAll(quantity.OptionLabel, "{count}", text),
				description: strings.ReplaceAll(quantity.OptionDescription, "{count}", text),
				arguments:   arguments,
			})
		}
	case "agent":
		concept := service.conceptDirections
		isConcept := concept.Enabled && kind.ID == concept.Kind
		minOptions := 2
		maxOptions := service.choiceMaxOptions
		// A kind may only narrow the card's default bounds (#374).
		if kind.MinOptions >= 2 {
			minOptions = kind.MinOptions
		}
		if kind.MaxOptions > 0 && (maxOptions <= 0 || kind.MaxOptions < maxOptions) {
			maxOptions = kind.MaxOptions
		}
		sketches := 0
		sketchTasks := map[string]bool{}
		if isConcept {
			minOptions = concept.MinCount
			if concept.MaxCount > 0 && (maxOptions <= 0 || concept.MaxCount < maxOptions) {
				maxOptions = concept.MaxCount
			}
			for _, call := range command.EarlierCalls {
				if call.Name != concept.SketchTool {
					continue
				}
				sketches++
				if call.TaskID != "" {
					sketchTasks[call.TaskID] = true
				}
			}
			// #360: when the person chose a count on the quantity card, the
			// direction card must converge exactly that many sketches; a
			// chosen count of one draws no direction card at all. A sketch
			// refused before it ran has no Task and is not one too many (#1447).
			if chosen, ok := service.selectedConceptQuantity(ctx, command); ok {
				if chosen < concept.MinCount || sketches < chosen || len(sketchTasks) > chosen {
					return ToolResult{Error: "choice options invalid", NoSubmission: true}, nil
				}
				if maxOptions <= 0 || chosen < maxOptions {
					maxOptions = chosen
				}
			} else if sketches < concept.MinCount {
				// The card converges directions that were really drawn first: a
				// concept card without the declared minimum of sketches in this
				// reply would ask the person to choose nothing (#242).
				return ToolResult{Error: "choice options invalid", NoSubmission: true}, nil
			}
		}
		if len(arguments.Options) < minOptions || (maxOptions > 0 && len(arguments.Options) > maxOptions) {
			bound := fmt.Sprintf("at least %d options", minOptions)
			if maxOptions > 0 {
				bound = fmt.Sprintf("%d to %d options", minOptions, maxOptions)
			}
			return choiceOptionsInvalid("this card takes " + bound), nil
		}
		if isConcept && len(arguments.Options) > sketches {
			return ToolResult{Error: "choice options invalid", NoSubmission: true}, nil
		}
		seen := map[string]bool{}
		var otherModel, unknownService []string
		for _, option := range arguments.Options {
			id := strings.TrimSpace(option.ID)
			label := strings.TrimSpace(option.Label)
			description := strings.TrimSpace(option.Description)
			if id == "" || label == "" || !explicitModel3DName.MatchString(id) || seen[id] {
				return ToolResult{Error: "choice options invalid", NoSubmission: true}, nil
			}
			seen[id] = true
			labelLimit, descriptionLimit := 120, 300
			if isConcept {
				labelLimit, descriptionLimit = concept.MaxLabelCharacters, concept.MaxDescriptionCharacters
			}
			if len([]rune(label)) > labelLimit || len([]rune(description)) > descriptionLimit {
				return ToolResult{Error: "choice options invalid", NoSubmission: true}, nil
			}
			optionArguments := option.Arguments
			if isConcept {
				argumentsObject, valid := service.conceptOptionArguments(kind.ToolName, option.Arguments)
				if !valid || len(option.Arguments) > concept.MaxArgumentsBytes {
					return ToolResult{Error: "choice options invalid", NoSubmission: true}, nil
				}
				optionArguments = argumentsObject
			} else if kind.ToolName == "" {
				// No target tool (#374): the answer is the chosen option itself,
				// so the option carries no call arguments.
				optionArguments = json.RawMessage(`{}`)
			} else {
				if kind.Argument == "" {
					return ToolResult{Error: "choice options invalid", NoSubmission: true}, nil
				}
				encoded, err := json.Marshal(map[string]string{kind.Argument: id})
				if err != nil {
					return ToolResult{Error: "choice card unavailable", NoSubmission: true}, nil
				}
				optionArguments = encoded
			}
			thumbnail := ""
			if isConcept && strings.TrimSpace(option.Thumbnail) != "" {
				// An unresolvable or foreign sketch only loses its thumbnail;
				// the card itself stays useful as text (#242).
				thumbnail = service.conceptThumbnailURL(command, sketchTasks, option.Thumbnail)
			}
			action, reason := service.choiceOptionAction(kind, option.Action, command)
			if reason != "" {
				return choiceOptionsInvalid(reason), nil
			}
			step, refusal := service.choiceOptionStep(kind, id, option.Steps, action, command)
			if refusal != nil {
				return *refusal, nil
			}
			step, services := service.settleProcessingStep(ctx, command, step, action, label, description)
			step, held, mentioned := service.takeHeldStep(ctx, command, step, action, arguments.Options, label, description)
			step = service.priceChoiceStep(ctx, command, step, action, held)
			// The Agent reads which value to write, not only which option.
			values := func(models []string) string {
				return fmt.Sprintf("%s (step.model: %s)", id, strings.Join(models, " | "))
			}
			// The held service comes first: the text does not name it and the card
			// may not quote it (#1430). A processing step's mentioned services are
			// read from the label alone, so the ones the description names follow.
			models := mentioned
			for _, model := range service.otherModelsInChoiceText(step, action, label+"\n"+description) {
				if !slices.Contains(models, model) {
					models = append(models, model)
				}
			}
			if len(models) > 0 {
				otherModel = append(otherModel, values(models))
			} else if len(services) > 0 && step.step.Model == "" {
				unknownService = append(unknownService, values(services))
			}
			specs = append(specs, optionSpec{id: id, label: label, description: description,
				thumbnail: thumbnail, arguments: append(json.RawMessage(nil), optionArguments...), action: action, step: step})
		}
		// #1202: a card whose options all name no step is handed back once, so
		// the Agent can add the step of a paid option; the person never sees it.
		// #1361: so is a card whose option names a model in its text but not in
		// its step, which would show another model's price, and (#1376) one whose
		// processing step could run on services of different prices.
		// The reply's earlier calls are durable, so a replay decides the same.
		if kind.Step != nil {
			asked, repeated := 0, false
			for _, call := range command.EarlierCalls {
				if call.Name == command.Call.Name {
					asked++
					repeated = repeated || sameJSON(call.Arguments, command.Call.Arguments)
				}
			}
			if asked == 0 && strings.TrimSpace(kind.Step.MissingStepCorrection) != "" &&
				!slices.ContainsFunc(specs, func(spec optionSpec) bool { return spec.step.step != nil || spec.action != nil }) {
				return ToolResult{Error: kind.Step.MissingStepCorrection, NoSubmission: true, NotFailure: true}, nil
			}
			// The reply's first call may have been handed back or refused for
			// another reason, so a changed second one is still checked: the wrong
			// price must not slip through behind it. The same card again, or a
			// third call, opens.
			if asked < 2 && !repeated {
				var corrections []string
				for _, correction := range []struct {
					text    string
					options []string
				}{{kind.Step.MissingModelCorrection, otherModel}, {kind.Step.MissingServiceCorrection, unknownService}} {
					if strings.TrimSpace(correction.text) != "" && len(correction.options) > 0 {
						corrections = append(corrections, strings.ReplaceAll(correction.text, "{options}", strings.Join(correction.options, ", ")))
					}
				}
				if len(corrections) > 0 {
					return ToolResult{Error: strings.Join(corrections, "\n\n"), NoSubmission: true, NotFailure: true}, nil
				}
			}
		}
	case "agent_proposal":
		// The Agent's confirmation card offers its exact proposal as accept
		// and a decline that writes nothing (#250). Opening the card itself
		// writes no anchor.
		var values map[string]json.RawMessage
		if len(arguments.Proposal) == 0 || json.Unmarshal(arguments.Proposal, &values) != nil || values == nil {
			return ToolResult{Error: "choice card unavailable", NoSubmission: true}, nil
		}
		declined, err := json.Marshal(map[string]string{kind.Argument: visualAnchorActionDecline})
		if err != nil {
			return ToolResult{Error: "choice card unavailable", NoSubmission: true}, nil
		}
		accept := ChoiceOption{ID: visualAnchorAcceptOption, Label: kind.AcceptLabel, Description: kind.Question,
			Arguments: append(json.RawMessage(nil), arguments.Proposal...)}
		decline := ChoiceOption{ID: visualAnchorDeclineOption, Label: kind.DeclineLabel, Arguments: declined}
		switch recommended {
		case visualAnchorAcceptOption:
			accept.Recommended = true
		case visualAnchorDeclineOption:
			decline.Recommended = true
		default:
			recommended = ""
		}
		proposalOptions = []ChoiceOption{accept, decline}
	default:
		return ToolResult{Error: "choice kind unavailable", NoSubmission: true}, nil
	}
	var options []ChoiceOption
	if proposalOptions != nil {
		options = proposalOptions
	} else {
		if len(specs) == 0 {
			return ToolResult{Error: "choice kind unavailable", NoSubmission: true}, nil
		}
		options = make([]ChoiceOption, 0, len(specs))
		seenRecommended := false
		for _, spec := range specs {
			optionArguments := spec.arguments
			if len(optionArguments) == 0 {
				encoded, err := json.Marshal(map[string]string{kind.Argument: spec.id})
				if err != nil {
					return ToolResult{Error: "choice card unavailable", NoSubmission: true}, nil
				}
				optionArguments = encoded
			}
			option := ChoiceOption{
				ID:           spec.id,
				Label:        spec.label,
				Description:  spec.description,
				ThumbnailURL: spec.thumbnail,
				Arguments:    optionArguments,
				Action:       spec.action,
			}
			if spec.step.step != nil {
				option.Step = spec.step.step
				option.CreditsMetered = spec.step.metered
				option.EstimatedCredits = spec.step.credits
				option.NativeQuote = spec.step.native
			}
			if recommended != "" && spec.id == recommended {
				option.Recommended = true
				seenRecommended = true
			}
			options = append(options, option)
		}
		if !seenRecommended {
			recommended = ""
		}
	}
	if len(options) == 0 {
		return ToolResult{Error: "choice kind unavailable", NoSubmission: true}, nil
	}
	// The card keeps the Agent's own question (#699) within ask_choice's
	// declared maxLength; a longer one is dropped for the kind's default.
	asked := strings.TrimSpace(arguments.Question)
	if len([]rune(asked)) > choiceQuestionMaxRunes {
		asked = ""
	}
	question := asked
	if question == "" {
		question = kind.Question
	}
	// The card's own refusals above come first; a valid second card of the
	// same reply is refused here, before it could supersede the first (#615).
	if open, err := service.replyChoicePending(ctx, command); err != nil {
		return ToolResult{}, err
	} else if open {
		return ToolResult{}, ErrChoiceOpenInReply
	}
	choice, err := service.choices.CreateChoice(ctx, Choice{
		OwnerID:            command.OwnerID,
		SessionID:          command.SessionID,
		AssistantMessageID: command.AssistantMessageID,
		CallID:             command.Call.ID,
		ToolName:           kind.ToolName,
		Kind:               kind.ID,
		Question:           asked,
		Capability:         kind.ID,
		StepIndex:          -1,
		Options:            options,
		DefaultOptionID:    defaultOptionID,
		AllowDefault:       defaultOptionID != "",
		DefaultArguments:   defaultArguments,
		State:              ChoicePending,
		CreatedAt:          service.clock(),
	})
	if err != nil {
		if errors.Is(err, ErrSessionNotFound) {
			return ToolResult{Error: "session not found", NoSubmission: true}, nil
		}
		return ToolResult{}, err
	}
	wire := make([]map[string]any, 0, len(choice.Options))
	for _, option := range choice.Options {
		entry := map[string]any{
			"id":            option.ID,
			"label":         option.Label,
			"description":   option.Description,
			"thumbnail_url": option.ThumbnailURL,
			"recommended":   option.Recommended,
		}
		if option.Action != nil {
			entry["action"] = option.Action
		}
		if option.Step != nil {
			// #549: the one step the option runs and the server's quote of it.
			entry["step"] = option.Step
			entry["credits_metered"] = option.CreditsMetered
			entry["estimated_credits"] = option.EstimatedCredits
			if option.NativeQuote != nil {
				entry["native_quote"] = option.NativeQuote
			}
		}
		wire = append(wire, entry)
	}
	content, err := json.Marshal(map[string]any{
		"success":         false,
		"choice_required": true,
		"choice_id":       choice.ID,
		"kind":            kind.ID,
		"question":        question,
		"recommended":     recommended,
		"options":         wire,
		"message":         kind.Message,
	})
	if err != nil {
		return ToolResult{Error: "choice card unavailable", NoSubmission: true}, nil
	}
	// #827: a replayed call gets its stored card back from CreateChoice in
	// whatever state it is now; only a card still waiting for the person ends
	// the reply or stands in for its text.
	return ToolResult{AgentContent: string(content), NoSubmission: true,
		ChoiceOpened: choice.State == ChoicePending}, nil
}

// choiceOptionsInvalid refuses an Agent-supplied option list with the reason
// the Agent needs to correct it (#374).
// replyChoicePending reports whether another call of this Agent reply already
// opened a card that is still pending (#615). Creating a card supersedes the
// session's other pending cards, so only the newest card can be pending; the
// same call replayed (a resumed reply) is not "another" card and gets its
// stored card back from CreateChoice.
func (service *Service) replyChoicePending(ctx context.Context, command ToolCommand) (bool, error) {
	if command.AssistantMessageID == "" {
		return false, nil
	}
	newest, err := service.choices.ListChoices(ctx, command.OwnerID, command.SessionID, 1)
	if err != nil {
		return false, err
	}
	for _, choice := range newest {
		if choice.State == ChoicePending && choice.AssistantMessageID == command.AssistantMessageID &&
			choice.CallID != command.Call.ID {
			return true, nil
		}
	}
	return false, nil
}

func choiceOptionsInvalid(reason string) ToolResult {
	return ToolResult{Error: "choice options invalid: " + reason, NoSubmission: true}
}

// choiceOptionAction checks the action an Agent put on an option (#374): the
// kind must declare the action and, for switch_operation, the operation must
// be one the session may switch to. It returns the action to store, or the
// reason the option is refused. The server only stores the action; the page
// performs it, through the session's function selection, when the person
// picks the option.
func (service *Service) choiceOptionAction(
	kind catalog.ChatChoiceKindSchema,
	action *ChoiceAction,
	command ToolCommand,
) (*ChoiceAction, string) {
	if action == nil {
		return nil, ""
	}
	if !slices.Contains(kind.Actions, action.Type) {
		return nil, fmt.Sprintf("action %q is not allowed on this card", action.Type)
	}
	operationID := strings.TrimSpace(action.OperationID)
	switch action.Type {
	case catalog.ChoiceActionClearOperation:
		if operationID != "" {
			return nil, "clear_operation takes no operation_id"
		}
		return &ChoiceAction{Type: action.Type}, ""
	case catalog.ChoiceActionContinueOnCanvas:
		// #709: the page sends the person's previous message again as a
		// canvas turn; there is no function to name.
		if operationID != "" {
			return nil, "continue_on_canvas takes no operation_id"
		}
		return &ChoiceAction{Type: action.Type}, ""
	case catalog.ChoiceActionSwitchOperation:
		targets := SwitchableHarnessOperations(service.harnessOperations, command.Options.Harness)
		ids := make([]string, 0, len(targets))
		for _, target := range targets {
			if target.ID == operationID {
				return &ChoiceAction{Type: action.Type, OperationID: operationID}, ""
			}
			ids = append(ids, target.ID)
		}
		return nil, fmt.Sprintf("switch_operation needs an operation_id from switchable_operations (one of: %s)", strings.Join(ids, ", "))
	}
	return nil, fmt.Sprintf("action %q is not allowed on this card", action.Type)
}

// choiceStepQuote is the one step of an option and the server's quote of it.
type choiceStepQuote struct {
	step    *ChoiceStep
	metered bool
	credits int
	native  *schema.NativeQuote
	// offering is the one quoted.
	offering generation.Offering
}

// choiceOptionStep checks the step an Agent put on a direction-card option
// (#549) and quotes it from the Offering the step would run, never from the
// Agent. One option does one thing: more than one step, or a switch to a
// function plus another step, is refused in the kind's Schema words. A switch
// to a function is that function's step. The step must be a paid tool this
// turn can run with one of its declared capabilities (required when the tool
// declares several), and the server must be able to quote it. A step that names
// its model (#1361) is quoted at that model, or refused when the model is not
// one the tool can run now or is not the person's locked one.
func (service *Service) choiceOptionStep(kind catalog.ChatChoiceKindSchema, optionID string, steps []ChoiceStep,
	action *ChoiceAction, command ToolCommand) (choiceStepQuote, *ToolResult) {
	if kind.Step == nil {
		if len(steps) > 0 {
			refusal := choiceOptionsInvalid("this card's options take no step")
			return choiceStepQuote{}, &refusal
		}
		return choiceStepQuote{}, nil
	}
	oneThing := &ToolResult{Error: strings.ReplaceAll(kind.Step.OneStepRefusal, "{option}", optionID), NoSubmission: true}
	if len(steps) > 1 {
		return choiceStepQuote{}, oneThing
	}
	var chosen *ChoiceStep
	if len(steps) == 1 {
		chosen = &ChoiceStep{Tool: strings.TrimSpace(steps[0].Tool), Capability: strings.TrimSpace(steps[0].Capability),
			Model: strings.TrimSpace(steps[0].Model)}
	}
	var switchedModels []string
	if action != nil && action.Type == catalog.ChoiceActionSwitchOperation {
		for _, operation := range service.harnessOperations {
			if operation.ID != action.OperationID {
				continue
			}
			switched := &ChoiceStep{Tool: operation.ToolName, Capability: string(operation.Capability)}
			if chosen != nil && (chosen.Tool != switched.Tool ||
				(chosen.Capability != "" && chosen.Capability != switched.Capability)) {
				return choiceStepQuote{}, oneThing
			}
			if chosen != nil && chosen.Model != "" {
				refusal := choiceOptionsInvalid("an option with switch_operation runs the service of that function; omit step.model")
				return choiceStepQuote{}, &refusal
			}
			chosen, switchedModels = switched, operation.ModelIDs
		}
	}
	if chosen == nil {
		return choiceStepQuote{}, nil
	}
	invalid := func(reason string) (choiceStepQuote, *ToolResult) {
		refusal := choiceOptionsInvalid(reason)
		return choiceStepQuote{}, &refusal
	}
	capabilities, paid := service.choiceStepTools[chosen.Tool]
	if !paid {
		return invalid(fmt.Sprintf("step.tool %q is not a paid tool", chosen.Tool))
	}
	if command.ToolAvailable != nil && !command.ToolAvailable(chosen.Tool) {
		return invalid(fmt.Sprintf("step.tool %q is not available in this turn", chosen.Tool))
	}
	switch {
	case chosen.Capability == "" && len(capabilities) == 1:
		chosen.Capability = capabilities[0]
	case chosen.Capability == "" && len(capabilities) > 1:
		return invalid(fmt.Sprintf("step.capability is required for %s (one of: %s)", chosen.Tool, strings.Join(capabilities, ", ")))
	case chosen.Capability != "" && !slices.Contains(capabilities, chosen.Capability):
		return invalid(fmt.Sprintf("step.capability %q is not a capability of %s (one of: %s)", chosen.Capability,
			chosen.Tool, strings.Join(capabilities, ", ")))
	}
	if chosen.Capability == "" || service.productionPlans == nil {
		return invalid(fmt.Sprintf("step %s has no server credit estimate", chosen.Tool))
	}
	var models []string
	if chosen.Model != "" {
		if service.productionPlans.StepModels != nil {
			models = service.productionPlans.StepModels(chosen.Tool, chosen.Capability)
		}
		if len(models) == 0 {
			return invalid(fmt.Sprintf("%s takes no model for %s; omit step.model", chosen.Tool, chosen.Capability))
		}
		named, found := MatchModel(service.productionPlans.availableOfferings(chosen.Capability), chosen.Model)
		index := slices.IndexFunc(models, func(model string) bool { return found && ModelNameMatches(named, model) })
		if index < 0 {
			return invalid(fmt.Sprintf("step.model %q is not available for %s with %s (one of: %s)", chosen.Model,
				chosen.Tool, chosen.Capability, strings.Join(models, ", ")))
		}
		if fixed := fixedFunctionService(command, action); fixed != "" && fixed != string(named.ID) {
			return invalid(fmt.Sprintf("the selected function runs %s; step.model cannot change it", fixed))
		}
		chosen.Model = models[index]
	}
	var offering generation.Offering
	var refusal string
	if fixed := fixedFunctionService(command, action); fixed != "" {
		offering, refusal = service.fixedFunctionOffering(fixed, chosen.Capability)
	} else if only, found := service.onlyFunctionOffering(action, chosen.Capability, switchedModels); found {
		offering = only
	} else {
		offering, _, refusal = service.productionPlans.stepOffering(command, chosen.Capability, chosen.Model, service.choiceStepMaskTools[chosen.Tool])
		if refusal == "" {
			offering = service.productionPlans.multiviewStepOffering(command, *chosen, offering)
		}
	}
	if refusal != "" {
		return invalid(refusal)
	}
	if unpriced(offering) {
		return invalid(fmt.Sprintf("step %s has no server credit estimate", chosen.Capability))
	}
	return quoteChoiceStep(chosen, offering), nil
}

// unpriced reports a metered service without an estimate of what it costs.
func unpriced(offering generation.Offering) bool {
	return offering.CreditsMetered && budget.EstimateOffering(offering).Micros <= 0
}

func quoteChoiceStep(step *ChoiceStep, offering generation.Offering) choiceStepQuote {
	quote := choiceStepQuote{step: step, metered: offering.CreditsMetered, offering: offering}
	if offering.NativePricing != nil {
		quote.native, _ = offering.DefaultNativeQuote(nil)
	} else {
		quote.credits = offering.QuotedCredits()
	}
	return quote
}

// fixedFunctionService is the Offering ID the function the person fixed runs
// when the option is picked: its tool runs only that service, whatever the
// session's own model is. clear_operation frees it before the step runs and
// switch_operation replaces it.
func fixedFunctionService(command ToolCommand, action *ChoiceAction) string {
	fixed := command.Options.Harness
	if fixed == nil || fixed.Selection.OperationID == "" || action != nil &&
		(action.Type == catalog.ChoiceActionClearOperation || action.Type == catalog.ChoiceActionSwitchOperation) {
		return ""
	}
	return fixed.Selection.OfferingID
}

// fixedFunctionOffering is that service for the option's capability, so the
// card shows the price of what the click runs (#1361). When it cannot run the
// capability now the click would run nothing, so the option is refused.
func (service *Service) fixedFunctionOffering(fixed, capability string) (generation.Offering, string) {
	for _, offering := range service.productionPlans.availableOfferings(capability) {
		if string(offering.ID) == fixed {
			return offering, ""
		}
	}
	return generation.Offering{}, fmt.Sprintf("the selected function runs %s, which cannot run %s now; "+
		"give the option the clear_operation or switch_operation action, or offer another step", fixed, capability)
}

// onlyFunctionOffering is the service the page fixes by itself when an option
// switches to a function (switch_operation) that one available service runs, or
// that lists its models (the first available one):
// the person sees no other price than the card's, so the card quotes that
// service and not the session's own model (#1361). With several services the
// person picks one in the function panel.
func (service *Service) onlyFunctionOffering(action *ChoiceAction, capability string, models []string) (generation.Offering, bool) {
	if action == nil || action.Type != catalog.ChoiceActionSwitchOperation {
		return generation.Offering{}, false
	}
	running := service.productionPlans.availableOfferings(capability)
	if len(models) > 0 {
		running = slices.DeleteFunc(running, func(offering generation.Offering) bool {
			return !slices.Contains(models, offering.ModelID)
		})
		// The operation lists its models in order of preference, and the page
		// takes the first one that is available (harnessAutoSelectOffering).
		for _, model := range models {
			first := slices.DeleteFunc(slices.Clone(running), func(offering generation.Offering) bool { return offering.ModelID != model })
			if len(first) > 0 {
				running = first
				break
			}
		}
	}
	if len(running) != 1 {
		return generation.Offering{}, false
	}
	return running[0], true
}

// otherModelsInChoiceText lists the step.model values of the models or services
// of the step's capability that an option's text names and the card does not
// quote, while the step names none (#1361, #1376). A brand with several services
// lists them all. Only a tool that takes one is judged. An option that switches
// to a function takes no step.model, so it is not judged either.
func (service *Service) otherModelsInChoiceText(quote choiceStepQuote, action *ChoiceAction, text string) []string {
	if quote.step == nil || quote.step.Model != "" || service.productionPlans.StepModels == nil ||
		action != nil && action.Type == catalog.ChoiceActionSwitchOperation {
		return nil
	}
	var named []string
	models := service.productionPlans.StepModels(quote.step.Tool, quote.step.Capability)
	words := modelWords(text)
	quoted := modelWords(modelTitle(quote.offering))
	for _, offering := range service.productionPlans.availableOfferings(quote.step.Capability) {
		if quote.offering.Domain == generation.DomainProcessing {
			if slices.Contains(models, string(offering.ID)) && namesOtherService(text, quote.offering, offering) {
				named = append(named, string(offering.ID))
			}
			continue
		}
		title := modelWords(modelTitle(offering))
		names := namesModel(words, title) || namesModel(words, modelWords(offering.ModelID))
		if title == quoted {
			names = namesSameTitledModel(words, title, quote.offering, offering)
		}
		if names && slices.Contains(models, offering.ModelID) && !slices.Contains(named, offering.ModelID) {
			named = append(named, offering.ModelID)
		}
	}
	return named
}

// NamedTwin returns the Offering of others that a person's text names, sold by
// another provider under chosen's title (#1471: Nano Banana 3 of Google and of
// Meshy). None when the text names chosen just as clearly. A mention that
// declined reports at its offset ("not Meshy's Nano Banana 3") names nothing.
func NamedTwin(text string, chosen generation.Offering, others []generation.Offering, declined func(text string, at int) bool) (generation.Offering, bool) {
	// A line break ends a clause, and modelWords folds it into a space.
	words, title := modelWords(strings.ReplaceAll(text, "\n", "；")), modelWords(modelTitle(chosen))
	for _, other := range others {
		if other.ProviderID == chosen.ProviderID || modelWords(modelTitle(other)) != title {
			continue
		}
		kept := withoutDeclined(words, title, declined, chosen, other)
		if namesSameTitledModel(kept, title, chosen, other) {
			return other, !namesSameTitledModel(kept, title, other, chosen)
		}
	}
	return generation.Offering{}, false
}

// withoutDeclined cuts the declined mentions of same-titled models out of a
// text (as modelWords): the model ID or the title, with the brand before it.
func withoutDeclined(words, title string, declined func(text string, at int) bool, offerings ...generation.Offering) string {
	var names, brands []string
	for _, offering := range offerings {
		names = append(names, modelWords(offering.ModelID))
		for _, brand := range ServiceBrands(offering) {
			brands = append(brands, ASCIILower(brand))
		}
	}
	for _, name := range append(names, title) {
		offsets := WordOffsets(words, name)
		for index := len(offsets) - 1; index >= 0; index-- {
			at := offsets[index]
			start, before := at, strings.TrimRight(words[:at], " ")
			for _, link := range []string{"的", "'s", "’s"} {
				before = strings.TrimSuffix(before, link)
			}
			before = strings.TrimRight(before, " ")
			for _, brand := range brands {
				if strings.HasSuffix(before, brand) {
					start = min(start, len(before)-len(brand))
				}
			}
			if declined(words, start) {
				words = words[:start] + ";" + words[at+len(name):]
			}
		}
	}
	return words
}

// namesSameTitledModel reports whether an option's text (as modelWords) names
// other, which another provider sells under the quoted model's title (#1471:
// Nano Banana 3 of Google and of Meshy). The title alone does not tell them
// apart; the full name, the model ID, or the title with a brand the quoted one
// does not have written right next to it does. A brand elsewhere in the text
// may speak of another step ("then make it 3D with Meshy").
func namesSameTitledModel(words, title string, quoted, other generation.Offering) bool {
	if other.ProviderID == quoted.ProviderID {
		return false
	}
	// "Nano Banana 3（Meshy）" and "Meshy 的 Nano Banana 3" are written with or
	// without spaces, and in English as "Meshy's Nano Banana 3".
	tight := strings.NewReplacer(" (", "(", " （", "(", "（", "(", " ）", ")", "）", ")", " 的 ", "的", " 的", "的", "的 ", "的", "'s ", " ", "’s ", " ")
	words = tight.Replace(words)
	if namesModel(words, tight.Replace(modelWords(other.ModelName))) {
		return true
	}
	if id := modelWords(other.ModelID); id != title && namesModel(words, id) {
		return true
	}
	own := ServiceBrands(quoted)
	for _, brand := range ServiceBrands(other) {
		if slices.ContainsFunc(own, func(name string) bool { return strings.EqualFold(name, brand) }) {
			continue
		}
		brand = ASCIILower(brand)
		if namesModel(words, brand+" "+title) || namesModel(words, brand+"的"+title) || namesModel(words, title+"("+brand) {
			return true
		}
	}
	return false
}

// namesOtherService reports whether the text of a processing option names
// other instead of the quoted service: by a brand the quoted one does not
// have, which is how the tool reads the pick when it runs, or by its full name
// when that is not just the beginning of the quoted one's ("Tripo Rigging" in
// "Tripo Rigging v3.0").
func namesOtherService(text string, quoted, other generation.Offering) bool {
	lower, own := ASCIILower(text), ServiceBrands(quoted)
	for _, brand := range ServiceBrands(other) {
		if !slices.ContainsFunc(own, func(name string) bool { return strings.EqualFold(name, brand) }) &&
			len(WordOffsets(lower, ASCIILower(brand))) > 0 {
			return true
		}
	}
	words, title, ownTitle := modelWords(text), modelWords(modelTitle(other)), modelWords(modelTitle(quoted))
	return title != ownTitle && namesModel(words, title) &&
		!(strings.HasPrefix(ownTitle, title) && namesModel(words, ownTitle))
}

// modelTitle is the part of a model's display name every language writes
// alike: "Meshy T2.5" of "Meshy T2.5 智能拓扑", "Seedream 5.5" of
// "Seedream 5.5 (高质量)".
func modelTitle(offering generation.Offering) string {
	name := offering.ModelName
	if cut := strings.IndexFunc(name, func(r rune) bool { return r == '(' || r >= utf8.RuneSelf }); cut >= 0 {
		name = name[:cut]
	}
	return name
}

// modelWords folds what people write differently in a model name: letter case,
// hyphens, underscores and repeated spaces.
func modelWords(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return r == '-' || r == '_' || unicode.IsSpace(r)
	}), " ")
}

// namesModel reports whether text contains a model name as its own words. A
// name of one word (a bare brand) is too general to say which model it is, and
// "Meshy 7" is not named by "Meshy 7.1".
func namesModel(text, name string) bool {
	if !strings.Contains(name, " ") {
		return false
	}
	alnum := func(char byte) bool { return char >= 'a' && char <= 'z' || char >= '0' && char <= '9' }
	for start := 0; ; {
		index := strings.Index(text[start:], name)
		if index < 0 {
			return false
		}
		at, end := start+index, start+index+len(name)
		if (at == 0 || !alnum(text[at-1])) && (end == len(text) || !alnum(text[end]) &&
			!(text[end] == '.' && end+1 < len(text) && alnum(text[end+1]))) {
			return true
		}
		start = end
	}
}

// choiceKindOf finds the declared choice kind whose options come from one
// option source. Its id and the argument carrying the answer are Schema
// values, so renaming either needs no code change (#103, #239).
func choiceKindOf(kinds []catalog.ChatChoiceKindSchema, source string) *catalog.ChatChoiceKindSchema {
	for _, kind := range kinds {
		if kind.OptionSource == source {
			declared := kind
			return &declared
		}
	}
	return nil
}

// ChangedProductionBriefFields lists the field names whose stored value differs,
// including fields one side does not have. It never returns field text, so an
// audit event can record the shape of a change without copying the brief.
func ChangedProductionBriefFields(previous, next ProductionBrief) []string {
	names := map[string]struct{}{}
	for name := range previous {
		names[name] = struct{}{}
	}
	for name := range next {
		names[name] = struct{}{}
	}
	changed := make([]string, 0, len(names))
	for name := range names {
		before, hadBefore := previous[name]
		after, hadAfter := next[name]
		if hadBefore != hadAfter || string(before) != string(after) {
			changed = append(changed, name)
		}
	}
	sort.Strings(changed)
	return changed
}

// settleUsageProfileChoice answers the session's open usage-profile card when
// the brief now carries the purpose it offered. The answer is recorded with
// the Agent source: the value came from the brief write, not from a click.
func (service *Service) settleUsageProfileChoice(ctx context.Context, ownerID, sessionID string,
	kind *catalog.ChatChoiceKindSchema, value string) {
	if service.choices == nil || value == "" || kind == nil || kind.Argument == "" {
		return
	}
	choices, err := service.choices.ListChoices(ctx, ownerID, sessionID, service.choiceLimit)
	if err != nil {
		return
	}
	now := service.clock()
	for _, choice := range choices {
		if choice.State != ChoicePending || choice.Kind != kind.ID {
			continue
		}
		for _, option := range choice.Options {
			var arguments map[string]json.RawMessage
			var chosen string
			if json.Unmarshal(option.Arguments, &arguments) != nil ||
				json.Unmarshal(arguments[kind.Argument], &chosen) != nil || chosen != value {
				continue
			}
			_, _ = service.choices.AnswerChoice(ctx, ownerID, sessionID, choice.ID, ChoiceRecord{
				OptionID:   option.ID,
				Source:     ChoiceAnsweredByAgent,
				AnsweredAt: now,
			})
			break
		}
	}
}

// ProductionBriefValidationErrorText renders a refused brief through the
// Schema's invalid_template, so the Agent's tool result and the API message
// carry the same wording.
func ProductionBriefValidationErrorText(template string, err error) string {
	var brief *BriefError
	if !errors.As(err, &brief) {
		return ""
	}
	return strings.ReplaceAll(template, "{reason}", brief.Reason)
}

// choiceTargetArgumentIndex turns the declared target tools' parameter names
// into the lookup the concept direction card checks (#242).
func choiceTargetArgumentIndex(targets map[string][]string) map[string]map[string]bool {
	if len(targets) == 0 {
		return nil
	}
	index := make(map[string]map[string]bool, len(targets))
	for tool, names := range targets {
		allowed := make(map[string]bool, len(names))
		for _, name := range names {
			allowed[name] = true
		}
		index[tool] = allowed
	}
	return index
}

// conceptOptionArguments checks one concept direction option's exact
// target-tool arguments: an object whose keys the target tool declares and
// whose prompt is a non-empty string (#242).
func (service *Service) conceptOptionArguments(tool string, raw json.RawMessage) (json.RawMessage, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var values map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil || len(values) == 0 {
		return nil, false
	}
	allowed := service.choiceTargetArguments[tool]
	if allowed == nil {
		return nil, false
	}
	for name := range values {
		if !allowed[name] {
			return nil, false
		}
	}
	var prompt string
	if json.Unmarshal(values["prompt"], &prompt) != nil || strings.TrimSpace(prompt) == "" {
		return nil, false
	}
	return append(json.RawMessage(nil), raw...), true
}

// conceptThumbnailURL resolves an option's sketch handle to a session picture
// URL. The picture must belong to one of the sketches this reply already
// submitted; anything else only loses the thumbnail, never the option.
func (service *Service) conceptThumbnailURL(command ToolCommand, sketchTasks map[string]bool, handle string) string {
	if len(sketchTasks) == 0 || !service.handles.Enabled() {
		return ""
	}
	resolved, err := service.handles.ResolveHandles(command.ReferenceHistory(), command.Options.Selection,
		[]string{strings.TrimSpace(handle)}, AttachmentKindImage)
	if err != nil || len(resolved) != 1 || resolved[0].URL == "" {
		return ""
	}
	if !sketchTasks[resolved[0].Attachment.TaskID] {
		return ""
	}
	return resolved[0].URL
}
