package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sjperalta/fintera-api/internal/config"
	"github.com/sjperalta/fintera-api/internal/models"
	"github.com/sjperalta/fintera-api/internal/repository"
	"github.com/sjperalta/fintera-api/internal/services"
	"gorm.io/gorm"
)

type previewSellerRepo struct {
	repository.SellerRepository
	byGUID map[string]*models.User
}

func newPreviewSellerRepo(users ...*models.User) *previewSellerRepo {
	repo := &previewSellerRepo{byGUID: map[string]*models.User{}}
	for _, user := range users {
		if user.ReferralGUID != nil {
			repo.byGUID[*user.ReferralGUID] = user
		}
	}
	return repo
}

func (r *previewSellerRepo) FindActiveByReferralGUID(_ context.Context, guid string) (*models.User, error) {
	if user, ok := r.byGUID[guid]; ok && user.IsActive() {
		return user, nil
	}
	return nil, gorm.ErrRecordNotFound
}

type previewReferralRepo struct {
	repository.ReferralRepository
	visits []models.ReferralVisit
}

func (r *previewReferralRepo) RecordVisit(_ context.Context, visit *models.ReferralVisit) error {
	r.visits = append(r.visits, *visit)
	return nil
}

func previewTestHandlerWithRepo(baseURL string, repo services.BrandingRepository, referral *services.ReferralService) *SocialPreviewHandler {
	branding := services.NewBrandingService(repo, &stubBrandingStorage{}, nil)
	preview := services.NewSocialPreviewService(branding, referral, &config.Config{PublicBaseURL: baseURL})
	return NewSocialPreviewHandler(preview)
}

func previewTestHandler(baseURL string, repo *stubBrandingRepo, referral *services.ReferralService) *SocialPreviewHandler {
	return previewTestHandlerWithRepo(baseURL, repo, referral)
}

// failingBrandingRepo simulates a branding lookup failure so the redirect
// endpoint can prove it degrades to the default logo instead of a 5xx.
type failingBrandingRepo struct{}

func (failingBrandingRepo) Get(context.Context) (*models.Branding, error) {
	return nil, errors.New("branding unavailable")
}

func (failingBrandingRepo) Upsert(context.Context, *models.Branding) error {
	return errors.New("branding unavailable")
}

