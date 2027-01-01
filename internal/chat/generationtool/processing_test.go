package generationtool_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// processingGateway serves the real default Offerings and a set of seeded
// tasks, and records what was frozen for each paid step.
type processingGateway struct {
	// inputErr is what the read-only input check answers.
	inputErr error
	*grantGateway
	product *catalog.Catalog
	tasks   map[generation.TaskID]generation.Task
	frozen  []generation.PrepareInputCommand
	// prepareErr, when set, makes PrepareInput refuse (the kernel's own
	// input contract check).
	prepareErr       error
	normalize        bool
	parameterFixture func(generation.Offering) generation.Offering
	submitted        []generation.SubmitPreparedCommand
	// listAll makes List ignore the state filter, standing in for a lister
	// that does not apply it.
	listAll bool
	// branchRefs is the read-only ancestor scope a branch inherits (#186).
	branchRefs map[string]map[generation.TaskID]bool
}

func (g *processingGateway) TaskInSession(_ context.Context, owner generation.OwnerID, session string, task generation.TaskID) (bool, error) {
	source, found := g.tasks[task]
	return found && source.OwnerID == owner && g.branchRefs[session][task], nil
}

func (g *processingGateway) SubmitPrepared(ctx context.Context, cmd generation.SubmitPreparedCommand) (generation.Accepted, error) {
	g.submitted = append(g.submitted, cmd)
	return g.grantGateway.SubmitPrepared(ctx, cmd)
}

func (g *processingGateway) Offerings(capability generation.Capability) []generation.Offering {
	offerings := g.product.List(capability)
	if g.parameterFixture != nil {
		for i, o := range offerings {
			offerings[i] = g.parameterFixture(o)
		}
	}
	return offerings
}

// ValidateOfferingInput stands in for the kernel's read-only input check, so
// the format coverage's routes are offered the way they are in production. The
// harness has no source trust or resource profile of its own to check; a test
// of a refused route wraps the gateway with its own check.
func (g *processingGateway) ValidateOfferingInput(context.Context, generation.OwnerID, generation.OfferingID, string, json.RawMessage) error {
	return g.inputErr
}

func (g *processingGateway) PrepareInput(ctx context.Context, cmd generation.PrepareInputCommand) (generation.PreparedInput, error) {
	if g.prepareErr != nil {
		return generation.PreparedInput{}, g.prepareErr
	}
	if g.normalize {
		_, normalized, err := g.product.Normalize(cmd.Capability, cmd.OfferingID, cmd.Input)
		if err != nil {
			return generation.PreparedInput{}, err
		}
		cmd.Input = normalized
	}
	g.frozen = append(g.frozen, cmd)
	return g.grantGateway.PrepareInput(ctx, cmd)
}

func (g *processingGateway) Get(_ context.Context, owner generation.OwnerID, id generation.TaskID) (generation.Task, error) {
	if id == "accepted-agent-task" {
		// The task that the last frozen step produced, as the kernel would
		// have created it.
		last := g.frozen[len(g.frozen)-1]
		offering, _ := g.product.Get(last.OfferingID)
		if g.parameterFixture != nil {
			offering = g.parameterFixture(offering)
		}
		g.mu.Lock()
		quote := g.submittedQuote // the native quote the kernel froze on the submitted input (#626)
		g.mu.Unlock()
		return generation.Task{ID: id, OwnerID: owner, SessionID: "session-a", State: generation.TaskSucceeded,
			Capability: last.Capability, Offering: offering, Input: last.Input, NativeQuote: quote,
			Assets: []generation.Asset{
				{ID: "out-model", Role: "model", Variant: "glb", StorageKey: "k1", MediaType: "model/gltf-binary"},
				{ID: "out-fbx", Role: "model", Variant: "fbx", StorageKey: "k2", MediaType: "application/octet-stream"},
				{ID: "out-thumb", Role: "thumbnail", StorageKey: "k3", MediaType: "image/png"},
			}}, nil
	}
	task, found := g.tasks[id]
	if !found || task.OwnerID != owner {
		return generation.Task{}, &generation.Error{Code: generation.ErrNotFound, Operation: "get"}
	}
	return task, nil
}

func (g *processingGateway) List(_ context.Context, scope generation.TaskListScope, query generation.ListQuery) (generation.TaskPage, error) {
	var page generation.TaskPage
	for _, task := range g.tasks {
		inScope := task.SessionID == query.SessionID ||
			(query.IncludeBranchRefs && g.branchRefs[query.SessionID][task.ID])
		if task.OwnerID != scope.OwnerID() || (query.SessionID != "" && !inScope) ||
			(!g.listAll && task.State != generation.TaskSucceeded) {
			continue
		}
		page.Tasks = append(page.Tasks, task)
	}
	page.Total = len(page.Tasks)
	return page, nil
}

type processingHarness struct {
	t            *testing.T
	gateway      *processingGateway
	executor     *generationtool.Executor
	app          catalog.ApplicationSchema
	meshy        string
	tripo        string
	calls        int
	known        []string
	manual       []string
	databasePath string
	// config rebuilds the executor around another gateway.
	config generationtool.Config
	// nothingSelected leaves a call as the test wrote it. Otherwise a call that
	// names its model runs with that model selected, as on the page: a fixture
	// session holds many models, and a paid step asks which one to use when
	// nothing is selected or named (#1462).
	nothingSelected bool
}

// policy is the approval policy the harness's executor uses.
func (h *processingHarness) policy() approvalpolicy.Policy {
	return approvalpolicy.New(h.app.Chat.ApprovalPolicy.DefaultMode, h.app.Chat.ApprovalPolicy.Modes, h.manual, h.known)
}

