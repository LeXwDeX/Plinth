package generationtool_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/processing"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1466: a paid step agreed for one part of a split model never runs on the
// whole model or on another part, and one answer about a part is enough.

// Without the question about a whole split model, which has its own test, so
// that these cases reach the checks behind it.
func partHarness(t *testing.T) *processingHarness {
	h := splitHarness(t)
	h.withoutSplitQuestion()
	return h
}

func (h *processingHarness) withoutSplitQuestion() {
	h.t.Helper()
	h.config.Chat.Processing.SplitSource = ""
	executor, err := generationtool.New(h.config)
	if err != nil {
		h.t.Fatal(err)
	}
	h.executor = executor
}

func splitHarness(t *testing.T) *processingHarness {
	t.Helper()
	h := newProcessingHarness(t, "auto", func(*processingHarness) []generation.Task {
		return []generation.Task{savedGLBTask("model-1"), splitTask("split-1", partsManifestJSON(t))}
	})
	h.nothingSelected = true
	return h
}

func partCall(source string) string {
	return `{"offering_id":"meshy/processing/retexture","prompt":"mossy",` + source + `}`
}

func partHistory(asked, refused, answer string) []chat.Message {
	history := []chat.Message{{Role: "assistant", Attachments: []chat.Attachment{
		{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "model-1"},
		{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "split-1", AssetID: "split-1-model-1"},
	}}, {Role: "user", Content: asked}}
	if refused != "" {
		history = append(history, chat.Message{Role: "assistant", Content: "要改用另一个吗？",
			ToolCalls: []chat.ToolCall{{ID: "earlier", Name: "retexture_model", Arguments: []byte(refused)}}},
			chat.Message{Role: "user", Content: answer})
	}
	return history
}

var partOtherSelected = chat.TurnOptions{Selection: []chat.Attachment{
	{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "model-1"}}}

const (
	partThree = `"source_task_id":"@model2#3"`
	partFile  = `"source_asset_id":"split-1-model-3"`
	partWhole = `"source_task_id":"@model2"`
)

func TestAQuestionAboutAPartNamesItAndOneAnswerSettlesIt_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for _, source := range []string{partThree, partFile} {
			h := partHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(source), partHistory("换贴图", "", ""), options)
			proposed, _ := h.content(result)["proposed_source"].(map[string]any)
			if !result.NoSubmission || len(h.gateway.frozen) != 0 || !strings.Contains(result.Error, "@model2#3") || proposed["handle"] != "@model2#3" {
				t.Fatalf("%s, %s: %s", name, source, result.AgentContent)
			}
			for _, retry := range []string{partThree, partFile} {
				h := partHarness(t)
				result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(retry), partHistory("换贴图", partCall(source), "好的"), options)
				if result.NoSubmission || len(h.gateway.frozen) != 1 || !strings.Contains(string(h.gateway.frozen[0].Input), "split-1-model-3") {
					t.Fatalf("%s, %s then %s: %s", name, source, retry, result.AgentContent)
				}
			}
		}
	}
}

func TestAYesToAPartIsNoYesToTheWholeModel_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for _, other := range []string{partWhole, `"source_task_id":"@model2#2"`} {
			h := partHarness(t)
			history := partHistory("换贴图", partCall(partThree), "好的")
			first := agents.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(partCall(other))}
			command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
				Call: first, Tool: h.tool("retexture_model"), History: history, Options: options}
			result, _ := h.execute(command)
			if !result.NoSubmission || !result.NotFailure || len(h.gateway.frozen) != 0 || !strings.Contains(result.Error, "@model2#3") {
				t.Fatalf("%s, %s: %s", name, other, result.AgentContent)
			}
			// Insisting is a switch the person has not agreed to: they are asked.
			command.EarlierCalls = []chat.ToolCall{{ID: first.ID, Name: first.Name, Arguments: first.Arguments}}
			command.Call.ID = round1Of
			result, _ = h.execute(command)
			if !result.NoSubmission || len(h.gateway.frozen) != 0 || h.content(result)["source_confirmation_required"] != true {
				t.Fatalf("%s, %s insisted: %s", name, other, result.AgentContent)
			}
		}
	}
}

func TestAPartThePersonWroteIsNotTheWholeModel_1466(t *testing.T) {
	t.Parallel()
	run := func(text, source string) (chat.ToolResult, *processingHarness) {
		h := partHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(source), partHistory(text, "", ""), chat.TurnOptions{})
		return result, h
	}
	for text, source := range map[string]string{"给 @model2#3 换贴图": partWhole, "给@model2#3换贴图": `"source_task_id":"@model2#1"`,
		"给 @model2 #3 换贴图": partWhole, "给 @model2＃3 换贴图": partWhole,
		"@model2#1 和 @model2#3 都换贴图": `"source_task_id":"@model2#2"`} {
		if result, h := run(text, source); !result.NoSubmission || !result.NotFailure || len(h.gateway.frozen) != 0 || !strings.Contains(result.Error, "@model2#3") {
			t.Errorf("%q with %s: %s", text, source, result.AgentContent)
		}
	}
	for text, source := range map[string]string{"给 @model2#3 换贴图": partThree, "@model2#1 和 @model2#3 都换贴图": partThree,
		"参考 @model2#3，给整个 @model2 换贴图": partWhole, "给 @model2 换贴图": partThree} {
		if result, _ := run(text, source); result.NoSubmission {
			t.Errorf("%q with %s: %s", text, source, result.AgentContent)
		}
	}
}

func TestACallHandedBackOrWithoutASourceIsNoQuestionAboutTheWholeModel_1466(t *testing.T) {
	t.Parallel()
	whole := chat.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(partCall(partWhole))}
	three := chat.ToolCall{ID: round1Of, Name: "retexture_model", Arguments: []byte(partCall(partThree))}
	ran, file := three, three
	ran.TaskID = "made-1"
	file.TaskID, file.Arguments = "made-1", []byte(partCall(partFile))
	unnamed := chat.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(`{"offering_id":"meshy/processing/retexture","prompt":"mossy"}`)}
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for before, calls := range map[string][]chat.ToolCall{"corrected and run": {whole, ran}, "corrected with the file": {whole, file},
			"corrected, then a card": {whole, three}, "no source": {unnamed}} {
			history := append(partHistory("给 @model2#3 换贴图", "", ""), chat.Message{Role: "assistant", Content: "@model2#3 好了吗？", ToolCalls: calls},
				chat.Message{Role: "user", Content: "好的，颜色深一点"})
			h := partHarness(t)
			if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partWhole), history, options); !result.NoSubmission || len(h.gateway.frozen) != 0 {
				t.Errorf("%s, %s: the whole model ran: %s", name, before, result.AgentContent)
			}
			if before == "no source" {
				h := partHarness(t)
				if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partThree), history, options); result.NoSubmission {
					t.Errorf("%s, %s: asked again about the part: %s", name, before, result.AgentContent)
				}
			}
		}
	}
}

