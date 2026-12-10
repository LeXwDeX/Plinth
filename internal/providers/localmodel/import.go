package localmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"runtime/debug"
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

// importRefusal is a refusal of the person's file as a domain error: the HTTP
// layer words it from the Schema in the reader's language.
func importRefusal(reason string) error {
	return (&modelimport.Refusal{Reason: reason}).DomainError("local_model_import")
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
		return generation.InputAsset{}, modelimport.Format{}, importRefusal("unsupported_format")
	}
	extension := strings.ToLower(filepath.Ext(asset.OriginalFilename))
	format, known := modelimport.ByExtension(extension)
	if !known || !contains(c.source.Extensions, format.Extension) {
		return generation.InputAsset{}, modelimport.Format{}, importRefusal("unsupported_format")
	}
	if asset.MediaType != format.MediaType || !contains(c.source.MediaTypes, asset.MediaType) {
		return generation.InputAsset{}, modelimport.Format{}, sourceError()
	}
	if asset.Size > c.source.MaxBytes {
		return generation.InputAsset{}, modelimport.Format{}, importRefusal("limit_size")
	}
	// The converted model must fit the upload profile, so a file over it is
	// refused here with its reason before anything is read.
	if asset.Size > c.policy.Limits.MaxBytes {
		return generation.InputAsset{}, modelimport.Format{}, importRefusal("limit_size")
	}
	return asset, format, nil
}

// convertGuarded runs the converter and turns a panic into the "corrupt"
// refusal of this file (#1103). The converters read a person's bytes, so a
// shape one of them did not foresee must end the Task here, at once and not
// retryable. Left to the scheduler's recover the step would be taken again at
// every lease expiry: this Offering is idempotent, so the same file would be
// converted over and over and the Task would stay RUNNING. The panic is a
// converter defect, not something the person did: it is logged with its stack
// and the Task ID, because the Task's failure keeps only the Schema reason.
func convertGuarded(ctx context.Context, task generation.TaskID, format modelimport.Format, raw []byte, policy modelinput.Policy, budget modelimport.Budget) (result modelimport.Result, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			// A runtime error's text is the Go runtime's own (bounds, nil, sizes);
			// any other panic value may carry the file's bytes, so only its type
			// is recorded: logs never hold upload content.
			summary := fmt.Sprintf("%T", recovered)
			if runtimeErr, ok := recovered.(runtime.Error); ok {
				summary = runtimeErr.Error()
			}
			slog.Error("本地模型导入转换器 panic，按 corrupt 拒绝",
				"task_id", string(task), "format", format.ID, "panic", summary, "stack", string(debug.Stack()))
			result = modelimport.Result{}
			err = &modelimport.Refusal{Reason: "corrupt", Cause: fmt.Errorf("converter panic: %s", summary)}
		}
	}()
	return format.Convert(ctx, raw, policy, budget)
}

// importFailure keeps the concrete reason of a refused import in the Task's
// public failure: the Schema message key and its one argument, never prose
// built here. Retrying the same bytes cannot change the verdict; only a local
// outage (the "unavailable" reason) is retryable.
func importFailure(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var domain *generation.Error
	if errors.As(err, &domain) && domain.Operation != "local_model_import" {
		return providerError(err)
	}
	refusal := modelimport.RefusalOf(err)
	if refusal.Class() == modelimport.ClassUnavailable {
		return providerError(&generation.Error{Code: generation.ErrUnavailable, Operation: "local_model_import", Detail: refusal.Diagnostic(), Cause: err})
	}
	return &generation.ProviderError{Failure: &generation.Failure{
		Class: generation.FailureInvalidInput, Retryable: false, SafeDetail: refusal.Diagnostic(),
		Reason: refusal.ReasonKey(), ReasonArg: refusal.Arg,
	}, Cause: refusal.DomainError("local_model_import")}
}

func (a *Adapter) startImport(ctx context.Context, request generation.StartRequest, validation generation.InputValidationRequest, c contract) (generation.Observation, error) {
	asset, format, err := importAsset(validation, c)
	if err != nil {
		return generation.Observation{}, importFailure(err)
	}
	// Reading and converting hold the whole source in memory: take one of the
	// Offering's declared conversion slots first.
	release, err := a.acquire(ctx, c, request.Offering)
	if err != nil {
		return generation.Observation{}, providerError(err)
	}
	defer release()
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
	converted, err := convertGuarded(ctx, request.TaskID, format, raw, c.policy, modelimport.Budget{
		MaxWork: c.options.MaxWork, MaxTextLine: c.options.MaxTextLineBytes, MaxFaceVertices: c.options.MaxFaceVertices,
		MaxPLYHeaderItems: c.options.MaxPLYHeaderItems, MaxSkinSets: c.options.MaxSkinSets, MaxFBXMemoryPages: c.options.MaxFBXMemoryPages,
	})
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
