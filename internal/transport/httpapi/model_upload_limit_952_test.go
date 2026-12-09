package httpapi_test

import (
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// largeModel builds a valid static GLB of roughly the size a person drops from
// a local tool (#952): geometry only, so it is cheap to build and exactly
// inside the relaxed profile's vertex and triangle budgets.
func largeModel(t *testing.T, grid int) []byte {
	t.Helper()
	return modelinputtest.Large(modelinputtest.LargeOptions{Grid: grid})
}

func TestHundredMiBModelUploadAcceptsAStaticModelWhilePicturesKeepTheirCeiling(t *testing.T) {
	// Not parallel: each case holds ~100 MiB fixtures plus a full in-memory
	// validation, and running them beside the package's parallel tests multiplies the peak.
	application := uploadedModelCatalog(t).Application()
	input := application.Runtime.InputAssets
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)

	model := largeModel(t, 1360)
	if int64(len(model)) <= input.UploadMaxBytes || int64(len(model)) > input.ModelProfile.Limits.MaxBytes || int64(len(model)) < input.ModelProfile.Limits.MaxBytes*9/10 {
		t.Fatalf("fixture is %d bytes: it must sit just under the %d profile limit and above the %d picture ceiling", len(model), input.ModelProfile.Limits.MaxBytes, input.UploadMaxBytes)
	}
	route := application.Runtime.HTTP.Routes.Assets
	ok := uploadModelHTTP(t, handler, cookie, "owner-a", route, application, "big.glb", model)
	if ok.Code != http.StatusCreated {
		t.Fatalf("a %d-byte static GLB under the profile limit = %d %s", len(model), ok.Code, ok.Body.String())
	}
	asset, err := repository.GetInputAsset(context.Background(), uploadModelIdentity(t, ok, application, false))
	if err != nil || asset.Size != int64(len(model)) || asset.AssetType != input.ModelProfile.AssetType {
		t.Fatalf("stored %+v: %v", asset, err)
	}

	// A picture of the same size is still refused at the picture ceiling, and
	// registers nothing: the model limit never widens another type.
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, len(model))...)
	refused := importUploadHTTP(t, handler, cookie, application, "", "same-size.png", "image/png", png)
	if refused.Code != http.StatusBadRequest {
		t.Fatalf("a %d-byte PNG = %d, want it refused at the %d picture ceiling", len(png), refused.Code, input.UploadMaxBytes)
	}
	if _, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 1 {
		t.Fatalf("registered %d assets after the refused picture: %v", total, err)
	}
	// ...and so is a picture that claims the model media type: its extension is
	// not the profile's, so it keeps the picture ceiling and is judged as a GLB,
	// which a PNG is not.
	disguised := importUploadHTTP(t, handler, cookie, application, "", "same-size.png", input.ModelProfile.UploadMediaType, png)
	if disguised.Code != http.StatusBadRequest {
		t.Fatalf("a PNG claiming the GLB media type = %d %s", disguised.Code, disguised.Body.String())
	}
	if _, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 1 {
		t.Fatalf("registered %d assets after the disguised picture: %v", total, err)
	}
}

func TestHundredMiBModelUploadOverTheLimitIsRefusedWithSchemaText(t *testing.T) {
	// Not parallel: each case holds ~100 MiB fixtures plus a full in-memory
	// validation, and running them beside the package's parallel tests multiplies the peak.
	application := uploadedModelCatalog(t).Application()
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)

	// One file just over the profile limit that still fits the multipart body
	// (refused by the byte limit itself), one far over it (cut by the body limit).
	for name, grid := range map[string]int{"just over": 1370, "far over": 1400} {
		model := largeModel(t, grid)
		if int64(len(model)) <= application.Runtime.InputAssets.ModelProfile.Limits.MaxBytes {
			t.Fatalf("%s: fixture is %d bytes, not over the profile limit", name, len(model))
		}
		response := uploadModelHTTP(t, handler, cookie, "owner-a", application.Runtime.HTTP.Routes.Assets, application, "too-big.glb", model)
		// The refusal names the limit in the Schema's words (104.85 MB is 100 MiB
		// as every size is written) and says a smaller file goes straight through.
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "104.85 MB") || !strings.Contains(response.Body.String(), "直接重试") {
			t.Fatalf("%s: over the profile limit = %d %s", name, response.Code, response.Body.String())
		}
		if name == "just over" {
			// A model format the profile never takes (.usdz and the other "model"
			// type rules) is refused whatever its size, so it keeps the picture
			// ceiling: the generic refusal, never "choose a smaller file".
			other := importUploadHTTP(t, handler, cookie, application, "", "too-big.usdz", "application/octet-stream", model)
			if other.Code != http.StatusBadRequest || strings.Contains(other.Body.String(), "直接重试") {
				t.Fatalf("a %d-byte .usdz = %d %s", len(model), other.Code, other.Body.String())
			}
		}
	}
	// The next, smaller file goes through at once: nothing is held back.
	small := uploadModelHTTP(t, handler, cookie, "owner-a", application.Runtime.HTTP.Routes.Assets, application, "small.glb", modelinputtest.Triangle(modelinputtest.Options{}))
	if small.Code != http.StatusCreated {
		t.Fatalf("retry with a smaller file = %d %s", small.Code, small.Body.String())
	}
	if _, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 1 {
		t.Fatalf("registered %d assets: %v", total, err)
	}
}

