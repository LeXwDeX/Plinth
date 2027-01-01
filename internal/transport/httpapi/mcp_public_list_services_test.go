package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// The first text block is what a client puts in front of its model (#1496).
const (
	mcpOverviewLimit   = 25 * 1024
	mcpCapabilityLimit = 30 * 1024
)

// listedServices are the services of a list_services answer, by ID.
func listedServices(t *testing.T, result toolResult) map[string]map[string]any {
	t.Helper()
	if result.isError {
		t.Fatalf("list_services = %s", result.raw)
	}
	services := map[string]map[string]any{}
	for _, group := range result.structured["groups"].([]any) {
		for _, capability := range group.(map[string]any)["capabilities"].([]any) {
			for _, raw := range capability.(map[string]any)["services"].([]any) {
				service := raw.(map[string]any)
				services[service["id"].(string)] = service
			}
		}
	}
	return services
}

// A summary fits a model's context in both languages, says how to get the
// rest, and its text is the same JSON as the structured content.
func TestMCPListServicesSummariesStaySmall(t *testing.T) {
	t.Parallel()
	f := newMCPFixture(t, nil)
	key := f.issueKey("owner-a", "read")
	for _, language := range []string{"zh-CN", "en"} {
		list := func(arguments map[string]any) toolResult {
			return decodeToolResult(t, f.post(key, "tools/call", map[string]any{"name": "list_services", "arguments": arguments},
				func(r *http.Request) { r.Header.Set("Accept-Language", language) }))
		}
		check := func(name string, result toolResult, limit int) map[string]map[string]any {
			services := listedServices(t, result)
			size := len(result.text[0])
			t.Logf("%s %s: %d services, %d bytes", language, name, len(services), size)
			if len(services) == 0 {
				t.Errorf("%s %s lists no service", language, name)
			}
			if size > limit {
				t.Errorf("%s %s is %d bytes, more than %d", language, name, size, limit)
			}
			if hint, _ := result.structured["hint"].(string); !strings.Contains(hint, "capability") || !strings.Contains(hint, "service") {
				t.Errorf("%s %s does not say how to get the details: %q", language, name, hint)
			}
			structured, err := json.Marshal(result.structured)
			if err != nil || !sameJSON(t, structured, []byte(result.text[0])) {
				t.Errorf("%s %s: the text is not the structured content", language, name)
			}
			return services
		}
		for _, arguments := range []map[string]any{{}, {"available_only": true}} {
			for id, service := range check("overview", list(arguments), mcpOverviewLimit) {
				for _, field := range []string{"provider", "model", "model_name", "available", "inputs", "step_cost"} {
					if _, told := service[field]; !told {
						t.Errorf("the overview of %s has no %s", id, field)
					}
				}
				if service["parameters"] != nil || service["rules"] != nil {
					t.Errorf("the overview of %s has details: %v", id, service)
				}
			}
		}
		for _, group := range f.application.MCPPublic.ServiceGroups {
			for _, capability := range group.Capabilities {
				for id, service := range check(string(capability), list(map[string]any{"capability": string(capability)}), mcpCapabilityLimit) {
					parameters, told := service["parameters"].([]any)
					if !told {
						t.Errorf("%s names no parameters", id)
					}
					for _, raw := range parameters {
						if parameter := raw.(map[string]any); len(parameter) != 3 || parameter["name"] == "" || parameter["type"] == "" || parameter["required"] == nil {
							t.Errorf("%s: parameter = %v, want its name, type and required", id, parameter)
						}
					}
				}
			}
		}
	}
}

func sameJSON(t *testing.T, left, right []byte) bool {
	t.Helper()
	var a, b any
	if json.Unmarshal(left, &a) != nil || json.Unmarshal(right, &b) != nil {
		return false
	}
	one, _ := json.Marshal(a)
	other, _ := json.Marshal(b)
	return string(one) == string(other)
}

