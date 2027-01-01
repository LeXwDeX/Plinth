package generationtool

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #358: a synchronous input refusal that reached the kernel with a Schema
// reason is written in the turn's language. The Provider diagnostic stays
// out of the Agent's text, and the size/limit values are preserved.
func TestInputRefusalWritesSchemaReasonInBothLocales(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	tool := application.Chat.Tools[0]
	refusal := application.Runtime.GenerationMessages.InputRefusal(schema.InputRefusalTooLarge, schema.InputRefusalValues{
		Size: "10.03 MB", Limit: "10 MB",
	})
	if refusal == nil {
		t.Fatal("Schema declares no input refusal")
	}
	const diagnostic = "provider diagnostic 10.03 MB over 10 MB"
	provider := &generation.ProviderError{
		Failure: &generation.Failure{Class: generation.FailureInvalidInput, SafeDetail: diagnostic},
		Cause:   refusal,
	}
	wrapper := &generation.Error{Code: generation.ErrInvalidInput, Operation: "validate_provider_input",
		Detail: diagnostic, Cause: provider}
	executor := Executor{chat: application.Chat, texts: texts}
	for _, test := range []struct {
		locale string
		want   string
	}{
		{"en", "The source file is 10.03 MB, over the 10 MB limit."},
		{"zh-CN", "来源文件为 10.03 MB，超过上限 10 MB"},
	} {
		t.Run(test.locale, func(t *testing.T) {
			got := executor.refusalDetail(chat.ToolCommand{
				Tool: tool, Options: chat.TurnOptions{Locale: test.locale},
			}, wrapper, wrapper.Detail)
			if !strings.Contains(got, test.want) {
				t.Fatalf("refusal = %q, want %q", got, test.want)
			}
			if strings.Contains(got, "provider diagnostic") {
				t.Fatalf("SafeDetail reached the Agent: %q", got)
			}
			if test.locale == "en" && strings.Contains(got, "来源") {
				t.Fatalf("English refusal still has Chinese: %q", got)
			}
		})
	}
}

// #1062: the refusal of a named asset's format, as the input service answers
// it, reads in the turn's language with the formats and the next step.
func TestNamedAssetFormatRefusalInBothLocales1062(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	executor := Executor{chat: application.Chat, texts: texts}
	for _, test := range []struct {
		reason schema.InputRefusalReason
		locale string
		wants  []string
	}{
		{schema.InputRefusalMediaType, "zh-CN", []string{"model/fbx", "PNG, JPG", "请换用"}},
		{schema.InputRefusalMediaType, "en", []string{"model/fbx", "PNG, JPG", "try again"}},
		{schema.InputRefusalModelMediaType, "zh-CN", []string{"model/fbx", "PNG, JPG", "没有把 FBX", "导入模型"}},
		{schema.InputRefusalModelMediaType, "en", []string{"model/fbx", "PNG, JPG", "FBX", "Import model"}},
	} {
		refusal := application.Runtime.GenerationMessages.InputRefusal(test.reason,
			schema.InputRefusalValues{MediaType: "model/fbx", Formats: "PNG, JPG"})
		if refusal == nil {
			t.Fatalf("%s has no text", test.reason)
		}
		got := executor.refusalDetail(chat.ToolCommand{Tool: application.Chat.Tools[0],
			Options: chat.TurnOptions{Locale: test.locale}}, refusal, refusal.Detail)
		for _, want := range test.wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s %s = %q, want %q", test.reason, test.locale, got, want)
			}
		}
	}
}

// A kernel diagnostic is never returned; only the Provider's explicitly safe
// text is.
func TestUnmarkedRefusalReturnsOnlyProviderSafeDetail(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	executor := Executor{chat: application.Chat, texts: texts}
	const detail = "kernel detail"
	provider := &generation.ProviderError{Failure: &generation.Failure{
		Class: generation.FailureInvalidInput, SafeDetail: "provider detail"}}
	err = &generation.Error{Code: generation.ErrInvalidInput, Detail: detail, Cause: provider}
	got := executor.refusalDetail(chat.ToolCommand{
		Tool: application.Chat.Tools[0], Options: chat.TurnOptions{Locale: "en"},
	}, err, detail)
	if got != "provider detail" {
		t.Fatalf("refusal = %q", got)
	}
}

// #1495: a source over a declared limit reaches the Agent with the numbers and the way on,
// through the same wrapping the kernel and the adapter put around it.
func TestSourceLimitRefusalReachesTheAgentInBothLocales1495(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	offering, _ := product.Get("tripo/processing/rigging-v3")
	limit := offering.SourceModelLimit
	executor := Executor{chat: application.Chat, texts: texts}
	for _, test := range []struct {
		reason schema.InputRefusalReason
		values schema.InputRefusalValues
		locale string
		want   []string
	}{
		{schema.InputRefusalFaceLimit, schema.InputRefusalValues{Faces: 2_000_000, FaceLimit: limit.MaxTriangles, Alternative: limit.TriangleAlternative}, "zh-CN", []string{"2000000", "100000", "没有扣积分", "Meshy 绑骨", "重新生成"}},
		{schema.InputRefusalFaceLimit, schema.InputRefusalValues{Faces: 2_000_000, FaceLimit: limit.MaxTriangles, Alternative: limit.TriangleAlternative}, "en", []string{"2000000", "100000", "no credits were spent", "Meshy rigging", "generate the model again"}},
		{schema.InputRefusalModelTooLarge, schema.InputRefusalValues{Size: "163 MB", Limit: "150 MB"}, "zh-CN", []string{"163 MB", "150 MB", "没有扣积分", "重新生成"}},
		{schema.InputRefusalModelTooLarge, schema.InputRefusalValues{Size: "163 MB", Limit: "150 MB"}, "en", []string{"163 MB", "150 MB", "no credits were spent", "lower face count"}},
	} {
		refusal := offering.ExecutionMessages.InputRefusal(test.reason, test.values)
		wrapper := &generation.Error{Code: generation.ErrInvalidInput, Operation: "validate_provider_input", Detail: "diagnostic",
			Cause: &generation.ProviderError{Failure: &generation.Failure{Class: generation.FailureInvalidInput, SafeDetail: "diagnostic"}, Cause: refusal}}
		got := executor.refusalDetail(chat.ToolCommand{Tool: application.Chat.Tools[0], Options: chat.TurnOptions{Locale: test.locale}}, wrapper, wrapper.Detail)
		for _, want := range test.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: %q lacks %q", test.locale, got, want)
			}
		}
	}
}
