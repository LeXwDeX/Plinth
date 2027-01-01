package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/accesskeys"
	"github.com/LeXwDeX/Plinth/internal/adapters/mcphttp"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/mcppublic"
	"github.com/LeXwDeX/Plinth/internal/routing"
	"github.com/LeXwDeX/Plinth/internal/schema/toolschema"
)

// The tools of the external MCP service (#332). Which of them are served, how
// they are described, which arguments they take and which scope they need is
// the Product Schema's (application.mcp_public.tools); this file is what the
// declared names run. Every tool here only reads: it counts no step, charges
// nothing and creates no Task. A read goes through the same kernel, projection
// and asset modules the web API uses, so a Task is shown the way the web API
// shows it, and a Task of another owner is not found.

type mcpTool struct {
	declared catalog.MCPPublicTool
	input    *toolschema.Schema
	output   json.RawMessage
	run      func(*mcpCall) (mcpOutcome, error)
}

// mcpCall is one tool call as the tool sees it: the person is the key's owner,
// the arguments were checked against the declared schema.
type mcpCall struct {
	ctx       context.Context
	locale    string
	owner     generation.OwnerID
	arguments map[string]any
	// base is "scheme://host" of the request; empty when the request had no
	// Host, which leaves the download URLs relative.
	base string
	// tool is the declaration of the tool being called; keyID the access key
	// that called and ownerName the person's name (the claims').
	tool      *mcpTool
	keyID     string
	ownerName string
}

// mcpProblem is a business failure: a tool result with isError, written for
// the calling Agent. RetryAfterSeconds is set when waiting is the remedy.
type mcpProblem struct {
	Code, Message     string
	RetryAfterSeconds *int
}

// mcpOutcome is what a tool produced. Subject says what the status block
// should be about.
type mcpOutcome struct {
	data    map[string]any
	problem *mcpProblem
	subject mcppublic.Subject
	// task, when set, makes the call a Task an extension-aware client polls
	// (#332 stage 2). The ordinary result is still built, for a client that
	// did not declare the extension.
	task *mcphttp.PublicTask
}

type mcpRuntime struct {
	server        *Server
	service       catalog.MCPPublicSchema
	tools         map[string]*mcpTool
	order         []string
	downloadRoute routing.Two
	signedRoute   routing.One
	signedTTL     time.Duration
}

func (s *Server) newMCPRuntime(service catalog.MCPPublicSchema, route routing.Two, signedRoute routing.One) (*mcpRuntime, error) {
	ttl := time.Duration(service.SignedDownloadTTLSeconds) * time.Second
	handlers := map[string]func(*mcpCall) (mcpOutcome, error){
		catalog.MCPToolListServices: s.mcpListServices,
		catalog.MCPToolGetStatus:    s.mcpGetStatus,
		catalog.MCPToolGetTask:      s.mcpGetTask,
		catalog.MCPToolListTasks:    s.mcpListTasks,
		catalog.MCPToolGetTaskAssets: func(call *mcpCall) (mcpOutcome, error) {
			return s.mcpGetTaskAssets(call, route, signedRoute, ttl)
		},
		catalog.MCPToolInspectModel:     s.mcpInspectModel,
		catalog.MCPToolInspectImage:     s.mcpInspectImage,
		catalog.MCPToolUploadImage:      s.mcpUploadImage,
		catalog.MCPToolGenerateImage:    s.mcpStartTask,
		catalog.MCPToolRemoveBackground: s.mcpStartTask,
		catalog.MCPToolCreateModel:      s.mcpStartTask,
		catalog.MCPToolProcessModel:     s.mcpStartTask,
		catalog.MCPToolCallService:      s.mcpStartTask,
	}
	runtime := &mcpRuntime{server: s, service: service, tools: map[string]*mcpTool{}, downloadRoute: route, signedRoute: signedRoute, signedTTL: ttl}
	for _, declared := range service.Tools {
		run, implemented := handlers[declared.Name]
		if !implemented {
			return nil, fmt.Errorf("httpapi: mcp_public 声明了未实现的工具 %q", declared.Name)
		}
		if declared.Scope == "generate" && (s.mcpAssets == nil || s.executionGrants == nil || s.inputAssets == nil || s.chat == nil) {
			return nil, fmt.Errorf("httpapi: mcp_public 声明了发起生成的工具 %q，但没有装配资产映射、授权服务、输入资产或会话服务", declared.Name)
		}
		// inspect_model is read-only, but it reads the Task session's
		// production brief: without the chat service there is nothing to read.
		if declared.Name == catalog.MCPToolInspectModel && s.modelInspector == nil {
			return nil, fmt.Errorf("httpapi: mcp_public 声明了 inspect_model，但没有装配模型检查器")
		}
		if declared.Name == catalog.MCPToolInspectModel && s.chat == nil {
			return nil, fmt.Errorf("httpapi: mcp_public 声明了 inspect_model，但没有装配会话服务（读取制作简报）")
		}
		// inspect_image reads the picture bytes and the Task session's brief, so
		// it needs both the inspection core and the chat service.
		if declared.Name == catalog.MCPToolInspectImage && s.imageInspector == nil {
			return nil, fmt.Errorf("httpapi: mcp_public 声明了 inspect_image，但没有装配图片检查器")
		}
		if declared.Name == catalog.MCPToolInspectImage && s.chat == nil {
			return nil, fmt.Errorf("httpapi: mcp_public 声明了 inspect_image，但没有装配会话服务（读取制作简报）")
		}
		input, _, err := service.ParsedInputSchema(declared.Name)
		if err != nil {
			return nil, fmt.Errorf("httpapi: mcp_public 工具 %s 的参数 Schema: %w", declared.Name, err)
		}
		output, _, err := service.ToolOutputSchema(declared.Name)
		if err != nil {
			return nil, fmt.Errorf("httpapi: mcp_public 工具 %s 的输出 Schema: %w", declared.Name, err)
		}
		runtime.tools[declared.Name] = &mcpTool{declared: declared, input: input, output: output, run: run}
		runtime.order = append(runtime.order, declared.Name)
	}
	return runtime, nil
}

