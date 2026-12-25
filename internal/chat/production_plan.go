package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// The budget approval mode (#103): the Agent proposes one production plan with
// a credit budget per unit, the person decides it once, and executiongrant then
// approves the plan's steps inside the budget of their own unit without a card
// per step. Different provider units are limited and counted separately and
// never added (#120). This file owns the proposal tool's validation; the plan
// store, the reservation and the decision stay in executiongrant.

var (
	// ErrProductionPlanUnavailable refuses a proposal when the Schema declares
	// no budget configuration (a historical Catalog).
	ErrProductionPlanUnavailable = errors.New("chat: production plans are not declared")
	// ErrPlanNotActive refuses a continuation of a plan that is not the
	// session's active plan.
	ErrPlanNotActive = errors.New("chat: production plan is not the session's active plan")
)

// StartPlanContinuation starts the turn that runs a plan the person just
// approved (#134), like the turn that carries a choice card's answer (#321):
// its user message is the Schema's go-ahead, and the Agent's request follows
// it with the Schema's continuation text. The turn is an ordinary one: the
// service freezes the scope, brief, model lock and chat model as for any turn,
// and it takes the workspace choices (domain, picked models, the Skill) and the locale of
// the turn that proposed the plan. A plan a production-list item's turn proposed
// continues as a turn of that item, so the Agent can report the item from it
// (#1360). Only the session's active plan continues;
// an active turn of the session refuses it with ErrTurnActive. It returns the
// assistant message and the options the caller schedules the turn with.
func (service *Service) StartPlanContinuation(ctx context.Context, ownerID, sessionID, budgetID, locale string) (Message, TurnOptions, error) {
	policy := service.productionPlans
	if policy == nil || strings.TrimSpace(policy.Budget.Continuation.Message) == "" {
		return Message{}, TurnOptions{}, ErrProductionPlanUnavailable
	}
	summary, found, err := policy.Store.BudgetSummary(ctx, ownerID, sessionID)
	if err != nil {
		return Message{}, TurnOptions{}, err
	}
	if !found || summary.ID != budgetID || summary.State != budget.StateActive {
		return Message{}, TurnOptions{}, ErrPlanNotActive
	}
	options := TurnOptions{Locale: locale}
	var item *ServerTurnOptions
	if production, err := policy.Store.GetBudget(ctx, ownerID, budgetID); err == nil && production.MessageID != "" {
		if proposing, err := service.repository.GetTurn(ctx, ownerID, sessionID, production.MessageID); err == nil {
			options.CreativeDomain = proposing.Options.CreativeDomain
			options.AIModel = proposing.Options.AIModel
			options.DomainModels = proposing.Options.DomainModels
			options.SkillID, options.SkillName = proposing.Options.SkillID, proposing.Options.SkillName
			if proposing.Options.Locale != "" {
				options.Locale = proposing.Options.Locale
			}
			if proposing.Options.AssetListItemID != "" {
				// The person's approval caused this turn (#962).
				item = &ServerTurnOptions{AssetListItemID: proposing.Options.AssetListItemID,
					AssetListReferences: proposing.Options.AssetListReferences, PersonInitiated: true}
			}
		}
	}
	content := strings.ReplaceAll(policy.Budget.Continuation.Message, "{title}", summary.Plan.Title)
	assistant, _, err := service.startTurn(ctx, StartTurn{OwnerID: ownerID, SessionID: sessionID,
		Content: content, Options: options}, budgetID, item)
	if err != nil {
		return Message{}, TurnOptions{}, err
	}
	options.PlanContinuation = budgetID
	return assistant, options, nil
}

// ProductionPlanStore is the part of executiongrant.Service the proposal tool
// and the Agent's budget context read.
type ProductionPlanStore interface {
	CreateProductionPlan(ctx context.Context, ownerID, sessionID, requestKey, messageID, callID string,
		plan budget.Plan, limits []budget.Amount) (budget.ProductionBudget, error)
	BudgetSummary(ctx context.Context, ownerID, sessionID string) (budget.Summary, bool, error)
	PendingBudgets(ctx context.Context, ownerID, sessionID string) ([]budget.ProductionBudget, error)
	// GetBudget reads one plan of the owner; the continuation turn takes the
	// workspace choices of the turn that proposed it (#134).
	GetBudget(ctx context.Context, ownerID, budgetID string) (budget.ProductionBudget, error)
}

// ProductionPlanPolicy wires the proposal tool: the Schema's bounds and texts,
// the runtime Offerings the server quotes against, and the plan store.
type ProductionPlanPolicy struct {
	Budget            catalog.ChatApprovalBudgetSchema
	Offerings         func() []generation.Offering
	OfferingAvailable func(generation.OfferingID) bool
	Store             ProductionPlanStore
	// Usage and Production are the purpose budget and review thresholds the
	// server uses to derive acceptance criteria and checkpoint thresholds
	// (#251). The Agent names checks; these values fix what they mean.
	Usage      catalog.ChatModel3DUsageSchema
	Production catalog.ChatModelInspectProductionSchema
	// Image2D is the 2D purpose table (#239). An image step is quoted at the
	// model the 2D purpose recommends, the one the generation tools run, so an
	// approved plan covers the step that runs (#810).
	Image2D catalog.ChatImage2DUsageSchema
	// Localize translates the acceptance wording into the proposal turn's
	// language. The locale is the turn's own (command.Options.Locale); nil
	// keeps the Schema's default language.
	Localize func(locale, text string) string
	// PurposeBudgetNote words the values a planned step would run with that
	// are over the session purpose's budget (#129), or "" when they fit. It is
	// optional: without it a plan carries no purpose budget note.
	PurposeBudgetNote func(command ToolCommand, offering generation.Offering) string
	// Logger records a skipped alternative quote (#866). nil uses slog.Default.
	Logger *slog.Logger
	// Checkpoints are the check ids a step may declare (#246), from
	// application.chat.self_check.checkpoints. Empty accepts none.
	Checkpoints []string
	// Candidates is application.chat.candidates (#242): how many parallel
	// candidates one step may declare and where they may come from. A zero
	// value refuses candidates.
	Candidates catalog.ChatCandidatesSchema
	// SourceProviderFirst are the processing steps the model's own provider
	// runs (#839), the union of the processing tools' source_provider_first.
	// A step of them follows the provider of the model the plan makes or
	// processes before it; the quote is the one of the service the tools run.
	SourceProviderFirst []generation.Capability
	// StepModels lists the names a paid tool takes as its model for one
	// capability, in the tool's own words (#1361): what a direction-card option
	// may name in step.model. Nil or an empty list accepts none for that tool.
	StepModels func(tool, capability string) []string
	// StepServices tells which service runs a processing step of an option that
	// names none (#1376); the generation tools that run it own the rule. Nil
	// quotes such a step at the Catalog's default service.
	StepServices func(ctx context.Context, command ToolCommand, tool, capability, label, description string) ChoiceStepServices
	// StepInput is what the generation tools would freeze for an option's step
	// before the Agent passes anything (#1378): the parameters the session sets.
	// Nil, or a nil input, quotes the step at the service's defaults.
	StepInput func(ctx context.Context, command ToolCommand, step ChoiceStep, offering generation.Offering) json.RawMessage
	// Multiview is application.chat.three_view.multiview: the tool that runs
	// only multiview models, so a direction-card option of it is quoted at the
	// one it runs (#1378).
	Multiview catalog.ChatThreeViewMultiviewSchema
}

