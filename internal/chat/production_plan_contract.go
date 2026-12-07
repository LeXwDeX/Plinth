package chat

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/modelcheck"
)

// The plan acceptance contract (#251). The Agent names processing checkpoints
// and declared contingencies; the server turns check ids into frozen
// thresholds from the purpose budget and the production review settings, and
// derives the acceptance criteria from the same purpose plus the frozen
// production brief. The Agent never supplies a number.

func (policy *ProductionPlanPolicy) localize(locale, text string) string {
	if policy.Localize == nil || text == "" {
		return text
	}
	return policy.Localize(locale, text)
}

// acceptanceFor builds the final-delivery criteria the person approves. It
// returns none for a Catalog without usage profiles (a historical plan keeps
// working), and none for a plan whose steps only make pictures (#402): the
// criteria are the 3D purpose's standard for a model, and such a plan never
// delivers one. A plan with any other step keeps them unchanged.
func (policy *ProductionPlanPolicy) acceptanceFor(command ToolCommand, steps []budget.PlanStep) ([]budget.AcceptanceCriterion, string) {
	if policy.picturesOnly(steps) {
		return nil, ""
	}
	profile, purposeBudget, found := policy.purposeProfile(command)
	if !found || len(policy.Budget.Acceptance.Criteria) == 0 {
		return nil, ""
	}
	maximum := policy.Budget.MaxAcceptanceCriteria
	if maximum <= 0 {
		maximum = len(modelcheck.KnownIDs()) + 1
	}
	locale := command.Options.Locale
	purpose := policy.localize(locale, profile.Label)
	criteria := make([]budget.AcceptanceCriterion, 0, maximum)
	if line := strings.TrimSpace(policy.Budget.Acceptance.PurposeLine); line != "" {
		criteria = append(criteria, budget.AcceptanceCriterion{
			ID: "purpose", Check: profile.ID,
			Statement: fillAcceptance(policy.localize(locale, line), purpose, nil),
		})
	}
	for _, check := range modelcheck.KnownIDs() {
		template, declared := policy.Budget.Acceptance.Criteria[check]
		if !declared || len(criteria) >= maximum {
			continue
		}
		planCheck, ok := policy.planCheck(check, profile, purposeBudget)
		if !ok {
			continue
		}
		// A check with a lower bound is judged on both bounds; a range
		// template (when declared) words the same standard the checkpoint
		// freezes instead of promising only the upper bound (#251 fix).
		if rangeTemplate := policy.Budget.Acceptance.RangeCriteria[check]; planCheck.Minimum != nil && rangeTemplate != "" {
			template = rangeTemplate
		}
		if !acceptanceApplies(template, planCheck) {
			continue
		}
		criteria = append(criteria, budget.AcceptanceCriterion{
			ID: check, Check: check,
			Statement: fillAcceptance(policy.localize(locale, template), purpose, &planCheck),
		})
	}
	return criteria, ""
}

// acceptanceApplies reports whether a criterion is a condition the server
// actually evaluates for this purpose. A boolean check the purpose does not
// require is unknown, not pass, so promising "需要水密" would freeze a standard
// nobody can meet. A threshold template without the value it interpolates
// would show the literal "{minimum}–{maximum}" to the person, so it is left
// out instead.
func acceptanceApplies(template string, check budget.PlanCheck) bool {
	if !reviewCheckDeclared(check) {
		return false
	}
	if strings.Contains(template, "{minimum}") && check.Minimum == nil {
		return false
	}
	if strings.Contains(template, "{maximum}") && check.Maximum == nil && check.MaximumRatio == nil {
		return false
	}
	return true
}

// reviewCheckDeclared reports whether the purpose gave the check a usable
// threshold. A boolean check the purpose does not require, or a bound the
// purpose does not set, would always read unknown, so the acceptance criteria
// and the review snapshot leave it out instead of promising a standard nobody
// can meet.
func reviewCheckDeclared(check budget.PlanCheck) bool {
	switch check.Check {
	case modelcheck.CheckUV, modelcheck.CheckWatertight, modelcheck.CheckSkin:
		return check.Required
	case modelcheck.CheckTriangles, modelcheck.CheckTextureSize:
		return check.Maximum != nil && *check.Maximum > 0
	case modelcheck.CheckPlausibleScale:
		return check.Minimum != nil || check.Maximum != nil
	case modelcheck.CheckPivotBottomCenter, modelcheck.CheckYUp,
		modelcheck.CheckDebris, modelcheck.CheckDegenerate:
		return check.MaximumRatio != nil && *check.MaximumRatio > 0
	}
	return false
}

