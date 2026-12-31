package generation

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

type hostileStorageDiagnostic struct{}

func (hostileStorageDiagnostic) Error() string { panic("raw error must never be formatted") }
func (hostileStorageDiagnostic) StorageDiagnostic() AssetStorageDiagnostic {
	return AssetStorageDiagnostic{Stage: "https://PRIVATE.example/path", Reason: "PRIVATE_BODY", Errno: "PRIVATE_KEY"}
}

func TestInlineDiagnosticNeverFormatsRawErrorAndAllowlistsAdapterFields(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	module := &Module{logger: slog.New(slog.NewJSONHandler(&output, nil))}
	module.logInlineStorageFailure(Task{ID: "public-task"}, &Attempt{ID: "attempt"}, "store", "store_failed", 32, 64, "image/png", hostileStorageDiagnostic{})
	log := output.String()
	if strings.Contains(log, "PRIVATE") || strings.Contains(log, "https://") {
		t.Fatal("untrusted diagnostic escaped allowlist")
	}
	for _, field := range []string{`"storage_stage":"unknown"`, `"storage_reason":"unknown"`, `"errno":"unknown"`} {
		if !strings.Contains(log, field) {
			t.Fatal("adapter field was not normalized")
		}
	}
}

// The typed inspection limits reach the log by name (#72, #81).
func TestInspectionLimitReasonsAreAllowlisted(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"xml_size_limit", "xml_token_limit", "xml_depth_limit", "usdc_size_limit", "inspection_work_limit", "non_finite_float"} {
		if got := safeStorageDiagnostic(AssetStorageDiagnostic{Stage: "inspect", Reason: reason, Errno: "other"}).Reason; got != reason {
			t.Errorf("reason %q logged as %q", reason, got)
		}
	}
}

// #386: every archive rule names itself in the log instead of archive_rejected.
func TestArchiveRuleReasonsAreAllowlisted(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{
		"zip_footer_invalid", "zip_directory_invalid", "zip_layout_invalid", "zip_local_header_invalid",
		"zip_descriptor_invalid", "zip64_invalid", "zip_extra_invalid", "zip_unsupported_structure", "zip_truncated",
		"zip_entry_limit", "zip_size_limit", "zip_unsafe_path", "zip_nested_archive", "zip_member_corrupt",
		"xml_invalid", "xml_dtd", "xml_external_resource", "archive_rejected", "external_address",
	} {
		if got := safeStorageDiagnostic(AssetStorageDiagnostic{Stage: "inspect", Reason: reason, Errno: "other"}).Reason; got != reason {
			t.Errorf("reason %q logged as %q", reason, got)
		}
	}
}