// ListTools lists the tools the key's scopes allow.
func (r *mcpRuntime) ListTools(ctx context.Context) ([]mcphttp.PublicTool, error) {
	principal, ok := mcpPrincipalFrom(ctx)
	if !ok {
		return nil, errors.New("mcp: request has no authenticated key")
	}
	locale := catalog.LocaleFrom(ctx)
	listed := make([]mcphttp.PublicTool, 0, len(r.order))
	for _, name := range r.order {
		tool := r.tools[name]
		if !principal.Credential().HasScope(tool.declared.Scope) {
			continue
		}
		listed = append(listed, mcphttp.PublicTool{
			Name:         tool.declared.Name,
			Description:  r.server.localizedText(locale, tool.declared.Description),
			InputSchema:  tool.declared.InputSchema,
			OutputSchema: tool.output,
		})
	}
	return listed, nil
}

// CallTool runs one tool. A refusal of the arguments or a Task that is not the
// caller's is a result with isError; only a failure the caller cannot act on
// is an error.
func (r *mcpRuntime) CallTool(ctx context.Context, name string, arguments json.RawMessage) (mcphttp.PublicResult, error) {
	tool, found := r.tools[name]
	if !found {
		return mcphttp.PublicResult{}, mcphttp.ErrUnknownTool
	}
	principal, ok := mcpPrincipalFrom(ctx)
	if !ok {
		return mcphttp.PublicResult{}, errors.New("mcp: request has no authenticated key")
	}
	if !principal.Credential().HasScope(tool.declared.Scope) {
		return mcphttp.PublicResult{}, &mcphttp.ScopeError{Scope: tool.declared.Scope}
	}
	locale := catalog.LocaleFrom(ctx)
	base, _ := ctx.Value(mcpBaseKey{}).(string)
	call := &mcpCall{
		ctx: ctx, locale: locale, owner: generation.OwnerID(principal.ID()), base: base,
		tool: tool, keyID: principal.Credential().KeyID, ownerName: principal.Claims.Name,
	}
	var outcome mcpOutcome
	if err := tool.input.Validate(arguments); err != nil {
		outcome = r.server.mcpInvalidArguments(locale, err.Error())
	} else {
		if err := json.Unmarshal(arguments, &call.arguments); err != nil {
			return mcphttp.PublicResult{}, fmt.Errorf("decode validated arguments: %w", err)
		}
		var err error
		if outcome, err = tool.run(call); err != nil {
			return mcphttp.PublicResult{}, err
		}
	}
	subject := outcome.subject
	subject.OwnerID = principal.ID()
	return r.finish(ctx, locale, subject, outcome, !tool.declared.OmitStatusBlock)
}

// finish builds the ordinary tool result of an outcome: the status block, the
// business error and the text blocks. The completed result of a Task is the
// same shape (tasks/get carries it). A tool that declares omit_status_block
// answers without the block and its summary line (withStatus false).
func (r *mcpRuntime) finish(ctx context.Context, locale string, subject mcppublic.Subject, outcome mcpOutcome, withStatus bool) (mcphttp.PublicResult, error) {
	structured := make(map[string]any, len(outcome.data)+2)
	for key, value := range outcome.data {
		structured[key] = value
	}
	if outcome.problem != nil {
		failure := map[string]any{"code": outcome.problem.Code, "message": outcome.problem.Message}
		if outcome.problem.RetryAfterSeconds != nil {
			failure["retry_after_seconds"] = *outcome.problem.RetryAfterSeconds
		}
		structured["error"] = failure
	}
	var summary []string
	if withStatus {
		block := r.server.mcpStatus.Build(ctx, locale, subject)
		structured[r.server.mcpStatus.Key()] = block
		summary = []string{r.server.mcpStatus.Summary(locale, block)}
	}
	encoded, err := json.Marshal(structured)
	if err != nil {
		return mcphttp.PublicResult{}, fmt.Errorf("encode tool result: %w", err)
	}
	text := string(encoded)
	if outcome.problem != nil {
		text = outcome.problem.Message
	}
	return mcphttp.PublicResult{
		Structured: encoded,
		Text:       append([]string{text}, summary...),
		IsError:    outcome.problem != nil,
		Task:       outcome.task,
	}, nil
}

// ---- the Tasks extension (#332 stage 2) -------------------------------------

// mcpTaskStatus maps a generation Task state to the extension's status
// vocabulary. Any state that is not terminal is working; the extension has no
// input_required because the service never asks the caller for input.
func mcpTaskStatus(task generation.Task) string {
	switch string(task.State) {
	case string(generation.TaskSucceeded):
		return mcphttp.TaskStatusCompleted
	case string(generation.TaskFailed), "EXPIRED":
		return mcphttp.TaskStatusFailed
	case string(generation.TaskCanceled):
		return mcphttp.TaskStatusCancelled
	}
	return mcphttp.TaskStatusWorking
}

// taskReference is the Task object CreateTaskResult and tasks/get carry. The
// status message is the Schema's state label; the polling interval is only
// suggested while the Task is not terminal.
func (r *mcpRuntime) taskReference(task generation.Task, view mcpTaskView) mcphttp.PublicTask {
	return mcpTaskReference(&r.service, task, view)
}

// mcpTaskReference builds the Task object from the declared service, so a tool
// that starts a Task and tasks/get describe it the same way.
func mcpTaskReference(service *catalog.MCPPublicSchema, task generation.Task, view mcpTaskView) mcphttp.PublicTask {
	status := mcpTaskStatus(task)
	ttl := int64(service.Tasks.ResultTTLSeconds) * 1000
	reference := mcphttp.PublicTask{
		TaskID: view.ID, Status: status, StatusMessage: view.StateLabel,
		CreatedAt: view.CreatedAt, LastUpdatedAt: view.UpdatedAt, TTLMs: &ttl,
	}
	if status == mcphttp.TaskStatusWorking {
		poll := int64(service.PollIntervalSeconds) * 1000
		reference.PollIntervalMs = &poll
	}
	return reference
}

