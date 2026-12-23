package catalog

import (
	"errors"
	"fmt"
	"strings"

	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// ProviderStatusSchema is application.provider_status (#1263): how the server
// sums up the generation providers for the balance popover (waiting and
// executing Tasks, failure rate, state). It is display only; nothing here
// limits a submission. The section and runtime.http.routes.provider_status are
// optional together, so older Catalog documents stay valid; without them the
// route is not registered and the page shows no table.
type ProviderStatusSchema struct {
	// WindowSeconds is how far back a finished Task counts in the failure rate.
	// Server-side only, like the next five.
	WindowSeconds int `json:"window_seconds"`
	// MinimumSamples is how many Tasks must have ended in the window before the
	// rate can make a provider abnormal: one failure alone is not a trend.
	MinimumSamples int `json:"minimum_samples"`
	// FailureRatePercent is the rate from which a provider is abnormal.
	FailureRatePercent int `json:"failure_rate_percent"`
	// UserFailureClasses are the failure classes the person's own request
	// causes (#1289). Such a Task stays in the shown failure rate but is
	// neither a failure nor a sample when the state is decided. Optional:
	// without it every failure counts.
	UserFailureClasses []schemacontract.FailureClass `json:"user_failure_classes,omitempty"`
	// CacheSeconds is how long one answer serves every caller, and
	// ReadTimeoutSeconds how long the read behind it may take.
	CacheSeconds       int `json:"cache_seconds"`
	ReadTimeoutSeconds int `json:"read_timeout_seconds"`
	PublicProviderStatusSchema
}

// PublicProviderStatusSchema is the browser-visible part: how often the page
// reads the status while the popover is closed and while it is open.
type PublicProviderStatusSchema struct {
	RefreshMilliseconds     int `json:"refresh_milliseconds"`
	OpenRefreshMilliseconds int `json:"open_refresh_milliseconds"`
}

// Validate checks the server-side policy.
func (s ProviderStatusSchema) Validate() error {
	if s.WindowSeconds <= 0 || s.MinimumSamples <= 0 || s.FailureRatePercent <= 0 || s.FailureRatePercent > 100 ||
		s.CacheSeconds <= 0 || s.CacheSeconds > s.WindowSeconds || s.ReadTimeoutSeconds <= 0 {
		return errors.New("provider_status 的窗口、样本数、缓存与超时必须为正数，failure_rate_percent 在 1 到 100 之间，cache_seconds 不大于 window_seconds")
	}
	seen := map[schemacontract.FailureClass]bool{}
	for _, class := range s.UserFailureClasses {
		if !class.Valid() || seen[class] {
			return fmt.Errorf("provider_status.user_failure_classes 的失败类未知或重复: %q", class)
		}
		seen[class] = true
	}
	return nil
}

// providerStatusMessages are the texts the providers' table and its trigger
// show. Bundles need no check of their own: they translate every message.
var providerStatusMessages = []string{
	"title", "column.state", "column.provider", "column.queued", "column.running", "column.failure_rate",
	"state.normal", "state.abnormal", "state.unavailable", "no_rate", "note", "loading", "failed", "stale", "attention",
}

func validateProviderStatus(schema ApplicationSchema) error {
	route := schema.Runtime.HTTP.Routes.ProviderStatus
	if schema.ProviderStatus == nil {
		if route != "" {
			return errors.New("http.routes.provider_status 需要 application.provider_status")
		}
		return nil
	}
	if route == "" {
		return errors.New("application.provider_status 需要 http.routes.provider_status")
	}
	if err := schema.ProviderStatus.Validate(); err != nil {
		return err
	}
	if schema.ProviderStatus.OpenRefreshMilliseconds <= 0 ||
		schema.ProviderStatus.RefreshMilliseconds < schema.ProviderStatus.OpenRefreshMilliseconds {
		return errors.New("provider_status 必须满足 0 < open_refresh_milliseconds <= refresh_milliseconds")
	}
	for _, name := range providerStatusMessages {
		if key := "ui.workspace.provider_status." + name; strings.TrimSpace(schema.Content.Messages[key]) == "" {
			return fmt.Errorf("application.provider_status 需要 content.messages 的文案 %q", key)
		}
	}
	return nil
}
