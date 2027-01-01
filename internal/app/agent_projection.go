package app

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

type agentOfferingView struct {
	PriceMode          string              `json:"price_mode,omitempty"`
	DefaultNativeQuote *schema.NativeQuote `json:"default_native_quote,omitempty"`
	UpperNativeQuote   *schema.NativeQuote `json:"upper_native_quote,omitempty"`
	OfferingID         string              `json:"offering_id"`
	ModelID            string              `json:"model_id"`
	// StyleSkill marks an Offering that can apply a style Skill: it declares
	// the Schema's Skill feature (chat.skills.feature, #620). It is in the
	// ids-only view too, so the Agent picks such a model the first time.
	StyleSkill bool `json:"style_skill,omitempty"`
	// Description is the Offering's Schema description: what the step keeps
	// or changes (for example textures or size, #130). Absent when undeclared.
	Description string `json:"description,omitempty"`
	// Knowledge is the Offering's own prompt craft and model-quality
	// statements (#249). Sources stay maintainer-facing and are not projected.
	Knowledge *agentOfferingKnowledgeView `json:"knowledge,omitempty"`
	// An absent capacity is unknown, not a single-picture limit.
	ReferenceImageMax int `json:"reference_image_max,omitempty"`
	EstimatedCredits  int `json:"estimated_credits,omitempty"`
	// ExtraCredits are charged on top of EstimatedCredits when one of
	// ExtraCreditParameters takes a billed value.
	ExtraCredits          int      `json:"extra_credits,omitempty"`
	ExtraCreditParameters []string `json:"extra_credit_parameters,omitempty"`
	// DefaultQuote prices the step as it is frozen without further inputs
	// (declared and fixed defaults): ExtraCredits above is per billed item,
	// this is the whole amount (#321 I).
	DefaultQuote *agentQuoteView   `json:"default_quote,omitempty"`
	Sources      []agentSourceView `json:"sources,omitempty"`
	Inputs       []agentInputView  `json:"inputs,omitempty"`
	// MaxSourceTriangles is the most triangles the source 3D model of this
	// step may have (Offering.SourceModelLimit); a step over it is refused.
	MaxSourceTriangles int64 `json:"max_source_triangles,omitempty"`
	// MaxSourceTrianglesQuad is the same for a source generated as a quad mesh,
	// where the service counts a quad as one face (#1495).
	MaxSourceTrianglesQuad int64 `json:"max_source_triangles_quad,omitempty"`
	// MaxSourceSize is the largest source model file of this step, written as
	// the refusal writes it (#1495).
	MaxSourceSize string `json:"max_source_size,omitempty"`
	// SourceLimitAlternative is what to do about a source with too many
	// triangles when simplifying it does not help (#1495).
	SourceLimitAlternative string `json:"source_limit_alternative,omitempty"`
	// ChainLimits tells, for an Offering whose request sets the triangle count
	// of the model it delivers (Offering.OutputTriangles), what a later step
	// that limits its source accepts. A plan whose earlier step exceeds it is
	// refused before any step is paid, so the Agent picks compatible
	// parameters up front (#121).
	ChainLimits []agentChainLimitView `json:"chain_limits,omitempty"`
	// InputRules are the Offering's input groups across its inputs: of the
	// parameters it names, at least minimum and at most maximum may be given
	// (for example a prompt or a style picture, but not both), or their items
	// together stay within max_total_items. The Agent reads them before a call
	// instead of learning them from a refusal; the kernel enforces them.
	InputRules []agentInputRuleView `json:"input_rules,omitempty"`
}

// agentInputRuleView is one count or total input rule of an Offering. The
// parameter names are those of inputs and sources; message is the rule's own
// Schema reason, when declared.
type agentInputRuleView struct {
	Parameters    []string `json:"parameters"`
	Minimum       int      `json:"minimum,omitempty"`
	Maximum       int      `json:"maximum,omitempty"`
	MaxTotalItems int      `json:"max_total_items,omitempty"`
	Message       string   `json:"message,omitempty"`
}

