package chat

import (
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
)

// conceptDirectionsPrompt adds the ask-count-then-draw rules (#242, #360) while
// the sketch tool is really offered to this turn. A 3D-scope turn hides the
// tool, so the block disappears there instead of teaching an unusable flow.
func (orchestrator *Orchestrator) conceptDirectionsPrompt(registry *toolRegistry, scope string) string {
	concept := orchestrator.schema.ConceptDirections
	if !concept.Enabled || strings.TrimSpace(concept.ContextTemplate) == "" {
		return ""
	}
	if !registryOffers(registry, scope, concept.SketchTool) {
		return ""
	}
	return strings.NewReplacer(
		"{minimum}", strconv.Itoa(concept.MinCount),
		"{maximum}", strconv.Itoa(concept.MaxCount),
		"{quantity_minimum}", strconv.Itoa(concept.Quantity.MinCount),
		"{quantity_maximum}", strconv.Itoa(concept.Quantity.MaxCount),
		"{quantity_kind}", concept.Quantity.Kind,
		"{sketch_tool}", concept.SketchTool,
		"{direction_kind}", concept.Kind,
	).Replace(concept.ContextTemplate)
}

// candidatesPrompt adds the parallel-candidate rules (#242) while the plan tool
// is offered to this turn and the session is in the budget ("approve") mode,
// the only mode whose Agent may be asked for a production plan. The auto and
// strict modes tell the Agent not to propose or submit a plan, so a candidates
// block there would contradict them (#856).
//
// The block follows the request's mode reading and nothing else (#872): whether
// the session already holds a plan does not matter. Switching to a mode other
// than approve drops the block and the stored plan with it (the plan is read
// only in approve mode, by the prompt and by the grants); switching back to
// approve brings both back, the block next to the 【制作预算】 block that states
// the stored plan. The block only teaches how to declare candidates in a plan
// the person asks for, so it never contradicts a plan already there. When the
// mode cannot be read the block is left out, like the approval block (#7).
func (orchestrator *Orchestrator) candidatesPrompt(registry *toolRegistry, scope string, reading approvalModeReading) string {
	candidates := orchestrator.schema.Candidates
	if !candidates.Enabled || strings.TrimSpace(candidates.ContextTemplate) == "" {
		return ""
	}
	if !registryOffers(registry, scope, orchestrator.planProposalTool()) {
		return ""
	}
	if !reading.known || reading.mode != approvalpolicy.ModeBudget {
		return ""
	}
	return strings.NewReplacer(
		"{maximum}", strconv.Itoa(candidates.MaxCount),
		"{sources}", strings.Join(candidates.Sources, ", "),
	).Replace(candidates.ContextTemplate)
}

// planProposalTool is the declared Agent tool that proposes a production plan.
func (orchestrator *Orchestrator) planProposalTool() string {
	for _, tool := range orchestrator.schema.AgentTools {
		if tool.Execution.ImplementationKey == "plan.propose" {
			return tool.Name
		}
	}
	return ""
}

func registryOffers(registry *toolRegistry, scope, name string) bool {
	if registry == nil || name == "" {
		return false
	}
	for _, tool := range registry.describe(scope) {
		if tool.Name == name {
			return true
		}
	}
	return false
}
