package localparts

import (
	"errors"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

const operation = "local_model_parts"

// invalidModel reports a source that passed the container checks but violates
// the static rewrite subset. The detail stays generic; the reason is internal.
func invalidModel(reason string) error {
	return &generation.Error{Code: generation.ErrInvalidModelInput, Operation: operation, Detail: "模型内容不符合本地拆分或合并约束", Cause: errors.New(reason)}
}

// The Schema messages of the content the first version deliberately refuses.
const (
	reasonRigged       = "error.model_parts_rigged"
	reasonNotTriangles = "error.model_parts_not_triangles"
	reasonNoGeometry   = "error.model_parts_no_geometry"
)

// unsupportedModel carries a user-visible reason: key names its Schema text, so
// the person and the Agent read the cause and not only that the model is not
// supported (#1473). detail stands in for a Catalog without that text.
func unsupportedModel(key, detail string) error {
	return &generation.Error{Code: generation.ErrUnsupportedModelInput, Operation: operation, Detail: detail,
		UserFacing: true, DetailKey: key}
}

// limitError reports a bound declared by the frozen Offering, not a malformed
// source.
func limitError(reason string) error {
	return &generation.Error{Code: generation.ErrModelInputLimit, Operation: operation, Detail: "模型超出本地拆分或合并的资源上限", Cause: errors.New(reason)}
}

func sourceError() error {
	return &generation.Error{Code: generation.ErrInvalidInput, Operation: operation, Detail: "模型来源与冻结输入不一致"}
}

func unavailableError(detail string, cause error) error {
	return &generation.Error{Code: generation.ErrUnavailable, Operation: operation, Detail: detail, Cause: cause}
}