// SetProductionPlanPurposeBudget installs the purpose budget check of planned
// steps (#129). Application assembly calls it once the generation tools that
// own the purpose budget exist; it does nothing without production plans.
func (service *Service) SetProductionPlanPurposeBudget(note func(ToolCommand, generation.Offering) string) {
	if service.productionPlans != nil {
		service.productionPlans.PurposeBudgetNote = note
	}
}

// SetChoiceStepServices installs the service rule of the direction card's
// processing steps (#1376), like SetProductionPlanPurposeBudget once the
// generation tools exist.
func (service *Service) SetChoiceStepServices(services func(ctx context.Context, command ToolCommand, tool, capability, label, description string) ChoiceStepServices) {
	if service.productionPlans != nil {
		service.productionPlans.StepServices = services
	}
}

// SetChoiceStepInput installs the parameters a direction card's step is quoted
// with (#1378), like SetChoiceStepServices.
func (service *Service) SetChoiceStepInput(input func(ctx context.Context, command ToolCommand, step ChoiceStep, offering generation.Offering) json.RawMessage) {
	if service.productionPlans != nil {
		service.productionPlans.StepInput = input
	}
}

// SetProductionPlanLocalizer installs the text translation used for the
// acceptance criteria frozen at proposal time (#251). It is optional and runs
// after the Schema's localizer exists; the callback receives the proposal
// turn's locale.
func (service *Service) SetProductionPlanLocalizer(localize func(locale, text string) string) {
	if service.productionPlans != nil {
		service.productionPlans.Localize = localize
	}
}

// SetProductionPlans installs the budget-mode proposal writer. It is called
// during application assembly, after the execution grant service exists (the
// grant service itself reads the session mode from the chat service).
func (service *Service) SetProductionPlans(policy ProductionPlanPolicy) {
	if policy.Store == nil || policy.Budget.MaxCredits <= 0 || policy.Offerings == nil {
		service.productionPlans = nil
		return
	}
	service.productionPlans = &policy
}

// ProductionPlanEnabled reports whether the proposal tool is available.
func (service *Service) ProductionPlanEnabled() bool {
	return service.productionPlans != nil
}

// ProductionBudgetSummary is the session's active (or exhausted) plan with its
// settled spent and reserved totals.
func (service *Service) ProductionBudgetSummary(ctx context.Context, ownerID, sessionID string) (budget.Summary, bool, error) {
	if service.productionPlans == nil || ownerID == "" || sessionID == "" {
		return budget.Summary{}, false, nil
	}
	return service.productionPlans.Store.BudgetSummary(ctx, ownerID, sessionID)
}

// PendingProductionBudget is the session's unexpired undecided plan, if any.
// It carries no reservations: a pending plan never spent.
func (service *Service) PendingProductionBudget(ctx context.Context, ownerID, sessionID string) (budget.Summary, bool, error) {
	if service.productionPlans == nil || ownerID == "" || sessionID == "" {
		return budget.Summary{}, false, nil
	}
	pending, err := service.productionPlans.Store.PendingBudgets(ctx, ownerID, sessionID)
	if err != nil || len(pending) == 0 {
		return budget.Summary{}, false, err
	}
	return budget.SummaryOf(pending[0], nil), true, nil
}

// proposedPlanArguments is the tool's declared object. estimated_credits is
// accepted because the Schema declares it, and deliberately ignored: the
// server quotes every step itself. budgets holds one amount per credit unit.
type proposedPlanArguments struct {
	Title   string             `json:"title"`
	Steps   []proposedPlanStep `json:"steps"`
	Budgets []struct {
		Unit   string      `json:"unit"`
		Amount json.Number `json:"amount"`
	} `json:"budgets"`
	CorrectionCapabilities []string `json:"correction_capabilities"`
	// #251: checkpoints name only check ids; thresholds are server-derived.
	Checkpoints []struct {
		AfterCapability string   `json:"after_capability"`
		Checks          []string `json:"checks"`
	} `json:"checkpoints"`
	Contingencies []struct {
		ID      string   `json:"id"`
		Trigger []string `json:"trigger"`
		Step    struct {
			Capability string `json:"capability"`
			Model      string `json:"model"`
			Purpose    string `json:"purpose"`
		} `json:"step"`
	} `json:"contingencies"`
}

// proposedPlanStep is one declared step. Candidates, when present, asks the
// server to expand the step into a parallel candidate group (#242).
type proposedPlanStep struct {
	Capability       string                  `json:"capability"`
	Model            string                  `json:"model"`
	Purpose          string                  `json:"purpose"`
	EstimatedCredits *int                    `json:"estimated_credits"`
	Check            string                  `json:"check"`
	Candidates       *proposedPlanCandidates `json:"candidates"`
	// Optional marks a step the plan is complete without (#410), such as the
	// right view of a four-view recipe; the plan keeps the flag (#665).
	Optional bool `json:"optional"`
}

