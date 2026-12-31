package generationtool_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite"
	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #839: whoever generated the model rigs it. A processing step the Schema
// lists in source_provider_first keeps only the services of the source's own
// provider; with none, nothing is submitted and one explanation card offers
// the other services, answered in one step.

const (
	rigMeshy  = "meshy/processing/rigging"
	rigTripo  = "tripo/processing/rigging"
	rigTripo3 = "tripo/processing/rigging-v3"
	rigRodin  = "hyper3d/rigging/rodin-task"
)

// sourceFrom is a finished model of the session made by the named catalog
// Offering: a 1 MiB GLB saved model file.
func sourceFrom(h *processingHarness, id, offeringID string) generation.Task {
	offering, ok := h.gateway.product.Get(generation.OfferingID(offeringID))
	if !ok {
		h.t.Fatalf("catalog has no Offering %s", offeringID)
	}
	task := modelTask(id, "owner-a", "session-a", offering.ProviderID, offering.Capability, "glb")
	task.Offering = offering
	task.Assets[0].MediaType, task.Assets[0].Size = "model/gltf-binary", 1<<20
	return task
}

func sourceProviderHarness(t *testing.T, mode string) (*processingHarness, *sqlite.Repository) {
	h := newProcessingHarness(t, mode, func(h *processingHarness) []generation.Task {
		old := sourceFrom(h, "tripo-old", "tripo/tripo-v3.1-full/image-to-3d")
		old.CreatedAt = time.Now().UTC().Add(-8 * 24 * time.Hour)
		return append(meshyCatalogTasks(h),
			sourceFrom(h, "rodin-1", "hyper3d/rodin-gen-2.5/text-to-3d"),
			sourceFrom(h, "tripo-full", "tripo/tripo-v3.1-full/image-to-3d"),
			sourceFrom(h, "tripo-p2", "tripo/tripo-p2/image-to-3d"),
			sourceFrom(h, "tripo-multi", "tripo/tripo-v3.1-multiview/image-to-3d"),
			sourceFrom(h, "upload-1", "local/existing-assets/recover"),
			sourceFrom(h, "platform-1", "local/static-gltf/to-glb"),
			old)
	})
	repo, err := sqlitetest.Open(h.databasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	h.executor.SetChoices(repo)
	return h, repo
}

func (h *processingHarness) onlyCard(repo *sqlite.Repository) chat.Choice {
	h.t.Helper()
	cards := h.cards(repo)
	if len(cards) != 1 {
		h.t.Fatalf("cards = %+v", cards)
	}
	return cards[0]
}

func optionIDs(card chat.Choice) []string {
	var ids []string
	for _, option := range card.Options {
		ids = append(ids, option.ID)
	}
	return ids
}

func TestRodinModelIsRiggedByRodinWithoutAsking(t *testing.T) {
	t.Parallel()
	h, repo := sourceProviderHarness(t, "auto")
	result, _ := h.run("process_model", `{"step":"rigging","source_task_id":"rodin-1"}`)
	if result.Error != "" || len(h.gateway.frozen) != 1 || h.gateway.frozen[0].OfferingID != rigRodin || len(h.cards(repo)) != 0 {
		t.Fatalf("a Rodin model was not rigged by Rodin: %+v frozen=%+v cards=%v", result, h.gateway.frozen, h.cards(repo))
	}
}

func TestMeshyModelIsStillRiggedByMeshy(t *testing.T) {
	t.Parallel()
	h, repo := sourceProviderHarness(t, "auto")
	result, _ := h.run("process_model", `{"step":"rigging","source_task_id":"model-1"}`)
	if result.Error != "" || len(h.gateway.frozen) != 1 || h.gateway.frozen[0].OfferingID != rigMeshy || len(h.cards(repo)) != 0 {
		t.Fatalf("a Meshy model was not rigged by Meshy: %+v frozen=%+v", result, h.gateway.frozen)
	}
}

// A Tripo v3.1 Full model keeps the choice between the two Tripo rigging
// services; Meshy is no longer on the card.
func TestTripoFullModelAsksOnlyBetweenTheTwoTripoRiggers(t *testing.T) {
	t.Parallel()
	h, repo := sourceProviderHarness(t, "auto")
	result, _ := h.run("process_model", `{"step":"rigging","source_task_id":"tripo-full"}`)
	if !result.NoSubmission || len(h.gateway.frozen) != 0 || h.content(result)["choice_required"] != true {
		t.Fatalf("result = %+v", result)
	}
	card := h.onlyCard(repo)
	if got := optionIDs(card); len(got) != 2 || got[0] != rigTripo || got[1] != rigTripo3 || !card.AllowDefault || card.Question != "" {
		t.Fatalf("card options = %v allowDefault=%v question=%q", got, card.AllowDefault, card.Question)
	}
	// "Any is fine" takes the first Tripo service, not the first of the Schema.
	result, _ = h.run("process_model", `{"step":"rigging","source_task_id":"tripo-full","use_default_offering":true}`)
	if result.Error != "" || len(h.gateway.frozen) != 1 || h.gateway.frozen[0].OfferingID != rigTripo {
		t.Fatalf("default = %+v frozen=%+v", result, h.gateway.frozen)
	}
}

// With no service of the source's provider, nothing is submitted: one
// explanation card (Schema text) offers the other services, and its option
// runs the step in one answer.
func TestNoSameProviderServiceAsksOnceInsteadOfSubmitting(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"tripo-p2", "tripo-multi", "tripo-old"} {
		t.Run(source, func(t *testing.T) {
			h, repo := sourceProviderHarness(t, "auto")
			result, _ := h.run("process_model", `{"step":"rigging","source_task_id":"`+source+`","use_default_offering":true}`)
			if !result.NoSubmission || result.Suspend || len(h.gateway.frozen) != 0 || h.gateway.submitCount != 0 {
				t.Fatalf("the step ran on another provider's model: %+v frozen=%+v", result, h.gateway.frozen)
			}
			content := h.content(result)
			if content["choice_required"] != true || content["source_provider_unavailable"] != true || content["success"] != false {
				t.Fatalf("result = %v", content)
			}
			card := h.onlyCard(repo)
			if got := optionIDs(card); len(got) != 1 || got[0] != rigMeshy {
				t.Fatalf("card options = %v", got)
			}
			if card.AllowDefault || card.DefaultOptionID != "" || card.Question == "" || strings.Contains(card.Question, "{") {
				t.Fatalf("card must carry the Schema's explanation and no default: %+v", card)
			}
			var next map[string]any
			if err := json.Unmarshal(card.Options[0].Arguments, &next); err != nil || next["offering_id"] != rigMeshy ||
				next["source_task_id"] != source || next["use_default_offering"] != nil {
				t.Fatalf("option arguments = %s", card.Options[0].Arguments)
			}
			// One step on: the card's own arguments run the service.
			result, _ = h.run("process_model", string(card.Options[0].Arguments))
			if result.Error != "" || len(h.gateway.frozen) != 1 || h.gateway.frozen[0].OfferingID != rigMeshy {
				t.Fatalf("the chosen service did not run: %+v frozen=%+v", result, h.gateway.frozen)
			}
		})
	}
}

