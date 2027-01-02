package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// cancelApp1444 is the assembled App in the default (auto) approval mode over
// one database file. The model is scripted: the first request of a turn, and the
// one after its Task was canceled, each call create_model_3d; a request after
// any other tool result ends the turn. The provider never finishes a job.
type cancelApp1444 struct {
	t           *testing.T
	root        string
	application *Application
	stopChat    func()
	stop        func()
	starts      atomic.Int64

	mu      sync.Mutex
	calls   int
	results []string
}

type endlessRegistry1444 struct {
	generation.ProviderRegistry
	starts *atomic.Int64
}

func (r endlessRegistry1444) Provider(offering generation.Offering) (generation.ProviderPort, bool) {
	port, ok := r.ProviderRegistry.Provider(offering)
	return endlessPort1444{port, r.starts}, ok
}

type endlessPort1444 struct {
	generation.ProviderPort
	starts *atomic.Int64
}

func (p endlessPort1444) Start(ctx context.Context, request generation.StartRequest) (generation.Observation, error) {
	p.starts.Add(1)
	return p.ProviderPort.Start(ctx, request)
}

func (endlessPort1444) Observe(_ context.Context, request generation.ObserveRequest) (generation.Observation, error) {
	return generation.Observation{Phase: generation.UpstreamRunning, Job: &request.Job, Progress: 10, PollAfter: time.Second}, nil
}

// RoundTrip answers the chat completions requests of the App.
func (a *cancelApp1444) RoundTrip(request *http.Request) (*http.Response, error) {
	raw, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	var body struct {
		Tools    []json.RawMessage `json:"tools"`
		Stream   bool              `json:"stream"`
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	message := map[string]any{"role": "assistant", "content": "ok"}
	finish := "stop"
	if len(body.Tools) > 0 {
		last := body.Messages[len(body.Messages)-1]
		a.mu.Lock()
		result := ""
		if last.Role == "tool" {
			result = fmt.Sprint(last.Content)
			a.results = append(a.results, result)
		}
		if last.Role != "tool" || strings.Contains(result, `"canceled_by_user":true`) {
			a.calls++
			message["content"], finish = nil, "tool_calls"
			message["tool_calls"] = []any{map[string]any{"index": 0, "id": fmt.Sprintf("call-%d", a.calls), "type": "function",
				"function": map[string]any{"name": "create_model_3d", "arguments": fmt.Sprintf(`{"prompt":"a blue cube %d"}`, a.calls)}}}
		}
		a.mu.Unlock()
	}
	field, contentType := "message", "application/json"
	if body.Stream {
		field, contentType = "delta", "text/event-stream"
	}
	answer, err := json.Marshal(map[string]any{"id": "c", "model": "deepseek",
		"choices": []any{map[string]any{"index": 0, field: message, "finish_reason": finish}}})
	if err != nil {
		return nil, err
	}
	text := string(answer)
	if body.Stream {
		text = "data: " + text + "\n\ndata: [DONE]\n\n"
	}
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{"Content-Type": {contentType}},
		Body: io.NopCloser(strings.NewReader(text)), Request: request, ContentLength: int64(len(text))}, nil
}

func (a *cancelApp1444) open() {
	a.t.Helper()
	application, err := newWithDependencies(Config{
		Environment: "development", Address: "127.0.0.1:0", DatabasePath: filepath.Join(a.root, "art-ai.db"),
		StorageRoot: filepath.Join(a.root, "storage"), LegacyGeneratedImagesRoot: filepath.Join(a.root, "generated"),
		ProviderMode: "mock", AgentMode: "live", AuthMode: "development", DevelopmentUser: "owner-a",
		RuntimeSettings: map[string]string{"llm_base_url": "https://example.test/v1", "llm_api_key": "fake-key", "llm_model": "deepseek"},
	}, slog.New(slog.DiscardHandler), assemblyOverrides{
		providers: func(base generation.ProviderRegistry) generation.ProviderRegistry {
			return endlessRegistry1444{base, &a.starts}
		},
		httpTransport: func(string, http.RoundTripper) http.RoundTripper { return a },
	})
	if err != nil {
		a.t.Fatal(err)
	}
	a.application = application
	run := func(work func(context.Context)) func() {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); work(ctx) }()
		return func() { cancel(); <-done }
	}
	stopKernel := run(func(ctx context.Context) {
		_ = application.generation.Run(ctx, generation.CoordinatorConfig{PollEvery: 50 * time.Millisecond, LeaseFor: 30 * time.Second, BatchSize: 1, Concurrency: 1})
	})
	stopChat := sync.OnceFunc(run(func(ctx context.Context) { _ = application.chatAgent.Run(ctx) }))
	a.stopChat = stopChat
	a.stop = sync.OnceFunc(func() { stopChat(); stopKernel(); _ = application.Close() })
}

