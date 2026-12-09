package localmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assets/modelimport"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// The import direction (#949) makes a person's own upload the result of a free
// local Task. Its source is the owner's native upload of asset type
// import-source: never a Task output (no Role, no TaskID), and never a GLB
// that was validated on upload. The bytes are read and converted only in Start;
// ValidateInput stays a cheap identity check so a prepare or submit never reads
// a large file (a 100 MiB source would otherwise be read three times).

func importError(code generation.ErrorCode, detail string, cause error) error {
	return &generation.Error{Code: code, Operation: "local_model_import", Detail: detail, UserFacing: true, Cause: cause}
}

// importAsset checks the frozen identity of the one upload without reading it.
func importAsset(request generation.InputValidationRequest, c contract) (generation.InputAsset, modelimport.Format, error) {
	if request.OwnerID == "" {
		return generation.InputAsset{}, modelimport.Format{}, sourceError()
	}
	id, err := sourceID(c, request.Input)
	if err != nil {
		return generation.InputAsset{}, modelimport.Format{}, err
	}
	assets := request.InputAssets[c.source.Name]
	if len(assets) != 1 || len(request.InputAssets) != 1 || len(request.TaskDependencies) != 0 {
		return generation.InputAsset{}, modelimport.Format{}, sourceError()
	}
	asset := assets[0]
	if string(asset.ID) != id || asset.OwnerID != request.OwnerID || asset.StorageKey == "" || asset.Size <= 0 || !validDigest(asset.SHA256) {
		return generation.InputAsset{}, modelimport.Format{}, sourceError()
	}
	// Only the person's own import-source upload qualifies. A Task output
	// carries Role and TaskID; an upload for any other purpose carries another
	// asset type. Neither may be re-imported through this Offering.
	if asset.AssetType != schema.ImportSourceAssetType || asset.Role != "" || asset.TaskID != "" || asset.Variant != "" {
		return generation.InputAsset{}, modelimport.Format{}, importError(generation.ErrUnsupportedModelInput, "导入只接受本人以导入用途上传的模型文件", nil)
	}
	extension := strings.ToLower(filepath.Ext(asset.OriginalFilename))
	format, known := modelimport.ByExtension(extension)
	if !known || !contains(c.source.Extensions, format.Extension) {
		return generation.InputAsset{}, modelimport.Format{}, importError(generation.ErrUnsupportedModelInput, "暂不支持导入这种格式的文件", nil)
	}
	if asset.MediaType != format.MediaType || !contains(c.source.MediaTypes, asset.MediaType) {
		return generation.InputAsset{}, modelimport.Format{}, sourceError()
	}
	if asset.Size > c.source.MaxBytes {
		return generation.InputAsset{}, modelimport.Format{}, importError(generation.ErrModelInputLimit, "无法导入：文件超过当前的导入大小上限。本次没有生成模型，请换一个更小的文件。", nil)
	}
	// The converted model must fit the upload profile, so a file over it is
	// refused here with its reason before anything is read.
	if asset.Size > c.policy.Limits.MaxBytes {
		return generation.InputAsset{}, modelimport.Format{}, importError(generation.ErrModelInputLimit, modelimport.Explain(&modelinput.Error{Kind: modelinput.Limit, Reason: "byte_limit"}), nil)
	}
	return asset, format, nil
}

