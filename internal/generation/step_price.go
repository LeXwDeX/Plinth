package generation

import (
	"context"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// StepPrice is what one paid step costs, in the unit its Offering bills in. The
// zero price (neither a quote nor credits) is a step that names no price.
type StepPrice struct {
	Quote    *NativeQuote
	Credits  int
	Revision string
}

func (p StepPrice) named() bool { return p.Quote != nil || p.Credits > 0 }

// PreparedPrice is the price a frozen input is submitted at.
func PreparedPrice(prepared PreparedInput) StepPrice {
	price := StepPrice{Quote: prepared.NativeQuote, Revision: prepared.OfferingRevision}
	if price.Quote == nil && prepared.CreditsMetered {
		price.Credits = prepared.EstimatedCredits
	}
	return price
}

// PriceBefore is the price a person last knew for a step that runs again: that
// of the first of its earlier frozen inputs that names one, else the price of
// the Task itself. Inputs are frozen without a price before the field existed.
func PriceBefore(ctx context.Context, read func(context.Context, OwnerID, PreparedInputID) (PreparedInput, error),
	task Task, inputs ...PreparedInputID) (StepPrice, error) {
	for _, id := range inputs {
		if id == "" {
			continue
		}
		prepared, err := read(ctx, task.OwnerID, id)
		if IsCode(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return StepPrice{}, err
		}
		if price := PreparedPrice(prepared); price.named() {
			return price, nil
		}
	}
	price := StepPrice{Quote: task.NativeQuote, Revision: task.Offering.Revision}
	if price.Quote == nil && task.Offering.CreditsMetered {
		price.Credits = task.Offering.EstimateTotalCredits(task.Input)
	}
	return price, nil
}

// ChangedFrom says that the person has not seen this price yet (#1358). When the
// earlier price is not known, the Offering's revision stands for it: the same
// one ran at the same price, and another one is not passed over in silence.
func (p StepPrice) ChangedFrom(before StepPrice) bool {
	if before.named() {
		return p.Credits != before.Credits || !schema.SameNativePrice(p.Quote, before.Quote)
	}
	return p.named() && p.Revision != before.Revision
}
