package generation

import (
	"slices"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// oversize.go is the kernel's rule for a file refused for its size alone
// (#1395). An exact slot that declares on_oversize "skip" stays empty and the
// Task succeeds with its other files; the notice names the format, so the
// person reads it and nothing pays to convert it again. Every other refusal
// (download, I/O, damaged or unsafe content) keeps its own rule.

// oversizeReasons are the storage reasons only a file that really is too large
// produces. The store reports an archive that is small but claims to expand
// far as archive_expansion_limit, and inspection_work_limit depends on what the
// file holds, so neither is here.
var oversizeReasons = []string{"size_limit", "zip_size_limit", "xml_size_limit", "usdc_size_limit"}

// maxNoticeFormats bounds the formats one notice names.
const maxNoticeFormats = 16

// oversizeRejection reports a verdict on the file's size alone.
func oversizeRejection(diagnostic AssetStorageDiagnostic) bool {
	return deterministicStoreRejection(diagnostic) && slices.Contains(oversizeReasons, diagnostic.Reason)
}

// skipsOversize reports whether the Offering lets formats of this role be
// skipped for their size.
func skipsOversize(outputs []AssetRequirement, role string) bool {
	return slices.ContainsFunc(outputs, func(output AssetRequirement) bool {
		return output.Role == role && output.OnOversize == schema.AssetOversizeSkip
	})
}

// skippableFormat reports a slot an oversized file may leave empty: one that
// declares it, or an exact slot of the same Offering and role that never
// blocked the success (it is then named in the same notice).
func skippableFormat(outputs []AssetRequirement, requirement AssetRequirement) bool {
	return requirement.OnOversize == schema.AssetOversizeSkip ||
		requirement.Variant != "" && !requirementBlocksSuccess(requirement) && skipsOversize(outputs, requirement.Role)
}

// oversizeFormats lists the formats a Task's or Attempt's notices name as too
// large to save.
func oversizeFormats(notices []TaskNotice) []string {
	var formats []string
	for _, notice := range notices {
		if notice.Code == schema.NoticeFormatsOversize {
			formats = append(formats, notice.Formats...)
		}
	}
	return formats
}

// OversizeFormats lists the output variants a succeeded Task lacks because a
// file is too large: their own (#1395), or the result they are exported from
// (#1467). Paying to convert them again gives nothing in either case.
func OversizeFormats(task Task) []string {
	formats := oversizeFormats(task.Notices)
	for _, notice := range task.Notices {
		if notice.Code == schema.NoticeFormatsSourceOversize {
			formats = append(formats, notice.Formats...)
		}
	}
	return formats
}

// normalizeSourceOversize keeps what a Provider's formats_source_oversize
// notice says: distinct output variants and the limit the result exceeded.
func normalizeSourceOversize(notice TaskNotice) (TaskNotice, bool) {
	kept := TaskNotice{Code: notice.Code, LimitBytes: notice.LimitBytes}
	for _, format := range notice.Formats {
		if format != "" && !slices.Contains(kept.Formats, format) && len(kept.Formats) < maxNoticeFormats {
			kept.Formats = append(kept.Formats, format)
		}
	}
	return kept, len(kept.Formats) > 0 && kept.LimitBytes > 0
}

// withoutUnexported drops the exact slots a formats_source_oversize notice
// names, so that a completion need not claim them (#1467). Offerings frozen
// before it need no declaration: their exports carry the same limit.
func withoutUnexported(outputs []AssetRequirement, notices []TaskNotice) []AssetRequirement {
	for _, notice := range notices {
		if notice.Code == schema.NoticeFormatsSourceOversize {
			outputs = slices.DeleteFunc(slices.Clone(outputs), func(output AssetRequirement) bool {
				return output.Variant != "" && slices.Contains(notice.Formats, output.Variant)
			})
		}
	}
	return outputs
}

// provenUnexported is withoutUnexported for the success gate, where the
// Provider's word is not enough: a required file stored in this pass must
// really be larger than the limit the notice states.
func provenUnexported(outputs []AssetRequirement, notices []TaskNotice, written []Asset) []AssetRequirement {
	kept := withoutUnexported(outputs, notices)
	for _, notice := range notices {
		if notice.Code == schema.NoticeFormatsSourceOversize && !slices.ContainsFunc(written, func(asset Asset) bool {
			requirement, contracted := requirementForClaim(kept, asset.Role, asset.Variant)
			return contracted && requirementBlocksSuccess(requirement) && asset.Size > notice.LimitBytes
		}) {
			return outputs
		}
	}
	return kept
}

// withOversizeFormat adds a format to the one notice that names them. The
// Attempt keeps it across materialization passes, so a file refused for its
// size is not downloaded by a later pass either.
func withOversizeFormat(notices []TaskNotice, format string) []TaskNotice {
	formats := oversizeFormats(notices)
	if slices.Contains(formats, format) {
		return notices
	}
	kept := slices.DeleteFunc(slices.Clone(notices), func(notice TaskNotice) bool { return notice.Code == schema.NoticeFormatsOversize })
	return append(kept, TaskNotice{Code: schema.NoticeFormatsOversize, Formats: append(formats, format)})
}

// withoutOversize drops the slots this Attempt skipped, so the success gate
// asks for every other required file as before.
func withoutOversize(outputs []AssetRequirement, skipped []string) []AssetRequirement {
	if len(skipped) == 0 {
		return outputs
	}
	return slices.DeleteFunc(slices.Clone(outputs), func(output AssetRequirement) bool {
		return output.OnOversize == schema.AssetOversizeSkip && slices.Contains(skipped, output.Variant)
	})
}

// failOversizeResources records the skipped slots as failed instead of the
// ready a blocking slot starts with.
func failOversizeResources(states map[string]ResourceState, outputs []AssetRequirement, skipped []string) {
	for _, output := range outputs {
		key := resourceStateKey(output)
		state, exists := states[key]
		if exists && output.OnOversize == schema.AssetOversizeSkip && slices.Contains(skipped, output.Variant) {
			state.State, state.Reason = ResourceFailed, ResourceRejectedMessageKey
			states[key] = state
		}
	}
}
