package httpapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/adapters/sqlite/sqlitetest"
	"github.com/LeXwDeX/Plinth/internal/authentication"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// boardChainBrowser is a server whose owner-a has one running step made from
// two references, their own board layer and an asset of owner-b, both recorded
// as board pictures. boardAssets is the stored value of that record.
func boardChainBrowser(t *testing.T, boardAssets string) (http.Handler, func(username string) *http.Cookie) {
	t.Helper()
	users := &authDirectory{byUsername: map[string]authentication.UserRecord{}, byID: map[string]authentication.UserRecord{}}
	for _, user := range []authentication.UserRecord{{ID: "owner-a", Username: "user-a"}, {ID: "owner-b", Username: "user-b"}} {
		user.PasswordHash = "$2b$04$UVs2NmHqVLnDFtkcPXeOhuCLZNX27fLFYc/TbHf7w5wkWsWZXCP2."
		user.Nickname, user.Email, user.Active = user.Username, user.Username+"@example.test", true
		users.byUsername[user.Username], users.byID[user.ID] = user, user
	}
	_, handler, _, _ := newHTTPHarnessWithServices(t, []string{"user"}, nil,
		func(config *authentication.Config) { config.Directory = users }, nil, nil,
		func(t *testing.T, path string) { seedBoardChain(t, path, boardAssets) })
	return handler, func(username string) *http.Cookie {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"`+username+`","password":"correct-horse"}`))
		request.Header.Set("Origin", "http://example.com")
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK || len(response.Result().Cookies()) != 1 {
			t.Fatalf("login %s: %d %s", username, response.Code, response.Body.String())
		}
		return response.Result().Cookies()[0]
	}
}

func seedBoardChain(t *testing.T, path, boardAssets string) {
	t.Helper()
	ctx := context.Background()
	repository, err := sqlitetest.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer repository.Close()
	created := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	if _, err := repository.CreateSession(ctx, chat.Session{ID: "session-a", OwnerID: "owner-a", OwnerName: "A", Title: "a", CreatedAt: created, UpdatedAt: created}); err != nil {
		t.Fatal(err)
	}
	for id, owner := range map[generation.AssetID]generation.OwnerID{"own-layer": "owner-a", "foreign-layer": "owner-b"} {
		if err := repository.CreateInputAsset(ctx, generation.InputAsset{ID: id, OwnerID: owner, StorageKey: string(id) + ".png",
			OriginalFilename: "layer.png", AssetType: "image", MediaType: "image/png", Size: 9, SHA256: "sha-" + string(id)}); err != nil {
			t.Fatal(err)
		}
	}
	references := `{"images":["own-layer","foreign-layer"]}`
	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	offering, _ := json.Marshal(generation.Offering{ID: "model", Parameters: []schema.Parameter{
		{Name: "images", Type: "asset-array", Semantic: schema.SemanticReferenceImage}}})
	const stamp = "2026-01-01T00:01:00Z"
	for _, row := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO generation_prepared_inputs(id,owner_id,session_id,input_hash,payload_json,created_at)
			VALUES ('prepared','owner-a','session-a','hash',json_object('board_assets',json(?)),?)`, []any{boardAssets, stamp}},
		{`INSERT INTO generation_tasks(id,owner_id,session_id,capability,offering_json,input_json,request_hash,state,version,created_at,updated_at)
			VALUES ('step','owner-a','session-a','image-to-3d',?,?,'h','RUNNING',1,?,?)`, []any{string(offering), references, stamp, stamp}},
		{`INSERT INTO generation_attempts(id,task_id,ordinal,offering_json,state,submission_key,started_at,updated_at)
			VALUES ('attempt','step',1,'{}','RUNNING','key',?,?)`, []any{stamp, stamp}},
		{`INSERT INTO execution_grants(request_id,owner_id,session_id,offering_id,offering_revision,prepared_input_id,prepared_input_hash,
			idempotency_key,operation_id,status,task_id,source,request_version,created_at,updated_at)
			VALUES ('grant','owner-a','session-a','model','r1','prepared','hash','idem','op','bound','step','human_browser',1,?,?)`, []any{stamp, stamp}},
	} {
		if _, err := database.Exec(row.query, row.args...); err != nil {
			t.Fatal(err)
		}
	}
}

func stepInputsOf(t *testing.T, response *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	var page struct {
		Nodes []struct {
			TaskID string           `json:"task_id"`
			Inputs []map[string]any `json:"inputs"`
		} `json:"nodes"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &page) != nil {
		t.Fatalf("chain: %d %s", response.Code, response.Body.String())
	}
	for _, node := range page.Nodes {
		if node.TaskID == "step" {
			return node.Inputs
		}
	}
	t.Fatalf("no step in %s", response.Body.String())
	return nil
}

// #1264: the pictures of a step are for the owner of the session only, and a
// frozen reference to another owner's asset is never named, whatever the board
// record says.
func TestChainInputsStayWithTheirOwner1264(t *testing.T) {
	t.Parallel()
	handler, login := boardChainBrowser(t, `["own-layer","foreign-layer"]`)
	mine := grantTestRequest(t, handler, login("user-a"), http.MethodGet, lineagePath("session-a")+"?limit=10", "", "")
	want := []map[string]any{{"asset_id": "own-layer", "source": "upload", "from_board": true, "url": "/api/v1/assets/own-layer"}}
	if got := stepInputsOf(t, mine); !reflect.DeepEqual(got, want) {
		t.Fatalf("inputs = %v, want %v", got, want)
	}
	for _, leaked := range []string{"foreign-layer", "owner-b"} {
		if strings.Contains(mine.Body.String(), leaked) {
			t.Fatalf("the chain names %s: %s", leaked, mine.Body.String())
		}
	}
	other := login("user-b")
	for _, query := range []string{"", "?limit=10"} {
		theirs := grantTestRequest(t, handler, other, http.MethodGet, lineagePath("session-a")+query, "", "")
		if theirs.Code != http.StatusNotFound || strings.Contains(theirs.Body.String(), "layer") {
			t.Fatalf("another owner read %q: %d %s", query, theirs.Code, theirs.Body.String())
		}
	}
}

// #1264: when the board record cannot be read, the chain still answers, without
// the mark, and the server logs why under the request ID the client got.
func TestChainAnswersAndLogsWhenBoardMarksAreUnreadable1264(t *testing.T) {
	t.Parallel()
	handler, login := boardChainBrowser(t, `[{"not":"an id"}]`)
	response := grantTestRequest(t, handler, login("user-a"), http.MethodGet, lineagePath("session-a")+"?limit=10", "", "")
	want := []map[string]any{{"asset_id": "own-layer", "source": "upload", "url": "/api/v1/assets/own-layer"}}
	if got := stepInputsOf(t, response); !reflect.DeepEqual(got, want) {
		t.Fatalf("inputs = %v, want %v", got, want)
	}
	requestID := response.Header().Get("X-Request-ID")
	value, found := harnessLogs.Load(t)
	if !found || requestID == "" {
		t.Fatalf("no server log or request ID (%q)", requestID)
	}
	var warned []string
	for _, line := range strings.Split(value.(*syncBuffer).String(), "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(line, "画板标记读取失败") {
			warned = append(warned, line)
		}
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "request_id="+requestID) || !strings.Contains(warned[0], "session_id=session-a") ||
		!strings.Contains(warned[0], "decode board assets") {
		t.Fatalf("warnings = %q", warned)
	}
	if strings.Contains(warned[0], "an id") || strings.Contains(warned[0], "own-layer") {
		t.Fatalf("the warning carries stored content: %q", warned[0])
	}
}
