package chat

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// How a text names a service by its brand: the rule of the processing tools
// for the person's message (#321 G) and of a direction card for the text of a
// processing option (#1376).

// ServiceBrands are the words that name an Offering's service: the first word
// of its provider name or model name and its provider short label, when it is
// Latin text of three or more characters.
func ServiceBrands(offering generation.Offering) []string {
	var names []string
	for _, candidate := range []string{firstWord(offering.ProviderName), firstWord(offering.ModelName), offering.ProviderShortLabel} {
		if utf8.RuneCountInString(candidate) < 3 || !HasASCIILetter(candidate) {
			continue
		}
		if !slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, candidate) }) {
			names = append(names, candidate)
		}
	}
	return names
}

func firstWord(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	return strings.TrimFunc(fields[0], func(r rune) bool { return !isASCIIAlnum(r) && r < utf8.RuneSelf })
}

// HasASCIILetter reports Latin text.
func HasASCIILetter(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }) >= 0
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// ASCIILower lowers ASCII letters only, so byte offsets stay those of text.
func ASCIILower(text string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, text)
}

// WordOffsets finds name in text as its own word: no ASCII letter or digit
// right before or after it.
func WordOffsets(text, name string) []int {
	var offsets []int
	if name == "" {
		return nil
	}
	for start := 0; start < len(text); {
		index := strings.Index(text[start:], name)
		if index < 0 {
			break
		}
		at := start + index
		end := at + len(name)
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if (at == 0 || !isASCIIAlnum(before)) && (end == len(text) || !isASCIIAlnum(after)) {
			offsets = append(offsets, at)
		}
		start = end
	}
	return offsets
}