// proposedPlanCandidates declares where a step's parallel candidates differ
// and how many there are: either count of one model, or one model each.
type proposedPlanCandidates struct {
	Source string   `json:"source"`
	Count  int      `json:"count"`
	Models []string `json:"models"`
}

// ProposeProductionPlan validates and stores one pending plan for the Agent's
// own session. The command's owner, session, message and call come from the
// server-held tool call; the arguments only describe the plan.
func (service *Service) ProposeProductionPlan(ctx context.Context, command ToolCommand) (ToolResult, error) {
	policy := service.productionPlans
	if policy == nil {
		return planRefusal("production plans are unavailable"), nil
	}
	var arguments proposedPlanArguments
	decoder := json.NewDecoder(strings.NewReader(string(command.Call.Arguments)))
	decoder.DisallowUnknownFields()
	if len(command.Call.Arguments) == 0 {
		return planRefusal("arguments must match the declared plan object"), nil
	}
	if err := decoder.Decode(&arguments); err != nil {
		return planRefusal(planArgumentsRefusal(err)), nil
	}
	if decoder.Decode(new(any)) != io.EOF {
		return planRefusal("arguments must match the declared plan object: trailing content after the object"), nil
	}
	plan, limits, refusal := policy.buildPlan(command, arguments)
	if refusal != "" {
		return planRefusal(refusal), nil
	}
	key := productionPlanRequestKey(command)
	stored, err := policy.Store.CreateProductionPlan(ctx, command.OwnerID, command.SessionID, key,
		command.AssistantMessageID, command.Call.ID, plan, limits)
	if err != nil {
		switch {
		case errors.Is(err, executiongrant.ErrInvalid):
			return planRefusal("the plan is invalid"), nil
		case errors.Is(err, executiongrant.ErrConflict):
			return planRefusal("a different plan was already proposed for this tool call"), nil
		case errors.Is(err, ErrSessionNotFound):
			return planRefusal("session not found"), nil
		default:
			return ToolResult{NoSubmission: true}, err
		}
	}
	content, err := json.Marshal(planProposedContent(stored, policy.Budget.ToolMessages, policy.localize(command.Options.Locale, policy.Budget.Acceptance.Report)))
	if err != nil {
		return ToolResult{NoSubmission: true}, err
	}
	return ToolResult{AgentContent: string(content), NoSubmission: true}, nil
}

// planArgumentsRefusal names the field that broke the declared plan object
// (#665), so the Agent can fix that field instead of guessing. It never echoes
// a value the model wrote.
func planArgumentsRefusal(err error) string {
	const prefix = "arguments must match the declared plan object"
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &typeErr) && typeErr.Field != "":
		if typeErr.Type == reflect.TypeOf(json.Number("")) {
			return prefix + ": field " + typeErr.Field + " must be a number"
		}
		return prefix + ": field " + typeErr.Field + " must be " + jsonKindName(typeErr.Type.Kind())
	case errors.As(err, &typeErr):
		return prefix + ": the arguments must be one JSON object"
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return prefix + ": " + strings.TrimPrefix(err.Error(), "json: ") + " is not declared"
	default:
		return prefix
	}
}

// jsonKindName is the JSON type a Go kind decodes from.
func jsonKindName(kind reflect.Kind) string {
	switch kind {
	case reflect.Bool:
		return "a boolean"
	case reflect.String:
		return "a string"
	case reflect.Slice, reflect.Array:
		return "an array"
	case reflect.Struct, reflect.Map, reflect.Pointer:
		return "an object"
	default:
		return "a number"
	}
}

// productionPlanRequestKey is the proposal's stable identity. It includes the
// turn so a repeated model call ID in a later turn cannot replay an old plan.
func productionPlanRequestKey(command ToolCommand) string {
	identity, _ := json.Marshal([]string{
		command.SessionID, command.AssistantMessageID, command.Call.ID, command.IdempotencyKey(),
	})
	digest := sha256.Sum256(identity)
	return "chat-budget:" + hex.EncodeToString(digest[:])
}

