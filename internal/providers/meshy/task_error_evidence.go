package meshy

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

const taskErrorCodeRunes = 64

var taskErrorCode = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)

// taskErrorEvidence returns the internal forensic code and excerpt for a
// failed Meshy task from the official task_error object (type, code, message).
// Messages are upstream-controlled and may echo the submitted prompt, signed
// URLs, tokens or e-mail addresses, so the excerpt goes through the one shared
// sanitizer (generation.UpstreamExcerpt); echoes are the frozen task input's
// free-text values, stripped exactly. A code that is not a plain token is
// dropped entirely.
func taskErrorEvidence(response taskResponse, echoes ...string) (code, excerpt string) {
	if response.TaskError == nil {
		return "", ""
	}
	code = strings.TrimSpace(response.TaskError.Code)
	if len(code) > taskErrorCodeRunes || !taskErrorCode.MatchString(code) {
		code = ""
	}
	parts := make([]string, 0, 3)
	if kind := strings.TrimSpace(response.TaskError.Type); kind != "" && len(kind) <= taskErrorCodeRunes && taskErrorCode.MatchString(kind) {
		parts = append(parts, "type="+kind)
	}
	if code != "" {
		parts = append(parts, "code="+code)
	}
	if message := strings.TrimSpace(response.TaskError.Message); message != "" {
		parts = append(parts, "message="+message)
	}
	return code, generation.UpstreamExcerpt(strings.Join(parts, " "), generation.UpstreamExcerptRunes, echoes...)
}

// reportsCharge says whether a FAILED task states that it was charged (#1357):
// a positive consumed_credits. The tasks page defines the field as the credits
// charged after any refund and gives 0 for a failed task, so a positive value
// outweighs the general refund rule. A queued or running task shows its price
// in the same field, so only a FAILED one may be asked. An absent, null or
// unreadable value states nothing.
func (response taskResponse) reportsCharge() bool {
	var credits float64
	return json.Unmarshal(response.Raw["consumed_credits"], &credits) == nil && credits > 0
}

// reportsNoCharge says whether a CANCELED (#1398) or FAILED (#1360) task states
// that it cost nothing: a consumed_credits of zero. An absent, null or unreadable value
// states nothing.
func (response taskResponse) reportsNoCharge() bool {
	var credits *float64
	return json.Unmarshal(response.Raw["consumed_credits"], &credits) == nil && credits != nil && *credits == 0
}
