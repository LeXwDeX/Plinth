package modelimport

import (
	"context"
	"errors"
	"math"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
)

// finishMesh writes the one-primitive model of a text or mesh format and checks
// it under the upload profile. The check is the contract: a converter never
// reports a GLB the profile would refuse.
func finishMesh(ctx context.Context, p primitive, policy modelinput.Policy, result Result) (Result, error) {
	if len(p.positions) == 0 || (p.indices != nil && len(p.indices) == 0) {
		return Result{}, refuse("no_geometry", "", nil)
	}
	return finishModel(ctx, singleMeshModel(p), policy, result)
}

// finishModel writes model as a GLB and validates it under policy.
func finishModel(ctx context.Context, model *outModel, policy modelinput.Policy, result Result) (Result, error) {
	if err := policy.Validate(); err != nil {
		return Result{}, RefusalOf(err)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	// The size of the file is known from the model before it is written (#1030):
	// the source already fit the import size limit (checked before it is read);
	// a converted model over the profile's byte limit grew from its geometry (a
	// text mesh written out as binary attributes), so "the file is too large"
	// would name the wrong cause, and a file that cannot pass is not built.
	body, err := model.glb(policy.Limits.MaxBytes)
	if errors.Is(err, errOutputTooLarge) {
		return Result{}, refuse("limit_geometry", "", err)
	}
	if err != nil {
		return Result{}, refuse("output_invalid", "", err)
	}
	if _, err := modelinput.ValidateGLBBytes(ctx, body, policy); err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		refusal := RefusalOf(err)
		switch refusal.Reason {
		case "corrupt", "version":
			refusal = refuse("output_invalid", "", err)
		case "limit_size":
			// A limit_size the byte check above cannot raise (the JSON chunk's
			// own limit): still the geometry's doing, for the same reason.
			refusal = refuse("limit_geometry", "", err)
		}
		return Result{}, refusal
	}
	result.Body = body
	return result, nil
}

// unitNormals normalizes in place; it reports false (and the caller drops the
// attribute) when any normal is zero or not finite, which a viewer could not
// light anyway.
func unitNormals(normals [][3]float32) bool {
	for i, n := range normals {
		x, y, z := float64(n[0]), float64(n[1]), float64(n[2])
		length := math.Sqrt(x*x + y*y + z*z)
		if !(length > 1e-12) || math.IsInf(length, 0) {
			return false
		}
		normals[i] = [3]float32{float32(x / length), float32(y / length), float32(z / length)}
	}
	return true
}

func isCanceled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