func newProcessingHarness(t *testing.T, mode string, seed func(h *processingHarness) []generation.Task) *processingHarness {
	t.Helper()
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "processing.db")
	repo, err := sqlitetest.Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	now := time.Now().UTC()
	if _, err := repo.CreateSession(ctx, chat.Session{ID: "session-a", OwnerID: "owner-a", OwnerName: "Owner",
		Title: "test", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.StartTurn(ctx, "owner-a",
		chat.Message{ID: "user-a", SessionID: "session-a", Role: "user", Content: "go", CreatedAt: now},
		chat.Message{ID: "turn-a", SessionID: "session-a", Role: "assistant", Content: "pending", CreatedAt: now},
		chat.Event{SessionID: "session-a", Data: map[string]any{"type": "message.created"}, CreatedAt: now},
		chat.Stream{SessionID: "session-a", Status: "active"},
		chat.Turn{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
			State: "running", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	// These executor tests explicitly enable the legacy Tripo conversion path.
	// Its Provider identity must not depend on the order of other converters.
	product := catalogtest.LoadDefaultWithTripoConversion(t)
	tripo, ok := product.Get(catalogtest.TripoFormatConversionID)
	if !ok {
		t.Fatal("legacy Tripo conversion fixture is missing")
	}
	application := product.Application()
	harness := &processingHarness{t: t, app: application, databasePath: databasePath,
		meshy: product.List("retexture")[0].ProviderID, tripo: tripo.ProviderID}
	harness.gateway = &processingGateway{
		grantGateway: &grantGateway{fakeGateway: &fakeGateway{}, repo: repo},
		product:      product, tasks: map[generation.TaskID]generation.Task{}}
	harness.gateway.grantGateway.offering = product.Get
	for _, task := range seed(harness) {
		harness.gateway.tasks[task.ID] = task
	}
	var known, manual []string
	for _, capability := range application.Capabilities {
		known = append(known, string(capability.ID))
	}
	for _, capability := range application.Chat.ApprovalPolicy.ManualApprovalCapabilities {
		manual = append(manual, string(capability))
	}
	harness.known, harness.manual = known, manual
	policy := harness.policy()
	service := &executiongrant.Service{Grants: repo, Prepared: repo, Policy: policy, Modes: sessionMode{mode: mode}}
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	harness.config = generationtool.Config{Gateway: harness.gateway, References: &fakeReferences{},
		Operations: repo, Grants: service, Chat: application.Chat, ModelDelivery: application.ModelDelivery,
		InputAssetRoute: "/api/v1/input-assets/{assetID}",
		Texts:           texts,
		StopRequested:   func(context.Context, string, string, string) (bool, error) { return false, nil }}
	harness.executor, err = generationtool.New(harness.config)
	if err != nil {
		t.Fatal(err)
	}
	return harness
}

// modelTask is a succeeded 3D task with saved model files, created an hour
// ago: a Provider still keeps its upstream job (#325 judges that by age).
// fixtureOfferingID names the default Catalog Offering a fixture task came
// from: Meshy processing takes only the source task types its documentation
// lists, by exact Offering (#329).
func fixtureOfferingID(provider string, capability generation.Capability) generation.OfferingID {
	if provider != "meshy" {
		return ""
	}
	switch capability {
	case generation.TextTo3D, generation.ImageTo3D:
		return generation.OfferingID("meshy/meshy-7.5/" + string(capability))
	case generation.Remesh, generation.Retexture, generation.Rigging, generation.Animation:
		return generation.OfferingID("meshy/processing/" + string(capability))
	}
	return ""
}

// storedModelMediaType is the media type the platform stores a model file of this
// variant under: a GLB is model/gltf-binary, which the Meshy processing steps
// declare for their source_asset and refuse anything else for (#1017). The other
// variants keep a generic label no test here reads.
func storedModelMediaType(variant string) string {
	if variant == "glb" {
		return "model/gltf-binary"
	}
	return "model/" + variant
}

func modelTask(id, owner, session, provider string, capability generation.Capability, variants ...string) generation.Task {
	task := generation.Task{ID: generation.TaskID(id), OwnerID: generation.OwnerID(owner), SessionID: session,
		Capability: capability, State: generation.TaskSucceeded,
		Offering:     generation.Offering{ID: fixtureOfferingID(provider, capability), ProviderID: provider, ProviderName: "Provider", ModelName: "Model"},
		CreatedAt:    time.Now().UTC().Add(-time.Hour).Truncate(time.Second),
		ProviderData: json.RawMessage(`{"upstream_job":"UPSTREAM-SECRET"}`)}
	for _, variant := range variants {
		task.Assets = append(task.Assets, generation.Asset{ID: generation.AssetID(id + "-" + variant), TaskID: task.ID,
			Role: "model", Variant: variant, StorageKey: "key/" + variant, MediaType: storedModelMediaType(variant), Size: 1024})
	}
	task.Assets = append(task.Assets, generation.Asset{ID: generation.AssetID(id + "-thumb"), TaskID: task.ID,
		Role: "thumbnail", StorageKey: "key/thumb", MediaType: "image/png"})
	return task
}

func (h *processingHarness) tool(name string) catalog.ChatToolSchema {
	for _, tool := range h.app.Chat.Tools {
		if tool.Name == name {
			return tool
		}
	}
	h.t.Fatalf("tool %s missing", name)
	return catalog.ChatToolSchema{}
}

func (h *processingHarness) run(name, arguments string) (chat.ToolResult, []chat.ToolObservation) {
	return h.runAs("owner-a", "session-a", name, arguments, nil)
}

func (h *processingHarness) runAs(owner, session, name, arguments string, history []chat.Message) (chat.ToolResult, []chat.ToolObservation) {
	h.t.Helper()
	return h.runWith(owner, session, name, arguments, history, chat.TurnOptions{})
}

func (h *processingHarness) runWith(owner, session, name, arguments string, history []chat.Message, options chat.TurnOptions) (chat.ToolResult, []chat.ToolObservation) {
	h.t.Helper()
	return h.runInReply(owner, session, name, arguments, history, chat.Message{}, options)
}

// runInReply runs the call as a later step of a reply that already produced
// turn (#25).
func (h *processingHarness) runInReply(owner, session, name, arguments string, history []chat.Message, turn chat.Message, options chat.TurnOptions) (chat.ToolResult, []chat.ToolObservation) {
	h.t.Helper()
	h.calls++
	command := chat.ToolCommand{OwnerID: owner, SessionID: session, AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: fmt.Sprintf("call-%d", h.calls), Name: name, Arguments: []byte(arguments)},
		Tool: h.tool(name), History: history, Turn: turn, Options: options}
	return h.execute(command)
}

// runCall executes a call with a fixed ID so a second run takes the stored
// operation's resume path, as a restarted turn or a bound task does.
func (h *processingHarness) runCall(callID, name, arguments string) chat.ToolResult {
	h.t.Helper()
	command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
		Call: agents.ToolCall{ID: callID, Name: name, Arguments: []byte(arguments)},
		Tool: h.tool(name)}
	result, _ := h.execute(command)
	return result
}

func (h *processingHarness) execute(command chat.ToolCommand) (chat.ToolResult, []chat.ToolObservation) {
	h.t.Helper()
	var observed []chat.ToolObservation
	if !h.nothingSelected && len(command.Options.Selection) == 0 && command.Tool.Processing != nil {
		var arguments map[string]any
		_ = json.Unmarshal(command.Call.Arguments, &arguments)
		named, _ := arguments[command.Tool.Processing.SourceTaskArgument].(string)
		if _, ok := h.gateway.tasks[generation.TaskID(named)]; ok {
			command.Options.Selection = []chat.Attachment{{Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: named}}
		}
	}
	result, err := h.executor.Execute(context.Background(), command, func(o chat.ToolObservation) error {
		observed = append(observed, o)
		return nil
	})
	if err != nil {
		h.t.Fatalf("execute %s: %v", command.Call.Name, err)
	}
	return result, observed
}

func (h *processingHarness) content(result chat.ToolResult) map[string]any {
	h.t.Helper()
	var content map[string]any
	if err := json.Unmarshal([]byte(result.AgentContent), &content); err != nil {
		h.t.Fatalf("agent content %q: %v", result.AgentContent, err)
	}
	return content
}

func (h *processingHarness) frozenInput(index int) map[string]any {
	h.t.Helper()
	if len(h.gateway.frozen) <= index {
		h.t.Fatalf("frozen inputs = %d; want index %d", len(h.gateway.frozen), index)
	}
	var input map[string]any
	if err := json.Unmarshal(h.gateway.frozen[index].Input, &input); err != nil {
		h.t.Fatal(err)
	}
	return input
}

func (h *processingHarness) expectRejected(result chat.ToolResult, want string) {
	h.t.Helper()
	if !result.NoSubmission || result.Suspend || h.gateway.submitCount != 0 || len(h.gateway.frozen) != 0 {
		h.t.Fatalf("rejected step reached the paid path: %+v submits=%d frozen=%d", result, h.gateway.submitCount, len(h.gateway.frozen))
	}
	content := h.content(result)
	message, _ := content["error"].(string)
	if content["success"] != false || !strings.Contains(message, want) {
		h.t.Fatalf("rejection = %v; want text containing %q", content, want)
	}
	if strings.Contains(result.AgentContent, "UPSTREAM-SECRET") {
		h.t.Fatalf("rejection leaked upstream data: %s", result.AgentContent)
	}
}

// usePromptOverLimit rebuilds the executor with another over-limit policy. The
// shipped Catalog refuses; the historical Catalogs cut the prompt instead.
func (h *processingHarness) usePromptOverLimit(mode string) {
	h.t.Helper()
	h.config.Chat.Agent.PromptReport.OverLimit = mode
	executor, err := generationtool.New(h.config)
	if err != nil {
		h.t.Fatal(err)
	}
	h.executor = executor
}

func meshyCatalogTasks(h *processingHarness) []generation.Task {
	return []generation.Task{
		modelTask("model-1", "owner-a", "session-a", h.meshy, "text-to-3d", "glb"),
		modelTask("rig-1", "owner-a", "session-a", h.meshy, "rigging", "glb", "fbx"),
		modelTask("tripo-1", "owner-a", "session-a", h.tripo, "image-to-3d", "glb"),
		modelTask("other-owner", "owner-b", "session-a", h.meshy, "text-to-3d", "glb"),
		modelTask("other-session", "owner-a", "session-z", h.meshy, "text-to-3d", "glb"),
	}
}

// tripoProcessingTasks is the session's Tripo image-to-3D result. The Tripo
// processing Offerings take only their own provider's tasks, by exact Offering
// (#329), so the fixture names the Offering the task came from.
func tripoProcessingTasks(h *processingHarness) []generation.Task {
	task := modelTask("tripo-1", "owner-a", "session-a", h.tripo, "image-to-3d", "glb")
	task.Offering.ID = "tripo/tripo-v3.1-full/image-to-3d"
	return []generation.Task{task}
}

func TestRetextureAutoModeSubmitsFrozenSourceAndReportsCredits(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	// resolution and enable_pbr stay tool arguments mapped to the offering's
	// parameters. The Schema fixes PBR, so normalization replaces it; the
	// texture resolution is a public choice since #129, so 2k is kept.
	result, observed := h.run("retexture_model", `{"source_task_id":"model-1","prompt":"mossy stone","resolution":"2k","enable_pbr":false}`)
	if result.Suspend || h.gateway.submitCount != 1 {
		t.Fatalf("auto retexture did not submit: %+v submits=%d", result, h.gateway.submitCount)
	}
	input := h.frozenInput(0)
	if h.gateway.frozen[0].Capability != "retexture" || input["source_task"] != "model-1" || input["prompt"] != "mossy stone" ||
		input["texture_resolution"] != "2k" || input["enable_pbr"] != false || input["resolution"] != nil {
		t.Fatalf("frozen retexture = %+v %v", h.gateway.frozen[0], input)
	}
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	_, normalized, err := product.Normalize("retexture", h.gateway.frozen[0].OfferingID, h.gateway.frozen[0].Input)
	if err != nil {
		t.Fatal(err)
	}
	var fixed map[string]any
	if err := json.Unmarshal(normalized, &fixed); err != nil || fixed["texture_resolution"] != "2k" || fixed["enable_pbr"] != true {
		t.Fatalf("normalized retexture = %s, want the chosen 2k and the Schema-fixed PBR", normalized)
	}
	if _, leaked := input["source_url"]; leaked {
		t.Fatalf("source URL must never be passed: %v", input)
	}
	content := h.content(result)
	// Retexture is priced natively since #1025: the chosen 2k texture is the 10
	// base with no 8K surcharge, reported as the native quote, not as credits.
	quote, _ := content["native_quote"].(map[string]any)
	if content["success"] != true || content["approval"] != "policy" || content["estimated_credits"] != nil ||
		quote["unit"] != "meshy.credit" || quote["total_amount"] != "10" || quote["extra_amount"] != "0" {
		t.Fatalf("result = %v", content)
	}
	formats, _ := content["model_formats"].([]any)
	if len(formats) != 2 || formats[0] != "glb" {
		t.Fatalf("model formats = %v", content["model_formats"])
	}
	if len(observed) == 0 || observed[0].ApprovalSource != "policy" || observed[0].EstimatedCredits != 0 ||
		observed[0].NativeQuote == nil || observed[0].NativeQuote.TotalAmount != "10" {
		t.Fatalf("observation = %+v", observed)
	}
}

func TestRetextureManualModeWaitsForTheHuman(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "manual", meshyCatalogTasks)
	// resolution and enable_pbr stay tool arguments mapped to the offering's
	// parameters. The Schema fixes PBR, so normalization replaces it; the
	// texture resolution is a public choice since #129, so 2k is kept.
	result, observed := h.run("retexture_model", `{"source_task_id":"model-1","prompt":"mossy stone","resolution":"2k","enable_pbr":false}`)
	if result.Suspend || !result.NoSubmission || h.gateway.submitCount != 0 || len(observed) != 0 {
		t.Fatalf("manual retexture must wait for approval: %+v submits=%d observed=%d", result, h.gateway.submitCount, len(observed))
	}
	if len(h.gateway.frozen) != 1 || h.frozenInput(0)["source_task"] != "model-1" {
		t.Fatalf("the exact input must be frozen before the human decides: %+v", h.gateway.frozen)
	}
}