// agentInputRules projects the Offering's count and total input rules. A
// conditional forbidden_when rule is not an input group and stays server-side.
func agentInputRules(offering generation.Offering) []agentInputRuleView {
	var views []agentInputRuleView
	for _, rule := range offering.InputRules {
		if len(rule.ForbiddenWhen) > 0 || len(rule.Parameters) == 0 {
			continue
		}
		view := agentInputRuleView{Parameters: append([]string(nil), rule.Parameters...), Message: rule.Message}
		if rule.MaxTotalItems > 0 {
			view.MaxTotalItems = rule.MaxTotalItems
		} else {
			view.Minimum, view.Maximum = rule.Minimum, rule.Maximum
		}
		views = append(views, view)
	}
	return views
}

// agentOfferingKnowledgeView is the Agent-facing part of Offering knowledge:
// what the model is good and bad at, how to write its prompt, and what a
// reference picture controls. The public three statements are here as well;
// sources and secrets are not.
type agentOfferingKnowledgeView struct {
	Strengths    []string                 `json:"strengths,omitempty"`
	Weaknesses   []string                 `json:"weaknesses,omitempty"`
	Limitations  []string                 `json:"limitations,omitempty"`
	Prompt       *agentOfferingPromptView `json:"prompt,omitempty"`
	ReferenceUse []string                 `json:"reference_use,omitempty"`
	// AlphaOutput is "native" when the model can deliver a real alpha channel
	// and "none" when it never can (#775); absent when the Schema is silent.
	AlphaOutput string `json:"alpha_output,omitempty"`
}

type agentOfferingPromptView struct {
	Language       string `json:"language,omitempty"`
	Form           string `json:"form,omitempty"`
	Unit           string `json:"unit,omitempty"`
	WordsMin       int    `json:"words_min,omitempty"`
	WordsMax       int    `json:"words_max,omitempty"`
	ReadsText      *bool  `json:"reads_text,omitempty"`
	NegativePrompt *bool  `json:"negative_prompt,omitempty"`
}

func agentOfferingKnowledge(knowledge *schema.OfferingKnowledge) *agentOfferingKnowledgeView {
	if knowledge == nil {
		return nil
	}
	view := &agentOfferingKnowledgeView{
		Strengths:    append([]string(nil), knowledge.Strengths...),
		Weaknesses:   append([]string(nil), knowledge.Weaknesses...),
		Limitations:  append([]string(nil), knowledge.Limitations...),
		ReferenceUse: append([]string(nil), knowledge.ReferenceUse...),
		AlphaOutput:  knowledge.AlphaOutput,
	}
	if knowledge.Prompt != nil {
		prompt := knowledge.Prompt
		view.Prompt = &agentOfferingPromptView{
			Language:       prompt.Language,
			Form:           prompt.Form,
			Unit:           prompt.Unit,
			WordsMin:       prompt.WordsMin,
			WordsMax:       prompt.WordsMax,
			ReadsText:      prompt.ReadsText,
			NegativePrompt: prompt.NegativePrompt,
		}
	}
	if len(view.Strengths) == 0 && len(view.Weaknesses) == 0 && len(view.Limitations) == 0 &&
		view.Prompt == nil && len(view.ReferenceUse) == 0 && view.AlphaOutput == "" {
		return nil
	}
	return view
}

// agentChainLimitView is one later step's source limit seen from the step that
// produces its model. Compatible lists, per topology, the largest target face
// count that still fits ("quad ≤ 190000 / triangle ≤ 380000"); it comes from
// the Schema's declared limit and face-to-triangle factors, not from text.
type agentChainLimitView struct {
	NextCapability string `json:"next_capability"`
	MaxTriangles   int64  `json:"max_triangles"`
	CountParameter string `json:"count_parameter"`
	Topology       string `json:"topology_parameter"`
	Compatible     string `json:"compatible"`
}

