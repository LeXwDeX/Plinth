package schemaimages

import (
	"context"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/imagewire"
)

// ValidateInput refuses, before a Task is created, an input file the request
// encoding would refuse: over the parameter's max_bytes, or over the pixel
// count of the Offering's declared alpha_flatten rule (#801). It reads only
// recorded sizes and image headers and never contacts the upstream; the
// refusal carries the Schema text naming the limit (and, for pixels, a
// suggested smaller size). Start repeats the same check for frozen inputs.
func (a *Adapter) ValidateInput(ctx context.Context, request generation.InputValidationRequest) error {
	return imagewire.CheckInputLimits(ctx, request.Offering, request.Input, request.InputAssets, a.inputs)
}

var _ generation.ProviderInputValidator = (*Adapter)(nil)
