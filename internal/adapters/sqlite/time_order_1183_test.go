package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

const (
	orderOwner   = "owner"
	orderSession = "session"
)

// orderStamps names rows by their true time order, oldest first. formatTime
// trims trailing zeros, so as text the first four read in exactly the reverse
// order. "e" and "f" share one instant: "e" was inserted first.
var orderStamps = map[string]time.Duration{
	"d": 0,
	"a": 500 * time.Millisecond,
	"c": 588 * time.Millisecond,
	"b": 588*time.Millisecond + 100*time.Microsecond,
	"e": time.Second,
	"f": time.Second,
}

var (
	orderInsertion = []string{"c", "e", "a", "f", "d", "b"}
	oldestFirst    = []string{"d", "a", "c", "b", "e", "f"}
	newestFirst    = []string{"f", "e", "b", "c", "a", "d"}
)

func orderTime(id string) string {
	return formatTime(time.Date(2026, 12, 1, 8, 30, 52, 0, time.UTC).Add(orderStamps[id]))
}

// seedRow inserts one row and fills every required column the caller left out,
// so a case only states the columns its query reads.
func seedRow(t *testing.T, r *Repository, table string, values map[string]any) {
	t.Helper()
	rows, err := r.db.Query(`SELECT name, type FROM pragma_table_info(?) WHERE ("notnull" = 1 AND dflt_value IS NULL) OR pk > 0`, table)
	if err != nil {
		t.Fatal(err)
	}
	row := map[string]any{}
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			t.Fatal(err)
		}
		switch {
		case kind != "TEXT":
			row[name] = 1
		case strings.HasSuffix(name, "_json"):
			row[name] = "{}"
		case strings.HasSuffix(name, "_at"):
			row[name] = orderTime("d")
		default:
			row[name] = fmt.Sprintf("%s-%v", name, values["id"])
		}
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	for name, value := range values {
		row[name] = value
	}
	names, marks, args := []string{}, []string{}, []any{}
	for name, value := range row {
		names, marks, args = append(names, name), append(marks, "?"), append(args, value)
	}
	if _, err := r.db.Exec(`INSERT INTO `+table+` (`+strings.Join(names, ",")+`) VALUES (`+strings.Join(marks, ",")+`)`, args...); err != nil {
		t.Fatalf("seed %s: %v", table, err)
	}
}

