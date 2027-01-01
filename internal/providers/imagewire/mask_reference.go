package imagewire

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"path"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/LeXwDeX/Plinth/internal/assets/imagefit"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// This file sends the mask of an edit as a reference picture (#1483,
// schema.MaskReference). Such an upstream checks nothing about the mask: one of
// another size or with alpha is answered with a picture that ignores it, and
// charged. So everything that could go wrong is refused here, before a Task.

// maskReference is the declaration when this input sends a mask that way.
func maskReference(offering generation.Offering, input map[string]any, assets map[string][]generation.InputAsset, protocol Protocol) *schema.MaskReference {
	if protocol.MaskReference == nil {
		return nil
	}
	if _, _, masked := sentPicture(generation.StartRequest{Offering: offering, InputAssets: assets}, input, schema.SemanticMask); !masked {
		return nil
	}
	return protocol.MaskReference
}

// storedLimit is the parameter with the byte limit that holds for its stored
// picture at index: the picture a masked edit changes may have one of its own.
func storedLimit(offering generation.Offering, p generation.Parameter, input map[string]any, index int) generation.Parameter {
	if index == 0 {
		if limit := offering.EditedPictureMaxBytes(p, input); limit > 0 {
			p.MaxBytes = limit
		}
	}
	return p
}

// editedPicture is the picture of a masked edit and its mask as they are sent.
type editedPicture struct {
	picture   []byte
	mediaType string
	mask      []byte
}

// encodeEdited reads the first picture of p and the mask and encodes both for
// the wire: opaque, of one size, the mask in black and white. A picture that is
// opaque, within the parameter's max_bytes and not scaled keeps its bytes.
func encodeEdited(ctx context.Context, request generation.StartRequest, input map[string]any, p generation.Parameter, resolver generation.InputAssetResolver) (editedPicture, error) {
	maskParameter, maskAsset, _ := sentPicture(request, input, schema.SemanticMask)
	asset := request.InputAssets[p.Name][0]
	data, err := readAsset(ctx, resolver, asset, storedLimit(request.Offering, p, input, 0))
	if err != nil {
		return editedPicture{}, err
	}
	policy := p.AlphaFlatten
	if policy == nil {
		return editedPicture{}, fmt.Errorf("参数 %s 缺少 alpha_flatten 声明", p.Name)
	}
	background, err := imagefit.ParseHexColor(policy.BackgroundColor)
	if err != nil {
		return editedPicture{}, fmt.Errorf("参数 %s 的 alpha_flatten 声明无效", p.Name)
	}
	maskData, err := readAsset(ctx, resolver, maskAsset, maskParameter)
	if err != nil {
		return editedPicture{}, err
	}
	maskConfig, err := imageinspect.Config(maskData, imageinspect.Limits{MaxPixels: policy.MaxPixels})
	if err != nil {
		return editedPicture{}, fmt.Errorf("参数 %s 蒙版无法解码: %w", maskParameter.Name, err)
	}
	source, err := decodeWithin(data, policy.MaxPixels)
	if err != nil {
		return editedPicture{}, fmt.Errorf("参数 %s 图片无法解码: %w", p.Name, err)
	}
	stored := source.Bounds().Size()
	if image.Pt(maskConfig.Width, maskConfig.Height) != stored {
		return editedPicture{}, fmt.Errorf("参数 %s 蒙版与第一张参考图尺寸不同", maskParameter.Name)
	}
	size := stored
	if width, height, ok := maskedOutputSize(request.Offering, stored); ok && width*height < stored.X*stored.Y {
		size = image.Pt(width, height)
	}
	sent := editedPicture{picture: data, mediaType: asset.MediaType}
	opaque, known := source.(interface{ Opaque() bool })
	if size != stored || !known || !opaque.Opaque() || int64(len(data)) > p.MaxBytes {
		flat := imagefit.Flatten(source, background)
		if size != stored {
			scaled := image.NewRGBA(image.Rectangle{Max: size})
			xdraw.BiLinear.Scale(scaled, scaled.Rect, flat, flat.Bounds(), xdraw.Src, nil)
			flat = scaled
		}
		var smallest int
		if sent.picture, sent.mediaType, smallest, err = encodeFlat(flat, p, true); err != nil {
			return editedPicture{}, err
		}
		if int64(len(sent.picture)) > p.MaxBytes {
			return editedPicture{}, flattenedTooLarge(request.Offering, p, 0, smallest)
		}
	}
	// Decoded only now, so that it is not held beside the copies of the picture.
	decodedMask, err := decodeWithin(maskData, policy.MaxPixels)
	if err != nil {
		return editedPicture{}, fmt.Errorf("参数 %s 蒙版无法解码: %w", maskParameter.Name, err)
	}
	encoded, selects, err := blackAndWhite(exactNRGBA(decodedMask), size)
	if err != nil {
		return editedPicture{}, err
	}
	if !selects {
		return editedPicture{}, inputLimitRefusal(request.Offering, schema.InputRefusalParameter,
			schema.InputRefusalValues{Label: strings.TrimSpace(maskParameter.Label)}, "蒙版没有透明区域，没有可重绘的地方")
	}
	sent.mask = encoded
	return sent, nil
}

