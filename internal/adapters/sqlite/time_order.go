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