// buildCheckpoints validates the Agent's checkpoint declarations and freezes
// the server thresholds. Only processing capabilities of this plan may carry
// a checkpoint.
func (policy *ProductionPlanPolicy) buildCheckpoints(command ToolCommand, steps []budget.PlanStep,
	requested []struct {
		AfterCapability string   `json:"after_capability"`
		Checks          []string `json:"checks"`
	}) ([]budget.PlanCheckpoint, string) {
	if len(requested) == 0 {
		return nil, ""
	}
	maximum := policy.Budget.MaxContingencies
	if maximum > 0 && len(requested) > maximum {
		return nil, "at most " + strconv.Itoa(maximum) + " checkpoints may be declared"
	}
	profile, purposeBudget, found := policy.purposeProfile(command)
	if !found {
		return nil, "checkpoints need a declared purpose budget"
	}
	planCapabilities := map[string]bool{}
	for _, step := range steps {
		planCapabilities[step.Capability] = true
	}
	checkLimit := policy.Budget.MaxChecksPerCheckpoint
	if checkLimit <= 0 {
		checkLimit = len(modelcheck.KnownIDs())
	}
	seenCapabilities := map[string]bool{}
	checkpoints := make([]budget.PlanCheckpoint, 0, len(requested))
	for _, declared := range requested {
		capability := strings.TrimSpace(declared.AfterCapability)
		if capability == "" || !planCapabilities[capability] {
			return nil, "checkpoint capability " + capability + " is not a step of this plan"
		}
		if !policy.processingCapability(capability) {
			return nil, "checkpoint capability " + capability + " is not a processing capability"
		}
		if seenCapabilities[capability] {
			return nil, "capability " + capability + " declares two checkpoints"
		}
		seenCapabilities[capability] = true
		if len(declared.Checks) == 0 || len(declared.Checks) > checkLimit {
			return nil, "checkpoint on " + capability + " needs between 1 and " + strconv.Itoa(checkLimit) + " checks"
		}
		checks := make([]budget.PlanCheck, 0, len(declared.Checks))
		seenChecks := map[string]bool{}
		for _, raw := range declared.Checks {
			check := strings.TrimSpace(raw)
			if !modelcheck.Known(check) || seenChecks[check] {
				return nil, "checkpoint check " + check + " is not declared or is repeated"
			}
			seenChecks[check] = true
			planCheck, ok := policy.planCheck(check, profile, purposeBudget)
			if !ok {
				return nil, "checkpoint check " + check + " has no purpose threshold"
			}
			checks = append(checks, planCheck)
		}
		checkpoints = append(checkpoints, budget.PlanCheckpoint{AfterCapability: capability, Checks: checks})
	}
	return checkpoints, ""
}

