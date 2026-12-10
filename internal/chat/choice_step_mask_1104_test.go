package chat_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1104 (review of the first fix): the mask test of a quote follows the tool
// that runs the step. A direction-card step names its tool, so a tool whose
// selection_mask is "ignore" (create_concept_sketch) is quoted on the person's
// locked model even on a turn with a frozen mask, because the execution does
// not bind the mask there; a tool that binds it (refine_image) is still
// narrowed to a mask-capable Offering.

const (
	maskStepPlain  = "vendor/plain/image-to-image"
	maskStepMasked = "vendor/masked/image-to-image"
)

func openMaskStepService(t *testing.T) (*chat.Service, context.Context) {
	t.Helper()
	ctx := context.Background()
	repository, err := sqlitetest.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	now := time.Now().UTC()
	if _, err := repository.CreateSession(ctx, chat.Session{
		ID: "session-a", OwnerID: "owner-a", OwnerName: "A", Title: "a", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	seedReplies(t, repository, "owner-a", "session-a", "turn-1")
	service := newChatServiceWith(t, repository, func(config *chat.ServiceConfig) {
		config.ChoiceKinds = []catalog.ChatChoiceKindSchema{oneStepNextStepKind()}
		config.ChoiceMaxOptions = 8
		config.HarnessOperations = nextStepOperations()
		config.ChoiceStepTools = map[string][]string{
			"refine_image":          {"image-to-image", "text-to-image"},
			"create_concept_sketch": {"image-to-image", "text-to-image"},
		}
		config.ChoiceStepMaskTools = map[string]bool{"refine_image": true}
	})
	service.SetChoices(repository, 20)
	offerings := maskQuoteOfferings()
	service.SetProductionPlans(chat.ProductionPlanPolicy{
		Budget:    shippedBudgetSchema(t),
		Offerings: func() []generation.Offering { return offerings },
		Store:     promptBudgetStore{},
	})
	return service, ctx
}

func askMaskStep(t *testing.T, tool string) chat.ToolResult {
	t.Helper()
	service, ctx := openMaskStepService(t)
	command := oneStepCommand("turn-1")
	// A canvas turn with a frozen mask, and the person locked the model that
	// cannot bind it.
	command.Options = chat.TurnOptions{
		CreativeDomain:     string(generation.DomainImage),
		ExplicitModelImage: maskStepPlain,
		SelectionMask:      &chat.SelectionMask{MaskAssetID: "mask"},
	}
	result, err := service.AskChoice(ctx, command, oneStepNextStepKind(), chat.AskChoiceArguments{
		Kind: "next_step", Options: []chat.ChoiceOptionInput{
			{ID: "step", Label: "画一版", Steps: []chat.ChoiceStep{{Tool: tool, Capability: "image-to-image"}}},
			{ID: "other", Label: "不画"},
		}})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestAChoiceStepOfAToolThatIgnoresTheMaskKeepsTheLockedModel1104(t *testing.T) {
	result := askMaskStep(t, "create_concept_sketch")
	if result.Error != "" {
		t.Fatalf("create_concept_sketch ignores the mask, so its step is quoted on the locked model: %+v", result)
	}
	var opened struct {
		Options []struct {
			EstimatedCredits int `json:"estimated_credits"`
		} `json:"options"`
	}
	if err := json.Unmarshal([]byte(result.AgentContent), &opened); err != nil || len(opened.Options) != 2 ||
		opened.Options[0].EstimatedCredits != 3 {
		t.Fatalf("the quote is the locked plain model's 3 credits: %s %v", result.AgentContent, err)
	}
}

func TestAChoiceStepOfAToolThatBindsTheMaskStaysNarrowed1104(t *testing.T) {
	result := askMaskStep(t, "refine_image")
	if !strings.Contains(result.Error, "selection mask") {
		t.Fatalf("refine_image binds the mask, so the locked model that cannot bind it is refused: %+v", result)
	}
}
