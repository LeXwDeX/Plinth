package catalog

import (
	"encoding/json"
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
// base + 10 + 20 and waited for parts. The pair is not refused (#700: do not
// stop the person for a setting they cannot see or change): the parts mode
// wins and the Schema forces smart_low_poly off, the way texture, pbr and quad
// already are.
func TestTripoGeneratePartsForcesSmartLowPolyOff_834(t *testing.T) {
	for _, id := range tripoPartsOfferings {
		t.Run(id, func(t *testing.T) {
			offering := loadP2Offering(t, id)
			parts := map[string]any{"generate_parts": true, "texture": false, "pbr": false}
			if values, err := normalizeP2(t, offering, parts); err != nil || values["smart_low_poly"] != false {
				t.Fatalf("parts alone: %v %+v", err, values["smart_low_poly"])
			}
			if values, err := normalizeP2(t, offering, map[string]any{"smart_low_poly": true}); err != nil || values["smart_low_poly"] != true {
				t.Fatalf("smart_low_poly alone must stay on: %v %+v", err, values["smart_low_poly"])
			}
			both := map[string]any{"generate_parts": true, "texture": false, "pbr": false, "smart_low_poly": true}
			values, err := normalizeP2(t, offering, both)
			if err != nil {
				t.Fatalf("generate_parts with smart_low_poly must not be refused: %v", err)
			}
			if values["generate_parts"] != true || values["smart_low_poly"] != false {
				t.Fatalf("parts must win and smart_low_poly be forced off: %+v", values)
			}
			for _, rule := range offering.InputRules {
				if len(rule.ForbiddenWhen) > 0 {
					t.Fatalf("a forbidden_when rule is still declared: %+v", rule)
				}
			}
			var forced bool
			for _, parameter := range offering.Parameters {
				if parameter.Name == "smart_low_poly" {
					forced = len(parameter.ForcedWhen) == 1
				}
			}
			if !forced {
				t.Fatal("smart_low_poly declares no forced_when")
			}
		})
	}
}

// The game purposes override smart_low_poly=true on the multiview offering. A
// person who then picks the parts mode must not be refused for a setting that
// is hidden once parts are on: the frozen value is false and nothing stops.
func TestTripoPartsWithGamePurposeOverrideIsForcedNotRefused_834(t *testing.T) {
	product, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	usage := product.Application().Chat.Model3DUsage
	const id = "tripo/tripo-v3.1-multiview/image-to-3d"
	offering := loadP2Offering(t, id)
	for _, purpose := range []string{"game_character", "game_prop", "web_ar"} {
		t.Run(purpose, func(t *testing.T) {
			overrides := purposeProfile(t, usage, purpose).ParameterOverrides[id]
			changes := map[string]any{"generate_parts": true}
			for name, raw := range overrides {
				var value any
				if err := json.Unmarshal(raw, &value); err != nil {
					t.Fatal(err)
				}
				changes[name] = value
			}
			if changes["smart_low_poly"] != true {
				t.Fatalf("the purpose no longer overrides smart_low_poly: %+v", changes)
			}
			values, err := normalizeP2(t, offering, changes)
			if err != nil {
				t.Fatalf("parts with the purpose overrides refused: %v", err)
			}
			if values["generate_parts"] != true || values["smart_low_poly"] != false {
				t.Fatalf("frozen values = generate_parts %v, smart_low_poly %v", values["generate_parts"], values["smart_low_poly"])
			}
			// Without parts the purpose keeps its low-poly path.
			delete(changes, "generate_parts")
			values, err = normalizeP2(t, offering, changes)
			if err != nil || values["smart_low_poly"] != true {
				t.Fatalf("without parts smart_low_poly must stay on: %v %v", err, values["smart_low_poly"])
			}
		})
	}
}

// The text tells the person and the Agent what happens: no rule text is left,
// and both settings say that parts mode switches smart low poly off.
func TestTripoPartsSmartLowPolyTextSaysItIsSwitchedOff_834(t *testing.T) {
	for _, id := range tripoPartsOfferings {
		offering := loadP2Offering(t, id)
		for _, parameter := range offering.Parameters {
			switch parameter.Name {
			case "generate_parts", "smart_low_poly":
				if !strings.Contains(parameter.Description, "自动关闭") || !strings.Contains(parameter.Description, "智能低模") {
					t.Errorf("%s: %s description does not say parts mode switches smart low poly off: %s", id, parameter.Name, parameter.Description)
				}
				if strings.Contains(parameter.Description, "互斥") && strings.Contains(parameter.Description, "智能低模") {
					t.Errorf("%s: %s still calls smart low poly exclusive with parts: %s", id, parameter.Name, parameter.Description)
				}
			}
		}
	}
}
