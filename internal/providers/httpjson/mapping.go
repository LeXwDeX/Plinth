package httpjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// ClassifyWithMapping 返回按连接级 error_mapping 声明驱动的通用分类器。
// 未命中任何声明规则时返回 nil，回退到 httpjson 默认 HTTP 状态码分类；
// 声明表本身不含任何 provider 身份分支。
func ClassifyWithMapping(mapping *generation.ErrorMapping) HTTPErrorClassifier {
	if mapping == nil {
		return nil
	}
	return func(response *http.Response, payload []byte) error {
		rule, ok := matchErrorMapping(mapping, response.StatusCode, payload)
		if !ok {
			return nil
		}
		header := mapping.RetryAfterHeader
		if strings.TrimSpace(header) == "" {
			header = "Retry-After"
		}
		failure := &generation.Failure{
			Class:      generation.FailureClass(rule.Class),
			Retryable:  rule.Retryable,
			SafeDetail: publicHTTPErrorMessage(response.StatusCode),
			RetryAfter: retryAfterWhen(response.Header.Get(header), rule.Retryable),
		}
		withUpstreamEvidence(failure, response.StatusCode, payload)
		return &generation.ProviderError{Failure: failure}
	}
}

func retryAfterWhen(value string, retryable bool) time.Duration {
	if !retryable {
		return 0
	}
	return retryAfter(value)
}

func matchErrorMapping(
	mapping *generation.ErrorMapping,
	status int,
	payload []byte,
) (generation.ErrorClassRule, bool) {
	if rule, ok := matchSpecificCode(mapping, payload); ok {
		return rule, true
	}
	// An out-of-balance or used-up quota refusal arrives under whatever
	// status the provider picks (402, 403, 429), and a broad status range
	// such as 403 -> upstream denied or 429 -> rate limited would otherwise
	// hide it (#120: a gateway's 429 quota_exceeded was queued and resent as
	// a rate limit). Evidence the connection declares as an exhausted balance
	// or key quota therefore outranks the status ranges.
	if rule, ok := matchExhaustionEvidence(mapping, status, payload); ok {
		return rule, true
	}
	if rule, ok := matchSpecificMessage(mapping, payload, status); ok {
		return rule, true
	}
	for _, rangeRule := range mapping.HTTPStatusRanges {
		if status >= rangeRule.Min && status <= rangeRule.Max {
			return generation.ErrorClassRule{
				Class:     rangeRule.Class,
				Retryable: rangeRule.Retryable,
			}, true
		}
	}
	if rule, ok := mapping.UpstreamStatusMap[strconv.Itoa(status)]; ok {
		return rule, true
	}
	_, code := declaredErrorEvidence(mapping, payload)
	if code != "" {
		if rule, ok := mapping.UpstreamCodeMap[code]; ok {
			return rule, true
		}
	}
	return matchDeclaredMessage(mapping, payload, status, func(generation.ErrorMessageMatcher) bool { return true })
}

// matchSpecificCode returns the rule of a code the connection declares as more
// specific than its status (before_status_ranges, #1194). A connection whose
// error_fields describe a task's error (Meshy task_error.*) still answers a
// refused request with the code at the top level or under error, so the generic
// envelope is read when the declared paths hold no code.
func matchSpecificCode(
	mapping *generation.ErrorMapping,
	payload []byte,
) (generation.ErrorClassRule, bool) {
	_, code := declaredErrorEvidence(mapping, payload)
	if code == "" {
		_, code = errorEvidence(payload)
	}
	rule, ok := mapping.UpstreamCodeMap[code]
	if !ok || !rule.BeforeStatusRanges {
		return generation.ErrorClassRule{}, false
	}
	return rule, true
}

// matchSpecificMessage returns a message matcher the connection declares as
// more specific than the status ranges (before_status_ranges).
func matchSpecificMessage(
	mapping *generation.ErrorMapping,
	payload []byte,
	status int,
) (generation.ErrorClassRule, bool) {
	return matchDeclaredMessage(mapping, payload, status, func(matcher generation.ErrorMessageMatcher) bool {
		return matcher.BeforeStatusRanges
	})
}

