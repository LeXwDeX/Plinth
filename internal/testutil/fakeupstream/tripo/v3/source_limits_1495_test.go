package tripov3

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// limitedFixture is a fake whose file ceiling the test sets.
func limitedFixture(t *testing.T, maxBytes *int64) *fixture {
	t.Helper()
	version := Version()
	version.Handler = func(env *fakeupstream.Env) (http.Handler, error) {
		h, err := newFake(env)
		if err != nil {
			return nil, err
		}
		if *maxBytes > 0 {
			h.maxSourceBytes = *maxBytes
		}
		return h.mux, nil
	}
	fake, err := fakeupstream.New(fakeupstream.Config{}, version)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return &fixture{t: t, server: server, fake: fake}
}

func (f *fixture) uploadModel(data []byte) string {
	f.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "model.glb")
	if err != nil {
		f.t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = form.Close()
	request, _ := http.NewRequest(http.MethodPost, f.base()+"/files", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := f.server.Client().Do(request)
	if err != nil {
		f.t.Fatal(err)
	}
	defer response.Body.Close()
	var decoded map[string]any
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil || response.StatusCode != http.StatusOK {
		f.t.Fatalf("upload = %d %v %v", response.StatusCode, decoded, err)
	}
	return field(f.t, decoded, "data", "file_token").(string)
}

// #1495: a source over a documented ceiling is refused when the task is created, whether
// it is named by task id, file token or URL. A source at the ceiling is accepted.
func TestModelStepsRefuseASourceOverTheDocumentedLimits1495(t *testing.T) {
	dense, err := fakeupstream.SizedModelFile(fakeupstream.MaxSizedModelTriangles, 64)
	if err != nil {
		t.Fatal(err)
	}
	size := int64(len(dense.Data))
	requests := map[string]map[string]any{
		"/models/texture":        {"model": "v3.5-20260815", "texture_prompt": map[string]any{"text": "brass"}},
		"/animations/rig":        {"model": rigModelV3},
		"/animations/rig-check":  {},
		"/mesh/segment":          {"model": "v2.0-20260430"},
		"/mesh/decimate":         {"model": "v3.0"},
		"/models/convert":        {"format": "STL"},
		"/animations/rig#sparse": {"model": rigModelV3},
	}
	for name, request := range requests {
		path, sparse := name, false
		if name == "/animations/rig#sparse" {
			path, sparse = "/animations/rig", true
		}
		t.Run(name, func(t *testing.T) {
			for _, test := range []struct {
				limit   int64
				refused bool
			}{{size, path == "/animations/rig" && !sparse}, {size - 1, true}} {
				limit := test.limit
				if sparse {
					limit = 0 // the documented 150 MB: nothing here is that large
					test.refused = false
				}
				f := limitedFixture(t, &limit)
				var headers []string
				upload := dense.Data
				if sparse {
					plain, err := fakeupstream.SizedModelFile(100_000)
					if err != nil {
						t.Fatal(err)
					}
					upload = plain.Data
				} else {
					headers = []string{fakeupstream.ScenarioHeader, scenarioDenseModel}
				}
				status, _, created := f.do(http.MethodPost, "/generation/text-to-model", key, textBody(), headers...)
				if status != http.StatusOK {
					t.Fatalf("source = %d %v", status, created)
				}
				id := field(t, created, "data", "task_id").(string)
				f.finish(id, key)
				for form, input := range map[string]string{
					"task": id, "token": f.uploadModel(upload), "url": f.base() + "/artifacts/" + id + "/model.glb",
				} {
					body := map[string]any{"input": input}
					for field, value := range request {
						body[field] = value
					}
					status, _, answer := f.do(http.MethodPost, path, key, body)
					if !test.refused {
						if status != http.StatusOK {
							t.Errorf("%s at limit %d = %d %v", form, test.limit, status, answer)
						}
						continue
					}
					if status != http.StatusBadRequest || field(t, answer, "code").(float64) != 1004 {
						t.Errorf("%s over limit %d = %d %v", form, test.limit, status, answer)
					}
				}
			}
		})
	}
}
