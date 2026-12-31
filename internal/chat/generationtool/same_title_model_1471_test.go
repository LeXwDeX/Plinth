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
	t.Parallel()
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

	again := fixture1471(t, "上一张是 Meshy 的 Nano Banana 3 画的，再画一把木剑", google)
	again.command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: "refine_image", Arguments: again.command.Call.Arguments}}
	again.call(round1Of, "refine_image", string(again.command.Call.Arguments))
	again.wantSubmitted("repeated call")

	english := fixture1471(t, "draw a wooden sword with Meshy's Nano Banana 3", google)
	english.command.Options.Locale = "en"
	english.wantCorrected("English", "repeat this call with the same arguments")

	locked := fixture1471(t, "用 Meshy 的 Nano Banana 3 画一把木剑", "")
	locked.command.Options.ExplicitModelImage = "gemini-nano-banana-3"
	locked.wantSubmitted("a model picked for the session")
	plan := fixture1471(t, "用 Meshy 的 Nano Banana 3 画一把木剑", google)
	plan.command.Options.PlanContinuation = "plan"
	plan.wantSubmitted("an approved plan going on")

	off := fixture1471(t, "用 Meshy 的 Nano Banana 3 画一把木剑", google)
	off.schema.Processing.SellerCorrection = ""
	off.wantSubmitted("a Catalog without the text")
}

// The correction tells the Agent to run the named model, so a model the person
// declined must never be the one it names.
func TestADeclinedModelIsNotTheOneNamed_1471(t *testing.T) {
	t.Parallel()
	google, meshy := `,"model":"gemini-nano-banana-3"`, `,"model":"nano-banana-3"`
	for _, text := range []string{"别用 Meshy 的 Nano Banana 3，画一把木剑", "不要用 Nano Banana 3 (Meshy)，画一把木剑",
		"画一把木剑\n不要 Meshy's Nano Banana 3", "a wooden sword, not Meshy's Nano Banana 3"} {
		fixture1471(t, text, google).wantSubmitted(text)
	}
	fixture1471(t, "别用 gemini-nano-banana-3 画一把木剑", meshy).wantSubmitted("declined by model ID")
	for _, text := range []string{"不要 Gemini 的 Nano Banana 3，用 Meshy 的 Nano Banana 3 画一把木剑", "不要背景\n用 Meshy 的 Nano Banana 3 画一把木剑"} {
		fixture1471(t, text, google).wantCorrected(text, "model=nano-banana-3)")
	}
}

// A picture call handed back for its provider is no yes to a later 3D call that
// uses the wrong picture (#1463).
func TestAProviderCorrectionDoesNotExcuseAWrongPicture_1471(t *testing.T) {
	t.Parallel()
	f := newBoard753(t)
	f.command.Options.CanvasContext = nil
	f.command.History[2].Content = "用 Meshy 的 Nano Banana 3 画一把木剑，再把 @img2 做成 3D"
	f.gateway.offerings = append(f.gateway.offerings, fixture1471(t, "", "").gateway.offerings...)
	f.command.EarlierCalls = []chat.ToolCall{{ID: round0Of, Name: "refine_image",
		Arguments: []byte(`{"prompt":"a wooden sword","model":"gemini-nano-banana-3"}`)}}
	f.call(round1Of, "create_model_3d_from_image", `{"prompt":"model","reference_handles":["@img1"]}`)
	f.wantCorrected("wrong picture after a provider correction", "@img2")
}

// The English page shows Google's as "Nano Banana 3 (Latest)": the name the
// person sees counts like the Catalog's own.
func TestTheTranslatedModelNameNamesTheModel_1471(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"draw a wooden sword with Nano Banana 3 (Latest)", "draw a wooden sword with nano banana 3 (latest)"} {
		f := fixture1471(t, text, `,"model":"nano-banana-3"`)
		f.command.Options.Locale = "en"
		f.wantCorrected(text, "model=gemini-nano-banana-3)")
	}
	declined := fixture1471(t, "a wooden sword, not Nano Banana 3 (Latest)", `,"model":"nano-banana-3"`)
	declined.command.Options.Locale = "en"
	declined.wantSubmitted("declined by its translated name")
}
