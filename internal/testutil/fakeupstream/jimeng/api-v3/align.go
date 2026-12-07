package jimengapiv3

import (
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/align"
)

// OfficialBase is the official base URL the Catalog's jimeng_base_url
// defaults to, plus the api/v3 route version.
const OfficialBase = "https://ark.cn-beijing.volces.com/api/v3"

// Model is the image model of the alignment round of 2026-10-29: the Seedream
// 4.5 the Catalog's Offerings sent then (the wire samples and alignment probes
// use it). Seedream 4.5 has been stopped upstream since 2026-11-24 and is gone
// from the Catalog and the fake (#933): the fake answers it, like any model it
// does not serve, with the recorded 404 (#930), and an official run of this
// profile would get the same, so the profile below has no replayable baseline
// and its committed alignment report (testdata/alignment-report.*) is the
// historical record of that round. A new round (#932) has to name a live model
// (the Catalog's Seedream 5.5 sends doubao-seedream-5-5-261028, whose one real
// sample is testdata/jimeng-api-v3-seedream-5-5-text-to-image-2026-12-07) and
// is a real, paid call that needs its own declaration and consent.
const Model = "doubao-seedream-4-5-251128"

func body(prompt, format string, extra map[string]any) map[string]any {
	request := map[string]any{
		"model": Model, "prompt": prompt, "size": "2048x2048", "sequential_image_generation": "disabled",
		"watermark": false, "response_format": format, "optimize_prompt_options": map[string]any{"mode": "standard"},
	}
	for key, value := range extra {
		request[key] = value
	}
	return request
}

// Profile is the alignment script of the Jimeng fake. The smallest size the
// model accepts (2048x2048) and one request per response shape; each paid
// request is sent once.
//
// The steps after "edits-b64" are the acceptance round of #540 (opt-in: an official
// run sends them only when -steps names them; each is marked paid because the service bills it when it
// accepts it): the Catalog's 4096x4096 text-to-image and two-reference edit, a
// sequential request that asks for at most two pictures, and a size below the
// documented minimum area (1024x1024 is 1048576 pixels, the documented minimum
// is 3686400): the expected answer is a free 400 InvalidParameter. Their
// official answers are not committed yet, so the fake's matching behavior stays
// constructed-from-docs until a real run replaces it.
func Profile() align.Profile {
	reference := align.DataURI(align.ReferencePNG(512))
	translucent := align.DataURI(align.TranslucentPNG(512))
	return align.Profile{
		Provider: "jimeng", API: "api-v3", Official: OfficialBase,
		Steps: []align.Step{
			{Name: "generations-no-auth", Method: "POST", Path: "/images/generations", NoAuth: true,
				Body: body("a plain red cube on a white background", "b64_json", nil)},
			{Name: "generations-invalid", Method: "POST", Path: "/images/generations", Body: map[string]any{"model": Model}},
			{Name: "generations-b64", Method: "POST", Path: "/images/generations", Paid: true,
				Body: body("a plain red cube on a white background", "b64_json", nil)},
			{Name: "generations-url", Method: "POST", Path: "/images/generations", Paid: true,
				Body: body("a plain red cube on a white background", "url", nil), Fetch: []string{"data.*"}},
			{Name: "edits-b64", Method: "POST", Path: "/images/generations", Paid: true,
				Body: body("make the sphere blue", "b64_json", map[string]any{"image": []string{reference}})},
			{Name: "generations-4096", Method: "POST", Path: "/images/generations", Paid: true, OptIn: true,
				Body: body("a plain red cube on a white background", "b64_json", map[string]any{"size": "4096x4096"})},
			{Name: "edits-two-references-4096", Method: "POST", Path: "/images/generations", Paid: true, OptIn: true,
				Body: body("recolor the shapes to bright green and keep the layout unchanged", "b64_json",
					map[string]any{"size": "4096x4096", "image": []string{reference, translucent}})},
			{Name: "generations-sequential-max2", Method: "POST", Path: "/images/generations", Paid: true, OptIn: true,
				Body: body("two simple icons of a red cube, one from the front and one from above, white background", "b64_json",
					map[string]any{"sequential_image_generation": "auto",
						"sequential_image_generation_options": map[string]any{"max_images": 2}})},
			{Name: "generations-invalid-size", Method: "POST", Path: "/images/generations", Paid: true, OptIn: true,
				Body: body("a plain red cube on a white background", "b64_json", map[string]any{"size": "1024x1024"})},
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
			"每个付费请求只发一次：2048x2048（模型接受的最小尺寸）；b64_json 与 url 两种响应形态各一次，图生图一次（b64_json）。Plinth 的 Offering 把 response_format 固定为 b64_json，url 形态由 Adapter 支持但目前不被 Schema 使用。",
			"（OptIn：默认的官方运行不发这些步骤，只有 -steps 点名才发，每次发起前按 AGENTS.md 说明次数与预计费用并取得当次同意）验收一轮（#540）新增的四个步骤（generations-4096、edits-two-references-4096、generations-sequential-max2、generations-invalid-size）各发一次，没有官方样本：4096x4096 的响应字段与尺寸、两张参考图（其一带 alpha）的顺序与前缀、组图实际张数与 usage.generated_images、低于官方面积下限（3686400 像素）的 400 信封都是真实运行要取的证据，fake 的对应行为在那之前是 constructed-from-docs。",
			"图生图的 `image`（data URI 数组）在样本里是不透明占位 ok（wirefixture 的标识符投影拒绝 data URI），fake 只检查提示词。",
			"官方签名 URL 用 TOS V4 签名（X-Tos-Expires=86400）；样本把它投影成占位。已过期 URL 的响应不是自然过期观测，而是把 X-Tos-Date 改到过去后由官方主机返回的 403 JSON（Code=AccessDenied、Message=Request has expired）。",
			"内容审核拒绝、402、429、5xx 没有在官方 API 上触发，fake 沿用真实 400 信封并换成文档里的 code。",
			"本脚本的请求模型是已停服的 Seedream 4.5（2026-11-24 停服；#933 起 Catalog 与 fake 都不再有它）：fake 与官方现在对它都答 404 InvalidEndpointOrModel.NotFound，所以脚本已无可回放的基线，随附的对齐报告只是 2026-10-29 那一轮的历史记录；换成仍在服务的模型重做一轮见 #932（真实调用，须先声明并取得当次同意）。",
		},
		Notes: align.Notes{},
	}
}
