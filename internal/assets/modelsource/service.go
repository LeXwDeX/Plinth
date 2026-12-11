// Package modelsource validates owned uploads at the Generation input boundary.
// Task outputs continue through the existing owner-scoped input projection.
package modelsource

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assets/modelimport"
	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

type Native interface {
	generation.InputAssetResolver
	OpenOwnedUpload(context.Context, generation.OwnerID, generation.AssetID) (generation.InputAsset, io.ReadCloser, error)
}
type Service struct {
	native Native
	policy modelinput.Policy
	// validate is the whole-file check of the preview route; tests count calls.
	validate func(context.Context, []byte, modelinput.Policy) (modelinput.Profile, error)
	// verified remembers content hashes the preview route already validated.
	verified verifiedPreviews
}

func New(native Native, policy modelinput.Policy) (*Service, error) {
	if native == nil {
		return nil, errors.New("modelsource: missing native input service")
	}
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	if !policy.Uploadable() {
		return nil, errors.New("modelsource: policy is not an upload profile")
	}
	return &Service{native: native, policy: policy, validate: modelinput.ValidateGLBBytes}, nil
}

// Inspect deliberately uses the native uploads table. LoadInputAssets may also
// project Task outputs, but those cannot become an input_asset selection.
func (s *Service) Inspect(ctx context.Context, owner generation.OwnerID, id generation.AssetID) (generation.InputAsset, modelinput.Profile, error) {
	return s.inspectOwned(ctx, owner, id, s.policy)
}

// InspectForParameter applies the immutable policy captured by a source
// parameter. Only historical declarations with neither snapshot field use the
// current policy; an incomplete or invalid snapshot never falls back.
func (s *Service) InspectForParameter(ctx context.Context, owner generation.OwnerID, id generation.AssetID, parameter generation.Parameter) (generation.InputAsset, modelinput.Profile, error) {
	policy, err := parameterPolicy(parameter, s.policy)
	if err != nil {
		return generation.InputAsset{}, modelinput.Profile{}, err
	}
	asset, profile, err := s.inspectOwned(ctx, owner, id, policy)
	if err != nil {
		return generation.InputAsset{}, modelinput.Profile{}, err
	}
	if err := ValidateRoute(parameter, profile); err != nil {
		return generation.InputAsset{}, modelinput.Profile{}, err
	}
	return asset, profile, nil
}

// parameterPolicy is the policy a source parameter judges a file under: its
// frozen snapshot, or fallback for a historical declaration with neither
// snapshot field. A parameter without an uploaded_model contract takes no
// uploaded model. InspectForParameter (selection time) and the upload
// validator (#1013) share it, so both timings apply one budget.
func parameterPolicy(parameter generation.Parameter, fallback modelinput.Policy) (modelinput.Policy, error) {
	policy, frozen, err := frozenPolicy(parameter)
	if err != nil {
		return modelinput.Policy{}, err
	}
	if parameter.UploadedModel == nil {
		return modelinput.Policy{}, domain(generation.ErrUnsupportedModelInput, nil)
	}
	if !frozen {
		return fallback, nil
	}
	return policy, nil
}

