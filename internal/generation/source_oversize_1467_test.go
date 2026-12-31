package generation_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1467: a completion that says its exports were not made, because the result
// is larger than the provider exports from, succeeds without them only when a
// stored required file really is over that limit.

// unexportedAdapter completes without the claims of the formats it leaves out
// and with its notices.
type unexportedAdapter struct {
	generation.ProviderPort
	left    []string
	notices []generation.TaskNotice
}

func (a unexportedAdapter) with(observation generation.Observation, err error) (generation.Observation, error) {
	observation.Artifacts = slices.DeleteFunc(slices.Clone(observation.Artifacts), func(claim generation.ArtifactClaim) bool {
		return slices.Contains(a.left, claim.Variant)
	})
	observation.Notices = a.notices
	return observation, err
}

func (a unexportedAdapter) Start(ctx context.Context, request generation.StartRequest) (generation.Observation, error) {
	return a.with(a.ProviderPort.Start(ctx, request))
}

func (a unexportedAdapter) Observe(ctx context.Context, request generation.ObserveRequest) (generation.Observation, error) {
	return a.with(a.ProviderPort.Observe(ctx, request))
}

// unexportedProviders puts unexportedAdapter outside the harness' fixture, which
// adds every declared format to a completion.
type unexportedProviders struct {
	generation.ProviderRegistry
	left    []string
	notices []generation.TaskNotice
}

func (p unexportedProviders) Provider(offering generation.Offering) (generation.ProviderPort, bool) {
	port, ok := p.ProviderRegistry.Provider(offering)
	return unexportedAdapter{ProviderPort: port, left: p.left, notices: p.notices}, ok
}

func TestFormatsNotExportedFromAnOversizedResult1467(t *testing.T) {
	left := []string{"fbx", "obj"}
	notice := func(limit int64, formats ...string) []generation.TaskNotice {
		return []generation.TaskNotice{{Code: "formats_source_oversize", LimitBytes: limit, Formats: formats}}
	}
	for name, test := range map[string]struct {
		notices   []generation.TaskNotice
		succeeded bool
	}{
		"over the limit":        {notice(1, "fbx", "obj", "fbx"), true},
		"not over the limit":    {notice(1<<40, "fbx", "obj"), false},
		"no limit":              {notice(0, "fbx", "obj"), false},
		"a format is not named": {notice(1, "fbx"), false},
		"no notice":             {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			// The Offering is one frozen before any of its slots could be skipped.
			h := newConfiguredHarness(t, completeWithBrokenOptional{}, nil, func(deps *generation.Dependencies) {
				deps.Catalog = limitedCatalog{Catalog: deps.Catalog, legacy: true}
				deps.Providers = unexportedProviders{deps.Providers, left, test.notices}
			})
			task := h.runUntilTerminal(t, "owner-a", submitMaterializationEvidenceTask(t, h).TaskID)
			if (task.State == generation.TaskSucceeded) != test.succeeded {
				t.Fatalf("state=%s failure=%+v", task.State, task.Failure)
			}
			if !test.succeeded {
				return
			}
			if got := modelVariants(task); !slices.Equal(got, []string{"3mf", "glb", "stl", "usdz"}) {
				t.Fatalf("delivered %v", got)
			}
			stored, err := reopenMaterializationEvidenceRepository(t, h).Get(context.Background(), "owner-a", task.ID)
			if err != nil || !slices.Equal(generation.OversizeFormats(stored), left) || stored.Notices[0].LimitBytes != 1 {
				t.Fatalf("reopened notices = %+v, %v", stored.Notices, err)
			}
		})
	}
}

// The person and the Agent read the formats, the declared limit, that the export settings
// changed nothing in the GLB they get, and the way on.
func TestSourceOversizeSentence1467(t *testing.T) {
	texts := defaultTexts(t)
	for locale, words := range map[string][]string{
		"zh-CN": {"150 MB", "FBX、3MF", "没有导出", "导出贴图尺寸、原点位置等导出设置对它不生效", "重新生成", "另计费"},
		"en":    {"150 MB", "FBX, 3MF", "not exported", "export texture size and the pivot do not apply", "generated again", "charged separately"},
	} {
		for _, formats := range [][]string{{"fbx", "3mf"}, nil} {
			text := texts.TaskNoticeText(locale, "formats_source_oversize", nil, 150_000_000, formats...)
			for _, word := range words {
				if !strings.Contains(text, word) && (formats != nil || !strings.Contains(word, "3MF")) {
					t.Fatalf("%s %v: %q lacks %q", locale, formats, text, word)
				}
			}
			if strings.Contains(text, "{") {
				t.Fatalf("placeholder left: %q", text)
			}
		}
	}
	// A database written before the field reads as before.
	var old generation.TaskNotice
	if err := json.Unmarshal([]byte(`{"code":"formats_oversize","formats":["obj"]}`), &old); err != nil || old.LimitBytes != 0 {
		t.Fatalf("%+v %v", old, err)
	}
}
