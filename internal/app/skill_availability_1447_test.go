package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/registry"
)

// skillRig is the whole application over a fake upstream of this test: the
// chat model answers with the tool calls a message's markers name, and every
// request body the application sends is kept.
type skillRig struct {
	t       *testing.T
	app     *Application
	cookie  *http.Cookie
	logs    *lockedBuffer
	mu      sync.Mutex
	bodies  []upstreamBody
	style   string // personal style Skill saved without apply, as before #548
	howto   string // personal instruction Skill
	turns   int
	session string
}

type upstreamBody struct{ path, body string }

type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

const (
	styleBody1447 = "WATERCOLOUR-BODY-1447 soft washes on rough paper"
	howtoBody1447 = "HOWTO-BODY-1447 list the changes, then make them one at a time"
)

func newSkillRig(t *testing.T) *skillRig {
	t.Helper()
	rig := &skillRig{t: t, logs: &lockedBuffer{}}
	handler, err := registry.New(fakeupstream.Config{ArtifactOrigin: "https://" + fakeAssetHost})
	if err != nil {
		t.Fatal(err)
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		rig.mu.Lock()
		rig.bodies = append(rig.bodies, upstreamBody{r.URL.Path, string(body)})
		rig.mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(fake.Close)
	environment := map[string]string{"PROVIDER_MODE": "live", "AGENT_MODE": "live"}
	for key, value := range fakeOverlayEnvironment(t) {
		environment[key] = strings.ReplaceAll(value, "http://fake-upstream:19000", fake.URL)
	}
	config := shapeConfig(t, defaultSchema(t), environment)
	root := t.TempDir()
	config.Environment, config.Address = "development", "127.0.0.1:0"
	config.DatabasePath, config.StorageRoot = filepath.Join(root, "art-ai.db"), filepath.Join(root, "storage")
	config.LegacyGeneratedImagesRoot = filepath.Join(root, "generated")
	config.AuthMode, config.SessionSecret = "session", strings.Repeat("s", 32)
	config.AdminUsername, config.AdminPassword = "schema-admin", "correct-horse"
	config.AdminName, config.AdminEmail = "Schema 管理员", "admin@example.test"
	rig.app, err = New(config, slog.New(slog.NewTextHandler(rig.logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- rig.app.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("Run did not return after the shutdown")
		}
		_ = rig.app.generation.Close()
	})
	login := rig.request(http.MethodPost, "/api/auth/login", `{"username":"schema-admin","password":"correct-horse"}`, http.StatusOK)
	rig.cookie = login.Result().Cookies()[0]
	rig.style = rig.skill(`{"name":"修图","slug":"fix-1447","prompt":"` + styleBody1447 + `"}`)
	rig.howto = rig.skill(`{"name":"逐处修改","apply":"instruction","prompt":"` + howtoBody1447 + `"}`)
	return rig
}

func (rig *skillRig) request(method, target, body string, want int) *httptest.ResponseRecorder {
	rig.t.Helper()
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Origin", "http://example.com")
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if rig.cookie != nil {
		request.AddCookie(rig.cookie)
	}
	response := httptest.NewRecorder()
	rig.app.server.Handler.ServeHTTP(response, request)
	if response.Code != want {
		rig.t.Fatalf("%s %s = %d %s", method, target, response.Code, response.Body)
	}
	return response
}

func (rig *skillRig) skill(body string) string {
	rig.t.Helper()
	var created struct {
		Skill struct {
			ID string `json:"id"`
		} `json:"skill"`
	}
	response := rig.request(http.MethodPost, rig.app.schema.Chat.Skills.Creation.Route, body, http.StatusCreated)
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || created.Skill.ID == "" {
		rig.t.Fatalf("created Skill = %s", response.Body)
	}
	return created.Skill.ID
}

type effective1447 struct {
	Skills []struct {
		ID string `json:"id"`
	} `json:"skills"`
	StyleModels []struct {
		ModelID   string `json:"model_id"`
		Name      string `json:"name"`
		Supported bool   `json:"supported"`
		Reason    string `json:"reason"`
	} `json:"style_models"`
	UnavailableSkills []struct {
		ID           string `json:"id"`
		Message      string `json:"message"`
		SwitchModels []struct {
			ModelID string `json:"model_id"`
			Name    string `json:"name"`
		} `json:"switch_models"`
	} `json:"unavailable_skills"`
}

func (rig *skillRig) effective(domain, model, locale string) effective1447 {
	rig.t.Helper()
	request := httptest.NewRequest(http.MethodGet, fmt.Sprintf("%s?creative_domain=%s&model_id=%s", rig.app.schema.AgentConfiguration.Routes.Effective, domain, model), nil)
	request.Header.Set("Accept-Language", locale)
	request.AddCookie(rig.cookie)
	response := httptest.NewRecorder()
	rig.app.server.Handler.ServeHTTP(response, request)
	var result effective1447
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil {
		rig.t.Fatalf("effective = %d %s", response.Code, response.Body)
	}
	return result
}

func (e effective1447) has(id string) bool {
	for _, skill := range e.Skills {
		if skill.ID == id {
			return true
		}
	}
	return false
}

func (e effective1447) why(id string) (string, []string) {
	for _, skill := range e.UnavailableSkills {
		if skill.ID == id {
			var models []string
			for _, model := range skill.SwitchModels {
				models = append(models, model.ModelID)
			}
			return skill.Message, models
		}
	}
	return "", nil
}

// send runs one turn in a new session with the model locked, and returns the
// bodies the application sent upstream meanwhile.
func (rig *skillRig) send(model, skill, content string) []upstreamBody {
	rig.t.Helper()
	var session struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rig.request(http.MethodPost, "/api/chat/sessions", `{}`, http.StatusCreated).Body.Bytes(), &session); err != nil {
		rig.t.Fatal(err)
	}
	rig.session = session.ID
	if model != "" {
		rig.request(http.MethodPut, "/api/v1/chat/sessions/"+session.ID+"/model2d", `{"explicit_model_2d":"`+model+`"}`, http.StatusOK)
	}
	rig.mu.Lock()
	rig.bodies = nil
	rig.mu.Unlock()
	message := map[string]any{"content": content}
	if model != "" {
		message["ai_model"] = model
	}
	if skill != "" {
		message["_skill"] = map[string]string{"id": skill, "name": "client name"}
	}
	encoded, _ := json.Marshal(message)
	rig.request(http.MethodPost, "/api/chat/sessions/"+session.ID+"/messages", string(encoded), http.StatusAccepted)
	database := openRawAppDatabase(rig.t, rig.app.config.DatabasePath)
	state := rig.app.schema.Chat.State
	waitForChat(rig.t, "the turn to end", func() (bool, string) {
		var ended int
		_ = database.QueryRow(`SELECT COUNT(*) FROM go_chat_turns WHERE session_id=? AND state IN (?,?)`, session.ID, state.TurnDone, state.TurnError).Scan(&ended)
		return ended == 1, fmt.Sprintf("ended=%d", ended)
	})
	rig.mu.Lock()
	defer rig.mu.Unlock()
	return slices.Clone(rig.bodies)
}

