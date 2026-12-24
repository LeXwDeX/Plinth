package catalog_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1087: the workspace picker's value is a display value (#810), so a tool can
// no longer pick its model from it. A tool with no model argument has to say it
// ignores the user's model; one that reads the picker is refused at load.
func TestToolWithoutModelArgumentMustIgnoreTheUserModel1087(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	var withArgument, ignoring int
	for _, tool := range product.Application().Chat.Tools {
		switch {
		case tool.ModelArgument != "":
			withArgument++
		case tool.IgnoreUserModel:
			ignoring++
		default:
			t.Errorf("default Catalog tool %q has no model_argument and does not ignore the user model", tool.Name)
		}
	}
	if withArgument == 0 || ignoring == 0 {
		t.Fatalf("both shapes are expected in the default Catalog: %d with a model argument, %d ignoring the user model", withArgument, ignoring)
	}

	// A custom Catalog document (CATALOG_FILE) is checked when it is loaded. A tool
	// that ignores the user's model and names no argument stays valid; the same
	// tool following the user's model is refused, and so is a model tool that
	// drops its argument without ignoring the user's model.
	load := func(mutate func(tools []any)) error {
		decoder := json.NewDecoder(bytes.NewReader(catalog.DefaultDocument()))
		decoder.UseNumber()
		var document map[string]any
		if err := decoder.Decode(&document); err != nil {
			t.Fatal(err)
		}
		chat := document["application"].(map[string]any)["chat"].(map[string]any)
		mutate(chat["tools"].([]any))
		encoded, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		_, err = catalog.Load(bytes.NewReader(encoded))
		return err
	}
	tool := func(tools []any, name string) map[string]any {
		for _, candidate := range tools {
			if entry := candidate.(map[string]any); entry["name"] == name {
				return entry
			}
		}
		t.Fatalf("tool %s missing", name)
		return nil
	}
	if err := load(func([]any) {}); err != nil {
		t.Fatalf("the unchanged default Catalog is refused: %v", err)
	}
	err = load(func(tools []any) { tool(tools, "remove_background")["ignore_user_model"] = false })
	if err == nil || !strings.Contains(err.Error(), "ignore_user_model") || !strings.Contains(err.Error(), "remove_background") {
		t.Fatalf("a tool that follows the picker with no model argument was accepted, or the error does not name it: %v", err)
	}
	// Ignoring the user's model while requiring it is no way out either.
	err = load(func(tools []any) { tool(tools, "remove_background")["require_user_model"] = true })
	if err == nil || !strings.Contains(err.Error(), "require_user_model") || !strings.Contains(err.Error(), "remove_background") {
		t.Fatalf("a tool that both ignores and requires the user model was accepted, or the error does not name it: %v", err)
	}
	err = load(func(tools []any) {
		entry := tool(tools, "create_model_3d")
		delete(entry, "model_argument")
		delete(entry, "model_choices")
	})
	if err == nil || !strings.Contains(err.Error(), "ignore_user_model") {
		t.Fatalf("a model tool with neither a model argument nor ignore_user_model was accepted: %v", err)
	}
}