// agentInputView is one public input the Agent may set, with the choices
// the Offering declares (for example the animation actions).
type agentInputView struct {
	ImageSize        *schema.ImageSizeConstraint `json:"image_size,omitempty"`
	Integer          bool                        `json:"integer,omitempty"`
	Default          json.RawMessage             `json:"default,omitempty"`
	AdjustmentPolicy string                      `json:"adjustment_policy,omitempty"`
	AdjustmentReason string                      `json:"adjustment_reason,omitempty"`
	MinItems         int                         `json:"min_items,omitempty"`
	MaxItems         int                         `json:"max_items,omitempty"`
	Name             string                      `json:"name"`
	Label            string                      `json:"label,omitempty"`
	Type             string                      `json:"type"`
	Required         bool                        `json:"required,omitempty"`
	Minimum          *float64                    `json:"minimum,omitempty"`
	Maximum          *float64                    `json:"maximum,omitempty"`
	MaximumWhen      []schema.ConditionalMaximum `json:"maximum_when,omitempty"`
	MaxLength        int                         `json:"max_length,omitempty"`
	Options          []agentOptionView           `json:"options,omitempty"`
	// OptionsCompact replaces Options for a list longer than
	// agentCompactOptionThreshold: comma-separated "value:Name" entries, where
	// Name is the official name a label carries in trailing parentheses
	// (for example "4:Attack"). Chinese text and groups stay in the public
	// Schema; this keeps every list_offerings result small for the LLM.
	OptionsCompact string `json:"options_compact,omitempty"`
	// Supply is set on an image the person provides in the conversation, not
	// a value the Agent writes: "chat_image" inputs are passed as
	// reference_handles (a handle such as @img1). Required says whether the
	// step can run without it (#92).
	Supply     string   `json:"supply,omitempty"`
	MediaTypes []string `json:"media_types,omitempty"`
	MaxBytes   int64    `json:"max_bytes,omitempty"`
	// RequiredItems are the options every selection of a multi-select holds (for
	// example the GLTF conversion that delivers the model-role GLB), so the Agent
	// narrows a choice without dropping them (#278).
	RequiredItems []string `json:"required_items,omitempty"`
}

// agentCompactOptionThreshold is the largest option list the Agent projection
// still sends with full labels and groups.
const agentCompactOptionThreshold = 64

type agentOptionView struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	Group string `json:"group,omitempty"`
}

// agentQuoteView splits a credit price: base, extra and what the extra pays
// for, and whether that extra is fixed (always charged) or follows a choice.
type agentQuoteView struct {
	BaseCredits  int    `json:"base_credits"`
	ExtraCredits int    `json:"extra_credits,omitempty"`
	ExtraFor     string `json:"extra_for,omitempty"`
	ExtraFixed   bool   `json:"extra_fixed,omitempty"`
	TotalCredits int    `json:"total_credits"`
}

// agentDefaultQuote prices an Offering's declared defaults, fixed values
// included. Native-priced Offerings carry their own native quotes instead.
func agentDefaultQuote(offering generation.Offering) *agentQuoteView {
	if offering.NativePricing != nil || offering.Cost == nil {
		return nil
	}
	values := map[string]json.RawMessage{}
	fixedExtra := false
	for _, parameter := range offering.Parameters {
		if len(parameter.Default) > 0 && string(parameter.Default) != "null" {
			values[parameter.Name] = parameter.Default
		}
		if parameter.Fixed && parameter.Name == offering.Cost.SelectionParameter {
			fixedExtra = true
		}
	}
	input, _ := json.Marshal(values)
	total := offering.EstimateTotalCredits(input)
	detail := offering.ExtraCreditDetail(input)
	quote := &agentQuoteView{BaseCredits: total - detail.Credits, ExtraCredits: detail.Credits, TotalCredits: total}
	if detail.Credits > 0 {
		quote.ExtraFixed = fixedExtra
		quote.ExtraFor = detail.Label
		if len(detail.Items) > 0 {
			quote.ExtraFor = strings.TrimSpace(detail.Label + ": " + strings.Join(detail.Items, ", "))
		}
	}
	return quote
}

