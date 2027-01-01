package schema

import (
	"encoding/json"
	"math"
)

// The slots of the MaskReference templates.
const (
	MaskNumberingItems    = "{items}"
	MaskNumberingNumber   = "{number}"
	MaskNumberingPosition = "{position}"
)

// MaskReference declares that the mask of an edit is sent as a reference
// picture, for an upstream that has no mask parameter (#1483): an opaque black
// and white picture (white is redrawn) of the edited picture's size, right after
// that picture and before the other references. The mask parameter itself is not
// sent. A picture over the model's largest output is sent scaled down to
// MaskedOutputSize, with its mask, and the answer is enlarged back onto it.
type MaskReference struct {
	// NumberingTemplate goes in front of the prompt, inside its prompt_wraps
	// template, when other references follow the mask: the prompt counts the
	// person's pictures only, so {items} says where each of them went, one
	// NumberingItemTemplate ({number} as the prompt counts, {position} as sent)
	// per picture.
	NumberingTemplate     string `json:"numbering_template"`
	NumberingItemTemplate string `json:"numbering_item_template"`
	// PictureMaxBytes bounds the stored picture to edit in place of its
	// parameter's max_bytes, which then bounds what is sent: the wire encodes the
	// picture to fit, while the result is composed onto the stored one.
	PictureMaxBytes int64 `json:"picture_max_bytes"`
}

// MaskEdit is the public part of what an Offering declares for a masked edit.
type MaskEdit struct {
	// MaskComposite says a masked result is composed back onto its first
	// picture (#1107), so a canvas turn with a selection asks for the board's
	// size; the canvas size notice says so.
	MaskComposite bool `json:"mask_composite,omitempty"`
	// MaskEnlarge says a picture over the largest output size is composed too, at
	// the largest legal size of its shape (#1483).
	MaskEnlarge bool `json:"mask_enlarge,omitempty"`
}

// MaskEditOf reads the public part from an Offering's provider_options.
func MaskEditOf(providerOptions json.RawMessage) MaskEdit {
	composed := ComposesMask(providerOptions)
	return MaskEdit{MaskComposite: composed, MaskEnlarge: composed && maskReferenceOf(providerOptions) != nil}
}

func maskReferenceOf(providerOptions json.RawMessage) *MaskReference {
	var options struct {
		MaskReference *MaskReference `json:"mask_reference"`
	}
	if json.Unmarshal(providerOptions, &options) != nil {
		return nil
	}
	return options.MaskReference
}

// MaskedOutputSize is the output size whose answer fits back onto a picture of
// width×height: the one covering it, and for an Offering that sends the mask as
// a reference (mask_reference) also the largest one of the shape of a picture
// that is too large to be covered.
func MaskedOutputSize(providerOptions json.RawMessage, sizes ImageSizeConstraint, width, height int64) (int64, int64, bool) {
	if coveringWidth, coveringHeight, ok := sizes.Covering(width, height); ok || maskReferenceOf(providerOptions) == nil {
		return coveringWidth, coveringHeight, ok
	}
	return sizes.largestWithin(width, height)
}

// largestWithin is the largest legal size of the shape of width×height that is
// not above it.
func (c ImageSizeConstraint) largestWithin(width, height int64) (int64, int64, bool) {
	if width <= 0 || height <= 0 {
		return 0, 0, false
	}
	long, short, step := max(width, height), min(width, height), max(c.Multiple, 1)
	edge := long
	if c.MaxEdge > 0 {
		edge = min(edge, c.MaxEdge)
	}
	for edge = edge / step * step; edge > 0; edge -= step {
		other := int64(math.Round(float64(edge)*float64(short)/float64(long)/float64(step))) * step
		size := [2]int64{edge, other}
		if height > width {
			size = [2]int64{other, edge}
		}
		if c.Check(size[0], size[1]) == nil {
			return size[0], size[1], true
		}
	}
	return 0, 0, false
}

// EditedPictureMaxBytes is the byte limit of the stored picture a masked edit
// changes, the first of the reference-image parameter, when it is not that
// parameter's max_bytes (MaskReference.PictureMaxBytes); otherwise 0.
func (o Offering) EditedPictureMaxBytes(parameter Parameter, input map[string]any) int64 {
	if parameter.Semantic != SemanticReferenceImage {
		return 0
	}
	for _, mask := range o.Parameters {
		if mask.Semantic != SemanticMask || input[mask.Name] == nil || ParameterOmitted(mask, input) {
			continue
		}
		if declared := maskReferenceOf(o.ProviderOptions); declared != nil {
			return declared.PictureMaxBytes
		}
	}
	return 0
}
