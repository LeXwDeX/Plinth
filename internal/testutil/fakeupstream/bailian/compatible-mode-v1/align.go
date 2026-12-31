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

// Profile is the alignment script of the Bailian fake (#1480). No official run
// has been made: every paid step needs its own declaration and consent first.
func Profile() align.Profile {
	const prompt = "a plain red cube on a white background"
	reference := align.DataURI(align.ReferencePNG(64))
	const path = "/images/generations"
	return align.Profile{
		Provider: "bailian", API: "compatible-mode-v1", Official: OfficialBase,
		Steps: []align.Step{
			{Name: "generations-no-auth", Method: "POST", Path: path, NoAuth: true, Body: body(prompt, "b64_json", nil)},
			{Name: "generations-invalid", Method: "POST", Path: path, Body: map[string]any{"model": Model}},
			{Name: "generations-b64", Method: "POST", Path: path, Paid: true, Body: body(prompt, "b64_json", nil)},
			{Name: "edits-b64", Method: "POST", Path: path, Paid: true,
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
			"还没有向官方发过任何请求（#1480 只用 fake），所以没有真实样本与对齐报告。官方地址含客户自己的业务空间 ID，运行时须另行给出。",
			"每个付费步骤只发一次，尺寸 1024x1024（1K 计价档）；请求体按平台 Adapter 对 Qwen-Image 3.5 Offering 实际发送的字段。",
		},
		Notes: align.Notes{},
	}
}
