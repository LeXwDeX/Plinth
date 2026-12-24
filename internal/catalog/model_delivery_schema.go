package catalog

import (
	"encoding/json"
	"fmt"
	"mime"
	"slices"
	"strings"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// ModelDeliverySchema declares what a finished 3D task is expected to deliver
// to the user as downloadable files, how a missing file format can be obtained
// through an existing processing Offering, and what the one-click ZIP contains.
// It is server-side only: the workspace reads the resulting coverage
// projection, never this block.
type ModelDeliverySchema struct {
	// Capabilities are the task capabilities whose results the coverage
	// projection and the "complete formats" action apply to.
	Capabilities []schemacontract.Capability `json:"capabilities"`
	// Formats lists the target formats in presentation order.
	Formats []ModelFormatSchema `json:"formats"`
	// Conversions lists, in priority order, the Offerings that can produce a
	// missing format. An Offering is only used when its own input contract
	// accepts the task (or one of its saved model files) as the source.
	Conversions []ModelConversionSchema `json:"conversions"`
	// BlockedCapabilities are task kinds whose results must not be sent
	// through a format conversion (it would drop what makes them special,
	// e.g. a skeleton), so the missing formats are reported as unavailable.
	BlockedCapabilities []schemacontract.Capability `json:"blocked_capabilities"`
	// AutoCompletion declares how the platform fills missing formats after a
	// generation succeeded, without a person or an Agent asking (#461). The
	// route order and the bounds are this block; whether one route runs for
	// free or may spend is its conversion's Auto.
	AutoCompletion ModelDeliveryAutoCompletionSchema `json:"auto_completion,omitempty"`
	// Reasons maps a reason code to the user-facing text shown when a format
	// is unavailable and written to the ZIP's README.
	Reasons ModelDeliveryReasons `json:"reasons"`
	Archive ModelArchiveSchema   `json:"archive"`
	// DownloadFilenameTemplate names a saved model file downloaded on its own
	// through the task asset route ({task_id}, {extension} as in the archive).
	// Empty leaves single downloads without a suggested file name.
	DownloadFilenameTemplate string `json:"download_filename_template,omitempty"`
}

// Disabled reports a Product Schema without model delivery declarations.
func (delivery ModelDeliverySchema) Disabled() bool {
	return len(delivery.Capabilities) == 0 && len(delivery.Formats) == 0 &&
		len(delivery.Conversions) == 0 && delivery.Archive.FilenameTemplate == "" &&
		len(delivery.AutoCompletion.RouteOrder) == 0
}

// Auto-completion of missing formats after a generation succeeded (#461).
// Nothing here is a product rule in Go: which task kinds start a run, in which
// order the routes are tried, how much a task may spend and how often the
// durable record is scanned are all declared by the Product Schema.
type ModelDeliveryAutoCompletionSchema struct {
	// SourceCapabilities are the task capabilities whose success makes the
	// task a candidate for automatic completion. A task of any other kind is
	// left alone.
	SourceCapabilities []schemacontract.Capability `json:"source_capabilities"`
	// RouteOrder names the conversions tried first, in order, by Offering ID.
	// It must list every conversion that declares Auto, so a paid route can
	// never run without the Schema saying where it sits.
	RouteOrder []string `json:"route_order"`
	// ScanIntervalMilliseconds is how long the reconciler waits between two
	// scans of the same record.
	ScanIntervalMilliseconds int `json:"scan_interval_milliseconds"`
	// SlotWaitIntervalMilliseconds is how soon a record that only waits for one
	// of the platform's plan slots is looked at again. It is shorter than the
	// scan interval, so a freed slot is taken within seconds rather than at the
	// next scan, and the time spent waiting does not count toward DeadlineHours
	// (#510).
	SlotWaitIntervalMilliseconds int `json:"slot_wait_interval_milliseconds"`
	// MaxInflightPlans bounds the platform's own conversion plans that may be
	// running at once: a local conversion is one process wide, and a queue of
	// them must not occupy the coordinator's workers.
	MaxInflightPlans int `json:"max_inflight_plans"`
	// MaxCreditsPerTask bounds what one task's automatic runs may cost in
	// total, in legacy credit estimates; MaxPaidRunsPerTask bounds how many of
	// them may be paid runs, whatever unit they are priced in.
	MaxCreditsPerTask int `json:"max_credits_per_task"`
	// MaxNativeAmountsPerTask is the same total per supplier unit (#1081), one
	// entry per unit: amounts of different units are never added or converted,
	// and a paid route priced in a unit without an entry does not load.
	MaxNativeAmountsPerTask []ModelDeliveryAmountLimit `json:"max_native_amounts_per_task,omitempty"`

	MaxPaidRunsPerTask int `json:"max_paid_runs_per_task"`
	DeadlineHours      int `json:"deadline_hours"`
	// PollIntervalMilliseconds is the ticker interval the App uses for the
	// durable record; zero leaves the coordinator's poll interval in place.
	PollIntervalMilliseconds int `json:"poll_interval_milliseconds,omitempty"`
}

// Enabled reports whether the Schema declares an automatic completion route.
func (auto ModelDeliveryAutoCompletionSchema) Enabled() bool {
	return len(auto.RouteOrder) > 0 && len(auto.SourceCapabilities) > 0
}

// NativeLimit is the per-task ceiling of a supplier unit in millionths; false
// means the Schema declares none, so nothing in that unit may be spent.
func (auto ModelDeliveryAutoCompletionSchema) NativeLimit(unit string) (int64, bool) {
	for _, limit := range auto.MaxNativeAmountsPerTask {
		if limit.Unit == unit {
			return limit.micros()
		}
	}
	return 0, false
}

// ModelDeliveryAmountLimit is a ceiling of the automatic completion in one
// supplier's own unit (native_pricing.unit), as a decimal string (#1081).
type ModelDeliveryAmountLimit struct {
	Unit   string `json:"unit"`
	Amount string `json:"amount"`
}

func (limit ModelDeliveryAmountLimit) micros() (int64, bool) {
	micros, err := schemacontract.ParseNativeAmount(limit.Amount)
	return micros, err == nil && micros > 0
}

// validate requires a positive amount of a supplier unit. The legacy bucket has
// its own integer ceilings and is not one.
func (limit ModelDeliveryAmountLimit) validate() error {
	amount := schemacontract.NativeAmount{Unit: limit.Unit, UnitLabel: limit.Unit, Amount: limit.Amount}
	if err := amount.Validate(); err != nil {
		return fmt.Errorf("上限 %q %q 无效: %w", limit.Amount, limit.Unit, err)
	}
	if _, positive := limit.micros(); !positive {
		return fmt.Errorf("上限 %q %q 必须为正数", limit.Amount, limit.Unit)
	}
	return nil
}

// Auto of a conversion route: whether the platform may run it after a
// generation succeeded, and with whose money.
const (
	// ConversionAutoFree runs the route without spending anything. Such a
	// route must be free of charge; the Catalog loader refuses it otherwise.
	ConversionAutoFree = "free"
	// ConversionAutoPaid may spend up to the route's MaxCredits or
	// MaxNativeAmount per run, bound by the auto-completion block's per-task
	// ceiling.
	ConversionAutoPaid = "paid"
)

// ModelAssetMatch selects saved task assets by role, variant and media type.
// An empty Variants entry matches an asset without a variant.
type ModelAssetMatch struct {
	Roles           []string `json:"roles"`
	Variants        []string `json:"variants,omitempty"`
	VariantPrefixes []string `json:"variant_prefixes,omitempty"`
	MediaTypes      []string `json:"media_types,omitempty"`
}

type ModelFormatSchema struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Extension is the file extension (with dot) used when the saved media
	// type does not decide it.
	Extension string `json:"extension"`
	// Directory is the folder of this format inside the ZIP.
	Directory string `json:"directory"`
	// ExtensionFromMediaType lets the saved media type decide the extension
	// (a glTF delivered as a binary container is a .glb file).
	ExtensionFromMediaType bool `json:"extension_from_media_type,omitempty"`
	// MediaTypeExtensions decides this format's extension by saved media type
	// before the archive-wide table (a glTF package ZIP is a .gltf.zip file).
	MediaTypeExtensions map[string]string `json:"media_type_extensions,omitempty"`
	// DownloadMediaType is the Content-Type of a single download of this
	// format's file (#330): the IANA registration where one exists, whatever
	// label the file was saved with. A saved media type listed in
	// MediaTypeExtensions (a packaged variant, e.g. a ZIP) is kept instead.
	DownloadMediaType string            `json:"download_media_type"`
	Matches           []ModelAssetMatch `json:"matches"`
}

