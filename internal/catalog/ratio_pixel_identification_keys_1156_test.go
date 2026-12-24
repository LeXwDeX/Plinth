package catalog

import (
	"strings"
	"testing"
)

func artboardOf(document map[string]any) map[string]any {
	return document["application"].(map[string]any)["canvas"].(map[string]any)["frontend"].(map[string]any)["artboard"].(map[string]any)
}

// #1156: which ratio_pixel_tiers keys only identify old pixels is declared in
// ratio_pixel_identification_keys, and loading checks the declaration against
// the tables and the Offering parameters, so a later Offering parameter with a
// table's name cannot silently turn it into an output-size table.
func TestRatioPixelIdentificationKeysAreCheckedWhenLoading(t *testing.T) {
	t.Parallel()
	if err := editDefaultCatalog(t, func(document map[string]any) {
		keys := artboardOf(document)["ratio_pixel_identification_keys"].([]any)
		if len(keys) != 1 || keys[0] != retiredTierKey {
			t.Fatalf("the default Catalog declares %v, want only %s", keys, retiredTierKey)
		}
	}); err != nil {
		t.Fatalf("default Catalog: %v", err)
	}
	dupe := func(document map[string]any) {
		artboardOf(document)["ratio_pixel_identification_keys"] = []any{retiredTierKey, retiredTierKey}
	}
	for name, c := range map[string]struct {
		change func(document map[string]any)
		want   string
	}{
		"the declaration is missing": {func(document map[string]any) {
			delete(artboardOf(document), "ratio_pixel_identification_keys")
		}, retiredTierKey + `" 以 retired_ 开头却未在 ratio_pixel_identification_keys 声明：在 frontend.artboard.ratio_pixel_identification_keys 加入 "` + retiredTierKey},
		"a key declared without a table is missing": {func(document map[string]any) {
			artboardOf(document)["ratio_pixel_identification_keys"] = []any{retiredTierKey, "retired_no_such_table"}
		}, `"retired_no_such_table" 在 ratio_pixel_tiers 里没有对应的表`},
		"a table that is no parameter and is not declared is extra": {func(document map[string]any) {
			_, tiers := ratioTables(document)
			tiers["stray_size"] = tiers["image_size"]
		}, `"stray_size" 不是任何 Offering 的参数名，也未在 ratio_pixel_identification_keys 声明：删去这张表；若仍要用它识别旧画布像素，把键改名为以 retired_ 开头并加入 ratio_pixel_identification_keys`},
		"a declared key without the retired_ prefix conflicts with the convention": {func(document map[string]any) {
			_, tiers := ratioTables(document)
			tiers["legacy_size"] = tiers[retiredTierKey]
			artboardOf(document)["ratio_pixel_identification_keys"] = []any{retiredTierKey, "legacy_size"}
		}, `"legacy_size" 与命名约定冲突`},
		"a retired_ table that is not declared conflicts with the convention": {func(document map[string]any) {
			_, tiers := ratioTables(document)
			tiers["retired_other_size"] = tiers[retiredTierKey]
		}, `"retired_other_size" 以 retired_ 开头却未在 ratio_pixel_identification_keys 声明`},
		"a key is declared twice": {dupe, `重复声明 "` + retiredTierKey + `"`},
		"an empty key is declared": {func(document map[string]any) {
			artboardOf(document)["ratio_pixel_identification_keys"] = []any{retiredTierKey, " "}
		}, "键不能为空"},
	} {
		t.Run(name, func(t *testing.T) {
			err := editDefaultCatalog(t, c.change)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to contain %q", err, c.want)
			}
		})
	}
}

// A table that is the name of an Offering parameter and is not declared stays
// an output-size table, whatever its spelling: the prefix decides nothing.
func TestRatioPixelUndeclaredTableNamedLikeAParameterStaysASizeTable1156(t *testing.T) {
	artboard := CanvasArtboardSchema{
		RatioPixelTiers: map[string]map[string]map[string]CanvasPixelSize{
			"image_size":   {"1K": {"1:1": {Width: 1024, Height: 1024}}},
			retiredTierKey: {"1K": {"1:1": {Width: 1024, Height: 1024}}},
		},
		RatioPixelIdentificationKeys: []string{retiredTierKey},
	}
	if _, ok := artboard.SizeTier(retiredTierKey); ok || !artboard.IdentificationOnlyTier(retiredTierKey) {
		t.Fatal("a declared identification-only table sizes an output")
	}
	if _, ok := artboard.SizeTier("image_size"); !ok || artboard.IdentificationOnlyTier("image_size") {
		t.Fatal("an undeclared table does not size an output")
	}
	if names := artboard.SizeTierParameters(); len(names) != 1 || names[0] != "image_size" {
		t.Fatalf("size tier parameters = %v", names)
	}
	undeclared := CanvasArtboardSchema{RatioPixelTiers: artboard.RatioPixelTiers}
	if _, ok := undeclared.SizeTier(retiredTierKey); !ok {
		t.Fatal("the prefix alone made a table identification-only")
	}
}
