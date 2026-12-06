package chat

import (
	"slices"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// The model's own provider runs the next step (#839). One rule, read by the
// processing tools (single step and plan), the production plan's quotes and
// the asset list's route: among the services a step could run, those of the
// provider that made the source come first. The Schema declares which steps
// follow it (processing.source_provider_first); a service the person named or
// an explicit offering_id never goes through it.

// SourceProviderCapabilities is every step some processing tool declares in
// source_provider_first, for the callers that quote a step without a tool.
func SourceProviderCapabilities(tools []catalog.ChatToolSchema) []generation.Capability {
	var capabilities []generation.Capability
	for _, tool := range tools {
		if tool.Processing == nil {
			continue
		}
		for _, capability := range tool.Processing.SourceProviderFirst {
			if !slices.Contains(capabilities, capability) {
				capabilities = append(capabilities, capability)
			}
		}
	}
	return capabilities
}

// SourceProvider is the source provider of a model made or processed by an
// Offering of provider: that provider when it makes 3D models in the Catalog
// (offerings has one of its Offerings in the 3D model domain), "" otherwise.
// An uploaded model or one the platform itself processed has no source
// provider, so there is no "same provider" to keep: the rule then leaves the
// step's services as they were and asks nothing more (#839 decision, #700).
func SourceProvider(provider string, offerings []generation.Offering) string {
	if provider == "" {
		return ""
	}
	for _, offering := range offerings {
		if offering.ProviderID == provider && offering.Domain == generation.DomainModel3D {
			return provider
		}
	}
	return ""
}

// KeepSourceProvider applies the rule to candidates: those whose provider is
// the source's when there is any (kept), the candidates untouched otherwise.
// none reports the case that asks the person instead of choosing: candidates
// exist, the source's provider is known, and none of them is that provider's.
// An unknown source provider ("", see SourceProvider) keeps everything.
func KeepSourceProvider[T any](candidates []T, provider string, providerOf func(T) string) (kept []T, none bool) {
	if provider == "" || len(candidates) == 0 {
		return candidates, false
	}
	for _, candidate := range candidates {
		if providerOf(candidate) == provider {
			kept = append(kept, candidate)
		}
	}
	if len(kept) == 0 {
		return candidates, true
	}
	return kept, false
}

// FollowSourceProvider is the source provider of the model after a step that
// ran offering, given the provider current before it (#866). One rule for the
// production plan's quotes and the asset list's route: a step that makes a
// model hands its own provider on (a Meshy remesh of a Tripo model is rigged as
// a Meshy model), a platform step leaves none (see SourceProvider), and a step
// that makes no model (a picture, a background removal, a report) leaves the
// provider as it was. The processing plan does not use it: it binds each step
// to the previous step's output, so it follows that step's own provider.
func FollowSourceProvider(current string, offering generation.Offering, offerings []generation.Offering) string {
	if MakesNoModel(offering) {
		return current
	}
	return SourceProvider(offering.ProviderID, offerings)
}

// MakesNoModel reports an Offering whose result is not a 3D model (a picture,
// or outputs that list no model), so a route's source provider passes it by.
func MakesNoModel(offering generation.Offering) bool {
	return offering.Domain == generation.DomainImage || (len(offering.Outputs) > 0 &&
		!slices.ContainsFunc(offering.Outputs, func(output generation.AssetRequirement) bool { return output.Role == "model" }))
}