// ModelConversionSchema names one Offering that can fill missing formats.
// Provides lists the formats one run delivers together. Alternatively
// FormatParameter and FormatValues describe an Offering that converts to one
// format per run. Input holds the fixed parameters of the run.
type ModelConversionSchema struct {
	OfferingID      string            `json:"offering_id"`
	Input           json.RawMessage   `json:"input,omitempty"`
	Provides        []string          `json:"provides,omitempty"`
	FormatParameter string            `json:"format_parameter,omitempty"`
	FormatValues    map[string]string `json:"format_values,omitempty"`
	// SourceFormats orders the saved formats tried first as the source file.
	SourceFormats []string `json:"source_formats"`
	// Auto declares whether the platform runs this route on its own after a
	// generation succeeded: ConversionAutoFree or ConversionAutoPaid. Empty
	// leaves the route to a person (or an Agent) asking for it. A route that
	// declares Auto must appear in auto_completion.route_order.
	Auto string `json:"auto,omitempty"`
	// MaxCredits is the upper bound of one automatic run of a paid route: the
	// Catalog loader requires it, and requires the Offering's own highest
	// estimate to fit under it, so the reconciliation can stop before it
	// spends rather than after. It bounds a route priced in legacy credits.
	MaxCredits int `json:"max_credits,omitempty"`
	// MaxNativeAmount is the same bound for a route whose Offering declares
	// native_pricing, in that Offering's own unit (#1081). A paid route declares
	// exactly one of the two, the one its Offering is priced in.
	MaxNativeAmount *ModelDeliveryAmountLimit `json:"max_native_amount,omitempty"`
	// Retired keeps a route that is no longer used (#330: Remesh with
	// convert_format_only, replaced by Meshy Convert) only so completion
	// plans made under it are still recognized by their fixed input: their
	// delivered files and running state count, but no new run is planned and
	// the Agent never routes to it. Its input may name a parameter the
	// Offering no longer declares; it is never sent.
	Retired bool `json:"retired,omitempty"`
}

// ModelDeliveryReasons are the reason texts, keyed by code.
type ModelDeliveryReasons struct {
	NoRoute             string `json:"no_route"`
	SourceBlocked       string `json:"source_blocked"`
	SourceIncompatible  string `json:"source_incompatible"`
	OfferingUnavailable string `json:"offering_unavailable"`
	AssetUnreadable     string `json:"asset_unreadable"`
	// NotConverted is shown for a format that can be obtained but has not
	// been; Converting while its conversion is still running.
	NotConverted string `json:"not_converted"`
	Converting   string `json:"converting"`
	// ConversionIncomplete is shown when a conversion finished without
	// delivering the format it was started for.
	ConversionIncomplete string `json:"conversion_incomplete"`
	// ConversionFailed is shown for a format whose last conversion failed
	// (#330): it can be fetched, retried or converted again from the
	// platform's formats tab, unlike a format that was never converted.
	ConversionFailed string `json:"conversion_failed"`
	// ConversionCanceled is the same for one that was canceled and was, or may
	// have been, charged (#1398): its delivery did not fail. Optional, so a
	// custom Catalog written before it still starts; ConversionFailed stands in.
	ConversionCanceled string `json:"conversion_canceled,omitempty"`
	// SourceExpired is shown when the only route that could convert the
	// format names the source's original provider task and that task has
	// passed its retention (#325), while no route takes the saved file.
	SourceExpired string `json:"source_expired"`
	// SourceTooLarge is shown when the saved file is larger than the source
	// limit the only remaining route declares (Meshy Convert inlines at most
	// 70 MiB, #457): the route is reported as unavailable instead of started
	// and failing on every retry.
	SourceTooLarge string `json:"source_too_large"`
	// FormatOversize is shown for a format the task did not save because its
	// file was too large (#1395); no route converts it again. Optional, so a
	// custom Catalog written before it still starts; ConversionIncomplete
	// stands in.
	FormatOversize string `json:"format_oversize,omitempty"`
}

