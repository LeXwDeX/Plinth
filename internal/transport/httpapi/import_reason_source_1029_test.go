package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/assets/modelimport"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/logging"
	"github.com/LeXwDeX/Plinth/internal/routing"
)

// #1029: an import refusal is named by its stable Schema reason, not by a Go
// copy of its wording. When an operator rewrites a reason in the Schema, the
// upload-time refusal and the failed import Task show the new wording, in the
// request's language, and both read the same text.
func TestImportRefusalWordingComesFromTheSchemaAtUploadAndOnTheTask(t *testing.T) {
	t.Parallel()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	application := product.Application()
	const key = "failure.reason.import_format_mismatch"
	application.Content.Messages[key] = "改写过的中文：这不是 {detail} 文件。"
	application.Localization.Bundles["en"].Messages[key] = "Rewritten English: this is not a {detail} file."
	texts, err := catalog.NewTextLocalizer(application)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{application: application, texts: texts, logger: logging.New(&bytes.Buffer{}, slog.LevelDebug)}
	route, err := routing.ParseOne("/api/v1/tasks/{taskID}", "taskID")
	if err != nil {
		t.Fatal(err)
	}
	refusal := (&modelimport.Refusal{Reason: "format_mismatch", Arg: "PLY"}).DomainError("upload_input_asset")
	for locale, want := range map[string]string{
		"":   "改写过的中文：这不是 PLY 文件。",
		"en": "Rewritten English: this is not a PLY file.",
	} {
		upload := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/task-x", nil)
		if locale != "" {
			request.Header.Set("Accept-Language", locale)
		}
		requestLogMiddleware(server.logger, []routing.One{route}, localeTraceMiddleware(application, texts,
			http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { server.writeDomainError(writer, refusal) }))).ServeHTTP(upload, request)
		if upload.Code != http.StatusBadRequest || !strings.Contains(upload.Body.String(), want) {
			t.Errorf("upload refusal in %q = %d %s, want %q", locale, upload.Code, upload.Body.String(), want)
		}
		// The failed import Task says the same thing: one Schema text.
		failure := &generation.Failure{
			Class: generation.FailureInvalidInput, SafeDetail: refusal.Detail,
			Reason: (&modelimport.Refusal{Reason: "format_mismatch"}).ReasonKey(), ReasonArg: "PLY",
		}
		if got := server.publicFailure(locale, failure).Detail; got != want {
			t.Errorf("task failure in %q = %q, want %q", locale, got, want)
		}
	}
	if strings.Contains(refusal.Detail, "文件") || strings.Contains(refusal.Detail, "PLY") {
		t.Errorf("the refusal's own Detail must not be prose: %q", refusal.Detail)
	}
}
