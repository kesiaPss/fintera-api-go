package services

import (
	"context"
	"strings"

	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/models"
)

// Social preview app variants served to link crawlers via the SPA nginx
// proxies. The variant selects the card description and the og:url origin.
const (
	SocialPreviewAppUI     = "ui"
	SocialPreviewAppPortal = "portal"
)

// Social card copy, Spanish-first to match the share text sellers send.
const (
	socialPreviewDescriptionUI = "Gestión de proyectos, contratos, pagos y comisiones inmobiliarias."
	// The portal card must read like an invitation to reserve, not like a
	// dashboard.
	socialPreviewDescriptionPortal = "Explora los proyectos disponibles y aparta tu lote en línea, con 0% de interés y hasta 24 meses de plazo."
)

// SocialPreviewInput selects the card variant and optional referral.
type SocialPreviewInput struct {
	// App is the requesting SPA: "ui" or "portal" (empty falls back to "ui").
	App string
	// Path is the shared client-side route, used for og:url ("/" when empty).
	Path string
	// ReferralGUID, when it resolves to an active seller, personalizes the
	// card title. Resolution is read-only: no referral visit is recorded.
	ReferralGUID string
	// BaseURL is the API public origin used to absolutize relative logo
	// paths. When empty, the card leaves the image URL empty and the handler
	// substitutes the embedded default logo.
	BaseURL string
}

// SocialPreviewCard is the data rendered into the Open Graph HTML.
type SocialPreviewCard struct {
	Title       string
	Description string
	ImageURL    string
	TargetURL   string
}

// SocialPreviewService builds the Open Graph card served to social link
// crawlers. Cards always reflect the configured branding: the app name and
// the uploaded logo replace the bundled defaults.
type SocialPreviewService struct {
	branding      *BrandingService
	referral      *ReferralService
	appURL        string
	portalURL     string
	publicBaseURL string
}

// NewSocialPreviewService creates the social preview service.
func NewSocialPreviewService(branding *BrandingService, referral *ReferralService, cfg *config.Config) *SocialPreviewService {
	appURL := "https://fintera.securexapp.com"
	portalURL := "https://portal.fintera.app"
	publicBaseURL := ""
	if cfg != nil {
		if trimmed := strings.TrimSpace(cfg.AppURL); trimmed != "" {
			appURL = strings.TrimRight(trimmed, "/")
		}
		if trimmed := strings.TrimSpace(cfg.PortalURL); trimmed != "" {
			portalURL = strings.TrimRight(trimmed, "/")
		}
		publicBaseURL = strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/")
	}
	return &SocialPreviewService{
		branding:      branding,
		referral:      referral,
		appURL:        appURL,
		portalURL:     portalURL,
		publicBaseURL: publicBaseURL,
	}
}

// ConfiguredBaseURL returns the API public origin from configuration, or an
// empty string when it is unset and callers must fall back to the request.
func (s *SocialPreviewService) ConfiguredBaseURL() string {
	return s.publicBaseURL
}

// Card resolves the branding and optional seller and returns the card values.
// A missing branding row or an invalid referral GUID degrades to the generic
// card: the endpoint never fails for crawlers.
func (s *SocialPreviewService) Card(ctx context.Context, in SocialPreviewInput) SocialPreviewCard {
	appName := models.DefaultAppName
	targetURL := s.appURL + socialPreviewPath(in.Path)
	description := socialPreviewDescriptionUI

	switch strings.ToLower(strings.TrimSpace(in.App)) {
	case SocialPreviewAppPortal:
		targetURL = s.portalURL + socialPreviewPath(in.Path)
		description = socialPreviewDescriptionPortal
	default:
		// "ui" and unknown values fall back to the FinteraUI card.
	}

	if s.branding != nil {
		if branding, err := s.branding.Get(ctx); err == nil && branding != nil {
			if trimmed := strings.TrimSpace(branding.AppName); trimmed != "" {
				appName = trimmed
			}
		}
	}

	card := SocialPreviewCard{
		Title:       appName,
		Description: description,
		TargetURL:   targetURL,
	}

	if s.branding != nil {
		if branding, err := s.branding.Get(ctx); err == nil && branding != nil {
			response := branding.ToResponse()
			if response.LogoURL != nil {
				card.ImageURL = absolutizeURL(*response.LogoURL, in.BaseURL)
			}
		}
	}

	if s.referral != nil && strings.TrimSpace(in.ReferralGUID) != "" {
		// Read-only lookup: a preview request must never record a visit, or
		// every crawler hit would inflate the seller's visit metrics.
		if seller, err := s.referral.ResolveSellerForPreview(ctx, in.ReferralGUID); err == nil && seller != nil {
			if sellerName := strings.TrimSpace(seller.FullName); sellerName != "" {
				card.Title = "Soy " + sellerName + ", tu asesor de " + appName
			}
		}
	}

	return card
}

// BrandingLogoURL returns the configured branding logo as an absolute URL
// against the API public origin. It returns an empty string when no logo is
// configured or branding cannot be read, so callers fall back to the bundled
// default logo instead of failing.
func (s *SocialPreviewService) BrandingLogoURL(ctx context.Context, baseURL string) string {
	if s.branding == nil {
		return ""
	}
	branding, err := s.branding.Get(ctx)
	if err != nil || branding == nil {
		return ""
	}
	logo := branding.ToResponse().LogoURL
	if logo == nil {
		return ""
	}
	return absolutizeURL(*logo, baseURL)
}

// socialPreviewPath normalizes the shared route for og:url: it keeps a clean
// absolute path and never carries query strings or fragments into the card.
func socialPreviewPath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "/"
	}
	trimmed = strings.SplitN(trimmed, "?", 2)[0]
	trimmed = strings.SplitN(trimmed, "#", 2)[0]
	if len(trimmed) > 500 {
		trimmed = trimmed[:500]
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	return trimmed
}

// absolutizeURL turns a relative upload URL into an absolute one against the
// API public origin. Absolute inputs pass through unchanged.
func absolutizeURL(url, baseURL string) string {
	trimmed := strings.TrimSpace(url)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return trimmed
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	return base + trimmed
}
