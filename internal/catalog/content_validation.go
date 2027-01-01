package catalog

// Public content and presentation configuration validation.
import (
	"errors"
	"fmt"
	"strings"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// validateCountForms enforces the project copy contract for localized count
// messages: every base message containing {count} declares `<key>_one` with
// the same placeholders, and every bundle keeps that pair. This is stricter
// than English grammar: a text whose wording does not change with the count
// repeats the same text in `_one`. It is not a general grammar classifier.
func validateCountForms(schema ApplicationSchema) error {
	countKeys := make([]string, 0)
	for key, value := range schema.Content.Messages {
		if strings.HasSuffix(key, "_one") || !strings.Contains(value, "{count}") {
			continue
		}
		one, exists := schema.Content.Messages[key+"_one"]
		if !exists || strings.TrimSpace(one) == "" {
			return fmt.Errorf("计数文案 %q 缺少单数形式 %q", key, key+"_one")
		}
		if !strings.Contains(one, "{count}") {
			return fmt.Errorf("单数文案 %q 缺少 {count}", key+"_one")
		}
		if !samePlaceholders(value, one) {
			return fmt.Errorf("计数文案 %q 与 %q 占位符不一致", key, key+"_one")
		}
		countKeys = append(countKeys, key)
	}
	for key, value := range schema.Content.Messages {
		if !strings.HasSuffix(key, "_one") || !strings.Contains(value, "{count}") {
			continue
		}
		base := strings.TrimSuffix(key, "_one")
		general, exists := schema.Content.Messages[base]
		if !exists {
			return fmt.Errorf("单数文案 %q 缺少一般形式 %q", key, base)
		}
		if !strings.Contains(general, "{count}") {
			return fmt.Errorf("单数文案 %q 的一般形式 %q 缺少 {count}", key, base)
		}
	}
	if schema.Localization == nil {
		return nil
	}
	for locale, bundle := range schema.Localization.Bundles {
		for _, key := range countKeys {
			translated, hasBase := bundle.Messages[key]
			translatedOne, hasOne := bundle.Messages[key+"_one"]
			if !hasBase && !hasOne {
				continue
			}
			if !hasBase || !hasOne {
				return fmt.Errorf("bundles.%s.messages 的计数文案 %q 必须同时声明 %q 与 %q", locale, key, key, key+"_one")
			}
			if !samePlaceholders(translated, translatedOne) {
				return fmt.Errorf("bundles.%s.messages 的 %q 与 %q 占位符不一致", locale, key, key+"_one")
			}
		}
	}
	return nil
}

func validateContent(schema ContentSchema) error {
	required := []string{
		"error.internal",
		"error.invalid_capability",
		"error.invalid_input",
		"error.unknown_offering",
		"error.no_offering",
		"error.idempotency_conflict",
		"error.idempotency_key_required",
		"error.not_found",
		"error.conflict",
		"error.unavailable",
		"error.invalid_json",
		"error.trailing_json",
		"error.required_parameter",
		"error.prompt_enhance_required",
		"error.prompt_enhance_failed",
		"error.provider_balance_failed",
		"error.task_parameters_encode",
		"error.task_not_found",
		"error.task_parameters_corrupt",
		"error.input_asset_service_unavailable",
		"error.multipart_required",
		"error.invalid_upload",
		"error.forbidden",
		"error.legacy_asset_missing_upload",
		"error.legacy_asset_upload_too_large",
		"error.legacy_asset_upload_failed",
		"error.legacy_asset_not_found",
		"error.legacy_asset_forbidden",
		"error.legacy_asset_get_failed",
		"error.legacy_task_delete_not_found",
		"error.legacy_task_delete_failed",
		"error.limit_positive",
		"error.after_nonnegative",
		"ui.header.menu_toggle",
		"ui.header.failures_show_title",
		"ui.header.failures_hide_title",
		"ui.header.failures_hidden",
		"ui.header.failures_visible",
		"ui.header.cache_count",
		"ui.header.cache_tooltip",
		"ui.header.cache_tooltip_details",
		"ui.header.cache_item",
		"ui.header.cache_task_id",
		"ui.header.unknown_task",
		"ui.header.unknown_task_id",
		"ui.header.unknown_asset",
		"ui.header.logout",
		"ui.header.logout_success",
		"ui.header.logout_failed",
		"ui.header.default_user_initial",
		"ui.asset.model",
		"ui.asset.texture",
		"ui.asset.animation",
		"ui.asset.result",
		"ui.workbench.prompt_section",
		"ui.workbench.parameters_section",
		"ui.workbench.enhance",
		"ui.workbench.regenerate",
		"ui.workbench.progress",
		"ui.workbench.task_id_prefix",
		"ui.workbench.not_found",
		"ui.workbench.result",
		"ui.workbench.prompt_required",
		"ui.workbench.enhance_prompt_required",
		"ui.workbench.enhance_failed",
		"ui.workbench.enhance_no_change",
		"ui.workbench.enhance_success",
		"ui.task_progress.retry_badge",
		"ui.task_progress.retry_imminent",
		"ui.task_progress.retry_seconds",
		"ui.task_progress.retry_minutes",
		"ui.task_progress.retry_hours",
		"ui.task_progress.percentage",
		"ui.text_to_image.description",
		"ui.text_to_image.positive_prompt_placeholder",
		"ui.text_to_image.positive_prompt_label",
		"ui.text_to_image.negative_prompt_placeholder",
		"ui.text_to_image.negative_prompt_label",
		"ui.text_to_image.generate",
		"ui.text_to_image.task_created",
		"ui.text_to_image.create_failed",
		"ui.text_to_image.empty",
		"behavior.image_to_image.multi_reference_prompt",
		"ui.image_to_image.description",
		"ui.image_to_image.reference_section",
		"ui.image_to_image.reference_description",
		"ui.image_to_image.reference_target",
		"ui.image_to_image.reference_style_suffix",
		"ui.image_to_image.reference_required",
		"ui.image_to_image.positive_prompt_placeholder",
		"ui.image_to_image.positive_prompt_label",
		"ui.image_to_image.negative_prompt_placeholder",
		"ui.image_to_image.negative_prompt_label",
		"ui.image_to_image.convert",
		"ui.image_to_image.reconvert",
		"ui.image_to_image.task_created",
		"ui.image_to_image.create_failed",
		"ui.image_to_image.aspect_ratio_warning",
		"ui.image_to_image.result",
		"ui.image_to_image.empty",
		"ui.providers.load_failed",
		"ui.tasks.title",
		"ui.tasks.description",
		"ui.tasks.all",
		"ui.tasks.total_prefix",
		"ui.tasks.record_suffix",
		"ui.tasks.current_filter_prefix",
		"ui.tasks.search_placeholder",
		"ui.tasks.empty",
		"ui.pagination.previous",
		"ui.pagination.next",
		"ui.pagination.page_prefix",
		"ui.pagination.page_separator",
		"ui.pagination.page_suffix",
		"failure.invalid_input",
		"failure.authentication",
		"failure.rate_limited",
		"failure.transport",
		"failure.timed_out",
		"failure.rejected",
		"failure.insufficient_balance",
		"failure.credential_quota",
		"failure.upstream_unavailable",
		"failure.submission_unknown",
		"failure.integrity_failure",
		"failure.protocol",
		"failure.internal",
		"failure.source_expired",
		"failure.content_rejected",
		"failure.upstream_denied",
	}
	if len(schema.Messages) == 0 {
		return errors.New("messages 不能为空")
	}
	if strings.TrimSpace(schema.Brand.Title) == "" ||
		strings.TrimSpace(schema.Brand.MetadataTitle) == "" ||
		strings.TrimSpace(schema.Brand.MetadataDescription) == "" ||
		strings.TrimSpace(schema.Brand.VersionPrefix) == "" {
		return errors.New("brand 的 title 和 metadata 文本不能为空")
	}
	if strings.TrimSpace(schema.Service.ID) == "" ||
		strings.TrimSpace(schema.Service.Name) == "" ||
		strings.TrimSpace(schema.Service.Version) == "" {
		return errors.New("service 的 id、name 和 version 不能为空")
	}
	if strings.TrimSpace(schema.Home.Title) == "" ||
		strings.TrimSpace(schema.Home.Description) == "" ||
		len(schema.Home.Links) == 0 {
		return errors.New("home 的 title、description 和 links 不能为空")
	}
	homeLinks := map[string]struct{}{}
	for index, link := range schema.Home.Links {
		if !strings.HasPrefix(link.Href, "/") ||
			strings.TrimSpace(link.Label) == "" {
			return fmt.Errorf("home.links[%d] 的 href 和 label 无效", index)
		}
		if _, exists := homeLinks[link.Href]; exists {
			return fmt.Errorf("home link href 重复: %q", link.Href)
		}
		homeLinks[link.Href] = struct{}{}
	}
	if len(schema.Navigation) == 0 {
		return errors.New("navigation 不能为空")
	}
	navigationKeys := map[string]struct{}{}
	navigationHrefs := map[string]struct{}{}
	navigationOrders := map[int]struct{}{}
	for index, item := range schema.Navigation {
		if strings.TrimSpace(item.Key) == "" ||
			strings.TrimSpace(item.Label) == "" ||
			strings.TrimSpace(item.Icon) == "" ||
			!strings.HasPrefix(item.Href, "/") ||
			item.Order < 0 {
			return fmt.Errorf("navigation[%d] 的 key、label、href、icon 或 order 无效", index)
		}
		if item.Placement != "main" && item.Placement != "bottom" {
			return fmt.Errorf("navigation[%d].placement 无效: %q", index, item.Placement)
		}
		if _, exists := navigationKeys[item.Key]; exists {
			return fmt.Errorf("navigation key 重复: %q", item.Key)
		}
		if _, exists := navigationHrefs[item.Href]; exists {
			return fmt.Errorf("navigation href 重复: %q", item.Href)
		}
		if _, exists := navigationOrders[item.Order]; exists {
			return fmt.Errorf("navigation order 重复: %d", item.Order)
		}
		navigationKeys[item.Key] = struct{}{}
		navigationHrefs[item.Href] = struct{}{}
		navigationOrders[item.Order] = struct{}{}
	}
	if len(schema.AssetKinds) == 0 {
		return errors.New("asset_kinds 不能为空")
	}
	assetKinds := map[string]struct{}{}
	for index, item := range schema.AssetKinds {
		if strings.TrimSpace(item.Value) == "" ||
			strings.TrimSpace(item.Label) == "" {
			return fmt.Errorf("asset_kinds[%d] 的 value 和 label 不能为空", index)
		}
		if _, exists := assetKinds[item.Value]; exists {
			return fmt.Errorf("asset kind 重复: %q", item.Value)
		}
		assetKinds[item.Value] = struct{}{}
	}
	if len(schema.AssetKindPatterns) == 0 {
		return errors.New("asset_kind_patterns 不能为空")
	}
	assetKindPrefixes := map[string]struct{}{}
	for index, item := range schema.AssetKindPatterns {
		if strings.TrimSpace(item.Prefix) == "" ||
			strings.Contains(item.Prefix, ":") ||
			strings.TrimSpace(item.MessageKey) == "" {
			return fmt.Errorf(
				"asset_kind_patterns[%d] 的 prefix 或 message_key 无效",
				index,
			)
		}
		if _, exists := assetKindPrefixes[item.Prefix]; exists {
			return fmt.Errorf("asset kind pattern prefix 重复: %q", item.Prefix)
		}
		if strings.TrimSpace(schema.Messages[item.MessageKey]) == "" {
			return fmt.Errorf(
				"asset kind pattern %q 引用了不存在的 message %q",
				item.Prefix,
				item.MessageKey,
			)
		}
		assetKindPrefixes[item.Prefix] = struct{}{}
	}
	for key, value := range schema.Messages {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
			return errors.New("messages 的 key 和文本不能为空")
		}
	}
	for _, key := range required {
		if strings.TrimSpace(schema.Messages[key]) == "" {
			return fmt.Errorf("messages 缺少必需文本 %q", key)
		}
	}
	return nil
}

