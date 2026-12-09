package httpapi_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelinput/modelinputtest"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/schema"
	"github.com/LeXwDeX/Plinth/internal/testutil/fbxfixture"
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

// uploadResponseField reads one string member of an upload answer.
func uploadResponseField(t *testing.T, response *httptest.ResponseRecorder, field string) string {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	text, _ := value[field].(string)
	return text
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
		// The answer names the stored type under the Schema's field, so a client can confirm the purpose was read (#950).
		if stored := uploadResponseField(t, response, application.Runtime.InputAssets.API.Fields.AssetType); stored != schema.ImportSourceAssetType {
			t.Fatalf("%s: response names stored type %q", name, stored)
		}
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
	if stored := uploadResponseField(t, ok, application.Runtime.InputAssets.API.Fields.AssetType); stored != application.Runtime.InputAssets.ModelProfile.AssetType {
		t.Fatalf("plain upload response names stored type %q", stored)
	}
	plainAsset, err := repository.GetInputAsset(context.Background(), uploadModelIdentity(t, ok, application, false))
	if err != nil || plainAsset.AssetType != application.Runtime.InputAssets.ModelProfile.AssetType {
		t.Fatalf("plain upload became %q: %v", plainAsset.AssetType, err)
	}
}

// importReasonText is the Schema message of an import refusal in the default
// language with its {detail} filled: what the upload answer must say. The
// wording is the Schema's, so a test names the key, not the sentence (#950).
func importReasonText(application catalog.ApplicationSchema, code, detail string) string {
	text := application.Content.Messages[schema.ImportReasonKey(code)]
	if text == "" {
		panic("no Schema message for import reason " + code)
	}
	return strings.ReplaceAll(text, "{detail}", detail)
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
		"png bytes named glb": {query, "a.glb", []byte("\x89PNG\r\n\x1a\n0000000000000000"), importReasonText(application, "format_mismatch", "GLB")},
		"declared length":     {query, "a.glb", truncated, importReasonText(application, "length", "GLB")},
		"other format":        {query, "a.usdz", []byte("PK\x03\x04"), importReasonText(application, "unsupported_format", "")},
		"short fbx":           {query, "a.fbx", []byte("Kaydara FBX Binary  \x00"), importReasonText(application, "truncated", "FBX")},
		"text named fbx":      {query, "a.fbx", []byte("v 0 0 0\n"), importReasonText(application, "format_mismatch", "FBX")},
		"glb bytes named obj": {query, "a.obj", modelinputtest.Triangle(modelinputtest.Options{}), importReasonText(application, "format_mismatch", "OBJ")},
		"text named ply":      {query, "a.ply", []byte("v 0 0 0\n"), importReasonText(application, "format_mismatch", "PLY")},
		"no extension":        {query, "model", modelinputtest.Triangle(modelinputtest.Options{}), importReasonText(application, "unsupported_format", "")},
		"unknown purpose":     {"?" + profile.PurposeParameter + "=other", "a.glb", modelinputtest.Triangle(modelinputtest.Options{}), ""},
		"repeated purpose":    {query + "&" + profile.PurposeParameter + "=x", "a.glb", modelinputtest.Triangle(modelinputtest.Options{}), ""},
	} {
		response := importUploadHTTP(t, handler, cookie, application, test.query, test.filename, "model/gltf-binary", test.data)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s: %d %s (want %q)", name, response.Code, response.Body.String(), test.want)
		}
		// A refusal says the Schema's sentence for its reason, never the reason's code (#950).
		if strings.Contains(response.Body.String(), "model_import.") || strings.Contains(response.Body.String(), schema.ImportReasonKeyPrefix) {
			t.Errorf("%s: the refusal shows a reason code: %s", name, response.Body.String())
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

func withLanguage(handler http.Handler, language string) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		request.Header.Set("Accept-Language", language)
		handler.ServeHTTP(writer, request)
	})
}