func TestACardsAnswerKeepsThePart_1466(t *testing.T) {
	t.Parallel()
	for _, refused := range []string{partCall(partThree), ""} {
		history := partHistory("给 @model2#3 换贴图", refused, "用 Meshy")
		if refused == "" {
			history = append(history, chat.Message{Role: "assistant", Content: "用哪个服务？"}, chat.Message{Role: "user", Content: "用 Meshy"})
		}
		for source, back := range map[string]bool{partWhole: true, partThree: false} {
			h := partHarness(t)
			result, _ := h.execute(chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
				Call: agents.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(partCall(source))},
				Tool: h.tool("retexture_model"), History: history, ChoiceScope: &chat.ChoiceScope{ChoiceID: "card", OptionID: "a", OptionLabel: "用 Meshy"}})
			// The scope has no price, so the right call waits for the person's approval.
			if strings.Contains(result.Error, "@model2#3") != back || !back && result.Error != "" {
				t.Errorf("refused %q, %s: %+v", refused, source, result)
			}
		}
	}
}

func TestTheModelNamedByItsVersionIsTheWholeModel_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		h := partHarness(t)
		h.executor.SetModelVersions(func(context.Context, generation.OwnerID, string) (map[generation.TaskID]int, error) {
			return map[generation.TaskID]int{"model-1": 1, "split-1": 2}, nil
		})
		history := partHistory("换贴图", partCall(partThree), "给 3D v2 换")
		if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partWhole), history, options); result.NoSubmission {
			t.Errorf("%s: %s %s", name, result.Error, result.AgentContent)
		}
	}
}

func TestAFreeStepOnThePartKeepsTheAnswer_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for file, asks := range map[string]bool{"split-1-model-3": false, "split-1-model-2": true} {
			h := newProcessingHarness(t, "auto", func(*processingHarness) []generation.Task {
				made := savedGLBTask("made-1")
				made.Offering.Parameters = []generation.Parameter{{Name: "source_asset_id", Type: "asset", Semantic: schema.SemanticSourceAsset}}
				made.Input = []byte(`{"source_asset_id":"` + file + `"}`)
				return []generation.Task{savedGLBTask("model-1"), splitTask("split-1", partsManifestJSON(t)), made}
			})
			h.nothingSelected = true
			turn := chat.Message{Role: "assistant", ToolCalls: []chat.ToolCall{{ID: round0Of, Name: "process_model", TaskID: "made-1"}}}
			result, _ := h.runInReply("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"made-1"`),
				partHistory("换贴图", partCall(partThree), "好的"), turn, options)
			if result.NoSubmission != asks || asks && !strings.Contains(result.Error, "@model2#2") {
				t.Errorf("%s, %s: %s", name, file, result.AgentContent)
			}
		}
	}
}

func TestACallTheAgentGaveUpAfterACorrectionKeepsThePart_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for _, wrong := range []string{partWhole, `"source_task_id":"@model2#2"`} {
			// The Agent was handed the call back and only wrote text; the yes is
			// about the part the person wrote.
			history := partHistory("给 @model2#3 换贴图", partCall(wrong), "好的")
			h := partHarness(t)
			if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partThree), history, options); result.NoSubmission {
				t.Errorf("%s, %s: asked again about the part: %s", name, wrong, result.AgentContent)
			}
			h = partHarness(t)
			first := agents.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(partCall(wrong))}
			command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
				Call: first, Tool: h.tool("retexture_model"), History: history, Options: options}
			if result, _ := h.execute(command); !result.NoSubmission || !strings.Contains(result.Error, "@model2#3") {
				t.Errorf("%s, %s: ran: %s", name, wrong, result.AgentContent)
			}
			command.EarlierCalls = []chat.ToolCall{{ID: first.ID, Name: first.Name, Arguments: first.Arguments}}
			command.Call.ID = round1Of
			if result, _ := h.execute(command); len(h.gateway.frozen) != 0 || h.content(result)["source_confirmation_required"] != true {
				t.Errorf("%s, %s insisted: %s", name, wrong, result.AgentContent)
			}
			// A yes to that question settles what it asked about.
			again := first
			again.ID = round1Of
			asked := chat.Message{Role: "assistant", Content: "要改用它吗？", ToolCalls: []chat.ToolCall{
				{ID: first.ID, Name: first.Name, Arguments: first.Arguments}, {ID: again.ID, Name: again.Name, Arguments: again.Arguments}}}
			h = partHarness(t)
			if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(wrong),
				append(history, asked, chat.Message{Role: "user", Content: "可以"}), options); result.NoSubmission {
				t.Errorf("%s, %s: asked twice: %s", name, wrong, result.AgentContent)
			}
		}
	}
}

func TestAStepThatRanBesideAQuestionKeepsItsAnswer_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		ran := chat.ToolCall{ID: reply753 + "_tool_0", Name: "retexture_model", TaskID: "made-1", Arguments: []byte(partCall(partWhole))}
		asked := chat.ToolCall{ID: reply753 + "_tool_1", Name: "retexture_model", Arguments: []byte(partCall(partWhole))}
		history := append(partHistory("换贴图", "", ""), chat.Message{Role: "assistant", Content: "用 @model2 吗？", ToolCalls: []chat.ToolCall{ran, asked}},
			chat.Message{Role: "user", Content: "好的"})
		h := partHarness(t)
		if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partWhole), history, options); result.NoSubmission {
			t.Errorf("%s: asked twice: %s", name, result.AgentContent)
		}
	}
}