// matchExhaustionEvidence returns a declared code or message whose class says
// the account balance or the key's quota is used up. Waiting does not bring
// either back, so these classes are definite refusals that must not read as
// the retryable rate limit or upstream error a status range declares.
func matchExhaustionEvidence(
	mapping *generation.ErrorMapping,
	status int,
	payload []byte,
) (generation.ErrorClassRule, bool) {
	_, code := declaredErrorEvidence(mapping, payload)
	if code != "" {
		if rule, ok := mapping.UpstreamCodeMap[code]; ok && exhaustionClass(rule.Class) {
			return rule, true
		}
	}
	return matchDeclaredMessage(mapping, payload, status, func(matcher generation.ErrorMessageMatcher) bool {
		return exhaustionClass(matcher.Class)
	})
}

// DeclaredExhaustion reports whether the connection's mapping classifies an
// upstream refusal (HTTP status and body) as a used-up account balance or key
// quota, and which of the two. Callers outside this client, such as the chat
// model adapter, use it so one Schema declaration and one matching algorithm
// decide for every upstream call (#120).
func DeclaredExhaustion(
	mapping *generation.ErrorMapping,
	status int,
	payload []byte,
) (generation.FailureClass, bool) {
	if mapping == nil {
		return "", false
	}
	rule, ok := matchErrorMapping(mapping, status, payload)
	if !ok || !exhaustionClass(rule.Class) {
		return "", false
	}
	return generation.FailureClass(rule.Class), true
}

func exhaustionClass(class string) bool {
	switch generation.FailureClass(class) {
	case generation.FailureInsufficientBalance, generation.FailureCredentialQuota:
		return true
	default:
		return false
	}
}

// MappedCodeRule reports the rule a connection's declared code map gives an
// upstream code word that arrived outside an HTTP error response: a 200
// answer's finish reason or prompt block reason (Google reports a blocked
// prompt or a refused image this way), or a task-level code. The word is
// matched case-insensitively, because the code map is written in the
// lower-case vocabulary the Schema uses while the reason words arrive in
// upper case (SAFETY, IMAGE_SAFETY). ok is false when the connection declares
// nothing for the word, and the caller keeps its own classification.
func MappedCodeRule(mapping *generation.ErrorMapping, word string) (generation.ErrorClassRule, bool) {
	if mapping == nil {
		return generation.ErrorClassRule{}, false
	}
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return generation.ErrorClassRule{}, false
	}
	rule, ok := mapping.UpstreamCodeMap[word]
	if !ok || rule.Class == "" {
		return generation.ErrorClassRule{}, false
	}
	return rule, true
}

// matchDeclaredMessage is the one loop over a connection's message matchers:
// the first matcher that selected accepts, applies to this HTTP status and
// hits the declared error message wins.
func matchDeclaredMessage(
	mapping *generation.ErrorMapping,
	payload []byte,
	status int,
	selected func(generation.ErrorMessageMatcher) bool,
) (generation.ErrorClassRule, bool) {
	message := declaredErrorMessage(mapping, payload, status)
	for _, matcher := range mapping.MessageMatchers {
		if !selected(matcher) || (matcher.HTTPStatus != nil && !matcher.HTTPStatus.Contains(status)) {
			continue
		}
		if messageMatcherHits(matcher, message) {
			return generation.ErrorClassRule{Class: matcher.Class, Retryable: matcher.Retryable}, true
		}
	}
	return generation.ErrorClassRule{}, false
}

// ClassifyMessageWithMapping is the connection's declared message matchers
// applied to an error text that did not come as an HTTP error response: what a
// task itself says once the job ended FAILED (#299). A matcher bound to an HTTP
// status describes a response, so it never applies here. ok is false when no
// matcher hits, and the caller keeps its own classification.
func ClassifyMessageWithMapping(
	mapping *generation.ErrorMapping,
	message string,
) (generation.ErrorClassRule, bool) {
	if mapping == nil || strings.TrimSpace(message) == "" {
		return generation.ErrorClassRule{}, false
	}
	for _, matcher := range mapping.MessageMatchers {
		if matcher.HTTPStatus == nil && messageMatcherHits(matcher, message) {
			return generation.ErrorClassRule{Class: matcher.Class, Retryable: matcher.Retryable}, true
		}
	}
	return generation.ErrorClassRule{}, false
}