func TestRetextureStyleImageUsesTheReferenceAssetWithoutPrompt(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	history := []chat.Message{{Role: "user", ImageURLs: []string{"/api/v1/input-assets/style"}}}
	result, _ := h.runAs("owner-a", "session-a", "retexture_model",
		`{"source_task_id":"model-1","reference_image_indices":[1]}`, history)
	if result.NoSubmission || h.gateway.submitCount != 1 {
		t.Fatalf("style retexture rejected: %+v", result)
	}
	input := h.frozenInput(0)
	if input["style_asset"] != "configured-input-asset" {
		t.Fatalf("style input = %v", input)
	}
	if _, hasPrompt := input["prompt"]; hasPrompt {
		t.Fatalf("a style-image step must not carry a prompt: %v", input)
	}
}

func TestImplicitImageInTheTurnIsNotAStyleReference(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	history := []chat.Message{{Role: "user", ImageURLs: []string{"/api/v1/input-assets/style"}}}
	h.runAs("owner-a", "session-a", "retexture_model", `{"source_task_id":"model-1","prompt":"mossy"}`, history)
	if _, hasStyle := h.frozenInput(0)["style_asset"]; hasStyle {
		t.Fatalf("an unrequested image became a second retexture input: %v", h.frozenInput(0))
	}
}