func TestAPlanMergeOrBranchKeepsThePartScope_1466(t *testing.T) {
	t.Parallel()
	plan := newAgentPlanHarness(t, "manual", true)
	plan.nothingSelected = true
	plan.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
	command := plan.command(`{` + partWhole + `,"steps":[{"capability":"remesh","parameters":{"target_polycount":20000}}]}`)
	command.Call.ID, command.History = round0Of, partHistory("给 @model2#3 减面", "", "")
	result, _ := plan.execute(command)
	if !result.NoSubmission || !strings.Contains(result.Error, "@model2#3") {
		t.Errorf("a plan on the whole model was made: %+v", result)
	}
	command.Call.Arguments = []byte(strings.Replace(string(command.Call.Arguments), "@model2", "@model2#3", 1))
	first, _ := plan.execute(command)
	id, _ := plan.content(first)["plan_id"].(string)
	if first.Error != "" || id == "" || plan.get(id).SourceAssetID != "split-1-model-3" {
		t.Fatalf("the plan on the part: %+v", first)
	}
	// A stored plan is read back whatever the check would say today.
	command.History = partHistory("给 @model2#1 减面", "", "")
	if again, _ := plan.execute(command); plan.content(again)["plan_id"] != id {
		t.Errorf("replay: %+v", again)
	}

	h := partHarness(t)
	result, _ = h.runWith("owner-a", "session-a", "process_model", `{"step":"model-merge","source_assets":["split-1-model-1","split-1-model-3"]}`,
		partHistory("把 @model2#1 和 @model2#3 合并", "", ""), chat.TurnOptions{})
	if strings.Contains(result.Error, "@model2") {
		t.Errorf("a merge of parts was handed back: %+v", result)
	}

	for source, back := range map[string]bool{partWhole: true, partThree: false} {
		h := partHarness(t)
		h.gateway.branchRefs = map[string]map[generation.TaskID]bool{"session-a": {"model-1": true, "split-1": true}}
		for id, task := range h.gateway.tasks {
			task.SessionID = "parent" // The branch reads its ancestor's models.
			h.gateway.tasks[id] = task
		}
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(source), partHistory("换贴图", partCall(partThree), "好的"), chat.TurnOptions{})
		if result.NoSubmission != back || back && !strings.Contains(result.Error, "@model2#3") {
			t.Errorf("branch, %s: %+v", source, result)
		}
	}
}

func TestAColourOrATagAfterAModelIsNoPart_1466(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"给 @model2 #8b4513 的贴图", "给 @model2 #336699 的贴图", "@model2 #3D打印 换贴图"} {
		h := partHarness(t)
		if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partWhole), partHistory(text, "", ""), chat.TurnOptions{}); result.NoSubmission {
			t.Errorf("%q: %s %s", text, result.Error, result.AgentContent)
		}
	}
}

func TestPartsListedAfterOneHandleAreAllMeant_1466(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"给 @model2#1 和 #3 换贴图", "@model2#1、#3 换贴图", "retexture @model2 #1, #2 and #3"} {
		for source, back := range map[string]bool{partThree: false, partWhole: true} {
			h := partHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(source), partHistory(text, "", ""), chat.TurnOptions{})
			if result.NoSubmission != back || back && !strings.Contains(result.Error, "@model2#3") {
				t.Errorf("%q, %s: %s %s", text, source, result.Error, result.AgentContent)
			}
		}
	}
}

// The Agent called without a source, was refused, and asked about the part in
// its own words: the yes is about that part.
func TestAPartOfferedInTheReplysTextIsNotTheWholeModel_1466(t *testing.T) {
	t.Parallel()
	unnamed := `{"offering_id":"meshy/processing/retexture","prompt":"mossy"}`
	for offer, wholeRuns := range map[string]bool{"要给 @model2#3 换贴图吗？": false, "要给 @model2 换贴图吗？": true} {
		history := partHistory("换贴图", "", "")
		history = append(history, chat.Message{Role: "assistant", Content: offer,
			ToolCalls: []chat.ToolCall{{ID: "earlier", Name: "retexture_model", Arguments: []byte(unnamed)}}}, chat.Message{Role: "user", Content: "好的"})
		for source, runs := range map[string]bool{partWhole: wholeRuns, partThree: !wholeRuns} {
			h := partHarness(t)
			first := agents.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(partCall(source))}
			command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
				Call: first, Tool: h.tool("retexture_model"), History: history}
			result, _ := h.execute(command)
			if result.NoSubmission == runs {
				t.Errorf("%q, %s: %s %s", offer, source, result.Error, result.AgentContent)
			}
			if runs || source != partWhole {
				continue
			}
			command.EarlierCalls = []chat.ToolCall{{ID: first.ID, Name: first.Name, Arguments: first.Arguments}}
			command.Call.ID = round1Of
			if result, _ = h.execute(command); len(h.gateway.frozen) != 0 || h.content(result)["source_confirmation_required"] != true {
				t.Errorf("%q insisted: %s", offer, result.AgentContent)
			}
		}
	}
}

// An option may write the part in its description only: the answer carries the label.
func TestAPickedOptionForAPartIsNotTheWholeModel_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for source, back := range map[string]bool{partWhole: true, `"source_task_id":"@model2#2"`: true, partThree: false} {
			for _, written := range []string{"@model2#3", "3D v2#3"} {
				h := partHarness(t)
				repo, err := sqlitetest.Open(h.databasePath)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = repo.Close() })
				h.config.Choices = repo
				if h.executor, err = generationtool.New(h.config); err != nil {
					t.Fatal(err)
				}
				nameVersions(h)
				now := time.Now().UTC()
				if _, err := repo.InsertMessageIfAbsent(context.Background(), "owner-a", chat.Message{ID: "turn-0", SessionID: "session-a",
					Role: "assistant", Content: "reply", CreatedAt: now}, now); err != nil {
					t.Fatal(err)
				}
				card, err := repo.CreateChoice(context.Background(), chat.Choice{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-0",
					CallID: "ask", Kind: "next_step", Options: []chat.ChoiceOption{{ID: "a", Label: "换贴图", Description: "只换 " + written}}, CreatedAt: now})
				if err != nil {
					t.Fatal(err)
				}
				first := agents.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(partCall(source))}
				command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a", Options: options, Call: first,
					Tool: h.tool("retexture_model"), History: partHistory("选择：换贴图", "", ""),
					ChoiceScope: &chat.ChoiceScope{ChoiceID: card.ID, OptionID: "a", OptionLabel: "换贴图"}}
				result, _ := h.execute(command)
				// The scope has no price, so the right call waits for the person's approval.
				if strings.Contains(result.Error, "@model2#3") != back || !back && result.Error != "" {
					t.Errorf("%s, %s: %+v", name, source, result)
				}
				if !back {
					continue
				}
				command.EarlierCalls = []chat.ToolCall{{ID: first.ID, Name: first.Name, Arguments: first.Arguments}}
				command.Call.ID = round1Of
				if result, _ = h.execute(command); len(h.gateway.frozen) != 0 || h.content(result)["source_confirmation_required"] != true {
					t.Errorf("%s, %s insisted: %+v", name, source, result)
				}
			}
		}
	}
}

