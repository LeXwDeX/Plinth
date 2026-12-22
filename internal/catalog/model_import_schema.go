package catalog

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// ModelImportFormat declares one raw model format a person may upload for
// import (#949). The ID selects the Go-side signature check and converter in
// modelimport; the extension and stored media type are declared here and must
// match that registry, so Schema cannot promise a format Go cannot read.
type ModelImportFormat struct {
	ID        string `json:"id"`
	Extension string `json:"extension"`
	MediaType string `json:"media_type"`
}

// ModelImportProfile is the minimal upload identity of a model import: which
// uploads become `import-source` assets, how the client asks for it, and the
// byte ceiling of that type. It carries no validation of the model itself;
// the import Task checks the content under the static model profile. Safe to
// expose to the browser.
type ModelImportProfile struct {
	// AssetType is the stored type of such an upload. It must be
	// schema.ImportSourceAssetType and no type_rules entry may use it, so a
	// plain upload can never produce it and a model parameter never takes it.
	AssetType string `json:"asset_type"`
	// PurposeParameter and Purpose name the query parameter and value that
	// select this path on the native upload route.
	PurposeParameter string `json:"purpose_parameter"`
	Purpose          string `json:"purpose"`
	MaxBytes         int64  `json:"max_bytes"`
	// AvailabilityRecheckMilliseconds is how often the page reads whether the
	// import can run again while it is known that it cannot (#1203).
	AvailabilityRecheckMilliseconds int                 `json:"availability_recheck_milliseconds"`
	Formats                         []ModelImportFormat `json:"formats"`
}

// The bounds of availability_recheck_milliseconds (#1203): a shorter wait turns
// an unavailable import into a stream of requests from every open tab, and one
// over an hour (or past the browser's timer range, which fires at once) no
// longer brings the import back by itself.
const (
	minImportRecheckMilliseconds = 5_000
	maxImportRecheckMilliseconds = 3_600_000
)

var importIdentifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func cloneModelImportProfile(source *ModelImportProfile) *ModelImportProfile {
	if source == nil {
		return nil
	}
	result := *source
	result.Formats = slices.Clone(source.Formats)
	return &result
}

func validateModelImportProfile(runtime InputAssetRuntimeSchema) error {
	profile := runtime.ModelImport
	if profile == nil {
		return nil
	}
	if runtime.ModelProfile == nil {
		return fmt.Errorf("model_import requires model_profile: an import is re-validated under the upload profile")
	}
	if profile.AssetType != schemacontract.ImportSourceAssetType {
		return fmt.Errorf("model_import.asset_type must be %q", schemacontract.ImportSourceAssetType)
	}
	if profile.AssetType == runtime.DefaultAssetType {
		return fmt.Errorf("model_import.asset_type must not be the default asset type")
	}
	for _, rule := range runtime.TypeRules {
		if rule.AssetType == profile.AssetType {
			return fmt.Errorf("model_import.asset_type must not be a type_rules asset type")
		}
	}
	if !importIdentifier.MatchString(profile.PurposeParameter) || !importIdentifier.MatchString(profile.Purpose) {
		return fmt.Errorf("model_import purpose_parameter and purpose must be lowercase identifiers")
	}
	if profile.MaxBytes <= 0 {
		return fmt.Errorf("model_import.max_bytes must be positive")
	}
	if recheck := profile.AvailabilityRecheckMilliseconds; recheck < minImportRecheckMilliseconds || recheck > maxImportRecheckMilliseconds {
		return fmt.Errorf("model_import.availability_recheck_milliseconds must be between %d and %d, got %d", minImportRecheckMilliseconds, maxImportRecheckMilliseconds, recheck)
	}
	if len(profile.Formats) == 0 {
		return fmt.Errorf("model_import.formats is required")
	}
	ids, extensions := map[string]bool{}, map[string]bool{}
	for _, declared := range profile.Formats {
		registered, known := schemacontract.ImportFormatByID(declared.ID)
		if !known {
			return fmt.Errorf("model_import format %q has no registered converter", declared.ID)
		}
		if declared.Extension != registered.Extension || declared.MediaType != registered.MediaType {
			return fmt.Errorf("model_import format %q must declare extension %q and media type %q", declared.ID, registered.Extension, registered.MediaType)
		}
		if ids[declared.ID] || extensions[declared.Extension] {
			return fmt.Errorf("model_import format %q is duplicated", declared.ID)
		}
		ids[declared.ID], extensions[declared.Extension] = true, true
		// The extension would otherwise belong to two asset types.
		for _, rule := range runtime.TypeRules {
			if rule.AssetType != runtime.ModelProfile.AssetType && slices.Contains(rule.Extensions, declared.Extension) {
				return fmt.Errorf("model_import extension %q belongs to type_rules asset type %q", declared.Extension, rule.AssetType)
			}
		}
	}
	return nil
}

// validateImportSourceParameters keeps the import identity closed: only a
// model-import Offering may declare an import-source parameter, the parameter
// must be the one declared native upload shape, and it may never also be a
// model source (source semantics or an uploaded_model route).
func validateImportSourceParameters(offering schemacontract.Offering, profile *ModelImportProfile) error {
	imports := 0
	for _, parameter := range offering.Parameters {
		declared := parameter.Semantic == schemacontract.SemanticImportSource
		if declared != (parameter.ImportSource != nil) {
			return fmt.Errorf("parameter %q must declare semantic import-source together with import_source", parameter.Name)
		}
		if !declared {
			continue
		}
		imports++
		if offering.Capability != schemacontract.ModelImport {
			return fmt.Errorf("import-source parameter %q is only valid on a model-import offering", parameter.Name)
		}
		if _, source := schemacontract.SourceParameterRole(parameter); source || parameter.UploadedModel != nil {
			return fmt.Errorf("import-source parameter %q must not be a model source", parameter.Name)
		}
		switch parameter.Name {
		case "source_asset", "source_assets", "source_task", "source_url":
			return fmt.Errorf("import-source parameter must not use the reserved name %q", parameter.Name)
		}
		if profile == nil || parameter.ImportSource.AssetType != profile.AssetType || parameter.Type != "asset" || !parameter.Required {
			return fmt.Errorf("import-source parameter %q must be a required asset of the declared model_import type", parameter.Name)
		}
		if parameter.MaxBytes <= 0 || parameter.MaxBytes > profile.MaxBytes || len(parameter.Extensions) == 0 || len(parameter.MediaTypes) == 0 {
			return fmt.Errorf("import-source parameter %q needs max_bytes within model_import, extensions and media_types", parameter.Name)
		}
		for _, extension := range parameter.Extensions {
			format, known := schemacontract.ImportFormatByExtension(strings.ToLower(extension))
			if !known || !slices.ContainsFunc(profile.Formats, func(f ModelImportFormat) bool { return f.ID == format.ID }) || extension != format.Extension {
				return fmt.Errorf("import-source parameter %q extension %q is not a declared import format", parameter.Name, extension)
			}
		}
		for _, media := range parameter.MediaTypes {
			if !slices.ContainsFunc(profile.Formats, func(f ModelImportFormat) bool { return f.MediaType == media }) {
				return fmt.Errorf("import-source parameter %q media type %q is not a declared import format", parameter.Name, media)
			}
		}
	}
	if (offering.Capability == schemacontract.ModelImport) != (imports == 1) || imports > 1 {
		return fmt.Errorf("a model-import offering must declare exactly one import-source parameter")
	}
	return nil
}
