package httpapi_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// importUploadHTTP posts one file with the client's own Content-Type, so a
// test can claim any type. query is appended to the native upload route.
func importUploadHTTP(t *testing.T, handler http.Handler, cookie *http.Cookie, application catalog.ApplicationSchema, query, filename, clientType string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="`+application.Runtime.InputAssets.UploadFieldName+`"; filename="`+filename+`"`)
	header.Set("Content-Type", clientType)
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, application.Runtime.HTTP.Routes.Assets+query, &body)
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

func TestModelImportUploadPurposeStoresAnImportSourceWithSchemaIdentity(t *testing.T) {
	t.Parallel()
	source := uploadedModelCatalog(t)
	application := source.Application()
	profile := application.Runtime.InputAssets.ModelImport
	if profile == nil {
		t.Fatal("default Schema must declare the model_import upload identity")
	}
	query := "?" + profile.PurposeParameter + "=" + profile.Purpose
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)

	document, binary := modelinputtest.Document(modelinputtest.Options{Indexed: true})
	document["animations"] = []any{map[string]any{}}
	animated := modelinputtest.GLB(document, binary)
	for name, data := range map[string][]byte{"static": modelinputtest.Triangle(modelinputtest.Options{Indexed: true}), "animated": animated} {
		// The client claims an image type: the stored type must still come from the Schema.
		response := importUploadHTTP(t, handler, cookie, application, query, name+".glb", "image/png", data)
		if response.Code != http.StatusCreated {
			t.Fatalf("%s: import upload = %d %s", name, response.Code, response.Body.String())
		}
		id := uploadModelIdentity(t, response, application, false)
		asset, err := repository.GetInputAsset(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if asset.AssetType != schema.ImportSourceAssetType || asset.MediaType != "model/gltf-binary" || asset.Size != int64(len(data)) || strings.HasPrefix(asset.MediaType, "image/") {
			t.Fatalf("%s: stored identity = %+v", name, asset)
		}
	}
	// Without the purpose the same animated file is an ordinary model upload and keeps the static-glb-v1 rule.
	plain := importUploadHTTP(t, handler, cookie, application, "", "animated.glb", "model/gltf-binary", animated)
	if plain.Code != http.StatusBadRequest {
		t.Fatalf("plain animated upload = %d %s", plain.Code, plain.Body.String())
	}
	ok := importUploadHTTP(t, handler, cookie, application, "", "static.glb", "model/gltf-binary", modelinputtest.Triangle(modelinputtest.Options{}))
	if ok.Code != http.StatusCreated {
		t.Fatalf("plain static upload = %d %s", ok.Code, ok.Body.String())
	}
	plainAsset, err := repository.GetInputAsset(context.Background(), uploadModelIdentity(t, ok, application, false))
	if err != nil || plainAsset.AssetType != application.Runtime.InputAssets.ModelProfile.AssetType {
		t.Fatalf("plain upload became %q: %v", plainAsset.AssetType, err)
	}
}

func TestModelImportUploadRefusesWithAConcreteReasonAndRegistersNothing(t *testing.T) {
	t.Parallel()
	application := uploadedModelCatalog(t).Application()
	profile := application.Runtime.InputAssets.ModelImport
	query := "?" + profile.PurposeParameter + "=" + profile.Purpose
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)
	truncated := modelinputtest.Triangle(modelinputtest.Options{})
	binary.LittleEndian.PutUint32(truncated[8:], uint32(len(truncated)+8))
	for name, test := range map[string]struct {
		query, filename string
		data            []byte
		want            string
	}{
		"png bytes named glb": {query, "a.glb", []byte("\x89PNG\r\n\x1a\n0000000000000000"), "文件头"},
		"declared length":     {query, "a.glb", truncated, "长度"},
		"other format":        {query, "a.obj", []byte("v 0 0 0\n"), "暂不支持导入"},
		"no extension":        {query, "model", modelinputtest.Triangle(modelinputtest.Options{}), "暂不支持导入"},
		"unknown purpose":     {"?" + profile.PurposeParameter + "=other", "a.glb", modelinputtest.Triangle(modelinputtest.Options{}), ""},
		"repeated purpose":    {query + "&" + profile.PurposeParameter + "=x", "a.glb", modelinputtest.Triangle(modelinputtest.Options{}), ""},
	} {
		response := importUploadHTTP(t, handler, cookie, application, test.query, test.filename, "model/gltf-binary", test.data)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s: %d %s (want %q)", name, response.Code, response.Body.String(), test.want)
		}
	}
	if _, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 0 {
		t.Fatalf("refused uploads registered %d assets: %v", total, err)
	}
}

func TestModelImportUploadCeilingIsItsOwnAndSchemaDeclared(t *testing.T) {
	t.Parallel()
	application := uploadedModelCatalog(t).Application()
	profile := application.Runtime.InputAssets.ModelImport
	if profile.MaxBytes <= application.Runtime.InputAssets.UploadMaxBytes {
		t.Fatalf("import ceiling %d must be its own, above the %d picture ceiling", profile.MaxBytes, application.Runtime.InputAssets.UploadMaxBytes)
	}
	query := "?" + profile.PurposeParameter + "=" + profile.Purpose
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, func(a *catalog.ApplicationSchema) {
		a.Runtime.InputAssets.ModelImport.MaxBytes = 4096
	}, []string{"user"})
	small := modelinputtest.Triangle(modelinputtest.Options{})
	if len(small) >= 4096 {
		t.Fatal("fixture too large")
	}
	if response := importUploadHTTP(t, handler, cookie, application, query, "a.glb", "model/gltf-binary", small); response.Code != http.StatusCreated {
		t.Fatalf("under the ceiling: %d %s", response.Code, response.Body.String())
	}
	big := modelinputtest.Triangle(modelinputtest.Options{Textured: true, Indexed: true})
	big = append(big, bytes.Repeat([]byte{0}, 8192)...)
	binary.LittleEndian.PutUint32(big[8:], uint32(len(big)))
	response := importUploadHTTP(t, handler, cookie, application, query, "b.glb", "model/gltf-binary", big)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("over the declared ceiling: %d %s", response.Code, response.Body.String())
	}
	if _, total, err := uploadedModelRepository(t, module).ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 1 {
		t.Fatalf("registered %d assets: %v", total, err)
	}
}