// TargetMaxBytes is the byte ceiling of a model upload made for parameter
// (#1013): the smaller of ceiling (the global profile's) and the parameter's
// frozen snapshot and own max_bytes, the same smallest-wins rule that
// ValidateRoute and the frozen policy enforce at selection time.
func TargetMaxBytes(parameter generation.Parameter, ceiling int64) (int64, error) {
	policy, err := parameterPolicy(parameter, modelinput.Policy{})
	if err != nil {
		return 0, err
	}
	for _, limit := range []int64{policy.Limits.MaxBytes, parameter.MaxBytes} {
		if limit > 0 && limit < ceiling {
			ceiling = limit
		}
	}
	return ceiling, nil
}
func (s *Service) inspectOwned(ctx context.Context, owner generation.OwnerID, id generation.AssetID, policy modelinput.Policy) (generation.InputAsset, modelinput.Profile, error) {
	asset, body, err := s.native.OpenOwnedUpload(ctx, owner, id)
	if err != nil {
		if schema.IsCode(err, generation.ErrNotFound) || schema.IsCode(err, generation.ErrForbidden) || errors.Is(err, generation.RepositoryNotFound) {
			err = domain(generation.ErrNotFound, err)
		}
		return generation.InputAsset{}, modelinput.Profile{}, err
	}
	if asset.AssetType == schema.ImportSourceAssetType {
		// A raw import upload is not a validated model: no source selection or
		// downstream parameter may take it (#949).
		_ = body.Close()
		return generation.InputAsset{}, modelinput.Profile{}, importSourceRefusal()
	}
	profile, validateErr := s.inspect(ctx, owner, id, asset, body, policy)
	closeErr := body.Close()
	if validateErr != nil {
		return generation.InputAsset{}, modelinput.Profile{}, validateErr
	}
	if closeErr != nil {
		return generation.InputAsset{}, modelinput.Profile{}, domain(generation.ErrUnavailable, closeErr)
	}
	return asset, profile, nil
}
func (s *Service) inspect(ctx context.Context, owner generation.OwnerID, id generation.AssetID, asset generation.InputAsset, body io.Reader, policy modelinput.Policy) (modelinput.Profile, error) {
	if owner == "" || asset.OwnerID != owner || id == "" || asset.ID != id {
		return modelinput.Profile{}, domain(generation.ErrNotFound, nil)
	}
	file, ok := body.(*os.File)
	if !ok {
		return modelinput.Profile{}, domain(generation.ErrUnavailable, nil)
	}
	profile, err := modelinput.ValidateGLB(ctx, file, policy)
	if err != nil {
		return modelinput.Profile{}, validationError(err)
	}
	if asset.SHA256 == "" || profile.SHA256 != asset.SHA256 || profile.Size != asset.Size {
		return modelinput.Profile{}, domain(generation.ErrConflict, nil)
	}
	return profile, nil
}

func frozenPolicy(parameter generation.Parameter) (modelinput.Policy, bool, error) {
	declared := parameter.UploadedModel
	if declared == nil || (declared.ProfileRevision == "" && declared.ProfileLimits == nil) {
		return modelinput.Policy{}, false, nil
	}
	if declared.ProfileRevision == "" || declared.ProfileLimits == nil {
		return modelinput.Policy{}, false, domain(generation.ErrInvalidInput, nil)
	}
	limits := declared.ProfileLimits
	policy := modelinput.Policy{ProfileID: declared.ProfileID, Revision: declared.ProfileRevision, Limits: modelinput.Limits{MaxBytes: limits.MaxBytes, MaxJSONBytes: limits.MaxJSONBytes, MaxDepth: limits.MaxDepth, MaxElements: limits.MaxElements, MaxVertices: limits.MaxVertices, MaxTriangles: limits.MaxTriangles, MaxNodes: limits.MaxNodes, MaxWork: limits.MaxWork, MaxImagePixels: limits.MaxImagePixels, MaxTotalImagePixels: limits.MaxTotalImagePixels}}
	if err := policy.Validate(); err != nil {
		return modelinput.Policy{}, false, domain(generation.ErrInvalidInput, err)
	}
	// A Task-output conversion profile never validates a direct upload, even
	// if a declaration were to name it.
	if !policy.Uploadable() {
		return modelinput.Policy{}, false, domain(generation.ErrUnsupportedModelInput, nil)
	}
	return policy, true, nil
}
func (s *Service) Resolve(ctx context.Context, owner generation.OwnerID, offering generation.Offering, input json.RawMessage) (map[string][]generation.InputAsset, error) {
	return s.resolve(ctx, owner, offering, input, false)
}

// ResolveAccepted is only selected by Generation for a persisted Task. An old
// frozen parameter without uploaded_model retains its original native contract;
// new admissions still go through Resolve and cannot request this exception.
func (s *Service) ResolveAccepted(ctx context.Context, task generation.Task) (map[string][]generation.InputAsset, error) {
	return s.resolve(ctx, task.OwnerID, task.Offering, task.Input, true)
}