// buildPlan validates the arguments against the Schema and quotes every step
// from the runtime Catalog in the step's own unit. A step's Agent-supplied
// estimate is never used, and every unit the steps are quoted in needs its own
// limit that covers them; units are never added or converted (#120).
func (policy *ProductionPlanPolicy) buildPlan(command ToolCommand, arguments proposedPlanArguments) (budget.Plan, []budget.Amount, string) {
	config := policy.Budget
	title := strings.TrimSpace(arguments.Title)
	if title == "" {
		return budget.Plan{}, nil, "title is required"
	}
	titleLimit := config.MaxTitleCharacters
	if titleLimit <= 0 || titleLimit > budget.MaxTitleCharacters {
		titleLimit = budget.MaxTitleCharacters
	}
	if utf8.RuneCountInString(title) > titleLimit {
		return budget.Plan{}, nil, "title is too long"
	}
	maxSteps := config.MaxSteps
	if maxSteps <= 0 {
		maxSteps = len(arguments.Steps)
	}
	if len(arguments.Steps) == 0 || len(arguments.Steps) > maxSteps {
		return budget.Plan{}, nil, "steps must be between 1 and " + strconv.Itoa(maxSteps)
	}
	limits, refusal := policy.planLimits(arguments)
	if refusal != "" {
		return budget.Plan{}, nil, refusal
	}
	plan := budget.Plan{Title: title}
	seenCorrections := map[string]bool{}
	for _, raw := range arguments.CorrectionCapabilities {
		capability := strings.TrimSpace(raw)
		if capability == "" || seenCorrections[capability] {
			continue
		}
		if !policy.capabilityKnown(capability) {
			return budget.Plan{}, nil, "correction capability " + capability + " is unknown"
		}
		seenCorrections[capability] = true
		plan.CorrectionCapabilities = append(plan.CorrectionCapabilities, capability)
	}
	// The providers of the models the steps so far may leave (#839). It starts
	// with one empty entry: a step names no source Task, and the plan policy
	// has no way to read a Task's provider, so a plan that begins with a
	// rigging or animation step quotes the default service while the tool runs
	// it at the source's own provider (#852;
	// docs/architecture/07-generation-processing.md, #839 quote note). A
	// candidate group that spans providers leaves one entry per provider, and
	// a step that follows its source's provider is quoted for
	// each of them (#866).
	sourceProviders := []string{""}
	// The providers each capability's last step may run at: a contingency
	// repairs that step, so it runs on the same model (#839). With several
	// providers the first is the one the step itself is quoted at, and the
	// others are the sources a contingency is quoted for as well (#922).
	stepProviders := map[string][]string{}
	// The other providers' optional quotes (#866), kept apart and placed after
	// every declared step: the step pairing (#410) gives each step the next
	// Task of its capability in plan order, so an unpinned alternative placed
	// between declared steps would take the Task of a later declared step of
	// the same capability and leave that step not run.
	var alternatives []budget.PlanStep
	for stepIndex, step := range arguments.Steps {
		capability := strings.TrimSpace(step.Capability)
		purpose := strings.TrimSpace(step.Purpose)
		if capability == "" {
			return budget.Plan{}, nil, "every step needs a capability"
		}
		if purpose == "" {
			return budget.Plan{}, nil, "every step needs a purpose"
		}
		if config.MaxPurposeCharacters > 0 && utf8.RuneCountInString(purpose) > config.MaxPurposeCharacters {
			return budget.Plan{}, nil, "step purpose is too long"
		}
		check := strings.TrimSpace(step.Check)
		if check != "" && !slices.Contains(policy.Checkpoints, check) {
			return budget.Plan{}, nil, "step checkpoint " + check + " is not declared"
		}
		stepProviders[capability] = slices.Clone(sourceProviders)
		planned, refusal := policy.planStepCandidates(command, step, capability, purpose, check, stepIndex+1,
			&sourceProviders, &alternatives)
		if refusal != "" {
			return budget.Plan{}, nil, refusal
		}
		plan.Steps = append(plan.Steps, planned...)
	}
	// The other providers' optional quotes (#866) are the server's, not steps
	// the Agent declared: they never push a plan over the declared maximum.
	if maxSteps > 0 && len(plan.Steps) > maxSteps {
		return budget.Plan{}, nil, "the plan expands to " + strconv.Itoa(len(plan.Steps)) +
			" steps, over the declared maximum of " + strconv.Itoa(maxSteps) + "; reduce the candidates or steps"
	}
	plan.Steps = append(plan.Steps, alternatives...)
	acceptance, refusal := policy.acceptanceFor(command, plan.Steps)
	if refusal != "" {
		return budget.Plan{}, nil, refusal
	}
	plan.Acceptance = acceptance
	checkpoints, refusal := policy.buildCheckpoints(command, plan.Steps, arguments.Checkpoints)
	if refusal != "" {
		return budget.Plan{}, nil, refusal
	}
	plan.Checkpoints = checkpoints
	contingencies, refusal := policy.buildContingencies(command, arguments, plan, sourceProviders, stepProviders)
	if refusal != "" {
		return budget.Plan{}, nil, refusal
	}
	plan.Contingencies = contingencies
	if uncovered := plan.Uncovered(limits); len(uncovered) > 0 {
		return budget.Plan{}, nil, "budgets must give every unit the steps are quoted in at least the server estimate of that unit (" +
			unitAmountsText(plan.EstimatedTotals()) + "); missing or too low: " + unitAmountsText(uncovered) +
			". Units are never added or converted"
	}
	return plan, limits, ""
}