// blackAndWhite is the opaque RGB PNG of a mask at size: white where it is
// redrawn, by the split the composition uses. Scaled down, a pixel is white when
// any pixel it stands for is redrawn, so a thin stroke is not lost. It also says
// whether any pixel is: an all black mask would be charged for the same picture.
func blackAndWhite(mask *image.NRGBA, size image.Point) ([]byte, bool, error) {
	out := image.NewRGBA(image.Rectangle{Max: size})
	for index := 3; index < len(out.Pix); index += 4 {
		out.Pix[index] = 255
	}
	selects := false
	width, height := mask.Rect.Dx(), mask.Rect.Dy()
	for y := 0; y < height; y++ {
		row := y * size.Y / height * out.Stride
		for x := 0; x < width; x++ {
			if mask.Pix[y*mask.Stride+4*x+3] < maskKeptAlpha {
				at := row + 4*(x*size.X/width)
				out.Pix[at], out.Pix[at+1], out.Pix[at+2] = 255, 255, 255
				selects = true
			}
		}
	}
	var encoded bytes.Buffer
	err := png.Encode(&encoded, out)
	return encoded.Bytes(), selects, err
}

// numberPictures puts the numbering_template in front of the prompt: the mask
// stands second, so each further reference is sent one place after the number
// the prompt knows it by. With one reference no number moves.
func numberPictures(declared schema.MaskReference, references int, prompt string) string {
	if references < 2 {
		return prompt
	}
	var items strings.Builder
	for number := 1; number <= references; number++ {
		position := number
		if number > 1 {
			position++
		}
		items.WriteString(strings.NewReplacer(schema.MaskNumberingNumber, strconv.Itoa(number),
			schema.MaskNumberingPosition, strconv.Itoa(position)).Replace(declared.NumberingItemTemplate))
	}
	return strings.Replace(declared.NumberingTemplate, schema.MaskNumberingItems, items.String(), 1) + prompt
}

// maskedOutputSize is the size whose answer is composed back onto a picture.
func maskedOutputSize(offering generation.Offering, picture image.Point) (int, int, bool) {
	for _, p := range offering.Parameters {
		if p.Semantic == schema.SemanticOutputSize && p.ImageSize != nil {
			width, height, ok := schema.MaskedOutputSize(offering.ProviderOptions, *p.ImageSize, int64(picture.X), int64(picture.Y))
			return int(width), int(height), ok
		}
	}
	return 0, 0, false
}