type ModelArchiveSchema struct {
	// FilenameTemplate uses {task_id}.
	FilenameTemplate string `json:"filename_template"`
	MediaType        string `json:"media_type"`
	// FileBasename is the base file name of each format's model file.
	FileBasename string `json:"file_basename"`
	// OtherDirectory holds saved assets that match no target format and are
	// not part of an OBJ package (e.g. animation clips).
	OtherDirectory string `json:"other_directory"`
	// MediaTypeExtensions decides the extension of a saved asset by its
	// media type; Format.Extension is the fallback.
	MediaTypeExtensions map[string]string `json:"media_type_extensions"`
	// StoredMediaTypes are already compressed and are stored, not deflated.
	StoredMediaTypes []string                 `json:"stored_media_types"`
	MaxEntries       int                      `json:"max_entries"`
	MaxBytes         int64                    `json:"max_bytes"`
	Readme           ModelArchiveReadmeSchema `json:"readme"`
	ObjPackage       ModelObjPackageSchema    `json:"obj_package"`
	Audit            ModelArchiveAuditSchema  `json:"audit"`
}

// ModelObjPackageSchema declares how an OBJ file keeps working inside the
// ZIP: the material library is written under the name the OBJ references and
// textures under the names the material library references.
type ModelObjPackageSchema struct {
	FormatID string          `json:"format_id"`
	Material ModelAssetMatch `json:"material"`
	Textures ModelAssetMatch `json:"textures"`
	// ReferenceScanBytes bounds how much of the OBJ and material library is
	// read to find the references.
	ReferenceScanBytes int64 `json:"reference_scan_bytes"`
	// LibraryStatement is the OBJ line keyword that names the material
	// library file.
	LibraryStatement string `json:"library_statement"`
	// TextureBindings pair a saved texture (by the last dotted segment of
	// its variant) with the material statements that reference that kind of
	// texture.
	TextureBindings       []ModelTextureBinding `json:"texture_bindings"`
	MaterialFileExtension string                `json:"material_file_extension"`
	// ConvertedRoles and ConvertedProviders identify an OBJ that came out of a
	// provider's format conversion (asset role, and the provider of the Task
	// that produced it). Such an OBJ carries geometry only, so the README says
	// so when no material library or texture accompanies it. Both are empty
	// when the README has no such note.
	ConvertedRoles     []string `json:"converted_roles,omitempty"`
	ConvertedProviders []string `json:"converted_providers,omitempty"`
	// ConvertedOfferings are format-conversion Offerings whose OBJ result is
	// a conversion whatever its asset role (#330: Meshy Convert delivers its
	// files as ordinary models). The README note applies to them the same way.
	ConvertedOfferings []string `json:"converted_offerings,omitempty"`
}

type ModelTextureBinding struct {
	VariantKey string   `json:"variant_key"`
	Statements []string `json:"statements"`
}

// ModelArchiveReadmeSchema is the text of README.txt. {task_id}, {label},
// {path}, {reason} and {count} are substituted.
type ModelArchiveReadmeSchema struct {
	Filename              string `json:"filename"`
	Title                 string `json:"title"`
	TaskLine              string `json:"task_line"`
	IncludedHeading       string `json:"included_heading"`
	IncludedLine          string `json:"included_line"`
	MissingHeading        string `json:"missing_heading"`
	MissingLine           string `json:"missing_line"`
	NoneIncluded          string `json:"none_included"`
	DependencyHeading     string `json:"dependency_heading"`
	DependencyMissingLine string `json:"dependency_missing_line"`
	DependencyLine        string `json:"dependency_line"`
	OtherHeading          string `json:"other_heading"`
	OtherLine             string `json:"other_line"`
	CompleteNote          string `json:"complete_note"`
	IncompleteNote        string `json:"incomplete_note"`
	// SameHeading and SameLine name the attachments the ZIP leaves out because
	// an included file has the same bytes (#293): {label} is the omitted slot,
	// {path} the entry that holds the bytes. They are declared together; without
	// them every attachment is packed.
	SameHeading string `json:"same_heading,omitempty"`
	SameLine    string `json:"same_line,omitempty"`
	// ConvertedObjNote is written, with {path} replaced by the OBJ path, when
	// the OBJ is a conversion result without material library or textures.
	ConvertedObjNote string `json:"converted_obj_note,omitempty"`
	// ConvertedObjPackageNote replaces ConvertedObjNote for a converted OBJ
	// that was delivered as a package (a media type the OBJ format maps to
	// its own extension). {path} is the package path and {count} the number
	// of files it actually holds, read from its directory; each file then
	// follows on a dependency_line.
	ConvertedObjPackageNote string `json:"converted_obj_package_note,omitempty"`
	// ConvertedObjReferenceNote replaces ConvertedObjNote for a converted OBJ
	// that names a material library the conversion never delivers (#330: the
	// Meshy Convert OBJ is a Blender export with "mtllib temp.mtl" and UVs).
	// {path} is the OBJ path and {references} the names it references; they
	// are then not listed as files the task failed to save.
	ConvertedObjReferenceNote string `json:"converted_obj_reference_note,omitempty"`
}

type ModelArchiveAuditSchema struct {
	Action       string                        `json:"action"`
	ResourceType string                        `json:"resource_type"`
	DetailFields ModelArchiveAuditDetailFields `json:"detail_fields"`
}

type ModelArchiveAuditDetailFields struct {
	TaskID  string `json:"task_id"`
	Entries string `json:"entries"`
	Bytes   string `json:"bytes"`
	Missing string `json:"missing"`
}

