package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

const (
	targetOffering  = "meshy/processing/remesh"
	targetParameter = "source_asset"
)

// paddedModel is a valid static GLB whose JSON chunk is padSize bytes of text:
// it is far under every byte limit and over the 2 MiB JSON budget the Remesh
// source parameter freezes, while the global profile (8 MiB JSON) accepts it.
func paddedModel(padSize int) []byte {
	document, binary := modelinputtest.Document(modelinputtest.Options{})
	document["asset"].(map[string]any)["generator"] = strings.Repeat("a", padSize)
	return modelinputtest.GLB(document, binary)
}

func targetQuery(application catalog.ApplicationSchema, offering, parameter string) string {
	profile := application.Runtime.InputAssets.ModelProfile
	values := url.Values{}
	if offering != "" {
		values.Set(profile.TargetOfferingParameter, offering)
	}
	if parameter != "" {
		values.Set(profile.TargetParameter, parameter)
	}
	return "?" + values.Encode()
}

// triangleBudgetCatalog is the default Catalog with the Remesh source budget
// narrowed to a few triangles, so a small fixture crosses the triangle budget.
func triangleBudgetCatalog(t *testing.T, triangles int64) *catalog.Catalog {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(catalog.DefaultDocument(), &document); err != nil {
		t.Fatal(err)
	}
	changed := false
	for _, raw := range document["offerings"].([]any) {
		offering := raw.(map[string]any)
		if offering["id"] != targetOffering {
			continue
		}
		for _, p := range offering["parameters"].([]any) {
			parameter := p.(map[string]any)
			if parameter["name"] == targetParameter {
				parameter["uploaded_model"].(map[string]any)["budget"].(map[string]any)["max_triangles"] = triangles
				changed = true
			}
		}
	}
	if !changed {
		t.Fatal("the Remesh source parameter was not found")
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	source, err := catalog.Load(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	return source
}

// #1013: an upload made for one Offering parameter is judged under that
// parameter's frozen budget when it arrives, so a file the selection would
// refuse is never registered and the person sees one refusal, not "uploaded"
// plus a failed save.
func TestModelUploadForAParameterIsRefusedOverItsFrozenBudgetBeforeRegistration(t *testing.T) {
	t.Parallel()
	source := uploadedModelCatalog(t)
	application := source.Application()
	route := application.Runtime.HTTP.Routes.Assets
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)
	count := func() int {
		_, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		return total
	}
	target := targetQuery(application, targetOffering, targetParameter)

	over := paddedModel(3 << 20)
	if response := uploadModelHTTP(t, handler, cookie, "owner-a", route+target, application, "over.glb", over); response.Code != http.StatusBadRequest ||
		!strings.Contains(response.Body.String(), "当前功能对输入模型的上限") || !strings.Contains(response.Body.String(), "直接重试") {
		t.Fatalf("a JSON chunk over the parameter budget = %d %s", response.Code, response.Body.String())
	}
	if count() != 0 {
		t.Fatalf("registered %d assets after the refused upload", count())
	}
	// The same file for no parameter is a general upload: the global profile
	// takes it, as before.
	if response := uploadModelHTTP(t, handler, cookie, "owner-a", route, application, "over.glb", over); response.Code != http.StatusCreated {
		t.Fatalf("the same file without a target = %d %s", response.Code, response.Body.String())
	}
	if count() != 1 {
		t.Fatalf("registered %d assets, want the one general upload", count())
	}
	// A file within the budget goes through for the parameter.
	if response := uploadModelHTTP(t, handler, cookie, "owner-a", route+target, application, "ok.glb", paddedModel(64<<10)); response.Code != http.StatusCreated {
		t.Fatalf("a file within the budget = %d %s", response.Code, response.Body.String())
	}
	if count() != 2 {
		t.Fatalf("registered %d assets, want 2", count())
	}
}

func TestModelUploadForAParameterHoldsTheByteBudgetWithTheSchemaText(t *testing.T) {
	t.Parallel()
	source := uploadedModelCatalog(t)
	application := source.Application()
	route := application.Runtime.HTTP.Routes.Assets
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)
	// About 11.3 MB of geometry: inside the 100 MiB profile, over the 10 MiB the
	// Remesh source parameter freezes.
	model := modelinputtest.Large(modelinputtest.LargeOptions{Grid: 450})
	if len(model) <= 10<<20 {
		t.Fatalf("fixture is %d bytes, not over 10 MiB", len(model))
	}
	response := uploadModelHTTP(t, handler, cookie, "owner-a", route+targetQuery(application, targetOffering, targetParameter), application, "big.glb", model)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "10.48 MB") || !strings.Contains(response.Body.String(), "直接重试") {
		t.Fatalf("over the frozen byte budget = %d %s", response.Code, response.Body.String())
	}
	if response = uploadModelHTTP(t, handler, cookie, "owner-a", route, application, "big.glb", model); response.Code != http.StatusCreated {
		t.Fatalf("without a target = %d %s", response.Code, response.Body.String())
	}
	if _, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 1 {
		t.Fatalf("registered %d assets: %v", total, err)
	}
}

