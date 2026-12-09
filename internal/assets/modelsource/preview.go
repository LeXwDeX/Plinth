package modelsource

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// OpenPreview returns a private, validated copy of an owned GLB for a preview
// response. It intentionally resolves only native uploads; Task projections
// are not accepted as upload previews.
func (s *Service) OpenPreview(ctx context.Context, owner generation.OwnerID, id generation.AssetID) (result generation.InputAsset, preview io.ReadCloser, retErr error) {
	asset, body, err := s.native.OpenOwnedUpload(ctx, owner, id)
	if err != nil {
		if body != nil {
			_ = body.Close()
		}
		if schema.IsCode(err, generation.ErrNotFound) || schema.IsCode(err, generation.ErrForbidden) || errors.Is(err, generation.RepositoryNotFound) {
			err = domain(generation.ErrNotFound, err)
		}
		return generation.InputAsset{}, nil, err
	}
	if body == nil {
		return generation.InputAsset{}, nil, domain(generation.ErrUnavailable, nil)
	}

	// Close on every path after a successful open. A close failure is also a
	// failed preview: the backing store's integrity/cleanup state is uncertain.
	defer func() {
		if closeErr := body.Close(); closeErr != nil {
			result = generation.InputAsset{}
			preview = nil
			retErr = domain(generation.ErrUnavailable, closeErr)
		}
	}()
	if owner == "" || asset.OwnerID != owner || id == "" || asset.ID != id {
		return generation.InputAsset{}, nil, domain(generation.ErrNotFound, nil)
	}
	if asset.AssetType == schema.ImportSourceAssetType {
		// A raw import upload is not a validated GLB; it has no GLB preview (#949).
		return generation.InputAsset{}, nil, domain(generation.ErrNotFound, nil)
	}
	if !validPreviewMetadata(asset) {
		return generation.InputAsset{}, nil, domain(generation.ErrConflict, nil)
	}
	if asset.Size > s.policy.Limits.MaxBytes {
		return generation.InputAsset{}, nil, domain(generation.ErrModelInputLimit, nil)
	}

	// A large file waits for a validation slot before it is read, so queued
	// previews hold no file bytes (#952). Waiting never refuses: it ends only
	// when the request's own context does.
	ctx, release, gateErr := modelinput.EnterGate(ctx, asset.Size)
	if gateErr != nil {
		return generation.InputAsset{}, nil, domain(generation.ErrUnavailable, gateErr)
	}
	defer release()

	raw, readErr := io.ReadAll(io.LimitReader(contextReader{ctx: ctx, reader: body}, s.policy.Limits.MaxBytes+1))
	if readErr != nil {
		return generation.InputAsset{}, nil, domain(generation.ErrUnavailable, readErr)
	}
	if ctx.Err() != nil {
		return generation.InputAsset{}, nil, domain(generation.ErrUnavailable, ctx.Err())
	}
	if int64(len(raw)) > s.policy.Limits.MaxBytes {
		return generation.InputAsset{}, nil, domain(generation.ErrModelInputLimit, nil)
	}
	// A content hash already judged valid under this policy is not parsed again:
	// the bytes just read are hashed and must still equal the stored identity,
	// so a cached verdict never vouches for bytes it did not see.
	key := strings.ToLower(asset.SHA256)
	if s.verified.has(key) {
		digest := sha256.Sum256(raw)
		if hex.EncodeToString(digest[:]) != key || int64(len(raw)) != asset.Size {
			return generation.InputAsset{}, nil, domain(generation.ErrConflict, nil)
		}
	} else {
		profile, err := s.validate(ctx, raw, s.policy)
		if err != nil {
			return generation.InputAsset{}, nil, validationError(err)
		}
		if !strings.EqualFold(profile.SHA256, asset.SHA256) || profile.Size != asset.Size {
			return generation.InputAsset{}, nil, domain(generation.ErrConflict, nil)
		}
		s.verified.add(key)
	}
	if ctx.Err() != nil {
		return generation.InputAsset{}, nil, domain(generation.ErrUnavailable, ctx.Err())
	}

	return asset, io.NopCloser(bytes.NewReader(raw)), nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func validPreviewMetadata(asset generation.InputAsset) bool {
	if asset.Size <= 0 || len(asset.SHA256) != 64 {
		return false
	}
	_, err := hex.DecodeString(asset.SHA256)
	return err == nil
}

// verifiedPreviewCapacity bounds how many validated content hashes the preview
// route remembers (#952). Entries are 64-character digests only, never bytes,
// so the set costs a few kilobytes; the oldest verdict is dropped first.
const verifiedPreviewCapacity = 64

// verifiedPreviews remembers content hashes that passed whole-file validation
// under this Service's policy. Validity is a pure function of the bytes and
// the policy, so the verdict is shared across owners; only successes are kept.
type verifiedPreviews struct {
	mu    sync.Mutex
	seen  map[string]struct{}
	order []string
}

func (v *verifiedPreviews) has(key string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.seen[key]
	return ok
}

func (v *verifiedPreviews) add(key string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.seen[key]; ok {
		return
	}
	if v.seen == nil {
		v.seen = map[string]struct{}{}
	}
	if len(v.order) >= verifiedPreviewCapacity {
		delete(v.seen, v.order[0])
		v.order = v.order[1:]
	}
	v.seen[key] = struct{}{}
	v.order = append(v.order, key)
}

func (v *verifiedPreviews) len() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.seen)
}