// An uploaded model and one the platform processed have no source provider:
// there is no "same provider" to keep, so the rule changes nothing and the
// step runs as before (#839 decision; #700: no card the person would only
// click through).
func TestUploadedAndPlatformModelsKeepTheirChoiceWithoutTheCard(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"upload-1", "platform-1"} {
		for _, arguments := range []string{
			`{"step":"rigging","source_task_id":"` + source + `"}`,
			`{"step":"rigging","source_task_id":"` + source + `","use_default_offering":true}`,
		} {
			t.Run(arguments, func(t *testing.T) {
				h, repo := sourceProviderHarness(t, "auto")
				result, _ := h.run("process_model", arguments)
				if result.Error != "" || result.NoSubmission || len(h.cards(repo)) != 0 ||
					h.content(result)["source_provider_unavailable"] != nil ||
					len(h.gateway.frozen) != 1 || h.gateway.frozen[0].OfferingID != rigMeshy {
					t.Fatalf("an uploaded or platform model was held by the explanation card: %+v frozen=%+v cards=%v",
						result, h.gateway.frozen, h.cards(repo))
				}
			})
		}
	}
}

// When the selected model is another one, the existing question about the
// model comes before the explanation card about the service.
func TestTheModelIsConfirmedBeforeTheExplanationCard(t *testing.T) {
	t.Parallel()
	h, repo := sourceProviderHarness(t, "auto")
	history := []chat.Message{
		{Role: "assistant", Attachments: []chat.Attachment{
			{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"}}},
		{Role: "assistant", Attachments: []chat.Attachment{
			{Handle: "@model2", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "tripo-p2"}}},
		{Role: "user", Content: "给它绑骨"},
	}
	selected := chat.TurnOptions{Selection: []chat.Attachment{
		{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"}}}
	result, _ := h.runWith("owner-a", "session-a", "process_model", `{"step":"rigging","source_task_id":"@model2"}`, history, selected)
	if content := h.content(result); content["source_confirmation_required"] != true || len(h.cards(repo)) != 0 || len(h.gateway.frozen) != 0 {
		t.Fatalf("the service was asked before the model: %v cards=%v", content, h.cards(repo))
	}
}

// A Rodin model cannot be animated by any service: the existing refusal
// stays, nothing is submitted and no card is shown.
func TestRodinModelAnimationKeepsItsPlainRefusal(t *testing.T) {
	t.Parallel()
	h, repo := sourceProviderHarness(t, "auto")
	result, _ := h.run("process_model", `{"step":"animation","source_task_id":"rodin-1","animation_action":"walk"}`)
	if !result.NoSubmission || len(h.gateway.frozen) != 0 || len(h.cards(repo)) != 0 {
		t.Fatalf("result = %+v cards=%v", result, h.cards(repo))
	}
}

// The person's own words and an explicit offering_id run as given.
func TestNamedServiceAndExplicitOfferingRunAsGiven(t *testing.T) {
	t.Parallel()
	h, repo := sourceProviderHarness(t, "auto")
	result, _ := h.run("process_model", `{"step":"rigging","source_task_id":"rodin-1","offering_id":"`+rigMeshy+`"}`)
	if result.Error != "" || len(h.gateway.frozen) != 1 || h.gateway.frozen[0].OfferingID != rigMeshy || len(h.cards(repo)) != 0 {
		t.Fatalf("explicit offering_id was not run as given: %+v frozen=%+v", result, h.gateway.frozen)
	}

	h, repo = sourceProviderHarness(t, "auto")
	history := []chat.Message{
		{ID: "a-1", Role: "assistant", Attachments: []chat.Attachment{
			{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"}}},
		{ID: "u-1", Role: "user", Content: "用 Meshy 给 @model1 绑骨"},
	}
	result, _ = h.runAs("owner-a", "session-a", "process_model", `{"step":"rigging","source_task_id":"rodin-1"}`, history)
	if len(h.gateway.frozen) != 1 || h.gateway.frozen[0].OfferingID != rigMeshy || len(h.cards(repo)) != 0 {
		t.Fatalf("a service the person named was not run: %+v frozen=%+v cards=%v", result, h.gateway.frozen, h.cards(repo))
	}
}

// list_session_models offers the same services the tool would run by default.
func TestSessionModelNextStepsListTheSameProviderServices(t *testing.T) {
	t.Parallel()
	h, _ := sourceProviderHarness(t, "auto")
	raw, err := h.executor.ListSessionModels(context.Background(), "owner-a", "session-a")
	if err != nil {
		t.Fatal(err)
	}
	var listing struct {
		Models []struct {
			TaskID    string `json:"task_id"`
			NextSteps []struct {
				Tool     string `json:"tool"`
				Step     string `json:"step"`
				Services []struct {
					OfferingID string `json:"offering_id"`
				} `json:"services"`
			} `json:"next_steps"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &listing); err != nil {
		t.Fatal(err)
	}
	riggers := map[string][]string{}
	for _, model := range listing.Models {
		for _, step := range model.NextSteps {
			if step.Tool == "process_model" && step.Step == "rigging" {
				for _, service := range step.Services {
					riggers[model.TaskID] = append(riggers[model.TaskID], service.OfferingID)
				}
			}
		}
	}
	if got := riggers["rodin-1"]; len(got) != 1 || got[0] != rigRodin {
		t.Fatalf("rodin rigging services = %v (all %v)", got, riggers)
	}
	if got := riggers["tripo-full"]; len(got) != 2 || got[0] != rigTripo || got[1] != rigTripo3 {
		t.Fatalf("tripo rigging services = %v", got)
	}
	if got := riggers["tripo-p2"]; len(got) != 1 || got[0] != rigMeshy {
		t.Fatalf("a model with no same-provider service still lists what could run = %v", got)
	}
}

func planSourceProviderHarness(t *testing.T) (*agentPlanHarness, *sqlite.Repository) {
	h := newAgentPlanHarness(t, "auto", false)
	for id, offering := range map[string]string{
		"rodin-1": "hyper3d/rodin-gen-2.5/text-to-3d", "tripo-p2": "tripo/tripo-p2/image-to-3d",
		"upload-1": "local/existing-assets/recover",
	} {
		h.gateway.tasks[generation.TaskID(id)] = sourceFrom(h.processingHarness, id, offering)
	}
	repo, err := sqlitetest.Open(h.databasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	h.executor.SetChoices(repo)
	return h, repo
}

func TestPlanRigsAModelWithItsOwnProvider(t *testing.T) {
	t.Parallel()
	h, _ := planSourceProviderHarness(t)
	_, plan := h.propose(`{"source_task_id":"rodin-1","steps":[{"capability":"rigging","parameters":{}}]}`)
	if len(plan.Steps) != 1 || plan.Steps[0].OfferingID != rigRodin {
		t.Fatalf("the plan did not rig a Rodin model with Rodin: %+v", plan.Steps)
	}
}

func TestPlanWithoutASameProviderServiceAsksOnce(t *testing.T) {
	t.Parallel()
	h, repo := planSourceProviderHarness(t)
	result, err := h.executor.Execute(context.Background(),
		h.command(`{"source_task_id":"tripo-p2","steps":[{"capability":"rigging","parameters":{}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	content := h.content(result)
	if content["plan_id"] != nil || content["choice_required"] != true || content["source_provider_unavailable"] != true {
		t.Fatalf("a plan on a model without a same-provider service = %v", content)
	}
	cards, _ := repo.ListChoices(context.Background(), "owner-a", "session-a", 5)
	if len(cards) != 1 || cards[0].StepIndex != 0 || cards[0].AllowDefault || cards[0].Question == "" ||
		len(cards[0].Options) != 1 || cards[0].Options[0].ID != rigMeshy {
		t.Fatalf("plan card = %+v", cards)
	}
	// The card's option is a plan call that names the service: it runs as given.
	_, plan := h.propose(string(cards[0].Options[0].Arguments))
	if len(plan.Steps) != 1 || plan.Steps[0].OfferingID != rigMeshy {
		t.Fatalf("plan from the card = %+v", plan.Steps)
	}
}

// The card's option keeps the call's use_default_offering: it still settles
// the plan's other steps, so answering does not reopen their choices.
func TestPlanCardOptionKeepsTheDefaultAnswer(t *testing.T) {
	t.Parallel()
	h, repo := planSourceProviderHarness(t)
	result, err := h.executor.Execute(context.Background(),
		h.command(`{"source_task_id":"tripo-p2","use_default_offering":true,"steps":[{"capability":"rigging","parameters":{}}]}`), nil)
	if err != nil || h.content(result)["source_provider_unavailable"] != true {
		t.Fatalf("result = %+v err=%v", result, err)
	}
	cards, _ := repo.ListChoices(context.Background(), "owner-a", "session-a", 5)
	var next map[string]any
	if len(cards) != 1 || json.Unmarshal(cards[0].Options[0].Arguments, &next) != nil || next["use_default_offering"] != true {
		t.Fatalf("card option arguments = %+v", cards)
	}
}

func TestPlanOnAnUploadedModelKeepsItsChoiceWithoutTheCard(t *testing.T) {
	t.Parallel()
	h, repo := planSourceProviderHarness(t)
	arguments := `{"source_task_id":"upload-1","steps":[{"capability":"rigging","parameters":{}}]}`
	result, err := h.executor.Execute(context.Background(), h.command(arguments), nil)
	if err != nil || h.content(result)["plan_id"] == nil {
		t.Fatalf("no plan on an uploaded model: %+v err=%v", result, err)
	}
	_, plan := h.propose(arguments)
	cards, _ := repo.ListChoices(context.Background(), "owner-a", "session-a", 5)
	if len(plan.Steps) != 1 || plan.Steps[0].OfferingID != rigMeshy || len(cards) != 0 {
		t.Fatalf("plan on an uploaded model = %+v cards=%+v", plan.Steps, cards)
	}
}

// A same-provider service the person declined is not planned in place of the
// one they accepted: the plan asks, as the single-step tool does.
func TestPlanDoesNotRigWithADeclinedSameProviderService(t *testing.T) {
	t.Parallel()
	h, _ := planSourceProviderHarness(t)
	command := h.command(`{"source_task_id":"rodin-1","steps":[{"capability":"rigging","parameters":{}}]}`)
	command.History = []chat.Message{
		{ID: "a-1", Role: "assistant", Attachments: []chat.Attachment{
			{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"}}},
		{ID: "u-1", Role: "user", Content: "给 @model1 绑骨，不要用 Rodin"},
	}
	result, err := h.executor.Execute(context.Background(), command, nil)
	if err != nil {
		t.Fatal(err)
	}
	content := h.content(result)
	if content["plan_id"] != nil || content["service_confirmation_required"] != true {
		t.Fatalf("a plan rigged with the declined same-provider service = %v", content)
	}
}

// Declining another provider's service that the same-provider rule replaces
// does not ask: the plan runs the source's own provider, as the single-step
// tool does.
func TestPlanRigsWithTheSameProviderWhenAnotherProviderIsDeclined(t *testing.T) {
	t.Parallel()
	h, _ := planSourceProviderHarness(t)
	arguments := `{"source_task_id":"rodin-1","steps":[{"capability":"rigging","parameters":{}}]}`
	command := h.command(arguments)
	command.History = []chat.Message{
		{ID: "a-1", Role: "assistant", Attachments: []chat.Attachment{
			{Handle: "@model1", Kind: chat.AttachmentKindModel, Role: chat.AttachmentRoleGenerated, TaskID: "rodin-1"}}},
		{ID: "u-1", Role: "user", Content: "给 @model1 绑骨，不要用 Meshy"},
	}
	result, err := h.executor.Execute(context.Background(), command, nil)
	if err != nil {
		t.Fatal(err)
	}
	if content := h.content(result); content["plan_id"] == nil || content["service_confirmation_required"] == true {
		t.Fatalf("declining Meshy blocked the Rodin rigging plan = %v", content)
	}
}

// #866: unlike the production plan, a processing plan binds every step to the
// previous step's output, so the provider follows the previous step even when
// it makes no model: after a printability report (made by Meshy) the rigging
// step looks for a Meshy service, as before #866. No catalog service takes a
// report as its source, so such a plan cannot be built whichever provider runs
// it; it must not cost the person an extra explanation card about a provider
// switch. The two plans differ here on purpose
// (docs/architecture/07-generation-processing.md).
func TestPlanStepThatMakesNoModelPassesItsOwnProviderOn(t *testing.T) {
	t.Parallel()
	h, _ := planSourceProviderHarness(t)
	result, err := h.executor.Execute(context.Background(), h.command(
		`{"source_task_id":"rodin-1","steps":[{"capability":"analyze-printability","parameters":{}},{"capability":"rigging","parameters":{}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	content := h.content(result)
	if content["source_provider_unavailable"] == true || content["choice_required"] == true {
		t.Fatalf("rigging after a report asked a provider-switch card = %v", content)
	}
}