// planStepCandidates quotes one declared step, expanding its candidate group
// when it names one (#242). Every candidate is quoted by the server in its own
// unit, so the plan's uncovered totals and the approved limit cover them all.
//
// sourceProviders are the providers of the models the earlier steps may leave
// (#866). A step that follows its source's provider (rigging after a model) is
// quoted at the first one; for each other provider that gives it another
// service, that service's quote is added as an optional step without candidate
// identity: only one of them runs, the person's choice of model decides which,
// so the plan may complete without the rest, and the approved limit covers the
// unit of each. On return sourceProviders are the providers the step leaves,
// and the optional quotes for the other providers are appended to
// alternatives instead of the returned steps.
func (policy *ProductionPlanPolicy) planStepCandidates(command ToolCommand, step proposedPlanStep,
	capability, purpose, check string, group int, sourceProviders *[]string, alternatives *[]budget.PlanStep) ([]budget.PlanStep, string) {
	models := []string{strings.TrimSpace(step.Model)}
	declared := step.Candidates
	if declared != nil {
		if !policy.Candidates.Enabled {
			return nil, "this Catalog does not declare plan candidates"
		}
		source := strings.TrimSpace(declared.Source)
		if source == "" || !slices.Contains(policy.Candidates.Sources, source) {
			return nil, "candidate source " + source + " is not declared " +
				"(use " + strings.Join(policy.Candidates.Sources, ", ") + ")"
		}
		named := make([]string, 0, len(declared.Models))
		for _, model := range declared.Models {
			if model = strings.TrimSpace(model); model != "" {
				named = append(named, model)
			}
		}
		maxCount := policy.Candidates.MaxCount
		switch {
		case declared.Count > 0 && len(named) > 0:
			return nil, "a step's candidates take count or models, not both"
		case declared.Count > 0:
			if declared.Count < 2 || (maxCount > 0 && declared.Count > maxCount) {
				return nil, "candidate count must be between 2 and " + strconv.Itoa(maxCount)
			}
			// count samples one model (or the default model); the Agent gives
			// each call a different seed or input in the approved continuation.
			models = make([]string, declared.Count)
			for index := range models {
				models[index] = strings.TrimSpace(step.Model)
			}
		case len(named) > 0:
			if len(named) < 2 || (maxCount > 0 && len(named) > maxCount) {
				return nil, "candidate models must list between 2 and " + strconv.Itoa(maxCount) + " Offerings"
			}
			models = named
		default:
			return nil, "a step's candidates need count or models"
		}
	}
	planned := make([]budget.PlanStep, 0, len(models))
	var next []string
	// The services already quoted, per candidate position: an alternative
	// that resolves to a service an earlier provider (the first or another
	// alternative) already quoted at that position adds no second quote, while
	// a seed group keeps one quote per candidate.
	type quote struct {
		offering generation.OfferingID
		index    int
	}
	quoted := map[quote]bool{}
	offerings := policy.Offerings()
	for providerIndex, provider := range *sourceProviders {
		for index, model := range models {
			offering, locked, refusal := policy.stepOfferingFor(command, capability, model, provider)
			alternative := providerIndex > 0
			if refusal != "" {
				if alternative {
					// An alternative is a courtesy quote for the other
					// provider's model: one that cannot be quoted is left out
					// of the plan instead of refusing it (#866).
					policy.skipAlternative(command, capability, provider, refusal)
					continue
				}
				return nil, refusal
			}
			followed := FollowSourceProvider(provider, offering, offerings)
			key := quote{offering.ID, index}
			fallback := alternative && policy.fellBackToDefault(capability, provider, offering, locked)
			if alternative && quoted[key] {
				// The same service as an earlier provider's: one quote. Checked
				// before the fallback below, so a default service an earlier
				// provider already quoted logs no skipped alternative; a provider
				// that fell back to it still does not join the later sources.
				if !fallback && !slices.Contains(next, followed) {
					next = append(next, followed)
				}
				continue
			}
			if fallback {
				// The provider has no service of its own for this step, so the
				// step fell back to the Catalog default. Whether that service
				// accepts this provider's model is not known (a Meshy
				// animation for a Rodin-rigged model), and quoting it would
				// also put its unit into the budget the person approves: the
				// alternative is left out. If this provider's model is the one
				// chosen, the step runs outside the plan through the one-step
				// approval card (#866).
				policy.skipAlternative(command, capability, provider, "该来源供应商没有此能力的自家服务")
				continue
			}
			estimated := budget.EstimateOffering(offering)
			if offering.CreditsMetered && estimated.Micros <= 0 {
				// A metered step the server cannot quote cannot be covered by a
				// budget: reserving zero would let it spend outside the plan (#103
				// review B1). The Agent must pick a priceable model or let the
				// person approve the step directly.
				if alternative {
					policy.skipAlternative(command, capability, provider, "no server credit estimate")
					continue
				}
				return nil, "step " + capability + " has no server credit estimate and cannot be budgeted"
			}
			// A skipped alternative leaves its provider out of the later steps'
			// sources, whichever way it was skipped: only providers whose step
			// is quoted (or already quoted by another) are followed on.
			if !slices.Contains(next, followed) {
				next = append(next, followed)
			}
			quoted[key] = true
			offeringID := model
			if locked {
				offeringID = string(offering.ID)
			}
			stepPlan := budget.PlanStep{
				Capability: capability,
				OfferingID: offeringID,
				Purpose:    purpose,
				Estimate:   estimated,
				Check:      check,
				Optional:   step.Optional || alternative,
			}
			if declared != nil && !alternative {
				stepPlan.CandidateGroup = group
				stepPlan.CandidateIndex = index + 1
			}
			if policy.PurposeBudgetNote != nil {
				// A plan step names no parameters, so the check reads the values it
				// would run with; the person sees an over-budget value on the card
				// before approving the plan, not only after the step ran (#129).
				stepPlan.PurposeBudgetNote = policy.PurposeBudgetNote(command, offering)
			}
			if alternative {
				*alternatives = append(*alternatives, stepPlan)
				continue
			}
			planned = append(planned, stepPlan)
		}
	}
	*sourceProviders = next
	return planned, ""
}

// planLimits reads the per-unit budgets the Agent proposed. A unit must be
// the legacy bucket or a provider unit some Offering of the Catalog is priced
// in; each appears once with a positive amount within the Schema maximum.
func (policy *ProductionPlanPolicy) planLimits(arguments proposedPlanArguments) ([]budget.Amount, string) {
	if len(arguments.Budgets) == 0 {
		return nil, "budgets is required: one amount per credit unit"
	}
	labels := policy.unitLabels()
	maximum := strconv.Itoa(policy.Budget.MaxCredits)
	limits := make([]budget.Amount, 0, len(arguments.Budgets))
	seen := map[string]bool{}
	for _, entry := range arguments.Budgets {
		unit := strings.TrimSpace(entry.Unit)
		label, known := labels[unit]
		if !known {
			return nil, "budget unit " + unit + " is unknown; use the unit of a step quote (" + unitList(labels) + ")"
		}
		if seen[unit] {
			return nil, "budget unit " + unit + " is listed twice"
		}
		seen[unit] = true
		limit, err := budget.ParseAmount(unit, label, entry.Amount.String())
		if err != nil || limit.Micros <= 0 {
			return nil, "budget for unit " + unit + " must be a positive decimal amount" + legacyWholeHint(unit)
		}
		ceiling, err := budget.ParseAmount(unit, label, maximum)
		if err == nil && limit.Micros > ceiling.Micros {
			return nil, "budget for unit " + unit + " exceeds the Schema maximum of " + maximum
		}
		limits = append(limits, limit)
	}
	normalized, err := budget.NormalizeLimits(limits)
	if err != nil {
		return nil, "budgets are invalid"
	}
	return normalized, ""
}

// unitLabels are the units a plan may budget: the legacy bucket and every
// provider unit an Offering of the Catalog declares, with its label.
func (policy *ProductionPlanPolicy) unitLabels() map[string]string {
	labels := map[string]string{budget.LegacyUnit: budget.LegacyUnit}
	for _, offering := range policy.Offerings() {
		if pricing := offering.NativePricing; pricing != nil && pricing.Unit != "" {
			if _, seen := labels[pricing.Unit]; !seen {
				labels[pricing.Unit] = pricing.UnitLabel
			}
		}
	}
	return labels
}