// GetTask serves tasks/get: one of the caller's Tasks, the way get_task shows
// it. A completed Task carries the tool result of get_task (the task view, the
// status block and the platform's self-check); a failed Task carries the
// platform's failure attribution. Another owner's Task is not found.
func (r *mcpRuntime) GetTask(ctx context.Context, taskID string) (mcphttp.PublicTaskResult, error) {
	principal, ok := mcpPrincipalFrom(ctx)
	if !ok {
		return mcphttp.PublicTaskResult{}, errors.New("mcp: request has no authenticated key")
	}
	if !principal.Credential().HasScope(accesskeys.ScopeRead) {
		return mcphttp.PublicTaskResult{}, &mcphttp.ScopeError{Scope: accesskeys.ScopeRead}
	}
	locale := catalog.LocaleFrom(ctx)
	call := &mcpCall{ctx: ctx, locale: locale, owner: generation.OwnerID(principal.ID()), arguments: map[string]any{"task_id": taskID}}
	task, missing, err := r.server.mcpOwnedTask(call, taskID)
	if err != nil {
		return mcphttp.PublicTaskResult{}, err
	}
	if missing != nil {
		return mcphttp.PublicTaskResult{}, &mcphttp.TaskError{Code: mcphttp.TaskNotFound, Message: missing.problem.Message}
	}
	view, attribution := r.server.mcpTaskView(locale, task)
	answer := mcphttp.PublicTaskResult{PublicTask: r.taskReference(task, view)}
	switch answer.Status {
	case mcphttp.TaskStatusCompleted:
		outcome, err := r.server.mcpGetTask(call)
		if err != nil {
			return mcphttp.PublicTaskResult{}, err
		}
		subject := outcome.subject
		subject.OwnerID = principal.ID()
		result, err := r.finish(ctx, locale, subject, outcome, true)
		if err != nil {
			return mcphttp.PublicTaskResult{}, err
		}
		completed, err := result.CallToolResult()
		if err != nil {
			return mcphttp.PublicTaskResult{}, err
		}
		encoded, err := json.Marshal(completed)
		if err != nil {
			return mcphttp.PublicTaskResult{}, fmt.Errorf("encode completed task result: %w", err)
		}
		answer.Result = encoded
	case mcphttp.TaskStatusFailed:
		subject := mcppublic.Subject{OwnerID: principal.ID(), Failure: attribution}
		data := map[string]any{"task": view, "status": r.server.mcpStatus.Build(ctx, locale, subject)}
		failure := &mcphttp.PublicTaskFailure{Code: -32000, Message: view.StateLabel, Data: data}
		if view.Failure != nil {
			failure.Message = view.Failure.Advice
			if view.Failure.upstream {
				failure.Message = view.Failure.Detail
			}
			data["failure"] = view.Failure
		}
		answer.Error = failure
	}
	return answer, nil
}

// CancelTask serves tasks/cancel through the generation kernel's own Cancel.
// Cancelling changes work that may cost money, so it needs the generate scope
// (which includes read). A Task that already reached a terminal status is
// acknowledged with alreadyTerminal and is not changed.
func (r *mcpRuntime) CancelTask(ctx context.Context, taskID string) (mcphttp.PublicTaskCancel, error) {
	principal, ok := mcpPrincipalFrom(ctx)
	if !ok {
		return mcphttp.PublicTaskCancel{}, errors.New("mcp: request has no authenticated key")
	}
	if !principal.Credential().HasScope(accesskeys.ScopeGenerate) {
		return mcphttp.PublicTaskCancel{}, &mcphttp.ScopeError{Scope: accesskeys.ScopeGenerate}
	}
	locale := catalog.LocaleFrom(ctx)
	call := &mcpCall{ctx: ctx, locale: locale, owner: generation.OwnerID(principal.ID())}
	before, missing, err := r.server.mcpOwnedTask(call, taskID)
	if err != nil {
		return mcphttp.PublicTaskCancel{}, err
	}
	if missing != nil {
		return mcphttp.PublicTaskCancel{}, &mcphttp.TaskError{Code: mcphttp.TaskNotFound, Message: missing.problem.Message}
	}
	view, _ := r.server.mcpTaskView(locale, before)
	if before.State.Terminal() {
		return r.terminalCancel(locale, before, view), nil
	}
	task, err := r.server.generation.Cancel(ctx, call.owner, generation.TaskID(taskID))
	if generation.IsCode(err, generation.ErrNotFound) {
		return mcphttp.PublicTaskCancel{}, &mcphttp.TaskError{
			Code: mcphttp.TaskNotFound, Message: r.server.mcpText(locale, r.server.application.MCPPublic.Messages.TaskNotFound),
		}
	}
	if err != nil {
		return mcphttp.PublicTaskCancel{}, err
	}
	if task.State != generation.TaskCanceled {
		if task.State.Terminal() {
			// The Task reached another terminal status between the read and the
			// cancellation; the kernel left it as it was.
			view, _ = r.server.mcpTaskView(locale, task)
			return r.terminalCancel(locale, task, view), nil
		}
		view, _ = r.server.mcpTaskView(locale, task)
		return mcphttp.PublicTaskCancel{Status: mcpTaskStatus(task), StatusMessage: view.StateLabel}, nil
	}
	view, _ = r.server.mcpTaskView(locale, task)
	message := view.StateLabel
	if task.Failure != nil && task.Failure.Reason == generation.FailureReasonCanceledByUserMayCharge &&
		r.server.messageIn(locale, generation.FailureReasonCanceledByUserMayCharge) != "" {
		// A client reads nothing else after it canceled: say here that the
		// provider may still charge (#1413). A custom Catalog may lack the text;
		// the detail then falls back to one that can read as an upstream
		// refusal, so the state label stays.
		message = view.Failure.Detail
	}
	return mcphttp.PublicTaskCancel{Status: mcpTaskStatus(task), StatusMessage: message}, nil
}

