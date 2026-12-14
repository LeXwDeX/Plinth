package catalog

import "sort"

// IdentificationOnlyTier reports whether a RatioPixelTiers key is declared in
// RatioPixelIdentificationKeys: its table only identifies old pixels.
func (artboard CanvasArtboardSchema) IdentificationOnlyTier(key string) bool {
	for _, declared := range artboard.RatioPixelIdentificationKeys {
		if declared == key {
			return true
		}
	}
	return false
}

// SizeTier is the table of a resolution-tier parameter that sizes an output:
// its tier value -> ratio -> pixels. The identification-only tables are not
// among them.
func (artboard CanvasArtboardSchema) SizeTier(parameter string) (map[string]map[string]CanvasPixelSize, bool) {
	if artboard.IdentificationOnlyTier(parameter) {
		return nil, false
	}
	tiers, declared := artboard.RatioPixelTiers[parameter]
	return tiers, declared
}

// SizeTierParameters are the parameter names SizeTier answers for, sorted.
func (artboard CanvasArtboardSchema) SizeTierParameters() []string {
	names := make([]string, 0, len(artboard.RatioPixelTiers))
	for name := range artboard.RatioPixelTiers {
		if !artboard.IdentificationOnlyTier(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