func cloneModelDelivery(source ModelDeliverySchema) ModelDeliverySchema {
	result := source
	result.Capabilities = append([]schemacontract.Capability(nil), source.Capabilities...)
	result.BlockedCapabilities = append([]schemacontract.Capability(nil), source.BlockedCapabilities...)
	result.Formats = make([]ModelFormatSchema, len(source.Formats))
	for index, format := range source.Formats {
		result.Formats[index] = format
		result.Formats[index].Matches = cloneModelMatches(format.Matches)
		if format.MediaTypeExtensions != nil {
			result.Formats[index].MediaTypeExtensions = make(map[string]string, len(format.MediaTypeExtensions))
			for mediaType, extension := range format.MediaTypeExtensions {
				result.Formats[index].MediaTypeExtensions[mediaType] = extension
			}
		}
	}
	result.Conversions = make([]ModelConversionSchema, len(source.Conversions))
	for index, conversion := range source.Conversions {
		result.Conversions[index] = conversion
		result.Conversions[index].Input = append(json.RawMessage(nil), conversion.Input...)
		result.Conversions[index].Provides = append([]string(nil), conversion.Provides...)
		result.Conversions[index].SourceFormats = append([]string(nil), conversion.SourceFormats...)
		result.Conversions[index].FormatValues = make(map[string]string, len(conversion.FormatValues))
		for format, value := range conversion.FormatValues {
			result.Conversions[index].FormatValues[format] = value
		}
		if conversion.MaxNativeAmount != nil {
			limit := *conversion.MaxNativeAmount
			result.Conversions[index].MaxNativeAmount = &limit
		}
	}
	result.AutoCompletion.SourceCapabilities = append([]schemacontract.Capability(nil), source.AutoCompletion.SourceCapabilities...)
	result.AutoCompletion.RouteOrder = append([]string(nil), source.AutoCompletion.RouteOrder...)
	result.AutoCompletion.MaxNativeAmountsPerTask = append([]ModelDeliveryAmountLimit(nil), source.AutoCompletion.MaxNativeAmountsPerTask...)
	archive := &result.Archive
	archive.MediaTypeExtensions = make(map[string]string, len(source.Archive.MediaTypeExtensions))
	for mediaType, extension := range source.Archive.MediaTypeExtensions {
		archive.MediaTypeExtensions[mediaType] = extension
	}
	archive.StoredMediaTypes = append([]string(nil), source.Archive.StoredMediaTypes...)
	archive.ObjPackage.ConvertedRoles = append([]string(nil), source.Archive.ObjPackage.ConvertedRoles...)
	archive.ObjPackage.ConvertedProviders = append([]string(nil), source.Archive.ObjPackage.ConvertedProviders...)
	archive.ObjPackage.ConvertedOfferings = append([]string(nil), source.Archive.ObjPackage.ConvertedOfferings...)
	archive.ObjPackage.Material = cloneModelMatch(source.Archive.ObjPackage.Material)
	archive.ObjPackage.Textures = cloneModelMatch(source.Archive.ObjPackage.Textures)
	archive.ObjPackage.TextureBindings = make([]ModelTextureBinding, len(source.Archive.ObjPackage.TextureBindings))
	for index, binding := range source.Archive.ObjPackage.TextureBindings {
		archive.ObjPackage.TextureBindings[index] = ModelTextureBinding{
			VariantKey: binding.VariantKey,
			Statements: append([]string(nil), binding.Statements...),
		}
	}
	return result
}

func cloneModelMatches(source []ModelAssetMatch) []ModelAssetMatch {
	result := make([]ModelAssetMatch, len(source))
	for index, match := range source {
		result[index] = cloneModelMatch(match)
	}
	return result
}

func cloneModelMatch(source ModelAssetMatch) ModelAssetMatch {
	return ModelAssetMatch{
		Roles:           append([]string(nil), source.Roles...),
		Variants:        append([]string(nil), source.Variants...),
		VariantPrefixes: append([]string(nil), source.VariantPrefixes...),
		MediaTypes:      append([]string(nil), source.MediaTypes...),
	}
}