func (s *Service) resolve(ctx context.Context, owner generation.OwnerID, offering generation.Offering, input json.RawMessage, accepted bool) (map[string][]generation.InputAsset, error) {
	policies := map[string]modelinput.Policy{}
	for _, parameter := range offering.Parameters {
		if role, source := schema.SourceParameterRole(parameter); !source || role != schema.SemanticSourceAsset {
			continue
		}
		policy, frozen, err := frozenPolicy(parameter)
		if err != nil {
			return nil, err
		}
		if !frozen {
			policy = s.policy
		}
		policies[parameter.Name] = policy
	}
	resolved, err := s.native.Resolve(ctx, owner, offering, input)
	if err != nil {
		return nil, err
	}
	for _, parameter := range offering.Parameters {
		role, source := schema.SourceParameterRole(parameter)
		if !source || role != schema.SemanticSourceAsset {
			continue
		}
		if accepted && parameter.UploadedModel == nil {
			continue
		}
		for _, candidate := range resolved[parameter.Name] {
			asset, body, openErr := s.native.OpenOwnedUpload(ctx, owner, candidate.ID)
			if openErr == nil && asset.AssetType == schema.ImportSourceAssetType {
				// Compared with "==" (not "!= model") on purpose: historical rows
				// have an empty asset type, so only the import identity itself is
				// refused (#949).
				_ = body.Close()
				return nil, importSourceRefusal()
			}
			if openErr != nil {
				// The native resolver already validated ownership, successful source Task
				// and the original Offering constraints for this historical Task output.
				if schema.IsCode(openErr, generation.ErrNotFound) || errors.Is(openErr, generation.RepositoryNotFound) {
					if parameter.UploadedModel != nil && parameter.UploadedModel.NativeOnly {
						return nil, domain(generation.ErrUnsupportedModelInput, nil)
					}
					// A parameter that declares an uploaded-model contract may
					// only take a successful Task's model output. Splat,
					// texture and converted artifacts are not model sources, so
					// they must not reach a paid provider request through a raw
					// PrepareInput or an accepted-task retry. Parameters with
					// no such contract keep their historical native behavior.
					if parameter.UploadedModel != nil && candidate.Role != "model" {
						return nil, domain(generation.ErrUnsupportedModelInput, nil)
					}
					continue
				}
				return nil, openErr
			}
			profile, validateErr := s.inspect(ctx, owner, candidate.ID, asset, body, policies[parameter.Name])
			closeErr := body.Close()
			if validateErr != nil {
				return nil, validateErr
			}
			if closeErr != nil {
				return nil, domain(generation.ErrUnavailable, closeErr)
			}
			if candidate.OwnerID != asset.OwnerID || candidate.SHA256 != asset.SHA256 || candidate.Size != asset.Size || candidate.StorageKey != asset.StorageKey {
				return nil, domain(generation.ErrConflict, nil)
			}
			if err := ValidateRoute(parameter, profile); err != nil {
				return nil, err
			}
		}
	}
	for _, parameter := range offering.Parameters {
		if parameter.ImportSource == nil {
			continue
		}
		for _, candidate := range resolved[parameter.Name] {
			if err := s.checkImportSource(ctx, owner, parameter, candidate); err != nil {
				return nil, err
			}
		}
	}
	return resolved, nil
}

