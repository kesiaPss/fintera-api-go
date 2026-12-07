package handlers

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/middleware"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/services"
)

type BrandingHandler struct {
	brandingService *services.BrandingService
}

func NewBrandingHandler(brandingService *services.BrandingService) *BrandingHandler {
	return &BrandingHandler{brandingService: brandingService}
}

// @Summary Get Branding
// @Description Get the global application branding (public)
// @Tags Branding
// @Produce json
// @Success 200 {object} models.BrandingResponse
// @Router /branding [get]
func (h *BrandingHandler) Show(c *gin.Context) {
	branding, err := h.brandingService.Get(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error al obtener la configuración de marca"})
		return
	}

	payload, err := json.Marshal(gin.H{"branding": branding.ToResponse()})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error al obtener la configuración de marca"})
		return
	}

	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(payload))
	c.Header("Cache-Control", "public, max-age=300, stale-while-revalidate=86400")
	c.Header("ETag", etag)

	if etagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}

	c.Data(http.StatusOK, "application/json; charset=utf-8", payload)
}

// etagMatches reports whether an If-None-Match header accepts the given ETag.
// It supports `*`, comma-separated lists, and weak validators.
func etagMatches(header, etag string) bool {
	if header == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" {
			return true
		}
		if strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}

// @Summary Update Branding
// @Description Update the global application branding (Admin)
// @Tags Branding
// @Accept json
// @Produce json
// @Param request body brandingUpdateRequest true "Branding Data"
// @Success 200 {object} models.BrandingResponse
// @Failure 400 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Security BearerAuth
// @Router /branding [put]
func (h *BrandingHandler) Update(c *gin.Context) {
	var payload brandingUpdateRequest
	if err := BindNestedOrFlat(c, "branding", &payload); err != nil {
		WriteBindError(c, err, "Formato JSON inválido: ")
		return
	}

	branding, err := h.brandingService.Update(c.Request.Context(), services.BrandingUpdate{
		AppName:            payload.AppName,
		ThemePrimary:       payload.ThemePrimary,
		ThemeSecondary:     payload.ThemeSecondary,
		ThemeAccent:        payload.ThemeAccent,
		ThemePrimaryDark:   payload.ThemePrimaryDark,
		ThemeSecondaryDark: payload.ThemeSecondaryDark,
		ThemeAccentDark:    payload.ThemeAccentDark,
	}, middleware.GetUserID(c))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"branding": branding.ToResponse(), "message": "Configuración de marca actualizada"})
}

type brandingUpdateRequest struct {
	AppName            *string `json:"app_name"`
	ThemePrimary       *string `json:"theme_primary"`
	ThemeSecondary     *string `json:"theme_secondary"`
	ThemeAccent        *string `json:"theme_accent"`
	ThemePrimaryDark   *string `json:"theme_primary_dark"`
	ThemeSecondaryDark *string `json:"theme_secondary_dark"`
	ThemeAccentDark    *string `json:"theme_accent_dark"`
}

// @Summary Upload Branding Logo
// @Description Upload or replace the light/dark application logo (Admin)
// @Tags Branding
// @Accept multipart/form-data
// @Produce json
// @Param logo formData file true "Logo file (PNG, JPEG or WebP, max 2MB)"
// @Param variant formData string false "Logo variant: light or dark" default(light)
// @Success 200 {object} models.BrandingResponse
// @Failure 400 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Security BearerAuth
// @Router /branding/logo [post]
func (h *BrandingHandler) UploadLogo(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, services.MaxBrandingLogoBytes)

	header, err := c.FormFile("logo")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No se ha subido ningún logo o el archivo es demasiado grande"})
		return
	}
	file, err := header.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No se pudo leer el logo"})
		return
	}
	defer func() { _ = file.Close() }()

	variant := c.DefaultPostForm("variant", models.BrandingLogoVariantLight)

	branding, err := h.brandingService.UpdateLogo(c.Request.Context(), variant, file, header, middleware.GetUserID(c))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"branding": branding.ToResponse(), "message": "Logo actualizado"})
}

// @Summary Delete Branding Logo
// @Description Remove the light/dark application logo (Admin)
// @Tags Branding
// @Produce json
// @Param variant query string false "Logo variant: light or dark" default(light)
// @Success 200 {object} models.BrandingResponse
// @Failure 400 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Security BearerAuth
// @Router /branding/logo [delete]
func (h *BrandingHandler) DeleteLogo(c *gin.Context) {
	variant := c.DefaultQuery("variant", models.BrandingLogoVariantLight)

	branding, err := h.brandingService.RemoveLogo(c.Request.Context(), variant, middleware.GetUserID(c))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"branding": branding.ToResponse(), "message": "Logo eliminado"})
}