// The legacy route reads the whole file into memory and keeps the picture
// ceiling; it must not carry a model above it (#952).
func TestHundredMiBLegacyUploadKeepsThePictureCeilingForModels(t *testing.T) {
	// Not parallel: each case holds ~100 MiB fixtures plus a full in-memory
	// validation, and running them beside the package's parallel tests multiplies the peak.
	application := uploadedModelCatalog(t).Application()
	_, handler, _ := newHTTPHarness(t)
	model := largeModel(t, 1360)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, legacyAssetUploadRequest(t, model, "big.glb", application.Runtime.InputAssets.ModelProfile.UploadMediaType))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("the legacy route took a %d-byte model above the %d picture ceiling: %d %s", len(model), application.Runtime.InputAssets.UploadMaxBytes, response.Code, response.Body.String())
	}
}

// slowUpload sends a multipart file whose body stalls for pause before its
// second half, through a real server whose server-wide read timeout is far
// shorter than the pause.
func slowUpload(t *testing.T, serverURL, route string, application catalog.ApplicationSchema, cookie *http.Cookie, filename, mediaType string, data []byte, pause time.Duration) (int, error) {
	t.Helper()
	reader, writerEnd := io.Pipe()
	form := multipart.NewWriter(writerEnd)
	go func() {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", `form-data; name="`+application.Runtime.InputAssets.UploadFieldName+`"; filename="`+filename+`"`)
		header.Set("Content-Type", mediaType)
		part, err := form.CreatePart(header)
		if err == nil {
			_, err = part.Write(data[:len(data)/2])
		}
		time.Sleep(pause)
		if err == nil {
			_, err = part.Write(data[len(data)/2:])
		}
		if err == nil {
			err = form.Close()
		}
		_ = writerEnd.CloseWithError(err)
	}()
	request, err := http.NewRequest(http.MethodPost, serverURL+route, reader)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.Header.Set("Origin", serverURL)
	request.AddCookie(cookie)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode, nil
}

// The server-wide read timeout covers the whole request body, so without a
// longer read deadline a 100 MiB model over a slow link is cut off mid-upload
// (#952). Only model uploads get the Schema's own read time; a picture stalled
// for the same time is still cut by the server-wide one.
func TestHundredMiBModelUploadReadTimeIsLongerThanTheServerWideReadTimeout(t *testing.T) {
	t.Parallel()
	application := uploadedModelCatalog(t).Application()
	_, handler, cookie, _ := grantTestBrowserWithApplication(t, func(a *catalog.ApplicationSchema) {
		// The Schema's own numbers: a short server-wide timeout and a longer one for models.
		a.Runtime.HTTP.ReadTimeoutSeconds = 1
		a.Runtime.InputAssets.ModelUploadReadTimeoutSeconds = 10
	}, []string{"user"})
	server := httptest.NewUnstartedServer(handler)
	server.Config.ReadTimeout = 400 * time.Millisecond
	server.Start()
	defer server.Close()
	route := application.Runtime.HTTP.Routes.Assets
	pause := 900 * time.Millisecond

	model := modelinputtest.Triangle(modelinputtest.Options{})
	status, err := slowUpload(t, server.URL, route, application, cookie, "slow.glb", application.Runtime.InputAssets.ModelProfile.UploadMediaType, model, pause)
	if err != nil || status != http.StatusCreated {
		t.Fatalf("a model stalled past the server-wide read timeout = %d, %v; it must finish under the model upload read time", status, err)
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 4096)...)
	status, err = slowUpload(t, server.URL, route, application, cookie, "slow.png", "image/png", png, pause)
	if err == nil && status == http.StatusCreated {
		t.Fatalf("a picture stalled for %s got through the server-wide read timeout of %s", pause, server.Config.ReadTimeout)
	}
}
