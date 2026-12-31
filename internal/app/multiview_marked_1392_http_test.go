package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// sendViews posts the panel's request with one uploaded picture per view, in
// their order; unlike sendMultiview a view may be named twice.
func (f *multiviewHTTP) sendViews(model, group string, views ...string) (*httptest.ResponseRecorder, []any) {
	f.t.Helper()
	var urls []string
	var assets []any
	var entries []map[string]string
	for index, view := range views {
		id, url := f.upload(fmt.Sprintf("view-%d.png", index), uint8(20+30*index))
		urls, assets = append(urls, url), append(assets, id)
		entries = append(entries, map[string]string{"view": view, "asset_id": id})
	}
	request := map[string]any{"model": model, "views": entries}
	if group != "" {
		request["group"] = group
	}
	body, _ := json.Marshal(map[string]any{"content": "用这几张图生成 3D 模型", "image_urls": urls, "multiview": request})
	return f.do(http.MethodPost, "/api/chat/sessions/"+f.session+"/messages", string(body)), assets
}

// #1392 over HTTP: a view named twice is refused at once for a model that takes
// each view once, and for any three-view group; Rodin takes it, with five
// pictures and no front of its own to insist on, and freezes the marks.
func TestMultiviewRequestMayRepeatAViewOnlyForAMarkedModel(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	f := newMultiviewHTTP(t)
	for name, refused := range map[string]struct {
		model, group string
		views        []string
	}{
		"Tripo repeats a view":    {"tripo-v3.1-multiview", "", []string{"front", "left", "left"}},
		"Meshy repeats a view":    {"meshy-7.5-multiview", "", []string{"front", "top", "top"}},
		"a group repeats a view":  {"rodin-gen-2.5", "run-1", []string{"front", "left", "left"}},
		"Rodin with an odd view":  {"rodin-gen-2.5", "", []string{"front", "inside"}},
		"Rodin with six pictures": {"rodin-gen-2.5", "", []string{"front", "left", "back", "right", "top", "top"}},
	} {
		if response, _ := f.sendViews(refused.model, refused.group, refused.views...); response.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, response.Code, response.Body)
		}
	}
	if stored := f.storedMessages(); stored != 0 {
		t.Fatalf("refused requests stored %d messages", stored)
	}

	response, assets := f.sendViews("rodin-gen-2.5", "", "left", "unknown", "front", "left", "top")
	if response.Code != http.StatusAccepted {
		t.Fatalf("send: %d %s", response.Code, response.Body)
	}
	f.waitTurns(1)
	var payload string
	if err := f.database.QueryRow(`SELECT payload_json FROM generation_prepared_inputs WHERE payload_json LIKE '%rodin-gen-2.5/image-to-3d%'`).Scan(&payload); err != nil {
		t.Fatalf("no Rodin step was prepared: %v; messages=%s", err, f.do(http.MethodGet, "/api/chat/sessions/"+f.session+"/messages", "").Body)
	}
	var prepared struct {
		NormalizedInput map[string]any `json:"normalized_input"`
	}
	if err := json.Unmarshal([]byte(payload), &prepared); err != nil {
		t.Fatal(err)
	}
	wantAssets := []any{assets[2], assets[0], assets[1], assets[3], assets[4]}
	if got := prepared.NormalizedInput; !reflect.DeepEqual(got["reference_assets"], wantAssets) ||
		!reflect.DeepEqual(got["reference_image_labels"], []any{"F", "L", "?", "L", "U"}) {
		t.Fatalf("frozen input = %v, want the front first and every mark on its picture", got)
	}
	// The person reads the views by name on the card; the upstream's marks and
	// their parameter stay on the server.
	card := f.do(http.MethodGet, "/api/chat/sessions/"+f.session+"/messages", "").Body.String()
	if strings.Contains(card, "reference_image_labels") || strings.Contains(card, `"mark"`) {
		t.Fatalf("the conversation names the marks: %s", card)
	}
}

// Regenerating a reply sends the stored request again (#65). The four views of
// before #1392 pass the checks a request now meets, for both older models.
func TestMultiviewFourViewRequestIsAcceptedWhenSentAgain(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	f := newMultiviewHTTP(t)
	for index, model := range []string{"tripo-v3.1-multiview", "meshy-7.5-multiview"} {
		if response, _ := f.sendViews(model, "", "front", "left", "back", "right"); response.Code != http.StatusAccepted {
			t.Fatalf("%s: %d %s", model, response.Code, response.Body)
		}
		f.waitTurns(2*index + 1)
		var stored, urls string
		if err := f.database.QueryRow(`SELECT multiview, image_urls FROM go_chat_messages WHERE role='user' ORDER BY created_at DESC LIMIT 1`).Scan(&stored, &urls); err != nil || !strings.Contains(stored, model) {
			t.Fatalf("%s: stored request %q, %v", model, stored, err)
		}
		body := fmt.Sprintf(`{"content":"用这几张图生成 3D 模型","image_urls":%s,"multiview":%s}`, urls, stored)
		if response := f.do(http.MethodPost, "/api/chat/sessions/"+f.session+"/messages", body); response.Code != http.StatusAccepted {
			t.Fatalf("%s sent again: %d %s", model, response.Code, response.Body)
		}
		f.waitTurns(2*index + 2)
	}
}
