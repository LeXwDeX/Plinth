package schema

// Stable names of the model import (#949, #953). The wording of each belongs to
// the Product Schema (messages and Localization bundles); Go keeps only the
// codes, so Catalog can require a text for every one and a converter can never
// report a reason nobody can read.

// ImportReasonKeyPrefix starts the Schema message key of an import refusal. It
// is the shape Failure.Reason carries, so the public projection of any failure
// may resolve a Schema text without knowing which module raised it.
const ImportReasonKeyPrefix = "failure.reason.import_"

// importReasons are the concrete causes an import is refused for, whether at
// upload (the file header does not match its extension) or inside the import
// Task. A cause that has a name in the person's own software's terms (Draco,
// a skeleton, an external file) is named so the next step is clear.
var importReasons = []string{
	// Upload and Start: the first bytes do not look like the format.
	"unsupported_format", "truncated", "format_mismatch", "version", "length",
	// Conversion: the file is not usable as a static model.
	"corrupt", "draco", "meshopt", "required_extension", "external_buffer",
	"no_geometry", "unsupported_transform", "corrupt_texture",
	// An FBX the reader cannot open for its version (#956).
	"fbx_version",
	// Conversion: a declared budget was exceeded.
	"limit_size", "limit_geometry", "limit_nodes", "limit_work", "limit_texture", "limit_text",
	// The converter produced something the static model profile refuses, or
	// the local service could not run.
	"output_invalid", "unavailable",
}

// ImportReasons lists the reason codes in a stable order.
func ImportReasons() []string { return append([]string(nil), importReasons...) }

// ImportReasonKey is the Schema message key of a reason code.
func ImportReasonKey(code string) string { return ImportReasonKeyPrefix + code }

// importNotices are the non-fatal facts of a successful import (task.notice.*):
// something in the file was left out. At most four, the kernel's cap on one
// Task's notices, so a converter that reports all of them still fits.
var importNotices = []string{
	"import_ignored_motion",
	"import_ignored_features",
	"import_simplified_appearance",
	"import_external_ignored",
}

// ImportNotices lists the notice codes a converter may report.
func ImportNotices() []string { return append([]string(nil), importNotices...) }

// importReasonDetails are the reasons whose message names the file's format or
// an extension through its one {detail} placeholder.
var importReasonDetails = map[string]bool{
	"truncated": true, "format_mismatch": true, "version": true, "length": true, "required_extension": true,
}

// ImportReasonHasDetail reports whether the reason's message carries {detail}.
func ImportReasonHasDetail(code string) bool { return importReasonDetails[code] }