// openOrderRepository turns off the constraints between tables: each case is
// about the order of one table's rows. The repository has a single connection,
// so the pragmas hold for the whole test.
func openOrderRepository(t *testing.T) *Repository {
	t.Helper()
	r := openApprovalRepo(t)
	for _, pragma := range []string{`PRAGMA foreign_keys = OFF`, `PRAGMA ignore_check_constraints = ON`} {
		if _, err := r.db.Exec(pragma); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// idsOf reads one string field of every element of a slice.
func idsOf(items any, field string) []string {
	ids := []string{}
	values := reflect.ValueOf(items)
	for index := range values.Len() {
		ids = append(ids, values.Index(index).FieldByName(field).String())
	}
	return ids
}

func TestListsFollowTimeWithinOneSecond1183(t *testing.T) {
	ctx := context.Background()
	scoped := map[string]any{"owner_id": orderOwner, "session_id": orderSession}
	for _, test := range []struct {
		name, table, id, column string
		values                  map[string]any
		prepare                 func(t *testing.T, r *Repository)
		list                    func(r *Repository) ([]string, error)
		want                    []string
	}{
		{name: "processing plans", table: "processing_plans", values: map[string]any{"steps_json": "[]"},
			list: func(r *Repository) ([]string, error) {
				plans, err := r.ListProcessingPlans(ctx, orderOwner, orderSession)
				return idsOf(plans, "ID"), err
			}, want: newestFirst},
		{name: "processing plans by source", table: "processing_plans", values: map[string]any{"steps_json": "[]", "source_task_id": "source"},
			list: func(r *Repository) ([]string, error) {
				plans, err := r.ListProcessingPlansBySource(ctx, orderOwner, orderSession, "source")
				return idsOf(plans, "ID"), err
			}, want: newestFirst},
		{name: "chat sessions", table: "go_chat_sessions", column: "updated_at",
			list: func(r *Repository) ([]string, error) {
				sessions, err := r.ListSessions(ctx, orderOwner)
				return idsOf(sessions, "ID"), err
			}, want: newestFirst},
		{name: "chat session pages", table: "go_chat_sessions", column: "updated_at",
			list: func(r *Repository) ([]string, error) {
				ids, cursor := []string{}, ""
				for range orderStamps {
					page, err := r.ListSessionsPage(ctx, orderOwner, chat.SessionListQuery{Cursor: cursor, Limit: 1})
					if err != nil {
						return nil, err
					}
					for _, session := range page.Sessions {
						ids = append(ids, session.ID)
					}
					if cursor = page.NextCursor; cursor == "" {
						break
					}
				}
				return ids, nil
			}, want: newestFirst},
		{name: "chat messages", table: "go_chat_messages", values: map[string]any{"image_urls": "[]", "tool_calls": "[]"},
			prepare: seedOrderSession,
			list: func(r *Repository) ([]string, error) {
				messages, err := r.ListMessages(ctx, orderOwner, orderSession)
				return idsOf(messages, "ID"), err
			}, want: oldestFirst},
		{name: "chat message pages", table: "go_chat_messages", values: map[string]any{"image_urls": "[]", "tool_calls": "[]"},
			prepare: seedOrderSession,
			list: func(r *Repository) ([]string, error) {
				ids, before := []string{}, ""
				for range orderStamps {
					page, err := r.ListMessagesPage(ctx, orderOwner, orderSession, chat.MessageListQuery{Before: before, Limit: 1})
					if err != nil {
						return nil, err
					}
					for _, message := range page.Messages {
						ids = append(ids, message.ID)
					}
					if before = page.NextCursor; before == "" {
						break
					}
				}
				return ids, nil
			}, want: newestFirst},
		{name: "chat turns", table: "go_chat_turns", id: "assistant_message_id", values: map[string]any{"state": "queued"},
			list: func(r *Repository) ([]string, error) {
				turns, err := r.ListTurns(ctx, []string{"queued"})
				return idsOf(turns, "AssistantMessageID"), err
			}, want: oldestFirst},
		{name: "plan task facts", table: "generation_tasks", values: map[string]any{"state": "SUCCEEDED"},
			list: func(r *Repository) ([]string, error) {
				facts, err := r.PlanTaskFacts(ctx, orderOwner, []string{orderSession}, []string{"queued"})
				return idsOf(facts[orderSession].Tasks, "TaskID"), err
			}, want: oldestFirst},
		{name: "session step tasks", table: "generation_tasks", values: map[string]any{"state": "SUCCEEDED"},
			list: func(r *Repository) ([]string, error) {
				return idsOf(sessionStepTasks(ctx, r.db, orderOwner, orderSession), "TaskID"), nil
			}, want: oldestFirst},
		{name: "pending production budgets", table: "production_budgets", values: map[string]any{"state": "pending", "limits_json": `[{"unit":"credits","unit_label":"credits","amount":"1"}]`},
			list: func(r *Repository) ([]string, error) {
				budgets, err := r.PendingProductionBudgets(ctx, orderOwner, orderSession)
				return idsOf(budgets, "ID"), err
			}, want: newestFirst},
		{name: "budgets awaiting notice", table: "production_budgets", values: map[string]any{"state": "exhausted", "limits_json": `[{"unit":"credits","unit_label":"credits","amount":"1"}]`},
			prepare: func(t *testing.T, r *Repository) {
				// Only one current plan per session is allowed; the order under test spans sessions.
				if _, err := r.db.Exec(`DROP INDEX idx_production_budgets_current`); err != nil {
					t.Fatal(err)
				}
			},
			list: func(r *Repository) ([]string, error) {
				budgets, err := r.ProductionBudgetsAwaitingNotice(ctx, 10)
				return idsOf(budgets, "ID"), err
			}, want: oldestFirst},
		{name: "expired budgets", table: "production_budgets", values: map[string]any{"state": "pending", "limits_json": `[{"unit":"credits","unit_label":"credits","amount":"1"}]`},
			list: func(r *Repository) ([]string, error) {
				budgets, err := r.ExpireProductionBudgets(ctx, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
				return idsOf(budgets, "ID"), err
			}, want: oldestFirst},
		{name: "model captures", table: "model_captures",
			list: func(r *Repository) ([]string, error) {
				records, err := (&CaptureRepository{db: r.db}).ListSession(ctx, orderOwner, orderSession)
				return idsOf(records, "ID"), err
			}, want: oldestFirst},
		{name: "skill run pages", table: "skill_runs",
			prepare: func(t *testing.T, r *Repository) {
				for id := range orderStamps {
					seedKnown(t, r, "skill_run_steps", id, map[string]any{"run_id": id, "ordinal": 0, "phase": "planned", "review": "unreviewed"})
				}
			},
			list: func(r *Repository) ([]string, error) {
				ids, after := []string{}, ""
				for range orderStamps {
					runs, err := r.ListSkillRuns(ctx, orderOwner, orderSession, after, 1)
					if err != nil {
						return nil, err
					}
					if len(runs) == 0 {
						break
					}
					after = runs[0].ID
					ids = append(ids, after)
				}
				return ids, nil
			}, want: newestFirst},
		{name: "chat preferences", table: "chat_session_preferences", prepare: seedOrderSession,
			list: func(r *Repository) ([]string, error) {
				preferences, _, err := r.ListPreferences(ctx, orderOwner, orderSession)
				return idsOf(preferences, "ID"), err
			}, want: newestFirst},
		{name: "upstream refetches", table: "generation_upstream_refetches", id: "task_id",
			list: func(r *Repository) ([]string, error) {
				bindings, err := r.listUpstreamRefetches(ctx, `owner_id = ? AND session_id = ?`, orderOwner, orderSession)
				return idsOf(bindings, "TaskID"), err
			}, want: oldestFirst},
		{name: "asset lists", table: "asset_lists", column: "updated_at", values: map[string]any{"project_id": "project", "session_id": nil},
			list: func(r *Repository) ([]string, error) {
				lists, err := r.AssetListRepository().ListLists(ctx, orderOwner, "project")
				return idsOf(lists, "ID"), err
			}, want: newestFirst},
		{name: "confirmed lists without a run", table: "asset_lists", column: "updated_at", values: map[string]any{"status": "confirmed", "session_id": nil},
			list: func(r *Repository) ([]string, error) {
				runs, err := r.AssetListRunRepository().ConfirmedListsWithoutRun(ctx, 10)
				return idsOf(runs, "ListID"), err
			}, want: oldestFirst},
		{name: "asset list runs", table: "asset_list_runs", values: map[string]any{"status": "running", "session_id": nil},
			list: func(r *Repository) ([]string, error) {
				runs, err := r.AssetListRunRepository().RunsByStatus(ctx, "running")
				return idsOf(runs, "ID"), err
			}, want: oldestFirst},
		{name: "asset list item reviews", table: "asset_list_item_reviews", values: map[string]any{"list_id": "list", "session_id": nil},
			list: func(r *Repository) ([]string, error) {
				reviews, err := r.AssetListReviewRepository().ItemReviews(ctx, orderOwner, "list")
				return idsOf(reviews, "ID"), err
			}, want: newestFirst},
		{name: "projects", table: "projects", column: "updated_at", values: map[string]any{"session_id": nil},
			list: func(r *Repository) ([]string, error) {
				projects, err := r.ProjectRepository().ListProjects(ctx, orderOwner, 10)
				return idsOf(projects, "ID"), err
			}, want: newestFirst},
		{name: "project assets", table: "project_assets", column: "updated_at", values: map[string]any{"project_id": "project", "session_id": nil},
			prepare: func(t *testing.T, r *Repository) {
				seedRow(t, r, "projects", map[string]any{"id": "project", "owner_id": orderOwner})
			},
			list: func(r *Repository) ([]string, error) {
				assets, err := r.ProjectRepository().ListAssets(ctx, orderOwner, "project", 10)
				return idsOf(assets, "ID"), err
			}, want: newestFirst},
		{name: "canvas projects", table: "go_canvas_projects", column: "updated_at", values: map[string]any{"session_id": nil},
			list: func(r *Repository) ([]string, error) {
				projects, err := r.ListProjects(ctx, orderOwner)
				return idsOf(projects, "ID"), err
			}, want: newestFirst},
		{name: "administration users", table: "authentication_users", values: map[string]any{"owner_id": nil, "session_id": nil},
			list: func(r *Repository) ([]string, error) {
				users, err := r.ListAdministrationUsers(ctx)
				return idsOf(users, "ID"), err
			}, want: newestFirst},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := openOrderRepository(t)
			if test.prepare != nil {
				test.prepare(t, r)
			}
			for _, id := range orderInsertion {
				values := map[string]any{"id": id}
				for name, value := range scoped {
					values[name] = value
				}
				for name, value := range test.values {
					values[name] = value
				}
				if test.id != "" {
					delete(values, "id")
					values[test.id] = id
				}
				column := test.column
				if column == "" {
					column = "created_at"
				}
				values[column] = orderTime(id)
				seedKnown(t, r, test.table, id, values)
			}
			got, err := test.list(r)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("order = %v, want %v", got, test.want)
			}
		})
	}
}