// unavailableNoticeMessages are the texts of the shared "unavailable" notice
// (#93, #94): a warning icon, "无法使用，<short reason>" inline, and the full
// explanation (the limit against the actual value, what upstream requires,
// what to do next) only in the hover hint. Each key carries exactly these
// placeholders in the default copy and in every bundle that translates it, so
// the frontend never assembles a reason or a remedy of its own.
var unavailableNoticeMessages = map[string][]string{
	"ui.unavailable.label":                                   {"reason"},
	"ui.workspace.processing.unavailable_reason.too_large":   {"limit"},
	"ui.workspace.processing.unavailable_reason.face_limit":  {"limit"},
	"ui.workspace.processing.unavailable_reason.media":       nil,
	"ui.workspace.processing.unavailable_reason.needs_task":  {"provider"},
	"ui.workspace.processing.unavailable_reason.expired":     nil,
	"ui.workspace.processing.unavailable_reason.blocked":     nil,
	"ui.workspace.processing.unavailable_reason.unavailable": nil,
	"ui.workspace.processing.source_refused":                 {"size", "reasons"},
	"ui.workspace.processing.source_refused_face_limit":      {"service", "limit", "faces"},
}

// queueNoticeMessages are the upstream queue notice texts (#131) and the system
// retry notice (#1309); the server fills {ahead}, {attempt} and {reason}, so
// each copy carries exactly these placeholders.
var queueNoticeMessages = map[string][]string{
	"task.queue_reason.upstream_queued":       nil,
	"task.queue_reason.upstream_queued_ahead": {"ahead"},
	"task.retry_notice":                       {"attempt", "reason"},
	"task.retry_reason.upstream_unavailable":  nil,
}

