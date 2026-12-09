package sqlite

import (
	"path/filepath"
	"strings"
	"testing"
)

// #906: the sweep reads the pending three-view cards (a pending Agent grant) in
// batches by request ID. The grant table only grows, so that read must start from
// the small set of pending Agent grants and not walk every grant of the table.
func TestUnansweredSkillGrantSweepStartsFromThePendingAgentGrants(t *testing.T) {
	repo, err := openTestRepository(filepath.Join(t.TempDir(), "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	arguments := []any{"", "done", "error", "", "", 100}
	rows, err := repo.db.Query("EXPLAIN QUERY PLAN "+unansweredSkillGrantsSQL(2), arguments...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, detail := range plan {
		if strings.Contains(detail, "execution_grants") && strings.Contains(detail, "execution_grants_pending_agent") {
			return
		}
	}
	t.Fatalf("the sweep does not read execution_grants through execution_grants_pending_agent:\n%s", strings.Join(plan, "\n"))
}