// Whatever name the question gives the part, a call with it works, and the
// question describes the file of that part.
func TestTheProposedNameOfAPartCanBeCalled_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for _, handle := range []string{"@model2", ""} {
			history := func(refused string) []chat.Message {
				history := partHistory("换贴图", refused, "好的")
				if handle == "" {
					history[0].Attachments = history[0].Attachments[:1]
				}
				return history
			}
			want := handle + "#3"
			if handle == "" {
				want = "split-1#3"
			}
			call := partCall(`"source_task_id":"split-1",` + partFile)
			h := partHarness(t)
			h.gateway.tasks["split-1"].Assets[2].Size = 2048
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", call, history(""), options)
			proposed, _ := h.content(result)["proposed_source"].(map[string]any)
			if proposed["handle"] != want || proposed["size"] != "2.05 KB" {
				t.Fatalf("%s, %q: %s", name, handle, result.AgentContent)
			}
			h = partHarness(t)
			result, _ = h.runWith("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"`+want+`"`), history(call), options)
			if result.NoSubmission || len(h.gateway.frozen) != 1 || !strings.Contains(string(h.gateway.frozen[0].Input), "split-1-model-3") {
				t.Fatalf("%s, %q: %s", name, handle, result.AgentContent)
			}
		}
	}
}

// The main file of a split model is its first part: a free step the reply ran on
// the whole model is still a step on the whole, which the person agreed to.
func TestAFreeStepOnTheWholeModelKeepsTheAnswer_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		h := newProcessingHarness(t, "auto", func(*processingHarness) []generation.Task {
			made := savedGLBTask("made-1")
			made.Offering.Parameters = []generation.Parameter{{Name: "source_asset_id", Type: "asset", Semantic: schema.SemanticSourceAsset}}
			made.Input = []byte(`{"source_asset_id":"split-1-model-1"}`)
			return []generation.Task{savedGLBTask("model-1"), splitTask("split-1", partsManifestJSON(t)), made}
		})
		h.nothingSelected = true
		turn := chat.Message{Role: "assistant", ToolCalls: []chat.ToolCall{{ID: round0Of, Name: "process_model", TaskID: "made-1",
			Arguments: []byte(`{"step":"format-conversion",` + partWhole + `}`)}}}
		// That file is part 1 only: paid as the whole, it is asked about first.
		if result, _ := h.runInReply("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"made-1"`),
			partHistory("给 @model2 换贴图", "", ""), turn, options); !result.NoSubmission || !strings.Contains(result.Error, "@model2#1 … @model2#3") {
			t.Errorf("%s: a free step hid the split model: %s", name, result.AgentContent)
		}
		h.withoutSplitQuestion()
		if result, _ := h.runInReply("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"made-1"`),
			partHistory("换贴图", partCall(partWhole), "好的"), turn, options); result.NoSubmission {
			t.Errorf("%s: asked twice: %s", name, result.AgentContent)
		}
	}
}

func TestTheResultNamesThePartItWorkedOn_1466(t *testing.T) {
	t.Parallel()
	h := partHarness(t)
	result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partThree), partHistory("给 @model2#3 换贴图", "", ""), chat.TurnOptions{})
	if source, _ := h.content(result)["source_model"].(map[string]any); source["handle"] != "@model2#3" {
		t.Errorf("a step: %s", result.AgentContent)
	}
	plan := newAgentPlanHarness(t, "manual", true)
	plan.nothingSelected = true
	plan.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
	command := plan.command(`{` + partThree + `,"steps":[{"capability":"remesh","parameters":{"target_polycount":20000}}]}`)
	command.History = partHistory("给 @model2#3 减面", "", "")
	result, _ = plan.execute(command)
	if source, _ := plan.content(result)["source_model"].(map[string]any); source["handle"] != "@model2#3" {
		t.Errorf("a plan: %s", result.AgentContent)
	}
}

// Only the same call made again insists: another wrong one, or one after a call
// that was refused for something else, is still handed back.
func TestOnlyTheSameCallInsists_1466(t *testing.T) {
	t.Parallel()
	for name, first := range map[string]chat.ToolCall{
		"another part": {Name: "retexture_model", Arguments: []byte(partCall(partWhole))},
		"a rebuild":    {Name: "create_model_3d", Arguments: []byte(`{"prompt":"a box"}`)},
		"a bad name":   {Name: "retexture_model", Arguments: []byte(partCall(partWhole + `,"bogus":1`))},
	} {
		h := partHarness(t)
		command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
			Call: agents.ToolCall{ID: round0Of, Name: first.Name, Arguments: first.Arguments}, Tool: h.tool(first.Name),
			History: partHistory("给 @model2#3 换贴图", "", "")}
		result, _ := h.execute(command)
		if !result.NoSubmission || !strings.Contains(result.Error, "@model2#3") {
			t.Fatalf("%s: the first call: %s", name, result.Error)
		}
		if name == "a bad name" {
			continue
		}
		wrong := partCall(`"source_task_id":"@model2#1"`)
		first.ID = round0Of
		command.EarlierCalls = []chat.ToolCall{first}
		command.Call = agents.ToolCall{ID: round1Of, Name: "retexture_model", Arguments: []byte(wrong)}
		command.Tool = h.tool("retexture_model")
		if result, _ = h.execute(command); !result.NoSubmission || len(h.gateway.frozen) != 0 || !strings.Contains(result.Error, "@model2#3") {
			t.Errorf("%s: part 1 ran: %s", name, result.AgentContent)
		}
	}
	plan := newAgentPlanHarness(t, "manual", true)
	plan.nothingSelected = true
	plan.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
	command := plan.command(`{` + partWhole + `,"steps":[]}`)
	command.Call.ID, command.History = round0Of, partHistory("给 @model2#3 减面", "", "")
	if result, _ := plan.execute(command); !strings.Contains(result.Error, "@model2#3") {
		t.Errorf("a plan without steps: %s", result.Error)
	}
}

