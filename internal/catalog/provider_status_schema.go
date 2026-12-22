package catalog

import "errors"

// ProviderStatusSchema is application.provider_status (#1263): how the server
// sums up the generation providers for the balance popover (waiting and
// executing Tasks, failure rate, state). It is display only; nothing here
// limits a submission. The section and runtime.http.routes.provider_status are
// optional together, so older Catalog documents stay valid; without them the
// route is not registered and the page shows no table.
type ProviderStatusSchema struct {
	// WindowSeconds is how far back a finished Task counts in the failure rate.
	// Server-side only, like the next four.
	WindowSeconds int `json:"window_seconds"`
	// MinimumSamples is how many Tasks must have ended in the window before the
	// rate can make a provider abnormal: one failure alone is not a trend.
	MinimumSamples int `json:"minimum_samples"`
	// FailureRatePercent is the rate from which a provider is abnormal.
	FailureRatePercent int `json:"failure_rate_percent"`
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
	return nil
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
	return nil
}
