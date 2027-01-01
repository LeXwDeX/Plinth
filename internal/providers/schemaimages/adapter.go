// Package schemaimages executes the synchronous image protocol declared by an Offering.
package schemaimages

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/httpjson"
	"github.com/LeXwDeX/Plinth/internal/providers/imagewire"
)

type Config struct {
	BaseURL        string
	APIKey         string
	AuthHeader     string
	AuthPrefix     string
	RequestTimeout time.Duration
	ErrorMapping   *generation.ErrorMapping
	HTTPClient     *http.Client
	InputAssets    generation.InputAssetResolver
	// ScratchDir holds private upload copies (spooled multipart bodies).
	// Empty means os.TempDir(); production passes the storage volume's tmp
	// directory because the container's /tmp is a small tmpfs (#321 A).
	ScratchDir string
}
type Adapter struct {
	client  *httpjson.Client
	inputs  generation.InputAssetResolver
	mapping *generation.ErrorMapping
}

func New(config Config) (*Adapter, error) {
	classify := httpjson.ClassifyGatewayError
	if config.ErrorMapping != nil {
		// 连接级声明式错误词表；网关通用分类器保留为未声明时的安全兜底。
		classify = httpjson.ClassifyWithMapping(config.ErrorMapping)
	}
	client, err := httpjson.NewWithConfig(httpjson.Config{
		BaseURL:        config.BaseURL,
		APIKey:         config.APIKey,
		AuthHeader:     config.AuthHeader,
		AuthPrefix:     config.AuthPrefix,
		RequestTimeout: config.RequestTimeout,
		ErrorMapping:   config.ErrorMapping,
		HTTPClient:     config.HTTPClient,
		ClassifyError:  classify,
		SpoolDir:       config.ScratchDir,
	})
	if err != nil {
		return nil, err
	}
	return &Adapter{client: client, inputs: config.InputAssets, mapping: config.ErrorMapping}, nil
}
func (a *Adapter) Start(ctx context.Context, request generation.StartRequest) (generation.Observation, error) {
	var protocol imagewire.Protocol
	if err := json.Unmarshal(request.Offering.ProviderOptions, &protocol); err != nil || protocol.Endpoint == "" || protocol.Response.ImagesPath == "" {
		return generation.Observation{}, failure(generation.FailureProtocol, "图片协议配置无效")
	}
	var response map[string]any
	var exchange httpjson.Response
	client := a.client.WithMaxResponseBytes(protocol.MaxResponseBytes)
	client.AuthHeader, client.AuthPrefix = protocol.AuthHeader, protocol.AuthPrefix
	if protocol.RequestEncoding == "multipart" {
		multipartBody, contentType, err := imagewire.EncodeMultipart(ctx, request, a.inputs)
		if err != nil {
			return generation.Observation{}, encodeFailure(err)
		}
		if exchange, err = client.DoResponse(ctx, http.MethodPost, protocol.Endpoint, multipartBody, contentType, request.SubmissionKey, &response, true); err != nil {
			return generation.Observation{}, err
		}
	} else {
		body, err := a.buildBody(ctx, request, protocol)
		if err != nil {
			return generation.Observation{}, encodeFailure(err)
		}
		if exchange, err = client.DoJSONResponse(ctx, http.MethodPost, protocol.Endpoint, body, request.SubmissionKey, &response, true); err != nil {
			return generation.Observation{}, err
		}
	}
	var claims []generation.ArtifactClaim
	for _, raw := range imagewire.Select(response, protocol.Response.ImagesPath) {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		encoded, _ := item[protocol.Response.Base64Field].(string)
		locator, _ := item[protocol.Response.URLField].(string)
		mime, _ := item[protocol.Response.MediaTypeField].(string)
		if encoded == "" && locator == "" {
			continue
		}
		claim := generation.ArtifactClaim{Role: protocol.Response.Role, Locator: locator, MediaType: mime, ID: fmt.Sprintf("%s:image:%d", request.AttemptID, len(claims))}
		if encoded != "" {
			if strings.HasPrefix(encoded, "data:") {
				parts := strings.SplitN(encoded, ",", 2)
				if len(parts) != 2 {
					return generation.Observation{}, failure(generation.FailureProtocol, "上游图片编码无效")
				}
				encoded = parts[1]
			}
			var decodeErr error
			claim.Inline, decodeErr = base64.StdEncoding.DecodeString(encoded)
			if decodeErr != nil || len(claim.Inline) == 0 {
				return generation.Observation{}, failure(generation.FailureProtocol, "上游图片编码无效")
			}
			claim.MediaType = http.DetectContentType(claim.Inline)
			if !strings.HasPrefix(claim.MediaType, "image/") {
				return generation.Observation{}, failure(generation.FailureProtocol, "上游未返回有效图片")
			}
			claim.Locator = ""
		}
		if claim.MediaType == "" {
			claim.MediaType = protocol.Response.DefaultMediaType
		}
		claims = append(claims, claim)
	}
	if len(claims) == 0 {
		// 上游用 200 答复表达“没有出图”的原因（legacy finishReason、
		// promptFeedback.blockReason）时，按连接 error_mapping 的码表分类，
		// 而不是一律读成协议错误：内容阻断要落到 content_rejected，Agent 才
		// 会去改输入/换图，而不是重试同一条请求。
		// The class and text stay as they were; the excerpt only records which
		// picture-less shape the 2xx answer had (#802).
		echoes := generation.InputEchoes(request.Offering, request.Input)
		if reason, rule, ok := a.blockedReason(response, protocol); ok {
			class := generation.FailureClass(rule.Class)
			return generation.Observation{}, withExcerpt(
				failureWithRetry(class, noPictureMessage(class, reason), rule.Retryable),
				noPictureEvidence(response, protocol, exchange, reason, request.SubmissionKey, echoes),
			)
		}
		return generation.Observation{}, withExcerpt(
			failure(generation.FailureProtocol, "上游完成但未返回图片"),
			noPictureEvidence(response, protocol, exchange, "", request.SubmissionKey, echoes),
		)
	}
	a.composeMasked(ctx, request, protocol, claims)
	return generation.Observation{Phase: generation.UpstreamCompleted, Progress: 100, Artifacts: claims, DedupeKey: string(request.AttemptID) + ":completed"}, nil
}