func (a *cancelApp1444) do(method, target, body string, status int) []byte {
	a.t.Helper()
	response := appChatRequest(a.application.server.Handler, method, target, body)
	if response.Code != status {
		a.t.Fatalf("%s %s = %d %s", method, target, response.Code, response.Body)
	}
	return response.Body.Bytes()
}

func (a *cancelApp1444) say(session, text string) {
	a.t.Helper()
	a.do(http.MethodPost, "/api/chat/sessions/"+session+"/messages", `{"content":"`+text+`","creative_domain":"model-3d"}`, http.StatusAccepted)
}

func (a *cancelApp1444) lastResult() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.results) == 0 {
		return ""
	}
	return a.results[len(a.results)-1]
}

// #1444 through the assembled App: in an auto session the person stops the
// running Task, the Agent is told so and at once calls the paid tool again. The
// server submits nothing; the person's next message submits as always. It holds
// as well when the process restarts between the cancellation and that call.
func TestAnAutomaticTurnSubmitsNothingAfterThePersonCanceled1444(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprintf("restart=%t", restart), func(t *testing.T) {
			a := &cancelApp1444{t: t, root: t.TempDir()}
			a.open()
			t.Cleanup(func() { a.stop() })
			var session struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(a.do(http.MethodPost, "/api/chat/sessions", `{}`, http.StatusCreated), &session); err != nil {
				t.Fatal(err)
			}
			database := openRawAppDatabase(t, filepath.Join(a.root, "art-ai.db"))
			state := func() (task, taskState string, tasks int, turn string) {
				_ = database.QueryRow(`SELECT id, state FROM generation_tasks ORDER BY created_at DESC LIMIT 1`).Scan(&task, &taskState)
				_ = database.QueryRow(`SELECT COUNT(*) FROM generation_tasks`).Scan(&tasks)
				_ = database.QueryRow(`SELECT state FROM go_chat_turns ORDER BY created_at DESC LIMIT 1`).Scan(&turn)
				return
			}
			waiting := a.application.schema.Chat.State.TurnWaitingTask
			running := func(wantTasks int) func() (bool, string) {
				return func() (bool, string) {
					_, taskState, tasks, turn := state()
					return tasks == wantTasks && taskState == "RUNNING" && turn == waiting,
						fmt.Sprintf("%d tasks, last %s, turn %s, result %s", tasks, taskState, turn, a.lastResult())
				}
			}
			a.say(session.ID, "make a cube")
			waitForChat(t, "the Task to run at the provider", running(1))
			task, _, _, _ := state()
			if a.starts.Load() != 1 {
				t.Fatalf("starts = %d", a.starts.Load())
			}
			if restart {
				a.stopChat()
			}
			// The fast poll of this test may write the Task between the read and the
			// write of the cancellation, which then answers 409: click again.
			waitForChat(t, "the Task to be canceled", func() (bool, string) {
				response := appChatRequest(a.application.server.Handler, http.MethodPost, "/api/v1/tasks/"+task+"/cancel", "")
				if response.Code != http.StatusOK && response.Code != http.StatusConflict {
					t.Fatalf("cancel = %d %s", response.Code, response.Body)
				}
				return response.Code == http.StatusOK, response.Body.String()
			})
			if restart {
				a.stop()
				a.open()
			}
			waitForChat(t, "the turn to end", func() (bool, string) {
				_, _, tasks, turn := state()
				return turn == a.application.schema.Chat.State.TurnDone || tasks > 1, fmt.Sprintf("turn %s, %d tasks", turn, tasks)
			})
			texts := a.application.schema.Chat.Agent.UserCanceledTexts()
			a.mu.Lock()
			results := append([]string(nil), a.results...)
			a.mu.Unlock()
			if len(results) != 2 || !strings.Contains(results[0], texts.MayCharge) || !strings.Contains(results[1], texts.Hold) {
				t.Fatalf("the Agent read %q", results)
			}
			if _, _, tasks, _ := state(); tasks != 1 || a.starts.Load() != 1 {
				t.Fatalf("the turn submitted again: %d tasks, %d starts", tasks, a.starts.Load())
			}
			a.say(session.ID, "now make it again")
			waitForChat(t, "the next message's Task to run", running(2))
			if a.starts.Load() != 2 {
				t.Fatalf("starts = %d after the person asked again", a.starts.Load())
			}
		})
	}
}
