package httpapi

import (
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// retryNotice is the public projection of a Task the system retried by itself
// (#1309): attempt is the 1-based number of the current run, detail the whole
// Schema sentence (messages["task.retry_notice"]) in the reader's language.
type retryNotice struct {
	Attempt int    `json:"attempt"`
	Detail  string `json:"detail"`
}

// retryNoticeOf names the previous failure by its public copy, never by the
// upstream's words: messages["task.retry_reason.<class>"] where the class text
// would ask the person to retry what the system already did, else the text the
// attempt.retry_scheduled event carries. A Schema without the sentence shows no
// notice.
func (s *Server) retryNoticeOf(locale string, retry *generation.SystemRetry) *retryNotice {
	if retry == nil || retry.LastFailure == nil {
		return nil
	}
	template := s.messageIn(locale, "task.retry_notice")
	reason := s.messageIn(locale, "task.retry_reason."+string(retry.LastFailure.Class))
	if reason == "" {
		reason = s.publicFailure(locale, retry.LastFailure).Detail
	}
	if template == "" || reason == "" {
		return nil
	}
	return &retryNotice{Attempt: retry.Attempt, Detail: strings.NewReplacer(
		"{attempt}", strconv.Itoa(retry.Attempt), "{reason}", reason).Replace(template)}
}