func TestAPartWrittenAfterTheVersionIsNotTheWholeModel_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for text, wholeBack := range map[string]bool{"给 3D v2#3 换贴图": true, "给 3Dv2 #3 换贴图": true, "给 3D v2 换贴图": false} {
			for source, back := range map[string]bool{partWhole: wholeBack, partThree: false} {
				h := partHarness(t)
				h.executor.SetModelVersions(func(context.Context, generation.OwnerID, string) (map[generation.TaskID]int, error) {
					return map[generation.TaskID]int{"model-1": 1, "split-1": 2}, nil
				})
				result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(source), partHistory(text, "", ""), options)
				if result.NoSubmission != back || back && !strings.Contains(result.Error, "@model2#3") {
					t.Errorf("%s, %q, %s: %s %s", name, text, source, result.Error, result.AgentContent)
				}
			}
		}
	}
}

func TestAQuestionAboutTheServiceNamesThePart_1466(t *testing.T) {
	t.Parallel()
	for source, want := range map[string]string{partThree: "@model2#3", partFile: "@model2#3", partWhole: "@model2"} {
		h := partHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(source), partHistory("用 Hyper3D 换贴图", "", ""), chat.TurnOptions{})
		view, _ := h.content(result)["source"].(map[string]any)
		if h.content(result)["service_confirmation_required"] != true || view["handle"] != want || !strings.Contains(result.Error, "on "+want+" ") {
			t.Errorf("%s: %s", source, result.AgentContent)
		}
	}
}

// "#2" after a model without parts is something else: the step runs as before.
func TestANumberAfterAModelWithoutPartsIsNoPart_1466(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]chat.TurnOptions{"another selected": partOtherSelected, "nothing selected": {}} {
		for _, call := range []string{partCall(partWhole), `{"offering_id":"meshy/processing/retexture","prompt":"mossy"}`} {
			h := partHarness(t)
			h.gateway.tasks["split-1"] = savedGLBTask("split-1")
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", call, partHistory("给 @model2 #2 号配色换贴图", "", ""), options)
			if source, _ := h.content(result)["source_model"].(map[string]any); result.NoSubmission || source["handle"] != "@model2" {
				t.Errorf("%s, %s: %s %s", name, call, result.Error, result.AgentContent)
			}
		}
	}
}