// One named service comes in full, and a name that fits nothing is refused with
// the reason.
func TestMCPListServicesTellsOneServiceInFull(t *testing.T) {
	t.Parallel()
	f := newMCPFixture(t, nil)
	key := f.issueKey("owner-a", "read")
	unavailable := ""
	for id, summary := range listedServices(t, f.call(key, "list_services", nil)) {
		result := f.call(key, "list_services", map[string]any{"service": id})
		services := listedServices(t, result)
		service := services[id]
		if len(services) != 1 || service == nil {
			t.Fatalf("service %s = %s", id, result.raw)
		}
		if result.structured["hint"] != nil {
			t.Errorf("%s comes in full but hints at more", id)
		}
		if _, told := service["parameters"].([]any); !told || service["available"] != summary["available"] || service["description"] != summary["description"] {
			t.Errorf("service %s = %v", id, service)
		}
		// How many items an input takes decides the choice: a multiview service may need two pictures.
		for index, raw := range summary["inputs"].([]any) {
			short, full := raw.(map[string]any), service["inputs"].([]any)[index].(map[string]any)
			for _, field := range []string{"name", "kind", "required", "min_items", "max_items"} {
				if short[field] != full[field] {
					t.Errorf("the overview of %s: input %v has %s %v, want %v", id, full["name"], field, short[field], full[field])
				}
			}
		}
		if service["available"] == false {
			unavailable = id
		}
	}
	remesh := listedServices(t, f.call(key, "list_services", map[string]any{"service": callRemesh, "capability": "remesh"}))[callRemesh]
	if remesh["rules"] == nil || remesh["description"] == nil || remesh["inputs"].([]any)[0].(map[string]any)["accepts"] == nil {
		t.Fatalf("remesh = %v", remesh)
	}
	// A service that cannot run is told, as unavailable, whatever else is asked.
	if unavailable == "" {
		t.Fatal("the harness has no unavailable service")
	}
	if got := listedServices(t, f.call(key, "list_services", map[string]any{"service": unavailable, "available_only": true})); got[unavailable]["available"] != false {
		t.Fatalf("unavailable service = %v", got)
	}
	for name, test := range map[string]struct {
		arguments  map[string]any
		code, says string
	}{
		"unknown":          {map[string]any{"service": "no/such/service"}, "service_not_found", "no/such/service"},
		"not exact":        {map[string]any{"service": strings.ToUpper(callRemesh)}, "service_not_found", strings.ToUpper(callRemesh)},
		"not served":       {map[string]any{"service": "meshy/processing/uv-unwrap"}, "service_not_found", "uv-unwrap"},
		"other capability": {map[string]any{"service": callRemesh, "capability": "image-to-3d"}, "service_mismatch", callRemesh},
		"retired":          {map[string]any{"service": "meshy/meshy-7.1/image-to-3d"}, "service_mismatch", "meshy/meshy-7.5/image-to-3d"},
		"bad capability":   {map[string]any{"service": callRemesh, "capability": "nothing"}, "invalid_arguments", "$.capability"},
		"empty":            {map[string]any{"service": ""}, "invalid_arguments", "$.service"},
	} {
		if got := f.call(key, "list_services", test.arguments); !got.isError || got.problemCode() != test.code || !strings.Contains(got.text[0], test.says) {
			t.Errorf("%s = %s", name, got.raw)
		}
	}
}

// A Catalog from before the service argument has no way to ask for the details,
// so its listing stays complete and has no new field.
func TestMCPListServicesOfAnOlderCatalogStaysComplete(t *testing.T) {
	t.Parallel()
	older := newMCPFixture(t, nil, func(application *catalog.ApplicationSchema) {
		for index := range application.MCPPublic.Tools {
			tool := &application.MCPPublic.Tools[index]
			if tool.Name != catalog.MCPToolListServices {
				continue
			}
			var input map[string]any
			if err := json.Unmarshal(tool.InputSchema, &input); err != nil {
				t.Fatal(err)
			}
			delete(input["properties"].(map[string]any), "service")
			tool.InputSchema, _ = json.Marshal(input)
		}
	})
	key := older.issueKey("owner-a", "read")
	for _, arguments := range []map[string]any{nil, {"capability": "remesh"}} {
		result := older.call(key, "list_services", arguments)
		remesh := listedServices(t, result)[callRemesh]
		if result.structured["hint"] != nil || remesh["description"] != nil || remesh["rules"] == nil || remesh["provider_name"] == nil ||
			remesh["parameters"].([]any)[0].(map[string]any)["label"] == nil {
			t.Fatalf("older listing = %v", remesh)
		}
	}
	if got := older.call(key, "list_services", map[string]any{"service": callRemesh}); got.problemCode() != "invalid_arguments" {
		t.Fatalf("an undeclared argument = %s", got.raw)
	}
}
