package httpapi_test

import (
	"strings"
	"testing"
)

// #953: a failure the platform named itself (a refused import) reads as its own
// Schema text with the argument filled, not as "task input invalid". Only a key
// under failure.reason. is resolved, so a stored value cannot select any other
// message; an unknown key falls back to the class text.
func TestImportFailedTaskPublicDetailIsTheSchemaReason(t *testing.T) {
	t.Parallel()
	f := newMCPFixture(t, nil)
	key := f.issueKey("owner-a", "read")
	for name, test := range map[string]struct {
		failure string
		want    string
		not     string
	}{
		"reason with argument": {
			`{"class":"invalid_input","retryable":false,"detail":"x","reason":"failure.reason.import_required_extension","reason_arg":"VENDOR_effect"}`,
			"VENDOR_effect", "任务输入无效",
		},
		"reason without argument": {
			`{"class":"invalid_input","retryable":false,"detail":"x","reason":"failure.reason.import_draco"}`,
			"Draco", "任务输入无效",
		},
		"a key outside the reason texts": {
			`{"class":"invalid_input","retryable":false,"detail":"x","reason":"failure.internal"}`,
			"任务输入无效", "任务处理失败",
		},
		"an unknown reason": {
			`{"class":"invalid_input","retryable":false,"detail":"x","reason":"failure.reason.nothing"}`,
			"任务输入无效", "nothing",
		},
	} {
		task := f.succeededTask("owner-a", "", "reason-"+strings.ReplaceAll(name, " ", "-"))
		f.exec(`UPDATE generation_tasks SET state = 'FAILED', failure_json = ? WHERE id = ?`, test.failure, string(task.ID))
		got := f.call(key, "get_task", map[string]any{"task_id": string(task.ID)})
		detail, _ := got.structured["task"].(map[string]any)["failure"].(map[string]any)["detail"].(string)
		if !strings.Contains(detail, test.want) || strings.Contains(detail, test.not) {
			t.Errorf("%s: detail %q, want it to contain %q and not %q", name, detail, test.want, test.not)
		}
	}
}