func unitList(labels map[string]string) string {
	units := make([]string, 0, len(labels))
	for unit := range labels {
		units = append(units, unit)
	}
	sort.Strings(units)
	return strings.Join(units, ", ")
}

func legacyWholeHint(unit string) string {
	if unit == budget.LegacyUnit {
		return " in whole credits"
	}
	return ""
}

// unitAmountsText lists amounts as "<amount> <unit>" for a tool refusal the
// Agent reads; the unit ids are what it sends back in budgets.
func unitAmountsText(amounts []budget.Amount) string {
	parts := make([]string, 0, len(amounts))
	for _, amount := range amounts {
		parts = append(parts, amount.Decimal()+" "+amount.Unit)
	}
	return strings.Join(parts, ", ")
}

// stepOffering resolves the runtime Offering a step is quoted at, through the
// same chat.ResolveModel rule the generation tools choose their model with
// (#380 step 1). The layers, highest first: the person's lock for the
// capability's workspace domain, the model the Agent names in the step, the
// plan's own pin (none while proposing), the purpose's recommendation and the
// Offering default. The workspace picker's value takes no part (#810).
//
// The second result reports whether the plan pins the step to the resolved
// Offering: the plan quoted it, so executiongrant only approves the step on
// that Offering (budget.Plan.Allows). A bare default pins nothing, because a
// capability's other shapes (a face-count variant of a remesh, say) are the
// step planner's to choose and are not this model decision. The third result
// is the Agent-facing refusal; it is empty when a model was resolved.
//
// toolBindsMask is the step tool's selection_mask declaration (#1104): a step
// whose tool ignores the frozen selection mask (create_concept_sketch) is
// quoted without the mask test, as the tool runs it.
func (policy *ProductionPlanPolicy) stepOffering(command ToolCommand, capability, pinned string, toolBindsMask bool) (generation.Offering, bool, string) {
	return policy.quoteStep(command, capability, pinned, "", toolBindsMask, true)
}

// stepOfferingFor is stepOffering for a step that follows a model of
// sourceProvider (#839): a declared step with no named, locked or recommended
// model defaults to that provider's service when it has one, which is what
// the processing tools run and so what the plan quotes. A step that names no
// tool is quoted as refine_image would run an edit of the masked picture: an
// image-to-image step binds the mask, a text-to-image step does not
// (planStepMaskBinding). That narrows the recommendation and default layers
// only: a lock or named model that cannot bind the mask is quoted as it is,
// because another tool may run the step (quoteStep, #1115).
func (policy *ProductionPlanPolicy) stepOfferingFor(command ToolCommand, capability, pinned, sourceProvider string) (generation.Offering, bool, string) {
	return policy.quoteStep(command, capability, pinned, sourceProvider, true, false)
}

func (policy *ProductionPlanPolicy) quoteStep(command ToolCommand, capability, pinned, sourceProvider string, toolBindsMask, toolNamed bool) (generation.Offering, bool, string) {
	candidates := policy.availableOfferings(capability)
	if len(candidates) == 0 {
		return generation.Offering{}, false, planUnavailableRefusal(capability)
	}
	domain := string(candidates[0].Domain)
	if domain == "" {
		// A hand-built Catalog leaves the domain out; every generation
		// capability then follows the 3-D workspace, as the plan always has.
		domain = string(generation.DomainModel3D)
	}
	profile, recommended := policy.purposeRecommendation(command, capability, domain)
	lock := policy.planModelLock(command, capability, domain)
	// The mask tests apply to a tool that binds the frozen mask; one that
	// ignores it runs on any model (#1104). The execution passes the frozen
	// mask's test as Fits and SupportsMask alike, so the recommendation and the
	// default layer filter by the same one; a step that binds no mask (a
	// text-to-image or background-removal step naming no tool, which
	// create_concept_sketch or the background tool runs without the mask) skips
	// no recommended model for lacking a mask parameter (#1115).
	var supportsMask func(generation.Offering) bool
	if toolBindsMask {
		supportsMask = planStepMaskBinding(command, domain, capability, toolNamed)
	}
	fits := supportsMask
	request := ModelRequest{
		Candidates:   candidates,
		Lock:         lock,
		Named:        strings.TrimSpace(pinned),
		Recommended:  recommended,
		Profile:      profile.ID,
		Reason:       profile.Reason,
		Fits:         fits,
		SupportsMask: supportsMask,
		Default:      policy.sourceProviderDefault(capability, sourceProvider),
	}
	resolution := ResolveModel(request)
	if resolution.Conflict != nil && resolution.Conflict.Kind == ModelConflictInput && !toolNamed && supportsMask != nil {
		// A step that names no tool is not necessarily run by refine_image:
		// create_three_view and create_concept_sketch do not bind the mask, and
		// run on the person's lock or the named model (#1115). So the mask test
		// narrows the recommendation and default layers (the quote lands where
		// refine_image would run) but does not refuse the proposal: the step is
		// quoted as before the mask test, and refine_image refuses the model at
		// execution with the reason (#244), which the person can change in one step.
		request.SupportsMask = nil
		resolution = ResolveModel(request)
	}
	if resolution.Conflict != nil {
		return generation.Offering{}, false, planModelRefusal(capability, domain, lock, pinned, resolution.Conflict)
	}
	return resolution.Offering, resolution.Source != ModelSourceDefault, ""
}

// planStepFits is the frozen-mask test of a 2D step that binds the mask
// (#810): when this turn carries a frozen selection mask, a purpose
// recommendation that declares no mask parameter is not quoted, because the
// step would skip it too (ResolveModel's recommendation layer). It is applied
// only through planStepMaskBinding, so a step that binds no mask (a
// text-to-image or background-removal step naming no tool) is quoted without
// it (#1115). The step's reference pictures are not known while the plan is
// proposed; the pin is checked against them when the step runs.
func planStepFits(command ToolCommand, domain string) func(generation.Offering) bool {
	if domain != string(generation.DomainImage) || command.Options.SelectionMask == nil {
		return nil
	}
	return OfferingBindsMask
}

