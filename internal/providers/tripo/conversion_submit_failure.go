package tripo

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"syscall"
	"time"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

// conversionNeverSent reports a conversion POST that provably never left this
// process: the HTTP client marks a create as a retryable, unambiguous transport
// failure only when no connection was ever handed out. A connection that broke
// afterwards, a timeout and every 5xx stay ambiguous and are never resent.
func conversionNeverSent(err error) bool {
	var provider *generation.ProviderError
	if !errors.As(err, &provider) || provider.Failure == nil {
		return false
	}
	f := provider.Failure
	return f.Class == generation.FailureTransport && f.Retryable && !f.Ambiguous && f.UpstreamStatus == 0
}

// conversionUnsentWait spaces out the POSTs of a conversion that keeps finding no
// connection: 1, 2, 4… seconds, capped at maximumConversionRateLimitWait.
func conversionUnsentWait(count int) time.Duration {
	return min(time.Second<<min(max(count, 1)-1, 9), maximumConversionRateLimitWait)
}

// logConversionFailure records why one conversion POST failed (#1436): the next
// round only sees a checkpoint without an answer. It writes fixed words and the
// upstream's own code, never the error text, which may hold URLs.
func logConversionFailure(ctx context.Context, request generation.ObserveRequest, format string, err error) {
	level, outcome := slog.LevelWarn, "unknown"
	class, status, code := "", 0, ""
	var provider *generation.ProviderError
	if errors.As(err, &provider) && provider.Failure != nil {
		f := provider.Failure
		class, status, code = string(f.Class), f.UpstreamStatus, f.UpstreamCode
		if !f.Ambiguous && !f.Retryable {
			outcome = "refused"
		}
	}
	if _, full := poolFullRetryAfter(err); full {
		// A full pool is ordinary queueing, asked again every few seconds.
		level, outcome = slog.LevelDebug, "queued"
	} else if _, limited := explicitRateLimit(err); limited {
		level, outcome = slog.LevelInfo, "rate_limited"
	} else if conversionNeverSent(err) {
		outcome = "not_sent"
	}
	slog.Log(ctx, level, "Tripo 格式转换提交未成功",
		"event", "tripo.convert_submit_failed",
		"task_id", string(request.TaskID),
		"attempt_id", string(request.AttemptID),
		"format", format,
		"outcome", outcome,
		"class", class,
		"upstream_status", status,
		"upstream_code", code,
		"cause", conversionFailureCause(err),
	)
}

// conversionFailureCause names the transport cause as one fixed word, empty
// when the upstream answered.
func conversionFailureCause(err error) string {
	var dns *net.DNSError
	var op *net.OpError
	var timeout net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &op) && op.Op == "dial":
		return "dial"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "timeout"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "connection_reset"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	}
	var provider *generation.ProviderError
	if errors.As(err, &provider) && provider.Cause != nil && provider.Failure != nil && provider.Failure.Class == generation.FailureTransport {
		return "transport"
	}
	return ""
}
