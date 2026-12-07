package jimengapiv3

import (
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/align"
)

// OfficialBase is the official base URL the Catalog's jimeng_base_url
// defaults to, plus the api/v3 route version.
const OfficialBase = "https://ark.cn-beijing.volces.com/api/v3"

// Model is the image model the profile sends: Seedream 5.5, the build the
// Catalog's Offerings jimeng/seedream-5-5/text-to-image and image-to-image send
// (#819); its one real sample is testdata/jimeng-api-v3-seedream-5-5-text-to-image-2026-12-07.
// The profile's earlier model, Seedream 4.5 (doubao-seedream-4-5-251128), has
// been stopped upstream since 2026-11-24 and is gone from the Catalog and the
// fake (#933): both answer it with the recorded 404 (#930). The committed
// alignment report (testdata/alignment-report.*) is the record of the
// 2026-10-29 round, which asked for 4.5; it is regenerated when the 5.5 round
// of #932 has run (a real, paid call that needs its own declaration and
// consent).
const Model = "doubao-seedream-5-5-261028"

// body is the request body the platform Adapter (jimeng-images.v1, the
// Offering's request_template plus its default parameters) sends for a 1024x1024
// PNG with the product's fixed result transport and no watermark. Seedream 5.5
// has no group generation and no optimize_prompt_options, so neither field is
// sent. size is the 1K square (1048576 pixels, 4096 output tokens as the
// sample reports), the size of the one real sample, so the round compares like
// with like; it is far below the Offering's default 2880x2880. It is not the
// documented minimum (921600 total pixels, e.g. 1280x720): a WxH at that floor
// would be marginally cheaper if the service bills by output tokens.
func body(prompt, format string, extra map[string]any) map[string]any {
	request := map[string]any{
		"model": Model, "prompt": prompt, "size": "1024x1024", "background": "auto", "output_format": "png",
		"watermark": false, "response_format": format,
	}
	for key, value := range extra {
		request[key] = value
	}
	return request
}