// buildContingencies validates the declared repair steps and quotes them. A
// repair must be offered by the fix table of a trigger check or be a retained
// correction capability; its estimate counts toward the approved limit.
//
// sourceProviders are the providers of the models the plan's steps may leave
// (#866) and stepProviders the ones each capability's last step was quoted
// for. A repair that follows its source's provider is quoted and pinned at the
// first one, as before; for every other provider that gives it a service of
// its own, the server adds that service's repair as a further contingency
// (#922), so whichever provider's model the person keeps, its repair is in the
// plan, its unit is in the approved limit and the pins of the capability
// (Plan.PinnedOfferings) list that provider's service beside the first's.
// The added ones are the server's, not declared by the Agent: they take the id
// "<id>@<offering>" and do not count toward max_contingencies.
func (policy *ProductionPlanPolicy) buildContingencies(command ToolCommand,
	arguments proposedPlanArguments, plan budget.Plan, sourceProviders []string,
	stepProviders map[string][]string) ([]budget.PlanContingency, string) {
	maximum := policy.Budget.MaxContingencies
	if maximum > 0 && len(arguments.Contingencies) > maximum {
		return nil, "at most " + strconv.Itoa(maximum) + " contingencies may be declared"
	}
	corrections := map[string]bool{}
	for _, capability := range plan.CorrectionCapabilities {
		corrections[capability] = true
	}
	declaredChecks := map[string]bool{}
	for _, checkpoint := range plan.Checkpoints {
		for _, check := range checkpoint.Checks {
			declaredChecks[check.Check] = true
		}
	}
	seenIDs := map[string]bool{}
	contingencies := make([]budget.PlanContingency, 0, len(arguments.Contingencies))
	// The other providers' repairs (#922), with the provider each is for so a
	// dropped one can be logged.
	type addedRepair struct {
		contingency budget.PlanContingency
		provider    string
	}
	var added []addedRepair
	for _, raw := range arguments.Contingencies {
		id := strings.TrimSpace(raw.ID)
		if id == "" || seenIDs[id] {
			return nil, "every contingency needs a unique id"
		}
		// "@" marks a repair the server adds for another provider (#922):
		// budget.DeclaredContingencyID cuts an id there, so a declared id
		// holding one would read as another declared repair once inserted
		// ("fix@a" and "fix@b" would both be "fix" and use each other up).
		if strings.Contains(id, "@") {
			return nil, "contingency id " + id + " must not contain @"
		}
		seenIDs[id] = true
		capability := strings.TrimSpace(raw.Step.Capability)
		if capability == "" || !policy.processingCapability(capability) {
			return nil, "contingency " + id + " names an unknown processing capability " + capability
		}
		purpose := strings.TrimSpace(raw.Step.Purpose)
		if purpose == "" {
			return nil, "contingency " + id + " needs a purpose"
		}
		if config := policy.Budget.MaxPurposeCharacters; config > 0 && utf8.RuneCountInString(purpose) > config {
			return nil, "contingency purpose is too long"
		}
		if len(raw.Trigger) == 0 {
			return nil, "contingency " + id + " needs a trigger"
		}
		triggers := make([]string, 0, len(raw.Trigger))
		for _, candidate := range raw.Trigger {
			trigger := strings.TrimSpace(candidate)
			switch {
			case trigger == "task_failed", trigger == "checkpoint_failed", declaredChecks[trigger]:
			default:
				return nil, "contingency " + id + " triggers an undeclared check " + trigger
			}
			if !slices.Contains(triggers, trigger) {
				triggers = append(triggers, trigger)
			}
		}
		if !policy.contingencyAllowed(capability, triggers, corrections) {
			return nil, "contingency " + id + " capability " + capability +
				" is neither a declared correction capability nor a declared fix of its trigger"
		}
		// A repair runs on the model the plan's steps make, so a declared
		// source_provider_first step (rigging) is quoted and pinned at that
		// model's provider, as the processing tools run it (#839): the
		// providers its own step of the plan was quoted for when there is one
		// (a later platform conversion leaves none, but the repaired rigging
		// still runs on the model before it), otherwise the plan's last ones.
		providers := sourceProviders
		if before, planned := stepProviders[capability]; planned {
			providers = before
		}
		if len(providers) == 0 {
			providers = []string{""}
		}
		model := strings.TrimSpace(raw.Step.Model)
		offering, _, refusal := policy.stepOfferingFor(command, capability, model, providers[0])
		if refusal != "" {
			return nil, refusal
		}
		estimated := budget.EstimateOffering(offering)
		if offering.CreditsMetered && estimated.Micros <= 0 {
			return nil, "contingency " + id + " has no server credit estimate and cannot be budgeted"
		}
		step := budget.PlanStep{Capability: capability, OfferingID: string(offering.ID), Purpose: purpose, Estimate: estimated}
		contingencies = append(contingencies, budget.PlanContingency{ID: id, Trigger: triggers, Step: step})
		// The other providers' repairs (#922): left out, with a WARN, when the
		// provider has no service of its own, the service cannot be quoted or
		// it is one already quoted; none of them refuses the plan.
		if !policy.followsSourceProvider(capability) {
			continue
		}
		quoted := []generation.OfferingID{offering.ID}
		for _, provider := range providers[1:] {
			other, locked, refusal := policy.stepOfferingFor(command, capability, model, provider)
			if refusal != "" {
				policy.skipAlternative(command, capability, provider, refusal)
				continue
			}
			if slices.Contains(quoted, other.ID) {
				continue
			}
			if policy.fellBackToDefault(capability, provider, other, locked) {
				policy.skipAlternative(command, capability, provider, "该来源供应商没有此能力的自家服务")
				continue
			}
			otherEstimate := budget.EstimateOffering(other)
			if other.CreditsMetered && otherEstimate.Micros <= 0 {
				policy.skipAlternative(command, capability, provider, "no server credit estimate")
				continue
			}
			otherID := id + "@" + string(other.ID)
			quoted = append(quoted, other.ID)
			otherStep := step
			otherStep.OfferingID, otherStep.Estimate = string(other.ID), otherEstimate
			added = append(added, addedRepair{
				contingency: budget.PlanContingency{ID: otherID, Trigger: triggers, Step: otherStep},
				provider:    provider,
			})
		}
	}
	// An added id never takes the place of one the Agent declared, whichever
	// order they came in; a dropped one is logged like any skipped alternative.
	for _, extra := range added {
		if seenIDs[extra.contingency.ID] {
			policy.skipAlternative(command, extra.contingency.Step.Capability, extra.provider,
				"contingency id "+extra.contingency.ID+" is already declared")
			continue
		}
		seenIDs[extra.contingency.ID] = true
		contingencies = append(contingencies, extra.contingency)
	}
	return contingencies, ""
}

