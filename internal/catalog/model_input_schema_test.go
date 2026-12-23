package catalog_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func TestUploadedModelProfileAndRouteContractsArePublic(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(c.Application().Public())
	if err != nil {
		t.Fatal(err)
	}
	var app struct {
		Runtime struct {
			InputAssets struct {
				ModelProfile struct {
					ID                string   `json:"id"`
					Revision          string   `json:"revision"`
					Extensions        []string `json:"extensions"`
					UploadMediaType   string   `json:"upload_media_type"`
					PreviewMediaTypes []string `json:"preview_media_types"`
					Limits            struct {
						MaxBytes       int64 `json:"max_bytes"`
						MaxWork        int64 `json:"max_work"`
						MaxImagePixels int64 `json:"max_image_pixels"`
					} `json:"limits"`
				} `json:"model_profile"`
			} `json:"input_assets"`
		} `json:"runtime"`
		Chat struct {
			Harness struct {
				SourceKinds []struct {
					ID    string `json:"id"`
					Label string `json:"label"`
				} `json:"source_kinds"`
			} `json:"harness"`
		} `json:"chat"`
	}
	if err := json.Unmarshal(raw, &app); err != nil {
		t.Fatal(err)
	}
	p := app.Runtime.InputAssets.ModelProfile
	if p.ID != "static-glb-v1" || p.Revision != "1" || p.Limits.MaxBytes != 100<<20 || p.Limits.MaxWork <= 0 || p.Limits.MaxImagePixels <= 0 || len(p.Extensions) != 1 || p.Extensions[0] != ".glb" || p.UploadMediaType == "" || len(p.PreviewMediaTypes) != 2 {
		t.Fatalf("missing bounded public GLB contract: %+v", p)
	}
	if len(app.Chat.Harness.SourceKinds) != 2 || app.Chat.Harness.SourceKinds[0].ID != "task_asset" || app.Chat.Harness.SourceKinds[1].ID != "input_asset" || app.Chat.Harness.SourceKinds[1].Label == "" {
		t.Fatalf("source kinds not declared: %+v", app.Chat.Harness.SourceKinds)
	}
	for _, capability := range []generation.Capability{generation.Remesh, generation.Retexture, generation.Rigging} {
		found := false
		for _, offering := range c.List(capability) {
			if offering.ProviderID != "meshy" {
				continue
			}
			encoded, _ := json.Marshal(offering.Parameters)
			var params []struct {
				Name          string `json:"name"`
				UploadedModel *struct {
					ProfileID       string `json:"profile_id"`
					RequireTextures bool   `json:"require_textures"`
					Requirements    string `json:"requirements"`
				} `json:"uploaded_model"`
			}
			if err := json.Unmarshal(encoded, &params); err != nil {
				t.Fatal(err)
			}
			for _, param := range params {
				if param.Name != "source_asset" {
					continue
				}
				found = true
				if param.UploadedModel == nil || param.UploadedModel.ProfileID != p.ID {
					t.Fatalf("%s missing uploaded-model policy", offering.ID)
				}
				if capability == generation.Rigging && (!param.UploadedModel.RequireTextures || param.UploadedModel.Requirements == "") {
					t.Fatal("rigging must retain explicit texture/humanoid/orientation conditions")
				}
			}
		}
		if !found {
			t.Fatalf("missing expected existing source-asset route: %s", capability)
		}
	}
	for _, offering := range c.List(generation.Animation) {
		for _, parameter := range offering.Parameters {
			if parameter.Type == "asset" {
				t.Fatalf("animation unexpectedly accepts upload without real rig Task: %s", offering.ID)
			}
		}
	}
}

