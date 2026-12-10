package catalog_test

import (
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// TestGeminiOfferingsDeclareChatImageContract 校验目录里**全部** Google 图片
// Offering 的图像契约与尺寸字段映射：目前只有 gemini-generate-content.v1beta，
// 即 Google 原生 generateContent（Nano Banana 3，#1119）。网关 OpenAI 兼容
// chat/completions 的 gemini-images.v1（Gemini 3 Pro）随 #1124 从目录移除，
// 适配器代码与 fake 作为格式夹具保留，目录里再出现它或任何别的 adapter_key
// 都使测试失败，须先补契约。模型清单从目录派生，不在测试里另抄模型名。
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
	if len(checked) != 1 || checked["gemini-generate-content.v1beta"] != 2 {
		t.Fatalf("目录中的 Google 图片 Offering 数量不对: %v", checked)
	}
}
