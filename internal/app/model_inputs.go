package app

import (
	"context"
	"fmt"
	"log/slog"

	inputassets "github.com/LeXwDeX/Plinth/internal/assets/input"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelsource"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/transport/httpapi"
)

func modelInputValidation(profile *catalog.ModelInputProfile) (inputassets.UploadValidator, modelinput.Policy, error) {
	if profile == nil {
		return nil, modelinput.Policy{}, nil
	}
	l := profile.Limits
	policy := modelinput.Policy{ProfileID: profile.ID, Revision: profile.Revision, Limits: modelinput.Limits{
		MaxBytes: l.MaxBytes, MaxJSONBytes: l.MaxJSONBytes, MaxDepth: l.MaxDepth, MaxElements: l.MaxElements,
		MaxVertices: l.MaxVertices, MaxTriangles: l.MaxTriangles, MaxNodes: l.MaxNodes, MaxWork: l.MaxWork,
		MaxImagePixels: l.MaxImagePixels, MaxTotalImagePixels: l.MaxTotalImagePixels}}
	if err := policy.Validate(); err != nil {
		return nil, modelinput.Policy{}, err
	}
	if !policy.Uploadable() {
		return nil, modelinput.Policy{}, fmt.Errorf("model_profile %q is not an upload profile", profile.ID)
	}
	return modelsource.UploadValidator(policy, profile.AssetType, profile.Extensions, profile.MediaTypes), policy, nil
}

// configureModelValidationQueue installs the process-wide queue for whole-file
// model validation (#952). Large files beyond the Schema's concurrency wait for
// a slot; nothing is refused. A Schema that declares no model profile or import
// profile has nothing to validate and leaves the queue off.
func configureModelValidationQueue(inputs catalog.InputAssetRuntimeSchema, logger *slog.Logger) error {
	if inputs.ModelProfile == nil && inputs.ModelImport == nil {
		modelinput.SetGate(nil)
		return nil
	}
	gate, err := modelinput.NewGate(inputs.ModelValidationConcurrency, inputs.ModelValidationQueueMinBytes, func(ctx context.Context, wait modelinput.GateWait) {
		if logger == nil {
			return
		}
		logger.Debug("模型校验排队",
			"request_id", httpapi.RequestIDFromContext(ctx),
			"size_bytes", wait.Size,
			"queued", wait.Queued,
			"waited_ms", wait.Waited.Milliseconds(),
			"canceled", wait.Canceled)
	})
	if err != nil {
		return fmt.Errorf("input_assets.model_validation_concurrency: %w", err)
	}
	modelinput.SetGate(gate)
	return nil
}