func TestProcessingRejectsSourcesOfAnotherOwnerOrSession(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"other-owner", "other-session", "does-not-exist"} {
		t.Run(source, func(t *testing.T) {
			h := newProcessingHarness(t, "auto", meshyCatalogTasks)
			result, _ := h.run("retexture_model", `{"source_task_id":"`+source+`","prompt":"x"}`)
			h.expectRejected(result, "list_session_models")
			if strings.Contains(result.AgentContent, "owner-b") || strings.Contains(result.AgentContent, "session-z") {
				t.Fatalf("rejection exposed another scope: %s", result.AgentContent)
			}
		})
	}
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ := h.runAs("owner-b", "session-a", "retexture_model", `{"source_task_id":"model-1","prompt":"x"}`, nil)
	h.expectRejected(result, "list_session_models")
}

func TestProcessingRejectsIncompatibleProvider(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	// Format conversion and animation continue the Provider's own job. Meshy
	// Convert takes a Meshy result (#330), but not an animation task, and
	// this one's saved file is over its 70 MiB limit.
	animated := modelTask("anim-1", "owner-a", "session-a", h.meshy, "animation", "glb")
	animated.Assets[0].Size = 71 << 20
	h.gateway.tasks[animated.ID] = animated
	result, _ := h.run("convert_model_format", `{"source_task_id":"anim-1","format":"FBX"}`)
	h.expectRejected(result, "No available service can convert this model to FBX")
	result, _ = h.run("process_model", `{"step":"animation","source_task_id":"tripo-1","action_id":3}`)
	// #326: each service's reason, as the 加工 panel words it.
	h.expectRejected(result, "only takes Tripo3D rigging results")
}

