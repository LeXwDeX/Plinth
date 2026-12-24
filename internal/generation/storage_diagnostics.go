package generation

import (
	"errors"
	"fmt"
	"mime"
	"strings"
)

// AssetStorageDiagnostic is an allowlisted, payload-free description for server
// logs. It never carries a path, upstream address, response body or raw error.
type AssetStorageDiagnostic struct {
	Stage  string
	Reason string
	Errno  string
}

// DiagnosedAssetStorageError optionally enriches an AssetStore error. The
// coordinator still rejects the asset and uses the existing public SafeDetail.
type DiagnosedAssetStorageError interface {
	error
	StorageDiagnostic() AssetStorageDiagnostic
}

func safeStorageDiagnostic(value AssetStorageDiagnostic) AssetStorageDiagnostic {
	fidelityReason := diagnosticValue(value.Reason, []string{"fidelity_unsupported", "fidelity_invalid_structure", "fidelity_skeleton_missing", "fidelity_animation_missing", "fidelity_inspection_unavailable"})
	value.Stage = diagnosticValue(value.Stage, []string{"identity", "input", "directory_check", "temp_create", "write", "temp_sync", "temp_close", "inspect_open", "inspect", "inspect_unavailable", "inspect_close", "cas_path", "root_open", "cas_directory", "cas_verify", "temp_cleanup", "cas_rename", "cas_sync"})
	value.Reason = diagnosticValue(value.Reason, []string{"invalid_identity", "empty_content", "io_failure", "size_limit", "content_rejected", "png_inspection_size", "png_invalid_structure", "png_invalid_metadata", "png_invalid_pixels", "png_metadata_checksum", "png_metadata_limit", "png_metadata_structure", "jpeg_invalid_pixels", "jpeg_invalid_structure", "raster_decode_budget", "raster_inspection_size", "raster_invalid_dimensions", "raster_invalid_structure", "raster_trailing_data", "raster_unsupported_format", "fbx_invalid_structure", "fbx_invalid_array", "xml_size_limit", "xml_token_limit", "xml_depth_limit", "usdc_size_limit", "inspection_work_limit", "inspection_busy", "non_finite_float", "archive_rejected", "archive_expansion_limit", "zip_footer_invalid", "zip_directory_invalid", "zip_layout_invalid", "zip_local_header_invalid", "zip_descriptor_invalid", "zip64_invalid", "zip_extra_invalid", "zip_unsupported_structure", "zip_truncated", "zip_entry_limit", "zip_size_limit", "zip_unsafe_path", "zip_nested_archive", "zip_member_corrupt", "xml_invalid", "xml_dtd", "xml_external_resource", "usdc_rejected", "glb_rejected", "gltf_rejected", "stl_rejected", "3mf_rejected", "blend_rejected", "blend_magic_missing", "external_address"})
	value.Errno = diagnosticValue(value.Errno, []string{"canceled", "deadline", "permission", "not_found", "no_space", "read_only", "io", "unexpected_eof", "other"})
	if fidelityReason != "unknown" {
		value.Reason = fidelityReason
	}
	return value
}
func diagnosticValue(value string, allowed []string) string {
	for _, candidate := range allowed {
		if value == candidate {
			return value
		}
	}
	return "unknown"
}

// AssetStorageDiagnosticOf returns the allowlisted storage diagnostic an
// AssetStore error carries, for adapters that stream their own output into
// the store (#330 local conversions). The second result is false when err
// carries none.
func AssetStorageDiagnosticOf(err error) (AssetStorageDiagnostic, bool) {
	var diagnosed DiagnosedAssetStorageError
	if !errors.As(err, &diagnosed) {
		return AssetStorageDiagnostic{}, false
	}
	return safeStorageDiagnostic(diagnosed.StorageDiagnostic()), true
}

// AssetStoreRejection is the failure of an adapter whose own output the
// AssetStore refused (#330: a local conversion streams its package straight
// into the store). It matches what the kernel records when it stores a
// downloaded result: integrity_failure with the allowlisted role/format,
// stage and reason as internal forensics, so attempt.failed names the cause.
// A content or size verdict is deterministic and not retryable. The
// second result is false when err carries no storage diagnostic.
func AssetStoreRejection(err error, role, variant string) (*Failure, bool) {
	diagnostic, ok := AssetStorageDiagnosticOf(err)
	if !ok {
		return nil, false
	}
	return assetStoreFailure(ArtifactClaim{Role: role, Variant: variant}, diagnostic), true
}

