package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema/toolschema"
	"github.com/LeXwDeX/Plinth/internal/transport/httpapi"
)

const (
	callImageService = "openai/gpt-image-2/text-to-image"
	callEditService  = "openai/gpt-image-2/image-to-image"
	callTextModel    = "meshy/meshy-7.5/text-to-3d"
	callModelService = "meshy/meshy-7.5/image-to-3d"
	callRemesh       = "meshy/processing/remesh"
)

// callService calls the pass-through tool and checks what every answer of it
// holds: its served schema, no status block and no status line.
func (f *mcpFixture) callService(key, service string, input map[string]any, more ...map[string]any) toolResult {
	f.t.Helper()
	arguments := map[string]any{"service": service, "input": input, "asset": "Direct", "idempotency_key": idem("direct")}
	for _, extra := range more {
		maps.Copy(arguments, extra)
	}
	result := f.call(key, "call_service", arguments)
	served, _, err := f.application.MCPPublic.ToolOutputSchema("call_service")
	if err != nil {
		f.t.Fatal(err)
	}
	declared, err := toolschema.Parse(served, toolschema.Options{RootObject: true})
	if err != nil {
		f.t.Fatal(err)
	}
	encoded, _ := json.Marshal(result.structured)
	if err := declared.Validate(encoded); err != nil {
		f.t.Errorf("call_service breaks its served output schema: %v\n%s", err, encoded)
	}
	if _, present := result.structured["status"]; present || len(result.text) != 1 {
		f.t.Errorf("call_service carries a status: %s", result.raw)
	}
	return result
}

func (f *mcpFixture) tasks() int { return f.countRows(`SELECT COUNT(*) FROM generation_tasks`) }

func (f *mcpFixture) inputOf(task string) map[string]any {
	f.t.Helper()
	found, err := f.module.Get(f.t.Context(), "owner-a", generation.TaskID(task))
	if err != nil {
		f.t.Fatal(err)
	}
	var input map[string]any
	if err := json.Unmarshal(found.Input, &input); err != nil {
		f.t.Fatal(err)
	}
	return input
}

func TestMCPCallServiceRunsWhatTheCallerWrote(t *testing.T) {
	t.Parallel()
	f := newMCPFixture(t, nil)
	key := f.issueKey("owner-a", "generate")
	const prompt = "  a red barrel, exactly as written  "
	result := f.callService(key, callImageService, map[string]any{"prompt": prompt, "quality": "low"})
	id := taskID(t, result)
	if keys := slices.Sorted(maps.Keys(result.structured)); !slices.Equal(keys, []string{"poll_after_seconds", "service", "state", "task_id", "terminal"}) {
		t.Fatalf("answer = %v; call_service answers the Task and no more", keys)
	}
	if result.structured["service"] != callImageService || result.structured["terminal"] != false {
		t.Fatalf("answer = %s", result.raw)
	}
	input := f.inputOf(id)
	// quality is a parameter the platform advises to leave: no reason is asked for.
	if input["prompt"] != prompt || input["quality"] != "low" {
		t.Fatalf("frozen input = %v", input)
	}
	if got := f.countRows(`SELECT COUNT(*) FROM execution_grants WHERE task_id = ?`, id); got != 1 {
		t.Fatalf("grants of the task = %d; the call must go through an authorization", got)
	}
}