func TestRetextureAcceptsAForeignModelOnlyThroughItsSavedFile(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ := h.run("retexture_model", `{"source_task_id":"tripo-1","prompt":"rusty"}`)
	if result.NoSubmission || h.gateway.submitCount != 1 {
		t.Fatalf("foreign model rejected although the offering takes a saved model file: %+v", result)
	}
	input := h.frozenInput(0)
	if input["source_asset"] != "tripo-1-glb" {
		t.Fatalf("source must be the platform asset, never an upstream reference: %v", input)
	}
	if _, viaTask := input["source_task"]; viaTask {
		t.Fatalf("a foreign task must not be passed as a source task: %v", input)
	}
}

func TestAnimationNeedsARiggingSource(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "budget", meshyCatalogTasks)
	result, _ := h.run("process_model", `{"step":"animation","source_task_id":"model-1","action_id":3}`)
	// #326: each service's reason, and that rigging can run on this model first
	// (the 加工 panel brings that step in).
	h.expectRejected(result, "only takes Meshy AI rigging results")
	h.expectRejected(result, "rigging can run on model-1 first")

	// The rigging task itself is a valid animation source and, being neither
	// text/image-to-3D nor retexture, is approved by policy in budget mode.
	result, _ = h.run("process_model", `{"step":"animation","source_task_id":"rig-1","action_id":3}`)
	if result.Suspend || h.gateway.submitCount != 1 {
		t.Fatalf("animation on a rigging task did not run: %+v submits=%d", result, h.gateway.submitCount)
	}
	input := h.frozenInput(0)
	if h.gateway.frozen[0].Capability != "animation" || input["source_task"] != "rig-1" || input["action_id"] != float64(3) {
		t.Fatalf("frozen animation = %+v %v", h.gateway.frozen[0], input)
	}
	content := h.content(result)
	// One animation is 3 Meshy credits, priced natively since #626 (2026-12-02 batch).
	quote, _ := content["native_quote"].(map[string]any)
	if content["approval"] != "policy" || content["estimated_credits"] != nil || quote["unit"] != "meshy.credit" || quote["total_amount"] != "3" {
		t.Fatalf("animation result = %v", content)
	}
}

func TestRiggingAndRemeshAreAutoApprovedInBudgetMode(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "budget", meshyCatalogTasks)
	result, _ := h.run("process_model", `{"step":"rigging","source_task_id":"model-1","height_meters":1.8}`)
	if result.Suspend || h.gateway.submitCount != 1 || h.gateway.frozen[0].Capability != "rigging" {
		t.Fatalf("rigging: %+v submits=%d", result, h.gateway.submitCount)
	}
	// Rigging is 5 Meshy credits, priced natively since #626 (2026-12-02 batch).
	if quote, _ := h.content(result)["native_quote"].(map[string]any); h.content(result)["estimated_credits"] != nil || quote["unit"] != "meshy.credit" || quote["total_amount"] != "5" {
		t.Fatalf("rigging credits = %v", h.content(result))
	}
	h.run("process_model", `{"step":"remesh","source_task_id":"model-1","topology":"triangle","target_polycount":20000}`)
	if h.gateway.submitCount != 2 || h.frozenInput(1)["topology"] != "triangle" {
		t.Fatalf("remesh was not submitted with its options: submits=%d", h.gateway.submitCount)
	}
}