type agentSourceView struct {
	Parameter        string   `json:"parameter"`
	TaskCapabilities []string `json:"task_capabilities,omitempty"`
	SameProvider     bool     `json:"same_provider,omitempty"`
	MediaTypes       []string `json:"media_types,omitempty"`
}

type agentCapabilityView struct {
	Capability string              `json:"capability"`
	Domain     string              `json:"domain"`
	Offerings  []agentOfferingView `json:"offerings"`
}

type agentOfferingsSource interface {
	List(generation.Capability) []generation.Offering
}

// buildAgentOfferingsProjection 产出 schema→agent 的紧凑 offerings 投影，
// 供 list_offerings 工具喂给 LLM 做能力/模型选择（domain 区分 2D/3D）。
//
// capability and model narrow the projection to one capability id and one
// model_id ("" for either); model alone matches on the Offering's model_id,
// case-insensitively. detail=false gives the ids-only view: every matching
// capability and offering with its ids, and no description, knowledge, inputs
// or price (#382). The chat tool asks for it when the model named neither a
// capability nor a model, because it only needs the ids to ask for the one it
// is choosing between; a caller that reads a chosen Offering asks for detail.
// styleSkillFeature is chat.skills.feature: an Offering that declares it is
// marked style_skill (#620); empty marks none.
func buildAgentOfferingsProjection(
	capabilities []catalog.CapabilityPresentation,
	offerings agentOfferingsSource,
	available func(generation.OfferingID) bool,
	capability, model string, detail bool,
	styleSkillFeature string,
) json.RawMessage {
	capability = strings.TrimSpace(capability)
	model = strings.ToLower(strings.TrimSpace(model))
	views := make([]agentCapabilityView, 0, len(capabilities))
	for _, capabilityPresentation := range capabilities {
		if capability != "" && string(capabilityPresentation.ID) != capability {
			continue
		}
		view := agentCapabilityView{
			Capability: string(capabilityPresentation.ID),
			Domain:     string(capabilityPresentation.Domain),
		}
		for _, offering := range offerings.List(capabilityPresentation.ID) {
			if available != nil && !available(offering.ID) {
				// list_offerings 只投影运行时可用项：LLM 不能选择
				// 未注册/未启用的模型（B14）。
				continue
			}
			if model != "" && !strings.EqualFold(offering.ModelID, model) {
				continue
			}
			offeringView := agentOfferingView{
				OfferingID: string(offering.ID),
				ModelID:    offering.ModelID,
				StyleSkill: styleSkillFeature != "" && slices.Contains(offering.Features, styleSkillFeature),
			}
			if !detail {
				view.Offerings = append(view.Offerings, offeringView)
				continue
			}
			offeringView.Description = offering.Description
			offeringView.Knowledge = agentOfferingKnowledge(offering.Knowledge)
			for _, parameter := range offering.Parameters {
				if parameter.Semantic == generation.SemanticReferenceImage && parameter.Type == "asset-array" && parameter.MaxItems > 0 {
					offeringView.ReferenceImageMax = parameter.MaxItems
					break
				}
			}
			if offering.NativePricing != nil {
				offeringView.PriceMode = "native"
				offeringView.DefaultNativeQuote, _ = offering.DefaultNativeQuote(nil)
				offeringView.UpperNativeQuote, _ = offering.UpperNativeQuote()
			}
			offeringView.Inputs = agentInputViews(offering)
			offeringView.InputRules = agentInputRules(offering)
			if capabilityPresentation.Domain == generation.DomainProcessing {
				offeringView.Inputs = append(offeringView.Inputs, agentImageInputViews(offering)...)
				if offering.NativePricing == nil {
					// The quoted price includes the extras of fixed values (#324: Tripo's
					// complete export delivery), so the Agent never quotes the bare base.
					offeringView.EstimatedCredits = offering.QuotedCredits()
				}
				for _, parameter := range offering.Parameters {
					role, isSource := schema.SourceParameterRole(parameter)
					if !isSource {
						continue
					}
					chainSource := (role == schema.SemanticSourceTask && parameter.Type == "task") ||
						(role == schema.SemanticSourceAsset && parameter.Type == "asset")
					if !chainSource {
						continue
					}
					source := agentSourceView{Parameter: parameter.Name, SameProvider: parameter.SameProvider,
						MediaTypes: append([]string(nil), parameter.MediaTypes...)}
					for _, allowed := range parameter.TaskCapabilities {
						source.TaskCapabilities = append(source.TaskCapabilities, string(allowed))
					}
					offeringView.Sources = append(offeringView.Sources, source)
				}
				offeringView.DefaultQuote = agentDefaultQuote(offering)
				if limit := offering.SourceModelLimit; limit != nil {
					offeringView.MaxSourceTriangles = limit.MaxTriangles
					if limit.QuadParameter != "" {
						offeringView.MaxSourceTrianglesQuad = 2 * limit.MaxTriangles
					}
					offeringView.SourceLimitAlternative = limit.TriangleAlternative
					if limit.MaxBytes > 0 {
						offeringView.MaxSourceSize = schema.SizeText(limit.MaxBytes, false)
					}
				}
				offeringView.ChainLimits = agentChainLimits(offering, offerings, available)
				// Extra credits are a choice only when some billed option is not fixed.
				if cost := offering.Cost; cost != nil && cost.ExtraCredits > 0 && offering.MaximumEstimatedCredits() > offering.QuotedCredits() {
					offeringView.ExtraCredits = cost.ExtraCredits
					for _, condition := range cost.ExtraWhen {
						offeringView.ExtraCreditParameters = append(offeringView.ExtraCreditParameters, condition.Parameter)
					}
					if cost.SelectionParameter != "" {
						offeringView.ExtraCreditParameters = append(offeringView.ExtraCreditParameters, cost.SelectionParameter)
					}
				}
			}
			view.Offerings = append(view.Offerings, offeringView)
		}
		views = append(views, view)
	}
	out, err := json.Marshal(map[string]any{"capabilities": views})
	if err != nil {
		return json.RawMessage(`{"capabilities":[]}`)
	}
	return out
}

