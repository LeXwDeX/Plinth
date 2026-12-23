package chat

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

type promptSelfCheckStore struct {
	records map[string]SelfCheckRecord
}

func (store *promptSelfCheckStore) ListSelfChecks(_ context.Context, owner, session string) ([]SelfCheckRecord, error) {
	records := make([]SelfCheckRecord, 0, len(store.records))
	for key, record := range store.records {
		if strings.HasPrefix(key, owner+"\x00"+session+"\x00") {
			records = append(records, record)
		}
	}
	return records, nil
}

func (store *promptSelfCheckStore) SelfCheck(_ context.Context, owner, session, taskID string) (SelfCheckRecord, bool, error) {
	record, found := store.records[owner+"\x00"+session+"\x00"+taskID]
	return record, found, nil
}

func (store *promptSelfCheckStore) SelfChecksByTask(_ context.Context, owner, task string, limit int) ([]SelfCheckRecord, error) {
	var records []SelfCheckRecord
	for key, record := range store.records {
		if strings.HasPrefix(key, owner+"\x00") && strings.HasSuffix(key, "\x00"+task) {
			records = append(records, record)
		}
	}
	sort.Slice(records, func(left, right int) bool {
		return records[left].UpdatedAt.After(records[right].UpdatedAt)
	})
	if limit > 0 && len(records) > limit {
		records = records[:limit]
	}
	return records, nil
}

func (store *promptSelfCheckStore) SaveSelfCheck(_ context.Context, owner, session string,
	record SelfCheckRecord, _ int64) (SelfCheckRecord, bool, error) {
	if store.records == nil {
		store.records = map[string]SelfCheckRecord{}
	}
	store.records[owner+"\x00"+session+"\x00"+record.TaskID] = record
	return record, false, nil
}

// promptOnlyRepository answers the ownership check; the embedded nil
// interface panics if a method the prompt does not use is called.
type promptOnlyRepository struct {
	Repository
	owned bool
}

func (repository promptOnlyRepository) OwnsSession(context.Context, string, string) (bool, error) {
	return repository.owned, nil
}

func testCatalogChatSchema(t *testing.T) catalog.ChatSchema {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	return product.Application().Chat
}

func selfCheckPromptFixture(t *testing.T, schema catalog.ChatSchema) (*Orchestrator, *promptSelfCheckStore) {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	texts, err := catalog.NewTextLocalizer(product.Application())
	if err != nil {
		t.Fatal(err)
	}
	store := &promptSelfCheckStore{records: map[string]SelfCheckRecord{}}
	service := &Service{
		repository: promptOnlyRepository{owned: true},
		selfChecks: NewSelfCheckService(store, schema.SelfCheck),
	}
	orchestrator := &Orchestrator{schema: schema, service: service, texts: texts}
	return orchestrator, store
}

func TestSelfCheckPromptListsEveryFinishedResultAndTheUncheckedRule(t *testing.T) {
	schema := testCatalogChatSchema(t)
	orchestrator, store := selfCheckPromptFixture(t, schema)
	now := time.Now().UTC()
	store.records["owner-a\x00session-a\x00task-a"] = SelfCheckRecord{
		TaskID: "task-a", UpdatedAt: now,
		Checks: []SelfCheckCheck{
			{Kind: SelfCheckKindInspect, Tool: "inspect_model", OK: true},
			{Kind: SelfCheckKindRender, Tool: "render_model_views", OK: true},
		},
		Conclusion: &SelfCheckConclusion{Status: "passed", Summary: "matches the reference"},
	}
	orchestrator.selfCheckTasks = func(context.Context, string, string) ([]SelfCheckTask, error) {
		return []SelfCheckTask{
			{TaskID: "task-a", Model: "meshy-6", ResultAt: now},
			{TaskID: "task-b", Model: "tripo-3", ResultAt: now.Add(time.Minute), Background: true},
		}, nil
	}
	history := []Message{{ToolCalls: []ToolCall{{TaskID: "task-b", Background: true}}}}
	prompt := orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-a", history)
	if prompt == "" {
		t.Fatal("no self-check block")
	}
	passedStatus, _ := SelfCheckStatusByRole(schema.SelfCheck, SelfCheckRolePassed)
	uncheckedStatus, _ := SelfCheckStatusByRole(schema.SelfCheck, SelfCheckRoleUnchecked)
	for _, needle := range []string{"task-a", "task-b", passedStatus.Label, uncheckedStatus.Label,
		schema.SelfCheck.Context.BackgroundText, "不得说成已检查"} {
		if !strings.Contains(prompt, needle) {
			t.Fatalf("prompt lacks %q:\n%s", needle, prompt)
		}
	}
	if !strings.Contains(prompt, "1/") || !strings.Contains(prompt, schema.SelfCheck.Context.UncheckedRuleText) {
		t.Fatalf("prompt lacks counters or the rule:\n%s", prompt)
	}
}