// terminalCancel answers a cancellation of a Task that already ended: the
// status is explicit and the Schema's wording says nothing changed.
func (r *mcpRuntime) terminalCancel(locale string, task generation.Task, view mcpTaskView) mcphttp.PublicTaskCancel {
	return mcphttp.PublicTaskCancel{
		Status:          mcpTaskStatus(task),
		StatusMessage:   r.server.mcpFill(locale, r.server.application.MCPPublic.Messages.TaskTerminal, "{state}", view.StateLabel),
		AlreadyTerminal: true,
	}
}

// mcpText is a message of the Schema, in the locale.
func (s *Server) mcpText(locale, text string) string { return s.localizedText(locale, text) }

func (s *Server) mcpInvalidArguments(locale, detail string) mcpOutcome {
	message := strings.ReplaceAll(s.mcpText(locale, s.application.MCPPublic.Messages.InvalidArguments), "{detail}", detail)
	return mcpOutcome{problem: &mcpProblem{Code: "invalid_arguments", Message: message}}
}

// mcpInvalidDetail is the {detail} of invalid_arguments: the JSON path the
// refusal names, then the Schema's reason in the request's language (#517).
// replacements fill the reason's placeholders, as strings.NewReplacer pairs.
func (s *Server) mcpInvalidDetail(locale, path, text string, replacements ...string) string {
	return path + ": " + strings.NewReplacer(replacements...).Replace(s.mcpText(locale, text))
}

func (s *Server) mcpTaskNotFound(locale string) mcpOutcome {
	return mcpOutcome{problem: &mcpProblem{Code: "task_not_found", Message: s.mcpText(locale, s.application.MCPPublic.Messages.TaskNotFound)}}
}

func (s *Server) mcpAssetNotFound(locale string) mcpOutcome {
	return mcpOutcome{problem: &mcpProblem{Code: "asset_not_found", Message: s.mcpText(locale, s.application.MCPPublic.Messages.AssetNotFound)}}
}

// mcpStringArgument reads an optional string argument.
func mcpStringArgument(call *mcpCall, name string) string {
	value, _ := call.arguments[name].(string)
	return value
}

// ---- the task views --------------------------------------------------------

type mcpFailureView struct {
	Category             string `json:"category"`
	NextAction           string `json:"next_action"`
	Retryable            bool   `json:"retryable"`
	UserDecisionRequired bool   `json:"user_decision_required"`
	Advice               string `json:"advice"`
	Detail               string `json:"detail"`
	// upstream: Detail is the Schema's upstream HTTP error text, which the
	// failure's message then carries.
	upstream bool
}

type mcpTaskView struct {
	ID               string          `json:"id"`
	AssetID          *string         `json:"asset_id"`
	Capability       string          `json:"capability"`
	OfferingID       string          `json:"offering_id"`
	Provider         string          `json:"provider"`
	Model            string          `json:"model"`
	State            string          `json:"state"`
	StateLabel       string          `json:"state_label"`
	Terminal         bool            `json:"terminal"`
	Outcome          string          `json:"outcome"`
	Progress         *int            `json:"progress"`
	CreatedAt        string          `json:"created_at"`
	UpdatedAt        string          `json:"updated_at"`
	FinishedAt       *string         `json:"finished_at"`
	AssetCount       int             `json:"asset_count"`
	Failure          *mcpFailureView `json:"failure"`
	PollAfterSeconds *int            `json:"poll_after_seconds"`
}

// mcpTaskView projects a Task the way the web API does: the public state and
// its label come from the Schema's task states, the failure is the platform's
// own attribution (generationtool.TaskFailureReport) with the Schema's advice, and no
// internal detail, upstream text or storage key is shown.
func (s *Server) mcpTaskView(locale string, task generation.Task) (mcpTaskView, *mcppublic.Failure) {
	presentation := catalog.TaskStatePresentation{
		InternalState: string(task.State), PublicState: string(task.State), Label: string(task.State), Outcome: "running",
	}
	for _, configured := range s.application.TaskStates {
		if configured.InternalState == string(task.State) {
			presentation = configured
			break
		}
	}
	view := mcpTaskView{
		ID: string(task.ID), Capability: string(task.Capability), OfferingID: string(task.Offering.ID),
		Provider: task.Offering.ProviderID, Model: task.Offering.ModelID,
		State: presentation.PublicState, StateLabel: s.mcpText(locale, presentation.Label),
		Terminal: presentation.Terminal, Outcome: presentation.Outcome,
		CreatedAt: task.CreatedAt.UTC().Format(timeLayout), UpdatedAt: task.UpdatedAt.UTC().Format(timeLayout),
		AssetCount: len(task.Assets),
	}
	if task.SessionID != "" {
		session := task.SessionID
		view.AssetID = &session
	}
	if task.FinishedAt != nil {
		finished := task.FinishedAt.UTC().Format(timeLayout)
		view.FinishedAt = &finished
	}
	switch presentation.Progress.Mode {
	case "reported":
		progress := task.Progress
		view.Progress = &progress
	case "fixed":
		progress := presentation.Progress.FixedValue
		view.Progress = &progress
	}
	if !presentation.Terminal {
		poll := s.application.MCPPublic.PollIntervalSeconds
		view.PollAfterSeconds = &poll
	}
	var attribution *mcppublic.Failure
	if task.Failure != nil {
		// #517: the platform's one attribution, metered override included.
		report, _ := generationtool.TaskFailureReport(s.application.Chat, task)
		advice := s.application.Chat.Processing.Failures.Advice[string(report.Category)]
		if advice == "" {
			advice = s.application.Chat.Processing.Failures.Actions[string(report.Action)]
		}
		if report.Canceled != "" {
			advice = s.application.Chat.Agent.UserCanceledTexts().For(string(report.Canceled)) // #1444
		}
		advice = s.mcpText(locale, advice)
		detail := ""
		upstream := false
		if public := s.publicTaskFailure(locale, task); public != nil {
			detail, upstream = public.Detail, public.upstream
		}
		view.Failure = &mcpFailureView{
			Category: string(report.Category), NextAction: string(report.Action), Retryable: report.Retryable,
			UserDecisionRequired: report.UserDecisionRequired, Advice: advice, Detail: detail, upstream: upstream,
		}
		attribution = &mcppublic.Failure{
			TaskID: string(task.ID), Category: string(report.Category), NextAction: string(report.Action),
			Retryable: report.Retryable, UserDecisionRequired: report.UserDecisionRequired, Advice: advice,
		}
	}
	return view, attribution
}

