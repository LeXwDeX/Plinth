package geminigeneratecontentv1beta

import (
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/align"
)

// Profile is the alignment script of the native generateContent fake. The
// alignment CLI sends the key as "Authorization: Bearer", while this API takes
// x-goog-api-key, so only the unauthenticated probe can run through it; the
// real behaviour was recorded by hand on 2026-12-10 (the committed samples:
// the 1K text-to-image and image-to-image probes, then the 2K 3:4 and the 4K
// 1:1, 16:9 and 3:4 text-to-image cells and the 4K 1:1 image-to-image cell)
// and the rest is constructed from the official pages
// (see the register).
func Profile() align.Profile {
	return align.Profile{
		Provider: "gemini", API: "generate-content-v1beta", Official: OfficialBase,
		Steps: []align.Step{
			{Name: "generate-no-auth", Method: "POST", Path: "/models/" + Model + ":" + method, NoAuth: true,
				Body: map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "a plain red cube on a white background"}}}},
					"generationConfig": map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}}}},
		},
		Capture: align.CaptureConfig{
			Connection: "gemini", Scenario: "gemini-generate-content-v1beta-alignment", APIVersion: "v1beta", AliasBaseHost: true,
		},
		RequestNotes: []string{
			"对齐脚本的 CLI 固定发 Authorization: Bearer，而这个 API 用 x-goog-api-key，所以只留无鉴权探针；成功路径与图生图的真实形态由 2026-12-10 的两次手工探测（已入库的脱敏样本）记录。",
			"网关契约来自 Google 官方 generateContent 页面；网关没有公开文档，网关特有的行为（缺 key 的应答、错误信封）没有在原生路径上观测过，登记表标 gap。",
		},
		Notes: align.Notes{},
	}
}
