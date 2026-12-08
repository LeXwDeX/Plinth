package chat_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
)

// The shipped model3d brief is part of the system context only when the turn
// really offers a 3D tool, so a 2D-only turn does not pay for it.
func TestCraftPromptIsInjectedOnlyWhenA3DToolIsOffered(t *testing.T) {
	for scope, want := range map[string]bool{"3d": true, "auto": true, "2d": false} {
		t.Run(scope, func(t *testing.T) {
			rig := newScopeRig(t, agents.Completion{Content: "ok"})
			var craft catalog.ChatAgentCraftPrompt
			found := false
			for _, prompt := range rig.schema.Agent.CraftPrompts {
				if prompt.ID == "model3d" {
					craft, found = prompt, true
				}
			}
			if !found {
				t.Fatalf("test setup: no model3d craft prompt in %#v", rig.schema.Agent.CraftPrompts)
			}
			rig.turnDomain(t, scope, "model-3d")
			system := rig.agent.requests[0].Messages[0].Content
			wantCraft := renderedCraftText(craft)
			if got := strings.Contains(system, wantCraft); got != want {
				t.Fatalf("%s scope: craft brief present = %v, want %v", scope, got, want)
			}
			if !want {
				return
			}
			if strings.Count(system, wantCraft) != 1 {
				t.Fatalf("%s scope: craft brief appears %d times", scope, strings.Count(system, wantCraft))
			}
		})
	}
}

// #239: auto scope offers both tool sets, so when_domain keeps the 3D craft
// out of a 2D turn and the 2D craft out of a 3D turn.
func TestCraftPromptWhenDomainSeparatesTheTwoCrafts(t *testing.T) {
	prompts := map[string]string{}
	rig := newScopeRig(t, agents.Completion{Content: "ok"})
	for _, prompt := range rig.schema.Agent.CraftPrompts {
		prompts[prompt.ID] = renderedCraftText(prompt)
	}
	for _, test := range []struct {
		domain, wanted, unwanted string
	}{
		{"image", "image2d_production", "model3d"},
		{"model-3d", "model3d", "image2d_production"},
	} {
		t.Run(test.domain, func(t *testing.T) {
			rig.turnDomain(t, "auto", test.domain)
			system := rig.agent.requests[len(rig.agent.requests)-1].Messages[0].Content
			if !strings.Contains(system, prompts[test.wanted]) {
				t.Fatalf("%s turn omits the %s craft brief", test.domain, test.wanted)
			}
			if strings.Contains(system, prompts[test.unwanted]) {
				t.Fatalf("%s turn includes the %s craft brief", test.domain, test.unwanted)
			}
		})
	}
}

