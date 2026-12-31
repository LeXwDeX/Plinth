package bailiancompatv1

import (
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/align"
)

// OfficialBase is the documented Beijing address. {WorkspaceId} is the
// customer's own workspace: an official run has to be given the real address.
const OfficialBase = "https://{WorkspaceId}.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"

// body is the request body the platform sends for a Qwen-Image 3.5 Offering
// (the Catalog's request_template plus its default parameters). 1024x1024 is
// in the cheaper 1K price tier.
func body(prompt, format string, extra map[string]any) map[string]any {
	request := map[string]any{
		"model": Model, "prompt": prompt, "size": "1024x1024", "n": 1, "force_rgba": false,
		"prompt_extend": false, "watermark": false, "response_format": format,
	}
	for key, value := range extra {
		request[key] = value
	}
	return request
}

// Profile is the alignment script of the Bailian fake (#1480). It has not been
// run against the official address. The API has real answers already (testdata,
// taken through a model gateway), so every paid step is OptIn: one real call per
// API, and another parameter form needs its own declaration and consent first.
func Profile() align.Profile {
	const prompt = "a plain red cube on a white background"
	reference := align.DataURI(align.ReferencePNG(64))
	const path = "/images/generations"
	return align.Profile{
		Provider: "bailian", API: "compatible-mode-v1", Official: OfficialBase,
		Steps: []align.Step{
			{Name: "generations-no-auth", Method: "POST", Path: path, NoAuth: true, Body: body(prompt, "b64_json", nil)},
			{Name: "generations-invalid", Method: "POST", Path: path, Body: map[string]any{"model": Model}},
			{Name: "generations-b64", Method: "POST", Path: path, Paid: true, OptIn: true, Body: body(prompt, "b64_json", nil)},
			{Name: "edits-b64", Method: "POST", Path: path, Paid: true, OptIn: true,
				Body: body("make the sphere blue", "b64_json", map[string]any{"image": []string{reference}, "consistent_edit": false})},
			{Name: "generations-url-transparent", Method: "POST", Path: path, Paid: true, OptIn: true,
				Body:  body("a plain red cube, the area around the cube is transparent", "url", map[string]any{"force_rgba": true}),
				Fetch: []string{"data.*"}},
		},
		Capture: align.CaptureConfig{
			Connection: "bailian", Scenario: "bailian-compatible-mode-v1-alignment", APIVersion: "v1", AliasBaseHost: true,
			PublicHosts: []string{"dashscope-result-sz.oss-cn-shenzhen.aliyuncs.com"},
			Projection: map[string]string{
				"b64_json": "text", "created": "timestamp", "image": "opaque", "url": "url", "message": "text",
				"output_width": "number", "output_height": "number", "input_image_count": "number", "output_image_count": "number",
			},
		},
		RequestNotes: []string{
			"本脚本没有在官方地址上跑过，所以没有对齐报告。已有的真实样本是 2026-12-31 经模型网关（OpenAI 兼容、上游为百炼）一次性探测的三个应答（testdata/bailian-compatible-mode-v1-*-2026-12-31，provenance 为 derived）：2048x2048 透明底文生图、2688x1512 持续编辑图生图、force_rgba 与 consistent_edit 同开的 400。官方地址含客户自己的业务空间 ID，运行时须另行给出。",
			"付费步骤都标 OptIn：同一 API 已有真实样本，默认的官方运行不发，只有 -steps 点名才发。它们与样本的参数形态不同（1K 计价档、consistent_edit=false、url 结果），要发须先在 Issue 声明并取得当次同意。",
			"每个付费步骤只发一次，尺寸 1024x1024（1K 计价档）；请求体按平台 Adapter 对 Qwen-Image 3.5 Offering 实际发送的字段。",
		},
		Notes: align.Notes{},
	}
}