// buildBody encodes a JSON request. An edit that sends its mask as a reference
// decodes, scales and encodes a picture of up to alpha_flatten.max_pixels, so it
// takes a composeSlots turn for that, given back before the request is sent
// (#1483). One that is cancelled while it waits has sent nothing.
func (a *Adapter) buildBody(ctx context.Context, request generation.StartRequest, protocol imagewire.Protocol) (map[string]any, error) {
	if protocol.MaskReference != nil && imagewire.SendsMask(request, protocol) {
		select {
		case composeSlots <- struct{}{}:
			defer func() { <-composeSlots }()
		case <-ctx.Done():
			return nil, failureWithRetry(generation.FailureTransport, "等待处理局部重绘图片时已取消或超时，尚未向上游提交", true)
		}
	}
	return imagewire.Build(ctx, request, a.inputs)
}

// composeSlots bounds the masked edits composed, or encoded by buildBody, at the
// same time in this process (#1443). A composition holds several uncompressed copies of the
// picture: at GPT Image's largest size (8.3 megapixels) it peaked at 150 to
// 330 MB, and eight at once, the coordinator's concurrency, at 2.6 GB.
var composeSlots = make(chan struct{}, 2)

// composeMasked replaces the pictures of a masked edit with their composition
// onto the reference picture (#1107). It runs before the Observation is
// recorded, on stored inputs only, so a recovered Task keeps the composed bytes
// and never calls the upstream again for them. The answer is already paid for:
// a picture that cannot be composed stays as the upstream made it, and the log
// says why. A Task that is cancelled while it waits for its turn stops waiting
// and keeps the upstream's pictures too.
func (a *Adapter) composeMasked(ctx context.Context, request generation.StartRequest, protocol imagewire.Protocol, claims []generation.ArtifactClaim) {
	keepAnswer := func(claimID string, err error) {
		reason := "unknown"
		var refused *imagewire.MaskCompositeError
		if errors.As(err, &refused) {
			reason = refused.Reason
		}
		slog.Warn("局部重绘结果未按蒙版合成，保留上游原图", "event", "image.mask_composite_skipped",
			"task_id", string(request.TaskID), "attempt_id", string(request.AttemptID), "claim_id", claimID,
			"offering_id", string(request.Offering.ID), "reason", reason)
	}
	if !imagewire.SendsMask(request, protocol) {
		return
	}
	select {
	case composeSlots <- struct{}{}:
		defer func() { <-composeSlots }()
	case <-ctx.Done():
		keepAnswer("", &imagewire.MaskCompositeError{Reason: "canceled", Err: ctx.Err()})
		return
	}
	compositor, err := imagewire.NewMaskCompositor(ctx, request, protocol, a.inputs)
	if err != nil {
		keepAnswer("", err)
		return
	}
	if compositor == nil {
		return
	}
	for index := range claims {
		claim := &claims[index]
		if len(claim.Inline) == 0 {
			keepAnswer(claim.ID, &imagewire.MaskCompositeError{Reason: "not_inline", Err: errors.New("the answer carries a locator, not the picture")})
			continue
		}
		composed, err := compositor.Compose(claim.Inline)
		if err != nil {
			keepAnswer(claim.ID, err)
			continue
		}
		claim.Inline, claim.MediaType = composed, "image/png"
	}
}

