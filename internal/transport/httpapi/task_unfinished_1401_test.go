package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

type unfinishedPage1401 struct {
	Tasks []struct {
		ID generation.TaskID `json:"id"`
	} `json:"tasks"`
	NextCursor string `json:"next_cursor"`
}

func readUnfinished1401(t *testing.T, handler http.Handler, query url.Values, owner string) unfinishedPage1401 {
	t.Helper()
	response := serveTaskHistoryRequest(handler, "/api/v1/tasks?"+query.Encode(), owner)
	if response.Code != http.StatusOK {
		t.Fatalf("list %v: status=%d body=%s", query, response.Code, response.Body)
	}
	var page unfinishedPage1401
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page
}

// The list the page restores its running Tasks from (#1401) leaves the ended
// ones out on the server, under the query name the Schema declares.
func TestNativeTaskListReturnsUnfinishedTasksOnly1401(t *testing.T) {
	t.Parallel()
	var declared string
	module, handler, _ := newHTTPHarnessWithApplication(t, []string{"admin"}, func(application *catalog.ApplicationSchema) {
		declared = application.TaskHistory.API.Query.Unfinished
		application.TaskHistory.API.Query.Unfinished = "at_work"
		application.TaskHistory.Values.Enabled = "yes"
	})
	if declared == "" {
		t.Fatal("the default Catalog does not declare the unfinished query")
	}
	running := submitHistoryFixture(t, module, "owner-a", generation.TextToImage, "still running")
	foreign := submitHistoryFixture(t, module, "owner-b", generation.TextToImage, "another owner")
	const ended = 55 // More than the page of 50 the browser asks for.
	for range ended {
		accepted := submitHistoryFixture(t, module, "owner-a", generation.TextToImage, "ended")
		if _, err := module.Cancel(context.Background(), "owner-a", accepted.TaskID); err != nil {
			t.Fatal(err)
		}
	}

	page := readUnfinished1401(t, handler, url.Values{"limit": {"50"}, "at_work": {"yes"}}, "owner-a")
	if len(page.Tasks) != 1 || page.Tasks[0].ID != running.TaskID || page.NextCursor != "" {
		t.Fatalf("unfinished list = %+v", page)
	}
	// The caller is an administrator here and still reads only their own.
	page = readUnfinished1401(t, handler, url.Values{"at_work": {"yes"}}, "owner-b")
	if len(page.Tasks) != 1 || page.Tasks[0].ID != foreign.TaskID {
		t.Fatalf("other owner's list = %+v", page)
	}
	// Without the declared value the list keeps its meaning.
	for _, query := range []url.Values{{"limit": {"50"}}, {"limit": {"50"}, "at_work": {"no"}}} {
		if page := readUnfinished1401(t, handler, query, "owner-a"); len(page.Tasks) != 50 || page.NextCursor == "" {
			t.Fatalf("plain list %v: tasks=%d cursor=%q", query, len(page.Tasks), page.NextCursor)
		}
	}
}

// A custom Catalog without the declaration starts and lists as before.
func TestNativeTaskListWithoutTheUnfinishedDeclaration1401(t *testing.T) {
	t.Parallel()
	module, handler, _ := newHTTPHarnessWithApplication(t, []string{"user"}, func(application *catalog.ApplicationSchema) {
		application.TaskHistory.API.Query.Unfinished = ""
	})
	accepted := submitHistoryFixture(t, module, "owner-a", generation.TextToImage, "ended")
	if _, err := module.Cancel(context.Background(), "owner-a", accepted.TaskID); err != nil {
		t.Fatal(err)
	}
	for _, query := range []url.Values{{"unfinished": {"1"}}, {"": {"1"}}} {
		if page := readUnfinished1401(t, handler, query, "owner-a"); len(page.Tasks) != 1 {
			t.Fatalf("list %v = %+v", query, page)
		}
	}
}
