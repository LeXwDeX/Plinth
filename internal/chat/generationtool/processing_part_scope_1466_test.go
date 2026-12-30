package generationtool_test

import (
	"context"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #1466: a paid step agreed for one part of a split model never runs on the
// whole model or on another part, and one answer about a part is enough.

func partHarness(t *testing.T) *processingHarness {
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