// A service takes one file, so a paid step never runs on a whole split model:
// it would be paid as the whole and change the first part only.
func TestAPaidStepOnAWholeSplitModelAsksForThePart_1466(t *testing.T) {
	t.Parallel()
	selected := chat.TurnOptions{Selection: []chat.Attachment{
		{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "split-1", AssetID: "split-1-model-1"}}}
	for name, options := range map[string]chat.TurnOptions{"selected": selected, "another selected": partOtherSelected, "nothing selected": {}} {
		h := splitHarness(t)
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partWhole), partHistory("给 @model2 换贴图", "", ""), options)
		if !result.NoSubmission || !result.NotFailure || len(h.gateway.frozen) != 0 || !strings.Contains(result.Error, "@model2#1 … @model2#3") {
			t.Fatalf("%s: %s", name, result.AgentContent)
		}
		for answer, runs := range map[string]bool{"3 号": true, "@model2#3": true, "13 号": name == "selected"} {
			h := splitHarness(t)
			result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partThree), partHistory("换贴图", partCall(partWhole), answer), options)
			if result.NoSubmission == runs {
				t.Errorf("%s, answer %q: %s", name, answer, result.AgentContent)
			}
		}
		h = splitHarness(t)
		// Saying yes again does not run it on the first part either.
		if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(partWhole), partHistory("换贴图", partCall(partWhole), "好的"), options); !result.NoSubmission || len(h.gateway.frozen) != 0 {
			t.Errorf("%s: a yes ran the whole split model: %s", name, result.AgentContent)
		}
	}
	// Split in this very reply, the model is still a split one.
	h := newProcessingHarness(t, "auto", func(*processingHarness) []generation.Task {
		split := splitTask("split-1", partsManifestJSON(t))
		split.Offering.Parameters = []generation.Parameter{{Name: "source_asset", Type: "asset", Semantic: schema.SemanticSourceAsset}}
		split.Input = []byte(`{"source_asset":"model-1-glb"}`)
		return []generation.Task{savedGLBTask("model-1"), split}
	})
	turn := chat.Message{Role: "assistant", ToolCalls: []chat.ToolCall{{ID: round0Of, Name: "process_model", TaskID: "split-1",
		Arguments: []byte(`{"step":"model-split","source_task_id":"@model1"}`)}}}
	if result, _ := h.runInReply("owner-a", "session-a", "retexture_model", partCall(partWhole),
		partHistory("拆开 @model1 再换贴图", "", ""), turn, chat.TurnOptions{}); !strings.Contains(result.Error, "@model2#1 … @model2#3") {
		t.Errorf("split in this reply: %s %s", result.Error, result.AgentContent)
	}
	// With several services too: a card or a question about the whole would lead nowhere.
	for _, text := range []string{"给 @model2 换贴图", "换贴图"} {
		h := splitHarness(t)
		repo, err := sqlitetest.Open(h.databasePath)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = repo.Close() })
		h.config.Choices = repo
		if h.executor, err = generationtool.New(h.config); err != nil {
			t.Fatal(err)
		}
		result, _ := h.runWith("owner-a", "session-a", "retexture_model", `{"prompt":"mossy",`+partWhole+`}`, partHistory(text, "", ""), chat.TurnOptions{})
		if !strings.Contains(result.Error, "@model2#1 … @model2#3") {
			t.Errorf("%q without a service: %s %s", text, result.Error, result.AgentContent)
		}
	}
	h = splitHarness(t)
	if result, _ := h.runWith("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"@model1"`), partHistory("给 @model1 换贴图", "", ""), chat.TurnOptions{}); result.NoSubmission {
		t.Errorf("an ordinary model was refused: %s", result.AgentContent)
	}
	plan := newAgentPlanHarness(t, "manual", true)
	plan.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
	for _, source := range []string{"split-1", "split-1#3"} { // In this order: a stored plan is read back.
		refused := source == "split-1"
		result, err := plan.executor.Execute(context.Background(), plan.command(`{"source_task_id":"`+source+`","steps":[{"capability":"remesh","parameters":{"target_polycount":20000}}]}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(result.Error, "split-1#1 … split-1#3") != refused {
			t.Errorf("plan on %s: %q %s", source, result.Error, result.AgentContent)
		}
	}
}

// Asked about some parts, the person picks another one by its number: that is
// their answer, neither a wrong call nor a reason to ask again.
func TestAnAnswerMayPickAnotherPart_1466(t *testing.T) {
	t.Parallel()
	two := `"source_task_id":"@model2#2"`
	unnamed := `{"offering_id":"meshy/processing/retexture","prompt":"mossy"}`
	for name, test := range map[string]struct {
		refused, offer string
		options        chat.TurnOptions
	}{
		"one part, nothing selected": {partCall(partThree), "用 @model2#3 吗？", chat.TurnOptions{}},
		"one part, another selected": {partCall(partThree), "用 @model2#3 吗？", partOtherSelected},
		"a range in the reply":       {unnamed, "加工哪个部件：@model2#1 到 @model2#3？", chat.TurnOptions{}},
	} {
		for answer, runs := range map[string]bool{"2 号": true, "不，用 #2": true, "part 2.": true, "Part2": true, "好的，2D 风格": false, "好的，做 2 个版本": false, "好的，v2 的颜色": false, "好的，2 天后给我": false, "好的，第 2 张图": false, "好的，2k": false} {
			history := partHistory("换贴图", test.refused, answer)
			history[2].Content = test.offer
			h := partHarness(t)
			first := agents.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(partCall(two))}
			result, _ := h.execute(chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
				Call: first, Tool: h.tool("retexture_model"), History: history, Options: test.options})
			if result.NoSubmission == runs {
				t.Errorf("%s, %q: %s %s", name, answer, result.Error, result.AgentContent)
			}
		}
	}
}

func nameVersions(h *processingHarness) {
	h.executor.SetModelVersions(func(context.Context, generation.OwnerID, string) (map[generation.TaskID]int, error) {
		return map[generation.TaskID]int{"model-1": 1, "split-1": 2}, nil
	})
}

// A part written after the version counts wherever one after the handle does:
// in the message before a yes, before a card, and in the Agent's own question.
func TestAPartAfterTheVersionIsKeptByTheAnswer_1466(t *testing.T) {
	t.Parallel()
	two := `"source_task_id":"@model2#2"`
	unnamed := `{"offering_id":"meshy/processing/retexture","prompt":"mossy"}`
	for name, test := range map[string]struct {
		asked, refused, offer, answer string
		card                          bool
	}{
		"a call given up":     {"给 3D v2#3 换贴图", partCall(two), "要换吗？", "好的", false},
		"a card":              {"给 3D v2#3 换贴图", unnamed, "用哪个服务？", "用 Meshy", true},
		"the Agent's words":   {"换贴图", unnamed, "要给 3D v2#3 换贴图吗？", "好的", false},
		"handle and version":  {"换贴图", unnamed, "要给 @model2#3（3D v2）换贴图吗？", "好的", false},
		"a card's own number": {"给 3D v2#3 换贴图", partCall(partThree), "用哪个方案？", "方案 2", true},
	} {
		for source, back := range map[string]bool{two: true, partWhole: true, partThree: false} {
			history := partHistory(test.asked, test.refused, test.answer)
			history[2].Content = test.offer
			h := partHarness(t)
			nameVersions(h)
			command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
				Call: agents.ToolCall{ID: round0Of, Name: "retexture_model", Arguments: []byte(partCall(source))}, Tool: h.tool("retexture_model"), History: history}
			if test.card {
				command.ChoiceScope = &chat.ChoiceScope{ChoiceID: "card", OptionID: "a", OptionLabel: test.answer}
			}
			// A card's scope has no price, so the right call waits for the person's approval.
			if result, _ := h.execute(command); strings.Contains(result.Error, "用户指的是拆分后的部件 @model2#3") != back || !back && result.Error != "" {
				t.Errorf("%s, %s: %s %s", name, source, result.Error, result.AgentContent)
			}
		}
	}
}

// A plan that splits the model and goes on with a paid step would pay for the
// first part only; free steps after the split still run.
func TestAPlanDoesNotPayForThePartOfItsOwnSplit_1466(t *testing.T) {
	t.Parallel()
	split := `{"capability":"model-split","parameters":{}}`
	for steps, refused := range map[string]bool{
		split + `,{"capability":"remesh","parameters":{"target_polycount":20000}}`:                                         true,
		split + `,{"capability":"remesh","offering_id":"meshy/processing/remesh","parameters":{"target_polycount":20000}}`: true,
		split: false,
		`{"capability":"remesh","parameters":{"target_polycount":20000}}`: false,
	} {
		plan := newAgentPlanHarness(t, "manual", true)
		result, err := plan.executor.Execute(context.Background(), plan.command(`{"source_task_id":"model-1","steps":[`+steps+`]}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(result.Error, "model-split 是拆分结果") != refused || !refused && result.Error != "" {
			t.Errorf("%s: %s %s", steps, result.Error, result.AgentContent)
		}
	}
}

// The page selects a split model with its first file, which is no choice of a
// part; another file of it is one, and is not asked about again.
func TestASelectedPartIsTheSourceOfACallWithoutOne_1466(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"", `,"source_task_id":"@selected"`} {
		for asset, runs := range map[string]bool{"split-1-model-1": false, "split-1-model-3": true} {
			for text, names := range map[string]bool{"换贴图": false, "给 @model2 换贴图": true} {
				if names && source != "" {
					continue
				}
				h := splitHarness(t)
				options := chat.TurnOptions{Selection: []chat.Attachment{{Handle: "@model2", Kind: chat.AttachmentKindModel,
					Role: chat.AttachmentRoleGenerated, TaskID: "split-1", AssetID: asset}}}
				result, _ := h.runWith("owner-a", "session-a", "retexture_model",
					`{"offering_id":"meshy/processing/retexture","prompt":"mossy"`+source+`}`, partHistory(text, "", ""), options)
				if want := runs && !names; result.NoSubmission == want {
					t.Errorf("%s %q %q: %s", asset, source, text, result.AgentContent)
				} else if want && !strings.Contains(string(h.gateway.frozen[0].Input), asset) {
					t.Errorf("%s %q: another file was used: %s", asset, source, h.gateway.frozen[0].Input)
				}
			}
		}
	}
}