// agentChainLimits lists the later processing steps that limit the triangles of
// their source model and can take this Offering's model as that source. Empty
// unless the Offering declares how its request sets the triangle count
// (Offering.OutputTriangles).
func agentChainLimits(offering generation.Offering, offerings agentOfferingsSource, available func(generation.OfferingID) bool) []agentChainLimitView {
	estimate := offering.OutputTriangles
	if estimate == nil {
		return nil
	}
	var views []agentChainLimitView
	seen := map[string]bool{}
	for _, next := range offerings.List("") {
		limit := next.SourceModelLimit
		if limit == nil || limit.MaxTriangles <= 0 || (available != nil && !available(next.ID)) {
			continue
		}
		takes := false
		for _, parameter := range next.Parameters {
			if role, isSource := schema.SourceParameterRole(parameter); isSource && role == schema.SemanticSourceTask {
				for _, allowed := range parameter.TaskCapabilities {
					takes = takes || allowed == offering.Capability
				}
			}
		}
		// A step of the same capability may still not take this Offering's model
		// at any count: a Tripo rig takes only Tripo generations (#1495).
		if _, err := generation.BindProjectedModelSource(next, offering); err != nil {
			continue
		}
		compatible := schema.FormatTopologyBudgets(estimate.CompatibleFaceBudgets(*limit))
		key := string(next.Capability) + "|" + compatible
		if !takes || seen[key] {
			continue
		}
		seen[key] = true
		views = append(views, agentChainLimitView{NextCapability: string(next.Capability), MaxTriangles: limit.MaxTriangles,
			CountParameter: estimate.CountParameter, Topology: estimate.TopologyParameter, Compatible: compatible})
	}
	return views
}