func TestModelInputProfileValidationAndCopies(t *testing.T) {
	t.Parallel()
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := c.Application()
	p := app.Runtime.InputAssets.ModelProfile
	if p == nil {
		t.Fatal("missing profile")
	}
	public := app.Public()
	public.Runtime.InputAssets.ModelProfile.Extensions[0] = ".changed"
	public.Runtime.InputAssets.ModelProfile.MediaTypes[0] = "changed/type"
	public.Runtime.InputAssets.ModelProfile.PreviewMediaTypes[0] = "changed/preview"
	public.Chat.Harness.SourceKinds[0].Label = "changed"
	if p.Extensions[0] != ".glb" || p.MediaTypes[0] == "changed/type" || p.PreviewMediaTypes[0] == "changed/preview" || app.Chat.Harness.SourceKinds[0].Label == "changed" {
		t.Fatal("public profile aliases private catalog")
	}
	p.Extensions[0] = ".changed"
	if c.Application().Runtime.InputAssets.ModelProfile.Extensions[0] != ".glb" {
		t.Fatal("Application profile aliases catalog")
	}
	cases := []struct {
		name   string
		mutate func(*catalog.ApplicationSchema)
	}{
		{"missing ID", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.ID = "" }},
		{"missing revision", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Revision = "" }},
		{"unknown asset type", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.AssetType = "unknown" }},
		{"empty extension", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Extensions = nil }},
		{"invalid extension", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Extensions = []string{".GLB"} }},
		{"duplicate extension", func(a *catalog.ApplicationSchema) {
			a.Runtime.InputAssets.ModelProfile.Extensions = []string{".glb", ".glb"}
		}},
		{"unsupported upload media", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.UploadMediaType = "text/html" }},
		{"unknown preview media", func(a *catalog.ApplicationSchema) {
			a.Runtime.InputAssets.ModelProfile.PreviewMediaTypes = []string{"text/html"}
		}},
		{"duplicate preview media", func(a *catalog.ApplicationSchema) {
			a.Runtime.InputAssets.ModelProfile.PreviewMediaTypes = []string{"model/gltf-binary", "model/gltf-binary"}
		}},
		{"bad preview route", func(a *catalog.ApplicationSchema) { a.Runtime.HTTP.Routes.AssetModelPreview = "/preview/{taskID}" }},
		{"unbounded bytes", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Limits.MaxBytes = 0 }},
		// upload_max_bytes bounds pictures only (#952); a model upload still has
		// to fit the multipart body.
		{"profile at the multipart limit", func(a *catalog.ApplicationSchema) {
			a.Runtime.InputAssets.ModelProfile.Limits.MaxBytes = a.Runtime.HTTP.MultipartBodyMaxBytes
		}},
		{"model upload timeout below the server read timeout", func(a *catalog.ApplicationSchema) {
			a.Runtime.InputAssets.ModelUploadReadTimeoutSeconds = a.Runtime.HTTP.ReadTimeoutSeconds - 1
		}},
		{"model upload timeout over an hour", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelUploadReadTimeoutSeconds = 3601 }},
		{"validation queue without slots", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelValidationConcurrency = 0 }},
		{"validation queue with negative slots", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelValidationConcurrency = -1 }},
		{"validation queue with absurd slots", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelValidationConcurrency = 65 }},
		{"validation queue without threshold", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelValidationQueueMinBytes = 0 }},
		{"unbounded work", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Limits.MaxWork = 0 }},
		{"unbounded depth", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Limits.MaxDepth = 0 }},
		{"unbounded vertices", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Limits.MaxVertices = 0 }},
		{"unbounded triangles", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Limits.MaxTriangles = 0 }},
		{"unbounded elements", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Limits.MaxElements = 0 }},
		{"unbounded nodes", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Limits.MaxNodes = 0 }},
		{"unbounded JSON", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Limits.MaxJSONBytes = 0 }},
		{"JSON exceeds file", func(a *catalog.ApplicationSchema) {
			a.Runtime.InputAssets.ModelProfile.Limits.MaxJSONBytes = a.Runtime.InputAssets.ModelProfile.Limits.MaxBytes + 1
		}},
		// #1013: the target query parameters of an upload are declared together
		// and are distinct identifiers that do not collide with the import purpose.
		{"target offering parameter alone", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.TargetParameter = "" }},
		{"target parameter alone", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.TargetOfferingParameter = "" }},
		{"target query names equal", func(a *catalog.ApplicationSchema) {
			a.Runtime.InputAssets.ModelProfile.TargetParameter = a.Runtime.InputAssets.ModelProfile.TargetOfferingParameter
		}},
		{"target query name not an identifier", func(a *catalog.ApplicationSchema) {
			a.Runtime.InputAssets.ModelProfile.TargetParameter = "Target-Parameter"
		}},
		{"target query reuses the import purpose", func(a *catalog.ApplicationSchema) {
			a.Runtime.InputAssets.ModelProfile.TargetParameter = a.Runtime.InputAssets.ModelImport.PurposeParameter
		}},
		{"image totals inconsistent", func(a *catalog.ApplicationSchema) { a.Runtime.InputAssets.ModelProfile.Limits.MaxTotalImagePixels = 1 }},
		{"unknown source kind", func(a *catalog.ApplicationSchema) { a.Chat.Harness.SourceKinds[1].ID = "arbitrary_url" }},
		{"duplicate source kind", func(a *catalog.ApplicationSchema) { a.Chat.Harness.SourceKinds[1] = a.Chat.Harness.SourceKinds[0] }},
		{"missing source copy", func(a *catalog.ApplicationSchema) { a.Chat.Harness.SourceKinds[1].Description = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := c.Application()
			tc.mutate(&a)
			if err := catalog.ValidateApplicationSchema(a); err == nil {
				t.Fatal("invalid uploaded-model declaration accepted")
			}
		})
	}
}