func TestMCPCallServiceRefusesByNameAndMakesNothing(t *testing.T) {
	t.Parallel()
	f := newMCPFixture(t, nil)
	key := f.issueKey("owner-a", "generate")
	picture := f.upload(key, testPNG(t, 96))
	for name, test := range map[string]struct {
		service string
		input   map[string]any
		names   string
		why     string
	}{
		"unknown":          {callImageService, map[string]any{"prompt": "x", "promtp": "y"}, "$.input.promtp", "没有这个参数"},
		"hidden":           {callImageService, map[string]any{"prompt": "x", "moderation": "low"}, "$.input.moderation", "平台设置"},
		"fixed":            {callRemesh, map[string]any{"source_task": "task_none", "target_formats": []any{"glb"}}, "$.input.target_formats", "usdz"},
		"consent":          {callModelService, map[string]any{"reference_assets": []any{picture}, "authorize_extra_credits": true}, "$.input.authorize_extra_credits", "访问 Key"},
		"source address":   {callRemesh, map[string]any{"source_url": "https://example.test/a.glb"}, "$.input.source_url", "平台设置"},
		"overridden":       {callModelService, map[string]any{"reference_assets": []any{picture}, "target_polycount": 5000, "should_remesh": false}, "$.input.should_remesh", "true"},
		"retired value":    {callImageService, map[string]any{"prompt": "x", "size": "auto"}, "$.input.size", "2880x2880"},
		"not applied":      {"meshy/nano-banana-3/text-to-image", map[string]any{"prompt": "x", "generate_multi_view": true, "aspect_ratio": "16:9"}, "$.input.aspect_ratio", "不会发给服务商"},
		"missing source":   {callRemesh, map[string]any{"source_task": "task_none"}, "$.input.source_task", "没有找到"},
		"missing file":     {callRemesh, map[string]any{"source_asset": "asset_none"}, "$.input.source_asset", "没有找到"},
		"mask, no picture": {callEditService, map[string]any{"prompt": "x", "mask": picture}, "$.input.mask", ""},
	} {
		result := f.callService(key, test.service, test.input)
		if !result.isError || !strings.Contains(result.raw, test.names) || !strings.Contains(result.raw, test.why) {
			t.Errorf("%s: %s", name, result.raw)
		}
	}
	// What the kernel validates is refused there.
	for name, input := range map[string]map[string]any{
		"out of range": {"reference_assets": []any{picture}, "target_polycount": 1},
		"wrong option": {"reference_assets": []any{picture}, "topology": "hexagon"},
		// A list longer than the service takes is refused, never cut.
		"too many": {"reference_assets": []any{picture, f.upload(key, testPNG(t, 97))}},
	} {
		want := map[string]string{"out of range": "input_refused", "wrong option": "input_refused", "too many": "最多接受 1 张"}[name]
		if result := f.callService(key, callModelService, input); !result.isError || !strings.Contains(result.raw, want) {
			t.Errorf("%s: %s", name, result.raw)
		}
	}
	for name, call := range map[string]toolResult{
		"unknown service":  f.callService(key, "no/such/service", map[string]any{"prompt": "x"}),
		"no service":       f.call(key, "call_service", map[string]any{"input": map[string]any{}, "idempotency_key": idem("direct")}),
		"no input":         f.call(key, "call_service", map[string]any{"service": callImageService, "idempotency_key": idem("direct")}),
		"no key":           f.call(key, "call_service", map[string]any{"service": callImageService, "input": map[string]any{"prompt": "x"}}),
		"no prompt":        f.callService(key, callImageService, map[string]any{}),
		"another's upload": f.callService(f.issueKey("owner-b", "generate"), callModelService, map[string]any{"reference_assets": []any{picture}}),
	} {
		if !call.isError {
			t.Errorf("%s: %s", name, call.raw)
		}
	}
	if f.tasks() != 0 {
		t.Fatalf("a refused call made %d tasks", f.tasks())
	}
	if read := f.issueKey("owner-a", "read"); decodeToolResult(t, f.post(read, "tools/call", map[string]any{
		"name": "call_service", "arguments": map[string]any{}})).code != http.StatusForbidden {
		t.Fatal("a read key may call call_service")
	}
}

