// Package imagewire projects validated Offering parameters into JSON wire bodies.
package imagewire

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/textproto"
	"sort"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/uploadname"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

type Protocol = generation.ImageProtocol

// EncodeMultipart 按 Offering 声明生成 multipart/form-data 请求体。
// 标量参数写为表单字段，资产参数写为文件分片，string-array 参数按元素顺序
// 重复写同名表单字段（空数组不写）；编码方式只来自 Schema，
// 不按模型或能力分支。request_template 字段先写（按名称排序）；与模板
// 字段同名的标量参数以自己的值顶替模板值并保持该字段的位置（参数缺席或
// 被 omit_when 省略时仍发模板值），其余参数按声明顺序随后写出（#279）。
// 返回的 reader 为管道，本地资产错误会中断写入并
// 通过 CloseWithError 传播，使 httpjson 在上游提交前失败。
// 每个文件分片的文件名在返回前按资产已核验的媒体类型确定；无可靠扩展名
// 的资产在此同步拒绝（错误包裹 uploadname.ErrNoReliableExtension），
// 调用方因此在任何派发许可或上游请求之前得知原因。超过 max_bytes 的资产、
// alpha_flatten 适用且像素超过声明上限的图片也在此同步拒绝（#801），返回带 Schema 文案、不可
// 重试的 invalid_input ProviderError，不再在管道里失败而被读成传输故障。
func EncodeMultipart(
	ctx context.Context,
	request generation.StartRequest,
	resolver generation.InputAssetResolver,
) (io.Reader, string, error) {
	var protocol Protocol
	if err := json.Unmarshal(request.Offering.ProviderOptions, &protocol); err != nil {
		return nil, "", err
	}
	if len(protocol.RequestTemplate) == 0 {
		return nil, "", fmt.Errorf("图片请求缺少当前协议模板")
	}
	var input map[string]any
	if err := json.Unmarshal(request.Input, &input); err != nil {
		return nil, "", err
	}
	if err := checkUploadFilenames(request, input); err != nil {
		return nil, "", err
	}
	if err := checkInputLimits(ctx, request.Offering, input, request.InputAssets, resolver); err != nil {
		return nil, "", err
	}
	reader, writer := io.Pipe()
	form := multipart.NewWriter(writer)
	contentType := form.FormDataContentType()
	go func() {
		writeErr := writeMultipartForm(ctx, form, request, input, resolver, protocol.PromptWraps)
		if closeErr := form.Close(); writeErr == nil {
			writeErr = closeErr
		}
		_ = writer.CloseWithError(writeErr)
	}()
	return reader, contentType, nil
}