func TestModelUploadForAParameterHoldsTheTriangleBudget(t *testing.T) {
	t.Parallel()
	source := triangleBudgetCatalog(t, 4)
	application := source.Application()
	route := application.Runtime.HTTP.Routes.Assets
	module, handler, cookie, _ := grantTestBrowserWithCatalog(t, nil, []string{"user"}, source)
	repository := uploadedModelRepository(t, module)
	target := targetQuery(application, targetOffering, targetParameter)
	// Grid 3 is 8 triangles, a single triangle is 1.
	if response := uploadModelHTTP(t, handler, cookie, "owner-a", route+target, application, "eight.glb", modelinputtest.Large(modelinputtest.LargeOptions{Grid: 3})); response.Code != http.StatusBadRequest ||
		!strings.Contains(response.Body.String(), "当前功能对输入模型的上限") {
		t.Fatalf("8 triangles over a budget of 4 = %d %s", response.Code, response.Body.String())
	}
	if _, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 0 {
		t.Fatalf("registered %d assets after the refused upload: %v", total, err)
	}
	if response := uploadModelHTTP(t, handler, cookie, "owner-a", route+target, application, "one.glb", modelinputtest.Triangle(modelinputtest.Options{})); response.Code != http.StatusCreated {
		t.Fatalf("1 triangle within the budget = %d %s", response.Code, response.Body.String())
	}
}

func TestModelUploadTargetMustNameAnUploadedModelParameter(t *testing.T) {
	t.Parallel()
	source := uploadedModelCatalog(t)
	application := source.Application()
	profile := application.Runtime.InputAssets.ModelProfile
	route := application.Runtime.HTTP.Routes.Assets
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)
	glb := modelinputtest.Triangle(modelinputtest.Options{})
	imports := application.Runtime.InputAssets.ModelImport
	for name, query := range map[string]string{
		"unknown offering":        targetQuery(application, "no/such/offering", targetParameter),
		"unknown parameter":       targetQuery(application, targetOffering, "no_such_parameter"),
		"not an uploaded model":   targetQuery(application, targetOffering, "topology"),
		"offering only":           targetQuery(application, targetOffering, ""),
		"parameter only":          targetQuery(application, "", targetParameter),
		"empty value":             targetQuery(application, "", "") + profile.TargetOfferingParameter + "=&" + profile.TargetParameter + "=",
		"repeated":                targetQuery(application, targetOffering, targetParameter) + "&" + profile.TargetParameter + "=" + targetParameter,
		"with the import purpose": targetQuery(application, targetOffering, targetParameter) + "&" + imports.PurposeParameter + "=" + imports.Purpose,
	} {
		response := uploadModelHTTP(t, handler, cookie, "owner-a", route+query, application, "a.glb", glb)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "重新选择来源") {
			t.Fatalf("%s: %d %s", name, response.Code, response.Body.String())
		}
	}
	// A raw import format never becomes an uploaded model source: with a target it
	// is refused at upload instead of being registered as an import source and
	// failing at selection.
	if response := uploadModelHTTP(t, handler, cookie, "owner-a", route+targetQuery(application, targetOffering, targetParameter), application, "a.obj", []byte("v 0 0 0\n")); response.Code != http.StatusBadRequest {
		t.Fatalf(".obj for an uploaded-model parameter = %d %s", response.Code, response.Body.String())
	}
	// A picture named for an uploaded-model parameter could never be selected
	// for it: it is refused at upload, not registered with the target dropped.
	if response := uploadPictureForTarget(t, handler, cookie, route+targetQuery(application, targetOffering, targetParameter), application); response.Code != http.StatusBadRequest {
		t.Fatalf("a picture for an uploaded-model parameter = %d %s", response.Code, response.Body.String())
	}
	if _, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 0 {
		t.Fatalf("registered %d assets after refused uploads: %v", total, err)
	}
}

func uploadPictureForTarget(t *testing.T, handler http.Handler, cookie *http.Cookie, path string, application catalog.ApplicationSchema) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="`+application.Runtime.InputAssets.UploadFieldName+`"; filename="a.png"`)
	header.Set("Content-Type", "image/png")
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write([]byte("\x89PNG\r\n\x1a\n")); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, path, &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("Origin", "http://example.com")
	request.Header.Set("X-User-ID", "owner-a")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
