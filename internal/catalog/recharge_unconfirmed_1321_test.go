package catalog_test

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1321: the four texts for a repeat of a step whose earlier attempt only may
// have been charged are optional, so a custom Catalog written before them still
// starts; the two that name the earlier Task must carry {task_id}.
func TestUnconfirmedRechargeTextsAreOptionalAndNameTheTask(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("default_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	const agentField, mcpField = "consent_recharge_unconfirmed_content", "needs_person_unconfirmed"
	load := func(change func(agent, mcp, content, english, fields map[string]any, coverage *[]any)) error {
		var document map[string]any
		if err := json.Unmarshal(raw, &document); err != nil {
			t.Fatal(err)
		}
		at := func(node map[string]any, path ...string) map[string]any {
			for _, key := range path {
				node = node[key].(map[string]any)
			}
			return node
		}
		application := at(document, "application")
		localization := at(application, "localization")
		coverage := localization["coverage"].([]any)
		change(at(application, "chat", "agent"), at(application, "mcp_public", "messages"), at(application, "content", "messages"),
			at(localization, "bundles", "en", "messages"), at(localization, "bundles", "en", "fields"), &coverage)
		localization["coverage"] = coverage
		changed, err := json.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		_, err = catalog.Load(bytes.NewReader(changed))
		return err
	}
	if err := load(func(agent, mcp, content, english, fields map[string]any, coverage *[]any) {
		delete(agent, agentField)
		delete(mcp, mcpField)
		delete(fields, "chat.agent."+agentField)
		delete(fields, "mcp_public.messages."+mcpField)
		for _, key := range []string{"ui.studio.approval.card.recharge_unconfirmed_notice", "ui.studio.three_view.recharge_unconfirmed_hint"} {
			if content[key] == nil || english[key] == nil {
				t.Errorf("the default Catalog lacks %s in one language", key)
			}
			delete(content, key)
			delete(english, key)
		}
		*coverage = slices.DeleteFunc(*coverage, func(path any) bool { return path == "chat.agent."+agentField })
	}); err != nil {
		t.Fatalf("a Catalog without the new texts does not start: %v", err)
	}
	for _, field := range []string{agentField, mcpField} {
		err := load(func(agent, mcp, _, _, fields map[string]any, _ *[]any) {
			if field == agentField {
				agent[field], fields["chat.agent."+field] = "wait", "wait"
			} else {
				mcp[field], fields["mcp_public.messages."+field] = "wait", "wait"
			}
		})
		if err == nil || !strings.Contains(err.Error(), "{task_id}") {
			t.Errorf("%s without {task_id}: %v", field, err)
		}
	}
}