func TestSelfCheckPromptDropsThePendingBackgroundNoteAfterAConclusion(t *testing.T) {
	schema := testCatalogChatSchema(t)
	orchestrator, store := selfCheckPromptFixture(t, schema)
	now := time.Now().UTC()
	store.records["owner-a\x00session-a\x00task-a"] = SelfCheckRecord{
		TaskID: "task-a", UpdatedAt: now,
		Checks: []SelfCheckCheck{
			{Kind: SelfCheckKindInspect, Tool: "inspect_model", OK: true},
			{Kind: SelfCheckKindRender, Tool: "render_model_views", OK: true},
		},
		Conclusion: &SelfCheckConclusion{Status: "passed", Summary: "matches the reference"},
	}
	orchestrator.selfCheckTasks = func(context.Context, string, string) ([]SelfCheckTask, error) {
		return []SelfCheckTask{
			{TaskID: "task-a", Background: true},
			{TaskID: "task-b", Background: true},
		}, nil
	}
	prompt := orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-a", nil)
	lineOf := func(taskID string) string {
		for _, line := range strings.Split(prompt, "\n") {
			if strings.Contains(line, taskID+"｜") {
				return line
			}
		}
		return ""
	}
	if line := lineOf("task-a"); strings.Contains(line, schema.SelfCheck.Context.BackgroundText) {
		t.Fatalf("a checked background result still asks for a check: %q", line)
	}
	if line := lineOf("task-b"); !strings.Contains(line, schema.SelfCheck.Context.BackgroundText) {
		t.Fatalf("an unchecked background result lost its pending note: %q", line)
	}
}

// TestSelfCheckPromptReadsAnInheritedResultAcrossSessions is the #512
// regression: a branch lists the models its ancestor produced, and the
// conclusion the ancestor wrote for one of them is read by owner and task, so
// the branch neither calls it unchecked nor puts it before the result it really
// has not checked. Another owner's record of the same task never counts.
func TestSelfCheckPromptReadsAnInheritedResultAcrossSessions(t *testing.T) {
	schema := testCatalogChatSchema(t)
	orchestrator, store := selfCheckPromptFixture(t, schema)
	now := time.Now().UTC()
	store.records["owner-a\x00session-parent\x00task-inherited"] = SelfCheckRecord{
		TaskID: "task-inherited", UpdatedAt: now.Add(-time.Hour),
		Checks: []SelfCheckCheck{
			{Kind: SelfCheckKindInspect, Tool: "inspect_model", OK: true},
			{Kind: SelfCheckKindRender, Tool: "render_model_views", OK: true},
		},
		Conclusion: &SelfCheckConclusion{Status: "passed", Summary: "checked in the parent", At: now.Add(-time.Hour)},
	}
	store.records["owner-b\x00session-other\x00task-foreign"] = SelfCheckRecord{
		TaskID: "task-foreign", UpdatedAt: now,
		Conclusion: &SelfCheckConclusion{Status: "passed", Summary: "someone else's", At: now},
	}
	orchestrator.selfCheckTasks = func(context.Context, string, string) ([]SelfCheckTask, error) {
		return []SelfCheckTask{
			{TaskID: "task-inherited", Model: "meshy-6", ResultAt: now.Add(-2 * time.Hour)},
			{TaskID: "task-new", Model: "tripo-3", ResultAt: now},
			{TaskID: "task-foreign", Model: "tripo-3", ResultAt: now},
		}, nil
	}
	prompt := orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-branch", nil)
	passed, _ := SelfCheckStatusByRole(schema.SelfCheck, SelfCheckRolePassed)
	unchecked, _ := SelfCheckStatusByRole(schema.SelfCheck, SelfCheckRoleUnchecked)
	var lines []string
	for _, line := range strings.Split(prompt, "\n") {
		// The first line follows the block's heading on the same line.
		if at := strings.Index(line, "- task-"); at >= 0 {
			lines = append(lines, line[at:])
		}
	}
	if len(lines) != 3 {
		t.Fatalf("result lines = %q, want three:\n%s", lines, prompt)
	}
	lineOf := func(taskID string) (int, string) {
		for index, line := range lines {
			if strings.HasPrefix(line, "- "+taskID+"｜") {
				return index, line
			}
		}
		return -1, ""
	}
	index, line := lineOf("task-inherited")
	if !strings.Contains(line, passed.Label) || !strings.Contains(line, "checked in the parent") {
		t.Fatalf("inherited result line = %q, want the ancestor's passed conclusion", line)
	}
	if index != len(lines)-1 {
		t.Fatalf("inherited checked result sorted at %d of %q, want after the unchecked ones", index, lines)
	}
	if _, line := lineOf("task-foreign"); !strings.Contains(line, unchecked.Label) || strings.Contains(line, "someone else's") {
		t.Fatalf("another owner's record leaked into the prompt: %q", line)
	}
	if _, line := lineOf("task-new"); !strings.Contains(line, unchecked.Label) {
		t.Fatalf("an unchecked result line = %q", line)
	}
}

