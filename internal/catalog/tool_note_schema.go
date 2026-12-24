package catalog

import (
	"fmt"
	"strings"
)

// validateToolCallNoteEchoes checks the spellings a copied tool note is found
// by (#1405): one {tools} with text on both sides. Without that text the
// spelling would match, and remove, ordinary words of a reply.
func validateToolCallNoteEchoes(echoes []string) error {
	for index, echo := range echoes {
		before, after, found := strings.Cut(echo, "{tools}")
		if !found || strings.TrimSpace(before) == "" || strings.TrimSpace(after) == "" ||
			strings.Contains(after, "{tools}") {
			return fmt.Errorf("context.tool_call_note_echoes[%d] 必须恰好含一个 {tools}，且前后都有文字", index)
		}
	}
	return nil
}
