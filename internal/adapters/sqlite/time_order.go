package sqlite

import (
	"slices"

	"github.com/LeXwDeX/Plinth/internal/chat"
)

// Columns written by formatTime hold RFC3339Nano text without trailing
// fractional zeros, so their byte order is not time order inside one second:
// "...52.5881Z" sorts before "...52.588Z". Without the final Z a shorter text
// is a prefix of the later one and sorts first, so a query whose result order
// means time orders and pages by rtrim(column, 'Z') (#1183). That expression
// has no index: the equality columns of the index still narrow the rows and
// SQLite sorts what is left.

// messagePageQuery sorts by the index entries alone and reads the message
// bodies, which can be large, only for the rows of the page.
func messagePageQuery(where string) string {
	return `
		SELECT id, session_id, role, content, image_urls, tool_calls, attachments, multiview, server_generated, created_at, rowid
		FROM go_chat_messages
		WHERE rowid IN (
			SELECT rowid FROM go_chat_messages WHERE ` + where + `
			ORDER BY rtrim(created_at, 'Z') DESC, rowid DESC LIMIT ?)
		ORDER BY rtrim(created_at, 'Z') DESC, rowid DESC`
}

// messagesInTimeOrder finishes a whole-session read that came in index order:
// only rows of the same second can be out of place, and sorting here keeps the
// message bodies out of an SQLite sorter. The sort is stable, so messages of
// one instant keep their rowid order.
func messagesInTimeOrder(messages []chat.Message) []chat.Message {
	slices.SortStableFunc(messages, func(a, b chat.Message) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return messages
}

// The public Task list orders by time as above. Its indexes end in the plain
// created_at text, so they still select the rows (and the active-first group)
// but SQLite sorts the selection in a temporary B-tree. That cost is accepted
// instead of an expression index and its migration (#1269). Median on an Apple
// M4 Pro under other load: 0.03 ms became 2.2 ms for one owner's 5,000 Tasks
// and 21 ms for all 50,000 (TestTaskListSortCost1269 repeats the measurement).
const (
	taskListActiveGroup = `CASE WHEN state IN ('RUNNING', 'MATERIALIZING') THEN 0 ELSE 1 END`
	taskListOrder       = `rtrim(created_at, 'Z') DESC, rowid DESC`
	taskListActiveOrder = taskListActiveGroup + `, ` + taskListOrder
	// taskListAfterCursor continues after the Task the cursor names, by the same
	// key as taskListOrder. The cursor keeps carrying the public Task ID, so
	// cursors handed out earlier stay valid. Offline retention may have removed
	// that Task: every Task of its instant then follows, because repeating one
	// is better than dropping one.
	taskListAfterCursor = `(rtrim(created_at, 'Z') < rtrim(?, 'Z') OR (rtrim(created_at, 'Z') = rtrim(?, 'Z')
		AND rowid < COALESCE((SELECT position.rowid FROM generation_tasks AS position WHERE position.id = ?), 9223372036854775807)))`
)
