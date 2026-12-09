package modelimport

import (
	"errors"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// Refusal is why a file cannot be imported. Reason is one of schema.ImportReasons
// and is all a client or the public Task projection sees: the wording is a
// Product Schema message (failure.reason.import_<reason>), written in the
// reader's language. Arg fills that message's one {detail} placeholder (a
// format name or an extension name). Cause is diagnostic and never leaves the
// server.
type Refusal struct {
	Reason string
	Arg    string
	Cause  error
}

func (r *Refusal) Error() string {
	if r.Cause != nil {
		return "model_import." + r.Reason + ": " + r.Cause.Error()
	}
	return "model_import." + r.Reason
}
func (r *Refusal) Unwrap() error { return r.Cause }

func refuse(reason, arg string, cause error) *Refusal {
	return &Refusal{Reason: reason, Arg: arg, Cause: cause}
}

// ReasonKey is the Schema message key of the refusal.
func (r *Refusal) ReasonKey() string { return schema.ImportReasonKey(r.Reason) }

// Class sorts a refusal the way the HTTP and Generation layers do.
type Class int

const (
	// ClassInput: the person's file is the problem; another file fixes it.
	ClassInput Class = iota
	// ClassLimit: the file is over a declared budget.
	ClassLimit
	// ClassUnsupported: the file uses something this import does not take.
	ClassUnsupported
	// ClassUnavailable: the local service could not run; trying again may work.
	ClassUnavailable
)

func (r *Refusal) Class() Class {
	switch r.Reason {
	case "limit_size", "limit_geometry", "limit_nodes", "limit_work", "limit_texture", "limit_text":
		return ClassLimit
	case "unsupported_format", "draco", "meshopt", "required_extension", "unsupported_transform", "version":
		return ClassUnsupported
	case "unavailable":
		return ClassUnavailable
	}
	return ClassInput
}

// reasonText is the diagnostic wording of a reason: what the Agent tools and
// the server log show. It must equal the default-language Schema message of
// the same reason (a test reads the default Catalog), so the two cannot drift;
// the person reads the Schema text in their own language.
var reasonText = map[string]string{
	"unsupported_format":    "无法导入：暂不支持这种格式的文件。目前可以导入 GLB、glTF（自包含）、OBJ、STL、PLY。本次没有生成模型，请换一个文件。",
	"truncated":             "无法导入：文件太短，不是完整的 {detail} 文件。本次没有生成模型，请换一个文件。",
	"format_mismatch":       "无法导入：文件内容不是 {detail}（文件头不符），请确认扩展名与实际格式一致。本次没有生成模型，请换一个文件。",
	"version":               "无法导入：只支持 glTF 2.0 的 {detail} 文件。本次没有生成模型，请换一个文件。",
	"length":                "无法导入：{detail} 文件的长度与文件头记录的不一致，文件可能已损坏或被截断。本次没有生成模型，请换一个文件。",
	"corrupt":               "无法导入：文件已损坏或结构不合法，无法读取。本次没有生成模型，请换一个文件。",
	"draco":                 "无法导入：这个模型使用了 Draco 压缩，目前无法读取。请在建模软件导出时关闭 Draco 压缩，再重新导出。本次没有生成模型。",
	"meshopt":               "无法导入：这个模型使用了 meshopt 压缩，目前无法读取。请在导出时关闭 meshopt 压缩，再重新导出。本次没有生成模型。",
	"required_extension":    "无法导入：这个模型必须依赖扩展 {detail}，目前无法读取。请在导出时关闭该扩展，再重新导出。本次没有生成模型。",
	"external_buffer":       "无法导入：这个 glTF 引用了外部文件（如 .bin），单个文件无法导入。请导出为 GLB，或选择把资源内嵌的 glTF。本次没有生成模型。",
	"no_geometry":           "无法导入：文件里没有可用的三角面网格。本次没有生成模型，请换一个文件。",
	"unsupported_transform": "无法导入：模型含有剪切等无法保留的变换。请在建模软件里应用变换后重新导出。本次没有生成模型。",
	"corrupt_texture":       "无法导入：模型的贴图已损坏，无法读取。本次没有生成模型，请换一个文件。",
	"limit_size":            "无法导入：文件超过当前可导入的大小上限。本次没有生成模型，请换一个更小的文件。",
	"limit_geometry":        "无法导入：模型的顶点或三角面数超过当前上限。请先在建模软件里减面后再导入。本次没有生成模型。",
	"limit_nodes":           "无法导入：模型的节点数量超过当前上限。本次没有生成模型，请换一个更简单的文件。",
	"limit_work":            "无法导入：模型过于复杂，超过当前的处理预算。本次没有生成模型，请换一个更小或更简单的文件。",
	"limit_texture":         "无法导入：模型的贴图像素超过当前上限。本次没有生成模型，请缩小贴图后重新导出。",
	"limit_text":            "无法导入：文本模型文件的某一行或某个面过长，超过处理上限。本次没有生成模型，请换一个文件。",
	"output_invalid":        "无法导入：转换后的模型没有通过平台的静态模型校验。本次没有生成模型，请换一个文件。",
	"unavailable":           "本地导入暂时不可用，请稍后重试。",
}

// ReasonText is the diagnostic sentence of a reason with {detail} filled.
func ReasonText(reason, arg string) string {
	text, known := reasonText[reason]
	if !known {
		text = reasonText["corrupt"]
	}
	return strings.ReplaceAll(text, "{detail}", arg)
}

// Text is the diagnostic sentence of the refusal.
func (r *Refusal) Text() string { return ReasonText(r.Reason, r.Arg) }

// RefusalOf returns the Refusal inside err, translating a modelinput failure
// into the import's own reasons so every refusal a caller sees has one shape.
func RefusalOf(err error) *Refusal {
	var refusal *Refusal
	if errors.As(err, &refusal) {
		return refusal
	}
	var input *modelinput.Error
	if !errors.As(err, &input) {
		return refuse("unavailable", "", err)
	}
	switch input.Kind {
	case modelinput.Limit:
		switch input.Reason {
		case "vertex_limit", "triangle_limit":
			return refuse("limit_geometry", "", err)
		case "node_limit":
			return refuse("limit_nodes", "", err)
		case "image_pixel_limit", "total_image_pixel_limit":
			return refuse("limit_texture", "", err)
		case "byte_limit", "json_byte_limit":
			return refuse("limit_size", "", err)
		}
		return refuse("limit_work", "", err)
	case modelinput.Unsupported:
		switch input.Reason {
		case "gltf_version":
			return refuse("version", "glTF", err)
		}
		return refuse("output_invalid", "", err)
	case modelinput.InvalidPolicy, modelinput.IO, modelinput.Canceled:
		return refuse("unavailable", "", err)
	}
	switch input.Reason {
	case "image_structure", "image_pixels":
		return refuse("corrupt_texture", "", err)
	case "empty_scene", "empty_geometry", "empty_primitive":
		return refuse("no_geometry", "", err)
	}
	return refuse("corrupt", "", err)
}

// Code is the Generation error code of the refusal, the one the HTTP layer maps
// to a status and Generation records on a failed step.
func (r *Refusal) Code() schema.ErrorCode {
	switch r.Class() {
	case ClassLimit:
		return schema.ErrModelInputLimit
	case ClassUnsupported:
		return schema.ErrUnsupportedModelInput
	case ClassUnavailable:
		return schema.ErrUnavailable
	}
	return schema.ErrInvalidModelInput
}

// DomainError is the refusal as a requester-facing domain error: Detail is the
// default-language sentence, and the template and its one value let the HTTP
// layer write it again in the reader's language from the Schema's own text
// (the Schema message of a reason equals reasonText, so the template is found
// in the Localization table).
func (r *Refusal) DomainError(operation string) *schema.Error {
	text, known := reasonText[r.Reason]
	if !known {
		text = reasonText["corrupt"]
	}
	return &schema.Error{
		Code: r.Code(), Operation: operation, UserFacing: true,
		Detail: r.Text(), DetailTemplate: text, DetailValues: []string{"{detail}", r.Arg},
		Cause: r,
	}
}