// importFailure keeps the concrete reason of a refused import in the Task's
// public failure text. Retrying the same bytes cannot change the verdict.
func importFailure(err error) error {
	var domain *generation.Error
	if errors.As(err, &domain) && domain.Operation == "local_model_import" && domain.Detail != "" {
		return &generation.ProviderError{Failure: &generation.Failure{Class: generation.FailureInvalidInput, Retryable: false, SafeDetail: domain.Detail}, Cause: err}
	}
	var input *modelinput.Error
	var signature *modelimport.SignatureError
	if errors.As(err, &input) || errors.As(err, &signature) {
		code := generation.ErrInvalidModelInput
		if input != nil {
			switch input.Kind {
			case modelinput.Unsupported:
				code = generation.ErrUnsupportedModelInput
			case modelinput.Limit:
				code = generation.ErrModelInputLimit
			case modelinput.InvalidPolicy, modelinput.IO:
				return providerError(&generation.Error{Code: generation.ErrUnavailable, Operation: "local_model_import", Detail: "本地导入暂时不可用", Cause: err})
			case modelinput.Canceled:
				return context.Canceled
			}
		}
		detail := importError(code, modelimport.Explain(err), err)
		return &generation.ProviderError{Failure: &generation.Failure{Class: generation.FailureInvalidInput, Retryable: false, SafeDetail: detail.(*generation.Error).Detail}, Cause: detail}
	}
	return providerError(err)
}

func (a *Adapter) startImport(ctx context.Context, request generation.StartRequest, validation generation.InputValidationRequest, c contract) (generation.Observation, error) {
	asset, format, err := importAsset(validation, c)
	if err != nil {
		return generation.Observation{}, importFailure(err)
	}
	reader, err := a.inputs.Open(ctx, asset)
	if err != nil {
		return generation.Observation{}, providerError(err)
	}
	raw, err := checkedRead(ctx, reader, asset.Size, c.source.MaxBytes, asset.SHA256)
	if err != nil {
		return generation.Observation{}, providerError(err)
	}
	// The signature is checked again on the stored bytes: the upload-time check
	// is a convenience, this one is the contract.
	head := raw
	if len(head) > modelimport.HeadBytes {
		head = head[:modelimport.HeadBytes]
	}
	if err := format.Sniff(head, int64(len(raw))); err != nil {
		return generation.Observation{}, importFailure(err)
	}
	converted, err := format.Convert(ctx, raw, c.policy)
	if err != nil {
		return generation.Observation{}, importFailure(err)
	}
	assetID, err := randomAssetID()
	if err != nil {
		return generation.Observation{}, providerError(err)
	}
	stored, putErr := a.assets.Put(ctx, generation.AssetWrite{
		AssetID: assetID, OwnerID: request.OwnerID, TaskID: request.TaskID, AttemptID: request.AttemptID,
		Role: c.output.Role, Variant: c.output.Variant, Ordinal: 1, MediaType: c.targetMIME,
		MaxBytes: c.output.MaxBytes, DeliveryProfile: c.output.DeliveryProfile, Body: bytes.NewReader(converted.Body),
	})
	if putErr != nil {
		// The store refused the bytes (its isolation check): report the integrity
		// failure and its allowlisted cause, as the package route does.
		if failure, rejected := generation.AssetStoreRejection(putErr, c.output.Role, c.output.Variant); rejected {
			return generation.Observation{}, &generation.ProviderError{Failure: failure, Cause: putErr}
		}
		return generation.Observation{}, providerError(putErr)
	}
	if stored.ID != assetID || stored.TaskID != request.TaskID || stored.AttemptID != request.AttemptID || stored.Role != c.output.Role ||
		stored.MediaType != c.targetMIME || stored.Size != int64(len(converted.Body)) || !validDigest(stored.SHA256) || stored.StorageKey == "" {
		return generation.Observation{}, providerError(sourceError())
	}
	metadata, _ := json.Marshal(struct {
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	}{stored.SHA256, stored.Size})
	claimed := stored
	claim := generation.ArtifactClaim{ID: string(request.AttemptID) + ":model:" + c.output.Variant, Role: c.output.Role, Variant: c.output.Variant, MediaType: c.targetMIME, StoredAsset: &claimed, Metadata: metadata}
	observation := generation.Observation{Phase: generation.UpstreamCompleted, Progress: 100, Artifacts: []generation.ArtifactClaim{claim}, DedupeKey: stored.SHA256}
	// A converter that left something out says so through the Schema's notice
	// channel (task.notice.<code>); the .glb pass-through never does.
	for _, code := range converted.Notices {
		observation.Notices = append(observation.Notices, generation.TaskNotice{Code: code})
	}
	return observation, nil
}