// planStepMaskBinding is the mask test of a step the executor runs through a
// tool that binds the turn's frozen selection mask (refine_image: the image
// generation capabilities, not background removal), so the quote resolves with
// the same SupportsMask the execution does (#1104). A mask is all-or-nothing:
// the lock, the Agent's model and the default layer then skip or refuse an
// Offering that cannot bind it, instead of quoting a unit the step will not run
// on. Nil when the turn has no mask or the step does not bind one.
//
// A text-to-image step binds the mask only when it names refine_image (a
// direction card's step.tool): a plan step that names no tool and makes a new
// picture is not an edit of the masked one, and no text-to-image Offering need
// bind a mask, so quoting it with the mask test would refuse the whole plan on
// a canvas turn while create_concept_sketch would run the step (#1104 review).
func planStepMaskBinding(command ToolCommand, domain, capability string, toolNamed bool) func(generation.Offering) bool {
	switch generation.Capability(capability) {
	case generation.ImageToImage:
		return planStepFits(command, domain)
	case generation.TextToImage:
		if toolNamed {
			return planStepFits(command, domain)
		}
	}
	return nil
}

// followsSourceProvider reports a capability whose service follows the
// provider that made the source (#839): the steps the processing tools declare
// in source_provider_first.
func (policy *ProductionPlanPolicy) followsSourceProvider(capability string) bool {
	return slices.Contains(policy.SourceProviderFirst, generation.Capability(capability))
}

// fellBackToDefault reports a step that follows a model of provider and found
// no service of that provider's own (#866): it fell back to the Catalog's
// default service, whose acceptance of that provider's model is not known. A
// source with no provider (a platform-processed model or an upload, "") keeps
// every service as it was and quotes the default (#839), so it never falls
// back (#923); a named or locked service is the person's, not a fallback.
func (policy *ProductionPlanPolicy) fellBackToDefault(capability, provider string, offering generation.Offering, locked bool) bool {
	return !locked && provider != "" && policy.followsSourceProvider(capability) && offering.ProviderID != provider
}

// sourceProviderDefault is the default pick of a declared step that follows a
// model of sourceProvider (#839): the preferred Offering among that provider's
// own. nil keeps the Catalog's default, which is also what a step with no
// service of that provider keeps (the tools ask the person there).
func (policy *ProductionPlanPolicy) sourceProviderDefault(capability, sourceProvider string) func([]generation.Offering) (generation.Offering, bool) {
	if sourceProvider == "" || !policy.followsSourceProvider(capability) {
		return nil
	}
	return func(running []generation.Offering) (generation.Offering, bool) {
		kept, _ := KeepSourceProvider(running, sourceProvider, func(offering generation.Offering) string { return offering.ProviderID })
		return PreferredOffering(kept)
	}
}

// planModelLock is the person's lock the plan resolves a capability with: the
// one the turn's frozen plan computed when the turn started, so the plan quotes
// what the executor will run (#380 step 2). A turn without a plan (a
// hand-built Service, or a Catalog wired without one) keeps the policy's own
// rule.
func (policy *ProductionPlanPolicy) planModelLock(command ToolCommand, capability, domain string) string {
	if entry, ok := command.Options.TurnPlan.Domain(domain, capability); ok {
		return entry.Lock
	}
	return policy.planLock(command, capability, domain)
}

// availableOfferings are the capability's enabled, runtime-available Offerings,
// in Catalog order.
func (policy *ProductionPlanPolicy) availableOfferings(capability string) []generation.Offering {
	var candidates []generation.Offering
	for _, offering := range policy.Offerings() {
		if !offering.Enabled || string(offering.Capability) != capability {
			continue
		}
		if policy.OfferingAvailable != nil && !policy.OfferingAvailable(offering.ID) {
			continue
		}
		candidates = append(candidates, offering)
	}
	return candidates
}

// purposeRecommendation is the production purpose of a generation step and the
// models it recommends for the step's shape (#103): the 3-D purpose for the
// 3-D workspace, the 2-D purpose for the image workspace (#810: the generation
// tools recommend an image model by the 2-D purpose, so the plan quotes it the
// same way). A capability without a generation shape (a processing step) has
// no recommendation.
func (policy *ProductionPlanPolicy) purposeRecommendation(command ToolCommand, capability, domain string) (PurposeProfile, []string) {
	resolver := PurposeParameters{Model3D: policy.Usage, Image2D: policy.Image2D}
	profile, found := resolver.Profile(domain, command.Options.ProductionBrief, false)
	if !found {
		return PurposeProfile{}, nil
	}
	return profile, RecommendedOfferings(profile, ModelShapeOfCapability(generation.Capability(capability)))
}

// planLock is the person's lock as it applies to a capability (see
// ApplicableModelLock). A lock of another capability is not this step's lock: a
// plan lists remesh, splat and motion steps the lock was never about, and
// refusing them would make every such plan unproposable. The lock's own rule is
// shared with the executor, so a step the plan quotes is a step the executor
// runs (#380 step 2).
func (policy *ProductionPlanPolicy) planLock(command ToolCommand, capability, domain string) string {
	if domain != string(generation.DomainModel3D) && domain != string(generation.DomainImage) {
		return ""
	}
	return ApplicableModelLock(policy.Offerings(), command.Options.ExplicitModelFor(domain), capability)
}

// planUnavailableRefusal is the Agent's refusal when the capability has no
// available Offering at all.
func planUnavailableRefusal(capability string) string {
	return "no available offering for capability " + capability
}

