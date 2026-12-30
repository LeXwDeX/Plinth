package generationtool_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

const (
	googleBanana1471 = "gemini/gemini-nano-banana-3/text-to-image"
	meshyBanana1471  = "meshy/nano-banana-3/text-to-image"
)

func fixture1471(t *testing.T, text, model string) *board753 {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	f := newBoard753(t)
	f.command.Options.CanvasContext = nil
	f.command.History[2].Content = text
	f.gateway.offerings = nil
	for _, id := range []generation.OfferingID{googleBanana1471, meshyBanana1471} {
		offering, found := product.Get(id)
		if !found {
			t.Fatalf("no Offering %q", id)
		}
		offering.NativePricing = nil
		f.gateway.offerings = append(f.gateway.offerings, offering)
	}
	f.call(round0Of, "refine_image", `{"prompt":"a wooden sword"`+model+`}`)
	return f
}

// Nano Banana 3 is sold by Google and by Meshy under one title and ids that
// look alike: sampled live, the Agent ran Google's for "Nano Banana 3 (Meshy)".
func TestAModelFromAnotherProviderThanTheOneNamedIsHandedBackOnce_1471(t *testing.T) {
	google, meshy := `,"model":"gemini-nano-banana-3"`, `,"model":"nano-banana-3"`
	for _, text := range []string{"用 Nano Banana 3 (Meshy) 画一把木剑", "用 Nano Banana 3（Meshy）画一把木剑", "用 Meshy 的 Nano Banana 3 画一把木剑"} {
		fixture1471(t, text, google).wantCorrected(text, "model=nano-banana-3)")
		fixture1471(t, text, "").wantCorrected(text+", no model given", "model=nano-banana-3)")
		fixture1471(t, text, meshy).wantSubmitted(text)
	}
	fixture1471(t, "用 Gemini 的 Nano Banana 3 画一把木剑", meshy).wantCorrected("Google's named", "model=gemini-nano-banana-3)")
	for _, text := range []string{"用 Nano Banana 3 画一把木剑", "画一把木剑，之后用 Meshy 做成 3D", "用 gemini-nano-banana-3 和 Meshy 的 Nano Banana 3 各画一把木剑"} {
		fixture1471(t, text, google).wantSubmitted(text)
	}

	again := fixture1471(t, "别用 Meshy 的 Nano Banana 3，画一把木剑", google)
	again.command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: "refine_image", Arguments: again.command.Call.Arguments}}
	again.call(round1Of, "refine_image", string(again.command.Call.Arguments))
	again.wantSubmitted("repeated call")
}