func TestFormatConversionWithoutExtraCreditsIsAutoApprovedInBudgetMode(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "budget", meshyCatalogTasks)
	result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"FBX"}`)
	if result.Suspend || h.gateway.submitCount != 1 {
		t.Fatalf("plain conversion: %+v", result)
	}
	content := h.content(result)
	if content["estimated_credits"] != float64(5) || content["approval"] != "policy" {
		t.Fatalf("plain conversion result = %v", content)
	}
	if _, extra := content["extra_credits"]; extra {
		t.Fatalf("a step without extra credits must not report any: %v", content)
	}
}

// A step that spends extra credits is the person's to approve in manual mode,
// even on a capability that is otherwise automatic: it ends at an approval card
// (nothing is submitted), the frozen input records the exact extra credits the
// card shows, and the model never supplied the consent flag. Format conversion
// has no extra-credit option left since #432, so the route that still spends
// them is a Tripo processing step: its extra export formats are fixed in the
// Offering, so the kernel freezes them into the input and they cost extra.
func TestProcessingExtraCreditsNeedAnApprovalCardInManualMode(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "manual", tripoProcessingTasks)
	h.gateway.normalize = true // the kernel freezes the fixed export formats
	result, observed := h.run("process_model",
		`{"step":"rigging","source_task_id":"tripo-1","offering_id":"tripo/processing/rigging"}`)
	if result.Suspend || !result.NoSubmission || awaitedMessage(result.AgentContent) != h.app.Chat.Agent.ConsentWaitingContent ||
		h.gateway.submitCount != 0 || len(observed) != 0 {
		t.Fatalf("manual extra-credit step must wait on a card without submitting: %+v submits=%d", result, h.gateway.submitCount)
	}
	if h.frozenInput(0)["authorize_extra_credits"] != true {
		t.Fatalf("the frozen input must carry the consent the approval decides: %v", h.frozenInput(0))
	}
	prepared, err := h.gateway.repo.GetPreparedInput(context.Background(), "owner-a", "prepared-1")
	// #626: Tripo rigging is priced in Tripo credits, so the extra part is frozen in the native quote
	// (25 base + 2 exports x 10), not in the legacy integer credits.
	if err != nil || prepared.NativeQuote == nil || prepared.NativeQuote.ExtraAmount != "20" || prepared.NativeQuote.TotalAmount != "45" {
		t.Fatalf("frozen native quote = %+v, %v", prepared.NativeQuote, err)
	}
	op, err := h.gateway.repo.LoadAgentOperation(context.Background(), "owner-a", "session-a", "turn-a", "call-1")
	if err != nil || !op.Detached {
		t.Fatalf("operation = %+v, %v", op, err)
	}
	grant, err := h.gateway.repo.GetExecutionGrant(context.Background(), "owner-a", op.GrantRequestID)
	if err != nil || grant.Status != executiongrant.Pending || grant.PreparedInputID != string(prepared.ID) {
		t.Fatalf("grant = %+v, %v", grant, err)
	}
}

func TestProcessingExtraCreditsAreApprovedByAutoMode(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", tripoProcessingTasks)
	h.gateway.normalize = true
	result, _ := h.run("process_model",
		`{"step":"rigging","source_task_id":"tripo-1","offering_id":"tripo/processing/rigging"}`)
	content := h.content(result)
	if result.Suspend || h.gateway.submitCount != 1 || content["approval"] != "policy" {
		t.Fatalf("auto mode must approve the extra credits itself: %+v submits=%d", result, h.gateway.submitCount)
	}
	quote, _ := content["native_quote"].(map[string]any)
	if quote["total_amount"] != "45" || quote["extra_amount"] != "20" {
		t.Fatalf("the result must show the extra part of the native quote: %v", content)
	}
	if h.frozenInput(0)["authorize_extra_credits"] != true {
		t.Fatalf("policy-approved extra credits must be marked: %v", h.frozenInput(0))
	}
}

// #432: the retired texture_format is not a declared argument any more, so a
// call that still passes it is refused instead of being dropped or billed as an
// extra-credit option.
func TestFormatConversionRefusesTheRetiredTextureFormatArgument(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"FBX","texture_format":"PNG"}`)
	h.expectRejected(result, "texture_format")
}

func TestExtraCreditConsentCannotComeFromToolArguments(t *testing.T) {
	t.Parallel()
	// The model passes the consent flag directly: it is not a declared argument.
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ := h.run("convert_model_format", `{"source_task_id":"tripo-1","format":"FBX","authorize_extra_credits":true}`)
	h.expectRejected(result, "authorize_extra_credits")

	// A Schema that maps a tool argument onto the consent parameter is refused
	// at runtime as well, so only the approval policy can set the flag.
	h = newProcessingHarness(t, "auto", meshyCatalogTasks)
	for index := range h.app.Chat.Tools {
		if h.app.Chat.Tools[index].Name == "convert_model_format" {
			h.app.Chat.Tools[index].Processing.ParameterArguments["format"] = "authorize_extra_credits"
		}
	}
	result, _ = h.run("convert_model_format", `{"source_task_id":"tripo-1","format":true}`)
	h.expectRejected(result, "format")
}

func TestListSessionModelsSkipsUnfinishedTasksWhateverTheStoreReturns(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", func(h *processingHarness) []generation.Task {
		running := modelTask("running-1", "owner-a", "session-a", h.meshy, "text-to-3d", "glb")
		running.State = generation.TaskMaterializing
		return append(meshyCatalogTasks(h), running)
	})
	// The fake store ignores the States filter below, like a lister that
	// does not implement it would.
	h.gateway.listAll = true
	raw, err := h.executor.ListSessionModels(context.Background(), "owner-a", "session-a")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "running-1") {
		t.Fatalf("an unfinished task was offered as a processing source: %s", raw)
	}
	result, _ := h.run("retexture_model", `{"source_asset_id":"running-1-glb","prompt":"x"}`)
	h.expectRejected(result, "list_session_models")
}

func TestProcessingRejectsUnknownStepAndArguments(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ := h.run("process_model", `{"step":"explode","source_task_id":"model-1"}`)
	h.expectRejected(result, "explode")
	result, _ = h.run("process_model", `{"step":"rigging","source_task_id":"model-1","source_url":"https://example.invalid/m.glb"}`)
	h.expectRejected(result, "source_url")
	// action_id exists for animation only; a rigging step must not drop it silently.
	result, _ = h.run("process_model", `{"step":"rigging","source_task_id":"model-1","action_id":3}`)
	h.expectRejected(result, "action_id")
	result, _ = h.run("retexture_model", `{}`)
	h.expectRejected(result, "source_task_id")
}

func TestProcessingReportsKernelInputRuleRefusalsWithoutSubmitting(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	h.gateway.prepareErr = &generation.Error{Code: generation.ErrInvalidInput, Operation: "prepare", Detail: "exactly one of prompt or style_asset"}
	result, _ := h.run("retexture_model", `{"source_task_id":"model-1"}`)
	if !result.NoSubmission || h.gateway.submitCount != 0 {
		t.Fatalf("refused input was submitted: %+v", result)
	}
	message := h.content(result)["error"].(string)
	if strings.Contains(message, "exactly one of prompt or style_asset") {
		t.Fatalf("kernel diagnostic leaked: %q", message)
	}
	if message != h.app.Chat.Presentation.Messages.InvalidParameters {
		t.Fatalf("public fallback = %q", message)
	}
}

