// Package modelimport is the closed registry of raw model formats a person may
// import (#949). A format has a cheap signature check, run when the file is
// uploaded, and a converter, run inside the import Task. Formats are declared
// in the Product Schema by ID; this registry is the wire knowledge Go keeps
// (magic numbers and converters). Catalog refuses a declared ID that has no
// entry here, and the adapter never reads a format the Schema did not declare.
//
// Today only .glb is registered. Its converter is a pass-through: the bytes
// are validated under the upload profile and emitted unchanged. Other formats
// and the stripping of skeletons and animation join this registry later; they
// reuse Result.Notices for the "ignored" hint, so no contract change is needed.
package modelimport

import (
	"context"
	"encoding/binary"
	"errors"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// HeadBytes is how much of a file a signature check may look at.
const HeadBytes = 512

// Result is what a converter produced. Notices are stable codes whose copy the
// Product Schema owns (task.notice.<code>); a pass-through never sets one.
type Result struct {
	Body    []byte
	Notices []string
}

// Format is one importable source format.
type Format struct {
	ID        string
	Extension string
	MediaType string
	// Sniff reports whether the file's first bytes and total size look like
	// this format. It is a cheap upload-time check, not validation.
	Sniff func(head []byte, size int64) error
	// Convert makes the static GLB the import Task delivers.
	Convert func(ctx context.Context, raw []byte, policy modelinput.Policy) (Result, error)
}

// SignatureError says why a file does not look like the format its extension
// names. Its text is shown to the person who uploaded it.
type SignatureError struct{ Reason string }

func (e *SignatureError) Error() string { return "model_import.signature." + e.Reason }

var formats = []Format{{
	ID: "glb", Extension: glbFormat.Extension, MediaType: glbFormat.MediaType,
	Sniff: sniffGLB,
	Convert: func(ctx context.Context, raw []byte, policy modelinput.Policy) (Result, error) {
		// Pass-through is defined as "the original bytes pass static-glb-v1",
		// not "nothing to strip was found", so there is one predicate.
		if _, err := modelinput.ValidateGLBBytes(ctx, raw, policy); err != nil {
			return Result{}, err
		}
		return Result{Body: raw}, nil
	},
}}

// glbFormat is the Schema-side identity of the format, the one Catalog
// validation reads; the converters here must carry the same extension and media
// type (checked in tests).
var glbFormat, _ = schema.ImportFormatByID("glb")

// ByID returns the registered format with this ID.
func ByID(id string) (Format, bool) {
	for _, format := range formats {
		if format.ID == id {
			return format, true
		}
	}
	return Format{}, false
}

// ByExtension returns the registered format of a file extension such as ".glb".
func ByExtension(extension string) (Format, bool) {
	extension = strings.ToLower(extension)
	for _, format := range formats {
		if format.Extension == extension {
			return format, true
		}
	}
	return Format{}, false
}

func sniffGLB(head []byte, size int64) error {
	if len(head) < 12 {
		return &SignatureError{Reason: "truncated"}
	}
	if string(head[:4]) != "glTF" {
		return &SignatureError{Reason: "magic"}
	}
	if binary.LittleEndian.Uint32(head[4:8]) != 2 {
		return &SignatureError{Reason: "version"}
	}
	if int64(binary.LittleEndian.Uint32(head[8:12])) != size {
		return &SignatureError{Reason: "length"}
	}
	return nil
}

// Describe is the text a person reads for a signature failure.
func Describe(err error) string {
	var signature *SignatureError
	if !errors.As(err, &signature) {
		return "文件内容与扩展名不符"
	}
	switch signature.Reason {
	case "truncated":
		return "文件太短，不是完整的 GLB 文件"
	case "version":
		return "只支持 glTF 2.0 的 GLB 文件"
	case "length":
		return "GLB 文件长度与文件头记录的不一致，文件可能已损坏或被截断"
	default:
		return "文件内容不是 GLB（文件头不符），请确认扩展名与实际格式一致"
	}
}

var unsupportedReasons = map[string]string{
	"skin":               "含骨骼（蒙皮）",
	"morph":              "含变形目标（morph targets）",
	"camera":             "含相机",
	"uri":                "引用了外部文件",
	"data_uri":           "含 data URI 内嵌资源",
	"extensions":         "使用了 glTF 扩展（包括 Draco、meshopt 压缩）",
	"sparse":             "使用了稀疏 accessor",
	"buffer_count":       "含多个缓冲区",
	"image_format":       "含 PNG、JPEG 以外的贴图格式",
	"primitive_mode":     "含三角面以外的图元",
	"attribute_semantic": "含不支持的顶点属性",
	"gltf_version":       "不是 glTF 2.0",
	"matrix_accessor":    "含不支持的矩阵数据",
	"unsupported_field":  "含不支持的内容（如动画）",
}

var limitReasons = map[string]string{
	"byte_limit":              "文件超过当前可导入的静态模型大小上限（比上传上限更小）",
	"json_byte_limit":         "模型描述数据过大",
	"json_depth_limit":        "模型描述数据层级过深",
	"element_limit":           "模型描述数据元素过多",
	"vertex_limit":            "顶点数超过当前上限",
	"triangle_limit":          "三角面数超过当前上限",
	"node_limit":              "节点数超过当前上限",
	"work_limit":              "模型过于复杂，超过当前的处理预算",
	"image_pixel_limit":       "单张贴图像素超过当前上限",
	"total_image_pixel_limit": "贴图像素总量超过当前上限",
}

// Explain turns a converter or signature failure into the sentence a person
// reads when an import cannot be made. It names the concrete cause and says
// that nothing was imported, so the next step (choose another file) is clear.
func Explain(err error) string {
	var signature *SignatureError
	if errors.As(err, &signature) {
		return "无法导入：" + Describe(err) + "。"
	}
	var input *modelinput.Error
	if !errors.As(err, &input) {
		return "无法导入：文件处理未完成，请重试或换一个文件。"
	}
	switch input.Kind {
	case modelinput.Unsupported:
		cause, known := unsupportedReasons[input.Reason]
		if !known {
			cause = "含当前不支持的内容"
		}
		return "无法导入：这个 GLB " + cause + "，目前只支持不含骨骼、动画、压缩和外部引用的静态模型。本次没有生成模型，请换一个文件。"
	case modelinput.Limit:
		cause, known := limitReasons[input.Reason]
		if !known {
			cause = "超过当前的导入上限"
		}
		return "无法导入：" + cause + "。本次没有生成模型，请换一个更小或更简单的文件。"
	default:
		return "无法导入：文件已损坏或不是合法的 GLB（" + input.Reason + "）。本次没有生成模型，请换一个文件。"
	}
}