// validateModelDelivery checks internal consistency. References to
// Offerings are checked by the Catalog loader, which knows the Offerings.
func validateModelDelivery(schema ApplicationSchema) error {
	delivery := schema.ModelDelivery
	if delivery.Disabled() {
		// Historical and minimal Product Schemas do not declare the block;
		// the coverage, completion and ZIP routes are then not served.
		return nil
	}
	if len(delivery.Capabilities) == 0 || len(delivery.Formats) == 0 {
		return fmt.Errorf("capabilities 与 formats 不能为空")
	}
	known := map[schemacontract.Capability]struct{}{}
	for _, capability := range schema.Capabilities {
		known[capability.ID] = struct{}{}
	}
	for _, capability := range append(append([]schemacontract.Capability(nil), delivery.Capabilities...), delivery.BlockedCapabilities...) {
		if _, exists := known[capability]; !exists {
			return fmt.Errorf("引用了未知 capability %q", capability)
		}
	}
	formats := map[string]struct{}{}
	directories := map[string]struct{}{}
	for index, format := range delivery.Formats {
		if strings.TrimSpace(format.ID) == "" || strings.TrimSpace(format.Label) == "" ||
			!strings.HasPrefix(format.Extension, ".") || strings.TrimSpace(format.Directory) == "" ||
			len(format.Matches) == 0 {
			return fmt.Errorf("formats[%d] 不完整", index)
		}
		if _, exists := formats[format.ID]; exists {
			return fmt.Errorf("format %q 重复", format.ID)
		}
		if mediaType, _, err := mime.ParseMediaType(format.DownloadMediaType); err != nil || mediaType != format.DownloadMediaType || !strings.Contains(mediaType, "/") {
			return fmt.Errorf("format %q 的 download_media_type 无效", format.ID)
		}
		if _, exists := directories[format.Directory]; exists {
			return fmt.Errorf("format directory %q 重复", format.Directory)
		}
		formats[format.ID] = struct{}{}
		directories[format.Directory] = struct{}{}
		for _, match := range format.Matches {
			if len(match.Roles) == 0 {
				return fmt.Errorf("format %q 的 match 缺少 roles", format.ID)
			}
			// 前缀匹配只属于归档里按名字归位的依赖文件
			// （archive.obj_package.textures.variant_prefixes）：format 的 match
			// 回答的是"这个已落盘文件是哪个格式"，而待交付槽位
			// （ModelDeliverySchema.PendingFormats）按 role + variant 精确选中
			// 格式，聚合（variant_prefix）槽位不映射任何格式——它一次交付该
			// 前缀下的多个变体。format 一旦声明 variant_prefixes，一个 pending
			// 的聚合槽位就会把它前缀下的格式全部标成 converting（挡掉本可
			// 用的路线），因此交付声明不接受这个组合。
			if len(match.VariantPrefixes) > 0 {
				return fmt.Errorf("format %q 的 match 不能声明 variant_prefixes：聚合（variant_prefix）槽位不映射任何格式", format.ID)
			}
		}
		for mediaType, extension := range format.MediaTypeExtensions {
			if mediaType != strings.ToLower(mediaType) || !strings.Contains(mediaType, "/") || !strings.HasPrefix(extension, ".") || strings.ContainsAny(extension, "/\\") {
				return fmt.Errorf("format %q 的 media_type_extensions 无效", format.ID)
			}
		}
	}
	for index, conversion := range delivery.Conversions {
		if strings.TrimSpace(conversion.OfferingID) == "" || len(conversion.SourceFormats) == 0 {
			return fmt.Errorf("conversions[%d] 不完整", index)
		}
		if len(conversion.Provides) == 0 && len(conversion.FormatValues) == 0 {
			return fmt.Errorf("conversions[%d] 没有声明可提供的格式", index)
		}
		if len(conversion.FormatValues) > 0 && strings.TrimSpace(conversion.FormatParameter) == "" {
			return fmt.Errorf("conversions[%d] 声明 format_values 时必须声明 format_parameter", index)
		}
		for _, format := range append(append([]string(nil), conversion.Provides...), conversion.SourceFormats...) {
			if _, exists := formats[format]; !exists {
				return fmt.Errorf("conversions[%d] 引用了未知 format %q", index, format)
			}
		}
		for format := range conversion.FormatValues {
			if _, exists := formats[format]; !exists {
				return fmt.Errorf("conversions[%d] 引用了未知 format %q", index, format)
			}
		}
		if len(conversion.Input) > 0 {
			var input map[string]json.RawMessage
			if json.Unmarshal(conversion.Input, &input) != nil || input == nil {
				return fmt.Errorf("conversions[%d].input 必须是 JSON 对象", index)
			}
		}
		switch conversion.Auto {
		case "", ConversionAutoFree, ConversionAutoPaid:
		default:
			return fmt.Errorf("conversions[%d].auto 只能是 %q 或 %q", index, ConversionAutoFree, ConversionAutoPaid)
		}
		if conversion.Auto != ConversionAutoPaid && (conversion.MaxCredits != 0 || conversion.MaxNativeAmount != nil) {
			return fmt.Errorf("conversions[%d] 的 max_credits 与 max_native_amount 只对 auto=%q 的路线有意义", index, ConversionAutoPaid)
		}
		if conversion.Auto == ConversionAutoPaid {
			if conversion.MaxCredits < 0 || (conversion.MaxCredits == 0) == (conversion.MaxNativeAmount == nil) {
				return fmt.Errorf("conversions[%d] 声明 auto=%q 时必须声明 max_credits（旧积分）或 max_native_amount（供应商单位），且只能声明一个", index, ConversionAutoPaid)
			}
			if conversion.MaxNativeAmount != nil {
				if err := conversion.MaxNativeAmount.validate(); err != nil {
					return fmt.Errorf("conversions[%d].max_native_amount: %w", index, err)
				}
			}
		}
		// A retired route is recognized by its fixed input and the formats
		// it provides; a per-format route has no single fingerprint.
		if conversion.Retired && (len(conversion.Provides) == 0 || len(conversion.FormatValues) > 0 || len(conversion.Input) == 0) {
			return fmt.Errorf("conversions[%d] 已退役的转换须以固定 input 与 provides 识别旧计划，不能按格式逐次转换", index)
		}
		if conversion.Retired && conversion.Auto != "" {
			return fmt.Errorf("conversions[%d] 已退役的转换不能作为自动补齐路线", index)
		}
	}
	if err := validateAutoCompletionShape(delivery); err != nil {
		return err
	}
	reasons := delivery.Reasons
	for name, text := range map[string]string{
		"no_route": reasons.NoRoute, "source_blocked": reasons.SourceBlocked,
		"source_incompatible":  reasons.SourceIncompatible,
		"offering_unavailable": reasons.OfferingUnavailable, "asset_unreadable": reasons.AssetUnreadable,
		"not_converted": reasons.NotConverted, "converting": reasons.Converting,
		"conversion_incomplete": reasons.ConversionIncomplete,
		"conversion_failed":     reasons.ConversionFailed, "source_expired": reasons.SourceExpired,
		"source_too_large": reasons.SourceTooLarge,
	} {
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("reasons.%s 不能为空", name)
		}
	}
	if template := delivery.DownloadFilenameTemplate; template != "" &&
		(!strings.Contains(template, "{task_id}") || !strings.Contains(template, "{extension}") || strings.ContainsAny(template, "/\\\"';")) {
		return fmt.Errorf("download_filename_template 需要 {task_id} 与 {extension}，且不能含路径分隔符或引号")
	}
	archive := delivery.Archive
	if !strings.Contains(archive.FilenameTemplate, "{task_id}") || strings.TrimSpace(archive.MediaType) == "" ||
		strings.TrimSpace(archive.FileBasename) == "" || strings.TrimSpace(archive.OtherDirectory) == "" ||
		archive.MaxEntries <= 0 || archive.MaxBytes <= 0 {
		return fmt.Errorf("archive 不完整")
	}
	if _, exists := directories[archive.OtherDirectory]; exists {
		return fmt.Errorf("archive.other_directory 与 format directory 冲突")
	}
	object := archive.ObjPackage
	if _, exists := formats[object.FormatID]; !exists || len(object.Material.Roles) == 0 ||
		len(object.Textures.Roles) == 0 || object.ReferenceScanBytes <= 0 ||
		strings.TrimSpace(object.LibraryStatement) == "" || !strings.HasPrefix(object.MaterialFileExtension, ".") {
		return fmt.Errorf("archive.obj_package 不完整")
	}
	if len(object.ConvertedOfferings) > 0 && (archive.Readme.ConvertedObjNote == "" || archive.Readme.ConvertedObjReferenceNote == "") {
		return fmt.Errorf("archive.obj_package.converted_offerings 需要 readme.converted_obj_note 与 converted_obj_reference_note")
	}
	if note := archive.Readme.ConvertedObjReferenceNote; note != "" && (!strings.Contains(note, "{path}") || !strings.Contains(note, "{references}") || archive.Readme.ConvertedObjNote == "") {
		return fmt.Errorf("archive.readme.converted_obj_reference_note 需要 {path} 与 {references}，并同时声明 converted_obj_note")
	}
	if note := archive.Readme.ConvertedObjNote; note != "" || len(object.ConvertedRoles) > 0 || len(object.ConvertedProviders) > 0 {
		if !strings.Contains(note, "{path}") || len(object.ConvertedRoles) == 0 || len(object.ConvertedProviders) == 0 {
			return fmt.Errorf("archive.readme.converted_obj_note 需要 {path}，并同时声明 obj_package.converted_roles 与 converted_providers")
		}
	}
	if note := archive.Readme.ConvertedObjPackageNote; note != "" {
		if !strings.Contains(note, "{path}") || !strings.Contains(note, "{count}") || len(object.ConvertedRoles) == 0 || len(object.ConvertedProviders) == 0 {
			return fmt.Errorf("archive.readme.converted_obj_package_note 需要 {path} 与 {count}，并同时声明 obj_package.converted_roles 与 converted_providers")
		}
	}
	readme := archive.Readme
	if strings.TrimSpace(readme.Filename) == "" || strings.Contains(readme.Filename, "/") ||
		strings.TrimSpace(readme.Title) == "" || !strings.Contains(readme.TaskLine, "{task_id}") ||
		!strings.Contains(readme.IncludedLine, "{label}") || !strings.Contains(readme.IncludedLine, "{path}") ||
		!strings.Contains(readme.MissingLine, "{label}") || !strings.Contains(readme.MissingLine, "{reason}") ||
		!strings.Contains(readme.DependencyLine, "{path}") || !strings.Contains(readme.DependencyMissingLine, "{path}") || !strings.Contains(readme.OtherLine, "{path}") ||
		strings.TrimSpace(readme.IncludedHeading) == "" || strings.TrimSpace(readme.MissingHeading) == "" ||
		strings.TrimSpace(readme.NoneIncluded) == "" || strings.TrimSpace(readme.DependencyHeading) == "" ||
		strings.TrimSpace(readme.OtherHeading) == "" || strings.TrimSpace(readme.CompleteNote) == "" ||
		strings.TrimSpace(readme.IncompleteNote) == "" {
		return fmt.Errorf("archive.readme 不完整")
	}
	if heading, line := strings.TrimSpace(readme.SameHeading), strings.TrimSpace(readme.SameLine); (heading == "") != (line == "") ||
		(line != "" && (!strings.Contains(line, "{label}") || !strings.Contains(line, "{path}"))) {
		return fmt.Errorf("archive.readme.same_heading 与 same_line 须同时声明，same_line 需要 {label} 与 {path}")
	}
	audit := archive.Audit
	if strings.TrimSpace(audit.Action) == "" || strings.TrimSpace(audit.ResourceType) == "" ||
		audit.DetailFields.TaskID == "" || audit.DetailFields.Entries == "" ||
		audit.DetailFields.Bytes == "" || audit.DetailFields.Missing == "" {
		return fmt.Errorf("archive.audit 不完整")
	}
	auditActions := map[string]struct{}{}
	for _, action := range schema.AuditActions {
		auditActions[action.Value] = struct{}{}
	}
	if _, exists := auditActions[audit.Action]; !exists {
		return fmt.Errorf("archive.audit.action 引用了未知 audit action %q", audit.Action)
	}
	return nil
}