func writeMultipartForm(
	ctx context.Context,
	form *multipart.Writer,
	request generation.StartRequest,
	input map[string]any,
	resolver generation.InputAssetResolver,
	wraps []schema.PromptWrap,
) error {
	var template map[string]any
	if err := json.Unmarshal(request.Offering.ProviderOptions, &struct {
		RequestTemplate *map[string]any `json:"request_template"`
	}{RequestTemplate: &template}); err != nil {
		return err
	}
	fields := make([]string, 0, len(template))
	for field := range template {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	// A scalar parameter whose wire name is a template field takes that field's
	// place, and its position in the body, with its own value: the JSON
	// projection (Build) already lets a parameter overwrite a template key, and
	// a fixed position keeps a Schema that turns a template field into a
	// parameter from reordering the request. The template value is what is sent
	// while the parameter is absent or omitted (omit_when).
	placed := map[string]bool{}
	for _, field := range fields {
		if p, ok := templateParameter(request.Offering, input, field); ok {
			text, err := scalarFieldText(p, input[p.Name])
			if err != nil {
				return err
			}
			text = wrapPrompt(p, input, wraps, text)
			if err := form.WriteField(field, text); err != nil {
				return err
			}
			placed[p.Name] = true
			continue
		}
		value := expand(template[field], map[string]any{"$model": request.Offering.ModelID})
		text, err := formScalar(value)
		if err != nil {
			return fmt.Errorf("请求模板字段 %s: %w", field, err)
		}
		if err := form.WriteField(field, text); err != nil {
			return err
		}
	}
	for _, p := range request.Offering.Parameters {
		value, exists := input[p.Name]
		if !exists || placed[p.Name] || p.Name == request.Offering.ExtraConsentParameter() || generation.ParameterOmitted(p, input) {
			continue
		}
		field := p.WireName
		if field == "" {
			field = p.Name
		}
		if p.Type == "asset" || p.Type == "asset-array" {
			assets := request.InputAssets[p.Name]
			if resolver == nil || len(assets) == 0 {
				return fmt.Errorf("参数 %s 缺少已解析资产", p.Name)
			}
			if p.MaxBytes <= 0 {
				return fmt.Errorf("参数 %s 缺少资产大小约束", p.Name)
			}
			if p.Type == "asset" && len(assets) > 1 {
				assets = assets[:1]
			}
			for index, asset := range assets {
				if p.AlphaFlatten != nil {
					data, err := readAsset(ctx, resolver, asset, p)
					if err != nil {
						return err
					}
					data, flat, err := flattenAlpha(request, data, asset, index, p, input)
					if err != nil {
						return err
					}
					if err := writeAssetPart(form, field, p, flat, bytes.NewReader(data)); err != nil {
						return err
					}
					continue
				}
				reader, err := resolver.Open(ctx, asset)
				if err != nil {
					return err
				}
				err = writeAssetPart(form, field, p, asset, reader)
				closeErr := reader.Close()
				if err != nil {
					return err
				}
				if closeErr != nil {
					return closeErr
				}
			}
			continue
		}
		if p.Type == "string-array" {
			texts, err := arrayFieldTexts(p, value)
			if err != nil {
				return err
			}
			for _, text := range texts {
				if err := form.WriteField(field, text); err != nil {
					return err
				}
			}
			continue
		}
		text, err := scalarFieldText(p, value)
		if err != nil {
			return err
		}
		if err := form.WriteField(field, wrapPrompt(p, input, wraps, text)); err != nil {
			return err
		}
	}
	return nil
}

// wrapPrompt applies the first matching prompt_wraps declaration (#687) to the
// wire text of the prompt parameter; any other parameter, or a prompt no
// declaration matches, keeps its text. The frozen input is never changed.
func wrapPrompt(p generation.Parameter, input map[string]any, wraps []schema.PromptWrap, text string) string {
	if p.Semantic != schema.SemanticPrompt {
		return text
	}
	for _, wrap := range wraps {
		if schema.ConditionMatches(wrap.When, input) {
			return strings.Replace(wrap.Template, schema.PromptPlaceholder, strings.TrimSpace(text), 1)
		}
	}
	return text
}

// arrayFieldTexts is the form text of each element of a string-array parameter,
// in order: the field is written once per element, as the asset parts of an
// asset-array are (Rodin's image_label, one mark per picture, #376). An empty or
// null array writes no field at all, so a request without elements is the same
// as one without the parameter. Each element passes through the same wire_values
// or wire_template mapping as a scalar value.
func arrayFieldTexts(p generation.Parameter, value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("参数 %s 必须是数组", p.Name)
	}
	texts := make([]string, 0, len(items))
	for _, item := range items {
		text, err := scalarFieldText(p, item)
		if err != nil {
			return nil, err
		}
		texts = append(texts, text)
	}
	return texts, nil
}

// scalarFieldText is the form text of a scalar parameter value after its
// wire_values or wire_template mapping.
func scalarFieldText(p generation.Parameter, value any) (string, error) {
	if mapped, ok := p.WireValues[fmt.Sprint(value)]; ok {
		if err := json.Unmarshal(mapped, &value); err != nil {
			return "", err
		}
	} else if len(p.WireTemplate) > 0 {
		var template any
		if err := json.Unmarshal(p.WireTemplate, &template); err != nil {
			return "", err
		}
		value = expand(template, map[string]any{"$value": value})
	}
	text, err := formScalar(value)
	if err != nil {
		return "", fmt.Errorf("参数 %s: %w", p.Name, err)
	}
	return text, nil
}

// templateParameter finds the scalar parameter that writes field in place of
// the template value: it has the field as its wire name, a value in the input
// and no omission.
func templateParameter(offering generation.Offering, input map[string]any, field string) (generation.Parameter, bool) {
	for _, p := range offering.Parameters {
		if p.Type == "asset" || p.Type == "asset-array" || p.Name == offering.ExtraConsentParameter() ||
			generation.ParameterOmitted(p, input) {
			continue
		}
		if _, exists := input[p.Name]; !exists {
			continue
		}
		wire := p.WireName
		if wire == "" {
			wire = p.Name
		}
		if wire == field {
			return p, true
		}
	}
	return generation.Parameter{}, false
}