// assetStoreFailure is the integrity failure recorded when the AssetStore
// refuses an artifact. A content or size verdict is deterministic for the same
// bytes and therefore terminal; other write, read and I/O stages may pass
// on another try. The kernel materialization path and adapters share it.
func assetStoreFailure(claim ArtifactClaim, diagnostic AssetStorageDiagnostic) *Failure {
	return &Failure{
		Class:           FailureIntegrity,
		Retryable:       !deterministicStoreRejection(diagnostic),
		SafeDetail:      "资产写入或完整性校验失败",
		UpstreamCode:    "asset_store_rejected",
		UpstreamExcerpt: assetStoreForensics(claim, diagnostic),
	}
}

// deterministicStoreRejection reports a refusal the same bytes meet again: a
// content verdict (stage inspect), or a file over the slot's max_bytes, which
// the store finds while writing it (#1395). The kernel's materialization
// failure and the background slot state (#576) share this rule.
func deterministicStoreRejection(diagnostic AssetStorageDiagnostic) bool {
	return diagnostic.Stage == "inspect" || diagnostic.Stage == "write" && diagnostic.Reason == "size_limit"
}

// sizeLimitFailure reports the failure assetStoreFailure records for a file over
// the slot's max_bytes. The excerpt is the kernel's own (assetStoreForensics),
// but a prompt that is one of its words ("stage") is cut out of it as an echo,
// so the named reason decides first and the excerpt is matched on the reason alone.
func sizeLimitFailure(failure *Failure) bool {
	return failure.Reason == FailureReasonModelTooLarge ||
		failure.Class == FailureIntegrity && failure.UpstreamCode == "asset_store_rejected" &&
			strings.Contains(failure.UpstreamExcerpt, "=size_limit ")
}

func storageDiagnosticOf(err error) AssetStorageDiagnostic {
	diagnostic := AssetStorageDiagnostic{Stage: "unknown", Reason: "unknown", Errno: "unknown"}
	var diagnosed DiagnosedAssetStorageError
	if errors.As(err, &diagnosed) {
		diagnostic = safeStorageDiagnostic(diagnosed.StorageDiagnostic())
	}
	return diagnostic
}

// safeClaimLabel keeps a claim role/variant usable as a log token. Adapters
// already restrict variants to [A-Za-z0-9_.-]; anything else is not echoed.
func safeClaimLabel(value string) string {
	if value == "" {
		return "-"
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '_' || char == '-' || char == '.' {
			continue
		}
		return "unknown"
	}
	return value
}

// safeMediaTypeLabel logs an upstream-declared media type only when it parses
// as one; arbitrary header text is not echoed.
func safeMediaTypeLabel(value string) string {
	parsed, _, err := mime.ParseMediaType(value)
	if err != nil || parsed == "" {
		return "unknown"
	}
	return parsed
}

func assetStoreForensics(claim ArtifactClaim, diagnostic AssetStorageDiagnostic) string {
	return fmt.Sprintf("role=%s format=%s stage=%s reason=%s errno=%s",
		safeClaimLabel(claim.Role), safeClaimLabel(claim.Variant),
		diagnostic.Stage, diagnostic.Reason, diagnostic.Errno)
}

// logAssetStoreRejection names the failing role/format and the allowlisted
// storage reason for operators. It never logs bytes, locators or err.Error().
func (m *Module) logAssetStoreRejection(task Task, attempt *Attempt, claim ArtifactClaim, mediaType string, blocking bool, diagnostic AssetStorageDiagnostic, candidateBytes int64) {
	m.logger.Warn("asset materialization rejected",
		"event", "materialization.asset_store_rejected",
		"task_id", string(task.ID),
		"attempt_id", string(attempt.ID),
		"provider_id", task.Offering.ProviderID,
		"offering_id", string(task.Offering.ID),
		"role", safeClaimLabel(claim.Role),
		"format", safeClaimLabel(claim.Variant),
		"media_type", safeMediaTypeLabel(mediaType),
		"blocking", blocking,
		"storage_stage", diagnostic.Stage,
		"storage_reason", diagnostic.Reason,
		"errno", diagnostic.Errno,
		"candidate_bytes", candidateBytes)
}