// The brief sits after the domain context and before the Agent scope block, so
// it is part of the craft instructions rather than a scope fact.
// renderedCraftText is what craftPrompt sends for a test rig without an
// Offering source: the knowledge placeholder becomes empty and the empty line
// it leaves is dropped (#249).
func renderedCraftText(prompt catalog.ChatAgentCraftPrompt) string {
	text := prompt.Text
	if !strings.Contains(text, "{offering_tradeoffs}") {
		return text
	}
	text = strings.ReplaceAll(text, "{offering_tradeoffs}", "")
	lines := strings.Split(text, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func TestCraftPromptSitsBetweenDomainContextAndScope(t *testing.T) {
	rig := newScopeRig(t, agents.Completion{Content: "ok"})
	rig.turn(t, "auto")
	system := rig.agent.requests[0].Messages[0].Content
	craft := ""
	for _, prompt := range rig.schema.Agent.CraftPrompts {
		if prompt.ID == "image2d_production" {
			craft = renderedCraftText(prompt)
		}
	}
	if craft == "" {
		t.Fatal("no image2d_production craft prompt")
	}
	expected := craft
	const domainContext = "Use configured 2D tools"
	start := strings.Index(system, domainContext)
	craftStart := strings.Index(system, craft)
	end := strings.Index(system, "【Agent 范围】")
	if start < 0 || craftStart < 0 || end < 0 || end < start || craftStart < start {
		t.Fatalf("domain context (%d), craft (%d) or scope block (%d) not found in order", start, craftStart, end)
	}
	segment := system[start+len(domainContext) : end]
	if !strings.Contains(segment, expected) {
		t.Fatalf("between domain context and scope = %q, want the 2D craft brief", segment)
	}
	if strings.Index(system, "【批准方式】") < end {
		t.Fatal("the approval block does not follow the scope block")
	}
}

// #751: on a 3D turn the Agent's request carries both halves of the
// ask-before-redo wording, whatever the session's approval mode: the shipped
// system prompt's pointer on the parallel-steps line and the rule in the 3D
// craft brief. Whether the model follows it is sampled on dev-test (R-751-1),
// not proved here.
func TestThe3DRedoWordingReachesA3DTurn_751(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	rig := newScopeRig(t, agents.Completion{Content: "ok"})
	// The rig replaces the system prompt with a marker; put the shipped one back.
	rig.schema.Agent.SystemPrompt = product.Application().Chat.Agent.SystemPrompt
	rig.orchestrator, err = chat.NewOrchestrator(chat.OrchestratorConfig{
		Service: rig.service, Schema: rig.schema, Model: "m", Agent: rig.agent, Tools: rig.tools,
	})
	if err != nil {
		t.Fatal(err)
	}
	rig.turnDomain(t, "auto", "model-3d")
	system := rig.agent.requests[0].Messages[0].Content
	for _, want := range []string{
		"3D 整体重做或换模型另出一版除外，见 3D 制作要领",
		"【3D 制作要领】",
		"不出批准卡时先报告自检发现并用 ask_choice 问一次",
		"只有用户本轮明确要求重做或另出一版才直接做，只说转成 3D 只算一版",
		"修补照旧直接做",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the 3D turn's system message lacks %q", want)
		}
	}
}

// #243's three-view brief has no domain gate: an auto turn in the 3D workspace
// includes it because create_model_3d_from_views is offered.
func TestThreeViewCraftIsInjectedOnAModel3DTurn(t *testing.T) {
	rig := newScopeRig(t, agents.Completion{Content: "ok"})
	rig.turnDomain(t, "auto", "model-3d")
	system := rig.agent.requests[0].Messages[0].Content
	found := false
	for _, prompt := range rig.schema.Agent.CraftPrompts {
		if prompt.ID != "three-view" {
			continue
		}
		found = true
		if !strings.Contains(system, renderedCraftText(prompt)) {
			t.Fatal("the 3D turn omits the three-view craft brief")
		}
	}
	if !found {
		t.Fatal("test setup: no three-view craft prompt")
	}
}

// #550, #548: an image-workspace turn (where a person types "四视图") carries
// the three-view routing sentence and lists the three-view and four-view
// Skills in the Skill directory; the rule itself is in the Skills' bodies.
func TestThreeViewCraftIsInjectedOnAnImageTurn(t *testing.T) {
	for _, scope := range []string{"2d", "auto"} {
		rig := newScopeRig(t, agents.Completion{Content: "ok"})
		rig.turnDomain(t, scope, "image")
		system := rig.agent.requests[0].Messages[0].Content
		found := false
		for _, prompt := range rig.schema.Agent.CraftPrompts {
			if prompt.ID != "three-view" {
				continue
			}
			found = true
			if !strings.Contains(system, renderedCraftText(prompt)) {
				t.Fatalf("%s image turn omits the three-view craft brief", scope)
			}
			for _, want := range []string{"每个视角一张独立图", "- three-view（三视图）：", "- four-view（四视图）："} {
				if !strings.Contains(system, want) {
					t.Fatalf("%s image turn lacks %q", scope, want)
				}
			}
			if strings.Contains(system, "四视图再加右侧") {
				t.Fatalf("%s image turn still carries the three-view body without use_skill", scope)
			}
		}
		if !found {
			t.Fatal("test setup: no three-view craft prompt")
		}
	}
}

// #871: the proportion card trigger for a restyle is its own craft brief that
// follows refine_image alone. A 3D workspace's auto turn offers refine_image
// (offeredInScope looks at the scope only), so the brief must reach that turn
// too; it used to sit in image2d_production, which when_domain keeps out of it.
// The brief also carries the card's format (each option's step names
// refine_image), so the turn that decides to open a card reads how.
func TestRestyleProportionBriefReachesEveryTurnThatOffersRefineImage(t *testing.T) {
	// Each turn gets its own rig: one scripted response per turn, and the
	// request read is the one this turn sent.
	systemFor := func(t *testing.T, scope, domain string) (string, string) {
		t.Helper()
		rig := newScopeRig(t, agents.Completion{Content: "ok"})
		var restyle string
		for _, prompt := range rig.schema.Agent.CraftPrompts {
			if prompt.ID == "restyle-proportion" {
				restyle = renderedCraftText(prompt)
			}
		}
		if restyle == "" || !strings.Contains(restyle, "next_step 比例卡") || !strings.Contains(restyle, "step={tool: refine_image, capability: image-to-image}") {
			t.Fatalf("test setup: no restyle-proportion craft brief with the trigger, got %q", restyle)
		}
		rig.turnDomain(t, scope, domain)
		if len(rig.agent.requests) != 1 {
			t.Fatalf("%s turn in %s sent %d model requests, want 1", scope, domain, len(rig.agent.requests))
		}
		return rig.agent.requests[0].Messages[0].Content, restyle
	}
	for _, test := range []struct{ scope, domain string }{
		{"auto", "image"},
		{"auto", "model-3d"},
		{"2d", "image"},
	} {
		t.Run(test.scope+"/"+test.domain, func(t *testing.T) {
			system, restyle := systemFor(t, test.scope, test.domain)
			if strings.Count(system, restyle) != 1 {
				t.Fatalf("%s turn in %s carries the restyle proportion brief %d times, want 1",
					test.scope, test.domain, strings.Count(system, restyle))
			}
		})
	}
	// 3d scope does not offer refine_image, so the brief is not paid for there.
	if system, restyle := systemFor(t, "3d", "model-3d"); strings.Contains(system, restyle) {
		t.Fatal("a 3d-scope turn, which offers no refine_image, carries the restyle proportion brief")
	}
}