// #1013: the default Schema declares the two query parameters of a targeted
// upload, the browser gets them, and a Schema without them stays valid (the
// upload is then judged only by the global profile).
func TestModelProfileDeclaresTheTargetQueryParametersOfAnUpload(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := c.Application()
	profile := app.Runtime.InputAssets.ModelProfile
	if profile.TargetOfferingParameter != "offering_id" || profile.TargetParameter != "parameter" {
		t.Fatalf("target query parameters %q, %q", profile.TargetOfferingParameter, profile.TargetParameter)
	}
	raw, err := json.Marshal(app.Public())
	if err != nil || !bytes.Contains(raw, []byte(`"target_offering_parameter":"offering_id"`)) || !bytes.Contains(raw, []byte(`"target_parameter":"parameter"`)) {
		t.Fatalf("public projection lacks the target query parameters: %v", err)
	}
	for _, key := range []string{"error.model_upload_over_target_limit", "error.model_upload_target_invalid"} {
		if app.Content.Messages[key] == "" {
			t.Fatalf("message %s is not declared", key)
		}
	}
	app.Runtime.InputAssets.ModelProfile.TargetOfferingParameter, app.Runtime.InputAssets.ModelProfile.TargetParameter = "", ""
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Fatalf("a Schema without target query parameters: %v", err)
	}
}

// #952: the model limit is its own number. The picture ceiling stays 50 MiB
// while the profile takes 100 MiB, and a Catalog that leaves the longer read
// timeout out stays valid (it keeps the server-wide one).
func TestHundredMiBModelProfileMayExceedThePictureUploadLimit(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := c.Application()
	input := app.Runtime.InputAssets
	if input.UploadMaxBytes != 50<<20 || input.ModelProfile.Limits.MaxBytes != 100<<20 || input.ModelProfile.Limits.MaxBytes <= input.UploadMaxBytes {
		t.Fatalf("picture ceiling %d, model profile %d", input.UploadMaxBytes, input.ModelProfile.Limits.MaxBytes)
	}
	if input.ModelUploadReadTimeoutSeconds <= app.Runtime.HTTP.ReadTimeoutSeconds {
		t.Fatalf("model upload read timeout %d must extend the server-wide %d", input.ModelUploadReadTimeoutSeconds, app.Runtime.HTTP.ReadTimeoutSeconds)
	}
	app.Runtime.InputAssets.ModelUploadReadTimeoutSeconds = 0
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Fatalf("an unset model upload timeout must stay valid: %v", err)
	}
}

// #952: large model validations queue instead of being refused. The default
// takes two at a time above 8 MiB, both numbers are tunable, and the limit is
// server-only: it never reaches the public projection.
func TestModelValidationQueueIsDeclaredTunableAndServerOnly(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := c.Application()
	input := app.Runtime.InputAssets
	if input.ModelValidationConcurrency != 2 || input.ModelValidationQueueMinBytes != 8<<20 {
		t.Fatalf("queue defaults = %d slots over %d bytes", input.ModelValidationConcurrency, input.ModelValidationQueueMinBytes)
	}
	app.Runtime.InputAssets.ModelValidationConcurrency = 64
	app.Runtime.InputAssets.ModelValidationQueueMinBytes = 1
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Fatalf("the queue numbers are tunable within 1..64 and >=1: %v", err)
	}
	projected, err := json.Marshal(c.Application().Public())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(projected, []byte("model_validation")) {
		t.Fatal("the validation queue settings must stay server-only")
	}
}

func TestModelPreviewCanBeWithdrawnWithoutChangingUploadOrDownload(t *testing.T) {
	c, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	app := c.Application()
	app.Runtime.HTTP.Routes.AssetModelPreview = ""
	app.Runtime.InputAssets.ModelProfile.PreviewMediaTypes = nil
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Fatal(err)
	}
	if app.Runtime.HTTP.Routes.AssetItem == "" || app.Runtime.HTTP.Routes.Assets == "" || app.Runtime.InputAssets.ModelProfile.UploadMediaType == "" {
		t.Fatal("preview withdrawal changed upload/download")
	}
}
