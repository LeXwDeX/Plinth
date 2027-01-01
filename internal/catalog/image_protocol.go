package catalog

import (
	"encoding/json"
	"fmt"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

var wirePathPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*(\.(?:[a-zA-Z_][a-zA-Z_0-9]*|[0-9]+))*(\.\[\])?$`)

// multipartFieldPattern 限制 multipart 表单字段名：扁平字段或单层数组，
// 不允许 JSON 路径，避免同一 wire 契约出现两种解释。
var multipartFieldPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*(\[\])?$`)

func validateImageProtocol(offering schemacontract.Offering) error {
	if len(offering.ProviderOptions) == 0 {
		return nil
	}
	var protocol schemacontract.ImageProtocol
	if err := json.Unmarshal(offering.ProviderOptions, &protocol); err != nil {
		return err
	}
	// Other protocols retain their own schema validation.
	if len(protocol.RequestTemplate) == 0 {
		return nil
	}
	switch protocol.RequestEncoding {
	case "", "json", "multipart":
	default:
		return fmt.Errorf("图片请求编码 %q 无效", protocol.RequestEncoding)
	}
	endpoint, err := url.Parse(protocol.Endpoint)
	if err != nil || endpoint.IsAbs() || endpoint.Host != "" || endpoint.RawQuery != "" || endpoint.Fragment != "" || strings.HasPrefix(protocol.Endpoint, "/") || strings.HasPrefix(protocol.Endpoint, "../") || path.Clean(protocol.Endpoint) != protocol.Endpoint || protocol.Endpoint == "." || protocol.Endpoint == "" {
		return fmt.Errorf("图片接口必须是安全的相对路径")
	}
	var object map[string]any
	if err := json.Unmarshal(protocol.RequestTemplate, &object); err != nil || object == nil {
		return fmt.Errorf("图片请求模板必须是对象")
	}
	if protocol.AuthHeader != "" && protocol.AuthHeader != "Authorization" && protocol.AuthHeader != "x-goog-api-key" {
		return fmt.Errorf("图片认证 Header 无效")
	}
	if protocol.Response.ImagesPath != "" && (protocol.MaxResponseBytes <= 0 || protocol.Response.Role == "" || !strings.HasPrefix(protocol.Response.DefaultMediaType, "image/") || (protocol.Response.Base64Field == "" && protocol.Response.URLField == "")) {
		return fmt.Errorf("图片响应声明不完整")
	}
	for _, parameter := range offering.Parameters {
		name := parameter.WireName
		if name == "" {
			name = parameter.Name
		}
		if protocol.RequestEncoding == "multipart" {
			if !multipartFieldPattern.MatchString(name) {
				return fmt.Errorf("参数 %s 的 multipart 字段名无效", parameter.Name)
			}
			if parameter.Type == "asset" || parameter.Type == "asset-array" {
				if len(parameter.WireTemplate) > 0 {
					return fmt.Errorf("参数 %s 的 multipart 资产参数不支持 wire_template", parameter.Name)
				}
			} else if len(parameter.WireTemplate) > 0 {
				var value any
				if err := json.Unmarshal(parameter.WireTemplate, &value); err != nil {
					return fmt.Errorf("参数 %s 的 wire_template 无效", parameter.Name)
				}
				if _, scalar := value.(map[string]any); scalar {
					return fmt.Errorf("参数 %s 的 multipart wire_template 必须是标量", parameter.Name)
				}
				if _, list := value.([]any); list {
					return fmt.Errorf("参数 %s 的 multipart wire_template 必须是标量", parameter.Name)
				}
			}
		} else if !wirePathPattern.MatchString(name) {
			return fmt.Errorf("参数 %s 的 wire_name 无效", parameter.Name)
		}
		if (parameter.Type == "asset" || parameter.Type == "asset-array") && parameter.MaxBytes <= 0 {
			return fmt.Errorf("参数 %s 缺少资产大小限制", parameter.Name)
		}
		if len(parameter.WireTemplate) > 0 && !json.Valid(parameter.WireTemplate) {
			return fmt.Errorf("参数 %s 的 wire_template 无效", parameter.Name)
		}
	}
	if err := validatePromptWraps(offering, protocol.PromptWraps); err != nil {
		return err
	}
	if err := validateMaskComposite(offering, protocol); err != nil {
		return err
	}
	if err := validateMaskReference(offering, protocol); err != nil {
		return err
	}
	if protocol.RequestEncoding == "multipart" {
		for field, value := range object {
			if !multipartFieldPattern.MatchString(field) {
				return fmt.Errorf("multipart 请求模板字段 %q 无效", field)
			}
			switch value.(type) {
			case map[string]any, []any:
				return fmt.Errorf("multipart 请求模板字段 %q 必须是标量", field)
			}
		}
	}
	return nil
}

