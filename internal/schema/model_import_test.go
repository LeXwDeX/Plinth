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
	if format, ok := ImportFormatByID("fbx"); !ok || format.Extension != ".fbx" || format.MediaType != "model/fbx" {
		t.Errorf("fbx import format = %+v, registered=%v", format, ok)
	}
	if _, ok := ImportFormatByID("usdz"); ok {
		t.Error("usdz is not an import format")
	}
}

// #1029, #956: the import direction declares every limit (the four shape limits
// and the FBX memory ceiling) inside its range, every other direction none; a
// bound is inclusive.
func TestImportLimitsMustLieInTheirRangeForTheImportDirectionOnly(t *testing.T) {
	valid := ModelConversionOptions{Direction: ModelConversionImportToGLB, MaxTextLineBytes: 65536, MaxFaceVertices: 16384, MaxPLYHeaderItems: 64, MaxSkinSets: 8, MaxFBXMemoryPages: 16384}
	if err := valid.ValidateImportLimits(); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*ModelConversionOptions, int64){
		"max_text_line_bytes":  func(o *ModelConversionOptions, v int64) { o.MaxTextLineBytes = v },
		"max_face_vertices":    func(o *ModelConversionOptions, v int64) { o.MaxFaceVertices = v },
		"max_ply_header_items": func(o *ModelConversionOptions, v int64) { o.MaxPLYHeaderItems = v },
		"max_skin_sets":        func(o *ModelConversionOptions, v int64) { o.MaxSkinSets = v },
		"max_fbx_memory_pages": func(o *ModelConversionOptions, v int64) { o.MaxFBXMemoryPages = v },
	} {
		bounds := importLimitRanges[name]
		for value, ok := range map[int64]bool{bounds.Min - 1: false, bounds.Min: true, bounds.Max: true, bounds.Max + 1: false, 0: false, -1: false} {
			options := valid
			edit(&options, value)
			if err := options.ValidateImportLimits(); (err == nil) != ok {
				t.Errorf("%s = %d: err = %v, want accepted=%v", name, value, err, ok)
			}
		}
		other := ModelConversionOptions{Direction: ModelConversionGLBToGLTF}
		edit(&other, bounds.Min)
		if err := other.ValidateImportLimits(); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s on a container conversion: %v", name, err)
		}
	}
	if err := (ModelConversionOptions{Direction: ModelConversionGLBToGLTF}).ValidateImportLimits(); err != nil {
		t.Fatalf("a container conversion declares none: %v", err)
	}
}
