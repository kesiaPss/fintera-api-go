package models

import (
	"errors"
	"strings"
	"time"
)

// DefaultAppName is the application name used when no branding is configured
const DefaultAppName = "Fintera"

// Branding represents the global, admin-managed application branding.
// A single row (id = 1) is kept per deployment.
type Branding struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	AppName            string    `gorm:"column:app_name;not null;default:'Fintera'" json:"app_name"`
	LogoPath           *string   `gorm:"column:logo_path" json:"-"`
	LogoDarkPath       *string   `gorm:"column:logo_dark_path" json:"-"`
	ThemePrimary       *string   `gorm:"column:theme_primary" json:"theme_primary"`
	ThemeSecondary     *string   `gorm:"column:theme_secondary" json:"theme_secondary"`
	ThemeAccent        *string   `gorm:"column:theme_accent" json:"theme_accent"`
	ThemePrimaryDark   *string   `gorm:"column:theme_primary_dark" json:"theme_primary_dark"`
	ThemeSecondaryDark *string   `gorm:"column:theme_secondary_dark" json:"theme_secondary_dark"`
	ThemeAccentDark    *string   `gorm:"column:theme_accent_dark" json:"theme_accent_dark"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// TableName specifies the table name for Branding
func (Branding) TableName() string {
	return "branding_settings"
}

// Logo variants accepted by the upload endpoint
const (
	BrandingLogoVariantLight = "light"
	BrandingLogoVariantDark  = "dark"
)

// ErrInvalidBrandingColor is returned when a theme color is not #RRGGBB.
var ErrInvalidBrandingColor = errors.New("el color debe ser un hexadecimal de 6 dígitos (#RRGGBB)")

// NormalizeBrandingColor validates an optional theme color. Empty values clear
// the color (nil); valid values are normalized to uppercase #RRGGBB.
func NormalizeBrandingColor(value string) (*string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, nil
	}
	hex := strings.TrimPrefix(trimmed, "#")
	if len(hex) != 6 {
		return nil, ErrInvalidBrandingColor
	}
	for _, r := range hex {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return nil, ErrInvalidBrandingColor
		}
	}
	normalized := "#" + strings.ToUpper(hex)
	return &normalized, nil
}

// IsValidBrandingLogoVariant reports whether the variant is known
func IsValidBrandingLogoVariant(variant string) bool {
	return variant == BrandingLogoVariantLight || variant == BrandingLogoVariantDark
}

// BrandingResponse is the JSON response format for branding
type BrandingResponse struct {
	AppName            string    `json:"app_name"`
	LogoURL            *string   `json:"logo_url"`
	LogoDarkURL        *string   `json:"logo_dark_url"`
	ThemePrimary       *string   `json:"theme_primary"`
	ThemeSecondary     *string   `json:"theme_secondary"`
	ThemeAccent        *string   `json:"theme_accent"`
	ThemePrimaryDark   *string   `json:"theme_primary_dark"`
	ThemeSecondaryDark *string   `json:"theme_secondary_dark"`
	ThemeAccentDark    *string   `json:"theme_accent_dark"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// ToResponse converts Branding to BrandingResponse, mapping stored relative
// paths (uploads/...) to publicly served URLs (/uploads/...)
func (b *Branding) ToResponse() BrandingResponse {
	return BrandingResponse{
		AppName:            b.AppName,
		LogoURL:            publicUploadURL(b.LogoPath),
		LogoDarkURL:        publicUploadURL(b.LogoDarkPath),
		ThemePrimary:       b.ThemePrimary,
		ThemeSecondary:     b.ThemeSecondary,
		ThemeAccent:        b.ThemeAccent,
		ThemePrimaryDark:   b.ThemePrimaryDark,
		ThemeSecondaryDark: b.ThemeSecondaryDark,
		ThemeAccentDark:    b.ThemeAccentDark,
		UpdatedAt:          b.UpdatedAt,
	}
}

func publicUploadURL(path *string) *string {
	if path == nil || *path == "" {
		return nil
	}
	url := "/" + strings.TrimPrefix(*path, "/")
	return &url
}