func TestSelfCheckPromptKeepsUncheckedResultsWithinTheLimits(t *testing.T) {
	schema := testCatalogChatSchema(t)
	schema.SelfCheck.Context.MaxResults = 1
	orchestrator, store := selfCheckPromptFixture(t, schema)
	now := time.Now().UTC()
	store.records["owner-a\x00session-a\x00task-a"] = SelfCheckRecord{
		TaskID: "task-a", UpdatedAt: now.Add(time.Hour),
		Conclusion: &SelfCheckConclusion{Status: "passed", Summary: "passed recently"},
	}
	orchestrator.selfCheckTasks = func(context.Context, string, string) ([]SelfCheckTask, error) {
		return []SelfCheckTask{
			{TaskID: "task-a", ResultAt: now.Add(time.Hour)},
			{TaskID: "task-b", ResultAt: now.Add(-time.Hour)},
		}, nil
	}
	prompt := orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-a", nil)
	if !strings.Contains(prompt, "task-b") || strings.Contains(prompt, "task-a") {
		t.Fatalf("the unchecked result must survive the limit:\n%s", prompt)
	}
}

func TestSelfCheckPromptIsIndependentOfTheMessageWindow(t *testing.T) {
	schema := testCatalogChatSchema(t)
	orchestrator, store := selfCheckPromptFixture(t, schema)
	store.records["owner-a\x00session-a\x00task-a"] = SelfCheckRecord{
		TaskID: "task-a", UpdatedAt: time.Now().UTC(),
		Conclusion: &SelfCheckConclusion{Status: "has_issues", Summary: "cracked corner", Remaining: []string{"crack"}},
	}
	orchestrator.selfCheckTasks = func(context.Context, string, string) ([]SelfCheckTask, error) {
		return []SelfCheckTask{{TaskID: "task-a"}}, nil
	}
	// An empty history is what remains after a context compaction; the record
	// comes from the store, so the block and the conclusion survive.
	prompt := orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-a", nil)
	if !strings.Contains(prompt, "task-a") || !strings.Contains(prompt, "cracked corner") {
		t.Fatalf("record lost without history:\n%s", prompt)
	}
}

// #330 step 4: the result line gains an executable remedy for each failed
// purpose check whose fix needs a counted 3D step. Local fixes are omitted
// rather than shown as "0 步", and the verdict is unchanged.
func TestSelfCheckPromptAppendsExecutableRemedies(t *testing.T) {
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	orchestrator, store := selfCheckPromptFixture(t, application.Chat)
	orchestrator.stepPolicy = application.StepPolicy
	orchestrator.capabilities = application.Capabilities
	now := time.Now().UTC()
	store.records["owner-a\x00session-a\x00task-a"] = SelfCheckRecord{
		TaskID: "task-a", UpdatedAt: now,
		Checks: []SelfCheckCheck{{
			Kind: SelfCheckKindInspect, Tool: "inspect_model", OK: true,
			UsageFailed: []string{"triangles", "uv", "skin"},
		}},
		Conclusion: &SelfCheckConclusion{
			Status: "has_issues", Summary: "three issues", Remaining: []string{"retopology"},
		},
	}
	orchestrator.selfCheckTasks = func(context.Context, string, string) ([]SelfCheckTask, error) {
		return []SelfCheckTask{{TaskID: "task-a"}}, nil
	}
	prompt := orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-a", nil)
	issues, _ := SelfCheckStatusByRole(application.Chat.SelfCheck, SelfCheckRoleIssues)
	for _, want := range []string{
		"可补救：重拓扑，1 步", "可补救：绑骨，1 步", issues.Label, "three issues",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	for _, forbidden := range []string{"0 步", "UV 展开"} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("prompt shows a local fix as a step remedy (%q):\n%s", forbidden, prompt)
		}
	}
	english := orchestrator.selfCheckPrompt(catalog.WithLocale(context.Background(), "en"), "owner-a", "session-a", nil)
	if !strings.Contains(english, "Fixable: Remesh, 1 step(s)") {
		t.Fatalf("English remedy line missing or not localized:\n%s", english)
	}
	// The step has the name the interface shows for the capability, not the copy
	// of another field with the same Chinese text (#1306).
	if !strings.Contains(english, "Fixable: Rigging, 1 step(s)") {
		t.Fatalf("English remedy does not name the step as the interface does:\n%s", english)
	}
}