// checkMaskReference refuses a masked edit whose pictures this wire cannot send
// usefully: a picture over the decoding bound (it is always decoded, also an
// opaque one), one of a shape the model cannot draw, and a mask of another size.
// Only the headers are read; what they cannot tell is left to encodeEdited.
func checkMaskReference(ctx context.Context, offering generation.Offering, input map[string]any, assets map[string][]generation.InputAsset, resolver generation.InputAssetResolver) error {
	request := generation.StartRequest{Offering: offering, InputAssets: assets}
	p, asset, ok := sentPicture(request, input, schema.SemanticReferenceImage)
	maskParameter, maskAsset, _ := sentPicture(request, input, schema.SemanticMask)
	if !ok || resolver == nil || p.AlphaFlatten == nil {
		return nil
	}
	config, _, err := imageHeader(ctx, resolver, asset)
	if err != nil {
		return nil
	}
	label := strings.TrimSpace(p.Label)
	if overFlattenPixels(config, p.AlphaFlatten) {
		return inputPixelRefusal(offering, label, config, p.AlphaFlatten.MaxPixels)
	}
	if _, _, ok := maskedOutputSize(offering, image.Pt(config.Width, config.Height)); !ok {
		values := schema.InputRefusalValues{Label: label, Width: int64(config.Width), Height: int64(config.Height)}
		for _, size := range offering.Parameters {
			if size.Semantic == schema.SemanticOutputSize && size.ImageSize != nil {
				values.RangeMaximum = strconv.FormatFloat(size.ImageSize.MaxRatio, 'g', -1, 64)
			}
		}
		return inputLimitRefusal(offering, schema.InputRefusalMaskedPicture, values,
			fmt.Sprintf("图片为 %dx%d，模型没有这个比例的输出尺寸", config.Width, config.Height))
	}
	maskConfig, _, err := imageHeader(ctx, resolver, maskAsset)
	if err == nil && (maskConfig.Width != config.Width || maskConfig.Height != config.Height) {
		return inputLimitRefusal(offering, schema.InputRefusalParameter,
			schema.InputRefusalValues{Label: strings.TrimSpace(maskParameter.Label)},
			fmt.Sprintf("尺寸 %dx%d 与第一张参考图 %dx%d 不同", maskConfig.Width, maskConfig.Height, config.Width, config.Height))
	}
	return nil
}

// decodeWithin decodes a picture whose header is within the pixel bound.
func decodeWithin(data []byte, maxPixels int64) (image.Image, error) {
	if _, err := imageinspect.Config(data, imageinspect.Limits{MaxPixels: maxPixels}); err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	return decoded, err
}

// encodeFlat encodes an opaque picture as PNG, or over max_bytes as JPEG at
// falling qualities when allowed and the parameter takes JPEG (#1485). It also
// returns the smallest size reached, for the refusal.
func encodeFlat(flat image.Image, p generation.Parameter, allowJPEG bool) ([]byte, string, int, error) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, flat); err != nil {
		return nil, "", 0, err
	}
	mediaType, smallest := "image/png", encoded.Len()
	if allowJPEG && imagefit.Accepts(p.MediaTypes, "image/jpeg") {
		for _, quality := range flattenedJPEGQualities {
			if int64(encoded.Len()) <= p.MaxBytes {
				break
			}
			encoded.Reset()
			if err := jpeg.Encode(&encoded, flat, &jpeg.Options{Quality: quality}); err != nil {
				return nil, "", 0, err
			}
			mediaType, smallest = "image/jpeg", min(smallest, encoded.Len())
		}
	}
	return encoded.Bytes(), mediaType, smallest, nil
}

// flattenedTooLarge refuses picture index of p, which does not fit encoded either.
func flattenedTooLarge(offering generation.Offering, p generation.Parameter, index, smallest int) error {
	values := schema.InputRefusalValues{Label: strings.TrimSpace(p.Label), Index: int64(index + 1),
		Size: schema.SizeText(int64(smallest), true), Limit: schema.SizeText(p.MaxBytes, false)}
	return inputLimitRefusal(offering, schema.InputRefusalImageFlattenedTooLarge, values,
		fmt.Sprintf("第 %d 张图片铺上底色后为 %s，超过 %s 上限", values.Index, values.Size, values.Limit))
}

func inputPixelRefusal(offering generation.Offering, label string, config image.Config, maxPixels int64) error {
	values := schema.InputRefusalValues{Label: label, Width: int64(config.Width), Height: int64(config.Height), MaxPixels: maxPixels}
	return inputLimitRefusal(offering, schema.InputRefusalImagePixels, values,
		fmt.Sprintf("图片为 %dx%d，超过 %d 像素上限", config.Width, config.Height, maxPixels))
}

func dataURI(mediaType string, data []byte) string {
	return "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// renamedAsset is the asset of a re-encoded picture: what it is now, and no
// digest of the stored one.
func renamedAsset(asset generation.InputAsset, mediaType string, size int) generation.InputAsset {
	extension := ".png"
	if mediaType == "image/jpeg" {
		extension = ".jpg"
	}
	asset.MediaType, asset.Size, asset.SHA256 = mediaType, int64(size), ""
	if name := strings.TrimSpace(asset.OriginalFilename); name != "" {
		asset.OriginalFilename = strings.TrimSuffix(name, path.Ext(name)) + extension
	}
	return asset
}