// validateAutoCompletionShape checks the automatic completion block against
// the declarations it names, before the Offerings are loaded: the capabilities
// must be delivery capabilities, the route order must name every automatic
// conversion exactly once, and an enabled block must carry usable bounds.
func validateAutoCompletionShape(delivery ModelDeliverySchema) error {
	auto := delivery.AutoCompletion
	if len(auto.RouteOrder) == 0 && len(auto.SourceCapabilities) == 0 {
		return nil
	}
	declared := map[schemacontract.Capability]struct{}{}
	for _, capability := range delivery.Capabilities {
		declared[capability] = struct{}{}
	}
	if len(auto.SourceCapabilities) == 0 {
		return fmt.Errorf("auto_completion.source_capabilities 不能为空")
	}
	for _, capability := range auto.SourceCapabilities {
		if _, exists := declared[capability]; !exists {
			return fmt.Errorf("auto_completion.source_capabilities 引用了未声明的 capability %q", capability)
		}
	}
	if len(auto.RouteOrder) == 0 {
		return fmt.Errorf("auto_completion.route_order 不能为空")
	}
	automatic := map[string]struct{}{}
	for _, conversion := range delivery.Conversions {
		if conversion.Auto != "" {
			automatic[conversion.OfferingID] = struct{}{}
		}
	}
	listed := map[string]struct{}{}
	for _, id := range auto.RouteOrder {
		if _, exists := listed[id]; exists {
			return fmt.Errorf("auto_completion.route_order 重复声明了 %q", id)
		}
		listed[id] = struct{}{}
		if _, exists := automatic[id]; !exists {
			return fmt.Errorf("auto_completion.route_order 的 %q 没有声明 auto", id)
		}
	}
	for id := range automatic {
		if _, exists := listed[id]; !exists {
			return fmt.Errorf("自动补齐路线 %q 没有出现在 auto_completion.route_order 里", id)
		}
	}
	if auto.ScanIntervalMilliseconds <= 0 || auto.MaxInflightPlans <= 0 || auto.DeadlineHours <= 0 {
		return fmt.Errorf("auto_completion 的扫描间隔、并发上限与截止时间必须为正数")
	}
	if auto.SlotWaitIntervalMilliseconds <= 0 || auto.SlotWaitIntervalMilliseconds > auto.ScanIntervalMilliseconds {
		return fmt.Errorf("auto_completion.slot_wait_interval_milliseconds 必须为正数且不大于扫描间隔")
	}
	if auto.MaxCreditsPerTask <= 0 || auto.MaxPaidRunsPerTask <= 0 {
		return fmt.Errorf("auto_completion 的单任务积分上限与付费次数上限必须为正数")
	}
	units := map[string]struct{}{}
	for index, limit := range auto.MaxNativeAmountsPerTask {
		if err := limit.validate(); err != nil {
			return fmt.Errorf("auto_completion.max_native_amounts_per_task[%d]: %w", index, err)
		}
		if _, exists := units[limit.Unit]; exists {
			return fmt.Errorf("auto_completion.max_native_amounts_per_task 重复声明了单位 %q", limit.Unit)
		}
		units[limit.Unit] = struct{}{}
	}
	return nil
}

