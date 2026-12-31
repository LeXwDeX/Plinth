package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/canvas"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/agentparams"
	"github.com/LeXwDeX/Plinth/internal/chat/agenttools"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/chat/references"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

type scriptedAgent753 struct {
	rounds   [][]agents.ToolCall
	requests []agents.Request
}

func (agent *scriptedAgent753) Stream(_ context.Context, request agents.Request, _ func(agents.Delta) error) (agents.Completion, error) {
	round := len(agent.requests)
	agent.requests = append(agent.requests, request)
	if round < len(agent.rounds) {
		return agents.Completion{ToolCalls: agent.rounds[round]}, nil
	}
	return agents.Completion{Content: "好了。"}, nil
}

func (*scriptedAgent753) Complete(context.Context, agents.Request) (agents.Completion, error) {
	return agents.Completion{Content: "title"}, nil
}

// submissions753 accepts every step and answers its Task as finished.
type submissions753 struct {
	offering generation.Offering
	inputs   []string
}

func (gateway *submissions753) Offerings(generation.Capability) []generation.Offering {
	return []generation.Offering{gateway.offering}
}
func (*submissions753) OfferingAvailable(generation.OfferingID) bool { return true }
func (gateway *submissions753) Submit(_ context.Context, command generation.SubmitCommand) (generation.Accepted, error) {
	gateway.inputs = append(gateway.inputs, string(command.Input))
	return generation.Accepted{TaskID: "task-753"}, nil
}
func (gateway *submissions753) Get(_ context.Context, owner generation.OwnerID, id generation.TaskID) (generation.Task, error) {
	return generation.Task{ID: id, OwnerID: owner, State: generation.TaskSucceeded, Offering: gateway.offering}, nil
}

// #753 end to end: with the turn's real board snapshot and the orchestrator's
// own call IDs, two parallel calls on the conversation's old picture both come
// back, and the next round's same call, or the board picture after a look, runs.
// A result that joined the board by itself sends nothing back (#1427).
func TestNewBoardPictureSendsTheAgentBackOnce_753(t *testing.T) {
	t.Parallel()
	const tool = "create_model_3d_from_image"
	call := func(name, arguments string) agents.ToolCall {
		return agents.ToolCall{ID: "c", Name: name, Arguments: []byte(arguments)}
	}
	old := call(tool, `{"prompt":"model","reference_handles":["@img1"]}`)
	for name, script := range map[string]struct {
		rounds [][]agents.ToolCall
		board  bool
		joined bool
	}{
		"a result that joined by itself": {joined: true, rounds: [][]agents.ToolCall{{old}}},
		"the same call again":            {rounds: [][]agents.ToolCall{{old, old}, {old}}},
		"after a look": {board: true, rounds: [][]agents.ToolCall{{old, old}, {call("view_canvas", `{}`)},
			{call(tool, `{"prompt":"model","reference_handles":["@canvas1"]}`)}}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			var resolverConfig references.Config
			fixture := newBoardFixture709(t, func(_ *sqlite.Repository, config *references.Config, _ *chat.ServiceConfig) { resolverConfig = *config })
			schema := fixture.application.Chat
			session, err := fixture.chat.CreateSession(ctx, "owner-a", "Owner A", "board")
			if err != nil {
				t.Fatal(err)
			}
			project, _, err := fixture.canvas.GetOrCreateProjectForSession(ctx, "owner-a", session.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			first, err := fixture.chat.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "参考图",
				ImageURLs: []string{fixture.upload(t, "owner-a")}})
			if err != nil {
				t.Fatal(err)
			}
			if err := fixture.chat.FinishTurn(ctx, first.ID, false); err != nil {
				t.Fatal(err)
			}
			fixture.now = fixture.now.Add(time.Minute)
			fresh := fixture.upload(t, "owner-a")
			data := map[string]any{"imageUrl": fresh}
			if script.joined {
				data["autoJoined"] = true
			}
			fixture.save(t, "owner-a", project.ID, &canvas.Frame{Width: 1024, Height: 1024,
				CoordinateVersion: fixture.application.Canvas.Defaults.CoordinateVersion},
				node709{id: "fresh", kind: "image", z: 1, data: data})
			fixture.now = fixture.now.Add(time.Minute)

			product, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			offering, found := product.Get("meshy/meshy-7.5/image-to-3d")
			if !found || !offering.Enabled {
				t.Fatal("the image-to-3D Offering of this test is not enabled")
			}
			offering.NativePricing = nil
			gateway := &submissions753{offering: offering}
			resolver, err := references.New(resolverConfig)
			if err != nil {
				t.Fatal(err)
			}
			generate, err := generationtool.New(generationtool.Config{Gateway: gateway, References: resolver, Chat: schema,
				TaskStates: fixture.application.TaskStates})
			if err != nil {
				t.Fatal(err)
			}
			tools, err := agenttools.New(agenttools.Config{Params: agentparams.NewStore(), Generate: generate,
				Context: schema.Context, CanvasLayers: schema.CanvasLayers, HistoryLookup: chat.NewHistoryLookupPolicy(schema)})
			if err != nil {
				t.Fatal(err)
			}
			agent := &scriptedAgent753{rounds: script.rounds}
			orchestrator, err := chat.NewOrchestrator(chat.OrchestratorConfig{Service: fixture.chat, Schema: schema,
				Model: "model", Agent: agent, Tools: tools})
			if err != nil {
				t.Fatal(err)
			}
			reply, err := fixture.chat.StartTurn(ctx, chat.StartTurn{OwnerID: "owner-a", SessionID: session.ID, Content: "把这张做成 3D"})
			if err != nil {
				t.Fatal(err)
			}
			if err := orchestrator.Process(ctx, chat.ProcessTurn{OwnerID: "owner-a", SessionID: session.ID, AssistantMessageID: reply.ID}); err != nil {
				t.Fatal(err)
			}
			if len(agent.requests) != len(script.rounds)+1 {
				t.Fatalf("requests = %d, want %d", len(agent.requests), len(script.rounds)+1)
			}
			corrections, want := 0, 2
			if script.joined {
				want = 0
			}
			for _, message := range agent.requests[1].Messages {
				if message.Role == schema.Roles.Tool && strings.Contains(message.Content, "这一步还没有提交") {
					corrections++
				}
			}
			if corrections != want || len(gateway.inputs) != 1 {
				t.Fatalf("corrections = %d, submissions = %v; want %d calls back and one submission", corrections, gateway.inputs, want)
			}
			asset := fresh[strings.LastIndex(fresh, "/")+1:]
			if strings.Contains(gateway.inputs[0], asset) != script.board {
				t.Fatalf("input = %s, want the board picture %v", gateway.inputs[0], script.board)
			}
		})
	}
}
