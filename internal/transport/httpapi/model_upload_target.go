package httpapi

import (
	"errors"
	"net/http"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

type modelTargetState int

const (
	// modelTargetNone: the request names no target (or the Schema declares no
	// target query parameters), so the upload is judged by the global profile.
	modelTargetNone modelTargetState = iota
	// modelTargetFound: the request names a declared uploaded_model parameter
	// of a declared Offering.
	modelTargetFound
	// modelTargetInvalid: a target query parameter is present but does not
	// name one Offering parameter that takes an uploaded model.
	modelTargetInvalid
)

// modelUploadTarget reads the Schema-declared query parameters with which a
// native upload names the Offering parameter it is for (#1013). Both must be
// given exactly once and name an Offering of the Catalog and one of its
// uploaded_model parameters on the declared model profile; anything else is
// invalid, never silently ignored. The returned parameter is the Offering's
// frozen declaration (its uploaded_model snapshot carries the budget). An
// invalid target also returns the internal reason, for the server log only.
func (s *Server) modelUploadTarget(request *http.Request) (*generation.Parameter, modelTargetState, error) {
	profile := s.application.Runtime.InputAssets.ModelProfile
	if profile == nil || profile.TargetParameter == "" {
		return nil, modelTargetNone, nil
	}
	query := request.URL.Query()
	offerings, hasOffering := query[profile.TargetOfferingParameter]
	parameters, hasParameter := query[profile.TargetParameter]
	if !hasOffering && !hasParameter {
		return nil, modelTargetNone, nil
	}
	if len(offerings) != 1 || len(parameters) != 1 || offerings[0] == "" || parameters[0] == "" {
		return nil, modelTargetInvalid, errors.New("model upload target: offering and parameter must each be given once and non-empty")
	}
	offering, found := s.generation.Offering(generation.OfferingID(offerings[0]))
	if !found {
		return nil, modelTargetInvalid, errors.New("model upload target: unknown offering")
	}
	for _, parameter := range offering.Parameters {
		if parameter.Name != parameters[0] {
			continue
		}
		if parameter.UploadedModel == nil || parameter.UploadedModel.ProfileID != profile.ID {
			return nil, modelTargetInvalid, errors.New("model upload target: parameter takes no uploaded model of the declared profile")
		}
		target := parameter
		return &target, modelTargetFound, nil
	}
	return nil, modelTargetInvalid, errors.New("model upload target: unknown parameter of the offering")
}
