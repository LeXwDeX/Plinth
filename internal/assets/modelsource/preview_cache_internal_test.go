package modelsource

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

type cacheNative struct {
	asset generation.InputAsset
	raw   []byte
}

func (n *cacheNative) Resolve(context.Context, generation.OwnerID, generation.Offering, json.RawMessage) (map[string][]generation.InputAsset, error) {
	return nil, nil
}
func (n *cacheNative) Open(context.Context, generation.InputAsset) (io.ReadCloser, error) {
	return nil, errors.New("unexpected open")
}
func (n *cacheNative) OpenOwnedUpload(context.Context, generation.OwnerID, generation.AssetID) (generation.InputAsset, io.ReadCloser, error) {
	return n.asset, io.NopCloser(bytes.NewReader(n.raw)), nil
}

func cachePolicy() modelinput.Policy {
	return modelinput.Policy{ProfileID: modelinput.ProfileID, Revision: modelinput.ProfileRevision, Limits: modelinput.Limits{MaxBytes: 10 << 20, MaxJSONBytes: 2 << 20, MaxDepth: 64, MaxElements: 250000, MaxVertices: 500000, MaxTriangles: 500000, MaxNodes: 10000, MaxWork: 64 << 20, MaxImagePixels: 16777216, MaxTotalImagePixels: 33554432}}
}

func assetFor(raw []byte) generation.InputAsset {
	digest := sha256.Sum256(raw)
	return generation.InputAsset{ID: "upload-a", OwnerID: "owner-a", Size: int64(len(raw)), SHA256: hex.EncodeToString(digest[:])}
}

func countingService(t *testing.T, native *cacheNative) (*Service, *int) {
	t.Helper()
	service, err := New(native, cachePolicy())
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	service.validate = func(ctx context.Context, raw []byte, policy modelinput.Policy) (modelinput.Profile, error) {
		calls++
		return modelinput.ValidateGLBBytes(ctx, raw, policy)
	}
	return service, &calls
}

func TestOpenPreviewValidatesTheSameContentOnce(t *testing.T) {
	raw := modelinputtest.Triangle(modelinputtest.Options{})
	service, calls := countingService(t, &cacheNative{asset: assetFor(raw), raw: raw})
	for i := 0; i < 3; i++ {
		_, preview, err := service.OpenPreview(context.Background(), "owner-a", "upload-a")
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(preview)
		preview.Close()
		if !bytes.Equal(got, raw) {
			t.Fatal("preview bytes changed")
		}
	}
	if *calls != 1 {
		t.Fatalf("whole-file validation ran %d times for one content hash, want 1", *calls)
	}
}

func TestOpenPreviewCachedVerdictNeverTrustsClaimedHashOverActualBytes(t *testing.T) {
	good := modelinputtest.Triangle(modelinputtest.Options{})
	native := &cacheNative{asset: assetFor(good), raw: good}
	service, calls := countingService(t, native)
	if _, preview, err := service.OpenPreview(context.Background(), "owner-a", "upload-a"); err != nil {
		t.Fatal(err)
	} else {
		preview.Close()
	}
	// The store now serves different (still valid) bytes under the same claimed hash.
	other := modelinputtest.Triangle(modelinputtest.Options{Indexed: true})
	native.raw = other
	native.asset.Size = int64(len(other))
	_, preview, err := service.OpenPreview(context.Background(), "owner-a", "upload-a")
	if preview != nil {
		preview.Close()
	}
	if !generation.IsCode(err, generation.ErrConflict) {
		t.Fatalf("bytes that do not hash to the cached identity must conflict, got %v", err)
	}
	if *calls != 1 {
		t.Fatalf("validation calls = %d", *calls)
	}
}

func TestOpenPreviewDoesNotCacheARefusal(t *testing.T) {
	bad := modelinputtest.Triangle(modelinputtest.Options{})
	bad = append([]byte(nil), bad...)
	copy(bad[0:4], "XXXX")
	service, calls := countingService(t, &cacheNative{asset: assetFor(bad), raw: bad})
	for i := 0; i < 2; i++ {
		_, preview, err := service.OpenPreview(context.Background(), "owner-a", "upload-a")
		if preview != nil {
			preview.Close()
		}
		if !generation.IsCode(err, generation.ErrInvalidModelInput) {
			t.Fatalf("round %d: %v", i, err)
		}
	}
	if *calls != 2 {
		t.Fatalf("a refused file must be judged again, validation ran %d times", *calls)
	}
}

func TestVerifiedPreviewSetIsBounded(t *testing.T) {
	var set verifiedPreviews
	for i := 0; i < verifiedPreviewCapacity+10; i++ {
		set.add(string(rune('a'+i%26)) + string(rune('A'+i/26)))
	}
	if n := set.len(); n != verifiedPreviewCapacity {
		t.Fatalf("set holds %d entries, want the capacity %d", n, verifiedPreviewCapacity)
	}
	if set.has("aA") {
		t.Fatal("the oldest entry must be evicted first")
	}
	if !set.has(string(rune('a'+(verifiedPreviewCapacity+9)%26)) + string(rune('A'+(verifiedPreviewCapacity+9)/26))) {
		t.Fatal("the newest entry must be kept")
	}
}