// planModelRefusal words a refused plan resolution for the Agent. The lock and the
// step's own model are the person's and the Agent's decisions, so a step that
// cannot use them is refused instead of quoted at another model.
func planModelRefusal(capability, domain, lock, pinned string, conflict *ModelConflict) string {
	switch conflict.Kind {
	case ModelConflictLocked:
		return "the person locked the " + domainLabel(domain) + " model to " + lock +
			"; step " + capability + " must use it, not " + pinned
	case ModelConflictInput:
		// The plan passes no views and no pin, so an input conflict is always
		// the turn's frozen selection mask (planStepMaskBinding, #1104). Only a
		// step that names refine_image reaches it: a step naming no tool is
		// quoted again without the mask test (quoteStep, #1115).
		if conflict.Named == "" {
			return "step " + capability + " has no available offering that can bind this turn's selection mask"
		}
		return "step " + capability + " cannot run the model the person or the call named (" +
			conflict.Named + "): it cannot bind this turn's selection mask"
	case ModelConflictUnavailable:
		if conflict.Layer == ModelSourcePlan {
			return "step " + capability + " pins offering " + conflict.Named + ", which is not available"
		}
		if lock != "" && conflict.Named == lock {
			return "the person locked the " + domainLabel(domain) + " model to " + lock +
				", which has no available offering"
		}
		return planUnavailableRefusal(capability)
	default:
		return planUnavailableRefusal(capability)
	}
}

// domainLabel names a workspace domain in an Agent-facing refusal.
func domainLabel(domain string) string {
	if domain == string(generation.DomainImage) {
		return "image"
	}
	return "3D"
}

// capabilityKnown reports whether the runtime Catalog declares the capability
// at all; a correction capability need not be available right now.
func (policy *ProductionPlanPolicy) capabilityKnown(capability string) bool {
	for _, offering := range policy.Offerings() {
		if string(offering.Capability) == capability {
			return true
		}
	}
	return false
}

// planProposedContent is the Agent-facing result of the plan tool. Its state
// messages come from the Schema's approval_policy.budget.tool_messages, with
// an English fallback for a historical Catalog (#103 review B4).
func planProposedContent(stored budget.ProductionBudget, messages catalog.ChatApprovalBudgetToolMessages, report string) map[string]any {
	steps := make([]map[string]any, 0, len(stored.Plan.Steps))
	for _, step := range stored.Plan.Steps {
		item := map[string]any{
			"capability": step.Capability,
			"purpose":    step.Purpose,
			"estimate":   step.Estimate,
		}
		if step.OfferingID != "" {
			item["offering_id"] = step.OfferingID
		}
		if step.PurposeBudgetNote != "" {
			item["purpose_budget_note"] = step.PurposeBudgetNote
		}
		if step.Check != "" {
			item["check"] = step.Check
		}
		if step.Optional {
			item["optional"] = true
		}
		steps = append(steps, item)
	}
	checkpoints := make([]map[string]any, 0, len(stored.Plan.Checkpoints))
	for _, checkpoint := range stored.Plan.Checkpoints {
		checks := make([]map[string]any, 0, len(checkpoint.Checks))
		for _, check := range checkpoint.Checks {
			item := map[string]any{"check": check.Check}
			if check.Minimum != nil {
				item["minimum"] = *check.Minimum
			}
			if check.Maximum != nil {
				item["maximum"] = *check.Maximum
			}
			if check.MaximumRatio != nil {
				item["maximum_ratio"] = *check.MaximumRatio
			}
			if check.Required {
				item["required"] = true
			}
			checks = append(checks, item)
		}
		checkpoints = append(checkpoints, map[string]any{
			"after_capability": checkpoint.AfterCapability, "checks": checks,
		})
	}
	contingencies := make([]map[string]any, 0, len(stored.Plan.Contingencies))
	for _, contingency := range stored.Plan.Contingencies {
		contingencies = append(contingencies, map[string]any{
			"id": contingency.ID, "trigger": contingency.Trigger,
			"capability": contingency.Step.Capability, "offering_id": contingency.Step.OfferingID,
			"purpose": contingency.Step.Purpose, "estimate": contingency.Step.Estimate,
		})
	}
	message := planToolMessage(messages.Proposed,
		"Production plan proposed; wait for the person to approve or deny it. Do not propose another plan before this one is decided.")
	switch stored.State {
	case budget.StateActive:
		message = planToolMessage(messages.Active, "Production plan is approved; its steps may run within the budget.")
	case budget.StateExhausted:
		message = planToolMessage(messages.Exhausted,
			"Production plan is approved but its credit budget is used up; a step beyond it needs the person's approval.")
	case budget.StateDenied, budget.StateClosed:
		message = planToolMessage(messages.Closed, "This production plan is no longer pending.")
	}
	return map[string]any{
		"success":                 true,
		"budget_id":               stored.ID,
		"state":                   stored.State,
		"title":                   stored.Plan.Title,
		"budgets":                 stored.Limits,
		"estimated_totals":        stored.Plan.EstimatedTotals(),
		"step_totals":             stored.Plan.StepTotals(),
		"contingency_totals":      stored.Plan.ContingencyTotals(),
		"steps":                   steps,
		"acceptance":              stored.Plan.Acceptance,
		"checkpoints":             checkpoints,
		"contingencies":           contingencies,
		"correction_capabilities": stored.Plan.CorrectionCapabilities,
		"report_instruction":      report,
		"message":                 message,
	}
}

func planToolMessage(declared, fallback string) string {
	if strings.TrimSpace(declared) == "" {
		return fallback
	}
	return declared
}

func planRefusal(reason string) ToolResult {
	content, _ := json.Marshal(map[string]any{"success": false, "error": reason})
	return ToolResult{AgentContent: string(content), Error: reason, NoSubmission: true}
}

// skipAlternative leaves one alternative quote out of the plan and says so in
// the log (#866): the person's chosen model is not known while the plan is
// proposed, so a provider that cannot be quoted does not refuse the plan. If
// that provider's model is the one chosen, its step runs outside the plan
// through the one-step approval card. The log carries ids and the reason only,
// never a prompt or a key.
func (policy *ProductionPlanPolicy) skipAlternative(command ToolCommand, capability, provider, reason string) {
	logger := policy.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn("制作计划的备选供应商报价失败，已跳过该备选步骤", "session_id", command.SessionID,
		"message_id", command.AssistantMessageID, "call_id", command.Call.ID,
		"capability", capability, "provider", provider, "reason", reason)
}