// Profile is the alignment script of the Jimeng fake, for Seedream 5.5 (#932).
// One request per response shape at 1024x1024 (the 1K square of the real
// sample, 4096 output tokens): each paid request is sent once.
//
// generations-b64 already has a real sample (2026-12-07), so it is opt-in: an
// official run sends it only when -steps names it, and it is not repeated in
// the 5.5 round. generations-invalid-size is the other opt-in step: a size
// below the documented minimum area (512x512 is 262144 pixels, the documented
// minimum is 921600), expected to answer a 400 InvalidParameter; it is marked
// paid because the service bills it if it accepts the request.
//
// Not carried over from the 4.5 round (#540): the 4096x4096 text-to-image and
// two-reference edit (5.5 tops out at 2880x2880, 8294400 pixels), the
// sequential group request (5.5 has no group generation) and the 4.5 size
// limits. 5.5 itself takes 1 to 10 reference pictures, so a multi-reference edit
// is a valid 5.5 request; this round does not script one (it would be another
// paid API to declare), and the fake's multi-reference behavior stays
// constructed.
func Profile() align.Profile {
	reference := align.DataURI(align.ReferencePNG(64))
	return align.Profile{
		Provider: "jimeng", API: "api-v3", Official: OfficialBase,
		Steps: []align.Step{
			{Name: "generations-no-auth", Method: "POST", Path: "/images/generations", NoAuth: true,
				Body: body("a plain red cube on a white background", "b64_json", nil)},
			{Name: "generations-invalid", Method: "POST", Path: "/images/generations", Body: map[string]any{"model": Model}},
			{Name: "generations-b64", Method: "POST", Path: "/images/generations", Paid: true, OptIn: true,
				Body: body("a plain red cube on a white background", "b64_json", nil)},
			{Name: "generations-url", Method: "POST", Path: "/images/generations", Paid: true,
				Body: body("a plain red cube on a white background", "url", nil), Fetch: []string{"data.*"}},
			{Name: "edits-b64", Method: "POST", Path: "/images/generations", Paid: true,
				Body: body("make the sphere blue", "b64_json", map[string]any{"image": []string{reference}})},
			{Name: "generations-invalid-size", Method: "POST", Path: "/images/generations", Paid: true, OptIn: true,
				Body: body("a plain red cube on a white background", "b64_json", map[string]any{"size": "512x512"})},
		},
		Capture: align.CaptureConfig{
			Connection: "jimeng", Scenario: "jimeng-api-v3-alignment", APIVersion: "v3",
			PublicHosts: []string{"ark.cn-beijing.volces.com", "ark-content-generation-v2-cn-beijing.tos-cn-beijing.volces.com"},
			Projection: map[string]string{
				"b64_json": "text", "created": "timestamp", "image": "opaque", "url": "url", "message": "text",
				"generated_images": "number", "output_tokens": "number", "total_tokens": "number",
			},
		},
		RequestNotes: []string{
			"每个付费请求只发一次：1024x1024（1K 正方形，与唯一的真实样本同尺寸，响应 usage 为 4096 output tokens；官方面积下限是 921600 像素，如 1280x720，1024x1024 不是最小值）；url 响应形态一次（随后取回签名 URL 的图片字节），图生图一次（b64_json，一张 64x64 参考图，官方下限 15 像素）。请求体按平台 Adapter（jimeng-images.v1）对 5.5 Offering 实际发送的形态：model、prompt、size、background（默认 auto）、output_format png、watermark false、response_format，图生图另有 image（data URI 数组）；5.5 没有组图与 optimize_prompt_options，不发这两类字段。Plinth 的 Offering 把 response_format 固定为 b64_json，url 形态由 Adapter 支持但目前不被 Schema 使用。",
			"generations-b64 已有 2026-12-07 的真实样本（testdata/jimeng-api-v3-seedream-5-5-text-to-image-2026-12-07），标 OptIn：默认的官方运行不发，只有 -steps 点名才发，对齐时不再发。该样本是本地直连探测，请求体没有 background 字段，而 Adapter 默认发送 background=auto，所以本脚本的请求比样本多这一个字段，真实运行里 generations-url 与 edits-b64 会第一次验证官方接受 background=auto。",
			"generations-invalid-size（OptIn）是低于官方面积下限（921600 像素）的 512x512，预期是 400 InvalidParameter；官方的 400 信封与 param 是要取的证据，fake 的对应行为在那之前是 constructed。需要发时按 AGENTS.md 说明次数与预计费用并取得当次同意；服务若接受请求会计费，所以标 Paid。",
			"没有沿用 4.5 一轮（#540）的 4096x4096 文生图、4096x4096 双参考图编辑与组图（max_images）三个步骤：5.5 最高 2880x2880（8294400 像素），不支持组图，这些请求对它没有意义；5.5 支持 1–10 张参考图，多参考图编辑对它有效，但这轮未进脚本（另一个付费 API，须另行声明），fake 的对应行为仍是 constructed；4.5 的 generations-invalid-size（1024x1024 小于 4.5 的面积下限）改为上面 5.5 的 512x512；4.5 的真实答复只保留在历史报告里。",
			"图生图的 `image`（data URI 数组）在样本里是不透明占位 ok（wirefixture 的标识符投影拒绝 data URI），fake 只检查提示词与参考图的格式和尺寸。",
			"官方签名 URL 用 TOS V4 签名（X-Tos-Expires=86400）；样本把它投影成占位。已过期 URL 的响应不是自然过期观测，而是把 X-Tos-Date 改到过去后由官方主机返回的 403 JSON（Code=AccessDenied、Message=Request has expired）。",
			"内容审核拒绝、402、429、5xx 没有在官方 API 上触发，fake 沿用真实 400 信封并换成文档里的 code。",
			"随附的对齐报告（testdata/alignment-report.*）是 2026-10-29 那一轮对已停服的 Seedream 4.5 的历史记录，不是 5.5 的对比结果；5.5 一轮真实调用完成后重新生成（#932）。",
		},
		Notes: align.Notes{},
	}
}
