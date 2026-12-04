package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #834: three Tripo declarations that disagreed with the official pages
// (checked 2026-12-04).

var tripoP2Offerings = []string{
	"tripo/tripo-p2/image-to-3d",
	"tripo/tripo-p2-multiview/image-to-3d",
	"tripo/tripo-p2/text-to-3d",
}

var tripoPartsOfferings = []string{
	"tripo/tripo-v3.1-full/text-to-3d",
	"tripo/tripo-v3.1/text-to-3d",
	"tripo/tripo-v3.1-full/image-to-3d",
	"tripo/tripo-v3.1-multiview/image-to-3d",
	"tripo/tripo-v3.1/image-to-3d",
}

func optionValues(t *testing.T, offering schema.Offering, name string) []string {
	t.Helper()
	for _, parameter := range offering.Parameters {
		if parameter.Name == name {
			var values []string
			for _, option := range parameter.Options {
				values = append(values, option.Value)
			}
			return values
		}
	}
	t.Fatalf("%s declares no %s", offering.ID, name)
	return nil
}

// The official P pages (checked 2026-12-04) answer v2.5-20250123 with HTTP 400,
// code 2015 since 2026-12-01, so a person who picked it was refused every time.
// The version is no longer offered, and an old value that is still stored is
// refused by the Schema with the parameter named rather than replaced by
// another version behind the person's back.
func TestTripoP2TextureVersionOffersNoRetiredVersion_834(t *testing.T) {
	for _, id := range tripoP2Offerings {
		t.Run(id, func(t *testing.T) {
			offering := loadP2Offering(t, id)
			if got := optionValues(t, offering, "texture_version"); !slices.Equal(got, []string{"v3.5-20260815", "v3.0-20250812"}) {
				t.Fatalf("texture_version options = %v", got)
			}
			_, err := normalizeP2(t, offering, map[string]any{"texture_version": "v2.5-20250123"})
			if err == nil || !strings.Contains(err.Error(), "texture_version") {
				t.Fatalf("a stored v2.5 value must be refused naming texture_version, got %v", err)
			}
			values, err := normalizeP2(t, offering, map[string]any{"texture_version": "v3.0-20250812"})
			if err != nil || values["texture_version"] != "v3.0-20250812" {
				t.Fatalf("v3.0 must stay selectable as sent: %v %+v", err, values["texture_version"])
			}
		})
	}
}

// Official models/p2 and the 2026-11 changelog: v3.0 and an omitted version
// both run as v3.5, and fast is available there. Plinth used to refuse fast
// outside v3.5 with a rule that protected nothing.
func TestTripoP2FastTextureIsNotRefusedByVersion_834(t *testing.T) {
	for _, id := range tripoP2Offerings {
		t.Run(id, func(t *testing.T) {
			offering := loadP2Offering(t, id)
			for _, rule := range offering.InputRules {
				if strings.Contains(rule.Message, "fast") {
					t.Fatalf("a rule still keeps fast to one texture version: %+v", rule)
				}
			}
			for name, changes := range map[string]map[string]any{
				"fast with v3.0":   {"texture_quality": "fast", "texture_version": "v3.0-20250812"},
				"fast with v3.5":   {"texture_quality": "fast", "texture_version": "v3.5-20260815"},
				"fast and omitted": {"texture_quality": "fast"},
			} {
				if values, err := normalizeP2(t, offering, changes); err != nil {
					t.Errorf("%s refused: %v", name, err)
				} else if values["texture_quality"] != "fast" {
					t.Errorf("%s lost fast: %+v", name, values)
				}
			}
		})
	}
}

// The texts say what the pages say: the P default is v3.5-20260815, v3.0 and an
// omitted version run as v3.5.
func TestTripoP2TextureVersionTextFollowsTheOfficialPages_834(t *testing.T) {
	for _, id := range tripoP2Offerings {
		offering := loadP2Offering(t, id)
		for _, parameter := range offering.Parameters {
			if parameter.Name != "texture_version" {
				continue
			}
			for _, stale := range []string{"P 系列官方默认 v3.0", "错误 1004"} {
				if strings.Contains(parameter.Description, stale) {
					t.Errorf("%s: texture_version still says %q", id, stale)
				}
			}
			for _, option := range parameter.Options {
				switch {
				case option.Value == "v3.0-20250812" && strings.Contains(option.Label, "默认"):
					t.Errorf("%s: the v3.0 option still calls itself a default: %q", id, option.Label)
				case option.Value == "v3.5-20260815" && !strings.Contains(option.Label, "默认"):
					t.Errorf("%s: the v3.5 option does not say it is the P-series default: %q", id, option.Label)
				}
			}
			if !strings.Contains(parameter.Description, "v3.5-20260815") || !strings.Contains(parameter.Description, "v3.0-20250812") {
				t.Errorf("%s: texture_version description does not state the v3.0 -> v3.5 behavior: %s", id, parameter.Description)
			}
		}
	}
}

// The official standard page (checked 2026-12-04): with smart_low_poly=true the
// task does not produce parts. Plinth priced generate_parts + smart_low_poly as
// base + 10 + 20 and waited for parts, so the pair is refused by the Schema,
// with a reason that tells the person which settings to change.
func TestTripoGeneratePartsAndSmartLowPolyAreMutuallyExclusive_834(t *testing.T) {
	for _, id := range tripoPartsOfferings {
		t.Run(id, func(t *testing.T) {
			offering := loadP2Offering(t, id)
			parts := map[string]any{"generate_parts": true, "texture": false, "pbr": false}
			if _, err := normalizeP2(t, offering, parts); err != nil {
				t.Fatalf("parts alone refused: %v", err)
			}
			if _, err := normalizeP2(t, offering, map[string]any{"smart_low_poly": true}); err != nil {
				t.Fatalf("smart_low_poly alone refused: %v", err)
			}
			both := map[string]any{"generate_parts": true, "texture": false, "pbr": false, "smart_low_poly": true}
			_, err := normalizeP2(t, offering, both)
			if err == nil {
				t.Fatal("generate_parts and smart_low_poly together were accepted")
			}
			// The user-facing text names the settings by their labels.
			for _, want := range []string{"分部件", "智能低模"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal does not name %s: %v", want, err)
				}
			}
			// Turning either off is one step: the reason names both settings and
			// the pair with smart_low_poly off passes again.
			both["smart_low_poly"] = false
			if _, err := normalizeP2(t, offering, both); err != nil {
				t.Fatalf("smart_low_poly off must pass again: %v", err)
			}
		})
	}
}
