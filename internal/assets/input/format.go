package input

import (
	"cmp"
	"context"
	"io"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

const (
	modelRole    = "model"
	glbMediaType = "model/gltf-binary"
	glbMagic     = "glTF"
)

// inputMediaAllowed reports whether a parameter accepts the asset's recorded
// type. A saved model of an old Task without a recorded type is not known to be
// another format, so it is allowed as generation.BindModelSourceAt allows it
// when it offers that model as a source (#1062). Any other asset needs a type:
// it is sent upstream as the file's own.
func inputMediaAllowed(allowed []string, asset generation.InputAsset) bool {
	if len(allowed) == 0 || (asset.MediaType == "" && asset.Role == modelRole) {
		return true
	}
	for _, candidate := range allowed {
		if candidate == asset.MediaType ||
			(strings.HasSuffix(candidate, "/*") &&
				strings.HasPrefix(asset.MediaType, strings.TrimSuffix(candidate, "*"))) {
			return true
		}
	}
	return false
}

// recordedMediaType fills in the type of a saved model that has none recorded
// when its bytes are a GLB, so the Adapter's own check of the type accepts the
// model the binding offered. Every other asset is returned unchanged, and the
// stored row is never rewritten.
func (s *Service) recordedMediaType(ctx context.Context, parameter generation.Parameter, asset generation.InputAsset) (generation.InputAsset, error) {
	if asset.MediaType != "" || asset.Role != modelRole || len(parameter.MediaTypes) == 0 {
		return asset, nil
	}
	body, err := s.Open(ctx, asset)
	if err != nil {
		return asset, &generation.Error{Code: generation.ErrUnavailable, Operation: resolveOperation,
			Detail: "输入资产暂不可读取", Cause: err}
	}
	defer body.Close()
	header := make([]byte, len(glbMagic))
	if _, err := io.ReadFull(body, header); err == nil && string(header) == glbMagic {
		asset.MediaType = glbMediaType
	}
	return asset, nil
}

// formatRefusal says which formats the parameter takes and what to do next in
// the Schema's words (#1062); a Catalog without that text keeps the diagnostic.
func formatRefusal(offering generation.Offering, parameter generation.Parameter, actual, diagnostic string) error {
	reason := schema.InputRefusalMediaType
	if role, source := schema.SourceParameterRole(parameter); source && role == schema.SemanticSourceAsset {
		reason = schema.InputRefusalModelMediaType
	}
	if refusal := offering.ExecutionMessages.InputRefusal(reason, schema.InputRefusalValues{
		MediaType: cmp.Or(actual, "?"), Formats: parameter.FormatNames(),
	}); refusal != nil {
		refusal.Operation = resolveOperation
		return refusal
	}
	return &generation.Error{Code: generation.ErrInvalidInput, Operation: resolveOperation, Detail: diagnostic}
}
