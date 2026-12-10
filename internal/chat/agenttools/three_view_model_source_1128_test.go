package agenttools

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// Without a generation executor the three-view tool reads the workspace's
// selected model. That value is "the person's explicit choice" only when the
// session holds the explicit lock for it; the selector's default value is
// reported as a default (#1128).
func TestThreeViewFallbackModelSourceFollowsTheExplicitLock(t *testing.T) {
	executor := &Executor{skillOfferings: referenceSelectionOfferings{}}
	base := chat.TurnOptions{CreativeDomain: "image", AIModel: "selected-image-model"}
	locked := base
	locked.ExplicitModelImage = "selected-image-model"
	otherLock := base
	otherLock.ExplicitModelImage = "another-model"
	for name, c := range map[string]struct {
		options chat.TurnOptions
		source  string
	}{
		"selector default shown, no lock": {base, "default"},
		"explicit lock on the same model": {locked, "user"},
		"lock on a different model":       {otherLock, "default"},
	} {
		t.Run(name, func(t *testing.T) {
			offering, use := executor.threeViewModel(chat.ToolCommand{Options: c.options})
			if offering.ID != "selected-image-offering" || use == nil || use.Source != c.source {
				t.Fatalf("offering=%q use=%+v, want source %q", offering.ID, use, c.source)
			}
		})
	}
	if offering, use := executor.threeViewModel(chat.ToolCommand{Options: chat.TurnOptions{CreativeDomain: "image"}}); offering.ID != "" || use != nil {
		t.Fatalf("no selected model: %q %+v", offering.ID, use)
	}
}
