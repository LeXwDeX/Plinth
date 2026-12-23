package chat_test

import (
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

func capabilities1294(t *testing.T) []catalog.CapabilityPresentation {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	return product.Application().Capabilities
}

// publicStep1294 is the Schema's default-locale name of a capability.
func publicStep1294(t *testing.T, id string) string {
	t.Helper()
	for _, capability := range capabilities1294(t) {
		if string(capability.ID) == id && capability.LabelCN != "" {
			return capability.LabelCN
		}
	}
	t.Fatalf("no public name for %q", id)
	return ""
}

func texts1294(t *testing.T) *catalog.TextLocalizer {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(product.Application())
	if err != nil {
		t.Fatal(err)
	}
	return texts
}

// unnamedStep1294 stands for a failed step without a public name.
func unnamedStep1294(t *testing.T) string {
	t.Helper()
	text := texts1294(t).Message("", "chat.failed_step.unnamed")
	if text == "" {
		t.Fatal("no text for an unnamed step")
	}
	return text
}