// A raw model file made for import is recognized by its extension, with or
// without the purpose parameter and whatever Content-Type the client claims:
// a person who drops an .obj into the chat must not get a picture error.
func TestPlainUploadOfARawModelFormatBecomesAnImportSource(t *testing.T) {
	t.Parallel()
	source := uploadedModelCatalog(t)
	application := source.Application()
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)
	samples := map[string]struct {
		mediaType string
		body      []byte
	}{
		"a.obj":  {"model/obj", []byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n")},
		"a.stl":  {"model/stl", []byte("solid x\nendsolid x\n")},
		"a.ply":  {"model/ply", []byte("ply\nformat ascii 1.0\nend_header\n")},
		"a.gltf": {"model/gltf+json", []byte(`{"asset":{"version":"2.0"}}`)},
	}
	for name, sample := range samples {
		for _, claimed := range []string{"image/png", "application/octet-stream", sample.mediaType} {
			response := importUploadHTTP(t, handler, cookie, application, "", name, claimed, sample.body)
			if response.Code != http.StatusCreated {
				t.Fatalf("%s as %s: %d %s", name, claimed, response.Code, response.Body.String())
			}
			asset, err := repository.GetInputAsset(context.Background(), uploadModelIdentity(t, response, application, false))
			if err != nil || asset.AssetType != schema.ImportSourceAssetType || asset.MediaType != sample.mediaType {
				t.Fatalf("%s as %s stored as %+v: %v", name, claimed, asset, err)
			}
		}
	}
	// Its own signature still decides: GLB bytes named .ply are refused, in the reader's language.
	glb := modelinputtest.Triangle(modelinputtest.Options{})
	zh := importUploadHTTP(t, handler, cookie, application, "", "a.ply", "image/png", glb)
	if zh.Code != http.StatusBadRequest || !strings.Contains(zh.Body.String(), importReasonText(application, "format_mismatch", "PLY")) {
		t.Fatalf("zh: %d %s", zh.Code, zh.Body.String())
	}
	en := importUploadHTTP(t, withLanguage(handler, "en"), cookie, application, "", "a.ply", "image/png", glb)
	if en.Code != http.StatusBadRequest || !strings.Contains(en.Body.String(), "is not PLY") {
		t.Fatalf("en: %d %s", en.Code, en.Body.String())
	}
	// USDZ has no converter and stays with the model rules: refused, never taken for a picture. An FBX takes the import road by its extension (#956), so bytes that are not one are refused by its own signature.
	for name, want := range map[string]string{
		// The model rules' own sentence (Schema `error.unsupported_model_input`), not a picture's.
		"a.usdz": application.Content.Messages["error.unsupported_model_input"],
		"a.fbx":  importReasonText(application, "format_mismatch", "FBX"),
	} {
		response := importUploadHTTP(t, handler, cookie, application, "", name, "image/png", []byte("0000"))
		if response.Code != http.StatusBadRequest || want == "" || !strings.Contains(response.Body.String(), want) {
			t.Fatalf("%s: %d %s", name, response.Code, response.Body.String())
		}
	}
	// A plain static .glb a browser labels image/png is a model by its
	// extension and is stored with the profile's media type, not as a picture.
	labelled := importUploadHTTP(t, handler, cookie, application, "", "static.glb", "image/png", modelinputtest.Triangle(modelinputtest.Options{}))
	if labelled.Code != http.StatusCreated {
		t.Fatalf("plain .glb as image/png: %d %s", labelled.Code, labelled.Body.String())
	}
	model, err := repository.GetInputAsset(context.Background(), uploadModelIdentity(t, labelled, application, false))
	if err != nil || model.AssetType != application.Runtime.InputAssets.ModelProfile.AssetType || model.MediaType != application.Runtime.InputAssets.ModelProfile.UploadMediaType {
		t.Fatalf("plain .glb as image/png stored as %+v: %v", model, err)
	}
	// A real picture is untouched.
	picture := importUploadHTTP(t, handler, cookie, application, "", "a.png", "image/png", []byte("\x89PNG\r\n\x1a\n"))
	if picture.Code == http.StatusCreated {
		asset, err := repository.GetInputAsset(context.Background(), uploadModelIdentity(t, picture, application, false))
		if err == nil && asset.AssetType == schema.ImportSourceAssetType {
			t.Fatal("a picture became an import source")
		}
	}
}

// The legacy upload routes have no import road: a raw model file there takes
// the model rule and is refused as an unsupported model, never kept as an
// unvalidated picture because the client called it image/png (#953).
func TestModelImportFormatsOnTheLegacyUploadAreNotPictures(t *testing.T) {
	t.Parallel()
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)
	for _, name := range []string{"a.ply", "a.obj", "a.stl", "a.gltf"} {
		for _, claimed := range []string{"image/png", "application/octet-stream"} {
			request := legacyAssetUploadRequest(t, []byte("ply\nformat ascii 1.0\nend_header\n"), name, claimed)
			request.Header.Set("Origin", "http://example.com")
			request.AddCookie(cookie)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest {
				t.Errorf("legacy %s as %s: %d %s", name, claimed, response.Code, response.Body.String())
			}
		}
	}
	if _, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 0 {
		t.Fatalf("legacy raw model uploads registered %d assets: %v", total, err)
	}
}

// #956: an FBX of either encoding, with a skeleton and an animation, uploads as
// an import-source by purpose or by its extension alone, stored with the
// registered media type whatever the client claimed; the file is judged by its
// signature only, so the import Task gives the verdict on the content.
func TestModelImportUploadTakesAnFBXByPurposeOrExtension(t *testing.T) {
	t.Parallel()
	application := uploadedModelCatalog(t).Application()
	profile := application.Runtime.InputAssets.ModelImport
	query := "?" + profile.PurposeParameter + "=" + profile.Purpose
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)
	options := fbxfixture.SceneOpts{Skin: true, Texture: true, ZUp: true}
	for name, test := range map[string]struct {
		query string
		data  []byte
	}{
		"binary by purpose":   {query, fbxfixture.Binary(options)},
		"ascii by purpose":    {query, fbxfixture.ASCII(options)},
		"binary by extension": {"", fbxfixture.Binary(options)},
		"ascii by extension":  {"", fbxfixture.ASCII(options)},
		"binary without a UV": {query, fbxfixture.Binary(fbxfixture.SceneOpts{NoUV: true})},
	} {
		response := importUploadHTTP(t, handler, cookie, application, test.query, "figure.fbx", "image/png", test.data)
		if response.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", name, response.Code, response.Body.String())
		}
		asset, err := repository.GetInputAsset(context.Background(), uploadModelIdentity(t, response, application, false))
		if err != nil {
			t.Fatal(err)
		}
		if asset.AssetType != schema.ImportSourceAssetType || asset.MediaType != "model/fbx" || asset.Size != int64(len(test.data)) {
			t.Fatalf("%s: stored identity = %+v", name, asset)
		}
	}
}