// A call handed back for its part, or for making a new model, is no yes to the
// wrong picture of the next one; the same call made again runs.
func TestAnotherCorrectionDoesNotExcuseAWrongPicture_1466(t *testing.T) {
	t.Parallel()
	arguments := func(source string) []byte {
		return []byte(`{"offering_id":"meshy/processing/retexture","reference_handles":["@img1"],` + source + `}`)
	}
	for name, earlier := range map[string]chat.ToolCall{
		"the whole model": {ID: round0Of, Name: "retexture_model", Arguments: arguments(partWhole)},
		"a new model":     {ID: round0Of, Name: "create_model_3d", Arguments: []byte(`{"prompt":"a box"}`)},
	} {
		h := partHarness(t)
		history := partHistory("照 @img2 给 @model2#3 换贴图", "", "")
		history[0].Attachments = append(history[0].Attachments,
			chat.Attachment{Handle: "@img1", Kind: chat.AttachmentKindImage, URL: "/api/v1/assets/a1"},
			chat.Attachment{Handle: "@img2", Kind: chat.AttachmentKindImage, URL: "/api/v1/assets/a2"})
		command := chat.ToolCommand{OwnerID: "owner-a", SessionID: "session-a", AssistantMessageID: "turn-a",
			Call: agents.ToolCall{ID: round0Of, Name: earlier.Name, Arguments: earlier.Arguments}, Tool: h.tool(earlier.Name), History: history}
		if result, _ := h.execute(command); !result.NoSubmission || !strings.Contains(result.Error, "@model2") {
			t.Fatalf("%s was not handed back: %s %s", name, result.Error, result.AgentContent)
		}
		command.EarlierCalls = []chat.ToolCall{earlier}
		command.Call = agents.ToolCall{ID: round1Of, Name: "retexture_model", Arguments: arguments(partThree)}
		command.Tool = h.tool("retexture_model")
		if result, _ := h.execute(command); !result.NoSubmission || !strings.Contains(result.Error, "@img2") {
			t.Errorf("%s, then the wrong picture ran: %s %s", name, result.Error, result.AgentContent)
		}
		command.EarlierCalls = append(command.EarlierCalls, chat.ToolCall{ID: round1Of, Name: "retexture_model", Arguments: arguments(partThree)})
		command.Call.ID = strings.Replace(round1Of, "1", "2", 1)
		if result, _ := h.execute(command); strings.Contains(result.Error, "@img2") {
			t.Errorf("%s: the same call made again was handed back: %s", name, result.Error)
		}
	}
}

// A free step takes a whole split model in a plan too, though a paid service
// could run the same step; the paid one still asks which part.
func TestAFreePlanStepRunsOnAWholeSplitModel_1466(t *testing.T) {
	t.Parallel()
	for service, refused := range map[string]bool{"": false, `"offering_id":"meshy/processing/convert",`: true} {
		plan := newAgentPlanHarness(t, "manual", true)
		plan.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
		result, err := plan.executor.Execute(context.Background(),
			plan.command(`{"source_task_id":"split-1","steps":[{"capability":"format-conversion",`+service+`"parameters":{}}]}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(result.Error, "split-1#1 … split-1#3") != refused || !refused && result.Error != "" {
			t.Errorf("%q: %s %s", service, result.Error, result.AgentContent)
		}
	}
}

// A free step on the selected split model names no source; the paid step on its
// result still asks which part, unless a part was selected.
func TestAFreeStepOnTheSelectedSplitModelIsOnTheWhole_1466(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"", `,"source_task_id":"@selected"`} {
		for asset, runs := range map[string]bool{"split-1-model-1": false, "split-1-model-3": true} {
			h := newProcessingHarness(t, "auto", func(*processingHarness) []generation.Task {
				made := savedGLBTask("made-1")
				made.Offering.Parameters = []generation.Parameter{{Name: "source_asset_id", Type: "asset", Semantic: schema.SemanticSourceAsset}}
				made.Input = []byte(`{"source_asset_id":"` + asset + `"}`)
				return []generation.Task{savedGLBTask("model-1"), splitTask("split-1", partsManifestJSON(t)), made}
			})
			options := chat.TurnOptions{Selection: []chat.Attachment{{Handle: "@model2", Kind: chat.AttachmentKindModel,
				Role: chat.AttachmentRoleGenerated, TaskID: "split-1", AssetID: asset}}}
			turn := chat.Message{Role: "assistant", ToolCalls: []chat.ToolCall{{ID: round0Of, Name: "process_model", TaskID: "made-1",
				Arguments: []byte(`{"step":"format-conversion"` + source + `}`)}}}
			result, _ := h.runInReply("owner-a", "session-a", "retexture_model", partCall(`"source_task_id":"made-1"`),
				partHistory("转成 glTF 再换贴图", "", ""), turn, options)
			if result.NoSubmission == runs || !runs && !strings.Contains(result.Error, "@model2#1 … @model2#3") {
				t.Errorf("%s %q: %s %s", asset, source, result.Error, result.AgentContent)
			}
		}
	}
}

// The free plan of a whole split model asked nothing, so a revision that brings
// a paid step into it asks which part.
func TestAPaidRevisionOfAFreePlanAsksWhichPart_1466(t *testing.T) {
	t.Parallel()
	const free, paid = `{"capability":"format-conversion","parameters":{}}`, `"capability":"remesh","offering_id":"meshy/processing/remesh","parameters":{}`
	for _, test := range []struct{ name, source, steps, index, revision, asks string }{
		{"整个模型改成付费", `"split-1"`, free, "0", paid, "split-1#1 … split-1#3"},
		{"整个模型仍然免费", `"split-1"`, free, "0", `"capability":"format-conversion","offering_id":"local/static-glb/to-gltf","parameters":{}`, ""},
		{"第 3 个部件改成付费", `"split-1","source_asset_id":"split-1-model-3"`, free, "0", paid, ""},
		{"没拆分的模型改成付费", `"model-1"`, free, "0", paid, ""},
		{"计划里拆分后的一步改成付费", `"model-1"`, `{"capability":"model-split","parameters":{}},` + free, "1", paid, "#1, #2 …"},
		{"付费步骤之前改成拆分", `"model-1"`, free + `,{` + paid + `}`, "0", `"capability":"model-split","offering_id":"local/model-parts/split","parameters":{}`, "#1, #2 …"},
		{"付费步骤之后改成拆分", `"model-1"`, `{` + paid + `},` + free, "1", `"capability":"model-split","offering_id":"local/model-parts/split","parameters":{}`, ""},
	} {
		h := newAgentPlanHarness(t, "manual", true)
		h.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
		h.processingHarness.gateway.tasks["model-1"] = savedGLBTask("model-1")
		_, plan := h.propose(`{"source_task_id":` + test.source + `,"steps":[` + test.steps + `]}`)
		result, err := h.executor.ReviseProcessingPlan(context.Background(), reviseCommand(`{"plan_id":"`+plan.ID+
			`","expected_plan_version":`+jsonNumber(plan.Version)+`,"operation":"replace","step_index":`+test.index+
			`,`+test.revision+`,"reason":"换一步"}`))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.Error, test.asks) || test.asks == "" && result.Error != "" {
			t.Errorf("%s: %s %s", test.name, result.Error, result.AgentContent)
		}
		if changed := h.get(plan.ID).Version != plan.Version; changed == (test.asks != "") {
			t.Errorf("%s: plan changed = %v", test.name, changed)
		}
	}
}