// checkImportSource is the explicit branch of an import parameter (#949). It
// takes only the owner's own native upload of the import-source type, with a
// registered extension and a matching signature. It is deliberately not
// ValidateGLB: a skeleton or an animation would fail that, and the verdict on
// the model belongs to the import Task, which fails with its reason. The
// native Resolve alone cannot tell this from a Task output (media_types may be
// empty, a missing file name passes the extension check, and LoadInputAssets
// also returns the owner's Task outputs), so every condition is checked here.
func (s *Service) checkImportSource(ctx context.Context, owner generation.OwnerID, parameter generation.Parameter, candidate generation.InputAsset) error {
	if parameter.ImportSource.AssetType != schema.ImportSourceAssetType || parameter.Type != "asset" || candidate.Role != "" || candidate.TaskID != "" {
		return domain(generation.ErrUnsupportedModelInput, nil)
	}
	asset, body, err := s.native.OpenOwnedUpload(ctx, owner, candidate.ID)
	if err != nil {
		if schema.IsCode(err, generation.ErrNotFound) || schema.IsCode(err, generation.ErrForbidden) || errors.Is(err, generation.RepositoryNotFound) {
			// Not one of the owner's uploads: a Task output or someone else's file.
			return domain(generation.ErrUnsupportedModelInput, err)
		}
		return err
	}
	defer body.Close()
	if asset.ID != candidate.ID || asset.OwnerID != owner || asset.AssetType != schema.ImportSourceAssetType ||
		asset.SHA256 != candidate.SHA256 || asset.Size != candidate.Size || asset.StorageKey != candidate.StorageKey {
		return domain(generation.ErrUnsupportedModelInput, nil)
	}
	format, known := modelimport.ByExtension(strings.ToLower(filepath.Ext(asset.OriginalFilename)))
	if !known || !slices.Contains(parameter.Extensions, format.Extension) || asset.MediaType != format.MediaType || !slices.Contains(parameter.MediaTypes, asset.MediaType) {
		return domain(generation.ErrUnsupportedModelInput, nil)
	}
	if parameter.MaxBytes > 0 && asset.Size > parameter.MaxBytes {
		return domain(generation.ErrModelInputLimit, nil)
	}
	head := make([]byte, modelimport.HeadBytes)
	n, readErr := io.ReadFull(body, head)
	if readErr != nil && readErr != io.ErrUnexpectedEOF && readErr != io.EOF {
		return domain(generation.ErrUnavailable, readErr)
	}
	if sniffErr := format.Sniff(head[:n], asset.Size); sniffErr != nil {
		return modelimport.RefusalOf(sniffErr).DomainError("validate_model_input")
	}
	return nil
}
func (s *Service) Open(ctx context.Context, asset generation.InputAsset) (io.ReadCloser, error) {
	return s.native.Open(ctx, asset)
}

// ValidateRoute is shared by source readiness and execution. HasTextures is
// structural evidence only; semantic requirements such as humanoid shape stay
// explicit Offering requirements and Provider acceptance conditions.
func ValidateRoute(parameter generation.Parameter, profile modelinput.Profile) error {
	role, source := schema.SourceParameterRole(parameter)
	if !source || role != schema.SemanticSourceAsset || parameter.Type != "asset" || parameter.UploadedModel == nil || parameter.UploadedModel.ProfileID != profile.ProfileID {
		return domain(generation.ErrUnsupportedModelInput, nil)
	}
	policy, frozen, err := frozenPolicy(parameter)
	if err != nil {
		return err
	}
	if frozen && policy.Revision != profile.Revision {
		return domain(generation.ErrUnsupportedModelInput, nil)
	}
	if parameter.MaxBytes > 0 && profile.Size > parameter.MaxBytes {
		return domain(generation.ErrModelInputLimit, nil)
	}
	if parameter.UploadedModel.RequireTextures && !profile.HasTextures {
		return domain(generation.ErrUnsupportedModelInput, nil)
	}
	if parameter.UploadedModel.RequireSingleBaseColorTexture && !profile.HasSingleBaseColorTexture {
		return domain(generation.ErrUnsupportedModelInput, nil)
	}
	return nil
}

// SelectsModelUpload reports whether an upload belongs to the static-model rule:
// its asset type, its extension, or a specific model media type names the
// profile. It is the one predicate behind both the content check below and the
// upload route's choice of byte ceiling (#952), so a file the validator judges
// as a model can never be read under a picture's smaller or a larger limit
// than the profile declares. A file it selects is either a valid static GLB or
// refused.
func SelectsModelUpload(assetType string, extensions, mediaTypes []string, upload generation.InputAssetUpload) bool {
	extension := strings.ToLower(filepath.Ext(upload.OriginalFilename))
	media := strings.ToLower(strings.TrimSpace(strings.SplitN(upload.MediaType, ";", 2)[0]))
	return upload.AssetType == assetType || slices.Contains(extensions, extension) || (media != "application/octet-stream" && slices.Contains(mediaTypes, media))
}