// checkUploadFilenames names every file part the form will carry before any
// byte is written. Alpha flattening may turn a stored picture into PNG or JPEG, so the
// written part is named again from the asset it actually carries.
func checkUploadFilenames(request generation.StartRequest, input map[string]any) error {
	for _, p := range request.Offering.Parameters {
		if p.Type != "asset" && p.Type != "asset-array" {
			continue
		}
		if _, exists := input[p.Name]; !exists || p.Name == request.Offering.ExtraConsentParameter() || generation.ParameterOmitted(p, input) {
			continue
		}
		assets := request.InputAssets[p.Name]
		if p.Type == "asset" && len(assets) > 1 {
			assets = assets[:1]
		}
		for _, asset := range assets {
			if _, err := uploadFilename(p, asset); err != nil {
				return err
			}
		}
	}
	return nil
}

func uploadFilename(p generation.Parameter, asset generation.InputAsset) (string, error) {
	name, err := uploadname.Filename(asset, p.Extensions)
	if err != nil {
		return "", fmt.Errorf("参数 %s: %w", p.Name, err)
	}
	return name, nil
}

func writeAssetPart(
	form *multipart.Writer,
	field string,
	p generation.Parameter,
	asset generation.InputAsset,
	body io.Reader,
) error {
	filename, err := uploadFilename(p, asset)
	if err != nil {
		return err
	}
	maxBytes := p.MaxBytes
	header := make(textproto.MIMEHeader)
	header.Set(
		"Content-Disposition",
		fmt.Sprintf(
			`form-data; name="%s"; filename="%s"`,
			escapeQuotes(field),
			escapeQuotes(filename),
		),
	)
	if asset.MediaType != "" {
		header.Set("Content-Type", asset.MediaType)
	}
	part, err := form.CreatePart(header)
	if err != nil {
		return err
	}
	written, err := io.Copy(part, io.LimitReader(body, maxBytes+1))
	if err != nil {
		return err
	}
	if written > maxBytes {
		return fmt.Errorf("参数 %s 资产超过大小限制", p.Name)
	}
	return nil
}

// readAsset reads one resolved source whole, bounded by the parameter's declared size.
func readAsset(ctx context.Context, resolver generation.InputAssetResolver, asset generation.InputAsset, p generation.Parameter) ([]byte, error) {
	reader, err := resolver.Open(ctx, asset)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(reader, p.MaxBytes+1))
	closeErr := reader.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(data)) > p.MaxBytes {
		return nil, fmt.Errorf("参数 %s 资产超过大小限制", p.Name)
	}
	return data, nil
}

func formScalar(value any) (string, error) {
	switch typed := value.(type) {
	case nil:
		return "", nil
	case string:
		return typed, nil
	case json.Number:
		return typed.String(), nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case bool:
		return strconv.FormatBool(typed), nil
	default:
		return "", fmt.Errorf("multipart 字段必须是标量")
	}
}

func escapeQuotes(value string) string {
	return strings.NewReplacer("\\", "\\\\", `"`, `\"`).Replace(value)
}