func previewTestContext(handler *SocialPreviewHandler, query string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/v1/social-preview", handler.Show)
	router.GET("/api/v1/social-default-logo", handler.DefaultLogo)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/social-preview"+query, nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestSocialPreviewShowBrandedCard(t *testing.T) {
	logo := "/uploads/branding/2026/01/acme.webp"
	handler := previewTestHandler("https://api.example.com", &stubBrandingRepo{row: &models.Branding{ID: 1, AppName: "Famahn", LogoPath: &logo}}, nil)

	recorder := previewTestContext(handler, "?app=portal&path=%2Fproyectos")
	body := recorder.Body.String()

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("content type = %q", recorder.Header().Get("Content-Type"))
	}
	if recorder.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("cache control = %q", recorder.Header().Get("Cache-Control"))
	}
	for _, want := range []string{
		"<title>Famahn</title>",
		`property="og:title" content="Famahn"`,
		`property="og:image" content="https://api.example.com/uploads/branding/2026/01/acme.webp"`,
		`property="og:url" content="https://portal.fintera.app/proyectos"`,
		`name="twitter:card" content="summary_large_image"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q\n%s", want, body)
		}
	}
}

func TestSocialPreviewShowDefaultLogoFallback(t *testing.T) {
	handler := previewTestHandler("https://api.example.com", &stubBrandingRepo{}, nil)

	recorder := previewTestContext(handler, "")
	if !strings.Contains(recorder.Body.String(), `property="og:image" content="https://api.example.com/api/v1/social-default-logo"`) {
		t.Fatalf("body missing default logo\n%s", recorder.Body.String())
	}
}

func TestSocialPreviewShowPersonalizesWithSellerWithoutRecordingVisit(t *testing.T) {
	guid := "seller-guid"
	seller := &models.User{ID: 7, FullName: "Sergio Pérez", Role: models.RoleSeller, Status: models.StatusActive, ReferralGUID: &guid}
	repo := &previewReferralRepo{}
	referral := services.NewReferralService(repo, newPreviewSellerRepo(seller), &config.Config{})
	handler := previewTestHandler("https://api.example.com", &stubBrandingRepo{row: &models.Branding{ID: 1, AppName: "Famahn"}}, referral)

	recorder := previewTestContext(handler, "?referral="+guid)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Soy Sergio Pérez, tu asesor de Famahn") {
		t.Fatalf("body missing seller card\n%s", recorder.Body.String())
	}
	if len(repo.visits) != 0 {
		t.Fatalf("visits recorded = %d, want 0", len(repo.visits))
	}
}

func TestSocialPreviewShowInvalidReferralFallsBack(t *testing.T) {
	referral := services.NewReferralService(&previewReferralRepo{}, newPreviewSellerRepo(), &config.Config{})
	handler := previewTestHandler("https://api.example.com", &stubBrandingRepo{}, referral)

	recorder := previewTestContext(handler, "?referral=missing")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "<title>Fintera</title>") {
		t.Fatalf("body missing generic card\n%s", recorder.Body.String())
	}
}

func TestSocialPreviewShowEscapesInput(t *testing.T) {
	handler := previewTestHandler("https://api.example.com", &stubBrandingRepo{}, nil)

	recorder := previewTestContext(handler, `?path=%2F%22%3E%3Cscript%3E`)
	if strings.Contains(recorder.Body.String(), "<script>") {
		t.Fatalf("raw script tag leaked into the card\n%s", recorder.Body.String())
	}
}

func TestSocialPreviewDefaultLogo(t *testing.T) {
	handler := previewTestHandler("", &stubBrandingRepo{}, nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/v1/social-default-logo", handler.DefaultLogo)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/social-default-logo", nil)
	logoRecorder := httptest.NewRecorder()
	router.ServeHTTP(logoRecorder, request)

	if logoRecorder.Code != http.StatusOK {
		t.Fatalf("status = %d", logoRecorder.Code)
	}
	if !strings.Contains(logoRecorder.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("content type = %q", logoRecorder.Header().Get("Content-Type"))
	}
	if logoRecorder.Body.Len() == 0 {
		t.Fatal("empty logo body")
	}
}

func brandingLogoTestContext(handler *SocialPreviewHandler, headers map[string]string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/v1/branding-logo", handler.BrandingLogo)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/branding-logo", nil)
	for key, value := range headers {
		request.Header.Set(key, value)
	}

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestBrandingLogoRedirectsToUploadedLogo(t *testing.T) {
	logo := "/uploads/branding/2026/01/acme.webp"
	handler := previewTestHandler("https://api.example.com", &stubBrandingRepo{row: &models.Branding{ID: 1, AppName: "Famahn", LogoPath: &logo}}, nil)

	recorder := brandingLogoTestContext(handler, nil)

	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusFound)
	}
	if got := recorder.Header().Get("Location"); got != "https://api.example.com/uploads/branding/2026/01/acme.webp" {
		t.Fatalf("location = %q", got)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "public, max-age=300, stale-while-revalidate=86400" {
		t.Fatalf("cache control = %q", got)
	}
}

func TestBrandingLogoRedirectsToDefaultWithoutLogo(t *testing.T) {
	handler := previewTestHandler("https://api.example.com", &stubBrandingRepo{}, nil)

	recorder := brandingLogoTestContext(handler, nil)

	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusFound)
	}
	if got := recorder.Header().Get("Location"); got != "https://api.example.com/api/v1/social-default-logo" {
		t.Fatalf("location = %q", got)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "public, max-age=300, stale-while-revalidate=86400" {
		t.Fatalf("cache control = %q", got)
	}
}

func TestBrandingLogoRedirectsToDefaultOnBrandingError(t *testing.T) {
	handler := previewTestHandlerWithRepo("https://api.example.com", failingBrandingRepo{}, nil)

	recorder := brandingLogoTestContext(handler, nil)

	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusFound)
	}
	if got := recorder.Header().Get("Location"); got != "https://api.example.com/api/v1/social-default-logo" {
		t.Fatalf("location = %q", got)
	}
}

func TestBrandingLogoAbsolutizesWithForwardedHeaders(t *testing.T) {
	logo := "/uploads/branding/2026/01/acme.webp"
	handler := previewTestHandler("", &stubBrandingRepo{row: &models.Branding{ID: 1, AppName: "Famahn", LogoPath: &logo}}, nil)

	recorder := brandingLogoTestContext(handler, map[string]string{
		"X-Forwarded-Proto": "https",
		"X-Forwarded-Host":  "api.internal.example",
	})

	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusFound)
	}
	if got := recorder.Header().Get("Location"); got != "https://api.internal.example/uploads/branding/2026/01/acme.webp" {
		t.Fatalf("location = %q", got)
	}
}