const timeLayout = "2006-01-02T15:04:05Z07:00"

// mcpStepCosts names the services an asset's latest Tasks used and roughly what
// one step of each costs in the provider's own unit. A service without a native
// price is left out: its cost is not cheaply derivable.
func (s *Server) mcpStepCosts(ctx context.Context, owner generation.OwnerID, sessionID string) []mcppublic.StepCost {
	policy := s.application.StepPolicy
	if sessionID == "" || policy == nil {
		return nil
	}
	costs, err := s.generation.StepCosts(ctx, owner, sessionID, policy.CountedCapabilities,
		s.application.MCPPublic.StatusBlock.CostTaskWindow)
	if err != nil {
		s.logger.Warn("MCP 状态块：资产任务读取失败", "owner_id", string(owner), "asset_id", sessionID, "error", err)
		return nil
	}
	result := make([]mcppublic.StepCost, 0, len(costs))
	for _, cost := range costs {
		result = append(result, mcppublic.StepCost{
			OfferingID: cost.OfferingID, Provider: cost.Provider, Capability: cost.Capability,
			Amount: cost.Amount, Unit: cost.Unit, UnitLabel: cost.UnitLabel,
		})
	}
	return result
}

// ---- get_task, list_tasks, get_task_assets -----------------------------------

func (s *Server) mcpOwnedTask(call *mcpCall, taskID string) (generation.Task, *mcpOutcome, error) {
	task, err := s.generation.GetSummaryScoped(call.ctx, generation.OwnTasks(call.owner), generation.TaskID(taskID))
	if generation.IsCode(err, generation.ErrNotFound) {
		missing := s.mcpTaskNotFound(call.locale)
		return generation.Task{}, &missing, nil
	}
	return task, nil, err
}

// mcpAssetSessions says which of the sessions are assets of the caller (#332):
// a session the service made for a name. A task of another session, say one
// started in the browser, is the caller's task but belongs to no asset.
func (s *Server) mcpAssetSessions(call *mcpCall, sessionIDs ...string) (map[string]bool, error) {
	if s.mcpAssets == nil {
		return map[string]bool{}, nil
	}
	return s.mcpAssets.Marked(call.ctx, string(call.owner), sessionIDs)
}

func (s *Server) mcpGetTask(call *mcpCall) (mcpOutcome, error) {
	task, missing, err := s.mcpOwnedTask(call, mcpStringArgument(call, "task_id"))
	if err != nil {
		return mcpOutcome{}, err
	}
	if missing != nil {
		return *missing, nil
	}
	view, attribution := s.mcpTaskView(call.locale, task)
	subject := mcppublic.Subject{Failure: attribution}
	if task.State == generation.TaskSucceeded {
		// Only a succeeded task can carry the platform's self-check verdict;
		// the other tools never set the task id, so they report null.
		subject.TaskID = string(task.ID)
	}
	marked, err := s.mcpAssetSessions(call, task.SessionID)
	if err != nil {
		return mcpOutcome{}, err
	}
	if marked[task.SessionID] {
		subject.AssetID, subject.Costs = task.SessionID, s.mcpStepCosts(call.ctx, call.owner, task.SessionID)
	} else {
		view.AssetID = nil
	}
	return mcpOutcome{data: map[string]any{"task": view}, subject: subject}, nil
}

func (s *Server) mcpListTasks(call *mcpCall) (mcpOutcome, error) {
	service := s.application.MCPPublic
	query := generation.ListQuery{Limit: service.ListPageSize, Cursor: mcpStringArgument(call, "cursor")}
	if limit, ok := call.arguments["limit"].(float64); ok {
		query.Limit = min(int(limit), service.ListMaxPageSize)
	}
	asset := mcpStringArgument(call, "asset_id")
	if asset != "" {
		marked, err := s.mcpAssetSessions(call, asset)
		if err != nil {
			return mcpOutcome{}, err
		}
		if !marked[asset] {
			return s.mcpAssetNotFound(call.locale), nil
		}
		query.SessionID = asset
	}
	page, err := s.generation.List(call.ctx, generation.OwnTasks(call.owner), query)
	if mcpChainHasCode(err, generation.ErrInvalidInput) {
		return s.mcpInvalidArguments(call.locale, s.mcpInvalidDetail(call.locale, "$.cursor", s.application.MCPPublic.Messages.InvalidDetails.NotACursor)), nil
	}
	if err != nil {
		return mcpOutcome{}, err
	}
	sessions := make([]string, 0, len(page.Tasks))
	for _, task := range page.Tasks {
		sessions = append(sessions, task.SessionID)
	}
	marked, err := s.mcpAssetSessions(call, sessions...)
	if err != nil {
		return mcpOutcome{}, err
	}
	views := make([]mcpTaskView, 0, len(page.Tasks))
	for _, task := range page.Tasks {
		view, _ := s.mcpTaskView(call.locale, task)
		if !marked[task.SessionID] {
			view.AssetID = nil
		}
		views = append(views, view)
	}
	var next *string
	if page.NextCursor != "" {
		next = &page.NextCursor
	}
	outcome := mcpOutcome{data: map[string]any{"tasks": views, "next_cursor": next}}
	if asset != "" {
		outcome.subject = mcppublic.Subject{AssetID: asset, Costs: s.mcpStepCosts(call.ctx, call.owner, asset)}
	}
	return outcome, nil
}

