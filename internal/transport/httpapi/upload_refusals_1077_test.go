package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1077: a picture over the upload ceiling is refused with the Schema's text
// that names the limit and says a smaller picture goes straight through, as a
// model over its ceiling is (#952), not with the generic invalid-input text. A
// file that is not a picture or a model keeps the generic refusal (it was never
// accepted at this size, and "choose a smaller picture" would be wrong for it).
func TestPictureOverTheUploadCeilingIsRefusedWithSchemaTextAndTheLimit(t *testing.T) {
	t.Parallel()
	application := uploadedModelCatalog(t).Application()
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, func(a *catalog.ApplicationSchema) {
		a.Runtime.InputAssets.UploadMaxBytes = 1 << 20
		// #642: the crop tool's PNG cap may not exceed the upload cap, so it follows the lowered limit.
		if a.Chat.ImageCrop.Limits.MaximumPNGBytes > 1<<20 {
			a.Chat.ImageCrop.Limits.MaximumPNGBytes = 1 << 20
		}
		a.Runtime.InputAssets.ModelProfile.Limits.MaxBytes = 1 << 20
		a.Runtime.InputAssets.ModelProfile.Limits.MaxJSONBytes = 1 << 20
	}, []string{"user"})
	repository := uploadedModelRepository(t, module)
	messages := application.Content.Messages
	big := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 1<<20)...)

	zh := importUploadHTTP(t, handler, cookie, application, "", "big.png", "image/png", big)
	// 1<<20 bytes is written as every size is: decimal MB with its unit.
	if zh.Code != http.StatusBadRequest || !strings.Contains(zh.Body.String(), "1.04 MB") || !strings.Contains(zh.Body.String(), "直接重试") ||
		strings.Contains(zh.Body.String(), messages["error.invalid_input"]) {
		t.Fatalf("zh: %d %s", zh.Code, zh.Body.String())
	}
	if !strings.Contains(zh.Body.String(), `"user_facing":true`) {
		t.Errorf("the refusal is not marked for the person: %s", zh.Body.String())
	}
	en := importUploadHTTP(t, withLanguage(handler, "en"), cookie, application, "", "big.png", "image/png", big)
	if en.Code != http.StatusBadRequest || !strings.Contains(en.Body.String(), "upload limit of 1.04 MB") || !strings.Contains(en.Body.String(), "retry right away") {
		t.Fatalf("en: %d %s", en.Code, en.Body.String())
	}
	// A file of a type that was never accepted at this size keeps the generic text.
	other := importUploadHTTP(t, handler, cookie, application, "", "big.usdz", "application/octet-stream", big)
	if other.Code != http.StatusBadRequest || strings.Contains(other.Body.String(), "直接重试") || strings.Contains(other.Body.String(), "图片超过") {
		t.Fatalf(".usdz: %d %s", other.Code, other.Body.String())
	}
	// Nothing was registered, and the next, smaller picture goes through at once.
	if _, total, err := repository.ListOwnedInputAssets(context.Background(), "owner-a", 1, 20); err != nil || total != 0 {
		t.Fatalf("registered %d assets: %v", total, err)
	}
	if small := importUploadHTTP(t, handler, cookie, application, "", "small.png", "image/png", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)); small.Code != http.StatusCreated {
		t.Fatalf("retry with a smaller picture: %d %s", small.Code, small.Body.String())
	}
}

// A plain upload is judged by its type and size, not sniffed for content (#1077,
// #700): a model's text named m.png and declared image/png is stored as a
// picture. The first step that needs a picture refuses it with the Schema's
// words (internal/assets/input, TestAPictureThatIsNotOne...); refusing at upload
// would be a new limit with nobody to protect.
func TestPlainUploadOfNonImageBytesNamedAsAPictureIsStoredAsAPicture(t *testing.T) {
	t.Parallel()
	application := uploadedModelCatalog(t).Application()
	module, handler, cookie, _ := grantTestBrowserWithApplication(t, nil, []string{"user"})
	repository := uploadedModelRepository(t, module)
	response := importUploadHTTP(t, handler, cookie, application, "", "m.png", "image/png", []byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"))
	if response.Code != http.StatusCreated {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
	asset, err := repository.GetInputAsset(context.Background(), uploadModelIdentity(t, response, application, false))
	if err != nil || asset.AssetType != "image" || asset.MediaType != "image/png" {
		t.Fatalf("stored %+v: %v", asset, err)
	}
}
