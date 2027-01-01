package schema

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// ErrSourceOverLimit is the cause of a refusal that says the source model is
// over the step's source_model_limit (#103, #1495): the step can never run on
// this source, and nothing was submitted.
var ErrSourceOverLimit = errors.New("source model over the step's declared limit")

// InputRefusalReason names the Schema text for a synchronous input check that
// refuses a step before anything is submitted (#358). A Provider chooses one
// reason from its own check; the text and its values are Schema copy, so the
// Agent's tool result can be written in the turn's language.
type InputRefusalReason string

const (
	// InputRefusalMismatch: the resolved source no longer matches the frozen
	// input (identity, owner, dependency, digest or declared shape).
	InputRefusalMismatch InputRefusalReason = "input_source_mismatch"
	// InputRefusalUnavailable: the server could not read or write the source
	// file for a temporary reason; the same step may succeed later.
	InputRefusalUnavailable InputRefusalReason = "input_source_unavailable"
	// InputRefusalTooLarge: the frozen source is over the declared size limit.
	InputRefusalTooLarge InputRefusalReason = "input_source_too_large"
	// InputRefusalModelTooLarge: the same for a 3D source model over
	// source_model_limit.max_bytes, whose text says what helps (#1495). A
	// Catalog without that text uses the one of InputRefusalTooLarge.
	InputRefusalModelTooLarge InputRefusalReason = "input_source_model_too_large"
	// InputRefusalMediaType: the frozen source type is not among the declared
	// types.
	InputRefusalMediaType InputRefusalReason = "input_source_media_type"
	// InputRefusalModelMediaType: the same for a 3D model source, whose text
	// also says how to get a supported format (#1062). A Catalog without that
	// text uses the one of InputRefusalMediaType.
	InputRefusalModelMediaType InputRefusalReason = "input_source_model_media_type"
	// InputRefusalDimensions: the image dimensions or pixel count are outside
	// the declared image contract.
	InputRefusalDimensions InputRefusalReason = "input_source_dimensions"
	// InputRefusalInvalid: the source bytes cannot be read as the declared
	// format (damaged, truncated or replaced bytes).
	InputRefusalInvalid InputRefusalReason = "input_source_invalid"
	// InputRefusalRigRequired: the step needs a supported native generation
	// Task of the same Provider as its source.
	InputRefusalRigRequired InputRefusalReason = "input_source_rig_required"
	// InputRefusalPixels: the source image exceeds the pixel limit. It does
	// not claim a minimum width or height.
	InputRefusalPixels InputRefusalReason = "input_source_pixels"
	// InputRefusalImagePixels: an input image the person supplied is over the
	// Offering's declared pixel limit and can be fixed by shrinking it (#801).
	// Label is the parameter's public label; the suggested size is derived
	// from Width, Height and MaxPixels, keeping the aspect ratio.
	InputRefusalImagePixels InputRefusalReason = "input_image_pixels"
	// InputRefusalImageTooLarge: an input file the person supplied is over
	// the parameter's declared byte limit at request encoding (#801); Label,
	// Size and Limit are filled.
	InputRefusalImageTooLarge InputRefusalReason = "input_image_too_large"
	// InputRefusalImageFlattenedTooLarge: a transparent input image, within
	// the limit as stored, is over it once laid on the declared colour and
	// encoded again (#1485); Label, Index, Size and Limit are filled.
	InputRefusalImageFlattenedTooLarge InputRefusalReason = "input_image_flattened_too_large"
	// InputRefusalMaskedPicture: the model has no output size of the shape of
	// the picture a masked edit changes, so the result could not be put back
	// onto it (#1483). RangeMaximum is the longest shape the model draws.
	InputRefusalMaskedPicture InputRefusalReason = "input_masked_picture_shape"
	// InputRefusalParameter: one declared input parameter has an invalid
	// value; Label is its public Schema label.
	InputRefusalParameter InputRefusalReason = "input_parameter_invalid"
	// InputRefusalParameters: the request's input parameters are invalid and
	// no public label is available.
	InputRefusalParameters InputRefusalReason = "input_parameters_invalid"
	// InputRefusalSourceExpired: a referenced Task source is past the
	// Provider's retention; Label is the public source parameter label.
	InputRefusalSourceExpired InputRefusalReason = "input_source_task_expired"
	// InputRefusalSourceUnsupported: a referenced Task source is missing or
	// does not meet this step's source requirements.
	InputRefusalSourceUnsupported InputRefusalReason = "input_source_task_unsupported"
	// InputRefusalFaceLimit: the 3D source has more triangle faces than the
	// step's declared limit; Faces is the counted value, FaceLimit the maximum.
	InputRefusalFaceLimit InputRefusalReason = "input_source_face_limit"
	// InputRefusalParameterRange: a number the caller gave is outside the
	// range its maximum_when entries allow for the chosen combination (#139);
	// Label is the parameter's public label, Value the given number and
	// RangeMinimum/RangeMaximum the legal range.
	InputRefusalParameterRange InputRefusalReason = "input_parameter_range"
)