// validateModelDeliveryAutoCompletion checks every automatic route against the
// loaded Offerings and against the session approval policy: a free route must
// cost nothing, a paid one must carry a bound its Offering fits under, neither
// may be a capability a person must approve by hand, and both must take a
// saved model file as the source (the platform converts the files it has, not
// the Provider's original task).
func validateModelDeliveryAutoCompletion(
	schema ApplicationSchema,
	offerings map[schemacontract.OfferingID]schemacontract.Offering,
) error {
	delivery := schema.ModelDelivery
	if !delivery.AutoCompletion.Enabled() {
		return nil
	}
	manual := map[schemacontract.Capability]struct{}{}
	for _, capability := range schema.Chat.ApprovalPolicy.ManualApprovalCapabilities {
		manual[capability] = struct{}{}
	}
	for index, conversion := range delivery.Conversions {
		if conversion.Auto == "" {
			continue
		}
		offering, exists := offerings[schemacontract.OfferingID(conversion.OfferingID)]
		if !exists {
			continue // reported by validateModelDeliveryOfferings
		}
		if _, blocked := manual[offering.Capability]; blocked {
			return fmt.Errorf("conversions[%d] 的 Offering %q 属于人工批准清单，不能作为自动补齐路线", index, conversion.OfferingID)
		}
		if !offering.AcceptsSavedModelSource() {
			return fmt.Errorf("conversions[%d] 的 Offering %q 不接受已保存的文件作为来源", index, conversion.OfferingID)
		}
		switch conversion.Auto {
		case ConversionAutoFree:
			// A free route must cost nothing. The legacy estimate alone is not
			// enough: an Offering priced in native units (NativePricing) reports
			// HighestEstimatedCredits()==0 while still charging, and the
			// automatic completion would treat it as free and never count it
			// against the per-Task paid ceiling (#478).
			if offering.HighestEstimatedCredits() != 0 {
				return fmt.Errorf("conversions[%d] 声明 auto=%q，但 Offering %q 的估价不是 0", index, ConversionAutoFree, conversion.OfferingID)
			}
			if offering.NativePricing != nil {
				return fmt.Errorf("conversions[%d] 声明 auto=%q，但 Offering %q 按原生计价（native_pricing），不能作为免费自动补齐路线", index, ConversionAutoFree, conversion.OfferingID)
			}
		case ConversionAutoPaid:
			if offering.NativePricing != nil {
				if err := validateNativeAutoRoute(delivery.AutoCompletion, conversion, offering); err != nil {
					return fmt.Errorf("conversions[%d]: %w", index, err)
				}
				continue
			}
			if conversion.MaxNativeAmount != nil {
				return fmt.Errorf("conversions[%d] 声明了 max_native_amount，但 Offering %q 仍按旧积分估价，须声明 max_credits",
					index, conversion.OfferingID)
			}
			if bound := offering.HighestEstimatedCredits(); bound <= 0 || bound > conversion.MaxCredits {
				return fmt.Errorf(
					"conversions[%d] 的 max_credits=%d 没有覆盖 Offering %q 的估价上界 %d",
					index, conversion.MaxCredits, conversion.OfferingID, bound)
			}
		}
	}
	return nil
}

// validateNativeAutoRoute requires a paid route priced in a supplier's unit to
// be bounded in that same unit, per run and per task, and its Offering's highest
// price to fit under the bound (#1081).
func validateNativeAutoRoute(
	auto ModelDeliveryAutoCompletionSchema,
	conversion ModelConversionSchema,
	offering schemacontract.Offering,
) error {
	unit := offering.NativePricing.Unit
	if conversion.MaxNativeAmount == nil || conversion.MaxNativeAmount.Unit != unit {
		return fmt.Errorf("Offering %q 按 %s 计价，自动补齐路线必须用同一单位声明 max_native_amount", conversion.OfferingID, unit)
	}
	if _, declared := auto.NativeLimit(unit); !declared {
		return fmt.Errorf("Offering %q 按 %s 计价，auto_completion.max_native_amounts_per_task 必须声明该单位的单任务上限", conversion.OfferingID, unit)
	}
	quote, err := offering.UpperNativeQuote()
	if err != nil {
		return fmt.Errorf("Offering %q 的报价上界: %w", conversion.OfferingID, err)
	}
	bound, err := schemacontract.ParseNativeAmount(quote.TotalAmount)
	if err != nil {
		return fmt.Errorf("Offering %q 的报价上界: %w", conversion.OfferingID, err)
	}
	if limit, _ := conversion.MaxNativeAmount.micros(); bound <= 0 || bound > limit {
		return fmt.Errorf("max_native_amount=%s %s 没有覆盖 Offering %q 的报价上界 %s",
			conversion.MaxNativeAmount.Amount, unit, conversion.OfferingID, quote.TotalAmount)
	}
	return nil
}

// NativeRunLimit is the route's bound of one run in a supplier unit, in
// millionths; false means the route is not bounded in that unit.
func (conversion ModelConversionSchema) NativeRunLimit(unit string) (int64, bool) {
	if conversion.MaxNativeAmount == nil || conversion.MaxNativeAmount.Unit != unit {
		return 0, false
	}
	return conversion.MaxNativeAmount.micros()
}

// validateModelDeliveryOfferings checks every conversion against the loaded
// Offerings: it must be a processing Offering and, when it converts one
// format per run, must declare the format parameter with those values.
func validateModelDeliveryOfferings(
	delivery ModelDeliverySchema,
	offerings map[schemacontract.OfferingID]schemacontract.Offering,
) error {
	for index, conversion := range delivery.Conversions {
		offering, exists := offerings[schemacontract.OfferingID(conversion.OfferingID)]
		if !exists {
			return fmt.Errorf("conversions[%d] 引用了未知 Offering %q", index, conversion.OfferingID)
		}
		if offering.Domain != schemacontract.DomainProcessing {
			return fmt.Errorf("conversions[%d] 的 Offering %q 不是处理类 Offering", index, conversion.OfferingID)
		}
		var input map[string]json.RawMessage
		if len(conversion.Input) > 0 {
			_ = json.Unmarshal(conversion.Input, &input)
		}
		parameters := map[string]schemacontract.Parameter{}
		for _, parameter := range offering.Parameters {
			parameters[parameter.Name] = parameter
		}
		if conversion.Retired {
			// Never sent: it only names what old plans froze.
			continue
		}
		for name := range input {
			if _, declared := parameters[name]; !declared {
				return fmt.Errorf("conversions[%d].input 的参数 %q 未在 Offering %q 声明", index, name, conversion.OfferingID)
			}
		}
		if len(conversion.FormatValues) == 0 {
			continue
		}
		parameter, declared := parameters[conversion.FormatParameter]
		if !declared {
			return fmt.Errorf("conversions[%d].format_parameter %q 未在 Offering %q 声明", index, conversion.FormatParameter, conversion.OfferingID)
		}
		options := map[string]struct{}{}
		for _, option := range parameter.Options {
			options[option.Value] = struct{}{}
		}
		for format, value := range conversion.FormatValues {
			if _, exists := options[value]; !exists {
				return fmt.Errorf("conversions[%d].format_values[%s]=%q 不是 Offering %q 的选项", index, format, value, conversion.OfferingID)
			}
		}
	}
	return nil
}