func TestSelfCheckPromptShowsNoRemedyWithoutStepPolicyOrText(t *testing.T) {
	orchestrator, store := selfCheckPromptFixture(t, testCatalogChatSchema(t))
	now := time.Now().UTC()
	store.records["owner-a\x00session-a\x00task-a"] = SelfCheckRecord{
		TaskID: "task-a", UpdatedAt: now,
		Checks: []SelfCheckCheck{{
			Kind: SelfCheckKindInspect, Tool: "inspect_model", OK: true,
			UsageFailed: []string{"triangles"},
		}},
	}
	orchestrator.selfCheckTasks = func(context.Context, string, string) ([]SelfCheckTask, error) {
		return []SelfCheckTask{{TaskID: "task-a"}}, nil
	}
	if prompt := orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-a", nil); strings.Contains(prompt, "可补救") {
		t.Fatalf("a Catalog without a step policy showed remedies:\n%s", prompt)
	}
}

func TestSelfCheckPromptIsEmptyWithoutTasksOrSchema(t *testing.T) {
	schema := testCatalogChatSchema(t)
	orchestrator, _ := selfCheckPromptFixture(t, schema)
	orchestrator.selfCheckTasks = func(context.Context, string, string) ([]SelfCheckTask, error) {
		return nil, nil
	}
	if prompt := orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-a", nil); prompt != "" {
		t.Fatalf("empty task list produced %q", prompt)
	}
	orchestrator.selfCheckTasks = nil
	if prompt := orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-a", nil); prompt != "" {
		t.Fatalf("no task source produced %q", prompt)
	}
}

// #962: a message the server wrote (a list item's turn) is not the person's, so
// the prompt line keeps counting from the person's latest message.
func TestSelfCheckPromptCountsFromThePersonsMessageNotTheServers(t *testing.T) {
	schema := testCatalogChatSchema(t)
	orchestrator, store := selfCheckPromptFixture(t, schema)
	now := time.Now().UTC()
	personAt := now.Add(-time.Hour)
	store.records["owner-a\x00session-a\x00task-a"] = SelfCheckRecord{
		TaskID: "task-a", UpdatedAt: now,
		Checks: []SelfCheckCheck{
			{Kind: SelfCheckKindInspect, Tool: "inspect_model", OK: true, At: personAt.Add(time.Minute), Round: 1},
			{Kind: SelfCheckKindInspect, Tool: "inspect_model", OK: true, At: personAt.Add(2 * time.Minute), Round: 2},
		},
	}
	orchestrator.selfCheckTasks = func(context.Context, string, string) ([]SelfCheckTask, error) {
		return []SelfCheckTask{{TaskID: "task-a", Model: "meshy-6", ResultAt: now}}, nil
	}
	user := schema.Roles.User
	line := func(history []Message) string {
		return orchestrator.selfCheckPrompt(context.Background(), "owner-a", "session-a", history)
	}
	person := Message{Role: user, CreatedAt: personAt}
	continuation := Message{Role: user, CreatedAt: now.Add(-time.Minute), ServerGenerated: true}
	if got := line([]Message{person, continuation}); !strings.Contains(got, "轮次 2/") {
		t.Fatalf("a server-generated message reset the prompt counters: %s", got)
	}
	again := Message{Role: user, CreatedAt: now}
	if got := line([]Message{person, continuation, again}); !strings.Contains(got, "轮次 0/") {
		t.Fatalf("the person's next message did not reset the prompt counters: %s", got)
	}
}