// InputRefusalValues are the facts a refusal template fills in. Only the
// values its reason declares are used; Size and Limit are already formatted
// with SizeText, and Formats is the declared list joined for reading.
type InputRefusalValues struct {
	Label     string
	Index     int64 // the picture's place in its parameter, from 1
	Size      string
	Limit     string
	MediaType string
	Formats   string
	Width     int64
	Height    int64
	MinWidth  int64
	MinHeight int64
	MaxPixels int64
	Faces     int64
	FaceLimit int64
	// Alternative is the source parameter's declared route to take instead
	// (Parameter.TaskSourceAlternative); it fills {alternative} of the
	// unsupported-source refusal and is empty when the parameter declares none.
	// For InputRefusalFaceLimit it is SourceModelLimit.TriangleAlternative.
	Alternative string
	// Value, RangeMinimum and RangeMaximum are already formatted numbers.
	Value        string
	RangeMinimum string
	RangeMaximum string
}

// InputRefusal returns the Offering's Schema refusal for a synchronous input
// check (#358), or nil when the Schema declares no text for reason (an
// external Catalog without the newer copy keeps the Provider diagnostic).
//
// The Error is marked UserFacing: Detail is complete text for the requester,
// DetailTemplate and DetailValues let a transport or the Agent write it in
// the turn's language. Code is ErrInvalidInput except for a temporary server
// condition, which is ErrUnavailable.
func (messages ExecutionMessages) InputRefusal(reason InputRefusalReason, values InputRefusalValues) *Error {
	template := ""
	code := ErrInvalidInput
	var pairs []string
	switch reason {
	case InputRefusalMismatch:
		template = messages.InputSourceMismatch
	case InputRefusalUnavailable:
		template, code = messages.InputSourceUnavailable, ErrUnavailable
	case InputRefusalTooLarge, InputRefusalModelTooLarge:
		template = messages.InputSourceTooLarge
		if reason == InputRefusalModelTooLarge && messages.InputSourceModelTooLarge != "" {
			template = messages.InputSourceModelTooLarge
		}
		if values.Size == "" || values.Limit == "" {
			return nil
		}
		pairs = []string{"{size}", values.Size, "{limit}", values.Limit}
	case InputRefusalMediaType, InputRefusalModelMediaType:
		template = messages.InputSourceMediaType
		if reason == InputRefusalModelMediaType && messages.InputSourceModelMediaType != "" {
			template = messages.InputSourceModelMediaType
		}
		if values.MediaType == "" || values.Formats == "" {
			return nil
		}
		pairs = []string{"{media_type}", values.MediaType, "{formats}", values.Formats}
	case InputRefusalDimensions:
		template = messages.InputSourceDimensions
		if values.Width <= 0 || values.Height <= 0 || values.MinWidth <= 0 ||
			values.MinHeight <= 0 || values.MaxPixels <= 0 {
			return nil
		}
		pairs = []string{
			"{width}", strconv.FormatInt(values.Width, 10), "{height}", strconv.FormatInt(values.Height, 10),
			"{min_width}", strconv.FormatInt(values.MinWidth, 10), "{min_height}", strconv.FormatInt(values.MinHeight, 10),
			"{max_pixels}", strconv.FormatInt(values.MaxPixels, 10),
		}
	case InputRefusalInvalid:
		template = messages.InputSourceInvalid
	case InputRefusalRigRequired:
		template = messages.InputSourceRigRequired
	case InputRefusalPixels:
		template = messages.InputSourcePixels
		if values.Width <= 0 || values.Height <= 0 || values.MaxPixels <= 0 {
			return nil
		}
		pairs = []string{
			"{width}", strconv.FormatInt(values.Width, 10), "{height}", strconv.FormatInt(values.Height, 10),
			"{max_pixels}", strconv.FormatInt(values.MaxPixels, 10),
		}
	case InputRefusalImageTooLarge:
		template = messages.InputImageTooLarge
		if values.Label == "" || values.Size == "" || values.Limit == "" {
			return nil
		}
		pairs = []string{"{label}", values.Label, "{size}", values.Size, "{limit}", values.Limit}
	case InputRefusalImageFlattenedTooLarge:
		template = messages.InputImageFlattenedTooLarge
		if values.Label == "" || values.Index <= 0 || values.Size == "" || values.Limit == "" {
			return nil
		}
		pairs = []string{"{label}", values.Label, "{index}", strconv.FormatInt(values.Index, 10),
			"{size}", values.Size, "{limit}", values.Limit}
	case InputRefusalImagePixels:
		template = messages.InputImagePixels
		if values.Label == "" || values.Width <= 0 || values.Height <= 0 || values.MaxPixels <= 0 {
			return nil
		}
		width, height := FitPixels(values.Width, values.Height, values.MaxPixels)
		pairs = []string{
			"{label}", values.Label,
			"{width}", strconv.FormatInt(values.Width, 10), "{height}", strconv.FormatInt(values.Height, 10),
			"{max_pixels}", strconv.FormatInt(values.MaxPixels, 10),
			"{suggested_width}", strconv.FormatInt(width, 10), "{suggested_height}", strconv.FormatInt(height, 10),
		}
	case InputRefusalMaskedPicture:
		template = messages.InputMaskedPictureShape
		if values.Label == "" || values.Width <= 0 || values.Height <= 0 || values.RangeMaximum == "" {
			return nil
		}
		pairs = []string{"{label}", values.Label, "{width}", strconv.FormatInt(values.Width, 10),
			"{height}", strconv.FormatInt(values.Height, 10), "{max_ratio}", values.RangeMaximum}
	case InputRefusalParameter:
		template = messages.InputParameterInvalid
		if values.Label == "" {
			return nil
		}
		pairs = []string{"{label}", values.Label}
	case InputRefusalParameters:
		template = messages.InputParametersInvalid
	case InputRefusalSourceExpired:
		template = messages.InputSourceTaskExpired
		if values.Label == "" {
			return nil
		}
		pairs = []string{"{label}", values.Label}
	case InputRefusalSourceUnsupported:
		template = messages.InputSourceTaskUnsupported
		if values.Label == "" {
			return nil
		}
		// {alternative} is empty for a source parameter that declares none, so the
		// text reads as it did before the placeholder existed.
		pairs = []string{"{label}", values.Label, "{alternative}", values.Alternative}
	case InputRefusalFaceLimit:
		template = messages.InputSourceFaceLimit
		if values.Faces <= 0 || values.FaceLimit <= 0 {
			return nil
		}
		pairs = []string{
			"{faces}", strconv.FormatInt(values.Faces, 10), "{limit}", strconv.FormatInt(values.FaceLimit, 10),
		}
		if values.Alternative != "" && messages.InputSourceFaceLimitAlternative != "" {
			template = messages.InputSourceFaceLimitAlternative
			pairs = append(pairs, "{alternative}", values.Alternative)
		}
	case InputRefusalParameterRange:
		template = messages.InputParameterRange
		if values.Label == "" || values.Value == "" || values.RangeMinimum == "" || values.RangeMaximum == "" {
			return nil
		}
		pairs = []string{"{label}", values.Label, "{value}", values.Value,
			"{minimum}", values.RangeMinimum, "{maximum}", values.RangeMaximum}
	default:
		return nil
	}
	if template == "" {
		return nil
	}
	// A trailing optional placeholder ({alternative}) leaves a space behind when
	// its value is empty.
	detail := strings.TrimSpace(strings.NewReplacer(pairs...).Replace(template))
	return &Error{
		Code:           code,
		Operation:      "validate_provider_input",
		Detail:         detail,
		UserFacing:     true,
		DetailTemplate: template,
		DetailValues:   pairs,
	}
}

