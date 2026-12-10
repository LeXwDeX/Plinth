package catalog_test

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// TestGeminiOfferingsDeclareChatImageContract 校验目录里**全部** Google 图片
// Offering 的图像契约与尺寸字段映射，按 adapter_key 分两种格式：
// gemini-images.v1 是网关的 OpenAI 兼容 chat/completions（Gemini 3 Pro），
// gemini-generate-content.v1beta 是 Google 原生 generateContent（Nano Banana 3，
// #1119）。模型清单从目录派生：新增或移除 Google 图片身份时契约自动跟随，不在
// 测试里另抄一份模型名；出现第三种 adapter_key 时测试失败，须先补它的契约。
func TestGeminiOfferingsDeclareChatImageContract(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	checked := map[string]int{}
	for _, capability := range []generation.Capability{
		generation.TextToImage,
		generation.ImageToImage,
	} {
		for _, offering := range c.List(capability) {
			if offering.ProviderID != "gemini" {
				continue
			}
			checked[offering.AdapterKey]++
			var opts map[string]any
			_ = json.Unmarshal(offering.ProviderOptions, &opts)
			fields := map[string]string{}
			for _, parameter := range offering.Parameters {
				fields[parameter.Name] = parameter.WireName
			}
			switch offering.AdapterKey {
			case "gemini-images.v1":
				if opts["endpoint"] != "chat/completions" ||
					opts["auth_header"] != "Authorization" ||
					opts["auth_prefix"] != "Bearer " {
					t.Fatalf("wire contract: %s", offering.ProviderOptions)
				}
				if fields["aspect_ratio"] != "eca_image_config.aspect_ratio" ||
					fields["image_size"] != "eca_image_config.image_size" {
					t.Fatalf("dimensions missing: %#v", fields)
				}
			case "gemini-generate-content.v1beta":
				// The model rides in the path and the key in x-goog-api-key, never
				// in a bearer header (the Offering's own header wins over the
				// connection's, so it must be declared here).
				if opts["endpoint"] != "v1beta/models/"+offering.ModelID+":generateContent" ||
					opts["auth_header"] != "x-goog-api-key" || opts["auth_prefix"] != nil {
					t.Fatalf("native wire contract: %s", offering.ProviderOptions)
				}
				if fields["prompt"] != "contents.0.parts.0.text" ||
					fields["aspect_ratio"] != "generationConfig.imageConfig.aspectRatio" ||
					fields["image_size"] != "generationConfig.imageConfig.imageSize" {
					t.Fatalf("native fields: %#v", fields)
				}
			default:
				t.Fatalf("%s: Google image adapter %q has no contract test", offering.ID, offering.AdapterKey)
			}
			if offering.ModelID == "" || offering.Capability != capability {
				t.Fatalf("模型身份或能力错位: %#v", offering)
			}
		}
	}
	if checked["gemini-images.v1"] == 0 || checked["gemini-generate-content.v1beta"] != 2 {
		t.Fatalf("目录中的 Google 图片 Offering 数量不对: %v", checked)
	}
}
