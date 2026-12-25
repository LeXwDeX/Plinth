package sqlite

import (
	"strings"
	"testing"
)

// The self-check read runs whenever a reply settles, and an owner's branch refs
// only grow: it must start from the one branch, not walk every ref of the owner.
func TestInheritedSelfCheckTasksStartFromTheBranch1400(t *testing.T) {
	repo := selfCheckTestRepository(t)
	rows, err := repo.db.Query("EXPLAIN QUERY PLAN "+inheritedSelfCheckTasksSQL, "owner-a", "session-a")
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
	if len(plan) == 0 || !strings.HasPrefix(plan[0], "SEARCH ref") || !strings.Contains(plan[0], "branch_session_id=?") {
		t.Fatalf("the read does not start from the branch:\n%s", strings.Join(plan, "\n"))
	}
	for _, detail := range plan {
		if strings.HasPrefix(detail, "SCAN") {
			t.Fatalf("the read scans a table:\n%s", strings.Join(plan, "\n"))
		}
	}
}
