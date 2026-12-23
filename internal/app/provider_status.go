package app

import (
	"fmt"
	"log/slog"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/providerstatus"
	"github.com/LeXwDeX/Plinth/internal/transport/httpapi"
)

// providerStatusFromSchema builds the providers' status (#1263), or nil when
// the Catalog does not declare it: the route is then not registered.
func providerStatusFromSchema(
	application catalog.ApplicationSchema,
	source providerstatus.Source,
	offerings providerstatus.Offerings,
	logger *slog.Logger,
) (httpapi.ProviderStatusReader, error) {
	if application.ProviderStatus == nil {
		return nil, nil
	}
	service, err := providerstatus.New(source, offerings, providerstatus.Config{Policy: *application.ProviderStatus, Logger: logger})
	if err != nil {
		return nil, fmt.Errorf("供应商状态: %w", err)
	}
	return service, nil
}
