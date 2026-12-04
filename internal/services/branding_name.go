package services

import (
	"context"
	"errors"
	"strings"

	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/pkg/logger"
	"gorm.io/gorm"
)

// appNameFromBranding resolves the application name configured in branding
// settings, with models.DefaultAppName as the fallback. Branding must never
// block a render, so read errors only produce a warning and the default name
// is used.
func appNameFromBranding(ctx context.Context, repo BrandingProvider) string {
	if repo == nil {
		return models.DefaultAppName
	}

	branding, err := repo.Get(ctx)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.Warn("failed to load branding", "error", err)
		}
		return models.DefaultAppName
	}

	if branding == nil {
		return models.DefaultAppName
	}
	if name := strings.TrimSpace(branding.AppName); name != "" {
		return name
	}
	return models.DefaultAppName
}
