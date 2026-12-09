package schema

import (
	"strings"
	"testing"
)

func TestImportReasonsAndNoticesAreUniqueStableNames(t *testing.T) {
	seen := map[string]bool{}
	for _, code := range ImportReasons() {
		if seen[code] || code == "" || strings.ToLower(code) != code || strings.ContainsAny(code, " .{}") {
			t.Errorf("reason %q is repeated or not a plain lowercase name", code)
		}
		seen[code] = true
		if key := ImportReasonKey(code); !strings.HasPrefix(key, ImportReasonKeyPrefix) || !strings.HasPrefix(key, "failure.reason.") {
			t.Errorf("reason key %q must stay under failure.reason.", key)
		}
	}
	for code := range importReasonDetails {
		if !seen[code] {
			t.Errorf("{detail} is declared for an unknown reason %q", code)
		}
	}
	// A Task carries at most four notices; a converter must be able to raise all of them.
	if notices := ImportNotices(); len(notices) > 4 {
		t.Errorf("%d import notices do not fit one Task", len(notices))
	}
}

func TestImportFormatsAreOneToOneByIDExtensionAndMediaType(t *testing.T) {
	ids, extensions, media := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, format := range ImportFormats() {
		if ids[format.ID] || extensions[format.Extension] || media[format.MediaType] || !strings.HasPrefix(format.Extension, ".") || strings.ToLower(format.Extension) != format.Extension {
			t.Errorf("format %+v repeats an identity or is malformed", format)
		}
		ids[format.ID], extensions[format.Extension], media[format.MediaType] = true, true, true
		if byExtension, ok := ImportFormatByExtension(format.Extension); !ok || byExtension.ID != format.ID {
			t.Errorf("extension lookup of %q", format.Extension)
		}
	}
	if _, ok := ImportFormatByID("fbx"); ok {
		t.Error("fbx is not an import format until #956")
	}
}