// UploadValidator runs against the same private staging file that will enter
// CAS. Unrelated image and document uploads retain their existing path.
func UploadValidator(policy modelinput.Policy, assetType string, extensions, mediaTypes []string) func(context.Context, *os.File, generation.InputAssetUpload) error {
	extensions = slices.Clone(extensions)
	mediaTypes = slices.Clone(mediaTypes)
	uploadable := policy.Uploadable()
	return func(ctx context.Context, file *os.File, upload generation.InputAssetUpload) error {
		if !SelectsModelUpload(assetType, extensions, mediaTypes, upload) {
			return nil
		}
		extension := strings.ToLower(filepath.Ext(upload.OriginalFilename))
		if !slices.Contains(extensions, extension) || !uploadable {
			return domain(generation.ErrUnsupportedModelInput, nil)
		}
		effective := policy
		if upload.ModelTarget != nil {
			// An upload made for one Offering parameter is judged under that
			// parameter's frozen budget, exactly as its selection will be, so a
			// file that selection would refuse is never registered (#1013).
			var err error
			if effective, err = parameterPolicy(*upload.ModelTarget, policy); err != nil {
				return err
			}
		}
		profile, err := modelinput.ValidateGLB(ctx, file, effective)
		if err != nil {
			return validationError(err)
		}
		if upload.ModelTarget != nil {
			return ValidateRoute(*upload.ModelTarget, profile)
		}
		return nil
	}
}
func validationError(err error) error {
	if err == nil {
		return nil
	}
	code := generation.ErrUnavailable
	var validation *modelinput.Error
	if errors.As(err, &validation) {
		switch validation.Kind {
		case modelinput.Invalid:
			code = generation.ErrInvalidModelInput
		case modelinput.Unsupported:
			code = generation.ErrUnsupportedModelInput
		case modelinput.Limit:
			code = generation.ErrModelInputLimit
		}
	}
	return domain(code, err)
}
func domain(code generation.ErrorCode, cause error) error {
	return &generation.Error{Code: code, Operation: "validate_model_input", Cause: cause}
}

// importSourceRefusal is the refusal of a raw import upload offered where a model
// is the input. It is still an unsupported model input, but says in the Schema's
// words what the file is and what to use instead, so the person is not left with
// the generic format text (#1077). The Detail is only the diagnostic name; the
// reader's text is the message of DetailKey.
func importSourceRefusal() error {
	return &generation.Error{
		Code: generation.ErrUnsupportedModelInput, Operation: "validate_model_input", UserFacing: true,
		Detail: "an import-source upload is a record of the import, not a model input", DetailKey: "error.import_source_not_input",
	}
}

// WithImportUploads adds the import-source branch in front of an existing
// upload validator (#949). An upload typed import-source is judged only by its
// extension and file-header signature, never by static-glb-v1: an animated GLB
// must be accepted here so its import Task can fail or strip it with a reason.
// Every other upload is handed to next unchanged, and the import-source type
// cannot be produced by a plain upload (Catalog keeps it out of type_rules).
func WithImportUploads(next func(context.Context, *os.File, generation.InputAssetUpload) error) func(context.Context, *os.File, generation.InputAssetUpload) error {
	return func(ctx context.Context, file *os.File, upload generation.InputAssetUpload) error {
		if upload.AssetType != schema.ImportSourceAssetType {
			if next == nil {
				return nil
			}
			return next(ctx, file, upload)
		}
		format, known := modelimport.ByExtension(filepath.Ext(upload.OriginalFilename))
		if !known {
			return (&modelimport.Refusal{Reason: "unsupported_format"}).DomainError("validate_model_input")
		}
		info, err := file.Stat()
		if err != nil {
			return domain(generation.ErrUnavailable, err)
		}
		head := make([]byte, modelimport.HeadBytes)
		n, readErr := file.ReadAt(head, 0)
		if readErr != nil && readErr != io.EOF {
			return domain(generation.ErrUnavailable, readErr)
		}
		if err := format.Sniff(head[:n], info.Size()); err != nil {
			return modelimport.RefusalOf(err).DomainError("validate_model_input")
		}
		return nil
	}
}