// blockedReason reads the reason words a picture-less 200 answer carries, in
// the order the Offering's protocol declares them (a prompt-level block first:
// it means there is no candidate at all), and maps each through the
// connection's declared error code map. ok is false when the protocol declares
// no such field, or none of the words is mapped, so an unmapped reason stays
// the protocol failure it was.
func (a *Adapter) blockedReason(response map[string]any, protocol imagewire.Protocol) (string, generation.ErrorClassRule, bool) {
	for _, path := range []string{protocol.Response.PromptFeedbackPath, protocol.Response.FinishReasonPath} {
		if strings.TrimSpace(path) == "" {
			continue
		}
		for _, raw := range imagewire.Select(response, path) {
			word, ok := raw.(string)
			if !ok {
				continue
			}
			if rule, ok := httpjson.MappedCodeRule(a.mapping, word); ok {
				return strings.TrimSpace(word), rule, true
			}
		}
	}
	return "", generation.ErrorClassRule{}, false
}

// noPictureMessage is the task text of a 200 answer that reported no picture.
// It names the upstream's reason word for forensics but never repeats an
// upstream message: the word is from the Provider's documented vocabulary, an
// upstream message is not.
func noPictureMessage(class generation.FailureClass, reason string) string {
	switch class {
	case generation.FailureContentRejected:
		return "上游在 200 答复里报告内容审核拦截（" + reason + "），这一步没有生成结果"
	default:
		return "上游在 200 答复里报告没有返回图片（" + reason + "），这一步没有生成结果"
	}
}
func (a *Adapter) Observe(context.Context, generation.ObserveRequest) (generation.Observation, error) {
	return generation.Observation{}, failure(generation.FailureProtocol, "同步图片协议不支持轮询")
}
func (a *Adapter) OpenAsset(ctx context.Context, request generation.OpenAssetRequest) (io.ReadCloser, generation.AssetMetadata, error) {
	return httpjson.OpenClaim(ctx, a.client.HTTPClient, request.Claim, request.Offering.AssetHosts, false)
}

// encodeFailure keeps a request-encoding refusal that already is a classified
// ProviderError (the Schema pixel refusal, #801) and reads any other local
// encoding error as invalid input.
func encodeFailure(err error) error {
	var provider *generation.ProviderError
	if errors.As(err, &provider) && provider.Failure != nil {
		return err
	}
	return failure(generation.FailureInvalidInput, err.Error())
}

func failure(class generation.FailureClass, message string) error {
	return &generation.ProviderError{Failure: &generation.Failure{Class: class, SafeDetail: message}}
}

// failureWithRetry is a declared failure: whether the system may resend it is
// what the connection's Schema says for the reason word.
func failureWithRetry(class generation.FailureClass, message string, retryable bool) error {
	return &generation.ProviderError{Failure: &generation.Failure{Class: class, SafeDetail: message, Retryable: retryable}}
}