func TestMCPCallServiceTakesPicturesAndModelSources(t *testing.T) {
	t.Parallel()
	f := newMCPFixture(t, nil)
	key := f.issueKey("owner-a", "generate")
	picture := f.callService(key, callImageService, map[string]any{"prompt": "a barrel"})
	drawn := f.finish("owner-a", taskID(t, picture))
	// A picture output of the person's own Task is a picture input.
	model := f.callService(key, callModelService, map[string]any{"reference_assets": []any{string(drawn.Assets[0].ID)}})
	source := taskID(t, model)
	if early := f.callService(key, callRemesh, map[string]any{"source_task": source}); !early.isError || !strings.Contains(early.raw, "$.input.source_task") {
		t.Fatalf("a running source = %s", early.raw)
	}
	f.finish("owner-a", source)
	file := ""
	for name, input := range map[string]map[string]any{
		"task":            {"source_task": source},
		"file of a task":  {"source_asset": source},
		"another's asset": {"source_task": source},
	} {
		result := f.callService(key, callRemesh, input, map[string]any{"asset": "Other " + name})
		got := f.inputOf(taskID(t, result))
		if name == "file of a task" {
			file, _ = got["source_asset"].(string)
			if file == "" || file == source {
				t.Fatalf("source_asset = %v; a task ID becomes the ID of its main model file", got)
			}
		} else if got["source_task"] != source {
			t.Fatalf("%s: input = %v", name, got)
		}
		f.settle("owner-a")
	}
	if named := f.callService(key, callRemesh, map[string]any{"source_asset": file}); named.isError {
		t.Fatalf("a model file ID = %s", named.raw)
	}
	before := f.tasks()
	stranger := f.issueKey("owner-b", "generate")
	for _, input := range []map[string]any{{"source_task": source}, {"source_asset": source}, {"source_asset": file}} {
		if result := f.callService(stranger, callRemesh, input); !result.isError || !strings.Contains(result.raw, "没有找到") {
			t.Fatalf("another person's source %v = %s", input, result.raw)
		}
	}
	f.settle("owner-a")
	first := f.splitInto(source, 3)
	parts := f.callService(key, callRemesh, map[string]any{"source_asset": source})
	if !parts.isError || !strings.Contains(parts.raw, first) || !strings.Contains(parts.raw, "part-3") || f.tasks() != before {
		t.Fatalf("a split source = %s", parts.raw)
	}
}

func TestMCPCallServiceKeepsIdempotencyAndTheStepMode(t *testing.T) {
	t.Parallel()
	f := newMCPFixture(t, nil)
	key := f.issueKey("owner-a", "generate")
	f.setMCPSteps("owner-a", approvalpolicy.StepSetting{Mode: approvalpolicy.StepModeCap, Cap: 1})
	same := map[string]any{"idempotency_key": idem("once")}
	first := taskID(t, f.callService(key, callTextModel, map[string]any{"prompt": "a barrel"}, same))
	if again := taskID(t, f.callService(key, callTextModel, map[string]any{"prompt": "a barrel"}, same)); again != first || f.tasks() != 1 {
		t.Fatalf("a retry made task %s, want %s", again, first)
	}
	if changed := f.callService(key, callTextModel, map[string]any{"prompt": "a crate"}, same); changed.problemCode() != "idempotency_conflict" {
		t.Fatalf("another input under the key = %s", changed.raw)
	}
	f.settle("owner-a")
	if over := f.callService(key, callTextModel, map[string]any{"prompt": "a crate"}); !over.isError || f.tasks() != 1 {
		t.Fatalf("a step over the cap = %s", over.raw)
	}
	f.exec(`UPDATE generation_tasks SET state = 'FAILED', failure_json = ? WHERE id = ?`, `{"code":"provider_rejected","message":"no"}`, first)
	failed := f.callService(key, callTextModel, map[string]any{"prompt": "a barrel"}, same)
	if failed.structured["task_id"] != first || failed.structured["terminal"] != true || failed.structured["failure"] == nil {
		t.Fatalf("a retry of a failed task = %s", failed.raw)
	}
	// An extension-aware client gets the protocol's Task, as from every start tool.
	f.startTask(key, "call_service", map[string]any{"service": callImageService, "input": map[string]any{"prompt": "x"}, "idempotency_key": idem("task")})
}