// taskNoticeMessages are the texts of a succeeded Task's notices (#284): the
// generic sentence, the one that lists positions ({inputs} is filled by the
// server from the item and separator texts), and the pieces of that list
// ({ordinal} is the 1-based position). Each copy carries exactly these
// placeholders in the default text and in every bundle, so no client composes a
// sentence of its own.
var taskNoticeMessages = map[string][]string{
	"task.notice.partial_inputs":       nil,
	"task.notice.partial_inputs_named": {"inputs"},
	"task.notice.input":                {"ordinal"},
	"task.notice.input_separator":      nil,
	// #1395: {formats} is filled from the formats the notice lists.
	"task.notice." + schemacontract.NoticeFormatsOversize:            nil,
	"task.notice." + schemacontract.NoticeFormatsOversize + "_named": {"formats"},
	// #1467: {limit} is the size limit the notice carries.
	"task.notice." + schemacontract.NoticeFormatsSourceOversize:            {"limit"},
	"task.notice." + schemacontract.NoticeFormatsSourceOversize + "_named": {"formats", "limit"},
}

// importReasonMessages are the texts of an import's refusals (#953), one per
// reason the converters can raise: failure.reason.import_<code>. A reason that
// names the file's format or an extension carries exactly {detail}.
func importReasonMessages() map[string][]string {
	table := map[string][]string{}
	for _, code := range schemacontract.ImportReasons() {
		if schemacontract.ImportReasonHasDetail(code) {
			table[schemacontract.ImportReasonKey(code)] = []string{"detail"}
		} else {
			table[schemacontract.ImportReasonKey(code)] = nil
		}
	}
	for _, code := range schemacontract.ImportNotices() {
		table["task.notice."+code] = nil
	}
	return table
}