// PlanSourceFaceLimitRefusal is the Schema refusal of a whole plan whose
// earlier step would deliver more triangles than a later step's source limit
// accepts (#121). It is nil when the Schema declares no text. The Error is
// UserFacing like InputRefusal; the values are service names, counts and the
// compatible choices computed from the Schema declarations.
func (messages ExecutionMessages) PlanSourceFaceLimitRefusal(sourceService, service string, estimate, limit int64, choices string) *Error {
	template := messages.PlanSourceFaceLimit
	if template == "" {
		return nil
	}
	pairs := []string{
		"{source_service}", sourceService, "{service}", service,
		"{estimate}", strconv.FormatInt(estimate, 10), "{limit}", strconv.FormatInt(limit, 10),
		"{choices}", choices,
	}
	return &Error{
		Code:           ErrInvalidInput,
		Operation:      "validate_plan_source_limit",
		Detail:         strings.NewReplacer(pairs...).Replace(template),
		UserFacing:     true,
		DetailTemplate: template,
		DetailValues:   pairs,
	}
}

// FitPixels is the largest width×height with the same aspect ratio as the
// given size whose pixel count is at most maxPixels (#801). A size already
// within the limit is returned unchanged; each side is at least 1.
func FitPixels(width, height, maxPixels int64) (int64, int64) {
	if width <= 0 || height <= 0 || maxPixels <= 0 || width <= maxPixels/height {
		return width, height
	}
	scale := math.Sqrt(float64(maxPixels) / (float64(width) * float64(height)))
	fitWidth := max(int64(math.Floor(float64(width)*scale)), 1)
	fitHeight := max(int64(math.Floor(float64(height)*scale)), 1)
	// Floating point may land one step over, and a side clamped to 1 leaves
	// the other far over for an extreme aspect ratio: fit the longer side to
	// the shorter directly instead of walking it down one pixel at a time.
	if fitWidth*fitHeight > maxPixels {
		if fitWidth >= fitHeight {
			fitWidth = max(maxPixels/fitHeight, 1)
		} else {
			fitHeight = max(maxPixels/fitWidth, 1)
		}
	}
	return fitWidth, fitHeight
}

// FormatNames lists the file formats a parameter takes for a person to read:
// its extensions in capitals ("GLB, GLTF"), or its media types without any.
func (parameter Parameter) FormatNames() string {
	names := make([]string, 0, len(parameter.Extensions))
	for _, extension := range parameter.Extensions {
		if name := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(extension), ".")); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		names = parameter.MediaTypes
	}
	return strings.Join(names, ", ")
}
