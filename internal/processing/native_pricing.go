package processing

import (
	"encoding/json"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

func processingPrice(o generation.Offering, input json.RawMessage) (int, *schema.NativeQuote, error) {
	if o.NativePricing != nil {
		q, e := o.DefaultNativeQuote(input)
		return 0, q, e
	}
	// With the defaults and forced values its submission gets, as the quote above:
	// a plan's buttons name this price (#1434).
	credits, e := o.DefaultTotalCredits(input)
	return credits, nil, e
}

// Quote is the price a plan of these steps would freeze for each of them, by the
// rule Create prices them with (#1449); nil for a step it cannot price now: an
// unknown or changed Offering, an input that names no price, or an Offering
// that bills in credits and declares none (unpriced in budget.EstimateSteps
// too): that is not free. Nothing is prepared, stored or submitted.
func (s *Service) Quote(steps []StepRequest) []*Price {
	quotes := make([]*Price, len(steps))
	for index, step := range steps {
		offering, ok := s.catalog.Get(step.OfferingID)
		if !ok || !offering.Enabled || offering.Domain != generation.DomainProcessing || offering.Revision != step.ExpectedOfferingRevision {
			continue
		}
		credits, quote, err := processingPrice(offering, step.Input)
		if err == nil && (quote != nil || credits > 0 || !offering.CreditsMetered) {
			quotes[index] = &Price{EstimatedCredits: credits, NativeQuote: quote}
		}
	}
	return quotes
}

// invalidStepInput is the refusal of a plan step whose input the Catalog
// refused. A missing or over-limit extra-credit consent (the Schema execution
// messages extra_credits_consent_required and extra_credits_over_limit, which
// the Catalog raises with operation authorize_extra_credits) keeps its
// user-facing reason, so the person sees that ticking the consent lets them
// continue (#1025, #700); it still matches ErrInvalid. Every other refusal is
// the generic invalid plan: a later step is normalized with a placeholder
// source, which must not reach a requester-visible reason.
func invalidStepInput(err error) error {
	refusal := schema.UserFacingError(err)
	if refusal == nil || refusal.Operation != "authorize_extra_credits" {
		return ErrInvalid
	}
	reason := *refusal
	reason.Cause = ErrInvalid
	return &reason
}

// refrozenStepInput is a step's stored input as a retry, a resume or a
// re-freeze prepares it again under today's Offering: with the Offering's
// extra-credit consent set. The person's click that prices the step again is
// the consent, and the step's grant still decides the
// frozen price, as for taskretry and taskreroll (generation.ConsentedInput).
// Without it a step stored before its Offering quoted extras (Meshy Retexture
// at the default 8K before #1025) is refused when it is prepared, with no way
// to consent. An Offering without the flag keeps the input unchanged.
func refrozenStepInput(o generation.Offering, input json.RawMessage) (json.RawMessage, error) {
	if o.ExtraConsentParameter() == "" {
		return input, nil
	}
	if len(input) == 0 {
		input = json.RawMessage(`{}`)
	}
	return o.WithExtraConsent(input)
}

func (s Step) MarshalJSON() ([]byte, error) {
	type plain Step
	return schema.MarshalPriceProjection(plain(s), s.NativeQuote != nil, "estimated_credits")
}