func Build(ctx context.Context, request generation.StartRequest, resolver generation.InputAssetResolver) (map[string]any, error) {
	var protocol Protocol
	if err := json.Unmarshal(request.Offering.ProviderOptions, &protocol); err != nil {
		return nil, err
	}
	if len(protocol.RequestTemplate) == 0 {
		return nil, fmt.Errorf("图片请求缺少当前协议模板")
	}
	var root any = map[string]any{}
	if len(protocol.RequestTemplate) > 0 {
		if err := json.Unmarshal(protocol.RequestTemplate, &root); err != nil {
			return nil, err
		}
		root = expand(root, map[string]any{"$model": request.Offering.ModelID})
	}
	var input map[string]any
	if err := json.Unmarshal(request.Input, &input); err != nil {
		return nil, err
	}
	if err := checkInputLimits(ctx, request.Offering, input, request.InputAssets, resolver); err != nil {
		return nil, err
	}
	maskAsReference := maskReference(request.Offering, input, request.InputAssets, protocol)
	references := 0
	for _, p := range request.Offering.Parameters {
		if p.Semantic == schema.SemanticReferenceImage {
			references += len(request.InputAssets[p.Name])
		}
	}
	for _, p := range request.Offering.Parameters {
		value, exists := input[p.Name]
		if !exists || p.Name == request.Offering.ExtraConsentParameter() || generation.ParameterOmitted(p, input) ||
			maskAsReference != nil && p.Semantic == schema.SemanticMask {
			continue
		}
		path := p.WireName
		if path == "" {
			path = p.Name
		}
		if p.Type == "asset" || p.Type == "asset-array" {
			assets := request.InputAssets[p.Name]
			if resolver == nil || len(assets) == 0 {
				return nil, fmt.Errorf("参数 %s 缺少已解析资产", p.Name)
			}
			// A single asset sends only its first file, as EncodeMultipart and
			// checkInputLimits do; the rest are never read.
			if p.Type == "asset" && len(assets) > 1 {
				assets = assets[:1]
			}
			values := make([]any, 0, len(assets))
			for index, asset := range assets {
				if p.MaxBytes <= 0 {
					return nil, fmt.Errorf("参数 %s 缺少资产大小约束", p.Name)
				}
				if maskAsReference != nil && index == 0 && p.Semantic == schema.SemanticReferenceImage {
					edited, err := encodeEdited(ctx, request, input, p, resolver)
					if err != nil {
						return nil, err
					}
					values = append(values, dataURI(edited.mediaType, edited.picture), dataURI("image/png", edited.mask))
					continue
				}
				data, err := readAsset(ctx, resolver, asset, p)
				if err != nil {
					return nil, err
				}
				data, asset, err := flattenAlpha(request, data, asset, index, p, input)
				if err != nil {
					return nil, err
				}
				encoded := base64.StdEncoding.EncodeToString(data)
				vars := map[string]any{"$base64": encoded, "$media_type": asset.MediaType, "$data_uri": "data:" + asset.MediaType + ";base64," + encoded}
				var item any = vars["$data_uri"]
				if len(p.WireTemplate) > 0 {
					if err := json.Unmarshal(p.WireTemplate, &item); err != nil {
						return nil, err
					}
					item = expand(item, vars)
				}
				values = append(values, item)
			}
			value = values
			if p.Type == "asset" {
				value = values[0]
			}
		} else if mapped, ok := p.WireValues[fmt.Sprint(value)]; ok {
			if err := json.Unmarshal(mapped, &value); err != nil {
				return nil, err
			}
		} else if len(p.WireTemplate) > 0 {
			var template any
			if err := json.Unmarshal(p.WireTemplate, &template); err != nil {
				return nil, err
			}
			value = expand(template, map[string]any{"$value": value})
		}
		if text, ok := value.(string); ok {
			if maskAsReference != nil && p.Semantic == schema.SemanticPrompt {
				text = numberPictures(*maskAsReference, references, strings.TrimSpace(text))
			}
			value = wrapPrompt(p, input, protocol.PromptWraps, text)
		}
		var err error
		root, err = set(root, strings.Split(path, "."), value)
		if err != nil {
			return nil, fmt.Errorf("参数 %s: %w", p.Name, err)
		}
	}
	body, ok := root.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("请求模板必须为对象")
	}
	return body, nil
}

func expand(value any, vars map[string]any) any {
	switch x := value.(type) {
	case string:
		if replacement, ok := vars[x]; ok {
			return replacement
		}
	case map[string]any:
		for k, v := range x {
			x[k] = expand(v, vars)
		}
	case []any:
		for i, v := range x {
			x[i] = expand(v, vars)
		}
	}
	return value
}

func set(node any, path []string, value any) (any, error) {
	if len(path) == 0 {
		return value, nil
	}
	key := path[0]
	if key == "[]" {
		if len(path) != 1 {
			return nil, fmt.Errorf("追加路径必须位于末尾")
		}
		list, _ := node.([]any)
		if values, ok := value.([]any); ok {
			return append(list, values...), nil
		}
		return append(list, value), nil
	}
	if index, err := strconv.Atoi(key); err == nil {
		if index < 0 || index > 64 {
			return nil, fmt.Errorf("数组索引无效")
		}
		list, ok := node.([]any)
		if node != nil && !ok {
			return nil, fmt.Errorf("路径要求数组")
		}
		for len(list) <= index {
			list = append(list, nil)
		}
		child, err := set(list[index], path[1:], value)
		if err != nil {
			return nil, err
		}
		list[index] = child
		return list, nil
	}
	object, ok := node.(map[string]any)
	if node != nil && !ok {
		return nil, fmt.Errorf("路径要求对象")
	}
	if object == nil {
		object = map[string]any{}
	}
	child, err := set(object[key], path[1:], value)
	if err != nil {
		return nil, err
	}
	object[key] = child
	return object, nil
}

// Select traverses explicit object paths; * visits every array element.
func Select(node any, path string) []any {
	if path == "" {
		return []any{node}
	}
	parts := strings.SplitN(path, ".", 2)
	rest := ""
	if len(parts) == 2 {
		rest = parts[1]
	}
	if parts[0] == "*" {
		var result []any
		if list, ok := node.([]any); ok {
			for _, item := range list {
				result = append(result, Select(item, rest)...)
			}
		}
		return result
	}
	if object, ok := node.(map[string]any); ok {
		if child, exists := object[parts[0]]; exists {
			return Select(child, rest)
		}
	}
	return nil
}