// validateConvertedObjOfferings checks that every Offering named as producing
// converted OBJ files exists and is a format conversion.
func validateConvertedObjOfferings(
	delivery ModelDeliverySchema,
	offerings map[schemacontract.OfferingID]schemacontract.Offering,
) error {
	for _, id := range delivery.Archive.ObjPackage.ConvertedOfferings {
		offering, exists := offerings[schemacontract.OfferingID(id)]
		if !exists || offering.Capability != schemacontract.FormatConversion {
			return fmt.Errorf("archive.obj_package.converted_offerings 引用了未知或非格式转换的 Offering %q", id)
		}
	}
	return nil
}

// matches reports whether role and variant are selected, without the media
// type. A resource slot that has not delivered has no saved bytes and
// therefore no media type (#459); every other use compares all three.
func (match ModelAssetMatch) matchesVariant(role, variant string) bool {
	if !slices.Contains(match.Roles, role) {
		return false
	}
	if len(match.Variants) == 0 && len(match.VariantPrefixes) == 0 {
		return true
	}
	matched := slices.ContainsFunc(match.Variants, func(candidate string) bool { return strings.EqualFold(candidate, variant) })
	return matched || slices.ContainsFunc(match.VariantPrefixes, func(prefix string) bool {
		return prefix != "" && len(variant) >= len(prefix) && strings.EqualFold(variant[:len(prefix)], prefix)
	})
}

// Matches reports whether a saved file of role, variant and media type is one
// this match selects (roles, then variants or variant prefixes, then media
// types; each list empty means any). Comparisons ignore case.
func (match ModelAssetMatch) Matches(role, variant, mediaType string) bool {
	if !match.matchesVariant(role, variant) {
		return false
	}
	return len(match.MediaTypes) == 0 || slices.ContainsFunc(match.MediaTypes, func(candidate string) bool { return strings.EqualFold(candidate, mediaType) })
}

// PendingFormats names every target format a post-success resource slot is
// going to deliver (#459): all formats, in the Schema's presentation order,
// whose matches select the slot's role and variant.
//
// A pending slot has no saved bytes, so the matches' media types cannot be
// compared and are left out: which container the slot fills is decided by the
// role and variant the Offering froze. One slot can select several formats when
// a Provider names one container for two of them (Tripo's converted.gltf is a
// self-contained GLB and also the glTF container, #293): the saved file lands
// as whichever media type the Provider used, and only FormatOf can tell the two
// apart once the bytes exist. So every matching format counts as pending until
// the slot reaches a terminal state, instead of the first one in presentation
// order: naming one would leave the others unguarded, which is exactly the
// duplicate paid run this projection exists to prevent. An aggregate slot
// (variant_prefix) maps to no format, because it stands for several formats at
// once; validateModelDelivery refuses a format whose matches declare
// variant_prefixes so that no prefix slot can select one (#473).
func (schema ModelDeliverySchema) PendingFormats(role, variant string) []string {
	formats := make([]string, 0, 2)
	for _, format := range schema.Formats {
		for _, match := range format.Matches {
			if match.matchesVariant(role, variant) {
				formats = append(formats, format.ID)
				break
			}
		}
	}
	return formats
}

// FormatOf is the public format ID of a saved file (#326): the first format
// whose matches select it, else the format the archive's media type table
// names for its media type. A Provider's own result field names (such as
// rigged_character_glb_url) never reach a person or the Agent; a file of no
// known format has none.
// FormatLabelOf is the public name of that format ("GLB"), for a person to
// read where a file is listed (#327).
func (schema ModelDeliverySchema) FormatLabelOf(role, variant, mediaType string) (string, bool) {
	id, ok := schema.FormatOf(role, variant, mediaType)
	if !ok {
		return "", false
	}
	for _, format := range schema.Formats {
		if format.ID == id && format.Label != "" {
			return format.Label, true
		}
	}
	return "", false
}

// DownloadMediaTypeOf is the Content-Type a single download of a saved file
// answers with (#330): the download_media_type of the first format whose
// matches select it, so an OBJ the host's mime table called
// application/x-tgif is served as model/obj. A packaged variant (a saved type
// the format lists in media_type_extensions, e.g. an OBJ ZIP) keeps its own
// type. A file of no format, or of a format without a download type, is not
// named. It is the only place the delivered type of a saved file is decided:
// the download route and every public asset projection read it (#622).
func (schema ModelDeliverySchema) DownloadMediaTypeOf(role, variant, mediaType string) (string, bool) {
	for _, format := range schema.Formats {
		matched := false
		for _, match := range format.Matches {
			if match.Matches(role, variant, mediaType) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		saved := strings.ToLower(strings.TrimSpace(strings.Split(mediaType, ";")[0]))
		if _, packaged := format.MediaTypeExtensions[saved]; packaged {
			return saved, true
		}
		if format.DownloadMediaType == "" {
			return "", false
		}
		return format.DownloadMediaType, true
	}
	return "", false
}

// PublicMediaTypeOf is the media type a public projection lists for a saved
// file (#622): the type its download answers with, or the saved label for a
// file the download serves as saved (images, material libraries, reports).
func (schema ModelDeliverySchema) PublicMediaTypeOf(role, variant, mediaType string) string {
	if declared, ok := schema.DownloadMediaTypeOf(role, variant, mediaType); ok {
		return declared
	}
	return mediaType
}

func (schema ModelDeliverySchema) FormatOf(role, variant, mediaType string) (string, bool) {
	for _, format := range schema.Formats {
		for _, match := range format.Matches {
			if match.Matches(role, variant, mediaType) {
				return format.ID, true
			}
		}
	}
	extension := strings.TrimPrefix(schema.Archive.MediaTypeExtensions[strings.ToLower(mediaType)], ".")
	for _, format := range schema.Formats {
		if extension != "" && format.ID == extension {
			return format.ID, true
		}
	}
	return "", false
}