// A plan on the first part stores the same file as one on the whole model. The
// person who wrote that part, or answers the question with its number, is not
// asked again.
func TestAPaidRevisionOfAFreePlanOnTheFirstPartIsAskedOnce_1466(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		text  string
		asked bool
		runs  bool
	}{
		{"@model2#1 改用付费的重拓扑", false, true}, {"改用付费的重拓扑", false, false}, {"把第 1 步改成付费的重拓扑", false, false},
		{"1 号", true, true}, {"@model2#1", true, true}, {"1 号", false, false}, {"3 号", true, false},
		{"把第 1 步改掉", true, false}, {"不要 1 号，用 3 号", true, false}, {"不要 1 号", true, false}, {"别用第 1 个部件", true, false},
		{"不要 @model2#1", true, false}, {"不要 @model2#1", false, false}, {"不要再问了，1 号", true, true},
		{"@model2#1 和 #3", true, false}, {"整个 @model2", true, false},
	} {
		h := newAgentPlanHarness(t, "manual", true)
		h.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
		_, plan := h.propose(`{"source_task_id":"split-1","source_asset_id":"split-1-model-1","steps":[{"capability":"format-conversion","parameters":{}}]}`)
		command := reviseCommand(`{"plan_id":"` + plan.ID + `","expected_plan_version":` + jsonNumber(plan.Version) +
			`,"operation":"replace","step_index":0,"capability":"remesh","offering_id":"meshy/processing/remesh","parameters":{},"reason":"换一步"}`)
		command.History = partHistory(test.text, "", "")
		if test.asked {
			command.History = append(partHistory("改用付费的重拓扑", "", ""), chat.Message{Role: "assistant", Content: "要加工哪个部件？",
				ToolCalls: []chat.ToolCall{{ID: "earlier", Name: command.Call.Name, Arguments: command.Call.Arguments}}},
				chat.Message{Role: "user", Content: test.text})
		}
		result, err := h.executor.ReviseProcessingPlan(context.Background(), command)
		if err != nil {
			t.Fatal(err)
		}
		if changed := h.get(plan.ID).Version != plan.Version; changed != test.runs || test.runs == (result.Error != "") {
			t.Errorf("%q asked=%v: plan changed = %v: %s", test.text, test.asked, changed, result.Error)
		}
	}
}

// A split that failed made no parts: its approved paid repair works on the model
// before it. One that ran did, so the repair after it asks which part.
func TestAPaidRepairOfAFailedSplitRuns_1466(t *testing.T) {
	t.Parallel()
	for _, failed := range []bool{true, false} {
		h := newAgentPlanHarness(t, "manual", true)
		h.processingHarness.gateway.tasks["model-1"] = savedGLBTask("model-1")
		ctx, repo, now := context.Background(), h.processingHarness.gateway.repo, time.Now().UTC()
		h.grants.Budgets = repo
		stored, err := repo.CreateProductionBudget(ctx, budget.ProductionBudget{ID: "pb-1466", OwnerID: "owner-a", SessionID: "session-a",
			Plan: budget.Plan{Title: "制作计划", Steps: []budget.PlanStep{{Capability: "model-split", Estimate: budget.Legacy(1)}},
				Contingencies: []budget.PlanContingency{{ID: "repair", Trigger: []string{"task_failed", "checkpoint_failed"},
					Step: budget.PlanStep{Capability: "remesh", OfferingID: "meshy/processing/remesh", Estimate: budget.Legacy(5)}}}},
			Limits: []budget.Amount{budget.Legacy(100)}, State: budget.StatePending, CreatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.DecideProductionBudget(ctx, "owner-a", stored.ID, "human-a", true, now.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		_, plan := h.propose(`{"source_task_id":"model-1","steps":[{"capability":"model-split","parameters":{}}]}`)
		plan = h.get(plan.ID)
		if failed {
			plan.State, plan.Failure = processing.Failed, processing.ReasonTaskFailed
			plan.Steps[0].State, plan.Steps[0].Failure = processing.Failed, processing.ReasonTaskFailed
		} else {
			plan.State, plan.Failure = processing.Paused, processing.ReasonCheckpointFailed
			plan.Steps[0].State, plan.Steps[0].Failure = processing.Succeeded, processing.ReasonCheckpointFailed
		}
		if err := repo.SaveProcessingPlan(ctx, plan); err != nil {
			t.Fatal(err)
		}
		result, err := h.executor.ReviseProcessingPlan(ctx, reviseCommand(`{"plan_id":"`+plan.ID+`","expected_plan_version":`+
			jsonNumber(h.get(plan.ID).Version)+`,"operation":"insert","step_index":0,"contingency_id":"repair","parameters":{"target_polycount":10000},"reason":"修复"}`))
		if err != nil {
			t.Fatal(err)
		}
		if steps := len(h.get(plan.ID).Steps); failed != (steps == 2) || failed == strings.Contains(result.Error, "#1, #2 …") {
			t.Errorf("failed=%v: %d steps: %s %s", failed, steps, result.Error, result.AgentContent)
		}
	}
}

// A free service could run the step, but the person named a paid one: the plan
// asks which part though its call names no service.
func TestAPlanStepLeftToANamedPaidServiceAsksWhichPart_1466(t *testing.T) {
	t.Parallel()
	h := newAgentPlanHarness(t, "manual", true)
	h.processingHarness.gateway.tasks["split-1"] = splitTask("split-1", partsManifestJSON(t))
	command := h.command(`{"source_task_id":"@model2","steps":[{"capability":"format-conversion","parameters":{}}]}`)
	command.History = partHistory("用 Meshy 给 @model2 转格式", "", "")
	result, err := h.executor.Execute(context.Background(), command, nil)
	if err != nil || !strings.Contains(result.Error, "@model2#1 … @model2#3") {
		t.Fatalf("%v %s %s", err, result.Error, result.AgentContent)
	}
}