// purposeProfile resolves the purpose of the proposal turn from the frozen
// brief or the Schema's default profile, as the variant for the brief's target
// platform when the purpose declares one (#275), together with the budget the
// plan is frozen against: that variant's budget with the brief's
// triangle_budget over its maximum, the same budget inspect_model judges by
// (modelReviewUsageBudget), so a checkpoint and the final check never disagree.
func (policy *ProductionPlanPolicy) purposeProfile(command ToolCommand) (catalog.ChatModel3DUsageProfile, catalog.ChatModel3DUsageBudget, bool) {
	usage := policy.Usage
	if len(usage.Profiles) == 0 {
		return catalog.ChatModel3DUsageProfile{}, catalog.ChatModel3DUsageBudget{}, false
	}
	profile, found := policy.profileFromBrief(command.Options.ProductionBrief, usage)
	if !found {
		for _, candidate := range usage.Profiles {
			if candidate.ID == usage.DefaultProfile {
				profile, found = candidate, true
				break
			}
		}
	}
	if !found {
		profile, found = usage.Profiles[0], true
	}
	profile, _ = usage.ForPlatform(profile, command.Options.ProductionBrief.Text(usage.PlatformField))
	budget := profile.Budget
	if value, exists := command.Options.ProductionBrief.Integer(usage.Brief.FieldNameOfType("integer")); exists && value > 0 {
		budget.MaxTriangles = value
	}
	return profile, budget, true
}

// profileFromBrief is the same purpose selection inspect_model uses: the
// brief's profile-typed field names the purpose, if the Schema still declares
// it.
func (policy *ProductionPlanPolicy) profileFromBrief(brief ProductionBrief, usage catalog.ChatModel3DUsageSchema) (catalog.ChatModel3DUsageProfile, bool) {
	if brief.Empty() {
		return catalog.ChatModel3DUsageProfile{}, false
	}
	for _, field := range usage.Brief.Fields {
		if field.Type != "profile" {
			continue
		}
		id := brief.Text(field.Name)
		for _, profile := range usage.Profiles {
			if profile.ID == id {
				return profile, true
			}
		}
	}
	return catalog.ChatModel3DUsageProfile{}, false
}

