package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// #1461 over HTTP, on the fake providers and the fake Agent: the person picks a
// 3D model with `@`, and the tool call, the prepared input and the Task all
// use exactly that model, not the newest or the selected one.
func TestMentionedModelIsTheOneTheAgentToolWorksOn(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	f := newMultiviewHTTP(t)
	turns := map[string]int{}
	send := func(body map[string]any) {
		t.Helper()
		encoded, _ := json.Marshal(body)
		if response := f.do(http.MethodPost, "/api/chat/sessions/"+f.session+"/messages", string(encoded)); response.Code != http.StatusAccepted {
			t.Fatalf("send %s: %d %s", encoded, response.Code, response.Body)
		}
		turns[f.session]++
		f.waitTurns(turns[f.session])
	}
	mention := func(token, task string) []map[string]any {
		return []map[string]any{{"token": token, "kind": "model", "taskId": task}}
	}
	type message struct {
		Role, Content, Attachments string
	}
	last := func(role string) message {
		t.Helper()
		found := message{Role: role}
		if err := f.database.QueryRow(`SELECT content, attachments FROM go_chat_messages WHERE session_id=? AND role=? ORDER BY rowid DESC LIMIT 1`,
			f.session, role).Scan(&found.Content, &found.Attachments); err != nil {
			t.Fatal(err)
		}
		return found
	}
	// retextures lists the model each retexture step of the open session works on, oldest first.
	retextures := func() (sources []string) {
		t.Helper()
		rows, err := f.database.Query(`SELECT p.payload_json FROM execution_grants g JOIN generation_prepared_inputs p ON p.id=g.prepared_input_id
			WHERE g.session_id=? AND g.offering_id LIKE '%/retexture' AND g.status='bound' ORDER BY g.rowid`, f.session)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err := rows.Scan(&payload); err != nil {
				t.Fatal(err)
			}
			var prepared struct {
				NormalizedInput struct {
					SourceTask string `json:"source_task"`
				} `json:"normalized_input"`
			}
			if err := json.Unmarshal([]byte(payload), &prepared); err != nil {
				t.Fatal(err)
			}
			sources = append(sources, prepared.NormalizedInput.SourceTask)
		}
		return sources
	}

	// toolSource is the model the Agent's last retexture_model call named.
	toolSource := func() string {
		t.Helper()
		var stored string
		if err := f.database.QueryRow(`SELECT tool_calls FROM go_chat_messages WHERE session_id=? AND role='assistant' ORDER BY rowid DESC LIMIT 1`, f.session).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		var calls []struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}
		var arguments struct {
			Source string `json:"source_task_id"`
		}
		if json.Unmarshal([]byte(stored), &calls) != nil || len(calls) != 1 || calls[0].Name != "retexture_model" ||
			json.Unmarshal([]byte(calls[0].Arguments), &arguments) != nil {
			t.Fatalf("tool calls = %s", stored)
		}
		return arguments.Source
	}
	// pick answers the card that asks which service does the step.
	pick := func(selection []map[string]any) {
		t.Helper()
		send(map[string]any{"content": "第一个", "selection": selection})
	}

	// Two finished models. The newer one stays selected on the stage all along.
	if response := f.do(http.MethodPut, "/api/v1/chat/sessions/"+f.session+"/model3d", `{"explicit_model_3d":"meshy-7.5"}`); response.Code != http.StatusOK {
		t.Fatalf("lock the model %d %s", response.Code, response.Body)
	}
	var models []string
	for _, content := range []string{"做个3D模型：一只木盒", "做个3D模型：一只木碗"} {
		send(map[string]any{"content": content, "ai_model": "meshy-7.5", "creative_domain": "model-3d"})
		var task string
		if err := f.database.QueryRow(`SELECT t.id FROM generation_tasks t
			WHERE t.session_id=? AND t.state='SUCCEEDED' ORDER BY t.rowid DESC LIMIT 1`, f.session).Scan(&task); err != nil {
			t.Fatal(err)
		}
		models = append(models, task)
	}
	if models[0] == models[1] {
		t.Fatalf("models = %v", models)
	}
	parent, stage := f.session, []map[string]any{{"kind": "model", "taskId": models[1]}}

	// Writing the reference alone starts no 3D step (the fake Agent answers any
	// plain sentence with a picture, so only the 3D steps say something here).
	send(map[string]any{"content": "@3Dv1 是哪个？", "mentions": mention("@3Dv1", models[0])})
	if got := retextures(); len(got) != 0 {
		t.Fatalf("a reference alone ran a 3D step: %v", got)
	}

	// Picked by its version name while the newer one is selected.
	send(map[string]any{"content": "给 @3Dv1 换贴图，暖色木纹", "mentions": mention("@3Dv1", models[0]), "selection": stage})
	if user := last("user"); !strings.HasPrefix(user.Content, "给 @model1 换贴图") {
		t.Fatalf("stored message = %+v", user)
	}
	if source := toolSource(); source != "@model1" {
		t.Fatalf("retexture_model was called with %q", source)
	}
	pick(stage)
	got := retextures()
	if len(got) != 1 || got[0] != models[0] {
		t.Fatalf("retexture sources = %v; want %s", got, models[0])
	}

	// The other one, by its handle.
	send(map[string]any{"content": "给 @model2 换贴图，冷色金属"})
	if source := toolSource(); source != "@model2" {
		t.Fatalf("retexture_model was called with %q", source)
	}
	pick(nil)
	if got = retextures(); len(got) != 2 || got[1] != models[1] {
		t.Fatalf("retexture sources = %v; want %s", got, models[1])
	}

	// A branch keeps the handle, and the inherited model is still the source.
	var answer string
	if err := f.database.QueryRow(`SELECT id FROM go_chat_messages WHERE session_id=? AND role='assistant' ORDER BY rowid DESC LIMIT 1`, parent).Scan(&answer); err != nil {
		t.Fatal(err)
	}
	branched := f.do(http.MethodPost, "/api/v1/chat/sessions/"+parent+"/branch", `{"messageId":"`+answer+`"}`)
	var branch struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	if branched.Code != http.StatusCreated || json.Unmarshal(branched.Body.Bytes(), &branch) != nil || branch.Session.ID == "" {
		t.Fatalf("branch %d %s", branched.Code, branched.Body)
	}
	f.session = branch.Session.ID
	if response := f.do(http.MethodPut, "/api/v1/chat/sessions/"+f.session+"/approval", `{"approvalMode":"auto"}`); response.Code != http.StatusOK {
		t.Fatalf("approval mode %d %s", response.Code, response.Body)
	}
	send(map[string]any{"content": "给 @3Dv1 换贴图，青铜", "mentions": mention("@3Dv1", models[0])})
	if user := last("user"); !strings.HasPrefix(user.Content, "给 @model1 换贴图") {
		t.Fatalf("branch message = %+v", user)
	}
	pick(nil)
	if got = retextures(); len(got) != 1 || got[0] != models[0] {
		t.Fatalf("branch retexture sources = %v; want %s", got, models[0])
	}

	// Another session of the same person cannot use it: the text stays as
	// written, no step runs and the turn says the model cannot be used.
	create := f.do(http.MethodPost, "/api/chat/sessions", `{}`)
	var other struct {
		ID string `json:"id"`
	}
	if create.Code != http.StatusCreated || json.Unmarshal(create.Body.Bytes(), &other) != nil {
		t.Fatalf("create session %d %s", create.Code, create.Body)
	}
	f.session = other.ID
	send(map[string]any{"content": "给 @3Dv1 换贴图", "mentions": mention("@3Dv1", models[0])})
	if user := last("user"); user.Content != "给 @3Dv1 换贴图" || strings.Contains(user.Attachments, models[0]) {
		t.Fatalf("foreign model reached the message: %+v", user)
	}
	if got = retextures(); len(got) != 0 {
		t.Fatalf("a foreign model was processed: %v", got)
	}
	var options string
	if err := f.database.QueryRow(`SELECT options_json FROM go_chat_turns WHERE session_id=?`, f.session).Scan(&options); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(options, `"UnavailableModels":["@3Dv1"]`) {
		t.Fatalf("turn options = %s", options)
	}
}
