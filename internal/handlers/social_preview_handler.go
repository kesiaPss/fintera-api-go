package handlers

import (
	_ "embed"
	"html/template"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/services"
)

// socialDefaultLogo is the bundled Fintera logo served as og:image when no
// custom logo has been uploaded, so every card ships with a branded image.
//
//go:embed assets/social_default_logo.png
var socialDefaultLogo []byte

// socialPreviewTemplate renders the minimal HTML crawlers read. All
// interpolations are auto-escaped by html/template.
var socialPreviewTemplate = template.Must(template.New("social-preview").Parse(`<!DOCTYPE html>
<html lang="es">
<head>
<meta charset="utf-8">
<meta name="robots" content="noindex, nofollow">
<title>{{.Title}}</title>
<meta name="description" content="{{.Description}}">
<meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}">
<meta property="og:type" content="website">
<meta property="og:url" content="{{.TargetURL}}">
{{with .ImageURL}}<meta property="og:image" content="{{.}}">
<meta name="twitter:card" content="summary_large_image">{{else}}<meta name="twitter:card" content="summary">{{end}}
<meta name="twitter:title" content="{{.Title}}">
<meta name="twitter:description" content="{{.Description}}">
</head>
<body>
<p>{{.Title}}</p>
</body>
</html>
`))

// SocialPreviewHandler renders the Open Graph cards consumed by the SPA nginx
// proxies for social link crawlers.
type SocialPreviewHandler struct {
	service *services.SocialPreviewService
}

// NewSocialPreviewHandler creates the social preview handler.
func NewSocialPreviewHandler(service *services.SocialPreviewService) *SocialPreviewHandler {
	return &SocialPreviewHandler{service: service}
}

// @Summary Social link preview
// @Description Render the Open Graph HTML card for shared links. Public; the SPA nginx layers proxy social-crawler user agents here. Branding drives the title and image; a valid referral GUID personalizes the card with the seller name without recording a visit.
// @Tags SocialPreview
// @Produce html
// @Param app query string false "Requesting SPA: ui (default) or portal"
// @Param path query string false "Shared client-side route, used for og:url"
// @Param referral query string false "Seller referral GUID for a personalized card"
// @Success 200 {string} string "HTML card"
// @Failure 500 {object} map[string]string
// @Router /social-preview [get]
func (h *SocialPreviewHandler) Show(c *gin.Context) {
	baseURL := h.service.ConfiguredBaseURL()
	if baseURL == "" {
		baseURL = requestBaseURL(c)
	}

	card := h.service.Card(c.Request.Context(), services.SocialPreviewInput{
		App:          c.Query("app"),
		Path:         c.Query("path"),
		ReferralGUID: c.Query("referral"),
		BaseURL:      baseURL,
	})

	if card.ImageURL == "" {
		// No custom logo configured: fall back to the bundled default served
		// by this origin so the card always ships an image.
		if baseURL != "" {
			card.ImageURL = baseURL + "/api/v1/social-default-logo"
		}
	}

	var body strings.Builder
	if err := socialPreviewTemplate.Execute(&body, card); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "No se pudo generar la vista previa"})
		return
	}

	c.Header("Cache-Control", "public, max-age=60")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body.String()))
}

// @Summary Social preview default logo
// @Description Serve the bundled default logo for og:image when branding has none. Public.
// @Tags SocialPreview
// @Produce png
// @Success 200 {file} bytes
// @Router /social-default-logo [get]
func (h *SocialPreviewHandler) DefaultLogo(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, "image/png", socialDefaultLogo)
}

// @Summary Branding logo redirect
// @Description Redirect to the configured branding logo, or to the bundled default logo when none is configured or branding cannot be read. Public; lets SPA static og:image fallbacks follow the tenant branding.
// @Tags SocialPreview
// @Success 302 "Redirect to the configured or default logo"
// @Router /branding-logo [get]
func (h *SocialPreviewHandler) BrandingLogo(c *gin.Context) {
	baseURL := h.service.ConfiguredBaseURL()
	if baseURL == "" {
		baseURL = requestBaseURL(c)
	}

	location := h.service.BrandingLogoURL(c.Request.Context(), baseURL)
	if location == "" {
		location = "/api/v1/social-default-logo"
		if baseURL != "" {
			location = baseURL + location
		}
	}

	// Match GET /api/v1/branding so the redirect follows admin logo changes
	// without becoming a hot path to the database.
	c.Header("Cache-Control", "public, max-age=300, stale-while-revalidate=86400")
	c.Redirect(http.StatusFound, location)
}

// requestBaseURL resolves the API public origin: PUBLIC_BASE_URL-style
// configuration is preferred, falling back to the forwarded request headers.
func requestBaseURL(c *gin.Context) string {
	host := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	if host == "" {
		host = strings.TrimSpace(c.Request.Host)
	}
	if host == "" {
		return ""
	}
	proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))
	if proto == "" {
		proto = "https"
	}
	return proto + "://" + host
}
