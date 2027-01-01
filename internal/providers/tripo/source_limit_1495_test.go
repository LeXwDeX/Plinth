package tripo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// storedModels serves the stored files of a source by storage key.
type storedModels map[string][]byte

func (s storedModels) Resolve(context.Context, generation.OwnerID, generation.Offering, json.RawMessage) (map[string][]generation.InputAsset, error) {
	return nil, errors.New("not used")
}
func (s storedModels) Open(_ context.Context, asset generation.InputAsset) (io.ReadCloser, error) {
	data, found := s[asset.StorageKey]
	if !found {
		return nil, errors.New("no such file")
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func storedGLB(role, key string, data []byte) generation.Asset {
	sum := sha256.Sum256(data)
	return generation.Asset{ID: generation.AssetID(role + key), Role: role, StorageKey: key, MediaType: "model/gltf-binary", Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
}

func sizedGLB(t *testing.T, triangles int, edges ...int) []byte {
	t.Helper()
	file, err := fakeupstream.SizedModelFile(triangles, edges...)
	if err != nil {
		t.Fatal(err)
	}
	return file.Data
}

func validateLimited(store generation.InputAssetResolver, request generation.StartRequest, limit generation.SourceModelLimit, assets ...generation.Asset) error {
	source := request.TaskDependencies["source_task"]
	source.Assets = assets
	if source.Input == nil {
		source.Input = json.RawMessage(`{"prompt":"a robot"}`)
	}
	request.Offering.SourceModelLimit = &limit
	return (&Adapter{inputAssets: store}).ValidateInput(context.Background(), generation.InputValidationRequest{OwnerID: request.OwnerID,
		Offering: request.Offering, Input: request.Input, TaskDependencies: map[string]generation.TaskDependency{"source_task": source}})
}

// #1495: the source of every limited step is judged before submission, and only what the
// platform knows refuses it.
func TestTripoSourceLimits1495(t *testing.T) {
	rig := shippedRigging(t, "tripo/processing/rigging-v3", nil)
	declared := *rig.Offering.SourceModelLimit
	if declared.MaxBytes != 150_000_000 || declared.MaxTriangles != 100_000 {
		t.Fatalf("limit = %+v", declared)
	}
	at, over := sizedGLB(t, 100_000), sizedGLB(t, 100_002)
	small := sizedGLB(t, 72)
	textured := sizedGLB(t, 72, 1024)
	sized := func(asset generation.Asset, size int64) generation.Asset { asset.Size = size; return asset }
	bytesOnly := func(limit int) generation.SourceModelLimit {
		return generation.SourceModelLimit{MaxBytes: int64(limit)}
	}
	store := storedModels{"at": at, "over": over, "small": small, "textured": textured, "broken": []byte("not a model, but stored all the same")}
	fbx := generation.Asset{ID: "fbx", Role: "model", StorageKey: "fbx", MediaType: "model/fbx", Size: 200_000_000}
	for _, test := range []struct {
		name    string
		limit   generation.SourceModelLimit
		assets  []generation.Asset
		refused string
	}{
		{"exactly the faces", declared, []generation.Asset{storedGLB("model", "at", at)}, ""},
		{"faces over", declared, []generation.Asset{storedGLB("model", "over", over)}, "100002"},
		{"exactly the bytes", declared, []generation.Asset{sized(storedGLB("model", "gone", small), 150_000_000)}, ""},
		{"one byte over", declared, []generation.Asset{sized(storedGLB("model", "gone", small), 150_000_001)}, "150"},
		{"an FBX result counts by size", declared, []generation.Asset{fbx}, "200"},
		{"faces unreadable", declared, []generation.Asset{storedGLB("model", "broken", store["broken"])}, ""},
		{"file gone", declared, []generation.Asset{storedGLB("model", "gone", over)}, ""},
		{"nothing stored", declared, nil, ""},
		// A converted main model beside the kept original: only the original counts.
		{"small original, large converted copy", declared, []generation.Asset{storedGLB("model", "over", over), storedGLB("original_model", "small", small)}, ""},
		{"large original, small converted copy", declared, []generation.Asset{storedGLB("model", "small", small), storedGLB("original_model", "over", over)}, "100002"},
		{"another format is no evidence", declared, []generation.Asset{storedGLB("model", "small", small), sized(storedGLB("converted_model", "over", over), 300_000_000)}, ""},
		// The export of a multi-format generation: its triangles count, its textures do not.
		{"export faces over", declared, []generation.Asset{storedGLB("model", "over", over), storedGLB("converted_model", "over", over)}, "100002"},
		{"export over by its textures only", bytesOnly(len(textured) - 100), []generation.Asset{storedGLB("model", "textured", textured), storedGLB("converted_model", "textured", textured)}, ""},
		{"export over by its mesh", bytesOnly(1000), []generation.Asset{storedGLB("model", "textured", textured), storedGLB("converted_model", "textured", textured)}, "没有扣积分"},
		{"export unreadable", declared, []generation.Asset{sized(storedGLB("model", "gone", small), 200_000_000), storedGLB("converted_model", "gone", small)}, ""},
		{"undeclared", generation.SourceModelLimit{}, []generation.Asset{storedGLB("model", "over", over)}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateLimited(store, rig, test.limit, test.assets...)
			if test.refused == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			refusal := generation.UserFacingError(err)
			if refusal == nil || refusal.Code != generation.ErrInvalidInput || !errors.Is(err, generation.ErrSourceOverLimit) {
				t.Fatalf("error = %v", err)
			}
			if !strings.Contains(refusal.Detail, test.refused) || !strings.Contains(refusal.Detail, "没有提交") {
				t.Fatalf("detail = %q", refusal.Detail)
			}
		})
	}
	if err := validateLimited(nil, rig, declared, storedGLB("model", "over", over)); err != nil {
		t.Fatalf("without a store nothing can be counted: %v", err)
	}
}

// A quad is one face of Tripo's limit and two triangles of the stored GLB: such a source may
// have twice the triangles, and one that cannot be told from it is left to Tripo.
func TestTripoCountsAQuadSourceAsFaces1495(t *testing.T) {
	// The largest fixture is under 200,000 triangles, so the limit is scaled.
	store := storedModels{"model": sizedGLB(t, 120_000)}
	for _, test := range []struct {
		name, input, refused string
		limit                int64
	}{
		{"exactly the limit", `{"quad":true}`, "", 60_000},
		{"more quads", `{"quad":true}`, "119998", 59_999},
		{"triangles", `{"quad":false}`, "60000", 60_000},
		{"no such parameter", `{"prompt":"a robot"}`, "60000", 60_000},
		{"null", `{"quad":null}`, "60000", 60_000},
		{"not a boolean", `{"quad":"yes"}`, "", 60_000},
		{"input unreadable", `[`, "", 60_000},
		{"input empty", `null`, "", 60_000},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, id := range []string{"tripo/processing/rigging", "tripo/processing/rigging-v3"} {
				rig := shippedRigging(t, id, nil)
				source := rig.TaskDependencies["source_task"]
				source.Input = json.RawMessage(test.input)
				rig.TaskDependencies["source_task"] = source
				limit := *rig.Offering.SourceModelLimit
				limit.MaxTriangles = test.limit
				err := validateLimited(store, rig, limit, storedGLB("model", "model", store["model"]))
				if test.refused == "" {
					if err != nil {
						t.Fatalf("%s refused: %v", id, err)
					}
					continue
				}
				if refusal := generation.UserFacingError(err); refusal == nil || !strings.Contains(refusal.Detail, "最多 "+test.refused+" ") {
					t.Fatalf("%s: %v", id, err)
				}
			}
		})
	}
}

