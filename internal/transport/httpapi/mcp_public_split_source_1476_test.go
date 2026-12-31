package httpapi_test

import (
	"database/sql"
	"maps"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1476: every part of a split result is a file of its own, so process_model
// needs to know which; nothing is paid for on the first one by itself. The
// free steps are in internal/app, where the platform's own converters run.
func TestMCPProcessModelAsksWhichPartOfASplitModel_1476(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		parts   int
		old     bool
		refused bool
	}{"three parts": {parts: 3, refused: true}, "one part": {parts: 1}, "a Catalog without the text": {parts: 3, old: true}} {
		f := newMCPFixture(t, nil, func(app *catalog.ApplicationSchema) {
			if test.old {
				app.MCPPublic.Messages.SourcePartRequired = ""
				english := app.Localization.Bundles["en"]
				english.Fields = maps.Clone(english.Fields)
				delete(english.Fields, "mcp_public.messages.source_part_required")
				localization := *app.Localization
				localization.Bundles = maps.Clone(localization.Bundles)
				localization.Bundles["en"] = english
				app.Localization = &localization
			}
		})
		key := f.issueKey("owner-a", "generate")
		model := taskID(t, f.call(key, "create_model", map[string]any{"prompt": "a barrel", "asset": "Barrel", "idempotency_key": idem("model")}))
		f.finish("owner-a", model)
		file := f.splitInto(model, test.parts)
		remesh := func(args map[string]any) toolResult {
			args["operation"], args["source_task_id"], args["asset"], args["idempotency_key"] = "remesh", model, "Barrel", idem("remesh")
			return f.call(key, "process_model", args)
		}
		result := remesh(map[string]any{})
		if !test.refused {
			if result.isError {
				t.Errorf("%s: %s", name, result.raw)
			}
			continue
		}
		if !result.isError || result.problemCode() != "source_part_required" || !strings.Contains(result.raw, "#1 = "+file+", #2 = part-2, #3 = part-3") ||
			f.countRows(`SELECT COUNT(*) FROM generation_tasks WHERE capability = 'remesh'`) != 0 {
			t.Fatalf("%s: %s", name, result.raw)
		}
		if named := remesh(map[string]any{"source_asset_id": "part-2"}); named.problemCode() == "source_part_required" {
			t.Errorf("a named part: %s", named.raw)
		}
	}
}

// splitInto makes a finished model Task look like a split result with that many
// parts, and returns the file of the first one.
func (f *mcpFixture) splitInto(task string, parts int) string {
	f.t.Helper()
	database, err := sql.Open("sqlite", f.databasePath)
	if err != nil {
		f.t.Fatal(err)
	}
	defer database.Close()
	var file, columns string
	if err := database.QueryRow(`SELECT id FROM generation_assets WHERE task_id = ? AND role = 'model' ORDER BY ordinal LIMIT 1`, task).Scan(&file); err != nil {
		f.t.Fatal(err)
	}
	if err := database.QueryRow(`SELECT group_concat(name) FROM pragma_table_info('generation_assets') WHERE name NOT IN ('id','role','ordinal','storage_key')`).Scan(&columns); err != nil {
		f.t.Fatal(err)
	}
	add := func(id, role string, ordinal int) {
		if _, err := database.Exec(`INSERT INTO generation_assets (id,role,ordinal,storage_key,`+columns+`) SELECT ?,?,?,storage_key||?,`+columns+
			` FROM generation_assets WHERE id = ?`, id, role, ordinal, id, file); err != nil {
			f.t.Fatal(err)
		}
	}
	if _, err := database.Exec(`DELETE FROM generation_assets WHERE task_id = ? AND role = 'model' AND id <> ?`, task, file); err != nil {
		f.t.Fatal(err)
	}
	for part, id := range []string{"", "part-2", "part-3"}[:parts] {
		if part > 0 {
			add(id, "model", part+1)
		}
	}
	add("manifest", "parts_manifest", 1)
	return file
}