// list_services names every parameter call_service takes, with what a caller
// needs to write it.
func TestMCPListServicesDescribesWhatCallServiceTakes(t *testing.T) {
	t.Parallel()
	f := newMCPFixture(t, nil)
	result := f.call(f.issueKey("owner-a", "read"), "list_services", nil)
	services := map[string]map[string]map[string]any{}
	rules := map[string]any{}
	for _, group := range result.structured["groups"].([]any) {
		for _, capability := range group.(map[string]any)["capabilities"].([]any) {
			for _, raw := range capability.(map[string]any)["services"].([]any) {
				service := raw.(map[string]any)
				named := map[string]map[string]any{}
				inputs, _ := service["inputs"].([]any)
				for _, parameter := range slices.Concat(inputs, service["parameters"].([]any)) {
					view := parameter.(map[string]any)
					named[view["name"].(string)] = view
				}
				services[service["id"].(string)], rules[service["id"].(string)] = named, service["rules"]
			}
		}
	}
	if prompt := services[callImageService]["prompt"]; prompt == nil || prompt["required"] != true {
		t.Fatalf("prompt = %v", prompt)
	}
	if faces := services[callModelService]["target_polycount"]; faces["minimum"] != 100.0 || faces["maximum"] != 300000.0 || faces["default"] != 300000.0 {
		t.Fatalf("target_polycount = %v", faces)
	}
	if formats := services[callModelService]["target_formats"]; formats["max_items"] != 6.0 {
		t.Fatalf("target_formats = %v", formats)
	}
	remesh := services[callRemesh]
	if !slices.Equal(remesh["source_asset"]["accepts"].([]any), []any{"task_id", "model_asset_id"}) ||
		!slices.Equal(remesh["source_task"]["accepts"].([]any), []any{"task_id"}) || remesh["source_task"]["same_provider"] != true ||
		!slices.Equal(services[callModelService]["reference_assets"]["accepts"].([]any), []any{"image_id"}) ||
		services["local/model-parts/split"]["source_asset"]["same_asset"] != true {
		t.Fatalf("sources = %v", remesh)
	}
	if text, _ := json.Marshal(rules[callRemesh]); !bytes.Contains(text, []byte(`"minimum":1`)) || bytes.Contains(text, []byte("source_url")) {
		t.Fatalf("rules = %s; one source is needed, and the closed one is not named", text)
	}
	if rules[callTextModel] == nil {
		t.Fatal("a rule about values that do not go together is not told")
	}
	for _, closed := range []string{"authorize_extra_credits", "texture_model"} {
		if services[callModelService][closed] != nil {
			t.Fatalf("%s is listed but call_service refuses it", closed)
		}
	}
}

// Behind a trusted proxy the failed keys of one client do not throttle another
// (#1496); from any other peer a forwarding header is client input.
func TestMCPThrottlesTheClientBehindATrustedProxy(t *testing.T) {
	t.Parallel()
	proxies := []netip.Prefix{netip.MustParsePrefix("203.0.113.5/32")}
	setMCPRuntime(t, harnessMCPRuntime{proxies: proxies, public: httpapi.MCPPublicRuntime{Listening: true, URL: "https://studio.example.test/mcp"}})
	f := newMCPFixture(t, nil, mcpLimits(1000, 2))
	valid := f.issueKey("owner-a", "read")
	const proxy, stranger = "203.0.113.5:443", "198.51.100.66:443"
	from := func(client string) func(*http.Request) { return withHeader("X-Forwarded-For", client) }
	for range 2 {
		if got := f.status("plk_wrong", fromPeer(proxy), from("198.51.100.1")); got.Code != http.StatusUnauthorized {
			t.Fatalf("failed attempt = %d", got.Code)
		}
	}
	requireLimited(t, f.status(valid, fromPeer(proxy), from("198.51.100.1")), mcpCodeAuthThrottled, 60)
	// What the client itself wrote stands before the address the proxy added.
	requireLimited(t, f.status(valid, fromPeer(proxy), from("198.51.100.2, 198.51.100.1")), mcpCodeAuthThrottled, 60)
	if got := f.status(valid, fromPeer(proxy), from("198.51.100.2")); got.Code != http.StatusOK {
		t.Fatalf("another client behind the proxy = %d %s", got.Code, got.Body.String())
	}
	for index := range 2 {
		if got := f.status("plk_wrong", fromPeer(stranger), from([]string{"198.51.100.3", "198.51.100.4"}[index])); got.Code != http.StatusUnauthorized {
			t.Fatalf("failed attempt = %d", got.Code)
		}
	}
	requireLimited(t, f.status(valid, fromPeer(stranger), from("198.51.100.5")), mcpCodeAuthThrottled, 60)
	if got := f.status(valid, fromPeer("198.51.100.3:9")); got.Code != http.StatusOK {
		t.Fatalf("a forged address throttled its owner: %d", got.Code)
	}
	// Without a public address the listener is not behind a proxy: the main
	// server's list changes nothing, as before the setting existed.
	t.Run("no public address", func(t *testing.T) {
		t.Parallel()
		setMCPRuntime(t, harnessMCPRuntime{proxies: proxies, public: httpapi.MCPPublicRuntime{Listening: true}})
		f := newMCPFixture(t, nil, mcpLimits(1000, 2))
		for _, client := range []string{"198.51.100.1", "198.51.100.2"} {
			if got := f.status("plk_wrong", fromPeer(proxy), from(client)); got.Code != http.StatusUnauthorized {
				t.Fatalf("failed attempt = %d", got.Code)
			}
		}
		requireLimited(t, f.status(f.issueKey("owner-a", "read"), fromPeer(proxy), from("198.51.100.3")), mcpCodeAuthThrottled, 60)
	})
}

