package chat

import (
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #380 step 1: one rule chooses the model of a generation step, shared by the
// generation tools and the production plan. #810 settles which values are the
// person's decision and which only advise.
//
// The layers, highest first:
//
//  1. the person's lock: the session's explicit model for the step's workspace
//     domain, or this turn's structured request for its own tool (#373);
//  2. the Agent's model argument;
//  3. the approved production plan's step pin: the Offering the plan quoted;
//  4. the production purpose's recommendation;
//  5. the Offering's own default (PreferredOffering, the one place that says
//     what runs when nothing above chose).
//
// Only the lock and the turn's structured request are the person's decisions.
// The Agent's argument is a decision too, so a call naming another model than
// the lock, or naming a model no available Offering carries, is refused
// instead of replaced. The plan pin is the plan's own quote: an unavailable
// pin is refused the same way, because another Offering would be charged
// outside the approved plan. The purpose recommendation and the default only
// advise: they are chosen when nothing above chose, and they never refuse a
// call.
//
// The workspace picker's value is not a layer (#613, #810): it is a display
// value, which may merely be restored from another session or a previous
// visit, and a pick the person made there already is the session lock. A value
// that differs from the recommendation neither refuses a call nor asks the
// person; the reply states which model ran and why (the Schema's
// model_used_note), so the person sees the model and changes it in one step.
//
// One model may exist in several step shapes (text, single picture, several
// views). The Catalog declares those shapes as one model family, so a lock on
// Meshy 7.5 and a plan step that names Meshy 7.5 multiview are the same
// person's model in another shape, not a conflict (#417).

// ModelSource names the layer that chose a step's model.
type ModelSource string

const (
	// ModelSourceLock is the person's explicit session pick.
	ModelSourceLock ModelSource = "lock"
	// ModelSourceTurn is this turn's structured request (the multiview panel or
	// the three-view card), which replaces the lock for its own tool (#373).
	ModelSourceTurn ModelSource = "turn"
	// ModelSourceAgent is the Agent's model argument.
	ModelSourceAgent ModelSource = "agent"
	// ModelSourcePlan is the Offering the approved plan pins for the step.
	ModelSourcePlan ModelSource = "plan"
	// ModelSourcePurpose is the production purpose's recommendation.
	ModelSourcePurpose ModelSource = "purpose"
	// ModelSourceDefault is the Offering's own default.
	ModelSourceDefault ModelSource = "default"
)

// ModelConflictKind names why no model was chosen.
type ModelConflictKind string

const (
	// ModelConflictUnavailable: the named model has no available Offering of
	// the capability, so nothing can run it.
	ModelConflictUnavailable ModelConflictKind = "unavailable"
	// ModelConflictLocked: the call named another model than the person's.
	ModelConflictLocked ModelConflictKind = "locked"
	// ModelConflictInput: the model that decides cannot run this request (its
	// views or the frozen selection mask), and no member of its family can.
	ModelConflictInput ModelConflictKind = "input"
)

// ModelConflict is one refusal of the model resolution: which layer refused,
// what it named and which Offering it resolved, with every candidate so the
// caller can word what could run instead.
type ModelConflict struct {
	Kind ModelConflictKind
	// Layer is the layer that refused.
	Layer ModelSource
	// Named is the name the layer used: the lock's model, the Agent's
	// argument, the plan's pin, or "" when the request's input fits nothing.
	Named string
	// Offering is the Offering the layer resolved; zero when the name selected
	// none.
	Offering generation.Offering
	// Locked is the person's Offering when Layer named another model.
	Locked generation.Offering
	// Candidates are the capability's available Offerings, in Catalog order.
	Candidates []generation.Offering
}

// ModelResolution is one step's model: the Offering, the layer that chose it
// and, for a purpose, its identity and reason. Family reports that the
// Offering is the lock's model in another shape. Exactly one of Offering and
// Conflict is set.
type ModelResolution struct {
	Offering generation.Offering
	Source   ModelSource
	Profile  string
	Reason   string
	Family   bool
	Conflict *ModelConflict
}

// ChoiceSource is the tool result's model_choice source of a resolution, in
// the Schema's public vocabulary: the person's choice ("user") for the lock,
// this turn's request and the approved plan, the Agent's argument, the purpose
// recommendation, or the default.
func (resolution ModelResolution) ChoiceSource() string {
	switch resolution.Source {
	case ModelSourceAgent:
		return "agent"
	case ModelSourcePurpose:
		return "profile"
	case ModelSourceDefault:
		return "default"
	default:
		return "user"
	}
}

// ModelRequest is one generation request's model decision. The caller supplies
// the capability's available Offerings and the names every layer carries; the
// resolver owns the order, the conflicts and the family substitution.
type ModelRequest struct {
	// Candidates are the capability's enabled, runtime-available Offerings, in
	// Catalog order.
	Candidates []generation.Offering
	// Lock is the person's explicit model for the step's workspace domain; this
	// turn's structured request replaces it for its own tool.
	Lock string
	// LockSource is where Lock came from: ModelSourceLock (the session) or
	// ModelSourceTurn (this turn's structured request). Empty means the session.
	LockSource ModelSource
	// Named is the Agent's model argument.
	Named string
	// PlanPinned is the Offering the approved plan pins for the capability, in
	// any form a model is named by (Offering ID, model ID, provider/model). It
	// is empty when the turn runs no plan or the plan pins nothing here.
	PlanPinned string
	// Recommended are the purpose's recommended models for the request's shape,
	// in order; Profile and Reason name the purpose for the result.
	Recommended []string
	Profile     string
	Reason      string
	// Fits reports whether an Offering can take the request's whole input: its
	// reference pictures, its views and the frozen selection mask. The purpose
	// recommendations are filtered by it, because a recommendation that cannot
	// run the step is not a recommendation. Nil fits every candidate.
	Fits func(generation.Offering) bool
	// Views reports whether an Offering takes this request's views; nil when the
	// request is no multiview step. It is not a refusal: a lock runs the same
	// model family's shape that takes the views (#417), and any other chosen
	// model is left to the step's own view check, which words what is wrong.
	Views func(generation.Offering) bool
	// SupportsMask reports whether an Offering binds the turn's frozen
	// selection mask; nil when the turn carries none. A mask is all-or-nothing,
	// so a lock, a named model or a plan pin that cannot bind it is refused
	// rather than run without it (#244).
	SupportsMask func(generation.Offering) bool
	// Default picks the model when no layer above chose one, among the
	// candidates that run. Nil takes the Offering with the default flag, then
	// the one with the recommended flag, then the first, in Catalog order.
	Default func([]generation.Offering) (generation.Offering, bool)
}

// ResolveModel chooses the Offering of one generation request by the layers
// described above: the person's lock, the Agent's argument, the plan's pin,
// the purpose's recommendation and the default.
func ResolveModel(request ModelRequest) ModelResolution {
	candidates := request.Candidates
	views := request.Views
	if views == nil {
		views = func(generation.Offering) bool { return true }
	}
	bindsMask := request.SupportsMask
	if bindsMask == nil {
		bindsMask = func(generation.Offering) bool { return true }
	}
	fits := request.Fits
	if fits == nil {
		fits = func(offering generation.Offering) bool { return views(offering) && bindsMask(offering) }
	}
	if len(candidates) == 0 {
		return ModelResolution{Conflict: &ModelConflict{Kind: ModelConflictUnavailable, Candidates: nil}}
	}

	// 1. The person's lock, or this turn's structured request.
	if lock := strings.TrimSpace(request.Lock); lock != "" {
		source := request.LockSource
		if source != ModelSourceTurn {
			source = ModelSourceLock
		}
		locked, matched := MatchModel(candidates, lock)
		if !matched {
			return refuseModel(ModelConflictUnavailable, source, lock, candidates)
		}
		chosen := locked
		if named := strings.TrimSpace(request.Named); named != "" && !ModelNameMatches(locked, named) {
			// The same model family in another step shape is still the person's
			// model: a step naming Meshy 7.5 multiview runs under a lock on
			// Meshy 7.5 (#417). A model of another family is a conflict.
			sibling, found := MatchModel(candidates, named)
			if !found || !SameModelFamily(locked, sibling) {
				return ModelResolution{Conflict: &ModelConflict{
					Kind: ModelConflictLocked, Layer: ModelSourceAgent,
					Named: named, Offering: sibling, Locked: locked, Candidates: candidates,
				}}
			}
			chosen = sibling
		}
		family := chosen.ID != locked.ID
		// The shape that takes the request: a multiview step under a
		// single-picture lock runs the same model family's multiview shape.
		if !views(chosen) {
			if sibling, found := familyShape(candidates, chosen, views); found {
				chosen, family = sibling, true
			}
		}
		if !bindsMask(chosen) {
			return ModelResolution{Conflict: &ModelConflict{
				Kind: ModelConflictInput, Layer: source,
				Named: lock, Offering: chosen, Candidates: candidates,
			}}
		}
		return ModelResolution{Offering: chosen, Source: source, Family: family}
	}

	// 2. The Agent's model argument: the input checks refuse an Offering this
	// call cannot take with their own precise messages.
	if named := strings.TrimSpace(request.Named); named != "" {
		chosen, matched := MatchModel(candidates, named)
		if !matched {
			return refuseModel(ModelConflictUnavailable, ModelSourceAgent, named, candidates)
		}
		if !bindsMask(chosen) {
			return ModelResolution{Conflict: &ModelConflict{
				Kind: ModelConflictInput, Layer: ModelSourceAgent,
				Named: named, Offering: chosen, Candidates: candidates,
			}}
		}
		return ModelResolution{Offering: chosen, Source: ModelSourceAgent}
	}

	// 3. The plan's pin. The plan quoted this Offering, so another one would be
	// charged outside the approved budget, unless the pin cannot take the step's
	// input at all.
	// unfitPin is the pinned Offering that could not take the input, kept so a
	// resolution that finds nothing below still names it in its refusal.
	var unfitPin *ModelConflict
	if pinned := strings.TrimSpace(request.PlanPinned); pinned != "" {
		chosen, matched := MatchModel(candidates, pinned)
		if !matched {
			return refuseModel(ModelConflictUnavailable, ModelSourcePlan, pinned, candidates)
		}
		// A pin whose Offering cannot take this step's input (its mask, its
		// reference pictures) is not refused: the plan quoted the step before the
		// input was known, so the resolution goes on to the layers below, which
		// pick by the same input test, and the source names the layer that chose.
		if fits(chosen) {
			return ModelResolution{Offering: chosen, Source: ModelSourcePlan}
		}
		unfitPin = &ModelConflict{
			Kind: ModelConflictInput, Layer: ModelSourcePlan,
			Named: pinned, Offering: chosen, Candidates: candidates,
		}
	}

	// 4. The purpose's recommendation: it advises, so an Offering that cannot
	// take the input is skipped and nothing is refused. The workspace picker's
	// value does not take part (#810): a recommendation that differs from the
	// value the picker shows neither refuses nor asks.
	for _, name := range request.Recommended {
		chosen, matched := MatchModel(candidates, name)
		if !matched || !fits(chosen) {
			continue
		}
		return ModelResolution{
			Offering: chosen, Source: ModelSourcePurpose,
			Profile: request.Profile, Reason: request.Reason,
		}
	}

	// 5. The Offering's own default, among those that can run the request.
	// After an unfit pin the default is picked by the same input test that
	// set the pin aside (its reference pictures included), so the step does
	// not move to another Offering that cannot take the input either.
	running := make([]generation.Offering, 0, len(candidates))
	for _, candidate := range candidates {
		if views(candidate) && bindsMask(candidate) && (unfitPin == nil || fits(candidate)) {
			running = append(running, candidate)
		}
	}
	pick := request.Default
	if pick == nil {
		pick = PreferredOffering
	}
	chosen, found := pick(running)
	if !found {
		// Nothing below the pin can take the input either: the refusal names
		// the pin, so a frozen mask no Offering binds is worded as such (#244)
		// instead of as an unnamed model being unavailable.
		if unfitPin != nil {
			return ModelResolution{Conflict: unfitPin}
		}
		return refuseModel(ModelConflictInput, ModelSourceDefault, "", candidates)
	}
	return ModelResolution{Offering: chosen, Source: ModelSourceDefault}
}

// refuseModel is the resolution that names nothing available.
func refuseModel(kind ModelConflictKind, layer ModelSource, named string, candidates []generation.Offering) ModelResolution {
	return ModelResolution{Conflict: &ModelConflict{
		Kind: kind, Layer: layer, Named: named, Candidates: candidates,
	}}
}

// familyShape finds the Offering of the same model family that passes accept,
// in Catalog order: the shape a lock needs when the person's own shape cannot
// take the request (a multiview step under a single-picture lock, #417).
func familyShape(candidates []generation.Offering, offering generation.Offering, accept func(generation.Offering) bool) (generation.Offering, bool) {
	if offering.ModelFamily == "" {
		return generation.Offering{}, false
	}
	for _, candidate := range candidates {
		if candidate.ID == offering.ID || !SameModelFamily(offering, candidate) {
			continue
		}
		if accept(candidate) {
			return candidate, true
		}
	}
	return generation.Offering{}, false
}

// SameModelFamily reports whether two Offerings are the same upstream model in
// different step shapes, as the Catalog declares it (Offering.ModelFamily).
func SameModelFamily(a, b generation.Offering) bool {
	if a.ModelFamily == "" || b.ModelFamily == "" || a.ModelFamily != b.ModelFamily {
		return false
	}
	return a.ProviderID == b.ProviderID && a.Domain == b.Domain
}

// ModelNameMatches reports whether name selects an Offering: its model ID, its
// Offering ID, or the provider and model ID pair the Catalog also shows.
func ModelNameMatches(offering generation.Offering, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	return name == offering.ModelID || name == string(offering.ID) ||
		(offering.ModelID != "" && offering.ProviderID != "" && name == offering.ProviderID+"/"+offering.ModelID)
}

// MatchModel finds the Offering a name selects among candidates.
func MatchModel(candidates []generation.Offering, name string) (generation.Offering, bool) {
	for _, offering := range candidates {
		if ModelNameMatches(offering, name) {
			return offering, true
		}
	}
	return generation.Offering{}, false
}

// ApplicableModelLock is the person's lock as it applies to one capability:
// the lock when the capability is the one it names, or when it names no
// Offering the Catalog declares at all (a model dropped without a successor:
// the step refuses it instead of silently running another one); empty when it
// names an Offering of another capability, which is not this step's decision.
//
// The rule is the one the production plan always applied (a lock on a 3D model
// is not a lock on the remesh step of the same workspace), and it is what makes
// the plan's quote and the executor's choice agree (#380 step 2): before it,
// only the plan filtered the lock, so the plan quoted a step the executor then
// refused. Offering state is deliberately not checked: a lock that names a
// disabled Offering of the capability stays a lock, and the step refuses it as
// unavailable.
func ApplicableModelLock(offerings []generation.Offering, lock, capability string) string {
	lock = strings.TrimSpace(lock)
	if lock == "" || capability == "" {
		return ""
	}
	names := false
	for _, offering := range offerings {
		if !ModelNameMatches(offering, lock) {
			continue
		}
		if string(offering.Capability) == capability {
			return lock
		}
		names = true
	}
	if names {
		return ""
	}
	return lock
}

// ResolvePlanPin maps a production plan's stored offering pin to the Offering
// ID of the current Catalog (#434). A plan saved before #426 pinned the Agent's
// model name there, while Plan.Allows and Plan.Covers compare the Offering ID a
// grant runs, so reading the old value unchanged leaves every pinned step
// off-plan. ModelNameMatches is the same rule the plan and the generation tools
// select an Offering with, so a name resolves here exactly when it would select
// that Offering in a new plan.
//
// Only an Offering of the pin's capability counts, and only when exactly one
// enabled Offering carries the name: an ambiguous name is not guessed, because
// the plan quoted one model and the other Offering's price is not what the
// person approved. A pin that already names an Offering ID resolves to itself;
// a name the Catalog does not declare reports false so the caller keeps the
// stored value and the step stays off-plan.
func ResolvePlanPin(offerings []generation.Offering, capability, pinned string) (string, bool) {
	capability, pinned = strings.TrimSpace(capability), strings.TrimSpace(pinned)
	if capability == "" || pinned == "" {
		return "", false
	}
	offeringID := ""
	for _, offering := range offerings {
		if !offering.Enabled || string(offering.Capability) != capability ||
			!ModelNameMatches(offering, pinned) {
			continue
		}
		if offeringID != "" {
			return "", false
		}
		offeringID = string(offering.ID)
	}
	return offeringID, offeringID != ""
}

// PreferredOffering picks the Offering to use when no layer named one: the one
// with the default flag first, then the one recommended, then the first, in
// Catalog order.
func PreferredOffering(candidates []generation.Offering) (generation.Offering, bool) {
	var recommended *generation.Offering
	for index := range candidates {
		offering := &candidates[index]
		if offering.Default {
			return *offering, true
		}
		if recommended == nil && offering.Recommended {
			recommended = offering
		}
	}
	switch {
	case recommended != nil:
		return *recommended, true
	case len(candidates) > 0:
		return candidates[0], true
	}
	return generation.Offering{}, false
}

// The keys of a purpose's recommended_offerings (#103, #239). They name the
// shape of the request: the 3-D usage recommends per input shape, the 2-D
// usage per capability.
const (
	ModelShapeTextTo3D      = "text-to-3d"
	ModelShapeImageTo3D     = "image-to-3d"
	ModelShapeMultiviewTo3D = "multiview-to-3d"
	ModelShapeTextToImage   = "text-to-image"
	ModelShapeImageToImage  = "image-to-image"
)

// ModelShapeOfCapability is the recommended_offerings key of a step declared
// by its capability, for a caller that knows no tool (the production plan). A
// multiview step is declared as image-to-3d, so it resolves the single-picture
// shape: a plan step that runs several views names its model itself.
func ModelShapeOfCapability(capability generation.Capability) string {
	switch capability {
	case generation.TextTo3D:
		return ModelShapeTextTo3D
	case generation.ImageTo3D:
		return ModelShapeImageTo3D
	case generation.TextToImage:
		return ModelShapeTextToImage
	case generation.ImageToImage:
		return ModelShapeImageToImage
	default:
		return ""
	}
}

// RecommendedOfferings is the declared recommendations of a purpose (3-D or
// 2-D) for a shape, in order; nil when the purpose declares none.
func RecommendedOfferings(profile PurposeProfile, shape string) []string {
	if shape == "" {
		return nil
	}
	return profile.RecommendedOfferings[shape]
}

// OfferingTakesReferences reports whether an Offering accepts a request that
// gives it references reference pictures: one picture for a single-asset
// parameter, the declared item limit for an array (an Offering that does not
// preserve the selection takes more and drops the surplus). It is the one input
// test the purpose recommendation, the plan's pin and the plan's quote share.
func OfferingTakesReferences(offering generation.Offering, references int) bool {
	if references <= 0 {
		return true
	}
	for _, parameter := range offering.Parameters {
		if parameter.Semantic != generation.SemanticReferenceImage {
			continue
		}
		switch parameter.Type {
		case "asset":
			return references == 1
		case "asset-array":
			return parameter.MaxItems == 0 || references <= parameter.MaxItems ||
				offering.ReferenceSelectionPolicy != "preserve"
		}
		return false
	}
	return false
}

// OfferingBindsMask reports whether an Offering declares a mask-semantic
// parameter, the one a frozen selection mask is written into (#244).
func OfferingBindsMask(offering generation.Offering) bool {
	for _, parameter := range offering.Parameters {
		if parameter.Semantic == generation.SemanticMask {
			return true
		}
	}
	return false
}