// agentInputViews lists the scalar inputs of a processing Offering. Source,
// file-valued and consent parameters are not the Agent's to set directly.
func agentInputViews(offering generation.Offering) []agentInputView {
	var views []agentInputView
	for _, parameter := range offering.Parameters {
		if _, isSource := schema.SourceParameterRole(parameter); isSource {
			continue
		}
		switch parameter.Type {
		case "asset", "asset-array", "task":
			continue
		}
		if parameter.Name == offering.ExtraConsentParameter() {
			continue
		}
		if !offering.AgentParameterAllowed(parameter) {
			continue
		}
		view := agentInputView{ImageSize: parameter.ImageSize, Integer: parameter.Integer, Name: parameter.Name, Label: parameter.Label, Type: parameter.Type,
			Required: parameter.Required, Minimum: parameter.Minimum, Maximum: parameter.Maximum, MaximumWhen: parameter.MaximumWhen,
			MaxLength: parameter.MaxLength, Default: parameter.Default, AdjustmentPolicy: parameter.AdjustmentPolicy, AdjustmentReason: parameter.AdjustmentReason, MinItems: parameter.MinItems, MaxItems: parameter.MaxItems,
			RequiredItems: append([]string(nil), parameter.RequiredItems...)}
		if compact, ok := compactAgentOptions(parameter.Options); ok {
			view.OptionsCompact = compact
		} else {
			for _, option := range parameter.Options {
				view.Options = append(view.Options, agentOptionView{Value: option.Value, Label: option.Label, Group: option.Group})
			}
		}
		views = append(views, view)
	}
	return views
}

// agentImageInputViews lists the reference images an Offering takes from the
// conversation, so the Agent sees that a service requires (or accepts) a
// picture instead of concluding it takes only a prompt (#92). They come from
// the Offering's own reference-image parameters; nothing is hard-coded.
func agentImageInputViews(offering generation.Offering) []agentInputView {
	var views []agentInputView
	for _, parameter := range offering.Parameters {
		if !schema.ConversationReferenceImage(parameter) || parameter.Name == offering.ExtraConsentParameter() {
			continue
		}
		views = append(views, agentInputView{Name: parameter.Name, Label: parameter.Label, Type: parameter.Type, Required: parameter.Required,
			MinItems: parameter.MinItems, MaxItems: parameter.MaxItems, Supply: "chat_image",
			MediaTypes: append([]string(nil), parameter.MediaTypes...), MaxBytes: parameter.MaxBytes})
	}
	return views
}

func (o agentOfferingView) MarshalJSON() ([]byte, error) {
	type plain agentOfferingView
	return schema.MarshalPriceProjection(plain(o), o.PriceMode == "native", "estimated_credits", "extra_credits")
}

// compactAgentOptions encodes a large option list as "value:Name,...". Name is
// the text in a label's trailing " (...)", else the whole label. A list that
// cannot be encoded unambiguously keeps the full form.
func compactAgentOptions(options []schema.ParameterOption) (string, bool) {
	if len(options) <= agentCompactOptionThreshold {
		return "", false
	}
	entries := make([]string, 0, len(options))
	for _, option := range options {
		name := option.Label
		if strings.HasSuffix(name, ")") {
			if open := strings.LastIndex(name, " ("); open >= 0 {
				name = name[open+2 : len(name)-1]
			}
		}
		if name == "" || strings.ContainsAny(option.Value, ",:") || strings.Contains(name, ",") {
			return "", false
		}
		entries = append(entries, option.Value+":"+name)
	}
	return strings.Join(entries, ","), true
}