func TestListSessionModelsIsScopedAndHidesUpstreamData(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	raw, err := h.executor.ListSessionModels(context.Background(), "owner-a", "session-a")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, forbidden := range []string{"UPSTREAM-SECRET", "other-owner", "other-session", "key/", "storage"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("listing leaked %q: %s", forbidden, text)
		}
	}
	var listing struct {
		Models []struct {
			TaskID     string   `json:"task_id"`
			Capability string   `json:"capability"`
			Provider   string   `json:"provider"`
			Model      string   `json:"model"`
			CreatedAt  string   `json:"created_at"`
			Formats    []string `json:"formats"`
			NextSteps  []struct {
				Tool string `json:"tool"`
				Step string `json:"step"`
			} `json:"next_steps"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &listing); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, model := range listing.Models {
		seen[model.TaskID] = true
		if model.CreatedAt == "" || model.Provider == "" || model.Model == "" || len(model.Formats) == 0 {
			t.Fatalf("incomplete model entry: %+v", model)
		}
	}
	if len(listing.Models) != 3 || !seen["model-1"] || !seen["rig-1"] || !seen["tripo-1"] {
		t.Fatalf("listed models = %+v", listing.Models)
	}
	steps := map[string][]string{}
	for _, model := range listing.Models {
		for _, step := range model.NextSteps {
			steps[model.TaskID] = append(steps[model.TaskID], step.Tool+":"+step.Step)
		}
	}
	has := func(task, step string) bool {
		for _, candidate := range steps[task] {
			if candidate == step {
				return true
			}
		}
		return false
	}
	if !has("model-1", "retexture_model:") || has("model-1", "process_model:animation") || !has("rig-1", "process_model:animation") ||
		!has("tripo-1", "convert_model_format:") || !has("model-1", "convert_model_format:") {
		t.Fatalf("next steps = %v", steps)
	}
	empty, err := h.executor.ListSessionModels(context.Background(), "owner-b", "session-empty")
	if err != nil || strings.Contains(string(empty), "model-1") {
		t.Fatalf("another scope sees models: %s %v", empty, err)
	}
}

func TestProcessingReplayedCallReusesFrozenInputAndIdempotencyKey(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	h.run("process_model", `{"step":"rigging","source_task_id":"model-1"}`)
	h.calls = 0 // the same tool call is delivered again, e.g. after a restart
	h.run("process_model", `{"step":"rigging","source_task_id":"model-1"}`)
	if len(h.gateway.frozen) != 1 {
		t.Fatalf("a replayed call froze its input again: %d", len(h.gateway.frozen))
	}
	for _, submission := range h.gateway.submitted {
		if submission.IdempotencyKey != "chat:session-a:call-1" || submission.PreparedInputID != h.gateway.submitted[0].PreparedInputID {
			t.Fatalf("replay is not idempotent: %+v", h.gateway.submitted)
		}
	}
}

func modelHistory() []chat.Message {
	return []chat.Message{{Role: "assistant", ImageURLs: []string{"/thumb"}, Attachments: []chat.Attachment{
		{Handle: "@model3", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "model-1", ImageSlot: 1}}}}
}

func TestProcessingAcceptsAModelHandleForTheSourceTask(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ := h.runAs("owner-a", "session-a", "retexture_model",
		`{"source_task_id":"@model3","prompt":"mossy stone"}`, modelHistory())
	if result.NoSubmission || h.gateway.submitCount != 1 {
		t.Fatalf("model handle rejected: %+v", result)
	}
	if h.frozenInput(0)["source_task"] != "model-1" {
		t.Fatalf("frozen input = %v", h.frozenInput(0))
	}
}

func TestProcessingModelHandleStillFailsForAnotherOwnerOrSession(t *testing.T) {
	t.Parallel()
	// The handle only names a Task; the Task is still checked against the
	// owner and the session like one named by its ID.
	for _, who := range [][2]string{{"owner-b", "session-a"}, {"owner-a", "session-z"}} {
		h := newProcessingHarness(t, "auto", meshyCatalogTasks)
		result, _ := h.runAs(who[0], who[1], "retexture_model", `{"source_task_id":"@model3","prompt":"x"}`, modelHistory())
		h.expectRejected(result, "list_session_models")
	}
}

func TestProcessingRefusesUnknownOrImageHandles(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ := h.runAs("owner-a", "session-a", "retexture_model", `{"source_task_id":"@model9","prompt":"x"}`, modelHistory())
	h.expectRejected(result, "@model9")
	history := append(modelHistory(), chat.Message{Attachments: []chat.Attachment{{Handle: "@img1", Kind: chat.AttachmentKindImage}}})
	h = newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ = h.runAs("owner-a", "session-a", "retexture_model", `{"source_task_id":"@img1","prompt":"x"}`, history)
	h.expectRejected(result, "@img1")
}

func TestProcessingDefaultsToTheSelectedModel(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	options := chat.TurnOptions{Selection: []chat.Attachment{
		{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "model-1"}}}
	result, _ := h.runWith("owner-a", "session-a", "retexture_model", `{"prompt":"mossy stone"}`, nil, options)
	if result.NoSubmission || h.frozenInput(0)["source_task"] != "model-1" {
		t.Fatalf("selected model not used: %+v", result)
	}
	// The alias names it as well, and a selected model of another session is
	// rejected exactly like a typed task ID.
	h = newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ = h.runWith("owner-a", "session-a", "retexture_model", `{"source_task_id":"@selected","prompt":"x"}`, nil, options)
	if result.NoSubmission || h.frozenInput(0)["source_task"] != "model-1" {
		t.Fatalf("alias not used: %+v", result)
	}
	h = newProcessingHarness(t, "auto", meshyCatalogTasks)
	result, _ = h.runWith("owner-a", "session-z", "retexture_model", `{"prompt":"x"}`, nil, options)
	h.expectRejected(result, "list_session_models")
}

// #249: retexture_model must use the Catalog's over_limit policy, not its own
// silent cut. The shipped Catalog refuses an 801-character prompt against
// Meshy Retexture's 800-character input: nothing may be frozen, submitted or
// charged, and no Task may exist after the call.
func TestRetexturePromptOverLimitRefusesBeforePaidSubmission(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	prompt := strings.Repeat("x", 801)
	arguments, err := json.Marshal(map[string]any{"source_task_id": "model-1", "prompt": prompt})
	if err != nil {
		t.Fatal(err)
	}
	result, observed := h.run("retexture_model", string(arguments))
	if !result.NoSubmission || result.Suspend || result.TaskID != "" ||
		h.gateway.submitCount != 0 || len(h.gateway.submitted) != 0 ||
		len(h.gateway.frozen) != 0 || len(observed) != 0 {
		t.Fatalf("over-limit prompt reached the paid path: %+v submits=%d frozen=%d observed=%d",
			result, h.gateway.submitCount, len(h.gateway.frozen), len(observed))
	}
	content := h.content(result)
	message, _ := content["error"].(string)
	if content["success"] != false ||
		!strings.Contains(message, "上限 800 个字符") ||
		!strings.Contains(message, "没有提交，也没有扣费") {
		t.Fatalf("refusal = %v", content)
	}
}

// #249: a Catalog that declares over_limit=truncate still submits, but the
// cut is reported: the frozen prompt is the 800-rune prefix and prompt_note
// names the length-limit layer and the one dropped rune.
func TestRetexturePromptOverLimitTruncatesAndReportsTheCut(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	h.gateway.normalize = true // the kernel applies the default 8K texture the native quote prices
	h.usePromptOverLimit("truncate")
	prompt := strings.Repeat("x", 801)
	arguments, err := json.Marshal(map[string]any{"source_task_id": "model-1", "prompt": prompt})
	if err != nil {
		t.Fatal(err)
	}
	result, observed := h.run("retexture_model", string(arguments))
	if result.NoSubmission || h.gateway.submitCount != 1 || len(observed) == 0 || observed[0].NativeQuote == nil ||
		observed[0].NativeQuote.TotalAmount != "15" {
		t.Fatalf("truncated prompt was not submitted: %+v submits=%d observed=%d",
			result, h.gateway.submitCount, len(observed))
	}
	cut := strings.Repeat("x", 800)
	if frozen := h.frozenInput(0)["prompt"]; frozen != cut {
		t.Fatalf("frozen prompt = %q (%d runes), want the 800-rune cut", frozen, len([]rune(frozen.(string))))
	}
	content := h.content(result)
	// The default 8K texture: 10 base plus the 5 surcharge (#1025).
	if quote, _ := content["native_quote"].(map[string]any); content["success"] != true || quote["total_amount"] != "15" {
		t.Fatalf("result = %v", content)
	}
	if content["final_prompt"] != cut {
		t.Fatalf("final_prompt = %q, want the frozen prompt", content["final_prompt"])
	}
	note, _ := content["prompt_note"].(map[string]any)
	if note["truncated_characters"] != float64(1) || note["maximum_length"] != float64(800) {
		t.Fatalf("prompt_note = %#v", note)
	}
	rendered, _ := json.Marshal(note)
	if !strings.Contains(string(rendered), "长度上限") ||
		!strings.Contains(string(rendered), "截掉末尾 1 个字符") {
		t.Fatalf("prompt_note does not report the cut: %s", rendered)
	}
}

// #249: a restarted turn that observes the already accepted retexture task
// must report the same final prompt and cut note as the first submission, even
// though it rebuilds them from the frozen PreparedInput.
func TestRetexturePromptTruncationIsReportedTheSameOnResume(t *testing.T) {
	t.Parallel()
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	h.usePromptOverLimit("truncate")
	prompt := strings.Repeat("x", 801)
	arguments, err := json.Marshal(map[string]any{"source_task_id": "model-1", "prompt": prompt})
	if err != nil {
		t.Fatal(err)
	}
	first := h.runCall("call-resume", "retexture_model", string(arguments))
	if first.NoSubmission || h.gateway.submitCount != 1 {
		t.Fatalf("first submission: %+v submits=%d", first, h.gateway.submitCount)
	}
	second := h.runCall("call-resume", "retexture_model", string(arguments))
	// The fake kernel replays the same frozen submission instead of binding
	// the grant, so the second call submits the same PreparedInput again: it
	// must not freeze a new one.
	if second.NoSubmission || h.gateway.preparedCount != 1 {
		t.Fatalf("resume prepared a new input: %+v prepared=%d", second, h.gateway.preparedCount)
	}
	var firstContent, secondContent map[string]any
	if err := json.Unmarshal([]byte(first.AgentContent), &firstContent); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(second.AgentContent), &secondContent); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(firstContent["final_prompt"], secondContent["final_prompt"]) {
		t.Fatalf("final_prompt changed on resume: %q != %q",
			firstContent["final_prompt"], secondContent["final_prompt"])
	}
	if !reflect.DeepEqual(firstContent["prompt_note"], secondContent["prompt_note"]) {
		t.Fatalf("prompt_note changed on resume:\n%#v\n%#v",
			firstContent["prompt_note"], secondContent["prompt_note"])
	}
	rendered, _ := json.Marshal(secondContent["prompt_note"])
	if !strings.Contains(string(rendered), "长度上限") {
		t.Fatalf("resume lost the cut layer: %s", rendered)
	}
}
