package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/registry"
)

// mcpFakeUpstreamClient runs the application, its Providers wired to a fake
// upstream of this test, and returns the owner and an external MCP client with
// that person's key.
func mcpFakeUpstreamClient(t *testing.T) (*Application, generation.OwnerID, *mcpTestClient) {
	t.Helper()
	handler, err := registry.New(fakeupstream.Config{ArtifactOrigin: "https://" + fakeAssetHost})
	if err != nil {
		t.Fatal(err)
	}
	fake := httptest.NewServer(handler)
	t.Cleanup(fake.Close)
	environment := map[string]string{"PROVIDER_MODE": "live", "AGENT_MODE": "live"}
	for key, value := range fakeOverlayEnvironment(t) {
		environment[key] = strings.ReplaceAll(value, "http://fake-upstream:19000", fake.URL)
	}
	config := shapeConfig(t, defaultSchema(t), environment)
	root := t.TempDir()
	config.Environment, config.Address, config.MCPPublicAddress = "development", "127.0.0.1:0", "127.0.0.1:0"
	config.DatabasePath, config.StorageRoot = filepath.Join(root, "art-ai.db"), filepath.Join(root, "storage")
	config.LegacyGeneratedImagesRoot = filepath.Join(root, "generated")
	config.AuthMode, config.SessionSecret = "session", strings.Repeat("s", 32)
	config.AdminUsername, config.AdminPassword = "schema-admin", "correct-horse"
	config.AdminName, config.AdminEmail = "Schema 管理员", "admin@example.test"
	application, err := New(config, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = application.generation.Close() })

	main := application.server.Handler
	login := httptest.NewRecorder()
	loginRequest := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"username":"schema-admin","password":"correct-horse"}`))
	loginRequest.Header.Set("Content-Type", "application/json")
	main.ServeHTTP(login, loginRequest)
	if login.Code != http.StatusOK || len(login.Result().Cookies()) != 1 {
		t.Fatalf("login = %d %s", login.Code, login.Body.String())
	}
	var account struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &account); err != nil || account.User.ID == "" {
		t.Fatalf("login answer = %s err=%v", login.Body.String(), err)
	}
	create := httptest.NewRecorder()
	createRequest := httptest.NewRequest(http.MethodPost, "/api/v1/account/access-keys", strings.NewReader(`{"name":"masked edit","scopes":["generate"]}`))
	createRequest.Header.Set("Content-Type", "application/json")
	createRequest.Header.Set("Origin", "http://example.com")
	createRequest.AddCookie(login.Result().Cookies()[0])
	main.ServeHTTP(create, createRequest)
	var created struct {
		Key string `json:"key"`
	}
	if create.Code != http.StatusCreated || json.Unmarshal(create.Body.Bytes(), &created) != nil {
		t.Fatalf("create key = %d %s", create.Code, create.Body.String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- application.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("Run did not return after the shutdown")
		}
	})
	var address string
	for deadline := time.Now().Add(10 * time.Second); address == "" && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		address = application.MCPAddress()
	}
	if address == "" {
		t.Fatal("the listener did not bind")
	}
	return application, generation.OwnerID(account.User.ID), &mcpTestClient{t: t, base: "http://" + address, key: created.Key, client: &http.Client{Timeout: 60 * time.Second}}
}

// #1328: a masked edit started through the external MCP is asked for at the
// size that is composed back onto the first picture when the caller names no
// size: every pixel the mask keeps is the picture's own. A size the caller
// names is carried out, and a picture no legal size covers keeps the service's
// default.
func TestMCPMaskedEditFollowsTheFirstPicture1328(t *testing.T) {
	// Not parallel (#1490): it waits against a wall-clock limit that a saturated CPU can exhaust.
	application, owner, client := mcpFakeUpstreamClient(t)
	upload := func(picture image.Image, name string) string {
		t.Helper()
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, picture); err != nil {
			t.Fatal(err)
		}
		stored := client.call("upload_image", map[string]any{"data": base64.StdEncoding.EncodeToString(encoded.Bytes()), "filename": name})
		return stored["image"].(map[string]any)["id"].(string)
	}
	for _, test := range []struct {
		name           string
		width, height  int
		parameters     map[string]any
		extraReference bool
		size           string
		composed       bool
		service        string
	}{
		// 683 is no multiple of 16: the smallest legal size that shrinks to the picture.
		{name: "no size", width: 1024, height: 683, size: "1056x704", composed: true},
		{name: "no size, more references", width: 1024, height: 768, extraReference: true, size: "1024x768", composed: true},
		{name: "the caller's size", width: 1024, height: 683, parameters: map[string]any{"size": "1024x1024"}, size: "1024x1024"},
		{name: "no legal size covers it", width: 800, height: 200, size: "2880x2880"},
		// #1483: a service whose upstream takes the mask as a reference picture,
		// also for a picture over its largest size.
		{name: "qwen", width: 1024, height: 683, extraReference: true, size: "1024x683", composed: true, service: "bailian/qwen-image-3.5/image-to-image"},
		{name: "qwen over the largest size", width: 2560, height: 2048, size: "2289x1831", composed: true, service: "bailian/qwen-image-3.5/image-to-image"},
	} {
		t.Run(test.name, func(t *testing.T) {
			selection := image.Rect(test.width/4, test.height/4, test.width/2, test.height/2)
			picture := image.NewNRGBA(image.Rect(0, 0, test.width, test.height))
			mask := image.NewNRGBA(picture.Rect)
			for y := 0; y < test.height; y++ {
				for x := 0; x < test.width; x++ {
					if x >= test.width/8 {
						picture.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 90, A: 255})
					}
					if !image.Pt(x, y).In(selection) {
						mask.SetNRGBA(x, y, color.NRGBA{A: 255})
					}
				}
			}
			images := []any{upload(picture, "part.png")}
			if test.extraReference {
				images = append(images, upload(image.NewNRGBA(image.Rect(0, 0, 96, 64)), "style.png"))
			}
			arguments := map[string]any{"prompt": "add a blue handle", "images": images, "mask": upload(mask, "mask.png"),
				"idempotency_key": "masked-1328-" + strings.ReplaceAll(test.name, " ", "-")}
			if test.service != "" {
				arguments["service"] = test.service
			}
			if test.parameters != nil {
				arguments["parameters"] = test.parameters
			}
			started := client.call("generate_image", arguments)
			// The answer tells when the result will not be composed back.
			if note, _ := started["size_note"].(string); (note == "") != test.composed || !test.composed && !strings.Contains(note, test.size) {
				t.Fatalf("size_note = %q, composed = %v", note, test.composed)
			}
			taskID := started["task_id"].(string)
			var state string
			for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
				// Read from the kernel: polling get_task would spend the key's
				// requests per minute when the test runs slowly.
				task, err := application.generation.Get(context.Background(), owner, generation.TaskID(taskID))
				if err != nil {
					t.Fatal(err)
				}
				if state = string(task.State); task.State.Terminal() {
					break
				}
			}
			if state != "SUCCEEDED" {
				t.Fatalf("the task ended as %q", state)
			}
			task, err := application.generation.Get(context.Background(), owner, generation.TaskID(taskID))
			if err != nil {
				t.Fatal(err)
			}
			var frozen struct {
				Size string `json:"size"`
			}
			if err := json.Unmarshal(task.Input, &frozen); err != nil || frozen.Size != test.size {
				t.Fatalf("the frozen size is %q, want %q (err=%v)", frozen.Size, test.size, err)
			}
			assets := client.call("get_task_assets", map[string]any{"task_id": taskID})["assets"].([]any)
			request, _ := http.NewRequest(http.MethodGet, assets[0].(map[string]any)["download_url"].(string), nil)
			request.Header.Set("Authorization", "Bearer "+client.key)
			response, err := client.client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			delivered, err := png.Decode(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			size := fmt.Sprintf("%dx%d", delivered.Bounds().Dx(), delivered.Bounds().Dy())
			if !test.composed {
				if size != test.size {
					t.Fatalf("delivered %s, want the model's own %s", size, test.size)
				}
				return
			}
			if delivered.Bounds() != picture.Bounds() {
				t.Fatalf("delivered %s, want the picture's own %dx%d", size, test.width, test.height)
			}
			redrawn := false
			for y := 0; y < test.height; y++ {
				for x := 0; x < test.width; x++ {
					same := color.NRGBAModel.Convert(delivered.At(x, y)) == picture.NRGBAAt(x, y)
					if !same && !image.Pt(x, y).In(selection) {
						t.Fatalf("pixel %d,%d outside the selection changed", x, y)
					}
					redrawn = redrawn || !same
				}
			}
			if !redrawn {
				t.Fatal("nothing inside the selection was redrawn")
			}
		})
	}
}