type mcpAssetView struct {
	ID          string  `json:"id"`
	Role        string  `json:"role"`
	Variant     *string `json:"variant"`
	Format      *string `json:"format"`
	MediaType   string  `json:"media_type"`
	Size        int64   `json:"size"`
	SHA256      string  `json:"sha256"`
	Required    bool    `json:"required"`
	Delivery    *string `json:"delivery"`
	DownloadURL string  `json:"download_url"`
}

func (s *Server) mcpGetTaskAssets(call *mcpCall, route routing.Two, signedRoute routing.One, ttl time.Duration) (mcpOutcome, error) {
	signed, _ := call.arguments["signed"].(bool)
	if signed && s.taskAssetLinks == nil {
		return mcpOutcome{problem: &mcpProblem{
			Code:    "signed_download_unavailable",
			Message: s.mcpText(call.locale, s.application.MCPPublic.Messages.SignedDownloadUnavailable),
		}}, nil
	}
	task, missing, err := s.mcpOwnedTask(call, mcpStringArgument(call, "task_id"))
	if err != nil {
		return mcpOutcome{}, err
	}
	if missing != nil {
		return *missing, nil
	}
	view, attribution := s.mcpTaskView(call.locale, task)
	subject := mcppublic.Subject{Failure: attribution}
	if task.State == generation.TaskSucceeded {
		// Only a succeeded task can carry the platform's self-check verdict;
		// the other tools never set the task id, so they report null.
		subject.TaskID = string(task.ID)
	}
	marked, err := s.mcpAssetSessions(call, task.SessionID)
	if err != nil {
		return mcpOutcome{}, err
	}
	if marked[task.SessionID] {
		subject.AssetID, subject.Costs = task.SessionID, s.mcpStepCosts(call.ctx, call.owner, task.SessionID)
	}
	projected := s.newTaskResponse(call.locale, task)
	assets := make([]mcpAssetView, 0, len(projected.Assets))
	// downloadExpires is the first link's expiry: every link of this answer was
	// signed at once and lasts the same.
	var downloadExpires any
	for _, asset := range projected.Assets {
		entry := mcpAssetView{
			ID: string(asset.ID), Role: asset.Role, MediaType: s.application.ModelDelivery.PublicMediaTypeOf(asset.Role, asset.Variant, asset.MediaType), Size: asset.Size,
			SHA256: asset.SHA256, Required: asset.Required,
		}
		if signed {
			token, expires, err := s.taskAssetLinks.SignTaskAsset(task.ID, asset.ID, call.owner, ttl)
			if err != nil {
				return mcpOutcome{}, fmt.Errorf("签署任务产物下载链接: %w", err)
			}
			entry.DownloadURL = call.base + signedRoute.Render(token)
			if downloadExpires == nil {
				downloadExpires = expires.UTC().Format(time.RFC3339)
			}
		} else {
			entry.DownloadURL = call.base + route.Render(string(task.ID), string(asset.ID))
		}
		if asset.Variant != "" {
			variant := asset.Variant
			entry.Variant = &variant
		}
		if asset.Format != "" {
			format := asset.Format
			entry.Format = &format
		}
		if asset.Delivery != "" {
			delivery := asset.Delivery
			entry.Delivery = &delivery
		}
		assets = append(assets, entry)
	}
	return mcpOutcome{
		data: map[string]any{
			"task_id": string(task.ID), "state": view.State,
			"complete": task.State == generation.TaskSucceeded, "assets": assets,
			"download_expires_at": downloadExpires,
		},
		subject: subject,
	}, nil
}

// mcpChainHasCode reports whether any domain error in the chain has the code.
// The kernel wraps a repository's refusal of a cursor in an unavailable error,
// so the code of the cause is the one that says the caller was wrong.
func mcpChainHasCode(err error, code generation.ErrorCode) bool {
	for ; err != nil; err = errors.Unwrap(err) {
		if domain, ok := err.(*generation.Error); ok && domain.Code == code {
			return true
		}
	}
	return false
}

// ---- get_status ----------------------------------------------------------------

type mcpAssetStatus struct {
	AssetID        string  `json:"asset_id"`
	Name           *string `json:"name"`
	Title          *string `json:"title"`
	UsedSteps      *int    `json:"used_steps"`
	LastActivityAt *string `json:"last_activity_at"`
}

func (s *Server) mcpGetStatus(call *mcpCall) (mcpOutcome, error) {
	assets, more, err := s.mcpStatus.Assets(call.ctx, string(call.owner))
	if err != nil {
		// The listing is best effort like the block itself: say what could not
		// be read instead of failing the call.
		s.logger.Warn("MCP get_status：资产列表读取失败", "owner_id", string(call.owner), "error", err)
		assets, more = nil, false
	}
	listed := make([]mcpAssetStatus, 0, len(assets))
	for _, asset := range assets {
		used := asset.Used
		entry := mcpAssetStatus{AssetID: asset.SessionID, UsedSteps: &used}
		if asset.Name != "" {
			name := asset.Name
			entry.Name = &name
		}
		if asset.Title != "" {
			title := asset.Title
			entry.Title = &title
		}
		if !asset.LastActivityAt.IsZero() {
			last := asset.LastActivityAt.UTC().Format(timeLayout)
			entry.LastActivityAt = &last
		}
		listed = append(listed, entry)
	}
	return mcpOutcome{data: map[string]any{"assets": listed, "assets_truncated": more}}, nil
}

// ---- list_services ---------------------------------------------------------------

type mcpCostView struct {
	Amount    string `json:"amount"`
	Unit      string `json:"unit"`
	UnitLabel string `json:"unit_label"`
}

