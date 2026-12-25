package sqlite

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/lineage"
)

// #1430 on stored rows: the grant that admitted a Task says whether the person
// started it on a page. The Agent's own steps (approved by a person or not),
// steps of a plan or a three-view run, an external client's and the platform's
// are not theirs; a refetch answers as its source, a Task without a grant (an
// older one) not at all, and another owner reads nothing. It holds after the
// database is opened again and on the version chain.
func TestPersonTasksAreReadFromTheAdmittingGrant1430(t *testing.T) {
	path := filepath.Join(t.TempDir(), "person.db")
	repo, err := openTestRepository(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const stamp = "2026-01-01T00:01:00Z"
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := repo.db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO go_chat_sessions(id,owner_id,owner_name,title,created_at,updated_at) VALUES ('session-a','owner-a','n','t',?,?)`, stamp, stamp)
	task := func(id string) {
		t.Helper()
		exec(`INSERT INTO generation_tasks(id,owner_id,session_id,capability,offering_json,input_json,request_hash,state,version,created_at,updated_at)
			VALUES (?,'owner-a','session-a','background-removal','{}','{}',?,'RUNNING',1,?,?)`, id, "h-"+id, stamp, stamp)
		exec(`INSERT INTO generation_attempts(id,task_id,ordinal,offering_json,state,submission_key,started_at,updated_at)
			VALUES (?,?,1,'{}','RUNNING',?,?,?)`, "att-"+id, id, "key-"+id, stamp, stamp)
	}
	ids := []generation.TaskID{"missing"}
	for _, row := range []struct {
		id, source, planStep, decidedBy, accessKey string
		budgetEligible                             int
	}{
		{id: "person-approved", source: executiongrant.HumanBrowser, decidedBy: "owner-a"},
		{id: "person-by-policy", source: executiongrant.HumanBrowser, decidedBy: "policy:auto"},
		{id: "agent", source: executiongrant.AgentPending, decidedBy: "policy:auto", budgetEligible: 1},
		{id: "agent-approved-on-its-card", source: executiongrant.AgentPending, decidedBy: "owner-a"},
		// A production plan the person approved on its card pays for the Agent's step, in a chat turn or a list item's.
		{id: "production-plan", source: executiongrant.AgentPending, decidedBy: executiongrant.BudgetActorPrefix + "plan-1", budgetEligible: 1},
		{id: "three-view", source: executiongrant.HumanBrowser, planStep: "front", decidedBy: "owner-a"},
		{id: "agent-plan", source: executiongrant.HumanBrowser, planStep: "step-1", decidedBy: "policy:auto", budgetEligible: 1},
		{id: "external", source: executiongrant.AccessKey, decidedBy: executiongrant.AccessKeyActor, accessKey: "key-1"},
		{id: "platform", source: executiongrant.Delivery, planStep: "step-1", decidedBy: executiongrant.DeliveryActor},
	} {
		task(row.id)
		ids = append(ids, generation.TaskID(row.id))
		exec(`INSERT INTO execution_grants(request_id,owner_id,session_id,offering_id,offering_revision,prepared_input_id,prepared_input_hash,
			idempotency_key,operation_id,plan_step_id,status,task_id,source,request_version,decided_by,budget_eligible,access_key_id,created_at,updated_at)
			VALUES (?,'owner-a','session-a','model','r1',?,'hash',?,?,?,'bound',?,?,1,?,?,?,?,?)`,
			"grant-"+row.id, "prepared-"+row.id, "idem-"+row.id, "op-"+row.id, row.planStep, row.id, row.source, row.decidedBy, row.budgetEligible, row.accessKey, stamp, stamp)
	}
	task("no-grant")
	ids = append(ids, "no-grant")
	for _, source := range []string{"person-by-policy", "agent"} {
		id := "refetch-of-" + source
		task(id)
		ids = append(ids, generation.TaskID(id))
		exec(`INSERT INTO generation_upstream_refetches(task_id,owner_id,session_id,source_task_id,source_attempt_id,ordinal,requested_by,created_at)
			VALUES (?,'owner-a','session-a',?,?,1,'user',?)`, id, source, "att-"+source, stamp)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if repo, err = openTestRepository(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	want := map[generation.TaskID]bool{"person-approved": true, "person-by-policy": true, "refetch-of-person-by-policy": true}
	if got, err := repo.PersonTasks(ctx, "owner-a", ids); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("person tasks = %v err=%v, want %v", got, err, want)
	}
	if got, err := repo.PersonTasks(ctx, "owner-b", ids); err != nil || len(got) != 0 {
		t.Fatalf("another owner read %v err=%v", got, err)
	}
	service, err := lineage.New(lineageTasks{repo}, nil, repo, lineage.Config{MaxTasks: 100})
	if err != nil {
		t.Fatal(err)
	}
	graph, err := service.SessionPage(ctx, "owner-a", "session-a", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	got := map[generation.TaskID]bool{}
	for _, node := range graph.Nodes {
		if node.StartedByPerson {
			got[generation.TaskID(node.TaskID)] = true
		}
	}
	if len(graph.Nodes) != len(ids)-1 || !reflect.DeepEqual(got, want) {
		t.Fatalf("the chain of %d nodes says %v, want %v", len(graph.Nodes), got, want)
	}
}

// The chain and every poll of a task ask for it while the grant table only
// grows: the read starts from the listed Tasks (see the #1214 test).
func TestPersonTasksReadStartsFromTheListedTasks1430(t *testing.T) {
	repo, err := openTestRepository(filepath.Join(t.TempDir(), "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	for _, count := range []int{1, 50, boardAssetsBatch} {
		args := []any{"owner-a"}
		for range count {
			args = append(args, "task")
		}
		for first, query := range map[string]string{"grants": personTasksSQL(count), "refetch": refetchPersonTasksSQL(count)} {
			var id, parent, unused int
			var detail string
			if err := repo.db.QueryRow("EXPLAIN QUERY PLAN "+query, args...).Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(detail, "SEARCH "+first) || !strings.Contains(detail, "(task_id=?)") {
				t.Fatalf("%d tasks: the read does not start from task_id: %s", count, detail)
			}
		}
	}
}