func messageMatcherHits(matcher generation.ErrorMessageMatcher, message string) bool {
	if matcher.Equals != "" {
		return strings.EqualFold(strings.TrimSpace(message), matcher.Equals)
	}
	lowered := strings.ToLower(message)
	for _, needle := range matcher.ContainsAll {
		if !strings.Contains(lowered, strings.ToLower(needle)) {
			return false
		}
	}
	if len(matcher.ContainsAny) > 0 {
		for _, needle := range matcher.ContainsAny {
			if strings.Contains(lowered, strings.ToLower(needle)) {
				return true
			}
		}
		return false
	}
	return len(matcher.ContainsAll) > 0
}

// declaredErrorEvidence 按声明路径（缺省用通用信封）提取错误码与消息。
func declaredErrorEvidence(
	mapping *generation.ErrorMapping,
	payload []byte,
) (message string, code string) {
	var document map[string]any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return "", ""
	}
	code = stringAtJSONPath(document, mapping.ErrorFields.CodePath)
	if code == "" {
		code = stringAtJSONPath(document, mapping.ErrorFields.TypePath)
	}
	message = stringAtJSONPath(document, mapping.ErrorFields.MessagePath)
	if code == "" && message == "" && mapping.ErrorFields == (generation.ErrorFieldPaths{}) {
		genericMessage, genericCode := errorEvidence(payload)
		return genericMessage, genericCode
	}
	return message, code
}

func declaredErrorMessage(
	mapping *generation.ErrorMapping,
	payload []byte,
	status int,
) string {
	message, _ := declaredErrorEvidence(mapping, payload)
	if message == "" {
		message = safeMessage(payload)
	}
	if message == "" {
		message = fmt.Sprintf("Provider 返回 HTTP %d", status)
	}
	return message
}

// stringAtJSONPath 按点分段路径取字符串（数字编码为十进制字符串）。
func stringAtJSONPath(document map[string]any, path string) string {
	segments := strings.Split(strings.TrimSpace(path), ".")
	if len(segments) == 0 || segments[0] == "" {
		return ""
	}
	var current any = document
	for index, segment := range segments {
		object, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		value, exists := object[segment]
		if !exists {
			return ""
		}
		current = value
		if index == len(segments)-1 {
			return scalarString(current)
		}
	}
	return ""
}

func scalarString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

// ClassifyPayloadWithMapping 按连接级 error_mapping 分类任务观察/业务
// 信封中的错误证据：分类词表键取 type_path 值（缺省 code_path 值），
// UpstreamCode 记录 code_path 值。未命中声明码表时返回 fallback 分类；
// 这是 meshy task_error / tripo 业务 code 共用的通用算法。
func ClassifyPayloadWithMapping(
	mapping *generation.ErrorMapping,
	payload []byte,
	fallbackClass generation.FailureClass,
	fallbackDetail string,
) *generation.Failure {
	classKey := ""
	upstreamCode := ""
	if mapping != nil {
		var document map[string]any
		decoder := json.NewDecoder(bytes.NewReader(payload))
		decoder.UseNumber()
		if err := decoder.Decode(&document); err == nil {
			classKey = stringAtJSONPath(document, mapping.ErrorFields.TypePath)
			upstreamCode = stringAtJSONPath(document, mapping.ErrorFields.CodePath)
		}
	}
	if classKey == "" {
		classKey = upstreamCode
	}
	failure := &generation.Failure{
		Class:      fallbackClass,
		Retryable:  false,
		SafeDetail: fallbackDetail,
	}
	if classKey != "" {
		if rule, ok := mapping.UpstreamCodeMap[classKey]; ok {
			failure.Class = generation.FailureClass(rule.Class)
			failure.Retryable = rule.Retryable
		}
	}
	if upstreamCode != "" {
		failure.UpstreamCode = upstreamCode
	}
	return failure
}