// platformFailureReasonMessages are the kernel's own failure reasons that are
// no import refusal (#1169): plain sentences, no placeholders.
var platformFailureReasonMessages = map[string][]string{
	schemacontract.FailureReasonAdapterUnavailable:            nil,
	schemacontract.FailureReasonAdapterUnavailableAfterSubmit: nil,
	schemacontract.FailureReasonCanceledByUser:                nil,
	schemacontract.FailureReasonCanceledByUserMayCharge:       nil,
	schemacontract.FailureReasonModelTooLarge:                 nil,
}

func validateUnavailableNotices(schema ApplicationSchema) error {
	if err := validateMessagePlaceholders(schema, unavailableNoticeMessages); err != nil {
		return err
	}
	if err := validateMessagePlaceholders(schema, queueNoticeMessages); err != nil {
		return err
	}
	if err := validateMessagePlaceholders(schema, taskNoticeMessages); err != nil {
		return err
	}
	if err := validateMessagePlaceholders(schema, importReasonMessages()); err != nil {
		return err
	}
	if err := validateMessagePlaceholders(schema, platformFailureReasonMessages); err != nil {
		return err
	}
	return validateUnavailableReasons(schema)
}

// validateMessagePlaceholders checks that each declared message of table, in
// the default copy and every bundle, carries exactly its placeholders.
func validateMessagePlaceholders(schema ApplicationSchema, table map[string][]string) error {
	check := func(where, key, text string, want []string) error {
		// Presence is the default Catalog's contract (its tests assert every
		// key); a smaller custom Application may leave them out, but a declared
		// text must carry exactly its placeholders.
		if strings.TrimSpace(text) == "" {
			return nil
		}
		got := placeholderSet(text)
		if len(got) != len(want) {
			return fmt.Errorf("%s 的 %q 占位符须恰为 %v", where, key, want)
		}
		for _, name := range want {
			if !got[name] {
				return fmt.Errorf("%s 的 %q 占位符须恰为 %v", where, key, want)
			}
		}
		return nil
	}
	for key, want := range table {
		if err := check("content.messages", key, schema.Content.Messages[key], want); err != nil {
			return err
		}
		if schema.Localization == nil {
			continue
		}
		for locale, bundle := range schema.Localization.Bundles {
			if err := check("bundles."+locale+".messages", key, bundle.Messages[key], want); err != nil {
				return err
			}
		}
	}
	return nil
}