// A download address of an answer starts with the public address when the
// request came to its host, and with the address the request used otherwise.
func TestMCPDownloadAddressesFollowThePublicAddress(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ public, host, prefix string }{
		"its host":             {"https://studio.example.test/plinth/mcp", "studio.example.test", "https://studio.example.test/plinth/mcp/tasks/"},
		"another host":         {"https://studio.example.test/plinth/mcp", "example.com", "http://example.com/mcp/tasks/"},
		"default port written": {"https://studio.example.test:443/mcp", "studio.example.test", "https://studio.example.test:443/mcp/tasks/"},
		"default port asked":   {"https://studio.example.test/mcp", "studio.example.test:443", "https://studio.example.test/mcp/tasks/"},
		"another port":         {"https://studio.example.test:8443/mcp", "studio.example.test", "http://studio.example.test/mcp/tasks/"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			setMCPRuntime(t, harnessMCPRuntime{public: httpapi.MCPPublicRuntime{Listening: true, URL: test.public}})
			f := newMCPFixture(t, nil)
			task := f.succeededTask("owner-a", "", "public-task")
			answer := decodeToolResult(t, f.post(f.issueKey("owner-a", "read"), "tools/call",
				map[string]any{"name": "get_task_assets", "arguments": map[string]any{"task_id": string(task.ID)}},
				func(r *http.Request) { r.Host = test.host }))
			if url := answer.structured["assets"].([]any)[0].(map[string]any)["download_url"].(string); !strings.HasPrefix(url, test.prefix) {
				t.Errorf("download_url = %q, want %s…", url, test.prefix)
			}
		})
	}
}

// opencode 2.7.0 opens a server with these two requests: a text ID, lower-case
// headers and capabilities with extensions this server does not know.
func TestMCPAcceptsTheRequestsOfOpencode(t *testing.T) {
	t.Parallel()
	f := newMCPFixture(t, nil)
	key := f.issueKey("owner-a", "generate")
	for method, id := range map[string]any{"server/discover": "server-discover-probe-1", "tools/list": 1} {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": map[string]any{"_meta": map[string]any{
			"io.modelcontextprotocol/protocolVersion": mcpTestProtocol,
			"io.modelcontextprotocol/clientInfo":      map[string]any{"name": "opencode", "version": "2.7.0"},
			"io.modelcontextprotocol/clientCapabilities": map[string]any{
				"elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}},
				"extensions":  map[string]any{"example.test/unknown": map[string]any{"mimeTypes": []string{"text/html"}}},
			},
		}}})
		answer := f.post(key, method, nil, func(r *http.Request) {
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		})
		var envelope struct {
			ID     any            `json:"id"`
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal(answer.Body.Bytes(), &envelope); err != nil || answer.Code != http.StatusOK || envelope.Result == nil {
			t.Fatalf("%s = %d %s", method, answer.Code, answer.Body.String())
		}
		if envelope.Result["resultType"] != "complete" || envelope.Result["ttlMs"] != 0.0 || envelope.Result["cacheScope"] != "private" {
			t.Fatalf("%s lacks a required member: %s", method, answer.Body.String())
		}
		if versions, _ := envelope.Result["supportedVersions"].([]any); method == "server/discover" &&
			!slices.Equal(versions, []any{mcpTestProtocol}) {
			t.Fatalf("supportedVersions = %v; opencode gives up a server without them", versions)
		}
		if text, isText := id.(string); isText && envelope.ID != text {
			t.Fatalf("id = %v, want %q", envelope.ID, text)
		}
		if method == "tools/list" && !strings.Contains(answer.Body.String(), `"call_service"`) {
			t.Fatalf("tools/list has no call_service: %s", answer.Body.String())
		}
	}
}
