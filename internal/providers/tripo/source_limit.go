package tripo

import (
	"context"
	"errors"
	"fmt"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/sourcemodel"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// validateSourceLimit refuses a step before submission when its source is over
// the Offering's source_model_limit (#1495). The step names the source by its
// upstream job, so the judged file is the stored copy of that job's own result
// (sourcemodel.UpstreamResults); the largest counts when there are several. What
// the platform does not know refuses nothing: a result no longer stored, a file
// it cannot open, a model it cannot count, a mesh that may be made of quads.
func (a *Adapter) validateSourceLimit(ctx context.Context, offering generation.Offering, owner generation.OwnerID, source generation.TaskDependency) error {
	limit := offering.SourceModelLimit
	if limit == nil {
		return nil
	}
	results := sourcemodel.UpstreamResults(source)
	if limit.MaxBytes > 0 {
		var size int64
		for _, result := range results {
			known, err := a.upstreamSizeAtLeast(ctx, owner, result, limit.MaxBytes)
			if err != nil {
				return err
			}
			size = max(size, known)
		}
		if size > limit.MaxBytes {
			return inputRefusalWithCause(offering, schema.InputRefusalModelTooLarge,
				schema.InputRefusalValues{Size: schema.SizeText(size, true), Limit: schema.SizeText(limit.MaxBytes, false)},
				"Tripo 来源模型超过文件大小上限", fmt.Errorf("%w: at least %d bytes, limit %d", generation.ErrSourceOverLimit, size, limit.MaxBytes))
		}
	}
	maxTriangles := limit.TrianglesFor(source.Input)
	if maxTriangles <= 0 || a.inputAssets == nil {
		return nil
	}
	policy := modelinput.GeneratedPolicy()
	var worst modelinput.Profile
	for _, result := range results {
		asset := result.Asset
		if asset.MediaType != sourcemodel.GLBMediaType || asset.Size > policy.Limits.MaxBytes {
			continue
		}
		profile, known, err := sourcemodel.Measure(ctx, a.inputAssets, sourcemodel.StoredInput(owner, asset), policy)
		if err != nil && !errors.Is(err, sourcemodel.ErrUnreadable) {
			return err
		}
		if known && profile.InstancedTriangles > worst.InstancedTriangles {
			worst = profile
		}
	}
	if !worst.ExceedsInstancedTriangles(maxTriangles) {
		return nil
	}
	return inputRefusalWithCause(offering, schema.InputRefusalFaceLimit,
		schema.InputRefusalValues{Faces: worst.InstancedTriangles, FaceLimit: maxTriangles, Alternative: limit.TriangleAlternative},
		"Tripo 来源模型超过三角面上限", fmt.Errorf("%w: %d triangles, limit %d", generation.ErrSourceOverLimit, worst.InstancedTriangles, maxTriangles))
}

// upstreamSizeAtLeast is what the stored copy proves about the size of the
// upstream's own file. The recorded size is that file's, except for an export:
// its textures were written again (an 8K PNG export of a small source can be over
// the limit by itself), so only the mesh it kept counts. An export whose content
// cannot be read proves nothing. Only a copy over the limit is opened.
func (a *Adapter) upstreamSizeAtLeast(ctx context.Context, owner generation.OwnerID, result sourcemodel.Result, limit int64) (int64, error) {
	if !result.Converted || result.Size <= limit {
		return result.Size, nil
	}
	if a.inputAssets == nil || result.MediaType != sourcemodel.GLBMediaType {
		return 0, nil
	}
	images, known, err := sourcemodel.ImageBytes(ctx, a.inputAssets, sourcemodel.StoredInput(owner, result.Asset))
	if err != nil || !known {
		return 0, err
	}
	return result.Size - images, nil
}