// planCheck freezes one check id against the purpose. The triangle and texture
// bounds and the delivery requirements come from purposeBudget, the budget
// purposeProfile resolved (the target platform's variant with the brief's
// triangle_budget over it, #275); the other thresholds come from the purpose
// and the production review settings.
func (policy *ProductionPlanPolicy) planCheck(check string, profile catalog.ChatModel3DUsageProfile,
	purposeBudget catalog.ChatModel3DUsageBudget) (budget.PlanCheck, bool) {
	switch check {
	case modelcheck.CheckTriangles:
		maximum := float64(purposeBudget.MaxTriangles)
		planned := budget.PlanCheck{Check: check, Maximum: &maximum}
		if purposeBudget.MinTriangles != nil {
			minimum := float64(*purposeBudget.MinTriangles)
			planned.Minimum = &minimum
		}
		return planned, true
	case modelcheck.CheckTextureSize:
		if purposeBudget.MaxTextureSize == nil {
			return budget.PlanCheck{Check: check}, true
		}
		maximum := float64(*purposeBudget.MaxTextureSize)
		return budget.PlanCheck{Check: check, Maximum: &maximum}, true
	case modelcheck.CheckUV:
		return budget.PlanCheck{Check: check, Required: purposeBudget.RequireUV}, true
	case modelcheck.CheckWatertight:
		return budget.PlanCheck{Check: check, Required: purposeBudget.RequireWatertight}, true
	case modelcheck.CheckSkin:
		return budget.PlanCheck{Check: check, Required: purposeBudget.RequireSkin}, true
	case modelcheck.CheckPivotBottomCenter:
		// Only a purpose that declares where its origin belongs judges it (#512);
		// any other purpose freezes the check without a bound, so it reads unknown.
		if profile.PivotBottomCenterRatio == nil {
			return budget.PlanCheck{Check: check}, true
		}
		ratio := *profile.PivotBottomCenterRatio
		return budget.PlanCheck{Check: check, MaximumRatio: &ratio}, true
	case modelcheck.CheckYUp:
		ratio := policy.Production.YUpFlatRatio
		upright := slices.Contains(policy.Production.YUpUprightProfiles, profile.ID)
		return budget.PlanCheck{Check: check, MaximumRatio: &ratio, Required: upright}, true
	case modelcheck.CheckPlausibleScale:
		if profile.ScaleRangeM == nil {
			return budget.PlanCheck{Check: check}, true
		}
		minimum, maximum := profile.ScaleRangeM.Min, profile.ScaleRangeM.Max
		return budget.PlanCheck{Check: check, Minimum: &minimum, Maximum: &maximum}, true
	case modelcheck.CheckDebris:
		ratio := policy.Production.DebrisRatio
		return budget.PlanCheck{Check: check, MaximumRatio: &ratio}, true
	case modelcheck.CheckDegenerate:
		ratio := policy.Production.DegenerateRatio
		return budget.PlanCheck{Check: check, MaximumRatio: &ratio}, true
	}
	return budget.PlanCheck{}, false
}

// picturesOnly reports whether every step of the plan runs a capability of the
// image domain, so the plan delivers pictures and no 3D model (#402). The
// domain is the one the Catalog declares for the capability's Offerings, read
// the way processingCapability reads it; a capability without an enabled
// image-domain Offering (a model, a processing step, an Offering that declares
// no domain, an unknown capability) is not a picture, and neither is a plan
// without steps.
func (policy *ProductionPlanPolicy) picturesOnly(steps []budget.PlanStep) bool {
	if len(steps) == 0 {
		return false
	}
	for _, step := range steps {
		if !policy.imageCapability(step.Capability) {
			return false
		}
	}
	return true
}

func (policy *ProductionPlanPolicy) imageCapability(capability string) bool {
	for _, offering := range policy.Offerings() {
		if offering.Enabled && offering.Domain == generation.DomainImage && string(offering.Capability) == capability {
			return true
		}
	}
	return false
}

func (policy *ProductionPlanPolicy) processingCapability(capability string) bool {
	for _, offering := range policy.Offerings() {
		if offering.Enabled && offering.Domain == generation.DomainProcessing && string(offering.Capability) == capability {
			return true
		}
	}
	return false
}

func (policy *ProductionPlanPolicy) contingencyAllowed(capability string, triggers []string, corrections map[string]bool) bool {
	if corrections[capability] {
		return true
	}
	for _, fix := range policy.Production.Fixes {
		if !slices.Contains(triggers, fix.Check) {
			continue
		}
		for _, option := range fix.Options {
			for _, candidate := range option.Capabilities {
				if candidate.Capability == capability {
					return true
				}
			}
		}
	}
	return false
}

func fillAcceptance(template, purpose string, check *budget.PlanCheck) string {
	replacements := []string{"{purpose}", purpose}
	if check != nil {
		if check.Minimum != nil {
			replacements = append(replacements, "{minimum}", formatThreshold(*check.Minimum))
		}
		if check.Maximum != nil {
			replacements = append(replacements, "{maximum}", formatThreshold(*check.Maximum))
		}
		if check.MaximumRatio != nil {
			replacements = append(replacements, "{maximum}", formatThreshold(*check.MaximumRatio))
		}
	}
	return strings.NewReplacer(replacements...).Replace(template)
}

func formatThreshold(value float64) string {
	if math.Trunc(value) == value {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}