// seedKnown drops the shared scope columns a table does not have and gives the
// required text columns a value unique to the row.
func seedKnown(t *testing.T, r *Repository, table, id string, values map[string]any) {
	t.Helper()
	known := map[string]any{}
	for name, value := range values {
		var count int
		if err := r.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, name).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 1 {
			known[name] = value
		}
	}
	rows, err := r.db.Query(`SELECT name FROM pragma_table_info(?) WHERE "notnull" = 1 AND dflt_value IS NULL AND type = 'TEXT'
		AND name NOT LIKE '%\_json' ESCAPE '\' AND name NOT LIKE '%\_at' ESCAPE '\'`, table)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if _, found := known[name]; !found {
			known[name] = name + "-" + id
		}
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	seedRow(t, r, table, known)
}

func seedOrderSession(t *testing.T, r *Repository) {
	t.Helper()
	seedRow(t, r, "go_chat_sessions", map[string]any{"id": orderSession, "owner_id": orderOwner})
}

// Stopping a session stops its newest turn.
func TestStopPicksNewestTurnWithinOneSecond1183(t *testing.T) {
	r := openOrderRepository(t)
	for _, id := range []string{"c", "b", "a", "d"} {
		seedRow(t, r, "go_chat_turns", map[string]any{"assistant_message_id": id, "owner_id": orderOwner,
			"session_id": orderSession, "state": "queued", "created_at": orderTime(id)})
	}
	turn, found, err := r.RequestTurnStop(context.Background(), orderOwner, orderSession, []string{"queued"}, time.Now())
	if err != nil || !found || turn.AssistantMessageID != "b" {
		t.Fatalf("stopped turn = %q, found=%v, err=%v, want b", turn.AssistantMessageID, found, err)
	}
}