type mcpInputView struct {
	MaxLength        int      `json:"max_length,omitempty"`
	Name             string   `json:"name"`
	Label            string   `json:"label"`
	Kind             string   `json:"kind"`
	Required         bool     `json:"required"`
	MinItems         int      `json:"min_items,omitempty"`
	MaxItems         int      `json:"max_items,omitempty"`
	MediaTypes       []string `json:"media_types,omitempty"`
	MaxBytes         int64    `json:"max_bytes,omitempty"`
	TaskCapabilities []string `json:"task_capabilities,omitempty"`
	// Accepts says which IDs call_service takes for a picture or a source
	// (#1496), SameAsset that the source must be of the asset the call names, and
	// SameProvider that it must be a Task of this service's provider.
	Accepts      []string `json:"accepts,omitempty"`
	SameAsset    bool     `json:"same_asset,omitempty"`
	SameProvider bool     `json:"same_provider,omitempty"`
	Description  string   `json:"description,omitempty"`
}

type mcpOptionView struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type mcpParameterView struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	// Advised marks a parameter the service advises against changing: a caller
	// that changes it says why in parameter_reasons. Advice is the service's
	// own text about it.
	Advised   bool            `json:"advised,omitempty"`
	Advice    string          `json:"advice,omitempty"`
	Default   json.RawMessage `json:"default,omitempty"`
	Options   []mcpOptionView `json:"options,omitempty"`
	Minimum   *float64        `json:"minimum,omitempty"`
	Maximum   *float64        `json:"maximum,omitempty"`
	MaxLength int             `json:"max_length,omitempty"`
	// Integer is a number without a fraction; MinItems and MaxItems bound a list.
	Integer     bool   `json:"integer,omitempty"`
	MinItems    int    `json:"min_items,omitempty"`
	MaxItems    int    `json:"max_items,omitempty"`
	Description string `json:"description,omitempty"`
}

type mcpServiceView struct {
	ID           string             `json:"id"`
	Provider     string             `json:"provider"`
	ProviderName string             `json:"provider_name"`
	Model        string             `json:"model"`
	ModelName    string             `json:"model_name"`
	Available    bool               `json:"available"`
	Recommended  bool               `json:"recommended"`
	StepCost     *mcpCostView       `json:"step_cost"`
	Description  string             `json:"description,omitempty"`
	Inputs       []mcpInputView     `json:"inputs"`
	Parameters   []mcpParameterView `json:"parameters"`
	// Rules say which values go together and which do not.
	Rules []mcpRuleView `json:"rules,omitempty"`
}

// mcpServiceSummary is a service without the details of what it takes: what is
// needed to choose one. Parameters is set only when one capability is asked for.
type mcpServiceSummary struct {
	ID          string                 `json:"id"`
	Provider    string                 `json:"provider"`
	Model       string                 `json:"model"`
	ModelName   string                 `json:"model_name"`
	Available   bool                   `json:"available"`
	Recommended bool                   `json:"recommended"`
	StepCost    *mcpCostView           `json:"step_cost"`
	Description string                 `json:"description,omitempty"`
	Inputs      []mcpInputSummary      `json:"inputs"`
	Parameters  *[]mcpParameterSummary `json:"parameters,omitempty"`
}

type mcpInputSummary struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
	MinItems int    `json:"min_items,omitempty"`
	MaxItems int    `json:"max_items,omitempty"`
}

type mcpParameterSummary struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

func mcpSummaryOf(view mcpServiceView, parameters bool) mcpServiceSummary {
	summary := mcpServiceSummary{
		ID: view.ID, Provider: view.Provider, Model: view.Model, ModelName: view.ModelName, Available: view.Available,
		Recommended: view.Recommended, StepCost: view.StepCost, Description: view.Description, Inputs: []mcpInputSummary{},
	}
	for _, input := range view.Inputs {
		summary.Inputs = append(summary.Inputs, mcpInputSummary{
			Name: input.Name, Kind: input.Kind, Required: input.Required, MinItems: input.MinItems, MaxItems: input.MaxItems,
		})
	}
	if parameters {
		named := make([]mcpParameterSummary, 0, len(view.Parameters))
		for _, parameter := range view.Parameters {
			named = append(named, mcpParameterSummary{Name: parameter.Name, Type: parameter.Type, Required: parameter.Required})
		}
		summary.Parameters = &named
	}
	return summary
}

type mcpCapabilityView struct {
	Capability string `json:"capability"`
	// Services are mcpServiceView or mcpServiceSummary, by what was asked for.
	Services []any `json:"services"`
}

type mcpGroupView struct {
	ID           string              `json:"id"`
	Label        string              `json:"label"`
	Capabilities []mcpCapabilityView `json:"capabilities"`
}

