package imagewire

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"path"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assets/imagefit"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// flattenedJPEGQualities are tried in order when the flattened PNG is over the
// parameter's max_bytes (#1485): the steps the shipped image_fitting uses.
var flattenedJPEGQualities = []int{95, 90, 85, 80, 75}

// flattenAlpha applies a parameter's alpha_flatten declaration (#271) to one source image. The board
// uploads PNG with alpha, where empty canvas is transparent; an upstream that is declared not to take
// transparent pixels gets the source composited over the declared colour as an opaque PNG instead. A
// source without any non-opaque pixel (every JPEG, an opaque PNG) keeps its stored bytes unchanged,
// and so does every source when the input matches one of the declaration's keep_when conditions.
// A flattened PNG over max_bytes is sent as JPEG when the parameter takes JPEG (#1485); index is the
// picture's place in the parameter, for the refusal when that does not fit either. The first picture
// beside a mask stays PNG: the image edit takes a mask only of the same format as the picture (#582).
func flattenAlpha(request generation.StartRequest, data []byte, asset generation.InputAsset, index int, p generation.Parameter, input map[string]any) ([]byte, generation.InputAsset, error) {
	policy := p.AlphaFlatten
	if policy == nil {
		return data, asset, nil
	}
	if keepAlpha(policy, input) {
		return data, asset, nil
	}
	background, err := imagefit.ParseHexColor(policy.BackgroundColor)
	if err != nil || policy.MaxPixels <= 0 {
		return nil, asset, fmt.Errorf("参数 %s 的 alpha_flatten 声明无效", p.Name)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, asset, fmt.Errorf("参数 %s 图片无法解码，不能铺底", p.Name)
	}
	if format == "jpeg" {
		return data, asset, nil
	}
	if overFlattenPixels(config, policy) {
		// A header that proves the picture opaque needs no compositing and no
		// decoding, so the memory bound does not apply (#812).
		if skipsPixelBound(config, format, func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }) {
			return data, asset, nil
		}
		return nil, asset, fmt.Errorf("参数 %s 图片像素超过铺底上限", p.Name)
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, asset, fmt.Errorf("参数 %s 图片无法解码，不能铺底", p.Name)
	}
	if opaque, ok := source.(interface{ Opaque() bool }); ok && opaque.Opaque() {
		return data, asset, nil
	}
	flat := imagefit.Flatten(source, background)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, flat); err != nil {
		return nil, asset, err
	}
	mediaType, extension, smallest := "image/png", ".png", encoded.Len()
	_, _, masked := sentPicture(request, input, schema.SemanticMask)
	if imagefit.Accepts(p.MediaTypes, "image/jpeg") && !(masked && index == 0) {
		for _, quality := range flattenedJPEGQualities {
			if int64(encoded.Len()) <= p.MaxBytes {
				break
			}
			encoded.Reset()
			if err := jpeg.Encode(&encoded, flat, &jpeg.Options{Quality: quality}); err != nil {
				return nil, asset, err
			}
			mediaType, extension, smallest = "image/jpeg", ".jpg", min(smallest, encoded.Len())
		}
	}
	if int64(encoded.Len()) > p.MaxBytes {
		values := schema.InputRefusalValues{Label: strings.TrimSpace(p.Label), Index: int64(index + 1),
			Size: schema.SizeText(int64(smallest), true), Limit: schema.SizeText(p.MaxBytes, false)}
		return nil, asset, inputLimitRefusal(request.Offering, schema.InputRefusalImageFlattenedTooLarge, values,
			fmt.Sprintf("第 %d 张图片铺上底色后为 %s，超过 %s 上限", values.Index, values.Size, values.Limit))
	}
	// The wire carries a new picture: say what it is, and claim no digest of the stored one.
	asset.MediaType = mediaType
	asset.Size = int64(encoded.Len())
	asset.SHA256 = ""
	if name := strings.TrimSpace(asset.OriginalFilename); name != "" {
		asset.OriginalFilename = strings.TrimSuffix(name, path.Ext(name)) + extension
	}
	return encoded.Bytes(), asset, nil
}

// overFlattenPixels is the alpha_flatten pixel bound: a non-JPEG source over
// the declared max_pixels is never decoded for flattening, and is refused
// unless its header proves it opaque (skipsPixelBound).
func overFlattenPixels(config image.Config, policy *schema.AlphaFlatten) bool {
	return config.Width <= 0 || config.Height <= 0 || int64(config.Width) > policy.MaxPixels/int64(config.Height)
}

// CheckInputLimits is the pre-admission form of the request encoding's
// local input bounds (#801): a Provider's ValidateInput calls it with the
// resolved inputs so an oversized picture is refused before any Task exists.
func CheckInputLimits(
	ctx context.Context,
	offering generation.Offering,
	rawInput json.RawMessage,
	assets map[string][]generation.InputAsset,
	resolver generation.InputAssetResolver,
) error {
	var input map[string]any
	if err := json.Unmarshal(rawInput, &input); err != nil {
		return nil // The encoder reports an input that is not an object.
	}
	return checkInputLimits(ctx, offering, input, assets, resolver)
}

