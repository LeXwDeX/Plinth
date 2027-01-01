package processing

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// chainTriangles follows the triangle count a Processing Plan's model has as
// the steps run (#121). Only the Schema says how a step changes it: an Offering
// that declares output_triangles (Remesh) resets it to the estimate its request
// gives; every other step keeps the model's geometry. When no step so far
// declared an estimate the count is unknown, and nothing is refused here: the
// Provider's own pre-submission check (#103) stays the fallback for a source
// it can measure.
//
// Most text-to-3D and image-to-3D sources are in that category: their
// target_polycount only takes effect when should_remesh is set, and some
// models declare no topology, so the Schema holds no unconditional estimate of
// the triangles they deliver. They declare no output_triangles, and a plan
// whose first step follows such a task is judged by the #103 check on the
// delivered GLB instead. Rodin Gen-2.5 is the generation Offering that does
// declare one (#304): its face count always applies and its topology is always
// named, so a finished Rodin task starts the chain with the triangles its own
// frozen request delivers, a Quad face counting 2.2 of them.
type chainTriangles struct {
	known     bool
	triangles int64
	producer  generation.Offering
}

// after returns the chain once offering has run with input.
func (c chainTriangles) after(offering generation.Offering, input json.RawMessage) chainTriangles {
	if offering.OutputTriangles == nil {
		return c
	}
	triangles, ok := offering.EstimateOutputTriangles(input)
	if !ok {
		return chainTriangles{}
	}
	return chainTriangles{known: true, triangles: triangles, producer: offering}
}

// check refuses offering when the model it would receive is estimated over the
// source-model limit it declares. The refusal is a UserFacing Schema error
// (execution message plan_source_face_limit) that still matches ErrInvalid, so
// existing callers keep their handling and richer ones show the reason.
func (c chainTriangles) check(offering generation.Offering) error {
	limit := offering.SourceModelLimit
	if limit == nil || limit.MaxTriangles <= 0 || !c.known || c.triangles <= limit.MaxTriangles {
		return nil
	}
	choices := schema.FormatTopologyBudgets(c.producer.OutputTriangles.CompatibleFaceBudgets(*limit))
	refusal := offering.ExecutionMessages.PlanSourceFaceLimitRefusal(
		offeringServiceName(c.producer), offeringServiceName(offering), c.triangles, limit.MaxTriangles, choices)
	if refusal == nil {
		return ErrInvalid
	}
	refusal.Cause = ErrInvalid
	return refusal
}

func offeringServiceName(offering generation.Offering) string {
	if offering.ModelName != "" {
		return offering.ModelName
	}
	return offering.ModelID
}

// sourceLimitValidator is the kernel's read-only input check. It is optional: a
// gateway without it leaves the check to the step's own preparation.
type sourceLimitValidator interface {
	ValidateOfferingInput(context.Context, generation.OwnerID, generation.OfferingID, string, json.RawMessage) error
}

// checkSourceLimit refuses a plan whose first step cannot take the model it
// starts from because the model is over the step's source_model_limit (#1495).
// The first step is the only one whose source exists already; a later step is
// judged by the same check when it is prepared. Any other answer, a check that
// could not run included, is left to that preparation as before. The refusal
// keeps the Schema's reason and matches ErrInvalid.
func (s *Service) checkSourceLimit(ctx context.Context, owner generation.OwnerID, offering generation.Offering, input json.RawMessage) error {
	validator, ok := s.gateway.(sourceLimitValidator)
	if !ok || offering.SourceModelLimit == nil {
		return nil
	}
	if err := validator.ValidateOfferingInput(ctx, owner, offering.ID, offering.Revision, input); errors.Is(err, generation.ErrSourceOverLimit) {
		return errors.Join(ErrInvalid, err)
	}
	return nil
}
