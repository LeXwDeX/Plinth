package catalog_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// #1315: refine_image takes the background of one picture as an argument, and
// the Schema says which size a transparent picture has by default.

func refineImageDocument(t *testing.T, document map[string]any) map[string]any {
	t.Helper()
	chat := document["application"].(map[string]any)["chat"].(map[string]any)
	for _, tool := range chat["tools"].([]any) {
		if declared := tool.(map[string]any); declared["name"] == "refine_image" {
			return declared
		}
	}
	t.Fatal("the default Catalog has no refine_image")
	return nil
}

// A custom Catalog written before the fields existed still starts.
func TestCatalogWithoutPerCallBackgroundLoads1315(t *testing.T) {
	t.Parallel()
	loaded, err := loadMutatedCatalog(t, func(document map[string]any) {
		tool := refineImageDocument(t, document)
		delete(tool, "panel_first_arguments")
		delete(tool, "argument_defaults")
		delete(tool["argument_mappings"].(map[string]any), "background")
		delete(tool["override_mappings"].(map[string]any), "background")
		delete(tool["parameters"].(map[string]any)["properties"].(map[string]any), "background")
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range loaded.Application().Chat.Tools {
		if len(tool.PanelFirstArguments) != 0 || len(tool.ArgumentDefaults) != 0 {
			t.Errorf("%s has per-call settings the Catalog does not declare", tool.Name)
		}
	}
}

func TestPerCallSettingsAreValidated1315(t *testing.T) {
	t.Parallel()
	defaults := func(tool map[string]any) map[string]any {
		return tool["argument_defaults"].([]any)[0].(map[string]any)
	}
	offerings := func(tool map[string]any) map[string]any {
		return defaults(tool)["parameters"].(map[string]any)
	}
	const gemini = "gemini/gemini-nano-banana-3/image-to-image"
	for _, test := range []struct {
		name   string
		change func(tool map[string]any)
		want   string
	}{
		{"an argument the tool does not declare", func(tool map[string]any) {
			tool["panel_first_arguments"] = []any{"background", "backdrop"}
		}, "不是工具参数"},
		{"an argument listed twice", func(tool map[string]any) {
			tool["panel_first_arguments"] = []any{"background", "background"}
		}, "重复"},
		{"an argument no model parameter takes", func(tool map[string]any) {
			tool["panel_first_arguments"] = []any{"background", "model"}
		}, "映射到模型参数"},
		{"a default of an argument that is not per call", func(tool map[string]any) {
			tool["panel_first_arguments"] = []any{}
		}, "必须列在 panel_first_arguments"},
		{"a default without a reason", func(tool map[string]any) { defaults(tool)["reason"] = " " }, "reason"},
		{"an unknown Offering", func(tool map[string]any) {
			offerings(tool)["gemini/none/image-to-image"] = map[string]any{"image_size": "2K"}
		}, "不存在"},
		{"a size the Offering does not have", func(tool map[string]any) {
			offerings(tool)[gemini] = map[string]any{"image_size": "3K"}
		}, gemini},
		{"an Offering that cannot draw the value", func(tool map[string]any) {
			offerings(tool)["meshy/nano-banana-3/image-to-image"] = map[string]any{"aspect_ratio": "1:1"}
		}, "不属于 Offering"},
		{"a default that repeats the argument itself", func(tool map[string]any) {
			offerings(tool)[gemini] = map[string]any{"background": "auto"}
		}, "以外的参数"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := loadMutatedCatalog(t, func(document map[string]any) { test.change(refineImageDocument(t, document)) })
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want one that says %q", err, test.want)
			}
		})
	}
}

// Every shipped model that draws real transparency and has a 2K size gives a
// transparent picture that size; the ordinary default is untouched.
func TestShippedTransparentDefaultsAre2K1315(t *testing.T) {
	t.Parallel()
	loaded, err := loadMutatedCatalog(t, func(map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range loaded.Application().Chat.Tools {
		if tool.Name != "refine_image" {
			continue
		}
		declared := tool.ArgumentDefaults[0].Parameters
		for _, capability := range tool.Execution.Capabilities {
			for _, offering := range loaded.List(capability) {
				if offering.Knowledge == nil || offering.Knowledge.AlphaOutput != "native" ||
					offering.ModelID == "qwen-image-3.5" { // #1480: 2K is its largest and ordinary size
					continue
				}
				for _, parameter := range offering.Parameters {
					for _, option := range parameter.Options {
						if option.Value != "2K" && option.Value != "2048x2048" {
							continue
						}
						if got := string(declared[string(offering.ID)][parameter.Name]); got != `"`+option.Value+`"` {
							t.Errorf("%s: transparent %s = %s, want %s", offering.ID, parameter.Name, got, option.Value)
						}
						if string(parameter.Default) == `"`+option.Value+`"` {
							t.Errorf("%s: the ordinary default of %s became %s", offering.ID, parameter.Name, option.Value)
						}
					}
				}
			}
		}
	}
}

// The browser reads the settings of single calls by the Offering parameter;
// the frozen reason stays server-only.
func TestPublicToolNamesItsCallDefaults1315(t *testing.T) {
	t.Parallel()
	loaded, err := loadMutatedCatalog(t, func(map[string]any) {})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range loaded.Application().Public().Chat.Tools {
		if tool.Name != "refine_image" {
			if tool.ArgumentDefaults != nil {
				t.Errorf("%s: argument defaults = %v, want none", tool.Name, tool.ArgumentDefaults)
			}
			continue
		}
		encoded, err := json.Marshal(tool.ArgumentDefaults)
		if err != nil {
			t.Fatal(err)
		}
		if len(tool.ArgumentDefaults) != 1 || tool.ArgumentDefaults[0].Parameter != "background" ||
			string(tool.ArgumentDefaults[0].Value) != `"transparent"` ||
			string(tool.ArgumentDefaults[0].Parameters["gemini/gemini-nano-banana-3/image-to-image"]["image_size"]) != `"2K"` ||
			strings.Contains(string(encoded), "reason") {
			t.Errorf("public argument defaults = %s", encoded)
		}
	}
}