// unavailableReasonPrefixes name the short reasons of the shared notice (#94):
// the few words after "无法使用，" on the page, whose full explanation lives
// in the hover hint. A short reason is declared in the default copy and in
// every bundle, with the same placeholders, so no locale falls back to a long
// paragraph or to a reason the frontend made up.
var unavailableReasonPrefixes = []string{"ui.unavailable.reason.", "ui.workspace.processing.unavailable_reason."}

func isUnavailableReason(key string) bool {
	for _, prefix := range unavailableReasonPrefixes {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func validateUnavailableReasons(schema ApplicationSchema) error {
	same := func(a, b map[string]bool) bool {
		if len(a) != len(b) {
			return false
		}
		for name := range a {
			if !b[name] {
				return false
			}
		}
		return true
	}
	for key, text := range schema.Content.Messages {
		if !isUnavailableReason(key) {
			continue
		}
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("content.messages 的无法使用原因 %q 不能为空", key)
		}
		if schema.Localization == nil {
			continue
		}
		want := placeholderSet(text)
		for locale, bundle := range schema.Localization.Bundles {
			translated := bundle.Messages[key]
			if strings.TrimSpace(translated) == "" {
				return fmt.Errorf("bundles.%s.messages 缺少无法使用原因 %q", locale, key)
			}
			if !same(want, placeholderSet(translated)) {
				return fmt.Errorf("bundles.%s.messages 的 %q 占位符须与默认文案一致", locale, key)
			}
		}
	}
	if schema.Localization == nil {
		return nil
	}
	for locale, bundle := range schema.Localization.Bundles {
		for key := range bundle.Messages {
			if isUnavailableReason(key) && strings.TrimSpace(schema.Content.Messages[key]) == "" {
				return fmt.Errorf("bundles.%s.messages 的无法使用原因 %q 没有默认文案", locale, key)
			}
		}
	}
	return nil
}
