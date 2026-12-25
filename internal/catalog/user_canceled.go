package catalog

import (
	"encoding/json"
	"sync"
)

// ChatUserCanceledSchema words, for the Agent, a Task the person stopped
// (#1444): that it was the person and not the provider, and what the stop cost
// by the kernel's own judgment (generation.UserCancellation). Hold answers a
// paid step the Agent asked for in the same turn after that stop. No text has a
// placeholder. Every one is optional: a Catalog without it gets the built-in
// document's, as the three-view texts do (fillThreeViewMessageFallbacks).
type ChatUserCanceledSchema struct {
	Uncharged string `json:"uncharged,omitempty"`
	MayCharge string `json:"may_charge,omitempty"`
	Charged   string `json:"charged,omitempty"`
	Hold      string `json:"hold,omitempty"`
}

// UserCanceledTexts returns the texts, each one the Catalog lacks taken from the
// built-in document. Callers localize them.
func (schema ChatAgentSchema) UserCanceledTexts() ChatUserCanceledSchema {
	texts, builtIn := ChatUserCanceledSchema{}, builtInUserCanceled()
	if schema.UserCanceled != nil {
		texts = *schema.UserCanceled
	}
	for _, field := range []struct {
		target *string
		value  string
	}{
		{&texts.Uncharged, builtIn.Uncharged}, {&texts.MayCharge, builtIn.MayCharge},
		{&texts.Charged, builtIn.Charged}, {&texts.Hold, builtIn.Hold},
	} {
		if *field.target == "" {
			*field.target = field.value
		}
	}
	return texts
}

// For picks the text of one charge judgment (generation.UserCancellation, which
// this package cannot import); an unknown one reads as possibly charged.
func (texts ChatUserCanceledSchema) For(charge string) string {
	switch charge {
	case "none":
		return texts.Uncharged
	case "charged":
		return texts.Charged
	}
	return texts.MayCharge
}

var builtInUserCanceled = sync.OnceValue(func() ChatUserCanceledSchema {
	var document struct {
		Application struct {
			Chat struct {
				Agent struct {
					UserCanceled ChatUserCanceledSchema `json:"user_canceled"`
				} `json:"agent"`
			} `json:"chat"`
		} `json:"application"`
	}
	_ = json.Unmarshal(defaultCatalog, &document)
	return document.Application.Chat.Agent.UserCanceled
})