// The options of the newest turns are read newest first.
func TestRecentTurnOptionsFollowTimeWithinOneSecond1183(t *testing.T) {
	r := openOrderRepository(t)
	for _, id := range orderInsertion {
		seedRow(t, r, "go_chat_turns", map[string]any{"assistant_message_id": id, "owner_id": orderOwner, "session_id": orderSession,
			"options_json": optionsNaming(t, id), "created_at": orderTime(id)})
	}
	options, err := r.RecentSessionTurnOptions(context.Background(), orderOwner, orderSession, 10)
	if got := idsOf(options, "Model"); err != nil || !slices.Equal(got, newestFirst) {
		t.Fatalf("order = %v, want %v, %v", got, newestFirst, err)
	}
}

func optionsNaming(t *testing.T, model string) string {
	t.Helper()
	encoded, err := json.Marshal(chat.TurnOptions{Model: model})
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// A branch copies the messages up to the chosen one: the cut has to follow the
// same order the reader saw.
func TestBranchCutsMessagesByTimeWithinOneSecond1183(t *testing.T) {
	ctx := context.Background()
	r := openOrderRepository(t)
	seedOrderSession(t, r)
	for _, id := range orderInsertion {
		seedRow(t, r, "go_chat_messages", map[string]any{"id": id, "session_id": orderSession, "content": id,
			"image_urls": "[]", "tool_calls": "[]", "created_at": orderTime(id)})
	}
	next := 0
	if _, err := r.BranchSession(ctx, chat.BranchRequest{OwnerID: orderOwner, SessionID: orderSession, MessageID: "c",
		NewSessionID: "branch", TitleTemplate: "{title}", At: time.Now(), ActiveStates: []string{"queued", "running", "waiting_task"},
		NewID: func(kind string) string { next++; return fmt.Sprintf("%s-%d", kind, next) }}); err != nil {
		t.Fatal(err)
	}
	messages, err := r.ListMessages(ctx, orderOwner, "branch")
	if got := idsOf(messages, "Content"); err != nil || !slices.Equal(got, []string{"d", "a", "c"}) {
		t.Fatalf("branch messages = %v, %v", got, err)
	}
}

// The activity of an asset is its latest grant, and assets are listed by it.
func TestAccessKeyAssetsFollowLatestGrantWithinOneSecond1183(t *testing.T) {
	r := openOrderRepository(t)
	for _, id := range orderInsertion {
		seedRow(t, r, "go_chat_sessions", map[string]any{"id": id, "owner_id": orderOwner})
		seedKnown(t, r, "mcp_assets", id, map[string]any{"owner_id": orderOwner, "session_id": id, "created_at": orderTime("d")})
		for index, grant := range []string{"d", id} {
			seedKnown(t, r, "execution_grants", fmt.Sprintf("%s-%d", id, index), map[string]any{
				"owner_id": orderOwner, "session_id": id, "request_id": fmt.Sprintf("%s-%d", id, index), "source": "access_key", "status": "denied", "created_at": orderTime(grant)})
		}
	}
	assets, _, err := r.AccessKeyAssets(context.Background(), orderOwner, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, asset := range assets {
		got = append(got, asset.SessionID)
		if want := orderTime(asset.SessionID); formatTime(asset.LastActivityAt) != want {
			t.Errorf("asset %s last activity = %s, want %s", asset.SessionID, formatTime(asset.LastActivityAt), want)
		}
	}
	// Ties keep the existing session order.
	if want := []string{"e", "f", "b", "c", "a", "d"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

// The cards nobody answered yet are read oldest run first.
func TestPendingGrantsFollowTimeWithinOneSecond1183(t *testing.T) {
	r := openOrderRepository(t)
	for _, id := range orderInsertion {
		shared := map[string]any{"owner_id": orderOwner, "session_id": orderSession, "prepared_input_id": "input-" + id,
			"prepared_input_hash": "hash-" + id, "operation_id": "operation-" + id, "idempotency_key": "key-" + id,
			"plan_step_id": "plan-" + id, "offering_id": "offering", "offering_revision": "v1"}
		seedKnown(t, r, "skill_runs", id, map[string]any{"id": id, "owner_id": orderOwner, "session_id": orderSession, "created_at": orderTime(id)})
		grant := map[string]any{"request_id": "grant-" + id, "status": "pending", "source": "agent_human_decision"}
		step := map[string]any{"run_id": id, "ordinal": 0, "phase": "grant_pending", "grant_request_id": "grant-" + id,
			"review": "unreviewed", "spec_json": `{"offering_id":"offering","offering_revision":"v1"}`}
		for name, value := range shared {
			grant[name], step[name] = value, value
		}
		seedKnown(t, r, "execution_grants", id, grant)
		seedKnown(t, r, "skill_run_steps", id, step)
	}
	grants, err := r.PendingGrants(context.Background(), orderOwner, orderSession, 10)
	if got := idsOf(grants, "RunID"); err != nil || !slices.Equal(got, oldestFirst) {
		t.Fatalf("order = %v, want %v, %v", got, oldestFirst, err)
	}
}

func TestPersonalSkillsFollowTimeWithinOneSecond1183(t *testing.T) {
	r := openOrderRepository(t)
	for _, id := range orderInsertion {
		seedRow(t, r, "personal_skills", map[string]any{"id": id, "owner_id": orderOwner,
			"skill_json": fmt.Sprintf(`{"id":%q}`, id), "created_at": orderTime(id)})
	}
	skills, err := r.ListPersonalSkills(context.Background(), orderOwner)
	if got := idsOf(skills, "ID"); err != nil || !slices.Equal(got, oldestFirst) {
		t.Fatalf("order = %v, want %v, %v", got, oldestFirst, err)
	}
}

// A page of messages must not read the bodies of the whole session: the sort
// runs over the covering index and only the page's rows are looked up.
func TestMessagePageSortsIndexEntriesOnly1183(t *testing.T) {
	r := openOrderRepository(t)
	rows, err := r.db.Query("EXPLAIN QUERY PLAN "+messagePageQuery("session_id = ?"), orderSession, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	plan := ""
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "; "
	}
	for _, want := range []string{"USING INTEGER PRIMARY KEY (rowid=?)", "USING COVERING INDEX idx_go_chat_messages_session_created (session_id=?)"} {
		if !strings.Contains(plan, want) {
			t.Errorf("message page plan lacks %q: %s", want, plan)
		}
	}
	if strings.Contains(plan, "SCAN go_chat_messages") {
		t.Errorf("message page scans the whole table: %s", plan)
	}
}