// validateMaskComposite checks the mask_composite of an image protocol (#1107):
// the Offering has exactly one reference-image and one mask picture parameter,
// the reference declares alpha_flatten (its colour is the backdrop to restore,
// its max_pixels the decode bound), and the pictures come back inline.
func validateMaskComposite(offering schemacontract.Offering, protocol schemacontract.ImageProtocol) error {
	declaration := protocol.MaskComposite
	if declaration == nil {
		return nil
	}
	references, masks, flattened := 0, 0, false
	for _, parameter := range offering.Parameters {
		picture := parameter.Type == "asset" || parameter.Type == "asset-array"
		switch {
		case picture && parameter.Semantic == schemacontract.SemanticReferenceImage:
			references++
			flattened = parameter.AlphaFlatten != nil
		case picture && parameter.Semantic == schemacontract.SemanticMask:
			masks++
		}
	}
	if references != 1 || masks != 1 {
		return fmt.Errorf("mask_composite 需要恰好一个 semantic=reference-image 和一个 semantic=mask 的图片参数")
	}
	if !flattened {
		return fmt.Errorf("mask_composite 需要参考图参数声明 alpha_flatten")
	}
	if declaration.BackgroundTolerance < 1 || declaration.BackgroundTolerance > 255 {
		return fmt.Errorf("mask_composite.background_tolerance 必须在 1 到 255 之间")
	}
	if protocol.Response.ImagesPath == "" || protocol.Response.Base64Field == "" {
		return fmt.Errorf("mask_composite 需要响应声明 base64_field")
	}
	return nil
}

// validateMaskReference checks the mask_reference of an image protocol (#1483):
// a JSON request whose references are a list the mask can be put into, the
// composition that keeps what was not selected, a wrap that tells the model what
// the mask is, an output size to ask for, and the texts that number the pictures.
func validateMaskReference(offering schemacontract.Offering, protocol schemacontract.ImageProtocol) error {
	declaration := protocol.MaskReference
	if declaration == nil {
		return nil
	}
	if protocol.MaskComposite == nil || protocol.RequestEncoding == "multipart" {
		return fmt.Errorf("mask_reference 需要 JSON 请求并声明 mask_composite")
	}
	mask, listed, sized := "", false, false
	for _, parameter := range offering.Parameters {
		switch parameter.Semantic {
		case schemacontract.SemanticMask:
			mask = parameter.Name
		case schemacontract.SemanticReferenceImage:
			listed = parameter.Type == "asset-array" && declaration.PictureMaxBytes >= parameter.MaxBytes
		case schemacontract.SemanticOutputSize:
			sized = sized || parameter.ImageSize != nil
		}
	}
	if !listed {
		return fmt.Errorf("mask_reference 需要参考图是图片数组，且 picture_max_bytes 不小于它的 max_bytes")
	}
	if !sized {
		return fmt.Errorf("mask_reference 需要输出尺寸参数声明 image_size")
	}
	if !slices.ContainsFunc(protocol.PromptWraps, func(wrap schemacontract.PromptWrap) bool {
		return wrap.When.Parameter == mask && wrap.When.Operator == "present"
	}) {
		return fmt.Errorf("mask_reference 需要一条带蒙版时生效的 prompt_wraps")
	}
	if strings.Count(declaration.NumberingTemplate, schemacontract.MaskNumberingItems) != 1 ||
		!strings.Contains(declaration.NumberingItemTemplate, schemacontract.MaskNumberingNumber) ||
		!strings.Contains(declaration.NumberingItemTemplate, schemacontract.MaskNumberingPosition) {
		return fmt.Errorf("mask_reference 的 numbering_template 必须含一次 {items}，numbering_item_template 必须含 {number} 与 {position}")
	}
	return nil
}

// validatePromptWraps checks the prompt_wraps of an image protocol (#687): the
// Offering has exactly one prompt parameter to wrap, every condition names a
// parameter of the Offering with a valid operator, and every template holds
// the {prompt} slot exactly once.
func validatePromptWraps(offering schemacontract.Offering, wraps []schemacontract.PromptWrap) error {
	if len(wraps) == 0 {
		return nil
	}
	prompts := 0
	for _, parameter := range offering.Parameters {
		if parameter.Semantic == schemacontract.SemanticPrompt && parameter.Type == "text" {
			prompts++
		}
	}
	if prompts != 1 {
		return fmt.Errorf("prompt_wraps 需要恰好一个 semantic=prompt 的文本参数")
	}
	for index, wrap := range wraps {
		if strings.Count(wrap.Template, schemacontract.PromptPlaceholder) != 1 {
			return fmt.Errorf("prompt_wraps[%d] 的 template 必须恰好包含一次 %s", index, schemacontract.PromptPlaceholder)
		}
		target, exists := offeringParameter(offering.Parameters, wrap.When.Parameter)
		if !exists {
			return fmt.Errorf("prompt_wraps[%d] 引用了未知参数 %q", index, wrap.When.Parameter)
		}
		if err := validateParameterCondition(wrap.When, target); err != nil {
			return fmt.Errorf("prompt_wraps[%d]: %w", index, err)
		}
	}
	return nil
}