// The rig refusal names the count, the limit, the free refusal and the way on, in both languages.
func TestTripoRigFaceRefusalText1495(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(product.Application())
	if err != nil {
		t.Fatal(err)
	}
	over := sizedGLB(t, 100_002)
	for _, id := range []string{"tripo/processing/rigging", "tripo/processing/rigging-v3"} {
		rig := shippedRigging(t, id, nil)
		refusal := generation.UserFacingError(validateLimited(storedModels{"over": over}, rig, *rig.Offering.SourceModelLimit, storedGLB("model", "over", over)))
		if refusal == nil {
			t.Fatal("not refused")
		}
		for _, want := range []string{"100002", "100000", "没有扣积分", "减面后的结果接不上", "Meshy 绑骨", "38 万", "重新生成"} {
			if !strings.Contains(refusal.Detail, want) {
				t.Errorf("%q lacks %q", refusal.Detail, want)
			}
		}
		english := refusal.LocalizedDetail(func(text string) string { return texts.Text("en", text) })
		for _, want := range []string{"100002", "100000", "no credits were spent", "Meshy rigging", "380,000"} {
			if !strings.Contains(english, want) {
				t.Errorf("%q lacks %q", english, want)
			}
		}
	}
}

// A snapshot frozen with the new fields has the digest v1.10.4 computes for it, which knows
// only the two old ones of the limit and not the mask text every Offering carries (#1483), so a
// paid job in progress survives a rollback.
func TestSourceLimitKeepsTheRollbackDigest1495(t *testing.T) {
	offering := shippedOffering(t, "tripo/processing/rigging-v3")
	if offering.ExecutionMessages.InputMaskedPictureShape == "" {
		t.Fatal("the shipped Offering no longer carries the mask text")
	}
	with := nativeOfferingDigest(offering)
	offering.ExecutionMessages.InputMaskedPictureShape = ""
	offering.SourceModelLimit = &generation.SourceModelLimit{MaxTriangles: 100_000, CountBasis: "triangles"}
	offering.ExecutionMessages.InputSourceModelTooLarge, offering.ExecutionMessages.InputSourceFaceLimitAlternative = "", ""
	if old := nativeOfferingDigest(offering); with != old {
		t.Fatal("the digest depends on the new fields")
	}
}
