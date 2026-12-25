package chat

import (
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// UserCanceledText is the Schema text of a Task the person stopped (#1444), in
// localize's language (nil keeps the default one): that the person did it, not
// the provider, and what it cost by the kernel's judgment. "" for any other
// Task, one the provider canceled included. Every view the Agent or an external
// client reads takes this text.
func UserCanceledText(texts catalog.ChatUserCanceledSchema, task generation.Task, localize func(string) string) string {
	charge, stopped := generation.UserCanceled(task)
	if !stopped {
		return ""
	}
	text := texts.For(string(charge))
	if localize != nil {
		text = localize(text)
	}
	return text
}