// tasks counts the steps the turn submitted. A finished 3D model also starts a
// free local conversion (#1398), whose timing depends on the machine.
func (rig *skillRig) tasks() int {
	rig.t.Helper()
	var count int
	if err := openRawAppDatabase(rig.t, rig.app.config.DatabasePath).QueryRow(`SELECT COUNT(*) FROM generation_tasks WHERE session_id=? AND capability<>'format-conversion'`, rig.session).Scan(&count); err != nil {
		rig.t.Fatal(err)
	}
	return count
}

// split separates the chat model's requests from the picture creates.
func split1447(bodies []upstreamBody) (chatBodies, pictures []upstreamBody) {
	for _, body := range bodies {
		switch {
		case strings.HasSuffix(body.path, "/chat/completions") || strings.HasSuffix(body.path, "/responses"):
			chatBodies = append(chatBodies, body)
		case strings.Contains(body.body, "a red fox"):
			pictures = append(pictures, body)
		}
	}
	return chatBodies, pictures
}

const drawFox1447 = `draw [[fake:tool:refine_image {"prompt":"a red fox"}]]`

// #1447: with every enabled image model picked in turn, an instruction Skill
// can always be picked, and a style Skill exactly where the model's Offerings
// declare the Skill feature. The list names every enabled model once, with a
// reason in both languages where a style Skill is refused.
func TestSkillAvailabilityFollowsTheSchemaForEveryImageModel1447(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	schema := rig.app.schema.Chat.Skills
	want := map[string]bool{}
	for _, offering := range rig.app.generation.Offerings("") {
		if (offering.Capability == generation.TextToImage || offering.Capability == generation.ImageToImage) &&
			offering.Enabled && rig.app.generation.OfferingAvailable(offering.ID) {
			want[offering.ModelID] = want[offering.ModelID] || slices.Contains(offering.Features, schema.Feature)
		}
	}
	for model, supported := range map[string]bool{
		"gpt-image-2.6-sunburst": true, "nano-banana-3": true, "gemini-nano-banana-3": true, "doubao-seedream-5-5-261028": false,
	} {
		if got, listed := want[model]; listed && got != supported {
			t.Errorf("%s declares the Skill feature = %v, want %v", model, got, supported)
		}
	}
	unsupported := 0
	for model, supported := range want {
		for _, locale := range []string{"zh", "en"} {
			effective := rig.effective("image", model, locale)
			if !effective.has(rig.howto) {
				t.Errorf("%s: the instruction Skill is unavailable", model)
			}
			if effective.has(rig.style) != supported {
				t.Errorf("%s: style Skill available = %v, want %v", model, !supported, supported)
			}
			listed := map[string]bool{}
			for _, entry := range effective.StyleModels {
				if _, twice := listed[entry.ModelID]; twice || entry.Name == "" || entry.Supported == (entry.Reason != "") {
					t.Errorf("%s entry = %+v", locale, entry)
				}
				listed[entry.ModelID] = entry.Supported
			}
			if fmt.Sprint(listed) != fmt.Sprint(want) {
				t.Errorf("listed models = %v, want %v", listed, want)
			}
			if supported {
				continue
			}
			unsupported++
			message, models := effective.why(rig.style)
			reason := schema.StyleModelReason(model)
			if locale == "en" {
				reason = rig.app.schema.Localization.Bundles["en"].Fields["chat.skills.style_model_reasons[id="+model+"].reason"]
			}
			if reason == "" || !strings.Contains(message, reason) || len(models) == 0 || !want[models[0]] {
				t.Errorf("%s %s: message %q, switch to %v", model, locale, message, models)
			}
		}
	}
	if unsupported == 0 {
		t.Fatal("no enabled model refuses style Skills: the test checked no reason")
	}
	// The catalog names each Skill's type; one saved without apply is a style Skill.
	var listed struct {
		Skills []struct {
			ID    string `json:"id"`
			Tool  string `json:"tool"`
			Apply string `json:"apply"`
		} `json:"skills"`
	}
	if err := json.Unmarshal(rig.request(http.MethodGet, "/api/v1/chat/skills", "", http.StatusOK).Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	types := map[string]string{}
	for _, skill := range listed.Skills {
		types[skill.ID] = skill.Apply
		if skill.Tool != "" && skill.Apply != "" {
			t.Errorf("a system Skill carries the type %q", skill.Apply)
		}
	}
	if types[rig.style] != "generation-prompt" || types[rig.howto] != "instruction" {
		t.Errorf("types = %v", types)
	}
	// No model picked: the Agent chooses one that takes the Skill.
	if auto := rig.effective("image", "", "zh"); !auto.has(rig.style) || !auto.has(rig.howto) {
		t.Fatalf("with the model left to the Agent: %+v", auto)
	}
	// A 3D stage: the instruction Skill stays, the style Skill says why not.
	stage := rig.effective("model-3d", "", "zh")
	message, models := stage.why(rig.style)
	if !stage.has(rig.howto) || stage.has(rig.style) || message != rig.app.schema.Content.Messages["ui.workspace.skills.unavailable_stage"] || len(models) != 0 {
		t.Fatalf("3D stage: message %q, models %v, %+v", message, models, stage)
	}
	// The system Skills of a 2D tool say the same there, not that they are off.
	for _, skill := range schema.SystemSkills {
		if got, _ := stage.why(skill.ID); got != message {
			t.Errorf("3D stage: %s message %q", skill.ID, got)
		}
	}
}

// #1447: a style Skill stays picked across turns; a step that writes no picture
// prompt runs as without it instead of being refused as an unsupported model.
func TestPickedStyleSkillDoesNotStopA3DStep1447(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	bodies := rig.send("", rig.style, `model [[fake:tool:create_model_3d {"prompt":"a red fox"}]]`)
	if rig.tasks() != 1 {
		t.Fatalf("%d tasks, want 1", rig.tasks())
	}
	_, creates := split1447(bodies)
	for _, create := range creates {
		if strings.Contains(create.body, styleBody1447) {
			t.Fatalf("the 3D request carries the style Skill: %s", create.body)
		}
	}
}

// #1447: a picked style Skill reaches each supported model's request with its
// whole body; quality goes to the models that have the parameter only.
func TestPickedStyleSkillReachesEverySupportedModel1447(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	checked := 0
	for _, model := range rig.effective("image", "", "zh").StyleModels {
		if !model.Supported {
			continue
		}
		checked++
		_, pictures := split1447(rig.send(model.ModelID, rig.style, drawFox1447))
		if len(pictures) != 1 || !strings.Contains(pictures[0].body, styleBody1447) {
			t.Fatalf("%s: picture requests = %+v", model.ModelID, pictures)
		}
		var declared bool
		for _, offering := range rig.app.generation.Offerings(generation.TextToImage) {
			for _, parameter := range offering.Parameters {
				declared = declared || offering.ModelID == model.ModelID && parameter.Semantic == generation.SemanticQuality
			}
		}
		if sent := strings.Contains(pictures[0].body, `"quality":"max"`); sent != declared || !declared && strings.Contains(pictures[0].body, `"quality"`) {
			t.Fatalf("%s: declares quality = %v, request %s", model.ModelID, declared, pictures[0].body)
		}
		if strings.HasPrefix(model.ModelID, "gpt-image") != declared {
			t.Fatalf("%s: declares quality = %v", model.ModelID, declared)
		}
	}
	if checked < 3 {
		t.Fatalf("checked %d models", checked)
	}
}

// #1447: a picked instruction Skill is in the Agent's context of every round
// of the turn, also with a model that takes no style Skill, and in neither the
// picture prompt nor the logs.
func TestPickedInstructionSkillGoesToTheAgentOnly1447(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	rounds, pictures := split1447(rig.send("doubao-seedream-5-5-261028", rig.howto, drawFox1447))
	carrying := 0
	for _, round := range rounds {
		if strings.Contains(round.body, drawnMarker1447) && strings.Contains(round.body, howtoBody1447) && strings.Contains(round.body, howtoBlock1447) {
			carrying++
		}
	}
	if carrying < 2 {
		t.Fatalf("%d of %d Agent rounds carry the instruction body, want every round of the turn (at least 2)", carrying, len(rounds))
	}
	if len(pictures) != 1 || strings.Contains(pictures[0].body, "HOWTO-BODY") || strings.Contains(pictures[0].body, "Selected Skill reference") {
		t.Fatalf("picture requests = %+v", pictures)
	}
	if strings.Contains(rig.logs.String(), "HOWTO-BODY") {
		t.Fatal("the instruction body is in the logs")
	}
}

// drawnMarker1447 is in every request of the turn itself, not in the title's.
const drawnMarker1447 = "refine_image"

// #1447: a style Skill on Seedream, named by the Agent or picked by the
// person, is refused with the reason and the models that take it, and nothing
// is submitted. A turn that names no model goes to one that takes the Skill.
func TestStyleSkillOnAnUnsupportedModelIsRefusedBeforeSubmission1447(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	rig := newSkillRig(t)
	const seedream = "doubao-seedream-5-5-261028"
	named := `draw [[fake:tool:refine_image {"prompt":"a red fox","model":"` + seedream + `","skill":"fix-1447"}]]`
	for name, turn := range map[string][3]string{
		"named by the Agent":   {"", "", named},
		"picked by the person": {seedream, rig.style, drawFox1447},
	} {
		rounds, pictures := split1447(rig.send(turn[0], turn[1], turn[2]))
		answer := rounds[len(rounds)-1].body
		if len(pictures) != 0 || rig.tasks() != 0 {
			t.Errorf("%s: %d picture requests, %d tasks", name, len(pictures), rig.tasks())
		}
		if !strings.Contains(answer, rig.app.schema.Chat.Skills.StyleModelReason(seedream)) || !strings.Contains(answer, "nano-banana-3") {
			t.Errorf("%s: the Agent was not told why: %s", name, answer[max(0, len(answer)-1500):])
		}
	}
	_, pictures := split1447(rig.send("", rig.style, `draw [[fake:tool:refine_image {"prompt":"a red fox"}]]`))
	if len(pictures) != 1 || !strings.Contains(pictures[0].body, styleBody1447) {
		t.Fatalf("without a model: picture requests = %+v", pictures)
	}
}