// mcpListServices lists the offerings of the Schema's service groups from the
// same Catalog the web API's offering list reads. Whether a service can run now
// is the runtime's answer; one that cannot is listed as unavailable and is never
// replaced by another.
//
// A caller's model reads the whole answer, so only one service is told in full
// (#1496): the listing is a summary, with the parameter names when one
// capability is asked for. A Catalog whose tool does not declare the service
// argument has no way to ask for the rest and keeps the full listing.
func (s *Server) mcpListServices(call *mcpCall) (mcpOutcome, error) {
	service := s.application.MCPPublic
	filter, named := mcpStringArgument(call, "capability"), mcpStringArgument(call, "service")
	availableOnly, _ := call.arguments["available_only"].(bool)
	_, summarized := call.tool.input.Properties["service"]
	if filter != "" && !s.mcpServes(generation.Capability(filter)) {
		return s.mcpInvalidArguments(call.locale, s.mcpInvalidDetail(call.locale, "$.capability", service.Messages.InvalidDetails.CapabilityNotServed)), nil
	}
	found := false
	groups := make([]mcpGroupView, 0, len(service.ServiceGroups))
	for _, group := range service.ServiceGroups {
		view := mcpGroupView{ID: group.ID, Label: group.Label, Capabilities: []mcpCapabilityView{}}
		for _, capability := range group.Capabilities {
			if filter != "" && string(capability) != filter {
				continue
			}
			entry := mcpCapabilityView{Capability: string(capability), Services: []any{}}
			for _, offering := range s.generation.Offerings(capability) {
				if !offering.Enabled || named != "" && string(offering.ID) != named {
					continue
				}
				// A service asked for by name is told even when it cannot run now.
				available := s.generation.OfferingAvailable(offering.ID)
				if availableOnly && !available && named == "" {
					continue
				}
				found = true
				detail := mcpServiceOf(offering, available)
				if !summarized {
					entry.Services = append(entry.Services, detail)
					continue
				}
				detail.Description = offering.Description
				if named != "" {
					entry.Services = append(entry.Services, detail)
				} else {
					entry.Services = append(entry.Services, mcpSummaryOf(detail, filter != ""))
				}
			}
			if len(entry.Services) > 0 || filter != "" && named == "" {
				view.Capabilities = append(view.Capabilities, entry)
			}
		}
		if len(view.Capabilities) > 0 {
			groups = append(groups, view)
		}
	}
	if named != "" && !found {
		return *s.mcpUnlistedService(call, named), nil
	}
	// The listing is made entirely of Schema data, so its copy follows the
	// request's language like the web API's offering list does.
	data := map[string]any{"groups": s.localizeSchemaValue(call.locale, groups)}
	if summarized && named == "" {
		data["hint"] = s.mcpText(call.locale, service.Messages.ServicesHint)
	}
	return mcpOutcome{data: data}, nil
}

// mcpUnlistedService says why list_services has no service of that name: it
// was replaced by another, it has another capability than the one asked for, or
// there is none.
func (s *Server) mcpUnlistedService(call *mcpCall, named string) *mcpOutcome {
	messages := s.application.MCPPublic.Messages
	offering, known := s.generation.Offering(generation.OfferingID(named))
	if !known || !offering.Enabled {
		if replacement, ok := s.mcpReplacement(named); ok && s.mcpServes(replacement.Capability) {
			return s.mcpMessageProblem(call, "service_mismatch", s.application.Runtime.GenerationMessages.RetiredModel,
				mcppublic.Subject{}, "{from}", named, "{to}", string(replacement.ID))
		}
	} else if s.mcpServes(offering.Capability) {
		return s.mcpMessageProblem(call, "service_mismatch", messages.ServiceMismatch, mcppublic.Subject{}, "{service}", named)
	}
	return s.mcpMessageProblem(call, "service_not_found", messages.ServiceNotFound, mcppublic.Subject{}, "{service}", named)
}

// mcpServes says whether the service groups have the capability.
func (s *Server) mcpServes(capability generation.Capability) bool {
	return slices.ContainsFunc(s.application.MCPPublic.ServiceGroups, func(group catalog.MCPPublicServiceGroup) bool {
		return slices.Contains(group.Capabilities, capability)
	})
}

func mcpServiceOf(offering generation.Offering, available bool) mcpServiceView {
	advice := func(parameter generation.Parameter) string {
		if parameter.AdjustmentPolicy == "advised" {
			return parameter.AdjustmentReason
		}
		return ""
	}
	view := mcpServiceView{
		ID: string(offering.ID), Provider: offering.ProviderID, ProviderName: offering.ProviderName,
		Model: offering.ModelID, ModelName: offering.ModelName, Available: available, Recommended: offering.Recommended,
		Inputs: []mcpInputView{}, Parameters: []mcpParameterView{}, Rules: mcpRulesOf(offering),
	}
	if quote := defaultNativePrice(offering); quote != nil {
		view.StepCost = &mcpCostView{Amount: quote.TotalAmount, Unit: quote.Unit, UnitLabel: quote.UnitLabel}
	}
	for _, parameter := range offering.Parameters {
		// Only what a caller may set: the generation tools refuse a fixed,
		// hidden or read-only parameter named in parameters, so the listing does
		// not offer one. The pictures and the source are inputs, not parameters.
		if parameter.Fixed {
			continue
		}
		switch parameter.Type {
		case "asset", "asset-array", "task":
		default:
			if !offering.AgentParameterAllowed(parameter) {
				continue
			}
		}
		if parameter.Semantic == generation.SemanticPrompt {
			// The prompt is an input of its own (the prompt argument), not a parameter.
			view.Inputs = append(view.Inputs, mcpInputView{
				Name: parameter.Name, Label: parameter.Label, Kind: "prompt", Required: parameter.Required, MaxLength: parameter.MaxLength,
				Description: parameter.Description,
			})
			continue
		}
		switch parameter.Type {
		case "asset", "asset-array", "task":
			input := mcpInputView{
				Name: parameter.Name, Label: parameter.Label, Kind: parameter.Type, Required: parameter.Required,
				MinItems: parameter.MinItems, MaxItems: parameter.MaxItems, MediaTypes: parameter.MediaTypes, MaxBytes: parameter.MaxBytes,
				Accepts: mcpAcceptedIDs(parameter), SameAsset: parameter.SameSession, SameProvider: parameter.SameProvider,
				Description: parameter.Description,
			}
			for _, capability := range parameter.TaskCapabilities {
				input.TaskCapabilities = append(input.TaskCapabilities, string(capability))
			}
			view.Inputs = append(view.Inputs, input)
		default:
			entry := mcpParameterView{
				Name: parameter.Name, Label: parameter.Label, Type: parameter.Type, Required: parameter.Required,
				Advised: parameter.AdjustmentPolicy == "advised", Advice: advice(parameter),
				Default: parameter.Default, Minimum: parameter.Minimum, Maximum: parameter.Maximum, MaxLength: parameter.MaxLength,
				Integer: parameter.Integer, MinItems: parameter.MinItems, MaxItems: parameter.MaxItems, Description: parameter.Description,
			}
			for _, option := range parameter.Options {
				entry.Options = append(entry.Options, mcpOptionView{Value: option.Value, Label: option.Label})
			}
			view.Parameters = append(view.Parameters, entry)
		}
	}
	return view
}
