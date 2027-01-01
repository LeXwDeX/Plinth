// Package sourcemodel reads what an Adapter needs to know about the 3D source
// of a step before it submits anything: which stored file is the Provider's own
// result, and how many triangles it has. It only reads bytes the platform owns.
package sourcemodel

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// GLBMediaType is the one stored format Measure can count.
const GLBMediaType = "model/gltf-binary"

// ErrUnreadable marks a stored file the asset store could not open.
var ErrUnreadable = errors.New("stored source model unreadable")

// Result is a stored copy of what an upstream job produced.
type Result struct {
	generation.Asset
	// Converted marks a copy the platform had the Provider export from the job's
	// result because the result itself is not stored. The export keeps the mesh
	// and writes the textures again in the format and size the request chose, so
	// its triangles are the result's and its size is not.
	Converted bool
}

// UpstreamResults lists the stored copies of the result the source Task's own
// upstream job produced: the file the Provider reads when a step names that job.
// A Task whose main model is a converted copy keeps the job's result in the
// original_model role (#305). A multi-format generation keeps no copy of it: its
// model slot is the file of its GLB export (#293), which is the nearest stored
// evidence and is marked. Any other Task's model files are the result itself.
// The remaining conversions (converted_model) never count.
func UpstreamResults(source generation.TaskDependency) []Result {
	var originals, models []Result
	exports := map[string]bool{}
	for _, asset := range source.Assets {
		if asset.Role == "converted_model" && asset.StorageKey != "" {
			exports[asset.StorageKey] = true
		}
	}
	for _, asset := range source.Assets {
		if asset.StorageKey == "" || asset.Size <= 0 {
			continue
		}
		switch asset.Role {
		case "original_model":
			originals = append(originals, Result{Asset: asset})
		case "model":
			models = append(models, Result{Asset: asset, Converted: exports[asset.StorageKey]})
		}
	}
	if len(originals) > 0 {
		return originals
	}
	return models
}

// StoredInput is a source Task's file as the input resolver opens it.
func StoredInput(owner generation.OwnerID, asset generation.Asset) generation.InputAsset {
	return generation.InputAsset{
		ID: asset.ID, OwnerID: owner, StorageKey: asset.StorageKey,
		AssetType: "model", MediaType: asset.MediaType, Size: asset.Size,
		SHA256: asset.SHA256, Role: asset.Role, Variant: asset.Variant,
	}
}

// Measure returns the measured profile of one stored GLB. known is false when
// the bytes cannot be measured. An error is the canceled context, or wraps
// ErrUnreadable when the store cannot open the file. The whole file is held in
// memory, so a large one waits for a validation slot before it is read (#952).
func Measure(ctx context.Context, store generation.InputAssetResolver, asset generation.InputAsset, policy modelinput.Policy) (profile modelinput.Profile, known bool, err error) {
	if err := ctx.Err(); err != nil {
		return modelinput.Profile{}, false, err
	}
	ctx, release, err := modelinput.EnterGate(ctx, asset.Size)
	if err != nil {
		return modelinput.Profile{}, false, context.Canceled
	}
	defer release()
	reader, err := store.Open(ctx, asset)
	if err != nil || reader == nil {
		return modelinput.Profile{}, false, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	raw, readErr := io.ReadAll(io.LimitReader(contextReader{ctx, reader}, asset.Size+1))
	_ = reader.Close()
	if err := ctx.Err(); err != nil {
		return modelinput.Profile{}, false, err
	}
	digest := sha256.Sum256(raw)
	if readErr != nil || int64(len(raw)) != asset.Size || (asset.SHA256 != "" && !strings.EqualFold(hex.EncodeToString(digest[:]), asset.SHA256)) {
		return modelinput.Profile{}, false, nil
	}
	profile, err = modelinput.ValidateGLBBytes(ctx, raw, policy)
	if err != nil {
		var validation *modelinput.Error
		if errors.As(err, &validation) && validation.Kind == modelinput.Canceled {
			return modelinput.Profile{}, false, context.Canceled
		}
		return modelinput.Profile{}, false, nil
	}
	return profile, true, nil
}

// maxGLBJSONBytes bounds the JSON chunk ImageBytes reads.
const maxGLBJSONBytes = 32 << 20

// ImageBytes sums the pictures a stored GLB embeds, from its JSON chunk alone.
// known is false when that chunk cannot be read; an error is the canceled context.
func ImageBytes(ctx context.Context, store generation.InputAssetResolver, asset generation.InputAsset) (total int64, known bool, err error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	reader, err := store.Open(ctx, asset)
	if err != nil || reader == nil {
		return 0, false, ctx.Err()
	}
	defer reader.Close()
	header := make([]byte, 20)
	if _, err := io.ReadFull(contextReader{ctx, reader}, header); err != nil || string(header[:4]) != "glTF" || string(header[16:20]) != "JSON" {
		return 0, false, ctx.Err()
	}
	length := int64(binary.LittleEndian.Uint32(header[12:16]))
	if length > maxGLBJSONBytes {
		return 0, false, nil
	}
	var document struct {
		Images []struct {
			BufferView *int `json:"bufferView"`
		} `json:"images"`
		BufferViews []struct {
			ByteLength int64 `json:"byteLength"`
		} `json:"bufferViews"`
	}
	raw, err := io.ReadAll(io.LimitReader(contextReader{ctx, reader}, length))
	if err != nil || int64(len(raw)) != length || json.Unmarshal(raw, &document) != nil {
		return 0, false, ctx.Err()
	}
	counted := map[int]bool{}
	for _, image := range document.Images {
		if image.BufferView == nil || counted[*image.BufferView] {
			continue
		}
		view := *image.BufferView
		if view < 0 || view >= len(document.BufferViews) || document.BufferViews[view].ByteLength < 0 {
			return 0, false, nil
		}
		counted[view] = true
		total += document.BufferViews[view].ByteLength
	}
	return total, true, nil
}

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}