// checkInputLimits refuses, before any request body is produced, a source the
// encoder would refuse while writing the body (#801): a stored file over the
// parameter's max_bytes (every asset is read under that bound), or a picture
// over the alpha_flatten pixel bound unless its file header proves it opaque
// (#812, header_opaque.go). Those refusals used to fail inside the
// multipart pipe, where the HTTP client read them as a retryable transport
// failure. It follows the rule that actually applies to this input: only
// parameters that are sent, and for pixels only when alpha_flatten applies (no
// keep_when matches) and never for a JPEG, which is sent unflattened. Only the
// recorded size and the image header are read. Each refusal is a
// non-retryable invalid_input carrying the Offering's Schema text; nothing is
// compressed or resized here.
func checkInputLimits(
	ctx context.Context,
	offering generation.Offering,
	input map[string]any,
	assets map[string][]generation.InputAsset,
	resolver generation.InputAssetResolver,
) error {
	for _, p := range offering.Parameters {
		if p.Type != "asset" && p.Type != "asset-array" {
			continue
		}
		if _, exists := input[p.Name]; !exists || p.Name == offering.ExtraConsentParameter() || generation.ParameterOmitted(p, input) {
			continue
		}
		sent := assets[p.Name]
		if p.Type == "asset" && len(sent) > 1 {
			sent = sent[:1]
		}
		label := strings.TrimSpace(p.Label)
		for _, asset := range sent {
			if p.MaxBytes > 0 && asset.Size > p.MaxBytes {
				values := schema.InputRefusalValues{Label: label, Size: schema.SizeText(asset.Size, true), Limit: schema.SizeText(p.MaxBytes, false)}
				// The image text tells the person to shrink a picture; any
				// other file (a Hyper3D source model) gets the source text.
				reason := schema.InputRefusalTooLarge
				if imageParameter(p) {
					reason = schema.InputRefusalImageTooLarge
				}
				return inputLimitRefusal(offering, reason, values,
					fmt.Sprintf("文件为 %s，超过 %s 上限", values.Size, values.Limit))
			}
		}
		policy := p.AlphaFlatten
		if policy == nil || policy.MaxPixels <= 0 || resolver == nil || keepAlpha(policy, input) {
			continue
		}
		for _, asset := range sent {
			config, format, err := imageHeader(ctx, resolver, asset)
			if err != nil || format == "jpeg" || !overFlattenPixels(config, policy) {
				continue // flattenAlpha reports what the header cannot tell.
			}
			if skipsPixelBound(config, format, func() (io.ReadCloser, error) { return resolver.Open(ctx, asset) }) {
				continue // The header proves it opaque: sent as stored, never decoded (#812).
			}
			if config.Width <= 0 || config.Height <= 0 {
				// An empty picture is not over the limit; it cannot be sent.
				return inputLimitRefusal(offering, schema.InputRefusalInvalid, schema.InputRefusalValues{Label: label}, "图片尺寸无效")
			}
			values := schema.InputRefusalValues{Label: label, Width: int64(config.Width), Height: int64(config.Height), MaxPixels: policy.MaxPixels}
			return inputLimitRefusal(offering, schema.InputRefusalImagePixels, values,
				fmt.Sprintf("图片为 %dx%d，超过 %d 像素上限", config.Width, config.Height, policy.MaxPixels))
		}
	}
	return nil
}

// inputLimitRefusal is the non-retryable invalid_input for an input over a
// local bound. Its SafeDetail is what a Task failure shows when a frozen
// input reaches Start: the Schema text itself, or the fallback diagnostic
// (naming only the public label) when the Catalog has no text. A parameter
// without a public label never puts its internal name in either: a refusal
// whose text names the label becomes the neutral input_parameters_invalid, as
// Tripo and Hyper3D do; the source texts name no label and are kept.
func inputLimitRefusal(offering generation.Offering, reason schema.InputRefusalReason, values schema.InputRefusalValues, fact string) error {
	diagnostic := "输入" + fact
	if values.Label != "" {
		diagnostic = "「" + values.Label + "」的" + fact
	} else if reason == schema.InputRefusalImageTooLarge || reason == schema.InputRefusalImagePixels ||
		reason == schema.InputRefusalImageFlattenedTooLarge {
		reason, values = schema.InputRefusalParameters, schema.InputRefusalValues{}
	}
	if refusal := offering.ExecutionMessages.InputRefusal(reason, values); refusal != nil {
		diagnostic = refusal.Detail
	}
	return generation.ProviderInputRefusal(offering, reason, values, generation.FailureInvalidInput, false, diagnostic)
}

// imageParameter reports whether the parameter takes pictures: it declares
// no media type other than image/* (this is the image request wire).
func imageParameter(p generation.Parameter) bool {
	for _, mediaType := range p.MediaTypes {
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(mediaType)), "image/") {
			return false
		}
	}
	return true
}

func keepAlpha(policy *schema.AlphaFlatten, input map[string]any) bool {
	for _, condition := range policy.KeepWhen {
		if schema.ConditionMatches(condition, input) {
			return true
		}
	}
	return false
}

func imageHeader(ctx context.Context, resolver generation.InputAssetResolver, asset generation.InputAsset) (image.Config, string, error) {
	reader, err := resolver.Open(ctx, asset)
	if err != nil {
		return image.Config{}, "", err
	}
	defer reader.Close()
	return image.DecodeConfig(reader)
}
